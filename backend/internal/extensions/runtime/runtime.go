package runtime

import (
	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/extensions"

	"gorm.io/gorm"
)

// New assembles the platform-owned capability bundle for a built-in or
// sidecar provider. The provider receives interfaces only; database and
// notification implementation details stay in this adapter package.
func New(db *gorm.DB, sender extensions.NotificationSender) extensions.Runtime {
	return extensions.Runtime{
		JobHealth:                 NewPostgresJobHealthDataSource(db),
		JobHealthObservations:     NewPostgresJobHealthDataSource(db),
		JobHealthNotifications:    NewPostgresJobHealthNotificationFormatter(db),
		StorageQuota:              api.NewStorageQuotaAlertDataSource(db),
		StorageQuotaNotifications: api.NewStorageQuotaAlertNotificationFormatter(),
		SlurmOOMRisk:              api.NewSlurmOOMRiskDataSource(db),
		SlurmOOMRiskNotifications: api.NewSlurmOOMRiskNotificationFormatter(),
		State:                     NewPostgresStateStore(db),
		ShadowValidation:          NewPostgresShadowValidationStore(db),
		NotificationOutcomes:      NewPostgresNotificationOutcomeStore(db),
		Notifications:             sender,
		Logger:                    LogEventLogger{},
	}
}
