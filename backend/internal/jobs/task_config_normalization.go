package jobs

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

func normalizeTaskConfig(taskType string, config models.JSONB) (models.JSONB, error) {
	handler, ok := taskHandlerRegistry.Get(taskType)
	if !ok {
		return config, fmt.Errorf("unsupported task type")
	}
	return handler.Normalize(config)
}

func normalizeMonitorDefinitionCollectConfig(config models.JSONB) (models.JSONB, error) {
	policy, _ := configMap(config, "policy")
	if policy == nil {
		policy = models.JSONB{"enabled": true}
	}
	defaults := models.JSONB{
		"cleanup_run_logs":            true,
		"success_retention_seconds":   86400,
		"failure_retention_seconds":   2592000,
		"dual_read_retention_seconds": 2592000,
		"cleanup_batch_size":          2000,
		"cleanup_max_batches":         5,
	}
	for key, value := range defaults {
		if _, ok := policy[key]; !ok {
			policy[key] = value
		}
	}
	if err := requireTaskBool(policy, "enabled"); err != nil {
		return nil, err
	}
	if err := requireTaskBool(policy, "cleanup_run_logs"); err != nil {
		return nil, err
	}
	for _, key := range []string{"success_retention_seconds", "failure_retention_seconds", "dual_read_retention_seconds", "cleanup_batch_size", "cleanup_max_batches"} {
		if err := requireTaskInt(policy, key); err != nil {
			return nil, err
		}
	}
	return models.JSONB{"policy": policy}, nil
}

func normalizeMonitorDefinitionDualReadConfig(config models.JSONB) (models.JSONB, error) {
	query, ok := configMap(config, "query")
	if !ok {
		return nil, fmt.Errorf("task config query is required")
	}
	id := taskSectionInt(query, "monitor_definition_id", 0)
	if id <= 0 {
		return nil, fmt.Errorf("task config query.monitor_definition_id is required")
	}
	policy, _ := configMap(config, "policy")
	if policy == nil {
		policy = models.JSONB{"enabled": true}
	}
	if err := requireTaskBool(policy, "enabled"); err != nil {
		return nil, err
	}
	return models.JSONB{"query": models.JSONB{"monitor_definition_id": id}, "policy": policy}, nil
}

func normalizeUserEmailSyncConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskBool(policy, "enabled"); err != nil {
		return nil, err
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy}, nil
}

func normalizeUserLoginArchiveConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	for _, key := range []string{"selector_label", "login_role_regex", "session_total_metric", "session_metric", "session_info_metric", "session_start_metric", "history_sessions_metric", "last_login_metric"} {
		if err := requireTaskString(query, key); err != nil {
			return nil, err
		}
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	if err := requireTaskInt(sink, "cache_ttl_seconds"); err != nil {
		return nil, err
	}
	for _, key := range []string{"inactive_threshold_days", "retention_seconds", "session_retention_seconds", "cleanup_batch_size"} {
		if err := requireTaskInt(policy, key); err != nil {
			return nil, err
		}
	}
	if err := requireTaskBool(policy, "cleanup_expired"); err != nil {
		return nil, err
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy}, nil
}

func normalizeStorageQuotaArchiveConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	for _, key := range []string{"info_metric", "block_usage_metric", "block_quota_metric", "block_limit_metric", "files_usage_metric", "files_quota_metric", "files_limit_metric"} {
		if err := requireTaskString(query, key); err != nil {
			return nil, err
		}
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	if err := requireTaskInt(sink, "cache_ttl_seconds"); err != nil {
		return nil, err
	}
	for _, key := range []string{"retention_seconds", "cleanup_batch_size"} {
		if err := requireTaskInt(policy, key); err != nil {
			return nil, err
		}
	}
	if err := requireTaskBool(policy, "cleanup_expired"); err != nil {
		return nil, err
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy}, nil
}

func normalizeStorageQuotaAlertConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "usage_field"); err != nil {
		return nil, err
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskString(sink, "kind"); err != nil {
		return nil, err
	}
	if err := requireTaskString(sink, "target"); err != nil {
		return nil, err
	}
	if err := requireTaskInt(sink, "ttl_seconds"); err != nil {
		return nil, err
	}
	if err := requireTaskBool(policy, "enabled"); err != nil {
		return nil, err
	}
	if err := requireTaskNumberInRange(policy, "threshold_ratio", 0, 1); err != nil {
		return nil, err
	}
	if err := requireTaskNonNegativeInt(policy, "cooldown_seconds"); err != nil {
		return nil, err
	}
	if err := requireTaskInt(policy, "sample_max_age_seconds"); err != nil {
		return nil, err
	}
	notification, ok := configMap(config, "notification")
	if !ok {
		return nil, fmt.Errorf("task config notification is required")
	}
	for _, key := range []string{"channel_key", "email_connector_key", "subject", "content_type"} {
		if err := requireTaskString(notification, key); err != nil {
			return nil, err
		}
	}
	result := models.JSONB{
		"source":       source,
		"query":        query,
		"transform":    transform,
		"sink":         sink,
		"policy":       policy,
		"notification": notification,
	}
	shadow, err := normalizeExtensionShadowConfig(config)
	if err != nil {
		return nil, err
	}
	if shadow != nil {
		result["shadow"] = shadow
	}
	return result, nil
}

func normalizeSlurmOOMRiskAlertConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	for _, key := range []string{
		"risk_template",
		"running_state_template",
		"coverage_template",
		"current_memory_template",
		"node_usage_template",
		"node_available_template",
	} {
		if err := requireTaskString(query, key); err != nil {
			return nil, err
		}
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	for _, key := range []string{
		"enabled",
		"trend_window_seconds",
		"forecast_seconds",
		"max_sample_age_seconds",
		"history_tolerance_seconds",
		"cooldown_seconds",
		"retry_interval_seconds",
		"claim_lease_seconds",
		"cleanup_retention_seconds",
		"cleanup_batch_size",
	} {
		if key == "enabled" {
			if err := requireTaskBool(policy, key); err != nil {
				return nil, err
			}
			continue
		}
		if err := requireTaskInt(policy, key); err != nil {
			return nil, err
		}
	}
	notification, ok := configMap(config, "notification")
	if !ok {
		return nil, fmt.Errorf("task config notification is required")
	}
	for _, key := range []string{"channel_key", "email_connector_key", "subject", "content_type"} {
		if err := requireTaskString(notification, key); err != nil {
			return nil, err
		}
	}
	result := models.JSONB{
		"source":       source,
		"query":        query,
		"transform":    transform,
		"sink":         sink,
		"policy":       policy,
		"notification": notification,
	}
	shadow, err := normalizeExtensionShadowConfig(config)
	if err != nil {
		return nil, err
	}
	if shadow != nil {
		result["shadow"] = shadow
	}
	return result, nil
}

func normalizeExtensionShadowConfig(config models.JSONB) (models.JSONB, error) {
	shadow, ok := configMap(config, "shadow")
	if !ok {
		return nil, nil
	}
	if err := requireTaskBool(shadow, "enabled"); err != nil {
		return nil, err
	}
	return shadow, nil
}

func normalizeJobHealthAlertConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	if _, ok := query["rule_keys"]; !ok {
		return nil, fmt.Errorf("task config query.rule_keys is required")
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	if err := requireTaskBool(policy, "enabled"); err != nil {
		return nil, err
	}
	for _, key := range []string{"cooldown_seconds", "retry_interval_seconds", "claim_lease_seconds", "max_data_age_seconds"} {
		if err := requireTaskInt(policy, key); err != nil {
			return nil, err
		}
	}
	notification, ok := configMap(config, "notification")
	if !ok {
		return nil, fmt.Errorf("task config notification is required")
	}
	for _, key := range []string{"channel_key", "subject", "content_type"} {
		if err := requireTaskString(notification, key); err != nil {
			return nil, err
		}
	}
	return models.JSONB{
		"source": source, "query": query, "transform": transform, "sink": sink,
		"policy": policy, "notification": notification,
	}, nil
}

func normalizeExtensionEvaluationConfig(config models.JSONB) (models.JSONB, error) {
	if config == nil {
		return nil, fmt.Errorf("task config is required")
	}
	if err := requireTaskString(config, "extension_key"); err != nil {
		return nil, err
	}
	mode, err := extensions.ParseExecutionMode(taskConfigString(config, "execution_mode"))
	if err != nil {
		return nil, err
	}
	config["execution_mode"] = mode.String()
	return config, nil
}

func taskConfigString(config models.JSONB, key string) string {
	if config == nil {
		return ""
	}
	value, ok := config[key]
	if !ok || value == nil {
		return ""
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func normalizeAlertNotificationConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	for _, key := range []string{"policy_keys", "channel_keys", "statuses"} {
		if _, ok := query[key]; !ok {
			return nil, fmt.Errorf("task config query.%s is required", key)
		}
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	if err := requireTaskBool(policy, "enabled"); err != nil {
		return nil, err
	}
	if err := requireTaskInt(policy, "limit"); err != nil {
		return nil, err
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy}, nil
}

func normalizeAlertRuleEvaluationConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	for _, key := range []string{"rule_keys", "variable_keys"} {
		if _, ok := query[key]; !ok {
			return nil, fmt.Errorf("task config query.%s is required", key)
		}
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	for _, key := range []string{"evaluate_promql_rules", "evaluate_variable_rules"} {
		if err := requireTaskBool(policy, key); err != nil {
			return nil, err
		}
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy}, nil
}

func normalizeJobMonitoringArchiveConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	accounting, _ := configMap(config, "accounting")
	backfill, _ := configMap(config, "backfill")
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	for _, key := range []string{"retention_seconds", "max_jobs_per_cluster", "cleanup_batch_size"} {
		if err := requireTaskInt(policy, key); err != nil {
			return nil, err
		}
	}
	for _, key := range []string{"archive_current", "archive_events", "archive_history", "cleanup_expired"} {
		if err := requireTaskBool(policy, key); err != nil {
			return nil, err
		}
	}
	if len(accounting) > 0 {
		if err := requireTaskBool(accounting, "enabled"); err != nil {
			return nil, err
		}
		for _, key := range []string{"info_metric", "submit_metric", "start_metric", "end_metric", "elapsed_metric", "alloc_cpus_metric"} {
			if err := requireTaskString(accounting, key); err != nil {
				return nil, err
			}
		}
	}
	if len(backfill) > 0 {
		if err := requireTaskBool(backfill, "enabled"); err != nil {
			return nil, err
		}
		for _, key := range []string{"max_jobs_per_run", "lookback_seconds", "max_window_seconds", "step_seconds"} {
			if err := requireTaskInt(backfill, key); err != nil {
				return nil, err
			}
		}
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy, "accounting": accounting, "backfill": backfill}, nil
}

func normalizePrometheusStatusSyncConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "template"); err != nil {
		return nil, err
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	if err := requireTaskBool(policy, "sync_cluster_status"); err != nil {
		return nil, err
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy}, nil
}

func normalizeMonitoringCacheWarmConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	if _, ok := query["template"]; !ok {
		return nil, fmt.Errorf("task config query.template is required")
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	for _, key := range []string{"warm_cluster_monitoring", "warm_node_table_metrics", "use_template_cache_ttl"} {
		if err := requireTaskBool(policy, key); err != nil {
			return nil, err
		}
	}
	if err := requireTaskInt(policy, "fallback_cache_ttl_seconds"); err != nil {
		return nil, err
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy}, nil
}

func normalizePlatformVariableSampleConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	for _, key := range []string{"template", "variable_keys", "source_types", "parameter_kinds", "runtime_types", "subject_types", "availability_contexts"} {
		if _, ok := query[key]; !ok {
			return nil, fmt.Errorf("task config query.%s is required", key)
		}
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	for _, key := range []string{"cleanup_expired_samples"} {
		if err := requireTaskBool(sink, key); err != nil {
			return nil, err
		}
	}
	if err := requireTaskInt(sink, "cleanup_batch_size"); err != nil {
		return nil, err
	}
	if err := requireTaskInt(policy, "max_samples_per_variable"); err != nil {
		return nil, err
	}
	for _, key := range []string{"respect_variable_refresh", "cleanup_expired_samples"} {
		if err := requireTaskBool(policy, key); err != nil {
			return nil, err
		}
	}
	if err := requireTaskInt(policy, "cleanup_batch_size"); err != nil {
		return nil, err
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy}, nil
}

func normalizePlatformVariableMaintenanceConfig(config models.JSONB) (models.JSONB, error) {
	source, query, transform, sink, policy, err := requireTaskConfigSections(config)
	if err != nil {
		return nil, err
	}
	if err := requireTaskSource(source); err != nil {
		return nil, err
	}
	if err := requireTaskString(query, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskString(transform, "mode"); err != nil {
		return nil, err
	}
	if err := requireTaskSink(sink); err != nil {
		return nil, err
	}
	for _, key := range []string{"cleanup_expired_samples", "cleanup_disabled_samples", "cleanup_expired_latest", "cleanup_disabled_latest"} {
		if err := requireTaskBool(policy, key); err != nil {
			return nil, err
		}
	}
	for _, key := range []string{"cleanup_batch_size", "cleanup_max_batches", "cleanup_max_duration_ms"} {
		if err := requireTaskInt(policy, key); err != nil {
			return nil, err
		}
	}
	return models.JSONB{"source": source, "query": query, "transform": transform, "sink": sink, "policy": policy}, nil
}

func requireTaskConfigSections(config models.JSONB) (models.JSONB, models.JSONB, models.JSONB, models.JSONB, models.JSONB, error) {
	if config == nil {
		return nil, nil, nil, nil, nil, fmt.Errorf("task config is required")
	}
	source, ok := configMap(config, "source")
	if !ok {
		return nil, nil, nil, nil, nil, fmt.Errorf("task config source is required")
	}
	query, ok := configMap(config, "query")
	if !ok {
		return nil, nil, nil, nil, nil, fmt.Errorf("task config query is required")
	}
	transform, ok := configMap(config, "transform")
	if !ok {
		return nil, nil, nil, nil, nil, fmt.Errorf("task config transform is required")
	}
	sink, ok := configMap(config, "sink")
	if !ok {
		return nil, nil, nil, nil, nil, fmt.Errorf("task config sink is required")
	}
	policy, ok := configMap(config, "policy")
	if !ok {
		return nil, nil, nil, nil, nil, fmt.Errorf("task config policy is required")
	}
	return source, query, transform, sink, policy, nil
}

func requireTaskSource(source models.JSONB) error {
	if err := requireTaskString(source, "kind"); err != nil {
		return err
	}
	if _, ok := source["data_source_keys"]; !ok {
		return fmt.Errorf("task config source.data_source_keys is required")
	}
	if _, ok := source["cluster_codes"]; !ok {
		return fmt.Errorf("task config source.cluster_codes is required")
	}
	return nil
}

func requireTaskSink(sink models.JSONB) error {
	if err := requireTaskString(sink, "kind"); err != nil {
		return err
	}
	if err := requireTaskString(sink, "target"); err != nil {
		return err
	}
	return requireTaskInt(sink, "ttl_seconds")
}

func requireTaskString(section models.JSONB, key string) error {
	value, ok := section[key]
	if !ok || strings.TrimSpace(fmt.Sprint(value)) == "" {
		return fmt.Errorf("task config %s is required", key)
	}
	return nil
}

func requireTaskBool(section models.JSONB, key string) error {
	value, ok := section[key]
	if !ok {
		return fmt.Errorf("task config %s is required", key)
	}
	switch value.(type) {
	case bool:
		return nil
	default:
		return fmt.Errorf("task config %s must be boolean", key)
	}
}

func requireTaskInt(section models.JSONB, key string) error {
	value, ok := section[key]
	if !ok {
		return fmt.Errorf("task config %s is required", key)
	}
	switch typed := value.(type) {
	case int:
		if typed > 0 {
			return nil
		}
	case int64:
		if typed > 0 {
			return nil
		}
	case float64:
		if typed > 0 {
			return nil
		}
	}
	return fmt.Errorf("task config %s must be positive number", key)
}

func requireTaskNonNegativeInt(section models.JSONB, key string) error {
	value, ok := section[key]
	if !ok {
		return fmt.Errorf("task config %s is required", key)
	}
	switch typed := value.(type) {
	case int:
		if typed >= 0 {
			return nil
		}
	case int8:
		if typed >= 0 {
			return nil
		}
	case int16:
		if typed >= 0 {
			return nil
		}
	case int32:
		if typed >= 0 {
			return nil
		}
	case int64:
		if typed >= 0 {
			return nil
		}
	case uint, uint8, uint16, uint32, uint64:
		return nil
	case float32:
		if typed >= 0 && float32(int(typed)) == typed {
			return nil
		}
	case float64:
		if typed >= 0 && float64(int(typed)) == typed {
			return nil
		}
	}
	return fmt.Errorf("task config %s must be a non-negative integer", key)
}

func requireTaskNumberInRange(section models.JSONB, key string, minimum float64, maximum float64) error {
	value, ok := section[key]
	if !ok {
		return fmt.Errorf("task config %s is required", key)
	}
	var number float64
	switch typed := value.(type) {
	case float64:
		number = typed
	case float32:
		number = float64(typed)
	case int:
		number = float64(typed)
	case int64:
		number = float64(typed)
	default:
		return fmt.Errorf("task config %s must be a number", key)
	}
	if number < minimum || number > maximum {
		return fmt.Errorf("task config %s must be between %v and %v", key, minimum, maximum)
	}
	return nil
}
