package database

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/models"
	"ops-platform/backend/internal/services"
)

var DB *gorm.DB
var RDB *redis.Client

func InitPostgres(cfg *config.Config) error {
	db, err := gorm.Open(postgres.Open(cfg.PostgresDSN), &gorm.Config{})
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
		&models.Role{},
		&models.RolePermission{},
		&models.AuditLog{},
		&models.Cluster{},
		&models.Node{},
		&models.DataSource{},
		&models.DataSourceCluster{},
		&models.ScheduledTaskState{},
		&models.MetricTemplate{},
		&models.MetricTemplateBinding{},
		&models.AlertRule{},
		&models.PlatformVariable{},
		&models.PlatformVariableSample{},
		&models.AlertRuleState{},
		&models.AlertEvent{},
	); err != nil {
		return err
	}

	return ensurePlatformVariableSampleIndexes()
}

func ensurePlatformVariableSampleIndexes() error {
	statements := []string{
		`CREATE INDEX IF NOT EXISTS idx_platform_variable_samples_variable_observed_at ON platform_variable_samples (variable_id, observed_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_platform_variable_samples_expires_at ON platform_variable_samples (expires_at) WHERE expires_at IS NOT NULL`,
	}
	for _, statement := range statements {
		if err := DB.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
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
		var user models.User
		if err := DB.Where("username = ?", "admin").First(&user).Error; err != nil {
			return err
		}
		if !user.MustChangePassword {
			user.MustChangePassword = true
			if err := DB.Save(&user).Error; err != nil {
				return err
			}
		}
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
