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

	if err := normalizePlatformVariableConfigs(); err != nil {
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

type platformVariableConfigPatch struct {
	Key              string
	Name             string
	SourceType       string
	ValueType        string
	ScopeType        string
	Unit             string
	Priority         int
	Description      string
	Config           models.JSONB
	RefreshSeconds   int
	RetentionSeconds int
}

func normalizePlatformVariableConfigs() error {
	for _, patch := range builtinPlatformVariableConfigPatches() {
		if patch.Key == "" {
			continue
		}
		var variable models.PlatformVariable
		err := DB.Where("key = ?", patch.Key).First(&variable).Error
		if err != nil {
			if err != gorm.ErrRecordNotFound {
				return err
			}
			variable = models.PlatformVariable{
				Key:              patch.Key,
				Name:             patch.Name,
				SourceType:       patch.SourceType,
				ValueType:        patch.ValueType,
				ScopeType:        patch.ScopeType,
				Unit:             patch.Unit,
				Config:           ensureModelJSONB(patch.Config),
				RefreshSeconds:   defaultInt(patch.RefreshSeconds, 60),
				RetentionSeconds: defaultInt(patch.RetentionSeconds, 7*24*3600),
				Priority:         defaultInt(patch.Priority, 100),
				Enabled:          true,
				Description:      patch.Description,
			}
			if err := DB.Create(&variable).Error; err != nil {
				return err
			}
			continue
		}
		nextConfig := mergeMissingJSONB(variable.Config, patch.Config)
		updates := map[string]any{"config": nextConfig}
		if strings.TrimSpace(variable.Name) == "" && patch.Name != "" {
			updates["name"] = patch.Name
		}
		if strings.TrimSpace(variable.Unit) == "" && patch.Unit != "" {
			updates["unit"] = patch.Unit
		}
		if variable.RefreshSeconds <= 0 && patch.RefreshSeconds > 0 {
			updates["refresh_seconds"] = patch.RefreshSeconds
		}
		if variable.RetentionSeconds <= 0 && patch.RetentionSeconds > 0 {
			updates["retention_seconds"] = patch.RetentionSeconds
		}
		if err := DB.Model(&variable).Updates(updates).Error; err != nil {
			return err
		}
	}
	return nil
}

func builtinPlatformVariableConfigPatches() []platformVariableConfigPatch {
	return append(jobPlatformVariablePatches(), nodePlatformVariablePatches()...)
}

func jobPlatformVariablePatches() []platformVariableConfigPatch {
	items := []struct {
		key         string
		name        string
		field       string
		valueType   string
		unit        string
		formatter   string
		order       int
		enabled     bool
		description string
	}{
		{"job.id", "Job ID", "job_id", "string", "", "", 1, true, "作业唯一 ID。"},
		{"job.user", "用户", "user", "string", "", "", 2, true, "作业用户。"},
		{"job.name", "名称", "job_name", "string", "", "", 3, true, "作业名称。"},
		{"job.state", "状态", "state", "enum", "", "", 4, true, "作业调度状态。"},
		{"job.health", "健康", "health", "enum", "", "", 5, true, "作业健康状态。"},
		{"job.nodes", "节点", "nodes", "table", "", "list", 6, true, "作业运行节点列表。"},
		{"job.programs", "程序", "programs", "table", "", "list", 7, true, "作业程序列表。"},
		{"job.partition", "分区", "partition", "string", "", "", 8, true, "作业分区。"},
		{"job.roles", "节点类型", "roles", "table", "", "list", 9, true, "作业运行节点类型。"},
		{"job.submit_time", "提交时间", "submit_time", "number", "s", "time", 10, true, "作业提交时间。"},
		{"job.start_time", "开始时间", "start_time", "number", "s", "time", 11, true, "作业开始时间。"},
		{"job.elapsed_seconds", "运行时长", "elapsed_seconds", "number", "s", "duration", 12, true, "作业运行时长。"},
		{"job.queue_seconds", "排队时长", "queue_seconds", "number", "s", "duration", 13, true, "作业排队时长。"},
		{"job.time_left_seconds", "剩余时间", "time_left_seconds", "number", "s", "duration", 14, true, "作业剩余运行时间。"},
		{"job.cpu_usage_cores", "CPU 使用核数", "cpu", "number", "cores", "cores", 20, true, "作业实际 CPU 使用核数。"},
		{"job.allocated_cpu_cores", "申请核数", "allocated_cpu", "number", "cores", "cores", 21, true, "作业申请 CPU 核数。"},
		{"job.cpu_usage_percent", "CPU 利用率", "cpu_usage_percent", "number", "%", "percent", 22, true, "作业 CPU 利用率。"},
		{"job.memory_bytes", "作业内存", "memory", "number", "B", "bytes", 30, true, "作业内存使用。"},
		{"job.read_bps", "读取", "read_bps", "number", "B/s", "rate", 40, true, "作业读取速率。"},
		{"job.write_bps", "写入", "write_bps", "number", "B/s", "rate", 41, true, "作业写入速率。"},
		{"job.processes", "进程", "processes", "number", "count", "integer", 42, true, "作业进程数。"},
		{"job.allocated_gpu_count", "申请 GPU", "allocated_gpu", "number", "count", "integer", 50, true, "作业申请 GPU 数。"},
		{"job.gpu_usage_percent", "GPU 利用率", "gpu_usage_percent", "number", "%", "percent", 51, true, "作业 GPU 利用率。"},
		{"job.gpu_memory_bytes", "GPU 显存", "gpu_memory", "number", "B", "bytes", 52, true, "作业 GPU 显存。"},
		{"job.gpu_processes", "GPU 进程", "gpu_processes", "number", "count", "integer", 53, true, "作业 GPU 进程数。"},
		{"job.gpu_identity", "GPU 序号", "gpu_identity", "table", "", "list", 54, true, "作业 GPU 序号或 UUID。"},
		{"job.observed_at", "观测时间", "observed_at", "number", "s", "time", 90, true, "作业指标观测时间。"},
	}
	patches := make([]platformVariableConfigPatch, 0, len(items)+3)
	for _, item := range items {
		config := models.JSONB{
			"field":           item.field,
			"display_section": "job_table",
			"display_order":   item.order,
			"display_enabled": item.enabled,
			"formatter":       item.formatter,
		}
		addJobTooltipConfig(config, item.field)
		patches = append(patches, platformVariableConfigPatch{
			Key:              item.key,
			Name:             item.name,
			SourceType:       "job_monitoring",
			ValueType:        item.valueType,
			ScopeType:        "job",
			Unit:             item.unit,
			Priority:         item.order,
			Description:      item.description,
			Config:           config,
			RefreshSeconds:   60,
			RetentionSeconds: 7 * 24 * 3600,
		})
	}
	patches = append(patches,
		platformVariableConfigPatch{
			Key:        "job.health",
			Name:       "健康",
			SourceType: "job_monitoring",
			ValueType:  "enum",
			ScopeType:  "job",
			Config: models.JSONB{
				"derived_field": true,
				"derived_type":  "condition",
				"default_value": "normal",
				"rules": []any{
					map[string]any{"field": "allocated_cpu", "operator": "missing", "result": "unknown"},
					map[string]any{"field": "allocated_cpu", "operator": "lte", "value": "0", "result": "unknown"},
					map[string]any{"field": "cpu_usage_percent", "operator": "lt", "value": "$idle_cpu_usage_percent", "result": "idle"},
					map[string]any{"field": "cpu_usage_percent", "operator": "gt", "value": "$overloaded_cpu_usage_percent", "result": "overloaded"},
				},
			},
		},
		platformVariableConfigPatch{
			Key:        "job.health_message",
			Name:       "作业健康说明",
			SourceType: "job_monitoring",
			ValueType:  "string",
			ScopeType:  "job",
			Config: models.JSONB{
				"field":         "health_message",
				"derived_field": true,
				"derived_type":  "condition",
				"default_value": "实际 {{cpu|cores}} / 申请 {{allocated_cpu|cores}}，约 {{cpu_usage_percent|percent}}",
				"rules": []any{
					map[string]any{"field": "allocated_cpu", "operator": "missing", "template": "缺少 Job 级申请 CPU，无法判断闲置或超额运行"},
					map[string]any{"field": "allocated_cpu", "operator": "lte", "value": "0", "template": "缺少 Job 级申请 CPU，无法判断闲置或超额运行"},
					map[string]any{"field": "cpu_usage_percent", "operator": "lt", "value": "$idle_cpu_usage_percent", "template": "CPU 使用低于申请量的 {{idle_cpu_usage_percent|percent}}；实际 {{cpu|cores}} / 申请 {{allocated_cpu|cores}}，约 {{cpu_usage_percent|percent}}"},
					map[string]any{"field": "cpu_usage_percent", "operator": "gt", "value": "$overloaded_cpu_usage_percent", "template": "CPU 使用高于申请量的 {{overloaded_cpu_usage_percent|percent}}，疑似超额运行或节点负载过高；实际 {{cpu|cores}} / 申请 {{allocated_cpu|cores}}，约 {{cpu_usage_percent|percent}}"},
				},
			},
		},
		platformVariableConfigPatch{
			Key:        "job.allocation_help",
			Name:       "申请量来源说明",
			SourceType: "job_monitoring",
			ValueType:  "string",
			ScopeType:  "job",
			Config: models.JSONB{
				"field":         "allocation_help",
				"derived_field": true,
				"derived_type":  "template",
				"template":      "来自 Job 级 Slurm 申请 CPU 指标。",
				"rules":         []any{map[string]any{"field": "allocation_accuracy", "operator": "eq", "value": "none", "template": "缺少 Slurm 申请量指标。"}},
			},
		},
	)
	return patches
}

func addJobTooltipConfig(config models.JSONB, field string) {
	tooltip := ""
	var variables []any
	switch field {
	case "user", "job_name", "partition":
		tooltip = "{{value}}"
		variables = []any{map[string]any{"name": "value", "title": config["field"], "source": field}}
	case "health":
		tooltip = "{{message}}"
		variables = []any{map[string]any{"name": "message", "title": "健康说明", "source": "health_message"}}
	case "nodes", "programs", "roles", "gpu_identity":
		tooltip = "{{items}}"
		variables = []any{map[string]any{"name": "items", "title": "完整列表", "source": field, "format": "list", "join": ", "}}
	case "allocated_cpu":
		tooltip = "{{help}}"
		variables = []any{map[string]any{"name": "help", "title": "申请核数说明", "source": "allocation_help"}}
	}
	if tooltip != "" {
		config["tooltip_template"] = tooltip
		config["tooltip_variables"] = variables
	}
}

func nodePlatformVariablePatches() []platformVariableConfigPatch {
	items := []struct {
		key       string
		field     string
		query     string
		typ       string
		ttl       int
		colType   string
		order     int
		displayOn bool
	}{
		{"node.health.status", "node_up", `up{cluster="$cluster"}`, "enum", 60, "status", 100, true},
		{"node.cpu_usage_percent", "cpu_usage", `(1 - avg by (instance) (rate(node_cpu_seconds_total{cluster="$cluster",mode="idle"}[5m]))) * 100`, "number", 60, "stat", 101, true},
		{"node.memory_usage_percent", "memory_usage", `(1 - node_memory_MemAvailable_bytes{cluster="$cluster"} / node_memory_MemTotal_bytes{cluster="$cluster"}) * 100`, "number", 60, "stat", 102, true},
		{"node.load1", "load1", `ce_node_load1{cluster="$cluster"} or node_load1{cluster="$cluster"}`, "number", 60, "stat", 103, true},
		{"node.network_receive_bps", "network_rx", `sum by (instance) (rate(node_network_receive_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))`, "number", 60, "stat", 104, true},
		{"node.network_transmit_bps", "network_tx", `sum by (instance) (rate(node_network_transmit_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))`, "number", 60, "stat", 105, true},
		{"node.gpu_usage_percent", "gpu_utilization", `avg by (instance) (nvidia_smi_utilization_gpu_ratio{cluster="$cluster"} * 100)`, "number", 60, "stat", 110, true},
		{"node.gpu_temperature_celsius", "gpu_temperature", `avg by (instance) (nvidia_smi_temperature_gpu{cluster="$cluster"})`, "number", 60, "stat", 111, true},
		{"node.ipmi_power_watts", "ipmi_power", `avg by (node, instance) (ipmi_power_watts{cluster="$cluster",sensor=~"Power|Total_Power"}) or avg by (node, instance) (ipmi_total_power_watts{cluster="$cluster"})`, "number", 1800, "stat", 120, true},
		{"node.ipmi_outlet_temperature_celsius", "ipmi_outlet_temperature", `avg by (node, instance) (ipmi_outlet_temp_celsius{cluster="$cluster"}) or avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~".*Outlet.*Temp|Outlet_Temp"})`, "number", 1800, "stat", 121, true},
		{"node.ipmi_cpu_temperature_celsius", "ipmi_cpu_temperature", `avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~"CPU.*(DTS|Temp|MEM Temp|VRD Temp|VDDQ Temp|Core Rem)"})`, "number", 1800, "stat", 122, true},
		{"node.local_disk_read_iops", "local_disk_read_iops", `sum by (instance) (rate(node_disk_reads_completed_total{cluster="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, "number", 60, "stat", 130, true},
		{"node.local_disk_write_iops", "local_disk_write_iops", `sum by (instance) (rate(node_disk_writes_completed_total{cluster="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, "number", 60, "stat", 131, true},
	}
	patches := make([]platformVariableConfigPatch, 0, len(items))
	for _, item := range items {
		patches = append(patches, platformVariableConfigPatch{
			Key:        item.key,
			SourceType: "node_health",
			ValueType:  item.typ,
			ScopeType:  "node",
			Priority:   item.order,
			Config: models.JSONB{
				"field":           item.field,
				"query":           item.query,
				"display_section": "node_health",
				"display_order":   item.order,
				"display_enabled": item.displayOn,
				"column_type":     item.colType,
				"ttl_seconds":     item.ttl,
			},
		})
	}
	return patches
}

func mergeMissingJSONB(current models.JSONB, patch models.JSONB) models.JSONB {
	next := ensureModelJSONB(current)
	for key, value := range patch {
		if _, ok := next[key]; ok {
			continue
		}
		next[key] = value
	}
	return next
}

func ensureModelJSONB(value models.JSONB) models.JSONB {
	if value == nil {
		return models.JSONB{}
	}
	return value
}

func defaultInt(value int, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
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
