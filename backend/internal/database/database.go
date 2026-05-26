package database

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/models"
	"ops-platform/backend/internal/services"

	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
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

	if err := autoMigrate(); err != nil {
		return err
	}

	if err := normalizeAlertRuleSchema(); err != nil {
		return err
	}

	if err := seedDefaultRoles(); err != nil {
		return err
	}

	if err := seedAdminUser(); err != nil {
		return err
	}

	if err := normalizeMetricTemplateConfigs(); err != nil {
		return err
	}

	if err := seedDefaultPlatformVariables(); err != nil {
		return err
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

func autoMigrate() error {
	return DB.AutoMigrate(
		&models.User{},
		&models.Role{},
		&models.RolePermission{},
		&models.AuditLog{},
		&models.Cluster{},
		&models.Node{},
		&models.DataSource{},
		&models.DataSourceCluster{},
		&models.ScheduledTask{},
		&models.MetricTemplate{},
		&models.MetricTemplateBinding{},
		&models.AlertRule{},
		&models.PlatformVariable{},
		&models.PlatformVariableSample{},
		&models.AlertRuleState{},
		&models.AlertEvent{},
	)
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
		Username:     "admin",
		PasswordHash: hash,
		Nickname:     "系统管理员",
		Role:         "admin",
		Status:       "active",
	}

	if err := DB.Create(&user).Error; err != nil {
		return err
	}

	log.Println("default admin user created: admin / admin123")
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

func seedDefaultPlatformVariables() error {
	bytes, err := readDefaultPlatformVariables()
	if err != nil {
		if os.IsNotExist(err) {
			log.Printf("platform variable defaults not found: %v", err)
			return nil
		}
		return err
	}

	var defaults []models.PlatformVariable
	if err := json.Unmarshal(bytes, &defaults); err != nil {
		return err
	}

	for _, item := range defaults {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			continue
		}
		var count int64
		if err := DB.Model(&models.PlatformVariable{}).Where("key = ?", key).Count(&count).Error; err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		item.ID = 0
		item.Key = key
		item.Enabled = true
		if item.RefreshSeconds <= 0 {
			item.RefreshSeconds = 60
		}
		if item.RetentionSeconds <= 0 {
			item.RetentionSeconds = 7 * 24 * 3600
		}
		if item.Priority <= 0 {
			item.Priority = 100
		}
		if item.Dimensions == nil {
			item.Dimensions = models.JSONB{}
		}
		if item.Config == nil {
			item.Config = models.JSONB{}
		}
		if err := DB.Create(&item).Error; err != nil {
			return err
		}
	}
	return nil
}

func readDefaultPlatformVariables() ([]byte, error) {
	candidates := []string{
		filepath.Join("configs", "platform-variables", "defaults.json"),
		filepath.Join("..", "configs", "platform-variables", "defaults.json"),
		filepath.Join("..", "..", "configs", "platform-variables", "defaults.json"),
	}
	var lastErr error
	for _, candidate := range candidates {
		bytes, err := os.ReadFile(candidate)
		if err == nil {
			return bytes, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func normalizeMetricTemplateConfigs() error {
	var templates []models.MetricTemplate
	if err := DB.Where("type IN ?", []string{"cluster_panel", "gpu_panel", "hardware_panel", "storage_panel", "job_panel", "user_panel", "custom", "node_panel"}).Find(&templates).Error; err != nil {
		return err
	}
	for _, template := range templates {
		next, changed := metricTemplateConfigPreferBlocks(template.Config)
		if !changed {
			continue
		}
		if err := DB.Model(&models.MetricTemplate{}).Where("id = ?", template.ID).Update("config", next).Error; err != nil {
			return err
		}
	}
	return nil
}

func metricTemplateConfigPreferBlocks(config models.JSONB) (models.JSONB, bool) {
	if !hasList(config, "panels") && !hasList(config, "trends") {
		return config, false
	}
	next := models.JSONB{}
	for key, value := range config {
		next[key] = value
	}
	blocks := make([]any, 0)
	seen := map[string]struct{}{}
	for _, listKey := range []string{"panels", "trends"} {
		for _, value := range jsonList(config, listKey) {
			panel, ok := jsonMap(value)
			if !ok {
				continue
			}
			key := strings.TrimSpace(stringValue(panel["key"]))
			query := strings.TrimSpace(stringValue(panel["query"]))
			if key == "" || query == "" {
				continue
			}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			blocks = append(blocks, metricPanelBlock(panel, key, query))
		}
	}
	for index, value := range jsonList(config, "blocks") {
		block, ok := jsonMap(value)
		if !ok {
			continue
		}
		key := strings.TrimSpace(stringValue(block["key"]))
		if key == "" {
			key = "block_" + strconv.Itoa(index+1)
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		nextBlock := models.JSONB{}
		for blockKey, blockValue := range block {
			nextBlock[blockKey] = blockValue
		}
		nextBlock["key"] = key
		if strings.TrimSpace(stringValue(nextBlock["display_type"])) == "" {
			nextBlock["display_type"] = defaultBlockDisplayType(nextBlock)
		}
		blocks = append(blocks, nextBlock)
	}
	next["blocks"] = blocks
	delete(next, "panels")
	delete(next, "trends")
	return next, true
}

func metricPanelBlock(panel map[string]any, key string, query string) models.JSONB {
	panelType := strings.TrimSpace(stringValue(panel["type"]))
	displayType := panelType
	if displayType == "" || displayType == "line" {
		displayType = "line_chart"
	}
	block := models.JSONB{
		"key":          key,
		"title":        stringValue(panel["title"]),
		"type":         displayType,
		"display_type": displayType,
		"unit":         stringValue(panel["unit"]),
		"query":        query,
	}
	if nodeQuery := strings.TrimSpace(stringValue(panel["node_query"])); nodeQuery != "" {
		block["node_query"] = nodeQuery
	}
	if ttl := panel["ttl_seconds"]; ttl != nil {
		block["ttl_seconds"] = ttl
	}
	return block
}

func defaultBlockDisplayType(block map[string]any) string {
	if displayType := strings.TrimSpace(stringValue(block["display_type"])); displayType != "" {
		return displayType
	}
	if blockType := strings.TrimSpace(stringValue(block["type"])); blockType != "" {
		return blockType
	}
	return "custom"
}

func hasList(config models.JSONB, key string) bool {
	return len(jsonList(config, key)) > 0
}

func jsonList(config models.JSONB, key string) []any {
	raw, ok := config[key]
	if !ok || raw == nil {
		return nil
	}
	values, ok := raw.([]any)
	if !ok {
		return nil
	}
	return values
}

func jsonMap(value any) (map[string]any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		return typed, true
	case models.JSONB:
		return map[string]any(typed), true
	default:
		return nil, false
	}
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(strings.Trim(strings.ReplaceAll(strings.TrimSpace(toString(value)), "\x00", ""), "\""))
}

func toString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	default:
		return ""
	}
}
