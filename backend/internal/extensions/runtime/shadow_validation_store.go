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

type PostgresShadowValidationStore struct {
	db *gorm.DB
}

func timePointerIfNonZero(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	value = value.UTC()
	return &value
}

func NewPostgresShadowValidationStore(db *gorm.DB) *PostgresShadowValidationStore {
	return &PostgresShadowValidationStore{db: db}
}

func (store *PostgresShadowValidationStore) RecordShadowValidation(ctx context.Context, summary extensions.ShadowValidationSummary) error {
	if store == nil || store.db == nil {
		return fmt.Errorf("shadow validation database is required")
	}
	if err := summary.Validate(); err != nil {
		return err
	}
	rows := make([]models.ExtensionShadowValidation, 0, len(summary.Clusters))
	for _, cluster := range summary.Clusters {
		mismatchCounts := models.JSONB{}
		for category, count := range cluster.MismatchCounts {
			if strings.TrimSpace(category) != "" && count > 0 {
				mismatchCounts[category] = count
			}
		}
		hardMismatchCounts := models.JSONB{}
		for category, count := range cluster.HardMismatchCounts {
			if strings.TrimSpace(category) != "" && count > 0 {
				hardMismatchCounts[category] = count
			}
		}
		qualityMismatchCounts := models.JSONB{}
		for category, count := range cluster.QualityMismatchCounts {
			if strings.TrimSpace(category) != "" && count > 0 {
				qualityMismatchCounts[category] = count
			}
		}
		otherMismatchCounts := models.JSONB{}
		for category, count := range cluster.OtherMismatchCounts {
			if strings.TrimSpace(category) != "" && count > 0 {
				otherMismatchCounts[category] = count
			}
		}
		rows = append(rows, models.ExtensionShadowValidation{
			ExtensionKey:            summary.ExtensionKey,
			RuleKey:                 summary.RuleKey,
			ComparisonPhase:         summary.ComparisonPhase,
			ClusterID:               cluster.ClusterID,
			ComparedAt:              summary.ComparedAt.UTC(),
			EvaluationID:            summary.EvaluationID,
			EvaluatedAt:             timePointerIfNonZero(summary.EvaluatedAt),
			SnapshotCutoff:          timePointerIfNonZero(summary.SnapshotCutoff),
			EvaluationCount:         cluster.EvaluationCount,
			ObjectCount:             cluster.ObjectCount,
			CandidateObjectCount:    cluster.CandidateObjectCount,
			EvaluatedObjectCount:    cluster.EvaluatedObjectCount,
			NotEvaluableObjectCount: cluster.NotEvaluableObjectCount,
			MatchedObjectCount:      cluster.MatchedObjectCount,
			FiringObjectCount:       cluster.FiringObjectCount,
			RuleMatchCount:          cluster.RuleMatchCount,
			MismatchCounts:          mismatchCounts,
			HardMismatchCounts:      hardMismatchCounts,
			QualityMismatchCounts:   qualityMismatchCounts,
			OtherMismatchCounts:     otherMismatchCounts,
			ShadowErrorCount:        cluster.ShadowErrorCount,
			LegacyErrorCount:        cluster.LegacyErrorCount,
			PartialDataCount:        cluster.PartialDataCount,
			ObjectPartialDataCount:  cluster.ObjectPartialDataCount,
			ClusterDegradedCount:    cluster.ClusterDegradedCount,
			ClusterFatalDataCount:   cluster.ClusterFatalDataCount,
			QueryFailureCount:       cluster.QueryFailureCount,
			ObjectQueryFailureCount: cluster.ObjectQueryFailureCount,
			ClusterFatalQueryCount:  cluster.ClusterFatalQueryCount,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	return store.db.WithContext(ctx).Create(&rows).Error
}

func (store *PostgresShadowValidationStore) CleanupShadowValidation(ctx context.Context, extensionKey string, cutoff time.Time, batchSize int) error {
	if store == nil || store.db == nil {
		return fmt.Errorf("shadow validation database is required")
	}
	if strings.TrimSpace(extensionKey) == "" || cutoff.IsZero() {
		return fmt.Errorf("shadow validation cleanup requires extension key and cutoff")
	}
	if batchSize <= 0 {
		batchSize = 5000
	}
	for {
		var ids []uint
		if err := store.db.WithContext(ctx).Model(&models.ExtensionShadowValidation{}).
			Where("extension_key = ? AND compared_at < ?", strings.TrimSpace(extensionKey), cutoff.UTC()).
			Order("id ASC").Limit(batchSize).Pluck("id", &ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		if err := store.db.WithContext(ctx).Where("id IN ?", ids).Delete(&models.ExtensionShadowValidation{}).Error; err != nil {
			return err
		}
	}
}
