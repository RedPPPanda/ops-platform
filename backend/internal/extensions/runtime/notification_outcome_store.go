package runtime

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

// PostgresNotificationOutcomeStore persists delivery facts independently from
// the active extension state. The rows are append-only diagnostics for a
// single evaluation/delivery attempt.
type PostgresNotificationOutcomeStore struct {
	db *gorm.DB
}

func NewPostgresNotificationOutcomeStore(db *gorm.DB) *PostgresNotificationOutcomeStore {
	return &PostgresNotificationOutcomeStore{db: db}
}

func (store *PostgresNotificationOutcomeStore) RecordNotificationOutcomes(ctx context.Context, outcomes []extensions.NotificationOutcome) error {
	if store == nil || store.db == nil {
		return fmt.Errorf("notification outcome database is required")
	}
	if len(outcomes) == 0 {
		return nil
	}
	rows := make([]models.ExtensionNotificationOutcome, 0, len(outcomes))
	for _, outcome := range outcomes {
		if strings.TrimSpace(outcome.ExtensionKey) == "" || strings.TrimSpace(outcome.RuleKey) == "" {
			return fmt.Errorf("notification outcome extension_key and rule_key are required")
		}
		if outcome.ComparedAt.IsZero() || outcome.OutcomeAt.IsZero() {
			return fmt.Errorf("notification outcome compared_at and outcome_at are required")
		}
		phase := strings.TrimSpace(outcome.ComparisonPhase)
		if phase == "" {
			phase = "legacy_only"
		}
		findingKeys := models.JSONB{}
		if len(outcome.FindingKeys) > 0 {
			findingKeys["keys"] = append([]string(nil), outcome.FindingKeys...)
		}
		rows = append(rows, models.ExtensionNotificationOutcome{
			ExtensionKey:         outcome.ExtensionKey,
			RuleKey:              outcome.RuleKey,
			ComparisonPhase:      phase,
			ComparedAt:           outcome.ComparedAt.UTC(),
			OutcomeAt:            outcome.OutcomeAt.UTC(),
			ClusterID:            outcome.ClusterID,
			GroupKey:             outcome.GroupKey,
			IdempotencyKey:       outcome.IdempotencyKey,
			FindingKeys:          findingKeys,
			PreparationStatus:    outcome.PreparationStatus,
			SenderCalled:         outcome.SenderCalled,
			DeliveryID:           outcome.DeliveryID,
			DeliveryStatus:       outcome.DeliveryStatus,
			ProviderStatus:       outcome.ProviderStatus,
			ResponseBody:         outcome.ResponseBody,
			ProviderError:        outcome.ProviderError,
			LastError:            outcome.LastError,
			NextRetryAt:          outcome.NextRetryAt,
			LastNotificationAt:   outcome.LastNotificationAt,
			NotificationSequence: outcome.NotificationSequence,
		})
	}
	return store.db.WithContext(ctx).Create(&rows).Error
}

func (store *PostgresNotificationOutcomeStore) CleanupNotificationOutcomes(ctx context.Context, extensionKey string, cutoff time.Time, batchSize int) error {
	if store == nil || store.db == nil {
		return fmt.Errorf("notification outcome database is required")
	}
	if strings.TrimSpace(extensionKey) == "" || cutoff.IsZero() {
		return fmt.Errorf("notification outcome cleanup requires extension key and cutoff")
	}
	if batchSize <= 0 {
		batchSize = 5000
	}
	for {
		var ids []uint
		if err := store.db.WithContext(ctx).Model(&models.ExtensionNotificationOutcome{}).
			Where("extension_key = ? AND outcome_at < ?", strings.TrimSpace(extensionKey), cutoff.UTC()).
			Order("id ASC").Limit(batchSize).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		if err := store.db.WithContext(ctx).Where("id IN ?", ids).Delete(&models.ExtensionNotificationOutcome{}).Error; err != nil {
			return err
		}
		if len(ids) < batchSize {
			return nil
		}
	}
}
