package runtime

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var legacyAlertMigration = struct {
	sync.Mutex
	done bool
}{}

// MigrateLegacyAlertStates imports the durable state produced by the former
// GPFS/OOM task executors into the common extension state store. It is
// idempotent and only creates a missing extension state; once the extension
// runtime has observed a row, a later service restart cannot overwrite it.
// The old tables remain available during the rollback/observation window but
// are no longer written by the extension runtime.
func MigrateLegacyAlertStates(ctx context.Context, db *gorm.DB, now time.Time, retryInterval time.Duration) error {
	if db == nil {
		return fmt.Errorf("legacy alert migration database is required")
	}
	legacyAlertMigration.Lock()
	defer legacyAlertMigration.Unlock()
	if legacyAlertMigration.done {
		return nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if retryInterval <= 0 {
		retryInterval = 15 * time.Minute
	}

	var storageStates []models.StorageQuotaAlertState
	if err := db.WithContext(ctx).Find(&storageStates).Error; err != nil {
		return err
	}
	var oomStates []models.SlurmOOMRiskAlertState
	if err := db.WithContext(ctx).Find(&oomStates).Error; err != nil {
		return err
	}
	log.Printf("EXTENSION_LEGACY_STATE_MIGRATION source_storage=%d source_oom=%d", len(storageStates), len(oomStates))
	if err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, state := range storageStates {
			row := migratedStorageState(state, now, retryInterval)
			if err := insertMissingExtensionState(tx, row); err != nil {
				return err
			}
		}
		for _, state := range oomStates {
			row := migratedOOMState(state, now, retryInterval)
			if err := insertMissingExtensionState(tx, row); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	legacyAlertMigration.done = true
	log.Printf("EXTENSION_LEGACY_STATE_MIGRATION_DONE source_storage=%d source_oom=%d", len(storageStates), len(oomStates))
	return nil
}

func insertMissingExtensionState(tx *gorm.DB, row models.ExtensionState) error {
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error
}

func migratedStorageState(state models.StorageQuotaAlertState, now time.Time, retryInterval time.Duration) models.ExtensionState {
	identity := fmt.Sprintf("cluster=%d/filesystem=%s/fileset=%s/object_type=%s/object_name=%s", state.ClusterID, state.Filesystem, state.Fileset, state.ObjectType, state.ObjectName)
	key := extensions.StateKey{
		ExtensionKey: "gpfs-storage-quota", RuleKey: "storage-quota-usage", ClusterID: state.ClusterID,
		ObjectType: "gpfs_user_quota", ObjectKey: extensions.StableObjectKey(identity),
	}
	data := models.JSONB{
		"legacy_source": "storage_quota_alert_states", "legacy_state_id": state.ID,
		"armed": state.Armed, "object_id": state.ObjectID, "identity": identity,
	}
	if state.LastUsageRatio != nil {
		data["last_usage_ratio"] = *state.LastUsageRatio
	}
	if state.LastDeliveryID != nil {
		data["last_delivery_id"] = *state.LastDeliveryID
	}
	if state.LastBelowThresholdAt != nil {
		data["last_below_threshold_at"] = state.LastBelowThresholdAt.UTC().Format(time.RFC3339Nano)
	}
	notificationSequence := state.AlertSequence
	var retryAt *time.Time
	if state.PendingSequence != nil && *state.PendingSequence > 0 {
		data["legacy_pending_sequence"] = *state.PendingSequence
		if *state.PendingSequence-1 > notificationSequence {
			notificationSequence = *state.PendingSequence - 1
		}
		retry := now.Add(retryInterval)
		retryAt = &retry
	}
	return models.ExtensionState{
		StateKey: canonicalStateKey(key), ExtensionKey: key.ExtensionKey, RuleKey: key.RuleKey,
		ClusterID: key.ClusterID, ObjectType: key.ObjectType, ObjectKey: key.ObjectKey,
		SchemaVersion: 1, NotificationSequence: notificationSequence, Data: data,
		LastObservedAt: state.LastObservedAt, LastNotificationAt: state.LastAlertSentAt,
		NextRetryAt: retryAt, LastError: state.LastError,
	}
}

func migratedOOMState(state models.SlurmOOMRiskAlertState, now time.Time, retryInterval time.Duration) models.ExtensionState {
	key := extensions.StateKey{
		ExtensionKey: "slurm-oom-risk", RuleKey: "slurm-oom-risk", ClusterID: state.ClusterID,
		ObjectType: "slurm_job", ObjectKey: state.JobID,
	}
	data := models.JSONB{
		"legacy_source": "slurm_oom_risk_alert_states", "legacy_state_id": state.ID,
		"cluster_code": state.Cluster.Code, "user": state.User, "job_id": state.JobID,
		"internal_job_id": state.InternalJobID, "job_name": state.JobName, "partition": state.Partition,
		"risk_details": state.RiskDetails,
	}
	if state.LastPredictedGrowthBytes != nil {
		data["last_predicted_growth_bytes"] = *state.LastPredictedGrowthBytes
	}
	if state.LastDeliveryID != nil {
		data["last_delivery_id"] = *state.LastDeliveryID
	}
	if state.LastAttemptAt != nil {
		data["last_attempt_at"] = state.LastAttemptAt.UTC().Format(time.RFC3339Nano)
	}
	notificationSequence := state.LastNotificationSequence
	var retryAt *time.Time
	if state.PendingSequence > 0 {
		data["legacy_pending_sequence"] = state.PendingSequence
		if state.PendingSequence-1 > notificationSequence {
			notificationSequence = state.PendingSequence - 1
		}
		retry := now.Add(retryInterval)
		retryAt = &retry
	}
	return models.ExtensionState{
		StateKey: canonicalStateKey(key), ExtensionKey: key.ExtensionKey, RuleKey: key.RuleKey,
		ClusterID: key.ClusterID, ObjectType: key.ObjectType, ObjectKey: key.ObjectKey,
		SchemaVersion: 1, NotificationSequence: notificationSequence, Data: data,
		LastObservedAt: state.LastObservedAt, LastNotificationAt: state.LastNotificationAt,
		NextRetryAt: retryAt, LastError: state.LastError,
	}
}
