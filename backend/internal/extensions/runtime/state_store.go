package runtime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// PostgresStateStore implements the extension state contract with row locks
// and a durable lease. ClaimNotification is the concurrency boundary: a
// caller must never split its check and update into separate operations.
type PostgresStateStore struct {
	db *gorm.DB
}

func NewPostgresStateStore(db *gorm.DB) *PostgresStateStore {
	return &PostgresStateStore{db: db}
}

func (store *PostgresStateStore) Get(ctx context.Context, key extensions.StateKey) (extensions.StateRecord, bool, error) {
	if err := key.Validate(); err != nil {
		return extensions.StateRecord{}, false, err
	}
	var row models.ExtensionState
	err := store.db.WithContext(ctx).Where("state_key = ?", canonicalStateKey(key)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return extensions.StateRecord{}, false, nil
	}
	if err != nil {
		return extensions.StateRecord{}, false, err
	}
	return stateRecord(row), true, nil
}

func (store *PostgresStateStore) List(ctx context.Context, query extensions.StateQuery) ([]extensions.StateRecord, error) {
	if strings.TrimSpace(query.ExtensionKey) == "" || strings.TrimSpace(query.RuleKey) == "" || strings.TrimSpace(query.ObjectType) == "" {
		return nil, fmt.Errorf("state query requires extension_key, rule_key and object_type")
	}
	var rows []models.ExtensionState
	if err := store.db.WithContext(ctx).
		Where("extension_key = ? AND rule_key = ? AND object_type = ?", strings.TrimSpace(query.ExtensionKey), strings.TrimSpace(query.RuleKey), strings.TrimSpace(query.ObjectType)).
		Order("cluster_id ASC, object_key ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]extensions.StateRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, stateRecord(row))
	}
	return result, nil
}

func (store *PostgresStateStore) Observe(ctx context.Context, key extensions.StateKey, observation extensions.StateObservation) error {
	if err := key.Validate(); err != nil {
		return err
	}
	observedAt := time.Now().UTC()
	if observation.ObservedAt != nil && !observation.ObservedAt.IsZero() {
		observedAt = observation.ObservedAt.UTC()
	}
	data := ensureJSONB(observation.Data)
	// Bootstrap metadata is the handover baseline, not provider observation
	// data. Preserve it across the first active evaluation; otherwise Observe's
	// normal replacement would erase the exact legacy cooldown boundary before
	// ClaimNotification gets a chance to enforce it.
	var existing models.ExtensionState
	existingErr := store.db.WithContext(ctx).Where("state_key = ?", canonicalStateKey(key)).First(&existing).Error
	if existingErr == nil {
		preserveCutoverStateMetadata(existing.Data, data)
	} else if !errors.Is(existingErr, gorm.ErrRecordNotFound) {
		return existingErr
	}
	row := models.ExtensionState{
		StateKey:       canonicalStateKey(key),
		ExtensionKey:   strings.TrimSpace(key.ExtensionKey),
		RuleKey:        strings.TrimSpace(key.RuleKey),
		ClusterID:      key.ClusterID,
		ObjectType:     strings.TrimSpace(key.ObjectType),
		ObjectKey:      strings.TrimSpace(key.ObjectKey),
		SchemaVersion:  1,
		Data:           data,
		LastObservedAt: &observedAt,
	}
	return store.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "state_key"}},
		DoUpdates: clause.Assignments(map[string]any{
			"data":             row.Data,
			"last_observed_at": observedAt,
			"updated_at":       time.Now().UTC(),
		}),
	}).Create(&row).Error
}

func preserveCutoverStateMetadata(existing, next models.JSONB) {
	if existing == nil || next == nil {
		return
	}
	for _, key := range []string{
		"bootstrap_source", "bootstrap_version", "bootstrap_at", "cutover_id",
		"legacy_state_reference", "legacy_alert_event_id", "legacy_alert_rule_state_id",
		"legacy_fingerprint", "legacy_dedup_key", "bootstrap_last_notification_at",
		"bootstrap_cooldown_until", "bootstrap_pending_retry_at", "bootstrap_pending_retry",
		"cooldown_seconds", "internal_job_id", "display_job_id", "cluster_code",
	} {
		if _, exists := next[key]; !exists {
			if value, exists := existing[key]; exists {
				next[key] = value
			}
		}
	}
}

func (store *PostgresStateStore) ClaimNotification(ctx context.Context, key extensions.StateKey, request extensions.NotificationClaimRequest) (extensions.NotificationClaim, bool, error) {
	if err := key.Validate(); err != nil {
		return extensions.NotificationClaim{}, false, err
	}
	if strings.TrimSpace(request.ClaimKey) == "" {
		return extensions.NotificationClaim{}, false, fmt.Errorf("notification claim_key is required")
	}
	now := request.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	lease := request.Lease
	if lease <= 0 {
		lease = 10 * time.Minute
	}
	returnClaim := extensions.NotificationClaim{}
	acquired := false
	err := store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		stateKey := canonicalStateKey(key)
		seed := models.ExtensionState{
			StateKey:      stateKey,
			ExtensionKey:  strings.TrimSpace(key.ExtensionKey),
			RuleKey:       strings.TrimSpace(key.RuleKey),
			ClusterID:     key.ClusterID,
			ObjectType:    strings.TrimSpace(key.ObjectType),
			ObjectKey:     strings.TrimSpace(key.ObjectKey),
			SchemaVersion: 1,
			Data:          models.JSONB{},
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&seed).Error; err != nil {
			return err
		}
		var row models.ExtensionState
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("state_key = ?", stateKey).First(&row).Error; err != nil {
			return err
		}
		if row.PendingClaimID != "" && row.PendingClaimExpiresAt != nil && row.PendingClaimExpiresAt.After(now) {
			return nil
		}
		if row.NextRetryAt != nil && row.NextRetryAt.After(now) {
			return nil
		}
		// During a controlled legacy handover the old cooldown boundary can be
		// more precise than LastNotificationAt + the current policy duration.
		// Keep that boundary durable in the bootstrapped state so a changed
		// runtime config cannot reset or shorten the remaining cooldown.
		if until := persistedBootstrapCooldownUntil(row.Data); until != nil && until.After(now) {
			return nil
		}
		if request.Cooldown > 0 && row.LastNotificationAt != nil && row.LastNotificationAt.Add(request.Cooldown).After(now) {
			return nil
		}
		// The job-health extension used the automation workflow path before it
		// moved to this runtime. Reuse its durable cooldown/delivery records during
		// the migration window so enabling the new task cannot immediately resend
		// a reminder that the old path already delivered.
		if request.Cooldown > 0 {
			legacyCooling, legacyErr := legacyNotificationStillCooling(tx, request.ClaimKey, request.Cooldown, now)
			if legacyErr != nil {
				return legacyErr
			}
			if legacyCooling {
				return nil
			}
		}
		claimID, err := newClaimID()
		if err != nil {
			return err
		}
		expiresAt := now.Add(lease)
		row.PendingClaimID = claimID
		row.PendingClaimExpiresAt = &expiresAt
		row.NotificationSequence++
		row.Version++
		row.NextRetryAt = nil
		row.LastError = ""
		if strings.TrimSpace(request.IdempotencyKey) != "" {
			if row.Data == nil {
				row.Data = models.JSONB{}
			}
			row.Data[extensions.PendingNotificationIdempotencyKey] = strings.TrimSpace(request.IdempotencyKey)
		}
		if err := tx.Save(&row).Error; err != nil {
			return err
		}
		acquired = true
		returnClaim = extensions.NotificationClaim{
			ClaimID:   claimID,
			ClaimKey:  request.ClaimKey,
			ExpiresAt: expiresAt,
			State:     stateRecord(row),
		}
		return nil
	})
	return returnClaim, acquired, err
}

func (store *PostgresStateStore) MarkNotificationSucceeded(ctx context.Context, key extensions.StateKey, claimID string, deliveryID uint, sentAt time.Time) error {
	if err := key.Validate(); err != nil {
		return err
	}
	claimID = strings.TrimSpace(claimID)
	if claimID == "" {
		return fmt.Errorf("notification claim_id is required")
	}
	if sentAt.IsZero() {
		sentAt = time.Now().UTC()
	}
	return store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row models.ExtensionState
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("state_key = ?", canonicalStateKey(key)).First(&row).Error; err != nil {
			return err
		}
		if row.PendingClaimID != claimID {
			return nil
		}
		row.LastNotificationAt = timePtr(sentAt.UTC())
		row.NextRetryAt = nil
		row.LastError = ""
		if row.Data != nil {
			delete(row.Data, extensions.PendingNotificationIdempotencyKey)
			if seconds, parseErr := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(row.Data["cooldown_seconds"])), 10, 64); parseErr == nil && seconds > 0 {
				row.Data["bootstrap_last_notification_at"] = sentAt.UTC().Format(time.RFC3339Nano)
				row.Data["bootstrap_cooldown_until"] = sentAt.UTC().Add(time.Duration(seconds) * time.Second).Format(time.RFC3339Nano)
			}
		}
		row.PendingClaimID = ""
		row.PendingClaimExpiresAt = nil
		row.Version++
		if deliveryID > 0 {
			if row.Data == nil {
				row.Data = models.JSONB{}
			}
			row.Data["last_delivery_id"] = deliveryID
		}
		return tx.Save(&row).Error
	})
}

func (store *PostgresStateStore) MarkNotificationFailed(ctx context.Context, key extensions.StateKey, claimID string, retryAt time.Time, message string) error {
	if err := key.Validate(); err != nil {
		return err
	}
	claimID = strings.TrimSpace(claimID)
	if claimID == "" {
		return fmt.Errorf("notification claim_id is required")
	}
	if retryAt.IsZero() {
		retryAt = time.Now().UTC().Add(5 * time.Minute)
	}
	return store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row models.ExtensionState
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("state_key = ?", canonicalStateKey(key)).First(&row).Error; err != nil {
			return err
		}
		if row.PendingClaimID != claimID {
			return nil
		}
		row.NextRetryAt = timePtr(retryAt.UTC())
		row.LastError = truncateStateError(message)
		row.PendingClaimID = ""
		row.PendingClaimExpiresAt = nil
		row.Version++
		return tx.Save(&row).Error
	})
}

// Cleanup removes only old, unclaimed states for one extension. Providers do
// not need a second state table-specific cleanup loop; the retention policy is
// applied by the common scheduled extension runtime.
func (store *PostgresStateStore) Cleanup(ctx context.Context, extensionKey string, cutoff time.Time, batchSize int) error {
	if strings.TrimSpace(extensionKey) == "" {
		return fmt.Errorf("extension key is required for state cleanup")
	}
	if cutoff.IsZero() {
		return fmt.Errorf("state cleanup cutoff is required")
	}
	if batchSize <= 0 {
		batchSize = 5000
	}
	for {
		var ids []uint
		if err := store.db.WithContext(ctx).Model(&models.ExtensionState{}).
			Where("extension_key = ? AND updated_at < ? AND COALESCE(pending_claim_id, '') = ''", strings.TrimSpace(extensionKey), cutoff.UTC()).
			Order("id ASC").Limit(batchSize).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		if err := store.db.WithContext(ctx).Where("id IN ? AND COALESCE(pending_claim_id, '') = ''", ids).Delete(&models.ExtensionState{}).Error; err != nil {
			return err
		}
		if len(ids) < batchSize {
			return nil
		}
	}
}

func canonicalStateKey(key extensions.StateKey) string {
	payload := fmt.Sprintf("%s\x00%s\x00%d\x00%s\x00%s", strings.TrimSpace(key.ExtensionKey), strings.TrimSpace(key.RuleKey), key.ClusterID, strings.TrimSpace(key.ObjectType), strings.TrimSpace(key.ObjectKey))
	digest := sha256.Sum256([]byte(payload))
	return "v1:" + hex.EncodeToString(digest[:])
}

func stateRecord(row models.ExtensionState) extensions.StateRecord {
	return extensions.StateRecord{
		Key: extensions.StateKey{
			ExtensionKey: row.ExtensionKey,
			RuleKey:      row.RuleKey,
			ClusterID:    row.ClusterID,
			ObjectType:   row.ObjectType,
			ObjectKey:    row.ObjectKey,
		},
		SchemaVersion:         row.SchemaVersion,
		Version:               row.Version,
		NotificationSequence:  row.NotificationSequence,
		Data:                  ensureJSONB(row.Data),
		LastObservedAt:        row.LastObservedAt,
		LastNotificationAt:    row.LastNotificationAt,
		NextRetryAt:           row.NextRetryAt,
		LastError:             row.LastError,
		PendingClaimID:        row.PendingClaimID,
		PendingClaimExpiresAt: row.PendingClaimExpiresAt,
	}
}

func ensureJSONB(value models.JSONB) models.JSONB {
	if value == nil {
		return models.JSONB{}
	}
	return value
}

func timePtr(value time.Time) *time.Time { return &value }

func newClaimID() (string, error) {
	buffer := make([]byte, 12)
	if _, err := rand.Read(buffer); err != nil {
		return "", err
	}
	return "claim_" + hex.EncodeToString(buffer), nil
}

func truncateStateError(message string) string {
	message = strings.TrimSpace(message)
	if len(message) <= 4096 {
		return message
	}
	return message[:4096]
}

func legacyNotificationStillCooling(tx *gorm.DB, claimKey string, cooldown time.Duration, now time.Time) (bool, error) {
	claimKey = strings.TrimSpace(claimKey)
	if !strings.HasPrefix(claimKey, "automation:cooldown:") {
		return false, nil
	}
	var cooldownRow models.AutomationNotificationCooldown
	err := tx.Where("cooldown_key = ? AND expires_at > ?", claimKey, now).First(&cooldownRow).Error
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, err
	}
	cutoff := now.Add(-cooldown)
	var count int64
	if err := tx.Model(&models.AlertNotificationDelivery{}).
		Where("fingerprint = ? AND status = ? AND COALESCE(sent_at, created_at) >= ?", claimKey, "success", cutoff).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func persistedBootstrapCooldownUntil(data models.JSONB) *time.Time {
	if data == nil {
		return nil
	}
	raw, ok := data["bootstrap_cooldown_until"]
	if !ok || raw == nil {
		return nil
	}
	switch value := raw.(type) {
	case time.Time:
		return timePtr(value.UTC())
	case *time.Time:
		if value != nil {
			return timePtr(value.UTC())
		}
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
			if parsed, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
				return timePtr(parsed.UTC())
			}
		}
	case json.Number:
		if seconds, err := value.Int64(); err == nil {
			return timePtr(time.Unix(seconds, 0).UTC())
		}
	case float64:
		return timePtr(time.Unix(int64(value), 0).UTC())
	}
	return nil
}
