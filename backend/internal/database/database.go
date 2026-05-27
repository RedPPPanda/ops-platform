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

	if err := ensurePlatformVariableSampleIndexes(); err != nil {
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

	if err := seedDefaultPlatformVariables(); err != nil {
		return err
	}

	if err := normalizePlatformVariableConfigs(); err != nil {
		return err
	}

	if err := normalizeMetricTemplateConfigs(); err != nil {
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
		result := DB.Where("key = ?", patch.Key).Find(&variable)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			variable = models.PlatformVariable{
				Key:              patch.Key,
				Name:             patch.Name,
				SourceType:       patch.SourceType,
				ValueType:        patch.ValueType,
				ScopeType:        patch.ScopeType,
				Unit:             patch.Unit,
				Config:           normalizeJobAggregationActionOps(ensureModelJSONB(patch.Config)),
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
		nextConfig = normalizeJobAggregationActionOps(nextConfig)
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

func normalizeJobAggregationActionOps(config models.JSONB) models.JSONB {
	if config == nil || stringValue(config["display_section"]) != "job_aggregation" {
		return config
	}
	rawActions, ok := config["actions"].([]any)
	if !ok || len(rawActions) == 0 {
		return config
	}
	changed := false
	actions := make([]any, 0, len(rawActions))
	for _, rawAction := range rawActions {
		var action map[string]any
		switch typed := rawAction.(type) {
		case map[string]any:
			action = typed
		case models.JSONB:
			action = map[string]any(typed)
		default:
			actions = append(actions, rawAction)
			continue
		}
		next := models.JSONB{}
		for key, value := range action {
			next[key] = value
		}
		oldOp := stringValue(next["op"])
		newOp := normalizedJobAggregationActionOp(oldOp)
		if newOp != oldOp {
			next["op"] = newOp
			changed = true
		}
		actions = append(actions, next)
	}
	if changed {
		config["actions"] = actions
	}
	return config
}

func normalizedJobAggregationActionOp(op string) string {
	switch strings.TrimSpace(op) {
	case "set_number", "set_pointer", "set_float_pointer":
		return "set_field"
	case "set_number_if_zero":
		return "set_field_if_zero"
	case "set_time":
		return "set_time_field"
	case "collect_label":
		return "collect_from_label"
	case "set_string":
		return "set_from_label"
	case "set_string_if_empty":
		return "set_from_label_if_empty"
	default:
		return op
	}
}

func builtinPlatformVariableConfigPatches() []platformVariableConfigPatch {
	patches := append(jobPlatformVariablePatches(), nodePlatformVariablePatches()...)
	patches = append(patches, jobAggregationRuleVariablePatches()...)
	patches = append(patches, jobSupportQueryVariablePatches()...)
	patches = append(patches, jobTopVariablePatches()...)
	patches = append(patches, jobSummaryVariablePatches()...)
	patches = append(patches, schedulerVariablePatches()...)
	patches = append(patches, dataSourceDiscoveryVariablePatches()...)
	patches = append(patches, nodeExtPlatformVariablePatches()...)
	patches = append(patches, monitoringBlockVariablePatches()...)
	patches = append(patches, monitoringTableQueryVariablePatches()...)
	return patches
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
		if item.field == "cpu_usage_percent" {
			config["derived_field"] = true
			config["derived_type"] = "expression"
			config["expression"] = "cpu / allocated_cpu * 100"
			config["rules"] = []any{
				map[string]any{"field": "allocated_cpu", "operator": "missing", "skip": true},
				map[string]any{"field": "allocated_cpu", "operator": "lte", "value": "0", "skip": true},
			}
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
	patches = append(patches, jobMonitoringQueryVariablePatches()...)
	return patches
}

func jobMonitoringQueryVariablePatches() []platformVariableConfigPatch {
	items := []struct {
		key         string
		kind        string
		name        string
		query       string
		preview     string
		order       int
		description string
	}{
		{"job.query.cluster_info", "cluster_info", "Slurm 作业信息", `max by (job_id,job_name,user,state,partition,reason) (cluster_ext_slurm_job_info{$unified_selector})`, "job_name", 100, "补充 Job 名称、用户、状态、分区。"},
		{"job.query.cluster_state", "cluster_state", "Slurm 作业状态", `max by (job_id,user,state,partition) (cluster_ext_slurm_job_state{$unified_selector})`, "state", 101, "补充调度状态。"},
		{"job.query.allocated_cpu", "allocated_cpu", "申请 CPU", `max by (job_id) (cluster_ext_slurm_job_cpus_requested{$unified_selector})`, "allocated_cpu", 102, "Job 级申请核数。"},
		{"job.query.allocated_memory", "allocated_memory", "申请内存", `max by (job_id) (cluster_ext_slurm_job_memory_requested_megabytes{$unified_selector}) * 1024 * 1024`, "allocated_memory", 103, "Job 级申请内存，单位转换为 bytes。"},
		{"job.query.allocated_gpu", "allocated_gpu", "申请 GPU", `max by (job_id) (cluster_ext_slurm_job_gpus_requested{$unified_selector})`, "allocated_gpu", 104, "Job 级申请 GPU 数。"},
		{"job.query.submit_time", "submit_time", "提交时间", `max by (job_id) (cluster_ext_slurm_job_submit_timestamp_seconds{$unified_selector})`, "submit_time", 105, "Job 提交时间戳，Unix 秒。"},
		{"job.query.start_time", "start_time", "开始时间", `max by (job_id) (cluster_ext_slurm_job_start_timestamp_seconds{$unified_selector})`, "start_time", 106, "Job 开始时间戳，Unix 秒。"},
		{"job.query.elapsed_seconds", "elapsed_seconds", "运行时长", `max by (job_id) (cluster_ext_slurm_job_elapsed_seconds{$unified_selector})`, "elapsed_seconds", 107, "Job 已运行秒数。"},
		{"job.query.queue_seconds", "queue_seconds", "排队时长", `max by (job_id) (cluster_ext_slurm_job_queue_duration_seconds{$unified_selector})`, "queue_seconds", 108, "Job 排队秒数。"},
		{"job.query.time_limit_seconds", "time_limit_seconds", "时间限制", `max by (job_id) (cluster_ext_slurm_job_time_limit_seconds{$unified_selector})`, "time_limit_seconds", 109, "Job 时间限制秒数。"},
		{"job.query.time_left_seconds", "time_left_seconds", "剩余时间", `max by (job_id) (cluster_ext_slurm_job_time_left_seconds{$unified_selector})`, "time_left_seconds", 110, "Job 剩余运行秒数。"},
		{"job.query.cpu", "cpu", "实际 CPU 使用核数", `sum by (job_id) (rate(node_ext_slurm_job_cpu_seconds_total{$unified_node_selector}[$rate_window]))`, "cpu", 120, "节点 exporter 采集的 Job CPU seconds rate。"},
		{"job.query.memory_rss", "memory_rss", "RSS 内存", `sum by (job_id) (node_ext_slurm_job_memory_rss_bytes{$unified_node_selector})`, "memory", 121, "进程 RSS 内存兜底值。"},
		{"job.query.memory_cgroup", "memory_cgroup", "Cgroup 当前内存", `sum by (job_id) (node_ext_slurm_job_cgroup_memory_current_bytes{$unified_node_selector})`, "memory", 122, "优先作为作业内存使用量。"},
		{"job.query.read", "read", "读取速率", `sum by (job_id) (rate(node_ext_slurm_job_read_bytes_total{$unified_node_selector}[$rate_window]))`, "read_bps", 123, "Job 读取速率。"},
		{"job.query.write", "write", "写入速率", `sum by (job_id) (rate(node_ext_slurm_job_write_bytes_total{$unified_node_selector}[$rate_window]))`, "write_bps", 124, "Job 写入速率。"},
		{"job.query.processes", "processes", "进程数", `sum by (job_id) (node_ext_slurm_job_processes{$unified_node_selector})`, "processes", 125, "Job 进程数。"},
		{"job.query.gpu_memory", "gpu_memory", "GPU 显存", `sum by (job_id) (node_ext_slurm_job_gpu_memory_used_bytes{$unified_node_selector})`, "gpu_memory", 130, "Job GPU 显存。"},
		{"job.query.gpu_processes", "gpu_processes", "GPU 进程", `sum by (job_id) (node_ext_slurm_job_gpu_processes{$unified_node_selector})`, "gpu_processes", 131, "Job GPU 进程数。"},
		{"job.query.gpu_process_memory", "gpu_process_memory", "GPU 进程显存兜底", `sum by (job_id) (node_ext_gpu_process_memory_used_bytes{$unified_node_selector})`, "gpu_memory", 132, "GPU 进程显存兜底。"},
		{"job.query.gpu_info", "gpu_info", "GPU 分配信息", `max by (job_id,user,uuid,process,instance,cuda_visible_devices,slurm_step_gpus,slurm_job_gpus) (node_ext_slurm_job_gpu_allocation_info{$unified_node_selector})`, "gpu_indexes", 133, "补充 GPU UUID、序号和进程名。"},
		{"job.query.program_info", "program_info", "程序信息", `max by (job_id,user,state,program) (node_ext_slurm_program_job_info{$unified_node_selector})`, "job_name", 140, "节点侧程序信息。"},
		{"job.query.hpc_cpu", "cpu", "HPC CPU 兼容", `sum by ($job_id_label) (rate(hpc_job_cpu_seconds_total{$hpc_selector}[$rate_window]))`, "cpu", 200, "兼容 hpc_job_cpu_seconds_total。"},
		{"job.query.hpc_memory_rss", "memory_rss", "HPC RSS 内存兼容", `sum by ($job_id_label) (hpc_job_memory_rss_bytes{$hpc_selector})`, "memory", 201, "兼容 hpc_job_memory_rss_bytes。"},
		{"job.query.hpc_read", "read", "HPC 读取兼容", `sum by ($job_id_label) (rate(hpc_job_io_read_bytes_total{$hpc_selector}[$rate_window]))`, "read_bps", 202, "兼容 hpc_job_io_read_bytes_total。"},
		{"job.query.hpc_write", "write", "HPC 写入兼容", `sum by ($job_id_label) (rate(hpc_job_io_write_bytes_total{$hpc_selector}[$rate_window]))`, "write_bps", 203, "兼容 hpc_job_io_write_bytes_total。"},
		{"job.query.hpc_processes", "processes", "HPC 进程数兼容", `sum by ($job_id_label) (hpc_job_processes{$hpc_selector})`, "processes", 204, "兼容 hpc_job_processes。"},
		{"job.query.hpc_info", "hpc_info", "HPC 标签信息兼容", `max by ($job_id_label,$user_label,$node_label,$role_label) (hpc_job_processes{$hpc_selector})`, "job_name", 205, "兼容 HPC 标签信息。"},
		{"job.query.legacy_slurm_info", "slurm_info", "旧 Slurm 程序信息兼容", `max by ($job_id_label,$user_label,$node_label,$role_label,jobname,state,program,source) (slurm_real_program_local_job_info{$hpc_selector})`, "job_name", 206, "兼容旧 Slurm 程序信息。"},
	}
	patches := make([]platformVariableConfigPatch, 0, len(items))
	for _, item := range items {
		patches = append(patches, platformVariableConfigPatch{
			Key:              item.key,
			Name:             item.name,
			SourceType:       "job_monitoring",
			ValueType:        "query",
			ScopeType:        "job",
			Priority:         item.order,
			Description:      item.description,
			RefreshSeconds:   60,
			RetentionSeconds: 7 * 24 * 3600,
			Config: models.JSONB{
				"kind":            item.kind,
				"query":           item.query,
				"preview_field":   item.preview,
				"display_section": "job_query",
				"display_order":   item.order,
				"display_enabled": true,
			},
		})
	}
	return patches
}

func jobAggregationRuleVariablePatches() []platformVariableConfigPatch {
	rules := []struct {
		key         string
		name        string
		kind        string
		order       int
		description string
		actions     []any
	}{
		{"job.aggregation.cpu", "聚合 CPU 使用核数", "cpu", 300, "把 CPU seconds rate 查询结果写入作业 CPU 使用核数。", []any{models.JSONB{"op": "set_field", "target": "cpu"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.memory_cgroup", "聚合 Cgroup 内存", "memory_cgroup", 301, "优先把 cgroup 当前内存写入作业内存。", []any{models.JSONB{"op": "set_field", "target": "memory"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.memory_rss", "聚合 RSS 内存", "memory_rss", 302, "当 cgroup 内存不存在时使用 RSS 内存兜底。", []any{models.JSONB{"op": "set_field_if_zero", "target": "memory"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.read", "聚合读取速率", "read", 303, "把读取速率写入作业读取字段。", []any{models.JSONB{"op": "set_field", "target": "read_bps"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.write", "聚合写入速率", "write", 304, "把写入速率写入作业写入字段。", []any{models.JSONB{"op": "set_field", "target": "write_bps"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.processes", "聚合进程数", "processes", 305, "把进程数写入作业进程字段。", []any{models.JSONB{"op": "set_field", "target": "processes"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.allocated_cpu", "聚合申请 CPU", "allocated_cpu", 306, "把 Slurm Job 级申请 CPU 写入申请核数；CPU 利用率由 job.cpu_usage_percent 派生变量计算。", []any{models.JSONB{"op": "set_allocated_cpu", "source": "cluster_ext_slurm_job_cpus_requested", "accuracy": "job"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.allocated_memory", "聚合申请内存", "allocated_memory", 307, "把 Slurm Job 级申请内存写入申请内存。", []any{models.JSONB{"op": "set_allocated_memory"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.allocated_gpu", "聚合申请 GPU", "allocated_gpu", 308, "把 Slurm Job 级申请 GPU 写入申请 GPU 数。", []any{models.JSONB{"op": "set_field", "target": "allocated_gpu"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.gpu_memory", "聚合 GPU 显存", "gpu_memory", 309, "把 Job GPU 显存写入作业 GPU 显存字段。", []any{models.JSONB{"op": "set_field", "target": "gpu_memory"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.gpu_process_memory", "聚合 GPU 进程显存兜底", "gpu_process_memory", 310, "当 Job GPU 显存为空时使用 GPU 进程显存兜底。", []any{models.JSONB{"op": "set_field_if_zero", "target": "gpu_memory"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.gpu_processes", "聚合 GPU 进程数", "gpu_processes", 311, "把 GPU 进程数写入作业 GPU 进程字段。", []any{models.JSONB{"op": "set_field", "target": "gpu_processes"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.submit_time", "聚合提交时间", "submit_time", 312, "把 Unix 秒时间戳转换为作业提交时间。", []any{models.JSONB{"op": "set_time_field", "target": "submit_time"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.start_time", "聚合开始时间", "start_time", 313, "把 Unix 秒时间戳转换为作业开始时间。", []any{models.JSONB{"op": "set_time_field", "target": "start_time"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.elapsed_seconds", "聚合运行时长", "elapsed_seconds", 314, "把运行时长秒数写入作业运行时长字段。", []any{models.JSONB{"op": "set_field", "target": "elapsed_seconds"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.queue_seconds", "聚合排队时长", "queue_seconds", 315, "把排队秒数写入作业排队时长字段。", []any{models.JSONB{"op": "set_field", "target": "queue_seconds"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.time_limit_seconds", "聚合时间限制", "time_limit_seconds", 316, "把时间限制秒数写入作业时间限制字段。", []any{models.JSONB{"op": "set_field", "target": "time_limit_seconds"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.time_left_seconds", "聚合剩余时间", "time_left_seconds", 317, "把剩余秒数写入作业剩余时间字段。", []any{models.JSONB{"op": "set_field", "target": "time_left_seconds"}, models.JSONB{"op": "touch"}}},
		{"job.aggregation.cluster_info", "聚合 Slurm 作业信息", "cluster_info", 320, "从 Slurm 作业信息标签补充名称、用户、状态、分区等字段。", jobInfoAggregationActions(false, "cluster_ext_slurm")},
		{"job.aggregation.cluster_state", "聚合 Slurm 作业状态", "cluster_state", 321, "从 Slurm 状态标签补充作业状态。", jobInfoAggregationActions(false, "cluster_ext_slurm")},
		{"job.aggregation.hpc_info", "聚合 HPC 标签信息", "hpc_info", 322, "从 hpc_job 兼容标签补充节点、用户、角色等字段。", jobInfoAggregationActions(true, "")},
		{"job.aggregation.legacy_slurm_info", "聚合旧 Slurm 程序信息", "slurm_info", 323, "从旧 Slurm 程序信息标签补充程序、状态和来源。", jobInfoAggregationActions(true, "")},
		{"job.aggregation.program_info", "聚合程序信息", "program_info", 324, "从节点侧程序信息补充程序列表。", jobInfoAggregationActions(true, "node_ext_slurm_program")},
		{"job.aggregation.gpu_info", "聚合 GPU 分配信息", "gpu_info", 325, "从 GPU 分配信息补充 GPU 序号、UUID 和进程名。", jobInfoAggregationActions(true, "node_ext_gpu")},
	}
	patches := make([]platformVariableConfigPatch, 0, len(rules))
	for _, rule := range rules {
		patches = append(patches, platformVariableConfigPatch{
			Key:              rule.key,
			Name:             rule.name,
			SourceType:       "job_monitoring",
			ValueType:        "table",
			ScopeType:        "job",
			Priority:         rule.order,
			Description:      rule.description,
			RefreshSeconds:   60,
			RetentionSeconds: 7 * 24 * 3600,
			Config: models.JSONB{
				"display_section": "job_aggregation",
				"display_order":   rule.order,
				"display_enabled": true,
				"kind":            rule.kind,
				"preview_field":   "job_id",
				"actions":         rule.actions,
			},
		})
	}
	return patches
}

func jobSupportQueryVariablePatches() []platformVariableConfigPatch {
	items := []struct {
		key         string
		name        string
		kind        string
		query       string
		order       int
		labels      models.JSONB
		description string
	}{
		{
			key:   "job.support.gpu_device_info",
			name:  "GPU 设备信息辅助查询",
			kind:  "gpu_device_info",
			query: `max by (instance,uuid,index) (node_ext_gpu_info{$unified_node_selector})`,
			order: 330,
			labels: models.JSONB{
				"uuid":  "uuid",
				"index": "index",
			},
			description: "作业监控用于把 GPU UUID 映射为 GPU 序号。",
		},
		{
			key:   "job.support.gpu_device_utilization",
			name:  "GPU 设备利用率辅助查询",
			kind:  "gpu_device_utilization",
			query: `max by (instance,uuid) (node_ext_gpu_utilization_ratio{$unified_node_selector} * 100)`,
			order: 331,
			labels: models.JSONB{
				"uuid": "uuid",
			},
			description: "作业监控用于根据 GPU UUID 补充作业 GPU 利用率。",
		},
	}
	patches := make([]platformVariableConfigPatch, 0, len(items))
	for _, item := range items {
		patches = append(patches, platformVariableConfigPatch{
			Key:              item.key,
			Name:             item.name,
			SourceType:       "job_monitoring",
			ValueType:        "query",
			ScopeType:        "job",
			Priority:         item.order,
			Description:      item.description,
			RefreshSeconds:   60,
			RetentionSeconds: 7 * 24 * 3600,
			Config: models.JSONB{
				"display_section": "job_support_query",
				"display_order":   item.order,
				"display_enabled": true,
				"kind":            item.kind,
				"query":           item.query,
				"labels":          item.labels,
			},
		})
	}
	return patches
}

func jobTopVariablePatches() []platformVariableConfigPatch {
	items := []struct {
		key          string
		name         string
		responseKey  string
		sortBy       string
		positiveOnly bool
		order        int
		description  string
	}{
		{"job.top.cpu", "CPU TOP", "top_cpu", "cpu", false, 340, "作业监控 CPU 消耗 TOP 列表配置。"},
		{"job.top.memory", "内存 TOP", "top_memory", "memory", false, 341, "作业监控内存消耗 TOP 列表配置。"},
		{"job.top.io", "IO TOP", "top_io", "io", false, 342, "作业监控 IO 消耗 TOP 列表配置。"},
		{"job.top.gpu", "GPU TOP", "top_gpu", "gpu_memory", true, 343, "作业监控 GPU 显存消耗 TOP 列表配置。"},
	}
	patches := make([]platformVariableConfigPatch, 0, len(items))
	for _, item := range items {
		patches = append(patches, platformVariableConfigPatch{
			Key:              item.key,
			Name:             item.name,
			SourceType:       "job_monitoring",
			ValueType:        "table",
			ScopeType:        "job",
			Priority:         item.order,
			Description:      item.description,
			RefreshSeconds:   60,
			RetentionSeconds: 7 * 24 * 3600,
			Config: models.JSONB{
				"display_section": "job_top",
				"display_order":   item.order,
				"display_enabled": true,
				"response_key":    item.responseKey,
				"sort_by":         item.sortBy,
				"limit":           5,
				"positive_only":   item.positiveOnly,
			},
		})
	}
	return patches
}

func jobSummaryVariablePatches() []platformVariableConfigPatch {
	items := []struct {
		key         string
		name        string
		target      string
		op          string
		field       string
		value       string
		valueType   string
		unit        string
		order       int
		description string
	}{
		{"job.summary.running_jobs", "运行作业数", "running_jobs", "count", "", "", "number", "count", 350, "作业监控顶部运行作业数。"},
		{"job.summary.active_users", "活跃用户数", "active_users", "unique_count", "users", "", "number", "count", 351, "作业监控顶部活跃用户数。"},
		{"job.summary.total_cpu", "CPU 使用核数合计", "total_cpu", "sum", "cpu", "", "number", "cores", 352, "作业实际 CPU 使用核数合计。"},
		{"job.summary.total_allocated_cpu", "申请 CPU 合计", "total_allocated_cpu", "sum", "allocated_cpu", "", "number", "cores", 353, "作业申请 CPU 合计。"},
		{"job.summary.total_memory", "内存合计", "total_memory", "sum", "memory", "", "number", "B", 354, "作业内存使用合计。"},
		{"job.summary.total_read_bps", "读取速率合计", "total_read_bps", "sum", "read_bps", "", "number", "B/s", 355, "作业读取速率合计。"},
		{"job.summary.total_write_bps", "写入速率合计", "total_write_bps", "sum", "write_bps", "", "number", "B/s", 356, "作业写入速率合计。"},
		{"job.summary.total_processes", "进程数合计", "total_processes", "sum", "processes", "", "number", "count", 357, "作业进程数合计。"},
		{"job.summary.total_allocated_gpu", "申请 GPU 合计", "total_allocated_gpu", "sum", "allocated_gpu", "", "number", "count", 358, "作业申请 GPU 合计。"},
		{"job.summary.total_gpu_memory", "GPU 显存合计", "total_gpu_memory", "sum", "gpu_memory", "", "number", "B", 359, "作业 GPU 显存合计。"},
		{"job.summary.total_gpu_processes", "GPU 进程合计", "total_gpu_processes", "sum", "gpu_processes", "", "number", "count", 360, "作业 GPU 进程数合计。"},
		{"job.summary.idle_jobs", "疑似闲置作业数", "idle_jobs", "count_eq", "health", "idle", "number", "count", 361, "健康状态为 idle 的作业数。"},
		{"job.summary.overloaded_jobs", "疑似超额作业数", "overloaded_jobs", "count_eq", "health", "overloaded", "number", "count", 362, "健康状态为 overloaded 的作业数。"},
		{"job.summary.unbounded_memory_jobs", "未限制内存作业数", "unbounded_memory_jobs", "count_false", "memory_limit_set", "", "number", "count", 363, "未设置内存限制的作业数。"},
	}
	patches := make([]platformVariableConfigPatch, 0, len(items))
	for _, item := range items {
		patches = append(patches, platformVariableConfigPatch{
			Key:              item.key,
			Name:             item.name,
			SourceType:       "job_monitoring",
			ValueType:        item.valueType,
			ScopeType:        "job",
			Unit:             item.unit,
			Priority:         item.order,
			Description:      item.description,
			RefreshSeconds:   60,
			RetentionSeconds: 7 * 24 * 3600,
			Config: models.JSONB{
				"display_section": "job_summary",
				"display_order":   item.order,
				"display_enabled": true,
				"target":          item.target,
				"op":              item.op,
				"field":           item.field,
				"value":           item.value,
			},
		})
	}
	return patches
}

func dataSourceDiscoveryVariablePatches() []platformVariableConfigPatch {
	items := []struct {
		key         string
		name        string
		query       string
		order       int
		description string
	}{
		{"datasource.discovery.up", "Prometheus up 发现", `up{$selector}`, 1000, "通过 Prometheus up 指标发现 exporter 目标。"},
		{"datasource.discovery.node_ext", "node_ext 节点发现", `node_ext_exporter_collector_up{site="$cluster"} * 0 + 1`, 1001, "通过 node_ext exporter 发现节点。"},
		{"datasource.discovery.nvidia_smi", "NVIDIA SMI 节点发现", `nvidia_smi_utilization_gpu_ratio{$selector} * 0 + 1`, 1002, "通过 NVIDIA SMI 指标发现 GPU 节点。"},
		{"datasource.discovery.ipmi_power", "IPMI 功耗节点发现", `ipmi_power_watts{$selector} * 0 + 1`, 1003, "通过 IPMI 功耗指标发现 BMC 采集目标。"},
		{"datasource.discovery.ipmi_total_power", "IPMI 总功耗节点发现", `ipmi_total_power_watts{$selector} * 0 + 1`, 1004, "通过 IPMI 总功耗指标发现 BMC 采集目标。"},
		{"datasource.discovery.gpfs_read", "GPFS 读节点发现", `gpfs_api_node_read_bps{$selector} * 0 + 1`, 1005, "通过旧 GPFS 节点读取指标发现存储节点。"},
		{"datasource.discovery.gpfs_write", "GPFS 写节点发现", `gpfs_api_node_write_bps{$selector} * 0 + 1`, 1006, "通过旧 GPFS 节点写入指标发现存储节点。"},
		{"datasource.discovery.cluster_ext_gpfs_node_read", "cluster_ext GPFS 节点读发现", `cluster_ext_gpfs_api_node_read_bps{site="$cluster"} * 0 + 1`, 1007, "通过 cluster_ext GPFS 节点读取指标发现存储节点。"},
		{"datasource.discovery.cluster_ext_gpfs_node_write", "cluster_ext GPFS 节点写发现", `cluster_ext_gpfs_api_node_write_bps{site="$cluster"} * 0 + 1`, 1008, "通过 cluster_ext GPFS 节点写入指标发现存储节点。"},
	}
	patches := make([]platformVariableConfigPatch, 0, len(items))
	for _, item := range items {
		patches = append(patches, platformVariableConfigPatch{
			Key:              item.key,
			Name:             item.name,
			SourceType:       "datasource",
			ValueType:        "query",
			ScopeType:        "cluster",
			Priority:         item.order,
			Description:      item.description,
			RefreshSeconds:   300,
			RetentionSeconds: 7 * 24 * 3600,
			Config: models.JSONB{
				"display_section": "datasource_discovery",
				"display_order":   item.order,
				"display_enabled": true,
				"query":           item.query,
			},
		})
	}
	return patches
}

func schedulerVariablePatches() []platformVariableConfigPatch {
	return []platformVariableConfigPatch{
		{
			Key:              "scheduler.slurm.valid_job_states",
			Name:             "Slurm 有效作业状态",
			SourceType:       "scheduler",
			ValueType:        "enum",
			ScopeType:        "global",
			Priority:         900,
			Description:      "作业监控用于判断 Slurm 调度信息是否有效的状态集合。",
			RefreshSeconds:   3600,
			RetentionSeconds: 7 * 24 * 3600,
			Config: models.JSONB{
				"display_section": "scheduler_rules",
				"display_order":   900,
				"display_enabled": true,
				"values": []any{
					"BOOT_FAIL", "CANCELLED", "COMPLETED", "CONFIGURING", "COMPLETING", "DEADLINE",
					"FAILED", "NODE_FAIL", "OUT_OF_MEMORY", "PENDING", "PREEMPTED", "REQUEUED",
					"RESIZING", "REVOKED", "RUNNING", "SIGNALING", "SPECIAL_EXIT", "STAGE_OUT",
					"STOPPED", "SUSPENDED", "TIMEOUT",
				},
			},
		},
	}
}

func jobInfoAggregationActions(includeInstanceNode bool, source string) []any {
	actions := []any{
		models.JSONB{"op": "collect_from_label", "target": "nodes", "label": "$node_label"},
		models.JSONB{"op": "collect_from_label", "target": "roles", "label": "$role_label"},
		models.JSONB{"op": "set_from_label_if_empty", "target": "partition", "label": "partition"},
		models.JSONB{"op": "set_job_name_if_empty"},
		models.JSONB{"op": "set_from_label", "target": "state", "label": "state"},
		models.JSONB{"op": "collect_from_label", "target": "programs", "label": "program"},
		models.JSONB{"op": "collect_gpu_device", "label": "uuid", "labels": []any{"cuda_visible_devices", "slurm_step_gpus", "slurm_job_gpus"}},
		models.JSONB{"op": "collect_gpu_indexes", "labels": []any{"cuda_visible_devices", "slurm_step_gpus", "slurm_job_gpus"}},
		models.JSONB{"op": "collect_from_label", "target": "gpu_process_names", "label": "process"},
		models.JSONB{"op": "collect_from_label", "target": "sources", "label": "source"},
		models.JSONB{"op": "touch"},
		models.JSONB{"op": "update_observed_at"},
	}
	if includeInstanceNode {
		actions = append(actions, models.JSONB{"op": "collect_instance_hostname", "target": "nodes"})
	}
	if source != "" {
		actions = append(actions, models.JSONB{"op": "add_source", "value": source})
	}
	return actions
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

func nodeExtPlatformVariablePatches() []platformVariableConfigPatch {
	items := []struct {
		key       string
		name      string
		field     string
		query     string
		valueType string
		unit      string
		ttl       int
		colType   string
		order     int
	}{
		{"node_ext.health.status", "在线", "node_up", `node_ext_exporter_collector_up{site="$cluster",collector="system"}`, "enum", "", 60, "status", 200},
		{"node_ext.cpu_usage_percent", "CPU", "cpu_usage", `node_ext_node_cpu_usage_ratio{site="$cluster"} * 100`, "number", "%", 60, "stat", 201},
		{"node_ext.memory_usage_percent", "内存", "memory_usage", `node_ext_node_memory_usage_ratio{site="$cluster"} * 100`, "number", "%", 60, "stat", 202},
		{"node_ext.load1", "Load1", "load1", `node_ext_node_load1{site="$cluster"}`, "number", "", 60, "stat", 203},
		{"node_ext.network_receive_bps", "接收带宽", "network_rx", `sum by (instance) (node_ext_node_network_receive_bytes_per_second{site="$cluster",device!~"lo|docker.*|veth.*|br.*"})`, "number", "B/s", 60, "stat", 204},
		{"node_ext.network_transmit_bps", "发送带宽", "network_tx", `sum by (instance) (node_ext_node_network_transmit_bytes_per_second{site="$cluster",device!~"lo|docker.*|veth.*|br.*"})`, "number", "B/s", 60, "stat", 205},
		{"node_ext.gpu_usage_percent", "GPU", "gpu_utilization", `avg by (instance) (node_ext_gpu_utilization_ratio{site="$cluster"} * 100)`, "number", "%", 60, "stat", 210},
		{"node_ext.gpu_temperature_celsius", "GPU 温度", "gpu_temperature", `avg by (instance) (node_ext_gpu_temperature_celsius{site="$cluster"})`, "number", "C", 60, "stat", 211},
		{"node_ext.ipmi_inlet_temperature_celsius", "进风温度", "ipmi_inlet_temperature", `avg by (instance) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~".*Inlet.*Temp.*|.*inlet.*temp.*"})`, "number", "C", 1800, "stat", 220},
		{"node_ext.ipmi_outlet_temperature_celsius", "出风温度", "ipmi_outlet_temperature", `avg by (instance) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~".*Outlet.*Temp.*|.*outlet.*temp.*"})`, "number", "C", 1800, "stat", 221},
		{"node_ext.ipmi_cpu_temperature_celsius", "CPU 温度", "ipmi_cpu_temperature", `avg by (instance) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~"CPU.*Temp.*|.*CPU.*Temp.*"})`, "number", "C", 1800, "stat", 222},
		{"node_ext.ipmi_power_watts", "整机功耗", "ipmi_power", `avg by (instance) (node_ext_ipmi_power_watts{site="$cluster",name=~".*Total.*Power.*|.*total.*power.*|Sys_Total_Power"})`, "number", "W", 1800, "stat", 223},
		{"node_ext.psu_power_watts", "PSU 功耗", "psu_power", `avg by (instance) (node_ext_ipmi_power_watts{site="$cluster",name=~".*PSU.*Power.*|.*PwrSupply.*|Power[0-9]+"})`, "number", "W", 1800, "stat", 224},
		{"node_ext.local_disk_read_iops", "本地盘读 IOPS", "local_disk_read_iops", `sum by (instance) (rate(node_ext_node_disk_reads_completed_total{site="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, "number", "IOPS", 60, "stat", 230},
		{"node_ext.local_disk_write_iops", "本地盘写 IOPS", "local_disk_write_iops", `sum by (instance) (rate(node_ext_node_disk_writes_completed_total{site="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, "number", "IOPS", 60, "stat", 231},
		{"node_ext.local_disk_read_bps", "本地盘读取", "local_disk_read_bps", `sum by (instance) (rate(node_ext_node_disk_read_bytes_total{site="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, "number", "B/s", 60, "stat", 232},
		{"node_ext.local_disk_write_bps", "本地盘写入", "local_disk_write_bps", `sum by (instance) (rate(node_ext_node_disk_written_bytes_total{site="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, "number", "B/s", 60, "stat", 233},
		{"node_ext.filesystem_usage_percent", "本地文件系统", "filesystem_usage", `max by (instance) (node_ext_node_filesystem_usage_ratio{site="$cluster",mountpoint!~"/run.*|/sys.*|/var/lib/docker.*"} * 100)`, "number", "%", 60, "stat", 234},
		{"node_ext.ib.status", "IB", "ib_up", `min by (instance) (node_ext_ib_port_up{site="$cluster"})`, "enum", "", 60, "status", 240},
		{"node_ext.service.status", "服务", "service_up", `min by (instance) (node_ext_service_up{site="$cluster"})`, "enum", "", 60, "status", 241},
		{"node_ext.edac_errors", "内存纠错", "edac_errors", `sum by (instance) (node_ext_edac_memory_ce_count_total{site="$cluster"} + node_ext_edac_memory_ue_count_total{site="$cluster"})`, "number", "count", 60, "stat", 250},
		{"node_ext.pcie_errors", "PCIe AER", "pcie_errors", `sum by (instance) (node_ext_pcie_aer_correctable_total{site="$cluster"})`, "number", "count", 60, "stat", 251},
	}
	patches := make([]platformVariableConfigPatch, 0, len(items))
	for _, item := range items {
		patches = append(patches, platformVariableConfigPatch{
			Key:              item.key,
			Name:             item.name,
			SourceType:       "node_health",
			ValueType:        item.valueType,
			ScopeType:        "node",
			Unit:             item.unit,
			Priority:         item.order,
			RefreshSeconds:   item.ttl,
			RetentionSeconds: 7 * 24 * 3600,
			Config: models.JSONB{
				"field":           item.field,
				"query":           item.query,
				"display_section": "node_health",
				"display_order":   item.order,
				"display_enabled": true,
				"column_type":     item.colType,
				"ttl_seconds":     item.ttl,
			},
			Description: item.name + "节点健康变量，适配 node_ext exporter。",
		})
	}
	return patches
}

func monitoringBlockVariablePatches() []platformVariableConfigPatch {
	items := []struct {
		key       string
		blockKey  string
		name      string
		unit      string
		query     string
		nodeQuery string
		order     int
	}{
		{"cluster.cpu_usage_percent", "cpu_usage", "集群平均 CPU 使用率", "%", `avg by (site) (node_ext_node_cpu_usage_ratio{site="$cluster"} * 100)`, `avg (node_ext_node_cpu_usage_ratio{site="$cluster",instance=~"$hostname:.*"} * 100)`, 400},
		{"cluster.memory_usage_percent", "memory_usage", "集群平均内存使用率", "%", `avg by (site) (node_ext_node_memory_usage_ratio{site="$cluster"} * 100)`, `avg (node_ext_node_memory_usage_ratio{site="$cluster",instance=~"$hostname:.*"} * 100)`, 401},
		{"cluster.load1", "load1", "集群平均 Load1", "", `avg by (site) (node_ext_node_load1{site="$cluster"})`, `node_ext_node_load1{site="$cluster",instance=~"$hostname:.*"}`, 402},
		{"cluster.network_receive_bps", "network_rx", "集群总接收带宽", "B/s", `sum by (site) (node_ext_node_network_receive_bytes_per_second{site="$cluster",device!~"lo|docker.*|veth.*|br.*"})`, `sum (node_ext_node_network_receive_bytes_per_second{site="$cluster",instance=~"$hostname:.*",device!~"lo|docker.*|veth.*|br.*"})`, 403},
		{"cluster.network_transmit_bps", "network_tx", "集群总发送带宽", "B/s", `sum by (site) (node_ext_node_network_transmit_bytes_per_second{site="$cluster",device!~"lo|docker.*|veth.*|br.*"})`, `sum (node_ext_node_network_transmit_bytes_per_second{site="$cluster",instance=~"$hostname:.*",device!~"lo|docker.*|veth.*|br.*"})`, 404},
		{"cluster.io_wait_percent", "io_wait", "集群平均 IO Wait", "%", `avg by (site) (node_ext_node_cpu_iowait_ratio{site="$cluster"} * 100)`, `avg (node_ext_node_cpu_iowait_ratio{site="$cluster",instance=~"$hostname:.*"} * 100)`, 405},
		{"node.detail.swap_used_bytes", "swap_used", "Swap 使用", "B", `sum by (site) (node_ext_node_swap_used_bytes{site="$cluster"})`, `node_ext_node_swap_used_bytes{site="$cluster",instance=~"$hostname:.*"}`, 420},
		{"node.detail.processes_total", "processes", "进程数", "count", `sum by (site) (node_ext_node_processes_total{site="$cluster"})`, `node_ext_node_processes_total{site="$cluster",instance=~"$hostname:.*"}`, 421},
		{"node.detail.zombie_processes", "zombies", "僵尸进程", "count", `sum by (site) (node_ext_node_processes_zombie{site="$cluster"})`, `node_ext_node_processes_zombie{site="$cluster",instance=~"$hostname:.*"}`, 422},
		{"node.detail.pressure_cpu_avg10_percent", "pressure_cpu", "CPU Pressure 10s", "%", `avg by (site) (node_ext_node_pressure_avg10{site="$cluster",resource="cpu",type="some"})`, `node_ext_node_pressure_avg10{site="$cluster",instance=~"$hostname:.*",resource="cpu",type="some"}`, 423},
		{"node.detail.pressure_memory_avg10_percent", "pressure_memory", "内存 Pressure 10s", "%", `avg by (site) (node_ext_node_pressure_avg10{site="$cluster",resource="memory",type="some"})`, `node_ext_node_pressure_avg10{site="$cluster",instance=~"$hostname:.*",resource="memory",type="some"}`, 424},
		{"node.detail.pressure_io_avg10_percent", "pressure_io", "IO Pressure 10s", "%", `avg by (site) (node_ext_node_pressure_avg10{site="$cluster",resource="io",type="some"})`, `node_ext_node_pressure_avg10{site="$cluster",instance=~"$hostname:.*",resource="io",type="some"}`, 425},
		{"node.detail.network_errors_per_second", "network_errors", "网络错误", "ops/s", `sum by (site) (rate(node_ext_node_network_receive_errors_total{site="$cluster"}[5m]) + rate(node_ext_node_network_transmit_errors_total{site="$cluster"}[5m]))`, `sum (rate(node_ext_node_network_receive_errors_total{site="$cluster",instance=~"$hostname:.*"}[5m]) + rate(node_ext_node_network_transmit_errors_total{site="$cluster",instance=~"$hostname:.*"}[5m]))`, 426},
		{"node.detail.tcp_retrans_per_second", "tcp_retrans", "TCP 重传", "ops/s", `sum by (site) (rate(node_ext_node_netstat_tcp_retranssegs{site="$cluster"}[5m]))`, `sum (rate(node_ext_node_netstat_tcp_retranssegs{site="$cluster",instance=~"$hostname:.*"}[5m]))`, 427},
		{"node.detail.disk_busy_seconds_per_second", "disk_busy", "磁盘繁忙时间", "s/s", `sum by (site) (rate(node_ext_node_disk_io_time_seconds_total{site="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, `sum (rate(node_ext_node_disk_io_time_seconds_total{site="$cluster",instance=~"$hostname:.*",device!~"loop.*|dm-.*|ram.*"}[5m]))`, 428},
		{"gpu.cluster.usage_percent", "gpu_utilization", "集群 GPU 利用率", "%", `avg by (site) (node_ext_gpu_utilization_ratio{site="$cluster"} * 100)`, `avg (node_ext_gpu_utilization_ratio{site="$cluster",instance=~"$hostname:.*"} * 100)`, 406},
		{"gpu.cluster.memory_usage_percent", "gpu_memory_usage", "显存使用率", "%", `(sum by (site) (node_ext_gpu_memory_used_bytes{site="$cluster"}) / sum by (site) (node_ext_gpu_memory_total_bytes{site="$cluster"})) * 100`, `(sum (node_ext_gpu_memory_used_bytes{site="$cluster",instance=~"$hostname:.*"}) / sum (node_ext_gpu_memory_total_bytes{site="$cluster",instance=~"$hostname:.*"})) * 100`, 407},
		{"gpu.cluster.temperature_celsius", "gpu_temperature", "GPU 平均温度", "C", `avg by (site) (node_ext_gpu_temperature_celsius{site="$cluster"})`, `avg (node_ext_gpu_temperature_celsius{site="$cluster",instance=~"$hostname:.*"})`, 408},
		{"gpu.cluster.power_watts", "gpu_power", "GPU 平均功率", "W", `avg by (site) (node_ext_gpu_power_watts{site="$cluster"})`, `avg (node_ext_gpu_power_watts{site="$cluster",instance=~"$hostname:.*"})`, 409},
		{"gpu.cluster.memory_clock_mhz", "gpu_memory_clock", "GPU 显存频率", "MHz", `avg by (site) (node_ext_gpu_clock_memory_mhz{site="$cluster"})`, `avg (node_ext_gpu_clock_memory_mhz{site="$cluster",instance=~"$hostname:.*"})`, 410},
		{"gpu.cluster.process_memory_bytes", "gpu_process_memory", "GPU 进程显存", "B", `sum by (site) (node_ext_gpu_process_memory_used_bytes{site="$cluster"})`, `sum (node_ext_gpu_process_memory_used_bytes{site="$cluster",instance=~"$hostname:.*"})`, 411},
		{"hardware.fan_speed_rpm", "fan_speed", "风扇转速", "RPM", `avg by (site) (node_ext_ipmi_fan_speed_rpm{site="$cluster"})`, `avg (node_ext_ipmi_fan_speed_rpm{site="$cluster",instance=~"$hostname:.*"})`, 412},
		{"hardware.node_power_watts", "node_power", "平均整机功耗", "W", `avg by (site) (node_ext_ipmi_power_watts{site="$cluster",name=~".*Total.*Power.*|.*total.*power.*|Sys_Total_Power|Total_Power"})`, `avg (node_ext_ipmi_power_watts{site="$cluster",instance=~"$hostname:.*",name=~".*Total.*Power.*|.*total.*power.*|Sys_Total_Power|Total_Power"})`, 413},
		{"hardware.inlet_temperature_celsius", "inlet_temperature", "进风温度", "C", `avg by (site) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~".*Inlet.*Temp.*|.*inlet.*temp.*|Inlet_Temp"})`, `avg (node_ext_ipmi_temperature_celsius{site="$cluster",instance=~"$hostname:.*",name=~".*Inlet.*Temp.*|.*inlet.*temp.*|Inlet_Temp"})`, 414},
		{"hardware.outlet_temperature_celsius", "outlet_temperature", "出风温度", "C", `avg by (site) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~".*Outlet.*Temp.*|.*outlet.*temp.*|Outlet_Temp"})`, `avg (node_ext_ipmi_temperature_celsius{site="$cluster",instance=~"$hostname:.*",name=~".*Outlet.*Temp.*|.*outlet.*temp.*|Outlet_Temp"})`, 415},
		{"hardware.cpu_temperature_celsius", "cpu_temperature", "CPU 温度", "C", `avg by (site) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~"CPU.*Temp.*|.*CPU.*Temp.*|CPU.*DTS"})`, `avg (node_ext_ipmi_temperature_celsius{site="$cluster",instance=~"$hostname:.*",name=~"CPU.*Temp.*|.*CPU.*Temp.*|CPU.*DTS"})`, 416},
		{"hardware.psu_temperature_celsius", "psu_temperature", "PSU 温度", "C", `avg by (site) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~".*PSU.*Temp.*"})`, `avg (node_ext_ipmi_temperature_celsius{site="$cluster",instance=~"$hostname:.*",name=~".*PSU.*Temp.*"})`, 417},
		{"gpfs.cluster.read_bps", "gpfs_read_bps", "GPFS 集群读取", "B/s", `sum by (site) (cluster_ext_gpfs_api_cluster_read_bps{site="$cluster"})`, `sum (cluster_ext_gpfs_api_node_read_bps{site="$cluster",node="$hostname"})`, 430},
		{"gpfs.cluster.write_bps", "gpfs_write_bps", "GPFS 集群写入", "B/s", `sum by (site) (cluster_ext_gpfs_api_cluster_write_bps{site="$cluster"})`, `sum (cluster_ext_gpfs_api_node_write_bps{site="$cluster",node="$hostname"})`, 431},
		{"gpfs.cluster.overall_bps", "gpfs_overall_bps", "GPFS 总吞吐", "B/s", `sum by (site) (cluster_ext_gpfs_api_cluster_overall_bps{site="$cluster"})`, `sum (cluster_ext_gpfs_api_node_overall_bps{site="$cluster",node="$hostname"})`, 432},
		{"gpfs.cluster.read_iops", "gpfs_read_iops", "GPFS 读 IOPS", "IOPS", `sum by (site) (cluster_ext_gpfs_api_cluster_read_iops{site="$cluster"})`, `sum (cluster_ext_gpfs_api_node_read_iops{site="$cluster",node="$hostname"})`, 433},
		{"gpfs.cluster.write_iops", "gpfs_write_iops", "GPFS 写 IOPS", "IOPS", `sum by (site) (cluster_ext_gpfs_api_cluster_write_iops{site="$cluster"})`, `sum (cluster_ext_gpfs_api_node_write_iops{site="$cluster",node="$hostname"})`, 434},
		{"gpfs.cluster.overall_iops", "gpfs_overall_iops", "GPFS 总 IOPS", "IOPS", `sum by (site) (cluster_ext_gpfs_api_cluster_overall_iops{site="$cluster"})`, `sum (cluster_ext_gpfs_api_node_overall_iops{site="$cluster",node="$hostname"})`, 435},
		{"gpfs.storage_pool.data_usage_percent", "gpfs_pool_data_usage", "Storage Pool 数据使用率", "%", `(sum by (site) (cluster_ext_gpfs_api_storage_pool_data_used_bytes{site="$cluster"}) / sum by (site) (cluster_ext_gpfs_api_storage_pool_data_total_bytes{site="$cluster"})) * 100`, ``, 436},
		{"gpfs.storage_pool.metadata_usage_percent", "gpfs_pool_metadata_usage", "Storage Pool 元数据使用率", "%", `(sum by (site) (cluster_ext_gpfs_api_storage_pool_metadata_used_bytes{site="$cluster"}) / sum by (site) (cluster_ext_gpfs_api_storage_pool_metadata_total_bytes{site="$cluster"})) * 100`, ``, 437},
		{"gpfs.storage_pool.data_free_bytes", "gpfs_pool_data_free", "Storage Pool 数据可用", "B", `sum by (site) (cluster_ext_gpfs_api_storage_pool_data_free_bytes{site="$cluster"})`, ``, 438},
		{"gpfs.storage_pool.metadata_free_bytes", "gpfs_pool_metadata_free", "Storage Pool 元数据可用", "B", `sum by (site) (cluster_ext_gpfs_api_storage_pool_metadata_free_bytes{site="$cluster"})`, ``, 439},
		{"gpfs.pdisk.read_bps", "gpfs_pdisk_read", "GPFS 物理盘读取", "B/s", `sum by (site) (rate(cluster_ext_gpfs_api_pdisk_read_bytes_total{site="$cluster"}[5m]))`, ``, 440},
		{"gpfs.pdisk.write_bps", "gpfs_pdisk_write", "GPFS 物理盘写入", "B/s", `sum by (site) (rate(cluster_ext_gpfs_api_pdisk_written_bytes_total{site="$cluster"}[5m]))`, ``, 441},
		{"scheduler.running_jobs", "running_jobs", "运行作业数", "count", `sum by (site) (cluster_ext_slurm_jobs{site="$cluster",state="running"})`, ``, 500},
		{"scheduler.pending_jobs", "pending_jobs", "排队作业数", "count", `sum by (site) (cluster_ext_slurm_jobs{site="$cluster",state="pending"})`, ``, 501},
		{"scheduler.allocated_cpu_cores", "allocated_cpus", "申请 CPU 核数", "cores", `sum by (site) (cluster_ext_slurm_job_cpus_requested{site="$cluster",state="running"})`, ``, 502},
		{"scheduler.allocated_memory_bytes", "allocated_memory", "申请内存", "B", `sum by (site) (cluster_ext_slurm_job_memory_requested_megabytes{site="$cluster",state="running"}) * 1024 * 1024`, ``, 503},
		{"scheduler.allocated_nodes", "allocated_nodes", "申请节点数", "count", `sum by (site) (cluster_ext_slurm_job_nodes_requested{site="$cluster",state="running"})`, ``, 504},
		{"scheduler.allocated_gpu_count", "allocated_gpus", "申请 GPU 数", "GPUs", `sum by (site) (cluster_ext_slurm_job_gpus_requested{site="$cluster",state="running"})`, ``, 505},
		{"scheduler.node_allocated_cpu_cores", "slurm_allocated_cpus", "节点已分配 CPU", "cores", `sum by (site) (cluster_ext_slurm_node_cpus_allocated{site="$cluster"})`, ``, 506},
		{"scheduler.node_allocated_memory_bytes", "slurm_allocated_memory", "节点已分配内存", "B", `sum by (site) (cluster_ext_slurm_node_memory_allocated_megabytes{site="$cluster"}) * 1024 * 1024`, ``, 507},
		{"job.cluster.cpu_usage_cores", "job_cpu_rate", "Job 实际 CPU", "cores", `sum by (site) (rate(node_ext_slurm_job_cpu_seconds_total{site="$cluster"}[5m]))`, `sum (rate(node_ext_slurm_job_cpu_seconds_total{site="$cluster",instance=~"$hostname:.*"}[5m]))`, 520},
		{"job.cluster.memory_rss_bytes", "job_memory_rss", "Job RSS 内存", "B", `sum by (site) (node_ext_slurm_job_memory_rss_bytes{site="$cluster"})`, `sum (node_ext_slurm_job_memory_rss_bytes{site="$cluster",instance=~"$hostname:.*"})`, 521},
		{"job.cluster.read_bps", "job_io_read", "Job 读取", "B/s", `sum by (site) (rate(node_ext_slurm_job_read_bytes_total{site="$cluster"}[5m]))`, `sum (rate(node_ext_slurm_job_read_bytes_total{site="$cluster",instance=~"$hostname:.*"}[5m]))`, 522},
		{"job.cluster.write_bps", "job_io_write", "Job 写入", "B/s", `sum by (site) (rate(node_ext_slurm_job_write_bytes_total{site="$cluster"}[5m]))`, `sum (rate(node_ext_slurm_job_write_bytes_total{site="$cluster",instance=~"$hostname:.*"}[5m]))`, 523},
		{"job.cluster.gpu_usage_percent", "job_gpu_usage", "Job GPU 利用率", "%", `avg by (site) (node_ext_gpu_utilization_ratio{site="$cluster"} * 100)`, `avg (node_ext_gpu_utilization_ratio{site="$cluster",instance=~"$hostname:.*"} * 100)`, 524},
		{"job.cluster.gpu_memory_bytes", "job_gpu_memory", "Job GPU 显存", "B", `sum by (site) (node_ext_slurm_job_gpu_memory_used_bytes{site="$cluster"})`, `sum (node_ext_slurm_job_gpu_memory_used_bytes{site="$cluster",instance=~"$hostname:.*"})`, 525},
		{"job.cluster.gpu_processes", "job_gpu_processes", "Job GPU 进程", "count", `sum by (site) (node_ext_slurm_job_gpu_processes{site="$cluster"})`, `sum (node_ext_slurm_job_gpu_processes{site="$cluster",instance=~"$hostname:.*"})`, 526},
		{"user.active_users", "active_users", "活跃用户数", "count", `count by (site) (cluster_ext_user_login_session_active{site="$cluster"} > 0)`, ``, 600},
		{"user.zombie_process_users", "zombie_process_users", "僵尸进程用户数", "count", `count by (site) (cluster_ext_user_zombie_processes{site="$cluster"} > 0)`, ``, 601},
	}
	patches := make([]platformVariableConfigPatch, 0, len(items))
	for _, item := range items {
		patches = append(patches, platformVariableConfigPatch{
			Key:              item.key,
			Name:             item.name,
			SourceType:       "promql",
			ValueType:        "number",
			ScopeType:        "cluster",
			Unit:             item.unit,
			Priority:         item.order,
			RefreshSeconds:   60,
			RetentionSeconds: 7 * 24 * 3600,
			Config: models.JSONB{
				"query":           item.query,
				"node_query":      item.nodeQuery,
				"block_key":       item.blockKey,
				"display_section": "monitoring_block",
				"display_type":    "line_chart",
				"display_order":   item.order,
				"extract_rule": models.JSONB{
					"subject_type":       "cluster",
					"subject_key":        "{{labels.site}}",
					"value":              "{{value}}",
					"include_raw_labels": true,
					"labels": models.JSONB{
						"site": "{{labels.site}}",
					},
				},
			},
			Description: item.name + "监控变量。",
		})
	}
	return patches
}

func monitoringTableQueryVariablePatches() []platformVariableConfigPatch {
	items := []struct {
		key      string
		name     string
		unit     string
		query    string
		rowKeys  []any
		order    int
		valueTyp string
	}{
		{"gpfs.table.storage_pool.info", "GPFS Storage Pool 信息", "", `cluster_ext_gpfs_api_storage_pool_info{site="$cluster"}`, []any{"filesystem", "pool"}, 700, "number"},
		{"gpfs.table.storage_pool.data_total_bytes", "Storage Pool Data 总量", "B", `cluster_ext_gpfs_api_storage_pool_data_total_bytes{site="$cluster"}`, []any{"filesystem", "pool"}, 701, "number"},
		{"gpfs.table.storage_pool.data_used_bytes", "Storage Pool Data 已用", "B", `cluster_ext_gpfs_api_storage_pool_data_used_bytes{site="$cluster"}`, []any{"filesystem", "pool"}, 702, "number"},
		{"gpfs.table.storage_pool.data_free_bytes", "Storage Pool Data 可用", "B", `cluster_ext_gpfs_api_storage_pool_data_free_bytes{site="$cluster"}`, []any{"filesystem", "pool"}, 703, "number"},
		{"gpfs.table.storage_pool.data_usage_ratio", "Storage Pool Data 使用率", "ratio", `cluster_ext_gpfs_api_storage_pool_data_usage_ratio{site="$cluster"}`, []any{"filesystem", "pool"}, 704, "number"},
		{"gpfs.table.storage_pool.metadata_total_bytes", "Storage Pool Meta 总量", "B", `cluster_ext_gpfs_api_storage_pool_metadata_total_bytes{site="$cluster"}`, []any{"filesystem", "pool"}, 705, "number"},
		{"gpfs.table.storage_pool.metadata_used_bytes", "Storage Pool Meta 已用", "B", `cluster_ext_gpfs_api_storage_pool_metadata_used_bytes{site="$cluster"}`, []any{"filesystem", "pool"}, 706, "number"},
		{"gpfs.table.storage_pool.metadata_free_bytes", "Storage Pool Meta 可用", "B", `cluster_ext_gpfs_api_storage_pool_metadata_free_bytes{site="$cluster"}`, []any{"filesystem", "pool"}, 707, "number"},
		{"gpfs.table.storage_pool.metadata_usage_ratio", "Storage Pool Meta 使用率", "ratio", `cluster_ext_gpfs_api_storage_pool_metadata_usage_ratio{site="$cluster"}`, []any{"filesystem", "pool"}, 708, "number"},
		{"gpfs.table.pdisk.state", "GPFS 物理盘状态", "", `cluster_ext_gpfs_api_pdisk_state{site="$cluster"}`, []any{"recovery_group", "pdisk"}, 720, "number"},
		{"gpfs.table.pdisk.info", "GPFS 物理盘信息", "", `cluster_ext_gpfs_api_pdisk_info{site="$cluster"}`, []any{"recovery_group", "pdisk"}, 721, "number"},
		{"gpfs.table.pdisk.ok", "GPFS 物理盘是否正常", "", `cluster_ext_gpfs_api_pdisk_ok{site="$cluster"}`, []any{"recovery_group", "pdisk"}, 722, "number"},
		{"gpfs.table.pdisk.capacity_bytes", "GPFS 物理盘容量", "B", `cluster_ext_gpfs_api_pdisk_capacity_bytes{site="$cluster"}`, []any{"recovery_group", "pdisk"}, 723, "number"},
		{"gpfs.table.pdisk.free_bytes", "GPFS 物理盘可用", "B", `cluster_ext_gpfs_api_pdisk_free_bytes{site="$cluster"}`, []any{"recovery_group", "pdisk"}, 724, "number"},
		{"gpfs.table.pdisk.io_errors", "GPFS 物理盘 IO 错误", "count", `cluster_ext_gpfs_api_pdisk_io_errors_total{site="$cluster"}`, []any{"recovery_group", "pdisk"}, 725, "number"},
		{"gpfs.table.pdisk.media_errors", "GPFS 物理盘介质错误", "count", `cluster_ext_gpfs_api_pdisk_media_errors_total{site="$cluster"}`, []any{"recovery_group", "pdisk"}, 726, "number"},
		{"gpfs.table.pdisk.checksum_errors", "GPFS 物理盘校验错误", "count", `cluster_ext_gpfs_api_pdisk_checksum_errors_total{site="$cluster"}`, []any{"recovery_group", "pdisk"}, 727, "number"},
		{"gpfs.table.pdisk.path_errors", "GPFS 物理盘路径错误", "count", `cluster_ext_gpfs_api_pdisk_path_errors_total{site="$cluster"}`, []any{"recovery_group", "pdisk"}, 728, "number"},
		{"gpfs.table.pdisk.timeout_errors", "GPFS 物理盘 IO 超时", "count", `cluster_ext_gpfs_api_pdisk_io_timeouts_total{site="$cluster"}`, []any{"recovery_group", "pdisk"}, 729, "number"},
	}
	patches := make([]platformVariableConfigPatch, 0, len(items))
	for _, item := range items {
		patches = append(patches, platformVariableConfigPatch{
			Key:              item.key,
			Name:             item.name,
			SourceType:       "promql",
			ValueType:        item.valueTyp,
			ScopeType:        "cluster",
			Unit:             item.unit,
			Priority:         item.order,
			RefreshSeconds:   60,
			RetentionSeconds: 7 * 24 * 3600,
			Config: models.JSONB{
				"query":           item.query,
				"display_section": "monitoring_table_query",
				"display_type":    "table_metric",
				"display_order":   item.order,
				"row_key":         item.rowKeys,
				"extract_rule": models.JSONB{
					"subject_type":       "cluster",
					"subject_key":        "{{labels.site}}",
					"value":              "{{value}}",
					"include_raw_labels": true,
				},
			},
			Description: item.name + "表格查询变量。",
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
	variableIndex, err := metricTemplateVariableIndex()
	if err != nil {
		return err
	}
	for _, template := range templates {
		next, changed := metricTemplateConfigPreferBlocks(template.Config, variableIndex)
		if !changed {
			continue
		}
		if err := DB.Model(&models.MetricTemplate{}).Where("id = ?", template.ID).Update("config", next).Error; err != nil {
			return err
		}
	}
	return nil
}

type metricTemplateVariableLookup struct {
	byBlockKey      map[string]models.PlatformVariable
	byQuery         map[string]models.PlatformVariable
	jobQueryByKind  map[string]models.PlatformVariable
	jobQueryByQuery map[string]models.PlatformVariable
}

func metricTemplateVariableIndex() (metricTemplateVariableLookup, error) {
	index := metricTemplateVariableLookup{
		byBlockKey:      map[string]models.PlatformVariable{},
		byQuery:         map[string]models.PlatformVariable{},
		jobQueryByKind:  map[string]models.PlatformVariable{},
		jobQueryByQuery: map[string]models.PlatformVariable{},
	}
	var variables []models.PlatformVariable
	if err := DB.Where("enabled = ? AND source_type IN ?", true, []string{"promql", "job_monitoring"}).Find(&variables).Error; err != nil {
		return index, err
	}
	for _, variable := range variables {
		config := ensureModelJSONB(variable.Config)
		if variable.SourceType == "job_monitoring" && stringValue(config["display_section"]) == "job_query" {
			if kind := stringValue(config["kind"]); kind != "" {
				index.jobQueryByKind[kind] = variable
			}
			if query := normalizeQueryForMatch(stringValue(config["query"])); query != "" {
				index.jobQueryByQuery[query] = variable
			}
			continue
		}
		if variable.SourceType != "promql" {
			continue
		}
		for _, key := range []string{
			stringValue(config["block_key"]),
			stringValue(config["field"]),
		} {
			if key != "" {
				index.byBlockKey[key] = variable
			}
		}
		if query := normalizeQueryForMatch(stringValue(config["query"])); query != "" {
			index.byQuery[query] = variable
		}
	}
	return index, nil
}

func metricTemplateConfigPreferBlocks(config models.JSONB, variableIndex metricTemplateVariableLookup) (models.JSONB, bool) {
	changed := false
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
			block, blockChanged := metricBlockPreferVariable(metricPanelBlock(panel, key, query), variableIndex)
			changed = changed || blockChanged
			blocks = append(blocks, block)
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
		migratedBlock, blockChanged := metricBlockPreferVariable(nextBlock, variableIndex)
		changed = changed || blockChanged
		blocks = append(blocks, migratedBlock)
	}
	if len(blocks) == 0 && !hasList(config, "panels") && !hasList(config, "trends") {
		return config, false
	}
	next["blocks"] = blocks
	if migratedJobMonitoring, blockChanged := metricTemplateJobMonitoringPreferVariables(next["job_monitoring"], variableIndex); blockChanged {
		next["job_monitoring"] = migratedJobMonitoring
		changed = true
	}
	if hasList(config, "panels") {
		delete(next, "panels")
		changed = true
	}
	if hasList(config, "trends") {
		delete(next, "trends")
		changed = true
	}
	return next, changed
}

func metricTemplateJobMonitoringPreferVariables(raw any, variableIndex metricTemplateVariableLookup) (models.JSONB, bool) {
	jobConfig, ok := jsonMap(raw)
	if !ok {
		return nil, false
	}
	next := models.JSONB{}
	for key, value := range jobConfig {
		next[key] = value
	}
	rawQueries, ok := jobConfig["queries"].([]any)
	if !ok || len(rawQueries) == 0 {
		return next, false
	}
	changed := false
	queries := make([]any, 0, len(rawQueries))
	for _, rawQuery := range rawQueries {
		queryMap, ok := jsonMap(rawQuery)
		if !ok {
			continue
		}
		nextQuery := models.JSONB{}
		for key, value := range queryMap {
			nextQuery[key] = value
		}
		if strings.TrimSpace(stringValue(nextQuery["variable_key"])) == "" {
			variable, matched := variableIndex.jobQueryByKind[strings.TrimSpace(stringValue(nextQuery["kind"]))]
			if !matched {
				variable, matched = variableIndex.jobQueryByQuery[normalizeQueryForMatch(stringValue(nextQuery["query"]))]
			}
			if matched {
				nextQuery["variable_key"] = variable.Key
				changed = true
			}
		}
		if strings.TrimSpace(stringValue(nextQuery["variable_key"])) != "" {
			for _, key := range []string{"query", "title", "description"} {
				if _, exists := nextQuery[key]; exists {
					delete(nextQuery, key)
					changed = true
				}
			}
		}
		queries = append(queries, nextQuery)
	}
	if changed {
		next["queries"] = queries
	}
	return next, changed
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

func metricBlockPreferVariable(block models.JSONB, variableIndex metricTemplateVariableLookup) (models.JSONB, bool) {
	if strings.TrimSpace(stringValue(block["variable_key"])) != "" {
		return metricBlockRemoveVariableOwnedFields(block)
	}
	variable, ok := variableIndex.byBlockKey[strings.TrimSpace(stringValue(block["key"]))]
	if !ok {
		variable, ok = variableIndex.byQuery[normalizeQueryForMatch(stringValue(block["query"]))]
	}
	if !ok {
		return block, false
	}
	next := models.JSONB{}
	for key, value := range block {
		next[key] = value
	}
	next["variable_key"] = variable.Key
	delete(next, "query")
	delete(next, "node_query")
	delete(next, "title")
	delete(next, "unit")
	return next, true
}

func metricBlockRemoveVariableOwnedFields(block models.JSONB) (models.JSONB, bool) {
	next := models.JSONB{}
	for key, value := range block {
		next[key] = value
	}
	changed := false
	for _, key := range []string{"query", "node_query", "title", "unit"} {
		if _, ok := next[key]; ok {
			delete(next, key)
			changed = true
		}
	}
	return next, changed
}

func normalizeQueryForMatch(query string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(query)), " ")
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
