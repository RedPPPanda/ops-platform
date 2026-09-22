package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

// NewManagementRegistry assembles the management contributions supplied by
// built-in extensions. The platform management API consumes this registry;
// it does not contain extension-specific key switches.
func NewManagementRegistry() *extensions.ManagementRegistry {
	registry := extensions.NewManagementRegistry()
	register := func(provider extensions.Provider, bindingKey, editorMode, editor string, ui extensions.ExtensionUICapabilities, adapter extensions.ManagementAdapter) {
		binding := &extensions.ExecutionBinding{Kind: extensions.ExecutionBindingScheduledTask, Key: bindingKey}
		if err := registry.Register(extensions.ExtensionRegistration{
			Manifest:       provider.Manifest(),
			Binding:        binding,
			EditorMode:     editorMode,
			ConfigEditor:   editor,
			UICapabilities: ui,
			Management:     adapter,
		}); err != nil {
			panic(err)
		}
	}

	register(NewStorageQuotaProvider(), "storage_quota_alert", extensions.ConfigEditorModeGeneric, "", extensions.ExtensionUICapabilities{
		Configuration: extensions.ConfigEditorModeGeneric, Runtime: true, Shadow: true, NotificationOutcomes: true,
	}, storageQuotaManagementAdapter{})
	register(NewSlurmOOMRiskProvider(), "slurm_oom_risk_alert", extensions.ConfigEditorModeGeneric, "", extensions.ExtensionUICapabilities{
		Configuration: extensions.ConfigEditorModeGeneric, Runtime: true, Shadow: true, Diagnostics: true, NotificationOutcomes: true,
	}, slurmOOMRiskManagementAdapter{})
	register(NewJobHealthProvider(), "job_health_alert", extensions.ConfigEditorModeGeneric, "", extensions.ExtensionUICapabilities{
		Configuration: extensions.ConfigEditorModeGeneric, Runtime: true, Shadow: true, NotificationOutcomes: true,
	}, jobHealthManagementAdapter{})
	return registry
}

type storageQuotaManagementAdapter struct{}

func (storageQuotaManagementAdapter) ConfigSchema() extensions.ConfigSchema {
	return storageQuotaConfigSchema()
}

func (storageQuotaManagementAdapter) Defaults() models.JSONB {
	return storageQuotaConfigSchema().Defaults()
}

func (storageQuotaManagementAdapter) ConfigFromTask(taskConfig models.JSONB, taskEnabled bool, intervalSeconds int) (models.JSONB, error) {
	form := commonExtensionConfigFromTask(taskConfig, taskEnabled, intervalSeconds)
	policy := managementSection(taskConfig, "policy")
	source := managementSection(taskConfig, "source")
	form["filesystem"] = managementString(source, "filesystem")
	form["quota_scope"] = managementString(source, "quota_scope")
	form["fileset"] = managementString(source, "fileset")
	form["usage_threshold"] = managementFloat(policy, "threshold_ratio", 0.8) * 100
	return form, nil
}

func (storageQuotaManagementAdapter) ApplyConfig(existing models.JSONB, existingEnabled bool, existingIntervalSeconds int, form models.JSONB) (models.JSONB, bool, int, error) {
	config, enabled, interval, cooldown, notificationEnabled, err := applyCommonExtensionConfig(existing, existingEnabled, existingIntervalSeconds, form)
	if err != nil {
		return nil, false, 0, err
	}
	policy := managementEnsureSection(config, "policy")
	source := managementEnsureSection(config, "source")
	threshold := managementFloatRequired(form, "usage_threshold")
	if math.IsNaN(threshold) || math.IsInf(threshold, 0) || threshold < 0 || threshold > 100 {
		return nil, false, 0, fmt.Errorf("usage_threshold must be between 0 and 100 percent")
	}
	scope := strings.ToLower(strings.TrimSpace(managementString(form, "quota_scope")))
	filesystem := strings.TrimSpace(managementString(form, "filesystem"))
	fileset := strings.TrimSpace(managementString(form, "fileset"))
	switch scope {
	case "", models.StorageQuotaScopeFilesystem:
		if scope == models.StorageQuotaScopeFilesystem {
			fileset = ""
		}
	case models.StorageQuotaScopeFileset:
		if fileset == "" {
			return nil, false, 0, fmt.Errorf("fileset is required when quota_scope=fileset")
		}
	default:
		return nil, false, 0, fmt.Errorf("quota_scope must be filesystem, fileset, or empty for all scopes")
	}
	source["cluster_codes"] = managementSplitCSV(managementString(form, "cluster"))
	source["filesystem"] = filesystem
	source["quota_scope"] = scope
	source["fileset"] = fileset
	policy["enabled"] = enabled
	policy["notification_enabled"] = notificationEnabled
	policy["cooldown_seconds"] = cooldown
	policy["threshold_ratio"] = threshold / 100
	config["policy"] = policy
	config["source"] = source
	return config, enabled, interval, nil
}

func (storageQuotaManagementAdapter) RuntimeStatus(ctx context.Context, request extensions.ManagementRuntimeRequest) (models.JSONB, error) {
	result := models.JSONB{}
	if database.DB == nil {
		return result, nil
	}
	policy := managementSection(request.Config, "policy")
	source := managementSection(request.Config, "source")
	maxAge := managementIntDefault(policy, "sample_max_age_seconds", 900)
	query := database.DB.WithContext(ctx).Model(&models.StorageQuotaSample{}).Where("object_type = ?", "user")
	query = query.Where("last_collected_at >= ?", request.Now.UTC().Add(-time.Duration(maxAge)*time.Second))
	if filesystem := managementString(source, "filesystem"); filesystem != "" {
		query = query.Where("filesystem = ?", filesystem)
	}
	if scope := managementString(source, "quota_scope"); scope != "" {
		query = query.Where("quota_scope = ?", scope)
	}
	if fileset := managementString(source, "fileset"); fileset != "" {
		query = query.Where("fileset = ?", fileset)
	}
	var value int64
	if err := query.Select("COUNT(DISTINCT object_name)").Scan(&value).Error; err != nil {
		return result, nil
	}
	result["current_user_count"] = value
	return result, nil
}

type slurmOOMRiskManagementAdapter struct{}

func (slurmOOMRiskManagementAdapter) ConfigSchema() extensions.ConfigSchema {
	return slurmOOMRiskConfigSchema()
}

func (slurmOOMRiskManagementAdapter) Defaults() models.JSONB {
	return slurmOOMRiskConfigSchema().Defaults()
}

func (slurmOOMRiskManagementAdapter) ConfigFromTask(taskConfig models.JSONB, taskEnabled bool, intervalSeconds int) (models.JSONB, error) {
	form := commonExtensionConfigFromTask(taskConfig, taskEnabled, intervalSeconds)
	policy := managementSection(taskConfig, "policy")
	form["memory_usage_threshold"] = managementFloat(policy, "memory_usage_threshold_ratio", 0.60) * 100
	form["observation_window_seconds"] = managementIntDefault(policy, "trend_window_seconds", 600)
	form["prediction_horizon_seconds"] = managementIntDefault(policy, "forecast_seconds", 2400)
	return form, nil
}

func (slurmOOMRiskManagementAdapter) ApplyConfig(existing models.JSONB, existingEnabled bool, existingIntervalSeconds int, form models.JSONB) (models.JSONB, bool, int, error) {
	config, enabled, interval, cooldown, notificationEnabled, err := applyCommonExtensionConfig(existing, existingEnabled, existingIntervalSeconds, form)
	if err != nil {
		return nil, false, 0, err
	}
	policy := managementEnsureSection(config, "policy")
	threshold := managementFloatRequired(form, "memory_usage_threshold")
	if math.IsNaN(threshold) || math.IsInf(threshold, 0) || threshold < 0 || threshold > 100 {
		return nil, false, 0, fmt.Errorf("memory_usage_threshold must be between 0 and 100 percent")
	}
	observationWindow := managementInt(form["observation_window_seconds"])
	predictionHorizon := managementInt(form["prediction_horizon_seconds"])
	if observationWindow <= 0 || predictionHorizon <= 0 {
		return nil, false, 0, fmt.Errorf("observation and prediction windows must be positive")
	}
	policy["enabled"] = enabled
	policy["notification_enabled"] = notificationEnabled
	policy["cooldown_seconds"] = cooldown
	policy["memory_usage_threshold_ratio"] = threshold / 100
	policy["trend_window_seconds"] = observationWindow
	policy["forecast_seconds"] = predictionHorizon
	config["policy"] = policy
	source := managementEnsureSection(config, "source")
	source["cluster_codes"] = managementSplitCSV(managementString(form, "cluster"))
	config["source"] = source
	query := managementEnsureSection(config, "query")
	if riskTemplate := managementString(query, "risk_template"); riskTemplate != "" {
		query["risk_template"] = strings.ReplaceAll(riskTemplate, "> 0.60", "> ${memory_usage_threshold_ratio}")
	}
	config["query"] = query
	return config, enabled, interval, nil
}

func (slurmOOMRiskManagementAdapter) RuntimeStatus(ctx context.Context, request extensions.ManagementRuntimeRequest) (models.JSONB, error) {
	result := models.JSONB{}
	if database.DB == nil {
		return result, nil
	}
	var value int64
	if err := database.DB.WithContext(ctx).Model(&models.JobCurrent{}).
		Where("active = ? AND LOWER(state) = ?", true, "running").Count(&value).Error; err != nil {
		return result, nil
	}
	result["current_running_job_count"] = value
	return result, nil
}

type jobHealthManagementAdapter struct{}

func (jobHealthManagementAdapter) ConfigSchema() extensions.ConfigSchema {
	return jobHealthConfigSchema()
}

func (adapter jobHealthManagementAdapter) Defaults() models.JSONB {
	return jobHealthConfigSchema().Defaults()
}

func (jobHealthManagementAdapter) ConfigFromTask(taskConfig models.JSONB, taskEnabled bool, intervalSeconds int) (models.JSONB, error) {
	form := commonExtensionConfigFromTask(taskConfig, taskEnabled, intervalSeconds)
	query := managementSection(taskConfig, "query")
	policy := managementSection(taskConfig, "policy")
	form["idle_ratio_threshold"] = managementFloat(query, "idle_ratio_threshold", 0.6) * 100
	form["idle_window_seconds"] = managementIntDefault(query, "idle_window_seconds", 6*3600)
	form["idle_min_samples"] = managementIntDefault(query, "idle_min_samples", 60)
	form["idle_coverage_ratio"] = managementFloat(query, "idle_min_coverage_ratio", 0.8) * 100
	form["idle_min_elapsed_seconds"] = managementIntDefault(query, "idle_min_elapsed_seconds", 6*3600)
	form["overloaded_duration_seconds"] = managementIntDefault(query, "overloaded_duration_seconds", 1800)
	form["max_data_age_seconds"] = managementIntDefault(policy, "max_data_age_seconds", 300)
	return form, nil
}

func (jobHealthManagementAdapter) ApplyConfig(existing models.JSONB, existingEnabled bool, existingIntervalSeconds int, form models.JSONB) (models.JSONB, bool, int, error) {
	config, enabled, interval, cooldown, notificationEnabled, err := applyCommonExtensionConfig(existing, existingEnabled, existingIntervalSeconds, form)
	if err != nil {
		return nil, false, 0, err
	}
	idleThreshold := managementFloatRequired(form, "idle_ratio_threshold")
	idleCoverage := managementFloatRequired(form, "idle_coverage_ratio")
	if math.IsNaN(idleThreshold) || math.IsInf(idleThreshold, 0) || idleThreshold < 0 || idleThreshold > 100 {
		return nil, false, 0, fmt.Errorf("idle_ratio_threshold must be between 0 and 100 percent")
	}
	if math.IsNaN(idleCoverage) || math.IsInf(idleCoverage, 0) || idleCoverage < 0 || idleCoverage > 100 {
		return nil, false, 0, fmt.Errorf("idle_coverage_ratio must be between 0 and 100 percent")
	}
	positiveFields := []string{"idle_window_seconds", "idle_min_samples", "idle_min_elapsed_seconds", "overloaded_duration_seconds", "max_data_age_seconds"}
	values := make(map[string]int, len(positiveFields))
	for _, key := range positiveFields {
		value := managementInt(form[key])
		if value <= 0 {
			return nil, false, 0, fmt.Errorf("%s must be positive", key)
		}
		values[key] = value
	}
	query := managementEnsureSection(config, "query")
	policy := managementEnsureSection(config, "policy")
	query["idle_ratio_threshold"] = idleThreshold / 100
	query["idle_window_seconds"] = values["idle_window_seconds"]
	query["idle_min_samples"] = values["idle_min_samples"]
	query["idle_min_coverage_ratio"] = idleCoverage / 100
	query["idle_min_elapsed_seconds"] = values["idle_min_elapsed_seconds"]
	query["overloaded_duration_seconds"] = values["overloaded_duration_seconds"]
	policy["max_data_age_seconds"] = values["max_data_age_seconds"]
	policy["enabled"] = enabled
	policy["notification_enabled"] = notificationEnabled
	policy["cooldown_seconds"] = cooldown
	config["query"] = query
	config["policy"] = policy
	return config, enabled, interval, nil
}

func (jobHealthManagementAdapter) RuntimeStatus(ctx context.Context, request extensions.ManagementRuntimeRequest) (models.JSONB, error) {
	result := models.JSONB{}
	if database.DB == nil {
		return result, nil
	}
	var value int64
	if err := database.DB.WithContext(ctx).Model(&models.JobCurrent{}).
		Where("active = ? AND terminal = ? AND UPPER(state) IN ?", true, false, []string{"RUNNING", "COMPLETING"}).Count(&value).Error; err != nil {
		return result, nil
	}
	result["current_evaluable_job_count"] = value
	return result, nil
}

func storageQuotaConfigSchema() extensions.ConfigSchema {
	return extensions.ConfigSchema{
		Version:     "v1",
		Description: "GPFS 用户存储配额告警配置。字段 key 是运行时契约，其他内容是可调整的展示元数据。",
		Fields: []extensions.ConfigField{
			{Key: "enabled", Label: "启用", Type: extensions.ConfigFieldTypeBoolean, Default: true, Order: 10, Group: "基础配置"},
			{Key: "notification_enabled", Label: "启用通知", Type: extensions.ConfigFieldTypeBoolean, Default: true, Order: 20, Group: "基础配置"},
			{Key: "cluster", Label: "Cluster", Type: extensions.ConfigFieldTypeString, Default: "", Placeholder: "留空表示全部集群", Order: 30, Group: "数据范围"},
			{Key: "check_interval_seconds", Label: "检查周期", Type: extensions.ConfigFieldTypeDuration, Default: 21600, Min: configBound(30), Max: configBound(86400), Unit: "seconds", Description: "每轮任务读取一次配置并按该周期执行。", Order: 40, Group: "执行策略"},
			{Key: "filesystem", Label: "Filesystem", Type: extensions.ConfigFieldTypeString, Default: "", Placeholder: "留空表示全部 filesystem", Order: 50, Group: "数据范围"},
			{Key: "quota_scope", Label: "Quota scope", Type: extensions.ConfigFieldTypeEnum, Default: "", Description: "明确区分 filesystem-level 和 fileset-level quota；空值保持当前全部范围语义。", Order: 60, Group: "数据范围", Options: []extensions.ConfigOption{
				{Value: "", Label: "全部范围（保持现状）"},
				{Value: models.StorageQuotaScopeFilesystem, Label: "filesystem"},
				{Value: models.StorageQuotaScopeFileset, Label: "fileset"},
			}},
			{Key: "fileset", Label: "Fileset", Type: extensions.ConfigFieldTypeString, Default: "", Placeholder: "fileset scope 时填写；filesystem scope 不使用", Description: "filesystem scope 保存时强制为空，不会映射为 root。", Order: 70, Group: "数据范围", VisibleWhen: &extensions.ConfigVisibility{Key: "quota_scope", Operator: "!=", Value: models.StorageQuotaScopeFilesystem}},
			{Key: "usage_threshold", Label: "使用率阈值", Type: extensions.ConfigFieldTypePercentage, Default: 80.0, Min: configBound(0), Max: configBound(100), Unit: "%", Description: "用户 GPFS 存储使用率达到该值时触发告警。", Order: 80, Group: "告警策略"},
			{Key: "cooldown_seconds", Label: "冷却时间", Type: extensions.ConfigFieldTypeDuration, Default: 604800, Min: configBound(0), Max: configBound(315360000), Unit: "seconds", Description: "同一对象在冷却期内不重复通知；使用率低于阈值后重新激活。", Order: 90, Group: "告警策略"},
		},
	}
}

func slurmOOMRiskConfigSchema() extensions.ConfigSchema {
	return extensions.ConfigSchema{
		Version:     "v1",
		Description: "Slurm 作业内存耗尽风险告警配置。趋势和预测算法仍由 Provider 实现。",
		Fields: []extensions.ConfigField{
			{Key: "enabled", Label: "启用", Type: extensions.ConfigFieldTypeBoolean, Default: true, Order: 10, Group: "基础配置"},
			{Key: "notification_enabled", Label: "启用通知", Type: extensions.ConfigFieldTypeBoolean, Default: true, Order: 20, Group: "基础配置"},
			{Key: "cluster", Label: "Cluster", Type: extensions.ConfigFieldTypeString, Default: "", Placeholder: "留空表示全部集群", Order: 30, Group: "数据范围"},
			{Key: "check_interval_seconds", Label: "检查周期", Type: extensions.ConfigFieldTypeDuration, Default: 300, Min: configBound(30), Max: configBound(86400), Unit: "seconds", Order: 40, Group: "执行策略"},
			{Key: "memory_usage_threshold", Label: "节点内存使用率前置条件", Type: extensions.ConfigFieldTypePercentage, Default: 60.0, Min: configBound(0), Max: configBound(100), Unit: "%", Description: "仅作为现有风险判断的节点整体内存使用率前置条件，不把稳定的高占用单独视为 OOM。", Order: 50, Group: "风险判断"},
			{Key: "observation_window_seconds", Label: "趋势观察窗口", Type: extensions.ConfigFieldTypeDuration, Default: 600, Min: configBound(1), Max: configBound(315360000), Unit: "seconds", Description: "使用最近一段时间的作业内存数据分析增长趋势。", Order: 60, Group: "风险判断"},
			{Key: "prediction_horizon_seconds", Label: "预测时间窗口", Type: extensions.ConfigFieldTypeDuration, Default: 2400, Min: configBound(1), Max: configBound(315360000), Unit: "seconds", Description: "根据近期趋势预测未来的内存风险；这不是已发生 OOM。", Order: 70, Group: "风险判断"},
			{Key: "cooldown_seconds", Label: "冷却时间", Type: extensions.ConfigFieldTypeDuration, Default: 43200, Min: configBound(0), Max: configBound(315360000), Unit: "seconds", Description: "同一 JobID 在冷却期内不重复发送风险提醒。", Order: 80, Group: "告警策略"},
		},
	}
}

func jobHealthConfigSchema() extensions.ConfigSchema {
	return extensions.ConfigSchema{
		Version:     "v1",
		Description: "Slurm 作业闲置/持续超额告警配置。窗口样本和数据质量由 Job Health Provider 计算，规则判断由公共 Rule Engine 执行。",
		Fields: []extensions.ConfigField{
			{Key: "enabled", Label: "启用", Type: extensions.ConfigFieldTypeBoolean, Default: true, Order: 10, Group: "基础配置"},
			{Key: "notification_enabled", Label: "启用通知", Type: extensions.ConfigFieldTypeBoolean, Default: true, Order: 20, Group: "基础配置"},
			{Key: "cluster", Label: "Cluster", Type: extensions.ConfigFieldTypeString, Default: "", Placeholder: "留空表示全部集群", Order: 30, Group: "数据范围"},
			{Key: "check_interval_seconds", Label: "检查周期", Type: extensions.ConfigFieldTypeDuration, Default: 60, Min: configBound(30), Max: configBound(86400), Unit: "seconds", Description: "每轮任务读取一次配置；不改变历史窗口语义。", Order: 40, Group: "执行策略"},
			{Key: "idle_ratio_threshold", Label: "闲置样本占比阈值", Type: extensions.ConfigFieldTypePercentage, Default: 60.0, Min: configBound(0), Max: configBound(100), Unit: "%", Description: "6 小时窗口内低利用样本占比达到该值时，才满足闲置规则。", Order: 50, Group: "闲置规则"},
			{Key: "idle_window_seconds", Label: "闲置观察窗口", Type: extensions.ConfigFieldTypeDuration, Default: 21600, Min: configBound(1), Max: configBound(315360000), Unit: "seconds", Order: 60, Group: "闲置规则"},
			{Key: "idle_min_samples", Label: "闲置最小样本数", Type: extensions.ConfigFieldTypeInteger, Default: 60, Min: configBound(1), Max: configBound(1000000), Unit: "samples", Order: 70, Group: "闲置规则"},
			{Key: "idle_coverage_ratio", Label: "闲置窗口最小覆盖率", Type: extensions.ConfigFieldTypePercentage, Default: 80.0, Min: configBound(0), Max: configBound(100), Unit: "%", Order: 80, Group: "闲置规则"},
			{Key: "idle_min_elapsed_seconds", Label: "闲置规则最小运行时长", Type: extensions.ConfigFieldTypeDuration, Default: 21600, Min: configBound(1), Max: configBound(315360000), Unit: "seconds", Order: 90, Group: "闲置规则"},
			{Key: "overloaded_duration_seconds", Label: "持续超额时长", Type: extensions.ConfigFieldTypeDuration, Default: 1800, Min: configBound(1), Max: configBound(315360000), Unit: "seconds", Description: "作业持续处于 overloaded 状态达到该时长后才满足规则。", Order: 100, Group: "超额规则"},
			{Key: "cooldown_seconds", Label: "冷却时间", Type: extensions.ConfigFieldTypeDuration, Default: 604800, Min: configBound(0), Max: configBound(315360000), Unit: "seconds", Order: 110, Group: "告警策略"},
			{Key: "max_data_age_seconds", Label: "最大数据年龄", Type: extensions.ConfigFieldTypeDuration, Default: 300, Min: configBound(1), Max: configBound(86400), Unit: "seconds", Description: "超过该时间的数据不参与当前作业上下文关联。", Order: 120, Group: "数据质量"},
		},
	}
}

func configBound(value float64) *float64 {
	return &value
}

func commonExtensionConfigFromTask(taskConfig models.JSONB, taskEnabled bool, intervalSeconds int) models.JSONB {
	policy := managementSection(taskConfig, "policy")
	source := managementSection(taskConfig, "source")
	return models.JSONB{
		"enabled":                taskEnabled && managementBoolDefault(policy, "enabled", true),
		"cluster":                strings.Join(managementStringList(source, "cluster_codes"), ", "),
		"check_interval_seconds": intervalSeconds,
		"cooldown_seconds":       managementIntDefault(policy, "cooldown_seconds", 0),
		"notification_enabled":   managementBoolDefault(policy, "notification_enabled", true),
	}
}

func applyCommonExtensionConfig(existing models.JSONB, existingEnabled bool, existingIntervalSeconds int, form models.JSONB) (models.JSONB, bool, int, int, bool, error) {
	config := managementCloneJSONB(existing)
	if config == nil {
		return nil, false, 0, 0, false, fmt.Errorf("extension task config is empty")
	}
	enabled, ok := managementBool(form["enabled"])
	if !ok {
		return nil, false, 0, 0, false, fmt.Errorf("enabled must be boolean")
	}
	interval := managementInt(form["check_interval_seconds"])
	if interval < 30 || interval > 86400 {
		return nil, false, 0, 0, false, fmt.Errorf("check_interval_seconds must be between 30 and 86400")
	}
	notificationEnabled, ok := managementBool(form["notification_enabled"])
	if !ok {
		return nil, false, 0, 0, false, fmt.Errorf("notification_enabled must be boolean")
	}
	cooldown := managementInt(form["cooldown_seconds"])
	if cooldown < 0 || cooldown > 315360000 {
		return nil, false, 0, 0, false, fmt.Errorf("cooldown_seconds is out of range")
	}
	policy := managementEnsureSection(config, "policy")
	source := managementEnsureSection(config, "source")
	policy["enabled"] = enabled
	policy["notification_enabled"] = notificationEnabled
	policy["cooldown_seconds"] = cooldown
	source["cluster_codes"] = managementSplitCSV(managementString(form, "cluster"))
	config["policy"] = policy
	config["source"] = source
	_ = existingEnabled
	_ = existingIntervalSeconds
	return config, enabled, interval, cooldown, notificationEnabled, nil
}

func managementSection(config models.JSONB, key string) models.JSONB {
	return jsonObject(config[key])
}

func managementEnsureSection(config models.JSONB, key string) models.JSONB {
	section := managementSection(config, key)
	if section == nil {
		section = models.JSONB{}
	}
	config[key] = section
	return section
}

func managementString(section models.JSONB, key string) string {
	value, ok := section[key]
	if !ok || value == nil {
		return ""
	}
	return firstNonEmpty(fmt.Sprint(value))
}

func managementStringList(section models.JSONB, key string) []string {
	return managementSplitCSV(strings.Join(stringList(section[key]), ","))
}

func managementSplitCSV(value string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0)
	for _, raw := range strings.Split(value, ",") {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if _, exists := seen[item]; exists {
			continue
		}
		seen[item] = struct{}{}
		result = append(result, item)
	}
	sort.Strings(result)
	return result
}

func managementFloat(section models.JSONB, key string, fallback float64) float64 {
	value, ok := section[key]
	if !ok {
		return fallback
	}
	return managementFloatValue(value, fallback)
}

func managementFloatRequired(form models.JSONB, key string) float64 {
	return managementFloatValue(form[key], math.NaN())
}

func managementFloatValue(raw any, fallback float64) float64 {
	switch value := raw.(type) {
	case float64:
		return value
	case float32:
		return float64(value)
	case int:
		return float64(value)
	case int64:
		return float64(value)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err == nil {
			return parsed
		}
	}
	return fallback
}

func managementIntDefault(section models.JSONB, key string, fallback int) int {
	value := managementInt(section[key])
	if value < 0 {
		return fallback
	}
	return value
}

func managementInt(raw any) int {
	value := managementFloatValue(raw, math.NaN())
	if math.IsNaN(value) || math.IsInf(value, 0) || value != math.Trunc(value) {
		return -1
	}
	return int(value)
}

func managementBoolDefault(section models.JSONB, key string, fallback bool) bool {
	value, ok := managementBool(section[key])
	if !ok {
		return fallback
	}
	return value
}

func managementBool(raw any) (bool, bool) {
	switch value := raw.(type) {
	case bool:
		return value, true
	case string:
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "1":
			return true, true
		case "false", "0":
			return false, true
		}
	}
	return false, false
}

func managementCloneJSONB(value models.JSONB) models.JSONB {
	if value == nil {
		return models.JSONB{}
	}
	data, err := json.Marshal(value)
	if err != nil {
		return models.JSONB{}
	}
	var result models.JSONB
	if err := json.Unmarshal(data, &result); err != nil {
		return models.JSONB{}
	}
	return result
}
