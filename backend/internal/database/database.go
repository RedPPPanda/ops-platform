package database

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/models"
	"ops-platform/backend/internal/services"
)

var DB *gorm.DB
var RDB *redis.Client

func InitPostgres(cfg *config.Config) error {
	db, err := gorm.Open(postgres.Open(cfg.PostgresDSN), &gorm.Config{
		Logger: buildGormLogger(),
	})
	if err != nil {
		return err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return err
	}

	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(50)
	sqlDB.SetConnMaxLifetime(time.Hour)

	DB = db

	if err := migrateSchema(); err != nil {
		return fmt.Errorf("migrate database schema: %w", err)
	}

	if err := cleanupLegacyDatabaseArtifacts(); err != nil {
		return fmt.Errorf("cleanup legacy database artifacts: %w", err)
	}

	if err := bootstrapBuiltinIdentityData(); err != nil {
		return fmt.Errorf("bootstrap built-in identity data: %w", err)
	}

	return nil
}

func buildGormLogger() logger.Interface {
	return logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             2 * time.Second,
			LogLevel:                  logger.Warn,
			IgnoreRecordNotFoundError: true,
			ParameterizedQueries:      true,
			Colorful:                  true,
		},
	)
}

func InitRedis(cfg *config.Config) error {
	RDB = redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		DB:       cfg.RedisDB,
	})

	return RDB.Ping(context.Background()).Err()
}

func migrateSchema() error {
	if err := DB.AutoMigrate(
		&models.User{},
		&models.UserMessage{},
		&models.Role{},
		&models.RolePermission{},
		&models.AuditLog{},
		&models.Cluster{},
		&models.Node{},
		&models.DataSource{},
		&models.DataSourceCluster{},
		&models.ScheduledTaskState{},
		&models.ConfigProjectionState{},
		&models.ConfigProjectionSyncEvent{},
		&models.MetricTemplate{},
		&models.MetricTemplateBinding{},
		&models.AlertRule{},
		&models.PlatformVariable{},
		&models.PlatformVariableSample{},
		&models.PlatformVariableLatestSample{},
		&models.AlertRuleState{},
		&models.AlertEvent{},
		&models.AlertEventHistory{},
		&models.AlertNotificationChannel{},
		&models.AlertNotificationPolicy{},
		&models.AlertNotificationDelivery{},
		&models.JobCurrent{},
		&models.JobEvent{},
		&models.JobHistory{},
		&models.JobHistorySample{},
		&models.JobNodeHistorySample{},
		&models.StorageQuotaSample{},
		&models.UserLoginSnapshot{},
		&models.UserLoginSession{},
	); err != nil {
		return err
	}

	if err := ensurePlatformVariableSampleIndexes(); err != nil {
		return err
	}
	if err := ensureUserTokenVersions(); err != nil {
		return err
	}
	if err := ensureUserMessageIndexes(); err != nil {
		return err
	}
	if err := ensureJobArchiveIndexes(); err != nil {
		return err
	}
	if err := ensureConfigProjectionIndexes(); err != nil {
		return err
	}
	return ensureAlertNotificationDeliveryTestSupport()
}

func ensureConfigProjectionIndexes() error {
	statements := []string{
		`CREATE INDEX IF NOT EXISTS idx_config_projection_sync_events_key_created ON config_projection_sync_events (key, created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_config_projection_sync_events_status_created ON config_projection_sync_events (status, created_at DESC)`,
	}
	for _, statement := range statements {
		if err := DB.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func ensureUserMessageIndexes() error {
	statements := []string{
		`CREATE INDEX IF NOT EXISTS idx_user_messages_recipient_status_created ON user_messages (recipient_id, status, created_at DESC)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_user_messages_recipient_source_key ON user_messages (recipient_id, source_key) WHERE source_key <> ''`,
	}
	for _, statement := range statements {
		if err := DB.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func ensurePlatformVariableSampleIndexes() error {
	statements := []string{
		`CREATE INDEX IF NOT EXISTS idx_platform_variable_samples_variable_observed_at ON platform_variable_samples (variable_id, observed_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_platform_variable_samples_metric_window ON platform_variable_samples (variable_id, cluster_id, subject_type, observed_at DESC, subject_key) INCLUDE (value_number) WHERE value_number IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_platform_variable_samples_expires_at ON platform_variable_samples (expires_at) WHERE expires_at IS NOT NULL`,
	}
	for _, statement := range statements {
		if err := DB.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func ensureJobArchiveIndexes() error {
	statements := []string{
		`CREATE INDEX IF NOT EXISTS idx_job_history_samples_cluster_job_user_time ON job_history_samples (cluster_id, job_id, "user", observed_at)`,
		`CREATE INDEX IF NOT EXISTS idx_job_node_history_samples_cluster_job_user_time ON job_node_history_samples (cluster_id, job_id, "user", observed_at)`,
		`CREATE INDEX IF NOT EXISTS idx_job_events_cluster_job_time ON job_events (cluster_id, job_id, observed_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_job_currents_cluster_job_user ON job_currents (cluster_id, job_id, "user")`,
		`CREATE INDEX IF NOT EXISTS idx_job_histories_cluster_job_user ON job_histories (cluster_id, job_id, "user")`,
	}
	for _, statement := range statements {
		if err := DB.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func ensureAlertNotificationDeliveryTestSupport() error {
	statements := []string{
		`ALTER TABLE alert_notification_deliveries DROP CONSTRAINT IF EXISTS fk_alert_notification_deliveries_alert_event`,
		`ALTER TABLE alert_notification_deliveries DROP CONSTRAINT IF EXISTS fk_alert_notification_deliveries_alert_rule`,
		`ALTER TABLE alert_notification_deliveries DROP CONSTRAINT IF EXISTS fk_alert_notification_deliveries_policy`,
		`ALTER TABLE alert_notification_deliveries ALTER COLUMN alert_event_id DROP NOT NULL`,
		`ALTER TABLE alert_notification_deliveries ALTER COLUMN alert_rule_id DROP NOT NULL`,
		`ALTER TABLE alert_notification_deliveries ALTER COLUMN policy_id DROP NOT NULL`,
	}
	for _, statement := range statements {
		if err := DB.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func ensureUserTokenVersions() error {
	return DB.Exec("UPDATE users SET token_version = 1 WHERE token_version IS NULL OR token_version <= 0").Error
}

func cleanupLegacyDatabaseArtifacts() error {
	if err := dropLegacyScheduledTasksTable(); err != nil {
		return err
	}

	return normalizeAlertRuleSchema()
}

func dropLegacyScheduledTasksTable() error {
	return DB.Exec("DROP TABLE IF EXISTS scheduled_tasks").Error
}

func normalizeAlertRuleSchema() error {
	statements := []string{
		"ALTER TABLE alert_rules ALTER COLUMN data_source_id DROP NOT NULL",
		"ALTER TABLE alert_rules ALTER COLUMN query DROP NOT NULL",
		"UPDATE alert_rules SET rule_type = 'promql' WHERE rule_type IS NULL OR rule_type = ''",
	}
	for _, statement := range statements {
		if err := DB.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func bootstrapBuiltinIdentityData() error {
	if err := seedDefaultRoles(); err != nil {
		return err
	}

	return seedAdminUser()
}

func seedAdminUser() error {
	var count int64
	if err := DB.Model(&models.User{}).Where("username = ?", "admin").Count(&count).Error; err != nil {
		return err
	}

	if count > 0 {
		return nil
	}

	hash, err := services.HashPassword("admin123")
	if err != nil {
		return err
	}

	user := models.User{
		Username:           "admin",
		PasswordHash:       hash,
		Nickname:           "系统管理员",
		Role:               "admin",
		Status:             "active",
		MustChangePassword: true,
	}

	if err := DB.Create(&user).Error; err != nil {
		return err
	}

	log.Println("default admin user created during initialization import: admin / admin123")
	return nil
}

func seedDefaultRoles() error {
	for _, definition := range services.RoleDefinitions() {
		var count int64
		if err := DB.Model(&models.Role{}).Where("name = ?", definition.Name).Count(&count).Error; err != nil {
			return err
		}

		if count == 0 {
			role := models.Role{
				Name:        definition.Name,
				DisplayName: definition.DisplayName,
				Description: definition.Description,
				BuiltIn:     definition.BuiltIn,
				Status:      "active",
			}

			if err := DB.Create(&role).Error; err != nil {
				return err
			}

			for _, permission := range definition.Permissions {
				entry := models.RolePermission{
					RoleName:   definition.Name,
					Permission: permission,
				}
				if err := DB.Create(&entry).Error; err != nil {
					return err
				}
			}

			continue
		}

		for _, permission := range definition.Permissions {
			var permissionCount int64
			if err := DB.Model(&models.RolePermission{}).
				Where("role_name = ? AND permission = ?", definition.Name, permission).
				Count(&permissionCount).Error; err != nil {
				return err
			}

			if permissionCount == 0 {
				entry := models.RolePermission{
					RoleName:   definition.Name,
					Permission: permission,
				}
				if err := DB.Create(&entry).Error; err != nil {
					return err
				}
			}
		}
	}

	return nil
}
