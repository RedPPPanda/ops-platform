package runtime

import (
	"ops-platform/backend/internal/extensions"

	"gorm.io/gorm"
)

// New assembles only public platform adapters. Optional data sources return
// an empty/degraded result when their source has no usable data; they do not
// make the rest of the platform depend on GPFS or Slurm.
func New(db *gorm.DB) extensions.Runtime {
	return extensions.Runtime{
		JobHealth:            NewPostgresJobHealthDataSource(db),
		StorageQuota:         NewPostgresStorageQuotaDataSource(db),
		SlurmOOMRisk:         NewPostgresSlurmOOMRiskDataSource(db),
		State:                NewPostgresStateStore(db),
		ShadowValidation:     NewPostgresShadowValidationStore(db),
		NotificationOutcomes: NewPostgresNotificationOutcomeStore(db),
		Logger:               LogEventLogger{},
	}
}
