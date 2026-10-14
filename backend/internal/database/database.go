package database

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"math/big"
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
		&models.UserEmailMapping{},
		&models.UserEmailSyncConfig{},
		&models.UserEmailSyncRun{},
		&models.UserNotificationPreference{},
		&models.UserMessage{},
		&models.Role{},
		&models.RolePermission{},
		&models.AuditLog{},
		&models.Cluster{},
		&models.Node{},
		&models.DataSource{},
		&models.DataSourceCluster{},
		&models.ScheduledTaskState{},
		&models.DataFileArchiveConfig{},
		&models.DataFileArchiveCursor{},
		&models.ConfigProjectionState{},
		&models.ConfigProjectionSyncEvent{},
		&models.MetricTemplate{},
		&models.MetricTemplateBinding{},
		&models.AlertRule{},
		&models.PlatformVariable{},
		&models.PlatformVariableSample{},
		&models.PlatformVariableLatestSample{},
		&models.MonitorDefinition{},
		&models.MonitorFieldMapping{},
		&models.MonitorDefinitionConsumerBinding{},
		&models.MonitorDefinitionActiveConsumerBinding{},
		&models.MonitorDefinitionVersion{},
		&models.MonitorPublishRun{},
		&models.MonitorDefinitionDependency{},
		&models.MonitorDefinitionCurrent{},
		&models.MonitorDefinitionSample{},
		&models.AlertRuleState{},
		&models.AlertEvent{},
		&models.AlertEventHistory{},
		&models.AlertNotificationChannel{},
		&models.AlertNotificationPolicy{},
		&models.AlertNotificationDelivery{},
		&models.AutomationNotificationCooldown{},
		&models.AutomationWorkflow{},
		&models.AutomationWorkflowVersion{},
		&models.AutomationWorkflowRun{},
		&models.AutomationWorkflowStepRun{},
		&models.AutomationTriggerCursor{},
		&models.AutomationNotificationBatch{},
		&models.ExtensionState{},
		&models.ExtensionStateArchive{},
		&models.ExtensionCutover{},
		&models.ExtensionCutoverEvent{},
		&models.ExtensionShadowValidation{},
		&models.ExtensionNotificationOutcome{},
		&models.ExtensionShadowSupplementObservation{},
		&models.JobCurrent{},
		&models.JobAccountingReconciliationCursor{},
		&models.JobAccountingAlertRecoveryAttempt{},
		&models.JobEvent{},
		&models.JobHistory{},
		&models.JobHistorySample{},
		&models.JobNodeHistorySample{},
		&models.JobResourceHourlyRollup{},
		&models.JobNodeResourceHourlyRollup{},
		&models.StorageQuotaSample{},
		&models.StorageQuotaAlertState{},
		&models.SlurmOOMRiskAlertState{},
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
	if err := ensureUserEmailMappingIndexes(); err != nil {
		return err
	}
	if err := ensureDefaultUserEmailSyncConfig(); err != nil {
		return err
	}
	if err := ensureJobArchiveIndexes(); err != nil {
		return err
	}
	if err := ensureConfigProjectionIndexes(); err != nil {
		return err
	}
	if err := ensureMonitorDefinitionIndexes(); err != nil {
		return err
	}
	if err := ensureMonitorDefinitionPublishedSnapshots(); err != nil {
		return err
	}
	if err := ensureMonitorFieldRuleDefaults(); err != nil {
		return err
	}
	return ensureAlertNotificationDeliveryTestSupport()
}

func ensureMonitorDefinitionIndexes() error {
	statements := []string{
		`CREATE INDEX IF NOT EXISTS idx_monitor_publish_runs_definition_action_status_created ON monitor_publish_runs (monitor_definition_id, action, status, created_at DESC, id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_monitor_publish_runs_cleanup ON monitor_publish_runs (action, status, created_at, id)`,
	}
	for _, statement := range statements {
		if err := DB.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func ensureMonitorFieldRuleDefaults() error {
	return DB.Exec(`
		UPDATE monitor_field_mappings
		SET missing_policy = CASE WHEN unique_key_part THEN 'reject' WHEN missing_policy IS NULL OR missing_policy = '' OR missing_policy = 'empty' THEN 'skip_field' ELSE missing_policy END,
		    conflict_policy = CASE WHEN conflict_policy IS NULL OR conflict_policy = '' THEN 'fill_if_empty' ELSE conflict_policy END,
		    value_type = CASE WHEN value_type IS NULL OR value_type = '' THEN 'string' ELSE value_type END,
		    required = CASE WHEN unique_key_part THEN TRUE ELSE required END
	`).Error
}

func ensureMonitorDefinitionPublishedSnapshots() error {
	if err := DB.Exec(`
		UPDATE monitor_definitions AS definitions
		SET published_version_id = versions.id
		FROM (
			SELECT DISTINCT ON (monitor_definition_id) id, monitor_definition_id
			FROM monitor_definition_versions
			WHERE status = 'published'
			ORDER BY monitor_definition_id, version DESC
		) AS versions
		WHERE definitions.id = versions.monitor_definition_id
		  AND definitions.published_version_id IS NULL
	`).Error; err != nil {
		return err
	}
	return DB.Exec(`
		INSERT INTO monitor_definition_active_consumer_bindings
			(monitor_definition_id, consumer_key, title, enabled, priority, created_at, updated_at)
		SELECT bindings.monitor_definition_id, bindings.consumer_key, bindings.title,
		       bindings.enabled, bindings.priority, NOW(), NOW()
		FROM monitor_definition_consumer_bindings AS bindings
		JOIN monitor_definitions AS definitions ON definitions.id = bindings.monitor_definition_id
		WHERE definitions.published_version_id IS NOT NULL
		ON CONFLICT (monitor_definition_id, consumer_key) DO NOTHING
	`).Error
}

func ensureDefaultUserEmailSyncConfig() error {
	var count int64
	if err := DB.Model(&models.UserEmailSyncConfig{}).Where("key = ?", "default").Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	item := models.UserEmailSyncConfig{
		Key:            "default",
		Name:           "默认用户邮箱同步",
		Enabled:        false,
		Method:         "GET",
		Headers:        models.JSONB{},
		TimeoutSeconds: 10,
		ItemsPath:      "data.items",
		UsernamePath:   "username",
		EmailPath:      "email",
		DisableMissing: false,
	}
	return DB.Create(&item).Error
}

func ensureUserEmailMappingIndexes() error {
	statements := []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_user_email_mappings_username_lower ON user_email_mappings (LOWER(username))`,
		`CREATE INDEX IF NOT EXISTS idx_user_email_mappings_enabled_username ON user_email_mappings (enabled, username)`,
	}
	for _, statement := range statements {
		if err := DB.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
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
		`CREATE INDEX IF NOT EXISTS idx_platform_variable_samples_subject_window ON platform_variable_samples (variable_id, cluster_id, subject_type, subject_key, observed_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_platform_variable_samples_program_window ON platform_variable_samples (variable_id, cluster_id, subject_type, subject_key, observed_at DESC) WHERE NULLIF(labels->>'program', '') IS NOT NULL AND lower(labels->>'program') NOT IN ('unknown', 'other')`,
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
		`CREATE INDEX IF NOT EXISTS idx_job_history_samples_cluster_time_job ON job_history_samples (cluster_id, observed_at, job_id)`,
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
	password, generated, err := bootstrapAdminPassword()
	if err != nil {
		return err
	}

	var existing models.User
	err = DB.Where("username = ?", "admin").First(&existing).Error
	if err == nil {
		if !services.CheckPassword("admin123", existing.PasswordHash) {
			return nil
		}
		hash, err := services.HashPassword(password)
		if err != nil {
			return err
		}
		existing.PasswordHash = hash
		existing.MustChangePassword = true
		existing.TokenVersion++
		if existing.TokenVersion <= 0 {
			existing.TokenVersion = 1
		}
		if err := DB.Save(&existing).Error; err != nil {
			return err
		}
		logBootstrapAdminPassword("default admin password was rotated during initialization", password, generated)
		return nil
	}
	if err != gorm.ErrRecordNotFound {
		return err
	}

	hash, err := services.HashPassword(password)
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

	logBootstrapAdminPassword("default admin user created during initialization import", password, generated)
	return nil
}

func logBootstrapAdminPassword(prefix string, password string, generated bool) {
	if generated {
		log.Printf("%s: admin / %s", prefix, password)
		log.Println("admin password was generated for this initialization; change it immediately after first login")
	} else {
		log.Printf("%s: admin / <BOOTSTRAP_ADMIN_PASSWORD>", prefix)
	}
}

func bootstrapAdminPassword() (string, bool, error) {
	password := os.Getenv("BOOTSTRAP_ADMIN_PASSWORD")
	if password != "" {
		if err := services.ValidatePasswordPolicy(password); err != nil {
			return "", false, fmt.Errorf("BOOTSTRAP_ADMIN_PASSWORD invalid: %w", err)
		}
		return password, false, nil
	}

	generated, err := generateBootstrapPassword(24)
	if err != nil {
		return "", true, err
	}
	return generated, true, nil
}

func generateBootstrapPassword(length int) (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789!@#$%_+-="
	if length < services.MinPasswordLength {
		length = services.MinPasswordLength
	}

	for attempt := 0; attempt < 20; attempt++ {
		bytes := make([]byte, length)
		for index := range bytes {
			n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
			if err != nil {
				return "", fmt.Errorf("generate bootstrap password failed: %w", err)
			}
			bytes[index] = alphabet[n.Int64()]
		}
		password := string(bytes)
		if err := services.ValidatePasswordPolicy(password); err == nil {
			return password, nil
		}
	}

	return "", fmt.Errorf("generate bootstrap password failed")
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
