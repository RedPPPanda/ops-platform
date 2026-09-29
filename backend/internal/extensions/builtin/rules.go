package builtin

import (
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

// StorageQuotaRuleDefinition maps the current GPFS policy into the common
// RuleDefinition without changing its ratio threshold or hysteresis meaning.
// The State Engine will use Recovery and CooldownSeconds; the Rule Engine only
// evaluates the condition itself.
func StorageQuotaRuleDefinition(config models.JSONB) (extensions.RuleDefinition, error) {
	policy := jsonObject(config["policy"])
	threshold := floatWithDefault(policy["threshold_ratio"], 0.8)
	if threshold < 0 || threshold > 1 {
		return extensions.RuleDefinition{}, fmt.Errorf("storage quota threshold_ratio must be between 0 and 1")
	}
	maxAge := durationSeconds(policy["sample_max_age_seconds"], 15*time.Minute)
	cooldown := durationSeconds(policy["cooldown_seconds"], 7*24*time.Hour)
	return extensions.RuleDefinition{
		ContractVersion: extensions.ContractVersion,
		Key:             "storage-quota-usage",
		Name:            "GPFS 用户存储使用率告警",
		ExtensionKey:    StorageQuotaExtensionKey,
		ObjectType:      gpfsUserQuotaObject,
		Enabled:         builtinBoolWithDefault(policy["enabled"], true),
		Condition: extensions.RuleCondition{
			MetricKey: "gpfs_usage_ratio", Operator: ">=", Value: threshold,
		},
		Recovery: &extensions.RuleCondition{
			MetricKey: "gpfs_usage_ratio", Operator: "<", Value: threshold,
		},
		CooldownSeconds: int(cooldown / time.Second),
		DedupBy:         []string{"cluster_id", "filesystem", "fileset", "user"},
		MaxAgeSeconds:   int(maxAge / time.Second),
		Notification: extensions.RuleNotification{
			ChannelKey: builtinConfigString(jsonObject(config["notification"]), "channel_key", ""),
		},
	}, nil
}

// SlurmOOMRiskRuleDefinition maps the business conditions of the existing
// complete PromQL risk result. The six-query trend/prediction algorithm,
// ten-minute history window, and forty-minute forecast remain inside the
// Provider/data adapter. The public rule only sees the resulting facts and
// necessary derived business indicators; it does not expose predict_linear or
// the underlying PromQL joins as user-facing rule fields.
func SlurmOOMRiskRuleDefinition(config models.JSONB) (extensions.RuleDefinition, error) {
	policy := jsonObject(config["policy"])
	maxAge := ruleConfiguredDuration(policy, "max_sample_age_seconds", 3*time.Minute)
	cooldown := ruleConfiguredDuration(policy, "cooldown_seconds", 12*time.Hour)
	nodeMemoryThreshold := floatWithDefault(policy["memory_usage_threshold_ratio"], 0.60)
	if maxAge <= 0 || cooldown < 0 {
		return extensions.RuleDefinition{}, fmt.Errorf("invalid Slurm OOM rule timing")
	}
	if nodeMemoryThreshold < 0 || nodeMemoryThreshold > 1 {
		return extensions.RuleDefinition{}, fmt.Errorf("invalid Slurm OOM memory usage threshold")
	}
	return extensions.RuleDefinition{
		ContractVersion: extensions.ContractVersion,
		Key:             "slurm-oom-risk",
		Name:            "Slurm 作业内存耗尽风险预警",
		ExtensionKey:    SlurmOOMRiskExtensionKey,
		ObjectType:      slurmJobObject,
		Enabled:         builtinBoolWithDefault(policy["enabled"], true),
		Conditions: []extensions.RuleCondition{
			{MetricKey: "job_state", Operator: "==", Value: "RUNNING"},
			{MetricKey: "node_memory_usage_percent", Operator: ">", Value: nodeMemoryThreshold * 100},
			{MetricKey: "oom_node_forecast_exceeds_available", Operator: "==", Value: true},
			{MetricKey: "oom_job_memory_growth_positive", Operator: "==", Value: true},
		},
		CooldownSeconds: int(cooldown / time.Second),
		DedupBy:         []string{"cluster_id", "job_id"},
		MaxAgeSeconds:   int(maxAge / time.Second),
		Notification: extensions.RuleNotification{
			ChannelKey: builtinConfigString(jsonObject(config["notification"]), "channel_key", ""),
		},
	}, nil
}

func ruleConfiguredDuration(config models.JSONB, key string, fallback time.Duration) time.Duration {
	raw, exists := config[key]
	if !exists {
		return fallback
	}
	var seconds float64
	switch typed := raw.(type) {
	case int:
		seconds = float64(typed)
	case int64:
		seconds = float64(typed)
	case float64:
		seconds = typed
	case string:
		if _, err := fmt.Sscanf(strings.TrimSpace(typed), "%f", &seconds); err != nil {
			return fallback
		}
	default:
		return fallback
	}
	return time.Duration(seconds * float64(time.Second))
}

func builtinConfigString(config models.JSONB, key, fallback string) string {
	value := strings.TrimSpace(fmt.Sprint(config[key]))
	if value == "" || value == "<nil>" {
		return fallback
	}
	return value
}
