package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/extensions/builtin"
	jobhealthruntime "ops-platform/backend/internal/extensions/runtime"
	"ops-platform/backend/internal/middleware"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type extensionCutoverActionRequest struct {
	Apply bool `json:"apply"`
}

type extensionCutoverView struct {
	Supported    bool                           `json:"supported"`
	ExtensionKey string                         `json:"extension_key"`
	CurrentMode  string                         `json:"current_mode"`
	Control      *models.ExtensionCutover       `json:"control,omitempty"`
	Events       []models.ExtensionCutoverEvent `json:"events,omitempty"`
	Gate         models.JSONB                   `json:"gate,omitempty"`
	RollbackNote string                         `json:"rollback_note,omitempty"`
}

// GetExtensionCutover exposes only the durable cutover control and audit
// records. It never infers an owner from a task mode and never changes state.
func GetExtensionCutover(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	if _, ok := builtin.NewManagementRegistry().Get(key); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension not found"})
		return
	}
	view, err := loadExtensionCutoverView(c.Request.Context(), key)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"item": view})
}

// BootstrapExtensionState performs either a read-only bootstrap projection or
// an idempotent write into the normal extension_states namespace. It does not
// change execution_mode and never invokes the sender.
func BootstrapExtensionState(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	if key != jobhealthruntime.JobHealthCutoverExtensionKey {
		c.JSON(http.StatusBadRequest, gin.H{"error": "state bootstrap is not implemented for this extension"})
		return
	}
	var request extensionCutoverActionRequest
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid bootstrap request"})
			return
		}
	}
	task, err := loadExtensionCutoverTask(key)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if task == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension task is not configured"})
		return
	}
	mode, modeErr := extensions.ParseExecutionMode(taskSectionString(task.Config, "execution_mode", "legacy"))
	if modeErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": modeErr.Error()})
		return
	}
	if mode != extensions.ExecutionModeLegacy {
		c.JSON(http.StatusConflict, gin.H{"error": "bootstrap requires the legacy task mode; no state was changed"})
		return
	}
	report, err := jobhealthruntime.BuildJobHealthBootstrapReport(c.Request.Context(), database.DB, task.Config, time.Now().UTC())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !request.Apply {
		middleware.SetAuditMessage(c, fmt.Sprintf("extension=%s bootstrap=dry-run mapped=%d unmapped=%d", key, report.MappedObjectCount, len(report.UnmappedObjects)))
		c.JSON(http.StatusOK, gin.H{"report": report, "applied": false})
		return
	}
	if reason, guardErr := extensionModeChangeBlockReason(c.Request.Context(), task); guardErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": guardErr.Error()})
		return
	} else if reason != "" {
		c.JSON(http.StatusConflict, gin.H{"error": reason})
		return
	}
	if database.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database is unavailable"})
		return
	}
	control, controlErr := prepareBootstrapControl(c.Request.Context(), task, report, c.GetString("username"))
	if controlErr != nil {
		c.JSON(http.StatusConflict, gin.H{"error": controlErr.Error()})
		return
	}
	report.CutoverID = control.CutoverID
	report, err = jobhealthruntime.ApplyJobHealthBootstrap(c.Request.Context(), database.DB, report, time.Now().UTC())
	if err != nil {
		if compensationErr := compensateFailedBootstrap(c.Request.Context(), control, c.GetString("username"), err); compensationErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "compensation_error": compensationErr.Error(), "report": report})
			return
		}
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "report": report})
		return
	}
	if err := database.DB.Model(&models.ExtensionCutover{}).Where("extension_key = ?", key).Updates(map[string]any{
		"legacy_state_snapshot":    cutoverReportJSON(report),
		"extension_state_snapshot": bootstrapExtensionSnapshot(report),
		"last_error":               "",
		"updated_at":               time.Now().UTC(),
	}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "save bootstrap snapshot failed", "report": report})
		return
	}
	_ = appendCutoverEvent(c.Request.Context(), control, "bootstrap_apply", extensions.CutoverPhaseLegacyActive, extensions.CutoverPhaseBootstrapApplied, c.GetString("username"), models.JSONB{"mapped": report.MappedObjectCount, "applied": report.AppliedObjectCount, "idempotent": report.IdempotentObjectCount})
	middleware.SetAuditMessage(c, fmt.Sprintf("extension=%s bootstrap=apply cutover=%s applied=%d idempotent=%d", key, control.CutoverID, report.AppliedObjectCount, report.IdempotentObjectCount))
	c.JSON(http.StatusOK, gin.H{"report": report, "applied": true, "phase": extensions.CutoverPhaseBootstrapApplied})
}

// RebaseExtensionState archives the previous frozen/current Job Health state
// generation and prepares a new baseline from the current legacy rows. It is
// intentionally available only while Legacy owns the task; it never changes
// task mode, legacy state, cooldown, or notification behavior.
func RebaseExtensionState(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	if key != jobhealthruntime.JobHealthCutoverExtensionKey {
		c.JSON(http.StatusBadRequest, gin.H{"error": "state rebase is not implemented for this extension"})
		return
	}
	var request extensionCutoverActionRequest
	if c.Request.ContentLength > 0 {
		if err := c.ShouldBindJSON(&request); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid rebase request"})
			return
		}
	}
	task, err := loadExtensionCutoverTask(key)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if task == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension task is not configured"})
		return
	}
	mode, modeErr := extensions.ParseExecutionMode(taskSectionString(task.Config, "execution_mode", "legacy"))
	if modeErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": modeErr.Error()})
		return
	}
	if mode != extensions.ExecutionModeLegacy {
		c.JSON(http.StatusConflict, gin.H{"error": "rebase requires legacy execution mode; no state was changed"})
		return
	}
	report, err := jobhealthruntime.BuildJobHealthRebaseReport(c.Request.Context(), database.DB, task.Config, time.Now().UTC())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !request.Apply {
		middleware.SetAuditMessage(c, fmt.Sprintf("extension=%s state_rebase=dry-run generation=%s changed=%d new=%d removed=%d", key, report.ProjectedGeneration, report.ChangedCount, report.NewCount, report.RemovedCount))
		c.JSON(http.StatusOK, gin.H{"report": report, "applied": false})
		return
	}
	if reason, guardErr := extensionModeChangeBlockReason(c.Request.Context(), task); guardErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": guardErr.Error()})
		return
	} else if reason != "" {
		c.JSON(http.StatusConflict, gin.H{"error": reason, "report": report})
		return
	}
	report, err = jobhealthruntime.ApplyJobHealthRebase(c.Request.Context(), database.DB, report, time.Now().UTC(), c.GetString("username"))
	if err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error(), "report": report})
		return
	}
	middleware.SetAuditMessage(c, fmt.Sprintf("extension=%s state_rebase=apply generation=%s", key, report.ProjectedGeneration))
	c.JSON(http.StatusOK, gin.H{"report": report, "applied": true, "phase": extensions.CutoverPhaseLegacyActive, "state_owner": extensions.CutoverOwnerLegacy})
}

// compensateFailedBootstrap returns the durable control row to the legacy
// phase when the transactional state bootstrap fails. The prepare audit event
// is retained and a failure event is appended; no extension state is deleted.
// This prevents a failed apply from advertising BOOTSTRAP_APPLIED when the
// state transaction did not commit.
func compensateFailedBootstrap(ctx context.Context, control models.ExtensionCutover, actor string, cause error) error {
	if database.DB == nil {
		return fmt.Errorf("database is unavailable")
	}
	message := "bootstrap apply failed"
	if cause != nil {
		message = cause.Error()
	}
	return database.DB.Transaction(func(tx *gorm.DB) error {
		updated := tx.Model(&models.ExtensionCutover{}).
			Where("extension_key = ? AND cutover_id = ? AND phase = ? AND state_owner = ?", control.ExtensionKey, control.CutoverID, extensions.CutoverPhaseBootstrapApplied, extensions.CutoverOwnerLegacy).
			Updates(map[string]any{
				"phase": extensions.CutoverPhaseLegacyActive, "state_owner": extensions.CutoverOwnerLegacy,
				"notification_mode": extensions.CutoverNotificationLegacy, "last_error": message,
				"version": gorm.Expr("version + 1"), "updated_at": time.Now().UTC(),
			})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return fmt.Errorf("bootstrap control changed while compensating failed apply")
		}
		return tx.Create(&models.ExtensionCutoverEvent{
			ExtensionKey: control.ExtensionKey, CutoverID: control.CutoverID,
			Action: "bootstrap_apply_failed", FromPhase: extensions.CutoverPhaseBootstrapApplied,
			ToPhase: extensions.CutoverPhaseLegacyActive, Actor: actor,
			Details: models.JSONB{"error": message, "state_transaction": "rolled_back"},
		}).Error
	})
}

// ClaimExtensionState performs Stage A: the single scheduled task becomes
// active for common State/Cooldown/Dedup, but policy.dry_run keeps delivery
// entirely inside the common projected-success path. It does not send.
func ClaimExtensionState(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	if key != jobhealthruntime.JobHealthCutoverExtensionKey {
		c.JSON(http.StatusBadRequest, gin.H{"error": "state takeover is not implemented for this extension"})
		return
	}
	if err := changeJobHealthCutoverPhase(c, extensions.CutoverPhaseExtensionStateActiveNotificationDry); err != nil {
		return
	}
}

// EnableExtensionNotification performs Stage B only after the recent shadow
// gate is healthy. It changes the task policy, but this handler is never
// invoked automatically by the scheduler.
func EnableExtensionNotification(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	if key != jobhealthruntime.JobHealthCutoverExtensionKey {
		c.JSON(http.StatusBadRequest, gin.H{"error": "notification takeover is not implemented for this extension"})
		return
	}
	task, err := loadExtensionCutoverTask(key)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if task == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension task is not configured"})
		return
	}
	control, found, err := jobhealthruntime.CutoverControl(c.Request.Context(), database.DB, key)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !found || control.StateOwner != extensions.CutoverOwnerExtension || control.Phase != extensions.CutoverPhaseExtensionStateActiveNotificationDry {
		c.JSON(http.StatusConflict, gin.H{"error": "Stage A state ownership is not active; notification cannot be enabled"})
		return
	}
	stageASnapshot := cutoverTaskSnapshot(task)
	if reason, guardErr := extensionModeChangeBlockReason(c.Request.Context(), task); guardErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": guardErr.Error()})
		return
	} else if reason != "" {
		c.JSON(http.StatusConflict, gin.H{"error": reason})
		return
	}
	gate, gateErr := jobHealthCutoverGate(c.Request.Context(), time.Now().UTC())
	if gateErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gateErr.Error()})
		return
	}
	if gate["eligible"] != true {
		c.JSON(http.StatusConflict, gin.H{"error": "notification gate is blocked", "gate": gate})
		return
	}
	if err := updateJobHealthTaskModeAndDryRun(key, extensions.ExecutionModeActive, false, extensions.CutoverPhaseExtensionFullActive); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "gate": gate})
		return
	}
	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		updated := tx.Model(&models.ExtensionCutover{}).Where("extension_key = ? AND phase = ? AND state_owner = ?", key, extensions.CutoverPhaseExtensionStateActiveNotificationDry, extensions.CutoverOwnerExtension).Updates(map[string]any{
			"phase": extensions.CutoverPhaseExtensionFullActive, "notification_mode": extensions.CutoverNotificationActive,
			"gate_snapshot": gate, "last_error": "", "version": gorm.Expr("version + 1"), "updated_at": time.Now().UTC(),
		})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return fmt.Errorf("cutover phase changed while enabling notification")
		}
		var control models.ExtensionCutover
		if err := tx.Where("extension_key = ?", key).First(&control).Error; err != nil {
			return err
		}
		return tx.Create(&models.ExtensionCutoverEvent{ExtensionKey: key, CutoverID: control.CutoverID, Action: "notification_enable", FromPhase: extensions.CutoverPhaseExtensionStateActiveNotificationDry, ToPhase: extensions.CutoverPhaseExtensionFullActive, Actor: c.GetString("username"), Details: gate}).Error
	}); err != nil {
		// The ownership fence still says Stage A, so keep the task in the
		// Stage A dry-run configuration. Restoring the original legacy config
		// here would leave the extension owner with no executable task.
		_ = restoreCutoverTaskSnapshot(key, stageASnapshot)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "persist notification cutover failed"})
		return
	}
	middleware.SetAuditMessage(c, fmt.Sprintf("extension=%s notification=active", key))
	c.JSON(http.StatusOK, gin.H{"phase": extensions.CutoverPhaseExtensionFullActive, "gate": gate, "sender": "enabled for next scheduled execution"})
}

// ValidateExtensionNotificationCutover evaluates the Stage B gate without
// changing task configuration, ownership, notification mode, or any state.
// It exists so operators can rehearse the final gate without accidentally
// enabling the real sender.
func ValidateExtensionNotificationCutover(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	if key != jobhealthruntime.JobHealthCutoverExtensionKey {
		c.JSON(http.StatusBadRequest, gin.H{"error": "notification gate validation is not implemented for this extension"})
		return
	}
	task, err := loadExtensionCutoverTask(key)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if task == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension task is not configured"})
		return
	}
	control, found, err := jobhealthruntime.CutoverControl(c.Request.Context(), database.DB, key)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	validStageA := control.Phase == extensions.CutoverPhaseExtensionStateActiveNotificationDry && control.StateOwner == extensions.CutoverOwnerExtension
	validLegacy := control.Phase == extensions.CutoverPhaseLegacyActive && control.StateOwner == extensions.CutoverOwnerLegacy
	if !found || (!validStageA && !validLegacy) {
		c.JSON(http.StatusConflict, gin.H{"error": "cutover has no retained Stage A validation context; notification gate was not evaluated"})
		return
	}
	// This endpoint is read-only. Do not apply the mode-change guard here:
	// that guard correctly waits for a running task to finish before a mode
	// mutation, but it would incorrectly make validate-only unavailable during
	// an ordinary legacy evaluation. The gate itself still checks claims,
	// retries, ownership evidence, and the retained Stage A health window.
	gate, gateErr := jobHealthCutoverGate(c.Request.Context(), time.Now().UTC())
	if gateErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gateErr.Error(), "would_change": false})
		return
	}
	middleware.SetAuditMessage(c, fmt.Sprintf("extension=%s notification_gate=validate eligible=%v", key, gate["eligible"]))
	c.JSON(http.StatusOK, gin.H{
		"phase":        control.Phase,
		"state_owner":  control.StateOwner,
		"notification": control.NotificationMode,
		"gate":         gate,
		"would_change": false,
		"sender":       "forbidden",
	})
}

// RollbackExtensionCutover reconciles extension state back to the legacy rows,
// seeds the legacy durable cooldown boundary, freezes extension state, and
// restores the exact pre-cutover task config. It never clears state or sends.
func RollbackExtensionCutover(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	if key != jobhealthruntime.JobHealthCutoverExtensionKey {
		c.JSON(http.StatusBadRequest, gin.H{"error": "rollback is not implemented for this extension"})
		return
	}
	task, err := loadExtensionCutoverTask(key)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if task == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension task is not configured"})
		return
	}
	control, found, err := jobhealthruntime.CutoverControl(c.Request.Context(), database.DB, key)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if !found || control.StateOwner != extensions.CutoverOwnerExtension {
		c.JSON(http.StatusConflict, gin.H{"error": "extension does not own live state"})
		return
	}
	if reason, guardErr := extensionModeChangeBlockReason(c.Request.Context(), task); guardErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": guardErr.Error()})
		return
	} else if reason != "" {
		c.JSON(http.StatusConflict, gin.H{"error": reason})
		return
	}
	now := time.Now().UTC()
	if err := database.DB.Model(&models.ExtensionCutover{}).Where("extension_key = ?", key).Updates(map[string]any{"phase": extensions.CutoverPhaseRollbackReconciling, "updated_at": now}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	reconcile, err := jobhealthruntime.ReconcileJobHealthExtensionToLegacy(c.Request.Context(), database.DB, now)
	if err != nil || len(reconcile.Unreconciled) > 0 || len(reconcile.Ambiguous) > 0 {
		message := "legacy reconciliation failed"
		if err != nil {
			message = err.Error()
		} else {
			message = "legacy reconciliation has unreconciled objects"
		}
		recoveryErr := restoreRollbackAfterFailure(c.Request.Context(), key, control, c.GetString("username"), message, reconcile)
		response := gin.H{"error": message, "reconcile": reconcile}
		if recoveryErr != nil {
			response["recovery_error"] = recoveryErr.Error()
		}
		c.JSON(http.StatusConflict, response)
		return
	}
	if err := restoreCutoverTaskConfig(key, control.ConfigSnapshot); err != nil {
		recoveryErr := restoreRollbackAfterFailure(c.Request.Context(), key, control, c.GetString("username"), err.Error(), reconcile)
		response := gin.H{"error": err.Error(), "reconcile": reconcile}
		if recoveryErr != nil {
			response["recovery_error"] = recoveryErr.Error()
		}
		c.JSON(http.StatusInternalServerError, response)
		return
	}
	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.ExtensionCutover{}).Where("extension_key = ?", key).Updates(map[string]any{
			"phase": extensions.CutoverPhaseLegacyActive, "state_owner": extensions.CutoverOwnerLegacy,
			"notification_mode": extensions.CutoverNotificationLegacy, "last_error": "", "version": gorm.Expr("version + 1"), "updated_at": time.Now().UTC(),
		}).Error; err != nil {
			return err
		}
		return tx.Create(&models.ExtensionCutoverEvent{ExtensionKey: key, CutoverID: control.CutoverID, Action: "rollback", FromPhase: extensions.CutoverPhaseRollbackReconciling, ToPhase: extensions.CutoverPhaseLegacyActive, Actor: c.GetString("username"), Details: models.JSONB{"reconcile": reconcile}}).Error
	}); err != nil {
		recoveryErr := restoreRollbackAfterFailure(c.Request.Context(), key, control, c.GetString("username"), err.Error(), reconcile)
		response := gin.H{"error": "persist rollback state failed", "reconcile": reconcile}
		if recoveryErr != nil {
			response["recovery_error"] = recoveryErr.Error()
		}
		c.JSON(http.StatusInternalServerError, response)
		return
	}
	middleware.SetAuditMessage(c, fmt.Sprintf("extension=%s rollback=cutover-%s", key, control.CutoverID))
	c.JSON(http.StatusOK, gin.H{"phase": extensions.CutoverPhaseLegacyActive, "reconcile": reconcile, "state_action": "extension state frozen; no rows deleted"})
}

// restoreRollbackAfterFailure is the compensating half of the rollback
// transition. The phase is written back before task configuration is repaired,
// so an error in the file projection cannot leave the durable cutover fence in
// ROLLBACK_RECONCILING. It deliberately restores notification safety for an
// extension-owned phase instead of re-enabling delivery while recovering.
func restoreRollbackAfterFailure(ctx context.Context, key string, control models.ExtensionCutover, actor, message string, reconcile jobhealthruntime.JobHealthReconcileReport) error {
	if database.DB == nil {
		return fmt.Errorf("database is unavailable while recovering rollback")
	}
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		updated := tx.Model(&models.ExtensionCutover{}).
			Where("extension_key = ? AND phase = ?", key, extensions.CutoverPhaseRollbackReconciling).
			Updates(map[string]any{
				"phase": control.Phase, "state_owner": control.StateOwner,
				"notification_mode": control.NotificationMode, "last_error": message,
				"version": gorm.Expr("version + 1"), "updated_at": time.Now().UTC(),
			})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return fmt.Errorf("rollback recovery lost the cutover row")
		}
		return tx.Create(&models.ExtensionCutoverEvent{
			ExtensionKey: key, CutoverID: control.CutoverID,
			Action: "rollback_reconcile_failed", FromPhase: extensions.CutoverPhaseRollbackReconciling,
			ToPhase: control.Phase, Actor: actor,
			Details: models.JSONB{"error": message, "reconcile": reconcile, "recovered": true},
		}).Error
	})
	if err != nil {
		return err
	}
	// Keep the scheduled task aligned with the restored extension ownership.
	// Dry-run is retained even if the previous phase was full active; failure
	// recovery must never create a notification side effect.
	if control.StateOwner == extensions.CutoverOwnerExtension {
		if taskErr := updateJobHealthTaskModeAndDryRun(key, extensions.ExecutionModeActive, true, control.Phase); taskErr != nil {
			_ = database.DB.Model(&models.ExtensionCutover{}).Where("extension_key = ?", key).Updates(map[string]any{"last_error": message + "; task recovery failed: " + taskErr.Error(), "updated_at": time.Now().UTC()}).Error
			return taskErr
		}
	}
	return nil
}

// recoverStuckJobHealthRollback is called before the scheduler starts due
// tasks. It is the formal recovery path for a process that died after the
// durable rollback phase was claimed but before reconciliation completed.
// Success continues to legacy ownership; failure returns to a safe extension
// dry-run phase. Neither branch replays historical notifications.
func recoverStuckJobHealthRollback(ctx context.Context) error {
	if database.DB == nil {
		return fmt.Errorf("database is unavailable while recovering job health rollback")
	}
	control, found, err := jobhealthruntime.CutoverControl(ctx, database.DB, jobhealthruntime.JobHealthCutoverExtensionKey)
	if err != nil || !found || control.Phase != extensions.CutoverPhaseRollbackReconciling {
		return err
	}
	task, taskErr := loadExtensionCutoverTask(jobhealthruntime.JobHealthCutoverExtensionKey)
	if taskErr != nil {
		return taskErr
	}
	if task == nil {
		return restoreStuckRollbackToSafeExtension(ctx, control, fmt.Errorf("job health task is not configured"))
	}
	if reason, guardErr := extensionModeChangeBlockReason(ctx, task); guardErr != nil {
		return restoreStuckRollbackToSafeExtension(ctx, control, guardErr)
	} else if reason != "" {
		return restoreStuckRollbackToSafeExtension(ctx, control, fmt.Errorf("rollback recovery blocked: %s", reason))
	}
	reconcile, reconcileErr := jobhealthruntime.ReconcileJobHealthExtensionToLegacy(ctx, database.DB, time.Now().UTC())
	if reconcileErr != nil || len(reconcile.Unreconciled) > 0 || len(reconcile.Ambiguous) > 0 {
		if reconcileErr == nil {
			reconcileErr = fmt.Errorf("legacy reconciliation has %d unresolved object(s)", len(reconcile.Unreconciled)+len(reconcile.Ambiguous))
		}
		return restoreStuckRollbackToSafeExtension(ctx, control, reconcileErr)
	}
	if err := restoreCutoverTaskConfig(jobhealthruntime.JobHealthCutoverExtensionKey, control.ConfigSnapshot); err != nil {
		return restoreStuckRollbackToSafeExtension(ctx, control, err)
	}
	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		updated := tx.Model(&models.ExtensionCutover{}).
			Where("extension_key = ? AND phase = ?", jobhealthruntime.JobHealthCutoverExtensionKey, extensions.CutoverPhaseRollbackReconciling).
			Updates(map[string]any{
				"phase": extensions.CutoverPhaseLegacyActive, "state_owner": extensions.CutoverOwnerLegacy,
				"notification_mode": extensions.CutoverNotificationLegacy, "last_error": "",
				"version": gorm.Expr("version + 1"), "updated_at": time.Now().UTC(),
			})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return fmt.Errorf("rollback recovery lost the cutover row")
		}
		return tx.Create(&models.ExtensionCutoverEvent{
			ExtensionKey: jobhealthruntime.JobHealthCutoverExtensionKey, CutoverID: control.CutoverID,
			Action: "rollback_recovered", FromPhase: extensions.CutoverPhaseRollbackReconciling,
			ToPhase: extensions.CutoverPhaseLegacyActive, Actor: "startup-recovery",
			Details: models.JSONB{"reconcile": reconcile, "notifications": "suppressed"},
		}).Error
	}); err != nil {
		return restoreStuckRollbackToSafeExtension(ctx, control, err)
	}
	return nil
}

func restoreStuckRollbackToSafeExtension(ctx context.Context, control models.ExtensionCutover, cause error) error {
	message := cause.Error()
	if err := updateJobHealthTaskModeAndDryRun(jobhealthruntime.JobHealthCutoverExtensionKey, extensions.ExecutionModeActive, true, extensions.CutoverPhaseExtensionStateActiveNotificationDry); err != nil {
		message += "; task recovery failed: " + err.Error()
	}
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		updated := tx.Model(&models.ExtensionCutover{}).
			Where("extension_key = ? AND phase = ?", jobhealthruntime.JobHealthCutoverExtensionKey, extensions.CutoverPhaseRollbackReconciling).
			Updates(map[string]any{
				"phase":       extensions.CutoverPhaseExtensionStateActiveNotificationDry,
				"state_owner": extensions.CutoverOwnerExtension, "notification_mode": extensions.CutoverNotificationDryRun,
				"last_error": message, "version": gorm.Expr("version + 1"), "updated_at": time.Now().UTC(),
			})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return fmt.Errorf("rollback recovery lost the cutover row")
		}
		return tx.Create(&models.ExtensionCutoverEvent{
			ExtensionKey: jobhealthruntime.JobHealthCutoverExtensionKey, CutoverID: control.CutoverID,
			Action: "rollback_recovery_failed", FromPhase: extensions.CutoverPhaseRollbackReconciling,
			ToPhase: extensions.CutoverPhaseExtensionStateActiveNotificationDry, Actor: "startup-recovery",
			Details: models.JSONB{"error": message, "notifications": "suppressed"},
		}).Error
	})
	if err != nil {
		return err
	}
	return cause
}

func loadExtensionCutoverView(ctx context.Context, key string) (extensionCutoverView, error) {
	view := extensionCutoverView{Supported: key == jobhealthruntime.JobHealthCutoverExtensionKey, ExtensionKey: key, Events: []models.ExtensionCutoverEvent{}}
	task, err := loadExtensionCutoverTask(key)
	if err != nil {
		return view, err
	}
	if task != nil {
		mode, parseErr := extensions.ParseExecutionMode(taskSectionString(task.Config, "execution_mode", "legacy"))
		if parseErr != nil {
			return view, parseErr
		}
		view.CurrentMode = mode.String()
	}
	if database.DB == nil {
		return view, nil
	}
	control, found, err := jobhealthruntime.CutoverControl(ctx, database.DB, key)
	if err != nil {
		return view, err
	}
	if found {
		view.Control = &control
		view.Gate = control.GateSnapshot
		_ = database.DB.WithContext(ctx).Where("extension_key = ? AND cutover_id = ?", key, control.CutoverID).Order("created_at ASC, id ASC").Limit(200).Find(&view.Events).Error
	}
	return view, nil
}

func loadExtensionCutoverTask(key string) (*ScheduledTaskView, error) {
	registration, ok := builtin.NewManagementRegistry().Get(key)
	if !ok || registration.Binding == nil || registration.Binding.Kind != extensions.ExecutionBindingScheduledTask {
		return nil, nil
	}
	tasks, err := loadScheduledTaskViews()
	if err != nil {
		return nil, err
	}
	for index := range tasks {
		if tasks[index].Key == registration.Binding.Key {
			return &tasks[index], nil
		}
	}
	return nil, nil
}

func prepareBootstrapControl(ctx context.Context, task *ScheduledTaskView, report jobhealthruntime.JobHealthBootstrapReport, actor string) (models.ExtensionCutover, error) {
	if database.DB == nil {
		return models.ExtensionCutover{}, fmt.Errorf("database is unavailable")
	}
	var control models.ExtensionCutover
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.ExtensionCutover
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("extension_key = ?", jobhealthruntime.JobHealthCutoverExtensionKey).First(&existing).Error
		if err == nil {
			if existing.StateOwner != extensions.CutoverOwnerLegacy || (existing.Phase != extensions.CutoverPhaseLegacyActive && existing.Phase != extensions.CutoverPhaseBootstrapApplied) {
				return fmt.Errorf("cutover is already in phase %s", existing.Phase)
			}
			if existing.Phase == extensions.CutoverPhaseLegacyActive {
				// A rebase has already created the current generation while the
				// legacy owner remained active. The subsequent ordinary bootstrap
				// call must validate/adopt that generation, not silently create a
				// second cutover identity.
				if strings.TrimSpace(existing.StateGeneration) != "" {
					report.CutoverID = existing.CutoverID
				}
				existing.CutoverID = report.CutoverID
				existing.TaskKey = task.Key
				existing.Phase = extensions.CutoverPhaseBootstrapApplied
				existing.StateOwner = extensions.CutoverOwnerLegacy
				existing.NotificationMode = extensions.CutoverNotificationLegacy
				existing.BootstrapVersion = jobhealthruntime.JobHealthBootstrapVersion
				if strings.TrimSpace(existing.StateGeneration) == "" {
					existing.StateGeneration = report.StateGeneration
					existing.BaselineHash = report.BaselineHash
					startedAt := time.Now().UTC()
					existing.GenerationStartedAt = &startedAt
				}
				existing.Version++
				existing.LegacyStateSnapshot = cutoverReportJSON(report)
				existing.ExtensionStateSnapshot = bootstrapExtensionSnapshot(report)
				existing.ConfigSnapshot = cutoverTaskSnapshot(task)
				existing.GateSnapshot = models.JSONB{}
				existing.LastError = ""
				existing.UpdatedAt = time.Now().UTC()
				if err := tx.Save(&existing).Error; err != nil {
					return err
				}
				control = existing
				return tx.Create(&models.ExtensionCutoverEvent{ExtensionKey: existing.ExtensionKey, CutoverID: existing.CutoverID, Action: "bootstrap_prepare", FromPhase: extensions.CutoverPhaseLegacyActive, ToPhase: existing.Phase, Actor: actor, Details: models.JSONB{"mapped": report.MappedObjectCount, "reopened": true}}).Error
			}
			control = existing
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		control = models.ExtensionCutover{
			ExtensionKey: jobhealthruntime.JobHealthCutoverExtensionKey, TaskKey: task.Key,
			CutoverID: report.CutoverID, Phase: extensions.CutoverPhaseBootstrapApplied,
			StateOwner: extensions.CutoverOwnerLegacy, NotificationMode: extensions.CutoverNotificationLegacy,
			BootstrapVersion: jobhealthruntime.JobHealthBootstrapVersion, StateGeneration: report.StateGeneration, BaselineHash: report.BaselineHash, Version: 1,
			LegacyStateSnapshot: cutoverReportJSON(report), ExtensionStateSnapshot: bootstrapExtensionSnapshot(report),
			ConfigSnapshot: cutoverTaskSnapshot(task), GateSnapshot: models.JSONB{},
		}
		startedAt := time.Now().UTC()
		control.GenerationStartedAt = &startedAt
		if err := tx.Create(&control).Error; err != nil {
			return err
		}
		return tx.Create(&models.ExtensionCutoverEvent{ExtensionKey: control.ExtensionKey, CutoverID: control.CutoverID, Action: "bootstrap_prepare", FromPhase: extensions.CutoverPhaseLegacyActive, ToPhase: control.Phase, Actor: actor, Details: models.JSONB{"mapped": report.MappedObjectCount}}).Error
	})
	return control, err
}

func changeJobHealthCutoverPhase(c *gin.Context, target string) error {
	key := jobhealthruntime.JobHealthCutoverExtensionKey
	task, err := loadExtensionCutoverTask(key)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return err
	}
	if task == nil {
		err = fmt.Errorf("extension task is not configured")
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
		return err
	}
	control, found, err := jobhealthruntime.CutoverControl(c.Request.Context(), database.DB, key)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return err
	}
	if !found || control.Phase != extensions.CutoverPhaseBootstrapApplied || control.StateOwner != extensions.CutoverOwnerLegacy {
		err = fmt.Errorf("state takeover requires BOOTSTRAP_APPLIED with legacy ownership")
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return err
	}
	if reason, guardErr := extensionModeChangeBlockReason(c.Request.Context(), task); guardErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": guardErr.Error()})
		return guardErr
	} else if reason != "" {
		err = fmt.Errorf("%s", reason)
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return err
	}
	if err := updateJobHealthTaskModeAndDryRun(key, extensions.ExecutionModeActive, true, target); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return err
	}
	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		updates := map[string]any{"phase": target, "state_owner": extensions.CutoverOwnerExtension, "notification_mode": extensions.CutoverNotificationDryRun, "version": gorm.Expr("version + 1"), "last_error": "", "updated_at": time.Now().UTC()}
		updated := tx.Model(&models.ExtensionCutover{}).Where("extension_key = ? AND phase = ? AND state_owner = ?", key, extensions.CutoverPhaseBootstrapApplied, extensions.CutoverOwnerLegacy).Updates(updates)
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return fmt.Errorf("cutover ownership changed while claiming extension state")
		}
		var current models.ExtensionCutover
		if err := tx.Where("extension_key = ?", key).First(&current).Error; err != nil {
			return err
		}
		return tx.Create(&models.ExtensionCutoverEvent{ExtensionKey: key, CutoverID: current.CutoverID, Action: "state_claim", FromPhase: extensions.CutoverPhaseBootstrapApplied, ToPhase: target, Actor: c.GetString("username"), Details: models.JSONB{"notification_mode": extensions.CutoverNotificationDryRun}}).Error
	}); err != nil {
		// The package file has already been changed. Restore it before exposing
		// an error; no task can run outside the persisted ownership fence.
		_ = restoreCutoverTaskConfig(key, control.ConfigSnapshot)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "persist state ownership failed"})
		return err
	}
	middleware.SetAuditMessage(c, fmt.Sprintf("extension=%s state_owner=extension notification=dry_run", key))
	c.JSON(http.StatusOK, gin.H{"phase": target, "state_owner": extensions.CutoverOwnerExtension, "notification_mode": extensions.CutoverNotificationDryRun, "sender": "disabled"})
	return nil
}

func updateJobHealthTaskModeAndDryRun(key string, mode extensions.ExecutionMode, dryRun bool, phase string) error {
	taskKey, err := extensionScheduledTaskBindingKey(key)
	if err != nil {
		return err
	}
	scheduledTaskConfigMu.Lock()
	defer scheduledTaskConfigMu.Unlock()
	items, err := loadScheduledTaskPackageFile()
	if err != nil {
		return err
	}
	tasks, err := loadScheduledTaskViews()
	if err != nil {
		return err
	}
	var task *ScheduledTaskView
	for index := range tasks {
		if tasks[index].Key == taskKey {
			candidate := tasks[index]
			task = &candidate
			break
		}
	}
	if task == nil {
		return fmt.Errorf("job health scheduled task is not configured")
	}
	previous := append([]TaskUpdateRequest(nil), items...)
	updated := false
	for index := range items {
		if items[index].Key != task.Key {
			continue
		}
		config := cloneTaskConfig(items[index].Config)
		config["execution_mode"] = mode.String()
		policy := taskSection(config, "policy")
		if policy == nil {
			policy = models.JSONB{}
		}
		policy["dry_run"] = dryRun
		config["policy"] = policy
		config["cutover_phase"] = phase
		req := items[index]
		req.Config = config
		normalized, normalizeErr := taskFromRequest(req, task)
		if normalizeErr != nil {
			return normalizeErr
		}
		items[index] = taskPackageItem(normalized)
		updated = true
		break
	}
	if !updated {
		return fmt.Errorf("job health task package item is not configured")
	}
	if err := saveScheduledTaskPackageFile(items); err != nil {
		return err
	}
	if err := syncScheduledTaskStateFromPackage(items); err != nil {
		_ = saveScheduledTaskPackageFile(previous)
		_ = syncScheduledTaskStateFromPackage(previous)
		return err
	}
	return nil
}

func restoreCutoverTaskConfig(key string, snapshot models.JSONB) error {
	return restoreCutoverTaskSnapshot(key, snapshot)
}

func restoreCutoverTaskSnapshot(key string, snapshot models.JSONB) error {
	taskKey, err := extensionScheduledTaskBindingKey(key)
	if err != nil {
		return err
	}
	config := jobHealthCutoverJSON(snapshot["config"])
	if len(config) == 0 {
		return fmt.Errorf("cutover config snapshot is empty")
	}
	scheduledTaskConfigMu.Lock()
	defer scheduledTaskConfigMu.Unlock()
	items, err := loadScheduledTaskPackageFile()
	if err != nil {
		return err
	}
	previous := append([]TaskUpdateRequest(nil), items...)
	for index := range items {
		if items[index].Key != taskKey {
			continue
		}
		req := items[index]
		req.Config = config
		if enabled, ok := snapshot["enabled"].(bool); ok {
			req.Enabled = enabled
		}
		if interval := jobHealthCutoverInt64(snapshot["interval_seconds"]); interval > 0 {
			req.IntervalSeconds = int(interval)
		}
		task, taskErr := taskFromRequest(req, nil)
		if taskErr != nil {
			return taskErr
		}
		items[index] = taskPackageItem(task)
		if err := saveScheduledTaskPackageFile(items); err != nil {
			return err
		}
		if err := syncScheduledTaskStateFromPackage(items); err != nil {
			_ = saveScheduledTaskPackageFile(previous)
			_ = syncScheduledTaskStateFromPackage(previous)
			return err
		}
		return nil
	}
	return fmt.Errorf("job health task package item is not configured")
}

func extensionScheduledTaskBindingKey(key string) (string, error) {
	registration, ok := builtin.NewManagementRegistry().Get(strings.TrimSpace(key))
	if !ok || registration.Binding == nil || registration.Binding.Kind != extensions.ExecutionBindingScheduledTask {
		return "", fmt.Errorf("extension %s has no scheduled task binding", key)
	}
	if strings.TrimSpace(registration.Binding.Key) == "" {
		return "", fmt.Errorf("extension %s scheduled task binding is empty", key)
	}
	return registration.Binding.Key, nil
}

func cutoverTaskSnapshot(task *ScheduledTaskView) models.JSONB {
	return models.JSONB{"key": task.Key, "name": task.Name, "type": task.Type, "enabled": task.Enabled, "interval_seconds": task.IntervalSeconds, "config": cloneTaskConfig(task.Config)}
}

func cutoverReportJSON(report any) models.JSONB {
	data, err := json.Marshal(report)
	if err != nil {
		return models.JSONB{"serialization_error": err.Error()}
	}
	var result models.JSONB
	if err := json.Unmarshal(data, &result); err != nil {
		return models.JSONB{"serialization_error": err.Error()}
	}
	return result
}

func bootstrapExtensionSnapshot(report jobhealthruntime.JobHealthBootstrapReport) models.JSONB {
	return models.JSONB{"active": report.ProjectedActiveCount, "resolved": report.ProjectedResolvedCount, "cooldown": report.ProjectedCooldownCount, "objects": report.MappedObjectCount}
}

func appendCutoverEvent(ctx context.Context, control models.ExtensionCutover, action, from, to, actor string, details models.JSONB) error {
	if database.DB == nil {
		return fmt.Errorf("database is unavailable")
	}
	return database.DB.WithContext(ctx).Create(&models.ExtensionCutoverEvent{ExtensionKey: control.ExtensionKey, CutoverID: control.CutoverID, Action: action, FromPhase: from, ToPhase: to, Actor: actor, Details: details}).Error
}

func jobHealthCutoverGate(ctx context.Context, now time.Time) (models.JSONB, error) {
	const requiredHealthyCycles = 5
	gate := models.JSONB{"eligible": false, "extension_key": jobhealthruntime.JobHealthCutoverExtensionKey, "comparison_phase": extensions.ShadowComparisonPhasePreSend}
	if database.DB == nil {
		gate["reason"] = "database_unavailable"
		return gate, nil
	}
	control, controlFound, controlErr := jobhealthruntime.CutoverControl(ctx, database.DB, jobhealthruntime.JobHealthCutoverExtensionKey)
	if controlErr != nil {
		return gate, controlErr
	}
	if !controlFound {
		gate["reason"] = "CUTOVER_CONTROL_MISSING"
		gate["runtime_equivalence_blockers"] = []string{"CUTOVER_CONTROL_MISSING"}
		return gate, nil
	}
	gate["cutover_id"] = control.CutoverID
	gate["state_generation"] = control.StateGeneration
	gate["baseline_hash"] = control.BaselineHash
	if control.GenerationStartedAt != nil {
		gate["generation_started_at"] = control.GenerationStartedAt.UTC()
	}

	// The generation is created before Stage A starts, and its validation
	// history may contain bootstrap/rehearsal rows from an earlier owner
	// phase.  The current health window must start at the state-ownership
	// claim for this cutover, otherwise an old failed/empty cycle can keep a
	// later, healthy Stage A run blocked forever.  Keep the generation start
	// as a backwards-compatible fallback for records created before the claim
	// audit event was introduced.
	healthWindowStart := control.GenerationStartedAt
	healthWindowSource := "generation_started_at"
	var stageAClaim models.ExtensionCutoverEvent
	stageAClaimErr := database.DB.WithContext(ctx).
		Where("extension_key = ? AND cutover_id = ? AND action = ? AND to_phase = ?",
			jobhealthruntime.JobHealthCutoverExtensionKey,
			control.CutoverID,
			"state_claim",
			extensions.CutoverPhaseExtensionStateActiveNotificationDry).
		Order("created_at DESC, id DESC").
		First(&stageAClaim).Error
	if stageAClaimErr != nil && !errors.Is(stageAClaimErr, gorm.ErrRecordNotFound) {
		return gate, stageAClaimErr
	}
	if stageAClaimErr == nil {
		claimAt := stageAClaim.CreatedAt.UTC()
		healthWindowStart = &claimAt
		healthWindowSource = "stage_a_state_claim"
		gate["stage_a_started_at"] = claimAt
	}
	if healthWindowStart != nil {
		gate["health_window_started_at"] = healthWindowStart.UTC()
	}
	gate["health_window_source"] = healthWindowSource
	var rows []models.ExtensionShadowValidation
	validationQuery := database.DB.WithContext(ctx).Where("extension_key = ? AND comparison_phase = ?", jobhealthruntime.JobHealthCutoverExtensionKey, extensions.ShadowComparisonPhasePreSend)
	if healthWindowStart != nil {
		validationQuery = validationQuery.Where("compared_at >= ?", healthWindowStart.UTC())
	}
	if err := validationQuery.Order("compared_at DESC, id DESC").Limit(100).Find(&rows).Error; err != nil {
		return gate, err
	}
	blocked := []string{}
	if strings.TrimSpace(control.StateGeneration) == "" || strings.TrimSpace(control.BaselineHash) == "" || control.GenerationStartedAt == nil {
		blocked = append(blocked, "GENERATION_NOT_INITIALIZED")
	}
	cyclesByCluster := map[uint][]models.ExtensionShadowValidation{}
	seenCycles := map[uint]map[string]struct{}{}
	for _, row := range rows {
		if seenCycles[row.ClusterID] == nil {
			seenCycles[row.ClusterID] = map[string]struct{}{}
		}
		cycleKey := strings.TrimSpace(row.EvaluationID)
		if cycleKey == "" {
			cycleKey = row.ComparedAt.UTC().Format(time.RFC3339Nano)
		}
		if _, exists := seenCycles[row.ClusterID][cycleKey]; exists {
			continue
		}
		seenCycles[row.ClusterID][cycleKey] = struct{}{}
		cyclesByCluster[row.ClusterID] = append(cyclesByCluster[row.ClusterID], row)
	}
	gate["required_healthy_cycles"] = requiredHealthyCycles
	gate["observed_healthy_cycles_by_cluster"] = models.JSONB{}
	gate["healthy_cycles_by_cluster"] = models.JSONB{}
	for clusterID, clusterRows := range cyclesByCluster {
		gate["observed_healthy_cycles_by_cluster"].(models.JSONB)[fmt.Sprint(clusterID)] = len(clusterRows)
		consecutive := 0
		for _, row := range clusterRows {
			if !jobHealthShadowRowQualityFatal(row) && shadowMismatchTotal(row.MismatchCounts) == 0 && row.ShadowErrorCount == 0 && row.LegacyErrorCount == 0 {
				consecutive++
				if consecutive >= requiredHealthyCycles {
					break
				}
				continue
			}
			blocked = append(blocked, fmt.Sprintf("validation:%d", row.ID))
			// The window is a consecutive prefix from the newest execution. A
			// later healthy row cannot hide an intervening failed cycle.
			break
		}
		gate["healthy_cycles_by_cluster"].(models.JSONB)[fmt.Sprint(clusterID)] = consecutive
		if consecutive < requiredHealthyCycles {
			blocked = append(blocked, fmt.Sprintf("INSUFFICIENT_CONSECUTIVE_HEALTHY_WINDOW:cluster:%d", clusterID))
		}
	}
	gate["health_window_count"] = len(rows)
	var pendingClaims int64
	if err := database.DB.WithContext(ctx).Model(&models.ExtensionState{}).Where("extension_key = ? AND pending_claim_id <> ''", jobhealthruntime.JobHealthCutoverExtensionKey).Count(&pendingClaims).Error; err != nil {
		return gate, err
	}
	var pendingRetries int64
	if err := database.DB.WithContext(ctx).Model(&models.ExtensionState{}).Where("extension_key = ? AND next_retry_at IS NOT NULL AND next_retry_at > ?", jobhealthruntime.JobHealthCutoverExtensionKey, now.UTC()).Count(&pendingRetries).Error; err != nil {
		return gate, err
	}
	task, taskErr := loadExtensionCutoverTask(jobhealthruntime.JobHealthCutoverExtensionKey)
	if taskErr != nil {
		return gate, taskErr
	}
	if task == nil {
		gate["reason"] = "task_not_configured"
		return gate, nil
	}
	bootstrapReport, bootstrapErr := jobhealthruntime.BuildJobHealthBootstrapReport(ctx, database.DB, task.Config, now.UTC())
	if bootstrapErr != nil {
		return gate, bootstrapErr
	}
	provenance := models.JSONB{
		"confirmed_sent":     bootstrapReport.ActiveConfirmedSentCount,
		"confirmed_not_sent": bootstrapReport.ActiveConfirmedNotSentCount,
		"unknown":            bootstrapReport.ActiveUnknownProvenanceCount,
		"active_objects":     bootstrapReport.LegacyActiveCount,
	}
	gate["notification_provenance"] = provenance
	gate["unknown_notification_provenance_count"] = bootstrapReport.ActiveUnknownProvenanceCount
	gate["unknown_notification_provenance_objects"] = bootstrapReport.UnknownNotificationProvenanceObjects
	var outcomes []models.ExtensionNotificationOutcome
	if err := database.DB.WithContext(ctx).
		Where("extension_key = ? AND outcome_at >= ?", jobhealthruntime.JobHealthCutoverExtensionKey, now.UTC().Add(-24*time.Hour)).
		Order("outcome_at DESC, id DESC").Find(&outcomes).Error; err != nil {
		return gate, err
	}
	outcomeSafety := classifyJobHealthNotificationOutcomeSafety(outcomes, now.UTC())
	gate["validation_blockers"] = blocked
	gate["pending_claims"] = pendingClaims
	gate["pending_retries"] = pendingRetries
	gate["historical_notification_outcomes_24h"] = outcomeSafety.HistoricalCount
	gate["recent_notification_failures"] = outcomeSafety.UnresolvedFailureCount
	gate["pending_notification_retries"] = outcomeSafety.PendingRetryCount
	gate["in_flight_notification_count"] = outcomeSafety.InFlightCount
	gate["unknown_delivery_result_count"] = outcomeSafety.UnknownDeliveryResultCount
	gate["terminal_failed_notification_count"] = outcomeSafety.TerminalFailureCount
	gate["terminal_failed_notification_keys"] = outcomeSafety.TerminalFailureKeys
	gate["notification_outcome_blockers"] = outcomeSafety.Blockers

	runtimeBlockers := append([]string(nil), blocked...)
	migrationSafetyBlockers := []string{}
	if bootstrapReport.ActiveUnknownProvenanceCount > 0 {
		migrationSafetyBlockers = append(migrationSafetyBlockers, fmt.Sprintf("unknown_notification_provenance:%d", bootstrapReport.ActiveUnknownProvenanceCount))
	}
	if pendingClaims > 0 {
		migrationSafetyBlockers = append(migrationSafetyBlockers, fmt.Sprintf("active_claims:%d", pendingClaims))
	}
	if pendingRetries > 0 {
		migrationSafetyBlockers = append(migrationSafetyBlockers, fmt.Sprintf("state_pending_retries:%d", pendingRetries))
	}
	migrationSafetyBlockers = append(migrationSafetyBlockers, outcomeSafety.Blockers...)
	gate["runtime_equivalence_blockers"] = runtimeBlockers
	gate["migration_safety_blockers"] = migrationSafetyBlockers
	if len(runtimeBlockers) > 0 || len(migrationSafetyBlockers) > 0 {
		if len(runtimeBlockers) > 0 {
			gate["reason"] = "RUNTIME_EQUIVALENCE_BLOCKED"
		} else {
			gate["reason"] = "MIGRATION_SAFETY_BLOCKED"
		}
		return gate, nil
	}
	gate["eligible"] = true
	gate["reason"] = "PASS"
	return gate, nil
}

func jobHealthShadowRowQualityFatal(row models.ExtensionShadowValidation) bool {
	if row.ClusterFatalDataCount > 0 || row.ClusterFatalQueryCount > 0 {
		return true
	}
	// Rows written before object-scoped quality fields were introduced remain
	// conservative until a newer row establishes their scope.
	if row.PartialDataCount > 0 && row.ObjectPartialDataCount == 0 && row.ClusterDegradedCount == 0 {
		return true
	}
	if row.QueryFailureCount > 0 && row.ObjectQueryFailureCount == 0 {
		return true
	}
	return false
}

type jobHealthNotificationOutcomeSafety struct {
	HistoricalCount            int
	UnresolvedFailureCount     int
	TerminalFailureCount       int
	TerminalFailureKeys        []string
	PendingRetryCount          int
	InFlightCount              int
	UnknownDeliveryResultCount int
	Blockers                   []string
}

// classifyJobHealthNotificationOutcomeSafety distinguishes a historical
// outcome from an unresolved side effect. Dry-run rows and failures followed
// by a later successful row are diagnostic history, not current cutover
// blockers. The latest outcome for each idempotency key is the comparable
// delivery state.
func classifyJobHealthNotificationOutcomeSafety(rows []models.ExtensionNotificationOutcome, now time.Time) jobHealthNotificationOutcomeSafety {
	result := jobHealthNotificationOutcomeSafety{HistoricalCount: len(rows), TerminalFailureKeys: []string{}, Blockers: []string{}}
	latest := map[string]models.ExtensionNotificationOutcome{}
	for _, row := range rows {
		key := strings.TrimSpace(row.IdempotencyKey)
		if key == "" {
			key = fmt.Sprintf("outcome:%d", row.ID)
		}
		if _, exists := latest[key]; !exists {
			latest[key] = row
		}
	}
	for key, row := range latest {
		status := strings.ToLower(strings.TrimSpace(row.DeliveryStatus))
		preparation := strings.ToLower(strings.TrimSpace(row.PreparationStatus))
		if row.NextRetryAt != nil && row.NextRetryAt.After(now) {
			result.PendingRetryCount++
			result.Blockers = append(result.Blockers, "pending_notification_retry:"+key)
			continue
		}
		if row.SenderCalled {
			switch status {
			case "success":
				continue
			case "pending", "processing", "in_flight", "queued":
				result.InFlightCount++
				result.Blockers = append(result.Blockers, "in_flight_notification:"+key)
			case "":
				result.UnknownDeliveryResultCount++
				result.Blockers = append(result.Blockers, "unknown_delivery_result:"+key)
			case "failed", "error", "failure":
				// A failed sender attempt with no future retry is a terminal
				// historical side effect, not an unresolved delivery risk. The
				// original outcome remains queryable and a new retry attempt will
				// create a fresh outcome which can block the next gate evaluation.
				// A future retry is handled above, before this switch.
				result.TerminalFailureCount++
				result.TerminalFailureKeys = append(result.TerminalFailureKeys, key)
			default:
				result.UnresolvedFailureCount++
				result.Blockers = append(result.Blockers, "unresolved_sender_failure:"+key)
			}
			continue
		}
		if status == "dry_run" || (preparation == "success" && status == "success") {
			continue
		}
		if preparation == "success" && status == "" {
			result.UnknownDeliveryResultCount++
			result.Blockers = append(result.Blockers, "unknown_delivery_result:"+key)
			continue
		}
		if status == "failed" || status == "error" || status == "failure" {
			// Preparation failures with no retry have no external delivery
			// side effect. Keep them in the outcome history, but do not let a
			// permanently old failure block a future cutover.
			result.TerminalFailureCount++
			result.TerminalFailureKeys = append(result.TerminalFailureKeys, key)
			continue
		}
		result.UnresolvedFailureCount++
		result.Blockers = append(result.Blockers, "unresolved_preparation_failure:"+key)
	}
	sort.Strings(result.TerminalFailureKeys)
	sort.Strings(result.Blockers)
	return result
}

func jobHealthModeTransitionBlockReason(ctx context.Context, key string, requested extensions.ExecutionMode) (string, error) {
	if key != jobhealthruntime.JobHealthCutoverExtensionKey {
		return "", nil
	}
	if requested == extensions.ExecutionModeActive {
		return "Job Health active mode must be claimed through the audited cutover state endpoint", nil
	}
	control, found, err := jobhealthruntime.CutoverControl(ctx, database.DB, key)
	if err != nil {
		return "", err
	}
	if requested == extensions.ExecutionModeActive {
		if !found {
			return "active mode requires a completed Job Health state bootstrap and ownership claim", nil
		}
		if control.StateOwner != extensions.CutoverOwnerExtension || (control.Phase != extensions.CutoverPhaseExtensionStateActiveNotificationDry && control.Phase != extensions.CutoverPhaseExtensionFullActive) {
			return "active mode requires the Extension State ownership stage; use the cutover state endpoint", nil
		}
	}
	if found && control.StateOwner == extensions.CutoverOwnerExtension && requested != extensions.ExecutionModeActive {
		return "extension owns live Job Health state; use cutover rollback to reconcile before returning to legacy", nil
	}
	return "", nil
}

func shadowMismatchTotal(value models.JSONB) int64 {
	var total int64
	for _, raw := range value {
		total += jobHealthCutoverInt64(raw)
	}
	return total
}

func jobHealthCutoverJSON(raw any) models.JSONB {
	switch value := raw.(type) {
	case models.JSONB:
		return value
	case map[string]any:
		return models.JSONB(value)
	default:
		return models.JSONB{}
	}
}

func jobHealthCutoverInt64(raw any) int64 {
	switch value := raw.(type) {
	case int:
		return int64(value)
	case int64:
		return value
	case float64:
		return int64(value)
	case float32:
		return int64(value)
	case string:
		var parsed int64
		if _, err := fmt.Sscanf(strings.TrimSpace(value), "%d", &parsed); err == nil {
			return parsed
		}
	}
	return 0
}
