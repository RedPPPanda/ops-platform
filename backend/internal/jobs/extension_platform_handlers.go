package jobs

// The Extension Platform API is intentionally a thin management facade over
// the existing extension_evaluation scheduled tasks. It exposes a safe,
// provider-aware form without exposing PromQL, notification credentials, or
// the state/dedup implementation.

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/extensions/builtin"
	"ops-platform/backend/internal/middleware"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type extensionPlatformItem struct {
	Key                      string                             `json:"key"`
	Name                     string                             `json:"name"`
	Version                  string                             `json:"version"`
	Capabilities             []string                           `json:"capabilities,omitempty"`
	Dependencies             []string                           `json:"dependencies,omitempty"`
	EditorMode               string                             `json:"editor_mode"`
	ConfigEditor             string                             `json:"config_editor,omitempty"`
	UICapabilities           extensions.ExtensionUICapabilities `json:"ui"`
	ExecutionBinding         *extensions.ExecutionBinding       `json:"execution_binding,omitempty"`
	TaskID                   uint                               `json:"task_id"`
	TaskType                 string                             `json:"task_type"`
	Provider                 string                             `json:"provider"`
	RuntimeType              string                             `json:"runtime_type"`
	Enabled                  bool                               `json:"enabled"`
	Cluster                  string                             `json:"cluster"`
	IntervalSeconds          int                                `json:"interval_seconds"`
	CurrentMode              string                             `json:"current_mode"`
	ShadowEnabled            bool                               `json:"shadow_enabled"`
	NotificationFailureCount int64                              `json:"notification_failure_count"`
	UpdatedAt                *time.Time                         `json:"updated_at,omitempty"`
	RulePreview              *extensionRulePreview              `json:"rule_preview,omitempty"`
	Config                   extensionPlatformConfigView        `json:"config"`
	RuntimeStatus            extensionPlatformRuntimeStatus     `json:"runtime"`
}

type extensionRulePreview struct {
	ContractVersion string                          `json:"contract_version"`
	Key             string                          `json:"key"`
	Name            string                          `json:"name"`
	ExtensionKey    string                          `json:"extension_key"`
	ObjectType      string                          `json:"object_type"`
	Enabled         bool                            `json:"enabled"`
	Conditions      []extensionRuleConditionPreview `json:"conditions"`
}

type extensionRuleConditionPreview struct {
	MetricKey string `json:"metric_key"`
	Operator  string `json:"operator"`
	Value     any    `json:"value"`
}

type extensionPlatformConfigView struct {
	Current models.JSONB            `json:"current"`
	Default models.JSONB            `json:"default"`
	Schema  extensions.ConfigSchema `json:"schema"`
}

type extensionPlatformRuntimeStatus struct {
	Enabled              bool         `json:"enabled"`
	Cluster              string       `json:"cluster"`
	Status               string       `json:"status"`
	LastStartedAt        *time.Time   `json:"last_started_at,omitempty"`
	LastFinishedAt       *time.Time   `json:"last_finished_at,omitempty"`
	NextExpectedAt       *time.Time   `json:"next_expected_at,omitempty"`
	LastDurationMS       int64        `json:"last_duration_ms"`
	LastMessage          string       `json:"last_message"`
	LastError            string       `json:"last_error"`
	RunCount             int64        `json:"run_count"`
	FailCount            int64        `json:"fail_count"`
	ObservationCount     *int64       `json:"observation_count,omitempty"`
	ActiveStateCount     int64        `json:"active_state_count"`
	FiringStateCount     int64        `json:"firing_state_count"`
	PartialDataCount     int64        `json:"partial_data_count"`
	QueryFailureCount    int64        `json:"query_failure_count"`
	CurrentUserCount     *int64       `json:"current_user_count,omitempty"`
	CurrentRunningJobCnt *int64       `json:"current_running_job_count,omitempty"`
	RiskJobCount         *int64       `json:"risk_job_count,omitempty"`
	SuppressedCount      *int64       `json:"suppressed_count,omitempty"`
	LastDetails          models.JSONB `json:"last_details,omitempty"`
}

type extensionConfigUpdateRequest struct {
	Config models.JSONB `json:"config" binding:"required"`
}

type extensionModeUpdateRequest struct {
	Mode string `json:"mode" binding:"required"`
}

type extensionNotificationOutcomeView struct {
	ID                 uint       `json:"id"`
	Time               time.Time  `json:"time"`
	ExtensionKey       string     `json:"extension_key"`
	RuleKey            string     `json:"rule_key"`
	ComparisonPhase    string     `json:"comparison_phase"`
	ClusterID          uint       `json:"cluster_id"`
	UserOrObject       string     `json:"user_or_object"`
	ObjectKeys         []string   `json:"object_keys,omitempty"`
	PreparationStatus  string     `json:"preparation_status"`
	SenderCalled       bool       `json:"sender_called"`
	HTTPStatus         int        `json:"http_status"`
	DeliveryStatus     string     `json:"delivery_status"`
	LastError          string     `json:"last_error"`
	NextRetryAt        *time.Time `json:"next_retry_at,omitempty"`
	LastNotificationAt *time.Time `json:"last_notification_at,omitempty"`
	Fingerprint        string     `json:"fingerprint"`
	RetryStatus        string     `json:"retry_status"`
	ProviderError      string     `json:"provider_error,omitempty"`
	ResponseBody       string     `json:"response_body,omitempty"`
	NotificationSeq    int64      `json:"notification_sequence"`
}

func ListExtensions(c *gin.Context) {
	items, err := loadExtensionPlatformItems(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func GetExtension(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	registry := builtin.NewManagementRegistry()
	if _, ok := registry.Get(key); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension not found"})
		return
	}
	items, err := loadExtensionPlatformItems(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, item := range items {
		if item.Key == key {
			c.JSON(http.StatusOK, gin.H{"item": item})
			return
		}
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "extension task is not configured"})
}

func UpdateExtensionConfig(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	registry := builtin.NewManagementRegistry()
	registration, ok := registry.Get(key)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension not found"})
		return
	}
	if registration.Binding == nil || registration.Binding.Kind != extensions.ExecutionBindingScheduledTask {
		c.JSON(http.StatusBadRequest, gin.H{"error": "extension has no scheduled task configuration binding"})
		return
	}
	var request extensionConfigUpdateRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "config is required"})
		return
	}
	if err := registration.Management.ConfigSchema().ValidateConfig(request.Config); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	tasks, err := loadScheduledTaskViews()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load extension task failed"})
		return
	}
	var existing *ScheduledTaskView
	for index := range tasks {
		if tasks[index].Key == registration.Binding.Key {
			existing = &tasks[index]
			break
		}
	}
	if existing == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension task is not configured"})
		return
	}
	config, enabled, interval, err := registration.Management.ApplyConfig(existing.Config, existing.Enabled, existing.IntervalSeconds, request.Config)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	req := TaskUpdateRequest{
		Key: existing.Key, Name: existing.Name, Type: existing.Type, Enabled: enabled,
		IntervalSeconds: interval, Config: config,
	}
	_, err = mutateScheduledTaskPackage(func(items []TaskUpdateRequest) ([]TaskUpdateRequest, error) {
		for index := range items {
			if items[index].Key != existing.Key {
				continue
			}
			normalized, normalizeErr := taskFromRequest(req, existing)
			if normalizeErr != nil {
				return nil, normalizeErr
			}
			items[index] = taskPackageItem(normalized)
			return items, nil
		}
		return nil, fmt.Errorf("extension task is not configured")
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := syncScheduledTaskStateFromFile(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "sync extension task state failed"})
		return
	}
	items, err := loadExtensionPlatformItems(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	for _, item := range items {
		if item.Key == key {
			c.JSON(http.StatusOK, gin.H{"item": item})
			return
		}
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": "updated extension task could not be loaded"})
}

// UpdateExtensionMode is the only mode mutation entry point. The mode is
// stored beside the extension_evaluation task configuration so there is still
// one Scheduler task and one execution binding. It refuses a live task,
// durable notification claim, or pending retry; callers must retry after the
// current delivery lifecycle is quiescent.
func UpdateExtensionMode(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	registration, ok := builtin.NewManagementRegistry().Get(key)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension not found"})
		return
	}
	if registration.Binding == nil || registration.Binding.Kind != extensions.ExecutionBindingScheduledTask {
		c.JSON(http.StatusBadRequest, gin.H{"error": "extension has no scheduled task configuration binding"})
		return
	}
	var request extensionModeUpdateRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "mode is required"})
		return
	}
	requestedMode, err := extensions.ParseExecutionMode(request.Mode)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	scheduledTaskConfigMu.Lock()
	items, loadErr := loadScheduledTaskPackageFile()
	if loadErr != nil {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load extension task failed"})
		return
	}
	tasks, viewErr := loadScheduledTaskViews()
	if viewErr != nil {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load extension task state failed"})
		return
	}
	var task *ScheduledTaskView
	for index := range tasks {
		if tasks[index].Key == registration.Binding.Key {
			candidate := tasks[index]
			task = &candidate
			break
		}
	}
	if task == nil {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusNotFound, gin.H{"error": "extension task is not configured"})
		return
	}
	if task.Type != TaskExtensionEvaluation {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusBadRequest, gin.H{"error": "execution mode is supported only by extension_evaluation tasks"})
		return
	}
	currentMode, parseErr := extensions.ParseExecutionMode(taskSectionString(task.Config, "execution_mode", "legacy"))
	if parseErr != nil {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"error": parseErr.Error()})
		return
	}
	if currentMode == requestedMode {
		scheduledTaskConfigMu.Unlock()
		middleware.SetAuditMessage(c, fmt.Sprintf("extension=%s mode=%s unchanged", key, requestedMode))
		c.JSON(http.StatusOK, gin.H{"mode": requestedMode.String(), "previous_mode": currentMode.String(), "unchanged": true})
		return
	}
	if reason, guardErr := jobHealthModeTransitionBlockReason(c.Request.Context(), key, requestedMode); guardErr != nil {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "check cutover ownership failed"})
		return
	} else if reason != "" {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"error": reason})
		return
	}
	if reason, guardErr := extensionModeChangeBlockReason(c.Request.Context(), task); guardErr != nil {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "check extension mode change safety failed"})
		return
	} else if reason != "" {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusConflict, gin.H{"error": reason})
		return
	}

	previousItems := append([]TaskUpdateRequest(nil), items...)
	updated := false
	for index := range items {
		if items[index].Key != task.Key {
			continue
		}
		config := cloneTaskConfig(items[index].Config)
		config["execution_mode"] = requestedMode.String()
		req := items[index]
		req.Config = config
		normalized, normalizeErr := taskFromRequest(req, task)
		if normalizeErr != nil {
			scheduledTaskConfigMu.Unlock()
			c.JSON(http.StatusBadRequest, gin.H{"error": normalizeErr.Error()})
			return
		}
		items[index] = taskPackageItem(normalized)
		updated = true
		break
	}
	if !updated {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusNotFound, gin.H{"error": "extension task is not configured"})
		return
	}
	if saveErr := saveScheduledTaskPackageFile(items); saveErr != nil {
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "save extension mode failed"})
		return
	}
	if syncErr := syncScheduledTaskStateFromPackage(items); syncErr != nil {
		// The mode file is small and recoverable. Restore the exact previous
		// package if state synchronization rejects the new value.
		_ = saveScheduledTaskPackageFile(previousItems)
		_ = syncScheduledTaskStateFromPackage(previousItems)
		scheduledTaskConfigMu.Unlock()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "sync extension mode failed"})
		return
	}
	scheduledTaskConfigMu.Unlock()

	middleware.SetAuditMessage(c, fmt.Sprintf("extension=%s mode=%s->%s", key, currentMode, requestedMode))
	loaded, loadErr := loadExtensionPlatformItems(c)
	if loadErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load updated extension failed"})
		return
	}
	for _, item := range loaded {
		if item.Key == key {
			c.JSON(http.StatusOK, gin.H{"item": item, "previous_mode": currentMode.String()})
			return
		}
	}
	c.JSON(http.StatusInternalServerError, gin.H{"error": "updated extension could not be loaded"})
}

func extensionModeChangeBlockReason(ctx context.Context, task *ScheduledTaskView) (string, error) {
	if task == nil {
		return "scheduled task is not configured", nil
	}
	_, schedulerRunning := runningTasks.Load(task.Key)
	if database.DB == nil {
		return "database is unavailable; mode change is blocked", nil
	}
	var activeClaims int64
	if err := database.DB.WithContext(ctx).Model(&models.ExtensionState{}).
		Where("extension_key = ? AND pending_claim_id <> ''", taskSectionString(task.Config, "extension_key", "")).Count(&activeClaims).Error; err != nil {
		return "", err
	}
	if activeClaims > 0 {
		return "extension has pending notification claim(s); wait for delivery to settle before changing mode", nil
	}
	var pendingRetries int64
	if err := database.DB.WithContext(ctx).Model(&models.ExtensionState{}).
		Where("extension_key = ? AND next_retry_at IS NOT NULL", taskSectionString(task.Config, "extension_key", "")).Count(&pendingRetries).Error; err != nil {
		return "", err
	}
	if reason := extensionModeRuntimeBlockReason(*task, schedulerRunning, activeClaims, pendingRetries); reason != "" {
		return reason, nil
	}
	return "", nil
}

func extensionModeRuntimeBlockReason(task ScheduledTaskView, schedulerRunning bool, activeClaims, pendingRetries int64) string {
	if task.Status == "running" {
		return "extension task is running; wait for it to finish before changing mode"
	}
	if schedulerRunning {
		return "extension task has an active scheduler claim; wait for it to finish before changing mode"
	}
	if activeClaims > 0 {
		return "extension has pending notification claim(s); wait for delivery to settle before changing mode"
	}
	if pendingRetries > 0 {
		return "extension has pending notification retry state; wait for retry to settle before changing mode"
	}
	return ""
}

func ListExtensionNotificationOutcomes(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	if _, ok := builtin.NewManagementRegistry().Get(key); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension not found"})
		return
	}
	query := database.DB.WithContext(c.Request.Context()).Model(&models.ExtensionNotificationOutcome{}).Where("extension_key = ?", key)
	if raw := strings.TrimSpace(c.Query("cluster_id")); raw != "" {
		clusterID, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || clusterID > uint64(^uint(0)) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "cluster_id must be a non-negative integer"})
			return
		}
		query = query.Where("cluster_id = ?", uint(clusterID))
	}
	if user := strings.TrimSpace(c.Query("user")); user != "" {
		query = query.Where("group_key ILIKE ?", "%"+user+"%")
	}
	status := strings.ToLower(strings.TrimSpace(c.Query("status")))
	switch status {
	case "success":
		query = query.Where("delivery_status = ?", "success")
	case "failed":
		query = query.Where("delivery_status = ? OR preparation_status <> ?", "failed", "success")
	case "pending":
		query = query.Where("delivery_status = ? AND next_retry_at IS NOT NULL AND next_retry_at > ?", "failed", time.Now().UTC())
	case "429", "400":
		value, _ := strconv.Atoi(status)
		query = query.Where("provider_status = ?", value)
	}
	if raw := strings.TrimSpace(c.Query("http_status")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "http_status must be an integer"})
			return
		}
		query = query.Where("provider_status = ?", value)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count notification outcomes failed"})
		return
	}
	limit := 100
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			limit = parsed
		}
	}
	if limit < 1 {
		limit = 1
	}
	if limit > 500 {
		limit = 500
	}
	var rows []models.ExtensionNotificationOutcome
	if err := query.Order("outcome_at DESC, id DESC").Limit(limit).Find(&rows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load notification outcomes failed"})
		return
	}
	items := make([]extensionNotificationOutcomeView, 0, len(rows))
	for _, row := range rows {
		items = append(items, extensionNotificationOutcomeView{
			ID: row.ID, Time: row.OutcomeAt, ExtensionKey: row.ExtensionKey, RuleKey: row.RuleKey,
			ComparisonPhase: row.ComparisonPhase, ClusterID: row.ClusterID, UserOrObject: row.GroupKey,
			ObjectKeys: notificationOutcomeObjectKeys(row.FindingKeys), PreparationStatus: row.PreparationStatus,
			SenderCalled: row.SenderCalled, HTTPStatus: row.ProviderStatus, DeliveryStatus: row.DeliveryStatus,
			LastError: row.LastError, NextRetryAt: row.NextRetryAt, LastNotificationAt: row.LastNotificationAt,
			Fingerprint: row.IdempotencyKey, RetryStatus: notificationOutcomeRetryStatus(row),
			ProviderError: row.ProviderError, ResponseBody: row.ResponseBody, NotificationSeq: row.NotificationSequence,
		})
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "limit": limit})
}

// ListExtensionShadowState returns the latest projected state snapshots. The
// aggregate/gate remains the existing monitoring shadow-validation endpoint;
// this endpoint only exposes the phase-separated diagnostic state needed by
// the detail page.
func ListExtensionShadowState(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	if _, ok := builtin.NewManagementRegistry().Get(key); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension not found"})
		return
	}
	var rows []models.ExtensionState
	if err := database.DB.WithContext(c.Request.Context()).Where("extension_key = ?", extensions.StateShadowExtensionKey(key)).Order("updated_at DESC, id DESC").Limit(200).Find(&rows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load projected shadow state failed"})
		return
	}
	items := make([]models.JSONB, 0, len(rows))
	for _, row := range rows {
		items = append(items, models.JSONB{
			"cluster_id": row.ClusterID, "object_key": row.ObjectKey,
			"object_identity": row.Data["object_identity"], "comparison_phase": row.Data["comparison_phase"],
			"pre_send_state": row.Data["pre_send_state"], "projected_post_send_state": row.Data["projected_post_send_state"],
			"state": row.Data["state"], "mismatch": row.Data["mismatch"],
			"mismatch_categories": row.Data["mismatch_categories"], "compared_at": row.Data["compared_at"],
			"transition_reason": row.Data["transition_reason"],
		})
	}
	// Provider Shadow supplements (for example the Slurm node-risk Incident
	// projection) use the same durable extension_states table but a separate
	// shadow extension namespace. Expose them as a generic collection so the
	// platform detail page can inspect provider diagnostics without adding an
	// OOM-specific endpoint or changing the active State API.
	var supplementRows []models.ExtensionState
	if err := database.DB.WithContext(c.Request.Context()).Where("extension_key = ?", extensions.ShadowExtensionKey(key)).Order("updated_at DESC, id DESC").Limit(500).Find(&supplementRows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load shadow supplements failed"})
		return
	}
	supplements := make([]models.JSONB, 0)
	for _, row := range supplementRows {
		if value, ok := row.Data["shadow_supplement"].(bool); !ok || !value {
			continue
		}
		supplements = append(supplements, models.JSONB{
			"cluster_id": row.ClusterID, "object_type": row.ObjectType, "object_key": row.ObjectKey,
			"object_identity": row.Data["object_identity"], "supplement_key": row.Data["supplement_key"],
			"comparison_phase": row.Data["comparison_phase"], "supplement_data": row.Data["supplement_data"],
			"compared_at": row.Data["compared_at"], "updated_at": row.UpdatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"items": items, "total": len(items), "supplements": supplements,
		"note": "projected_post_send_state is diagnostic only and does not participate in the current pre_send gate",
	})
}

func loadExtensionPlatformItems(c *gin.Context) ([]extensionPlatformItem, error) {
	tasks, err := loadScheduledTaskViews()
	if err != nil {
		return nil, err
	}
	registry := builtin.NewManagementRegistry()
	registrations := registry.List()
	providerRegistry := builtin.NewProviderRegistry()
	items := make([]extensionPlatformItem, 0, len(registrations))
	for _, registration := range registrations {
		manifest := registration.Manifest
		var task *ScheduledTaskView
		if registration.Binding != nil && registration.Binding.Kind == extensions.ExecutionBindingScheduledTask {
			for index := range tasks {
				if tasks[index].Key == registration.Binding.Key {
					candidate := tasks[index]
					task = &candidate
					break
				}
			}
		}
		current := models.JSONB{}
		if task != nil {
			current, err = registration.Management.ConfigFromTask(task.Config, task.Enabled, task.IntervalSeconds)
			if err != nil {
				return nil, fmt.Errorf("load extension %s config failed: %w", manifest.Key, err)
			}
		}
		failureCount := int64(0)
		cutoff := time.Now().UTC().Add(-7 * 24 * time.Hour)
		if database.DB != nil {
			_ = database.DB.WithContext(c.Request.Context()).Model(&models.ExtensionNotificationOutcome{}).
				Where("extension_key = ? AND outcome_at >= ? AND (delivery_status = ? OR preparation_status <> ?)", manifest.Key, cutoff, "failed", "success").Count(&failureCount).Error
		}
		item := extensionPlatformItem{
			Key: manifest.Key, Name: manifest.Name, Version: manifest.Version,
			Capabilities: append([]string{}, manifest.Capabilities...), Dependencies: append([]string{}, manifest.Dependencies...),
			EditorMode: registration.EditorMode, ConfigEditor: registration.ConfigEditor, ExecutionBinding: registration.Binding,
			UICapabilities: registration.UICapabilities,
			Provider:       manifest.Provider, RuntimeType: manifest.Runtime, Enabled: false,
			CurrentMode: "not_configured", NotificationFailureCount: failureCount,
			Config: extensionPlatformConfigView{Current: current, Default: registration.Management.Defaults(), Schema: registration.Management.ConfigSchema()},
		}
		if item.EditorMode == "" {
			item.EditorMode = extensions.ConfigEditorModeGeneric
		}
		if item.UICapabilities.Configuration == "" {
			// Keep registrations created before UI capabilities fail-closed for
			// runtime/shadow/notification surfaces while preserving their config
			// editor mode for the management response.
			item.UICapabilities.Configuration = item.EditorMode
			if item.UICapabilities.Configuration == "" {
				item.UICapabilities.Configuration = extensions.ConfigEditorModeGeneric
			}
		}
		if task != nil {
			item.RulePreview = buildExtensionRulePreview(providerRegistry, manifest.Key, task.Config, task.Enabled)
			item.TaskID = task.ID
			item.TaskType = task.Type
			item.Enabled = task.Enabled
			item.Cluster = configString(current, "cluster", "")
			item.IntervalSeconds = task.IntervalSeconds
			mode, modeErr := extensions.ParseExecutionMode(taskSectionString(task.Config, "execution_mode", "legacy"))
			if modeErr != nil {
				return nil, fmt.Errorf("load extension %s execution mode failed: %w", manifest.Key, modeErr)
			}
			item.CurrentMode = mode.String()
			item.ShadowEnabled = taskSectionBool(taskSection(task.Config, "shadow"), "enabled", false)
			item.UpdatedAt = timePointerOrNil(task.UpdatedAt)
			item.RuntimeStatus = extensionRuntimeStatus(c, registration, *task, current)
		} else {
			item.RuntimeStatus.Status = "not_configured"
		}
		items = append(items, item)
	}
	return items, nil
}

func buildExtensionRulePreview(registry *extensions.ProviderRegistry, extensionKey string, config models.JSONB, taskEnabled bool) *extensionRulePreview {
	if registry == nil {
		return nil
	}
	provider, ok := registry.Get(extensionKey)
	if !ok {
		return nil
	}
	ruleProvider, ok := provider.(extensions.RuleDefinitionProvider)
	if !ok {
		return nil
	}
	rule, err := ruleProvider.BuildRuleDefinition(config)
	if err != nil || rule.Validate() != nil {
		return nil
	}
	conditions := rule.EvaluationConditions()
	preview := &extensionRulePreview{
		ContractVersion: rule.ContractVersion,
		Key:             rule.Key,
		Name:            rule.Name,
		ExtensionKey:    rule.ExtensionKey,
		ObjectType:      rule.ObjectType,
		Enabled:         rule.Enabled && taskEnabled,
		Conditions:      make([]extensionRuleConditionPreview, 0, len(conditions)),
	}
	for _, condition := range conditions {
		preview.Conditions = append(preview.Conditions, extensionRuleConditionPreview{
			MetricKey: condition.MetricKey,
			Operator:  condition.Operator,
			Value:     condition.Value,
		})
	}
	return preview
}

func extensionRuntimeStatus(c *gin.Context, registration extensions.ExtensionRegistration, task ScheduledTaskView, current models.JSONB) extensionPlatformRuntimeStatus {
	status := extensionPlatformRuntimeStatus{
		Enabled: task.Enabled, Cluster: configString(current, "cluster", ""), Status: task.Status,
		LastStartedAt: task.LastStartedAt, LastFinishedAt: task.LastFinishedAt, LastDurationMS: task.LastDurationMS,
		LastMessage: task.LastMessage, LastError: task.LastError, RunCount: task.RunCount, FailCount: task.FailCount,
		LastDetails: task.LastDetails,
	}
	if task.Enabled && task.LastStartedAt != nil && task.IntervalSeconds > 0 {
		next := task.LastStartedAt.Add(time.Duration(task.IntervalSeconds) * time.Second)
		status.NextExpectedAt = &next
	}
	if task.LastDetails != nil {
		shadow := jsonObject(task.LastDetails["shadow"])
		stats := jsonObject(shadow["stats"])
		status.ObservationCount = int64PointerFromJSON(stats["observations"])
		status.RiskJobCount = int64PointerFromJSON(stats["risk_jobs"])
		cooldownSkipped := int64PointerFromJSON(task.LastDetails["cooldown_skipped"])
		retrySkipped := int64PointerFromJSON(task.LastDetails["retry_skipped"])
		if cooldownSkipped != nil || retrySkipped != nil {
			value := int64(0)
			if cooldownSkipped != nil {
				value += *cooldownSkipped
			}
			if retrySkipped != nil {
				value += *retrySkipped
			}
			status.SuppressedCount = &value
		}
	}
	var states []models.ExtensionState
	if database.DB != nil && database.DB.WithContext(c.Request.Context()).Where("extension_key = ?", registration.Manifest.Key).Find(&states).Error == nil {
		status.ActiveStateCount = int64(len(states))
		for _, state := range states {
			if strings.EqualFold(configString(state.Data, "state", ""), "firing") || strings.EqualFold(fmt.Sprint(state.Data["state"]), "firing") {
				status.FiringStateCount++
			}
		}
	}
	var latest models.ExtensionShadowValidation
	if database.DB != nil && database.DB.WithContext(c.Request.Context()).Where("extension_key = ?", registration.Manifest.Key).Order("compared_at DESC, id DESC").First(&latest).Error == nil {
		status.PartialDataCount = latest.PartialDataCount
		status.QueryFailureCount = latest.QueryFailureCount
	}
	if registration.Management != nil {
		extra, _ := registration.Management.RuntimeStatus(c.Request.Context(), extensions.ManagementRuntimeRequest{
			Config: task.Config, Now: time.Now().UTC(), LastDetails: task.LastDetails,
		})
		status.CurrentUserCount = int64PointerFromJSON(extra["current_user_count"])
		status.CurrentRunningJobCnt = int64PointerFromJSON(extra["current_running_job_count"])
	}
	return status
}

func notificationOutcomeObjectKeys(value models.JSONB) []string {
	raw, ok := value["keys"]
	if !ok {
		return nil
	}
	result := []string{}
	switch typed := raw.(type) {
	case []any:
		for _, item := range typed {
			if text := strings.TrimSpace(fmt.Sprint(item)); text != "" && text != "<nil>" {
				result = append(result, text)
			}
		}
	case []string:
		result = append(result, typed...)
	}
	return result
}

func notificationOutcomeRetryStatus(row models.ExtensionNotificationOutcome) string {
	if strings.EqualFold(row.DeliveryStatus, "success") {
		return "none"
	}
	if row.NextRetryAt != nil && row.NextRetryAt.After(time.Now().UTC()) {
		return "pending"
	}
	if row.LastError != "" || row.ProviderError != "" {
		return "failed"
	}
	return "none"
}

func jsonObject(raw any) models.JSONB {
	switch typed := raw.(type) {
	case models.JSONB:
		return typed
	case map[string]any:
		return models.JSONB(typed)
	default:
		return models.JSONB{}
	}
}

func int64PointerFromJSON(raw any) *int64 {
	value := math.NaN()
	switch typed := raw.(type) {
	case float64:
		value = typed
	case float32:
		value = float64(typed)
	case int:
		value = float64(typed)
	case int64:
		value = float64(typed)
	case string:
		value, _ = strconv.ParseFloat(strings.TrimSpace(typed), 64)
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	result := int64(value)
	return &result
}

func timePointerOrNil(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	result := value.UTC()
	return &result
}
