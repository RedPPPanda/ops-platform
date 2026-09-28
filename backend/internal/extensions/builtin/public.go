// Package builtin contains the public built-in extension instances.  The
// instances are deliberately registered independently from company-only
// providers: an installation may expose the common UI while keeping an
// extension disabled until its scheduler, exporter, or optional provider is
// configured.
package builtin

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

const (
	JobHealthExtensionKey    = "job-health-alert"
	SlurmOOMRiskExtensionKey = "slurm-oom-risk"
	StorageQuotaExtensionKey = "gpfs-storage-quota"
)

type JobHealthProvider struct{}
type SlurmOOMRiskProvider struct{}
type StorageQuotaProvider struct{}

func NewJobHealthProvider() *JobHealthProvider       { return &JobHealthProvider{} }
func NewSlurmOOMRiskProvider() *SlurmOOMRiskProvider { return &SlurmOOMRiskProvider{} }
func NewStorageQuotaProvider() *StorageQuotaProvider { return &StorageQuotaProvider{} }

func (JobHealthProvider) Manifest() extensions.Manifest {
	return extensions.Manifest{
		ContractVersion: extensions.ContractVersion,
		Key:             JobHealthExtensionKey,
		Version:         "1.0.0",
		Name:            "Slurm 作业闲置/超用告警",
		Runtime:         extensions.RuntimeBuiltin,
		Provider:        "builtin.job_health_alert",
		Capabilities:    []string{"alert.read", "job.current.read", "job.history.read", "state.store", "notification.send"},
		Dependencies:    []string{"alert_rules", "job_monitoring", "alert_notifications"},
	}
}

func (SlurmOOMRiskProvider) Manifest() extensions.Manifest {
	return extensions.Manifest{
		ContractVersion: extensions.ContractVersion,
		Key:             SlurmOOMRiskExtensionKey,
		Version:         "1.0.0",
		Name:            "Slurm 作业内存耗尽风险告警",
		Runtime:         extensions.RuntimeBuiltin,
		Provider:        "builtin.slurm_oom_risk",
		Capabilities:    []string{"prometheus.query", "state.store", "notification.send"},
		Dependencies:    []string{"datasources", "alert_notifications"},
	}
}

func (StorageQuotaProvider) Manifest() extensions.Manifest {
	return extensions.Manifest{
		ContractVersion: extensions.ContractVersion,
		Key:             StorageQuotaExtensionKey,
		Version:         "1.0.0",
		Name:            "GPFS 用户存储用量告警",
		Runtime:         extensions.RuntimeBuiltin,
		Provider:        "builtin.gpfs_storage_quota",
		Capabilities:    []string{"storage.quota.read", "state.store", "notification.send"},
		Dependencies:    []string{"storage.quota.read", "alert_notifications"},
	}
}

func (p JobHealthProvider) Evaluate(ctx context.Context, request extensions.EvaluationRequest) (extensions.EvaluationResult, error) {
	if request.Runtime.JobHealth == nil {
		return unavailableResult("job_health_provider_unavailable", "scheduler/job health data is not configured"), nil
	}
	query := object(request.Config["query"])
	rules := stringList(query["rule_keys"])
	if len(rules) == 0 {
		rules = []string{"job-health-idle-window-ratio", "job-health-overloaded-sustained"}
	}
	source := object(request.Config["source"])
	result, err := request.Runtime.JobHealth.Query(ctx, extensions.JobHealthQuery{
		RuleKeys: rules, ClusterCodes: stringList(source["cluster_codes"]), Now: request.Now,
		MaxAge: durationValue(object(request.Config["policy"])["max_data_age_seconds"], 5*time.Minute),
	})
	if err != nil {
		return extensions.EvaluationResult{}, err
	}
	evaluation := extensions.EvaluationResult{Stats: result.Stats, Quality: result.Quality}
	for _, record := range result.Records {
		if strings.TrimSpace(record.JobID) == "" || strings.TrimSpace(record.Job.User) == "" {
			continue
		}
		ruleKey := strings.TrimSpace(record.Rule.DefinitionKey)
		if ruleKey == "" {
			ruleKey = strings.TrimSpace(record.Rule.Key)
		}
		clusterCode := strings.TrimSpace(record.Job.Cluster.Code)
		if clusterCode == "" {
			clusterCode = fmt.Sprintf("cluster-%d", record.Event.ClusterID)
		}
		observedAt := record.ObservedAt
		if observedAt.IsZero() {
			observedAt = request.Now
		}
		evaluation.Findings = append(evaluation.Findings, extensions.Finding{
			ExtensionKey: JobHealthExtensionKey, RuleKey: ruleKey,
			Identity:  extensions.FindingIdentity{ClusterID: record.Event.ClusterID, ObjectType: "slurm_job", ObjectKey: record.JobID, SubjectType: "user", SubjectKey: record.Job.User},
			DisplayID: record.JobID, State: "firing", Severity: firstNonEmpty(record.Event.Severity, record.Rule.Severity, "warning"),
			DedupKey: fmt.Sprintf("job-health:%s:%s:%s", clusterCode, record.JobID, ruleKey), ObservedAt: observedAt,
			Evidence: models.JSONB{"cluster_code": clusterCode, "job_id": record.JobID, "user": record.Job.User, "job_name": record.Job.JobName, "partition": record.Job.Partition},
			Message:  firstNonEmpty(record.Event.Message, record.Job.HealthMessage, record.Rule.Description, "作业健康状态需要关注"),
		})
	}
	return evaluation, nil
}

func (JobHealthProvider) FormatNotifications(ctx context.Context, request extensions.EvaluationRequest, findings []extensions.Finding) ([]extensions.NotificationRequest, error) {
	if request.Runtime.JobHealthNotifications == nil {
		return nil, fmt.Errorf("job health notification provider is not configured")
	}
	return request.Runtime.JobHealthNotifications.Format(ctx, request, findings)
}

func (p SlurmOOMRiskProvider) Evaluate(ctx context.Context, request extensions.EvaluationRequest) (extensions.EvaluationResult, error) {
	if request.Runtime.SlurmOOMRisk == nil || request.Runtime.State == nil {
		return unavailableResult("slurm_oom_provider_unavailable", "Prometheus/job risk provider is not configured"), nil
	}
	if !boolValue(object(request.Config["policy"])["enabled"], true) {
		return unavailableResult("disabled", "extension is disabled"), nil
	}
	result, err := request.Runtime.SlurmOOMRisk.Query(ctx, extensions.SlurmOOMRiskQuery{Config: request.Config, Now: request.Now})
	if err != nil {
		return extensions.EvaluationResult{}, err
	}
	evaluation := extensions.EvaluationResult{Stats: result.Stats, Quality: result.Quality}
	for _, record := range result.Records {
		if record.ClusterID == 0 || strings.TrimSpace(record.JobID) == "" || strings.TrimSpace(record.User) == "" {
			continue
		}
		observedAt := record.ObservedAt
		if observedAt.IsZero() {
			observedAt = request.Now
		}
		stateKey := extensions.StateKey{ExtensionKey: SlurmOOMRiskExtensionKey, RuleKey: "slurm-oom-risk", ClusterID: record.ClusterID, ObjectType: "slurm_job", ObjectKey: record.JobID}
		state, _, stateErr := request.Runtime.State.Get(ctx, stateKey)
		if stateErr != nil {
			return evaluation, stateErr
		}
		sequence := state.NotificationSequence + 1
		evaluation.Findings = append(evaluation.Findings, extensions.Finding{
			ExtensionKey: SlurmOOMRiskExtensionKey, RuleKey: "slurm-oom-risk", Identity: extensions.FindingIdentity{ClusterID: record.ClusterID, ObjectType: "slurm_job", ObjectKey: record.JobID, SubjectType: "user", SubjectKey: record.User},
			DisplayID: record.JobID, State: "firing", Severity: "warning", DedupKey: fmt.Sprintf("slurm-oom-risk:%d:%s:%d", record.ClusterID, extensions.StableObjectKey(record.JobID), sequence), ObservedAt: observedAt,
			Evidence: models.JSONB{"cluster_code": record.ClusterCode, "job_id": record.JobID, "user": record.User, "job_name": record.JobName, "partition": record.Partition}, Message: "作业未来存在内存不足风险",
		})
	}
	return evaluation, nil
}

func (SlurmOOMRiskProvider) FormatNotifications(ctx context.Context, request extensions.EvaluationRequest, findings []extensions.Finding) ([]extensions.NotificationRequest, error) {
	if request.Runtime.SlurmOOMRiskNotifications == nil {
		return nil, fmt.Errorf("Slurm OOM notification provider is not configured")
	}
	return request.Runtime.SlurmOOMRiskNotifications.Format(ctx, request, findings)
}

func (p StorageQuotaProvider) Evaluate(ctx context.Context, request extensions.EvaluationRequest) (extensions.EvaluationResult, error) {
	if request.Runtime.StorageQuota == nil || request.Runtime.State == nil {
		return unavailableResult("gpfs_provider_unavailable", "GPFS quota provider is not configured"), nil
	}
	if !boolValue(object(request.Config["policy"])["enabled"], false) {
		return unavailableResult("disabled", "extension is disabled"), nil
	}
	policy := object(request.Config["policy"])
	source := object(request.Config["source"])
	result, err := request.Runtime.StorageQuota.Query(ctx, extensions.StorageQuotaAlertQuery{
		ClusterCodes: stringList(source["cluster_codes"]), Filesystem: stringValue(source["filesystem"]), Fileset: stringValue(source["fileset"]), QuotaScope: stringValue(source["quota_scope"]), Now: request.Now,
		MaxAge: durationValue(policy["sample_max_age_seconds"], 15*time.Minute),
	})
	if err != nil {
		return extensions.EvaluationResult{}, err
	}
	evaluation := extensions.EvaluationResult{Stats: result.Stats, Quality: result.Quality}
	threshold := floatValue(policy["threshold_ratio"], 0.8)
	for _, record := range result.Records {
		if record.Sample.ClusterID == 0 || strings.TrimSpace(record.Sample.ObjectName) == "" || math.IsNaN(record.Ratio) || math.IsInf(record.Ratio, 0) {
			continue
		}
		observedAt := record.ObservedAt
		if observedAt.IsZero() {
			observedAt = request.Now
		}
		stateKey := extensions.StateKey{ExtensionKey: StorageQuotaExtensionKey, RuleKey: "storage-quota-usage", ClusterID: record.Sample.ClusterID, ObjectType: "gpfs_user_quota", ObjectKey: extensions.StableObjectKey(record.IdentityKey)}
		state, _, stateErr := request.Runtime.State.Get(ctx, stateKey)
		if stateErr != nil {
			return evaluation, stateErr
		}
		stateName := "active"
		notify := false
		if record.Ratio >= threshold {
			stateName, notify = "firing", true
		}
		sequence := state.NotificationSequence + 1
		evaluation.Findings = append(evaluation.Findings, extensions.Finding{
			ExtensionKey: StorageQuotaExtensionKey, RuleKey: "storage-quota-usage", Identity: extensions.FindingIdentity{ClusterID: record.Sample.ClusterID, ObjectType: "gpfs_user_quota", ObjectKey: stateKey.ObjectKey, SubjectType: "user", SubjectKey: record.Sample.ObjectName}, DisplayID: record.Sample.ObjectName,
			State: stateName, Notify: &notify, Severity: "warning", DedupKey: fmt.Sprintf("gpfs-storage-quota:%s:%d", stateKey.ObjectKey, sequence), ObservedAt: observedAt,
			Evidence: models.JSONB{"filesystem": record.Sample.Filesystem, "fileset": record.Sample.Fileset, "object_name": record.Sample.ObjectName, "block_usage_ratio": record.Ratio, "threshold_ratio": threshold}, Message: fmt.Sprintf("GPFS 用户存储使用率达到 %.2f%%", record.Ratio*100),
		})
	}
	return evaluation, nil
}

func (StorageQuotaProvider) FormatNotifications(ctx context.Context, request extensions.EvaluationRequest, findings []extensions.Finding) ([]extensions.NotificationRequest, error) {
	if request.Runtime.StorageQuotaNotifications == nil {
		return nil, fmt.Errorf("GPFS notification provider is not configured")
	}
	return request.Runtime.StorageQuotaNotifications.Format(ctx, request, findings)
}

func (JobHealthProvider) Capabilities() extensions.CapabilityCatalog {
	return capabilityCatalog(JobHealthExtensionKey, "slurm_job", "Slurm 作业", []extensions.MetricDescriptor{
		metric("job_health", "作业健康状态", "string"), metric("job_state", "作业状态", "string"),
	})
}

func (SlurmOOMRiskProvider) Capabilities() extensions.CapabilityCatalog {
	return capabilityCatalog(SlurmOOMRiskExtensionKey, "slurm_job", "Slurm 作业", []extensions.MetricDescriptor{
		metric("node_memory_usage_percent", "节点内存使用率", "number"), metric("oom_node_forecast_exceeds_available", "节点预测内存风险", "boolean"), metric("oom_job_memory_growth_positive", "作业内存增长", "boolean"),
	})
}

func (StorageQuotaProvider) Capabilities() extensions.CapabilityCatalog {
	return capabilityCatalog(StorageQuotaExtensionKey, "gpfs_user_quota", "GPFS 用户配额", []extensions.MetricDescriptor{
		metric("gpfs_usage_ratio", "GPFS 使用率", "number"), metric("gpfs_used_bytes", "GPFS 已用容量", "number"), metric("gpfs_limit_bytes", "GPFS 硬限额", "number"),
	})
}

func metric(key, name, valueType string) extensions.MetricDescriptor {
	return extensions.MetricDescriptor{Key: key, DisplayName: name, ObjectType: "", ValueType: valueType, Unit: "", SemanticType: "gauge", Operators: []string{"<", "<=", "==", "!=", ">=", ">"}, Aggregations: []string{"max", "min", "avg"}, Dimensions: []string{"cluster_code", "user", "job_id"}, Filterable: true, Groupable: true}
}

func capabilityCatalog(key, objectKey, objectName string, metrics []extensions.MetricDescriptor) extensions.CapabilityCatalog {
	for index := range metrics {
		metrics[index].ObjectType = objectKey
	}
	return extensions.CapabilityCatalog{ContractVersion: extensions.ContractVersion, ProviderKey: key, Version: "1.0.0", Objects: []extensions.ObjectDescriptor{{Key: objectKey, DisplayName: objectName, IdentityFields: []string{"cluster_id", "object_key"}, DimensionFields: []string{"cluster_code", "user", "job_id"}, DisplayFields: []string{"cluster_code", "user", "object_key"}}}, Metrics: metrics}
}

func (JobHealthProvider) Observe(context.Context, extensions.ObservationRequest) (extensions.ObservationResult, error) {
	return unavailableObservation("job_health_provider_unavailable", "scheduler/job health data is not configured"), nil
}
func (SlurmOOMRiskProvider) Observe(context.Context, extensions.ObservationRequest) (extensions.ObservationResult, error) {
	return unavailableObservation("slurm_oom_provider_unavailable", "Prometheus/job risk provider is not configured"), nil
}
func (StorageQuotaProvider) Observe(context.Context, extensions.ObservationRequest) (extensions.ObservationResult, error) {
	return unavailableObservation("gpfs_provider_unavailable", "GPFS quota provider is not configured"), nil
}

func unavailableResult(code, message string) extensions.EvaluationResult {
	return extensions.EvaluationResult{Quality: []extensions.DataQuality{{Status: extensions.DataQualityMissing, Code: code, Message: message}}}
}
func unavailableObservation(code, message string) extensions.ObservationResult {
	return extensions.ObservationResult{Quality: []extensions.DataQuality{{Status: extensions.DataQualityMissing, Code: code, Message: message}}}
}
func object(value any) models.JSONB {
	switch typed := value.(type) {
	case models.JSONB:
		return typed
	case map[string]any:
		return models.JSONB(typed)
	default:
		return models.JSONB{}
	}
}
func stringValue(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}
func stringList(value any) []string {
	var raw []string
	switch typed := value.(type) {
	case []string:
		raw = typed
	case []any:
		for _, item := range typed {
			raw = append(raw, fmt.Sprint(item))
		}
	case string:
		raw = strings.Split(typed, ",")
	}
	seen := map[string]struct{}{}
	result := make([]string, 0, len(raw))
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" || item == "<nil>" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		result = append(result, item)
	}
	sort.Strings(result)
	return result
}
func floatValue(value any, fallback float64) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case float32:
		return float64(typed)
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	default:
		var parsed float64
		if _, err := fmt.Sscanf(strings.TrimSpace(fmt.Sprint(value)), "%f", &parsed); err == nil {
			return parsed
		}
		return fallback
	}
}
func boolValue(value any, fallback bool) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "true", "1", "yes", "on":
			return true
		case "false", "0", "no", "off":
			return false
		}
	}
	return fallback
}
func durationValue(value any, fallback time.Duration) time.Duration {
	seconds := floatValue(value, fallback.Seconds())
	if seconds <= 0 {
		return fallback
	}
	return time.Duration(seconds * float64(time.Second))
}
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}

type publicManagementAdapter struct {
	schema   extensions.ConfigSchema
	defaults models.JSONB
}

func (adapter publicManagementAdapter) ConfigSchema() extensions.ConfigSchema { return adapter.schema }
func (adapter publicManagementAdapter) Defaults() models.JSONB                { return cloneJSONB(adapter.defaults) }
func (adapter publicManagementAdapter) ConfigFromTask(taskConfig models.JSONB, taskEnabled bool, intervalSeconds int) (models.JSONB, error) {
	policy, source := object(taskConfig["policy"]), object(taskConfig["source"])
	result := cloneJSONB(adapter.defaults)
	result["enabled"] = taskEnabled && boolValue(policy["enabled"], true)
	result["notification_enabled"] = boolValue(policy["notification_enabled"], false)
	result["cluster"] = strings.Join(stringList(source["cluster_codes"]), ", ")
	result["check_interval_seconds"] = intervalSeconds
	if value, ok := policy["cooldown_seconds"]; ok {
		result["cooldown_seconds"] = value
	}
	return result, nil
}
func (adapter publicManagementAdapter) ApplyConfig(existing models.JSONB, existingEnabled bool, existingIntervalSeconds int, form models.JSONB) (models.JSONB, bool, int, error) {
	config := cloneJSONB(existing)
	if config == nil {
		config = models.JSONB{}
	}
	interval := int(floatValue(form["check_interval_seconds"], float64(existingIntervalSeconds)))
	if interval < 30 {
		return nil, false, 0, fmt.Errorf("check_interval_seconds must be at least 30")
	}
	policy, source := object(config["policy"]), object(config["source"])
	if policy == nil {
		policy = models.JSONB{}
	}
	if source == nil {
		source = models.JSONB{}
	}
	policy["enabled"] = boolValue(form["enabled"], existingEnabled)
	policy["notification_enabled"] = boolValue(form["notification_enabled"], false)
	policy["cooldown_seconds"] = int(floatValue(form["cooldown_seconds"], 0))
	source["cluster_codes"] = stringList(form["cluster"])
	config["policy"], config["source"] = policy, source
	return config, boolValue(form["enabled"], existingEnabled), interval, nil
}
func (publicManagementAdapter) RuntimeStatus(context.Context, extensions.ManagementRuntimeRequest) (models.JSONB, error) {
	return models.JSONB{}, nil
}

func commonFields(enabled bool) []extensions.ConfigField {
	return []extensions.ConfigField{
		{Key: "enabled", Label: "启用", Type: extensions.ConfigFieldTypeBoolean, Default: enabled, Order: 10, Group: "基础配置"},
		{Key: "notification_enabled", Label: "启用通知", Type: extensions.ConfigFieldTypeBoolean, Default: false, Order: 20, Group: "基础配置"},
		{Key: "cluster", Label: "Cluster", Type: extensions.ConfigFieldTypeString, Default: "", Placeholder: "留空表示全部集群", Order: 30, Group: "数据范围"},
		{Key: "check_interval_seconds", Label: "检查周期", Type: extensions.ConfigFieldTypeDuration, Default: 300, Min: floatPtr(30), Max: floatPtr(86400), Unit: "seconds", Order: 40, Group: "执行策略"},
		{Key: "cooldown_seconds", Label: "冷却时间", Type: extensions.ConfigFieldTypeDuration, Default: 43200, Min: floatPtr(0), Max: floatPtr(315360000), Unit: "seconds", Order: 50, Group: "告警策略"},
	}
}

func publicSchema(description string, enabled bool, extra ...extensions.ConfigField) extensions.ConfigSchema {
	fields := commonFields(enabled)
	fields = append(fields, extra...)
	return extensions.ConfigSchema{Version: "v1", Description: description, Fields: fields}
}
func floatPtr(value float64) *float64 { return &value }
func cloneJSONB(value models.JSONB) models.JSONB {
	result := models.JSONB{}
	for key, item := range value {
		result[key] = item
	}
	return result
}

var (
	managementOnce     sync.Once
	managementRegistry *extensions.ManagementRegistry
	providerOnce       sync.Once
	providerRegistry   *extensions.ProviderRegistry
)

func NewManagementRegistry() *extensions.ManagementRegistry {
	registry := extensions.NewManagementRegistry()
	register := func(provider extensions.Provider, binding string, adapter publicManagementAdapter) {
		if err := registry.Register(extensions.ExtensionRegistration{Manifest: provider.Manifest(), Binding: &extensions.ExecutionBinding{Kind: extensions.ExecutionBindingScheduledTask, Key: binding}, EditorMode: extensions.ConfigEditorModeGeneric, Management: adapter}); err != nil {
			panic(err)
		}
	}
	job := NewJobHealthProvider()
	register(job, "job_health_alert", publicManagementAdapter{schema: publicSchema("Job Health 使用现有作业和告警数据；没有 scheduler/metrics 时保持 disabled 或 unavailable。", true), defaults: models.JSONB{"enabled": true, "notification_enabled": false, "cluster": "", "check_interval_seconds": 60, "cooldown_seconds": 604800}})
	oom := NewSlurmOOMRiskProvider()
	register(oom, "slurm_oom_risk_alert", publicManagementAdapter{schema: publicSchema("OOM 风险使用统一扩展 Rule/State/Cooldown/Dedup/Shadow/Notification 契约。", true, extensions.ConfigField{Key: "memory_usage_threshold", Label: "节点内存使用率前置条件", Type: extensions.ConfigFieldTypePercentage, Default: 60.0, Min: floatPtr(0), Max: floatPtr(100), Unit: "%", Order: 60, Group: "风险判断"}), defaults: models.JSONB{"enabled": true, "notification_enabled": false, "cluster": "", "check_interval_seconds": 300, "cooldown_seconds": 43200, "memory_usage_threshold": 60.0}})
	gpfs := NewStorageQuotaProvider()
	register(gpfs, "storage_quota_alert", publicManagementAdapter{schema: publicSchema("GPFS 是可选扩展；没有 GPFS provider 或 quota samples 时保持 disabled / not configured。", false, extensions.ConfigField{Key: "filesystem", Label: "Filesystem", Type: extensions.ConfigFieldTypeString, Default: "", Order: 60, Group: "数据范围"}, extensions.ConfigField{Key: "fileset", Label: "Fileset", Type: extensions.ConfigFieldTypeString, Default: "", Order: 70, Group: "数据范围"}, extensions.ConfigField{Key: "usage_threshold", Label: "使用率阈值", Type: extensions.ConfigFieldTypePercentage, Default: 80.0, Min: floatPtr(0), Max: floatPtr(100), Unit: "%", Order: 80, Group: "告警策略"}), defaults: models.JSONB{"enabled": false, "notification_enabled": false, "cluster": "", "check_interval_seconds": 300, "cooldown_seconds": 604800, "filesystem": "", "fileset": "", "usage_threshold": 80.0}})
	return registry
}

func NewProviderRegistry() *extensions.ProviderRegistry {
	registry := extensions.NewProviderRegistry()
	for _, provider := range []extensions.Provider{NewJobHealthProvider(), NewSlurmOOMRiskProvider(), NewStorageQuotaProvider()} {
		if err := registry.Register(provider); err != nil {
			panic(err)
		}
	}
	return registry
}
func PublicManagementRegistry() *extensions.ManagementRegistry {
	managementOnce.Do(func() { managementRegistry = NewManagementRegistry() })
	return managementRegistry
}
func PublicProviderRegistry() *extensions.ProviderRegistry {
	providerOnce.Do(func() { providerRegistry = NewProviderRegistry() })
	return providerRegistry
}
