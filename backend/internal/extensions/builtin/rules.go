package builtin

import (
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

// BuildRuleDefinition keeps the public instances on the common rule contract.
// The domain adapters remain optional; without one the providers report a
// missing/degraded data quality result instead of producing a false finding.
func (JobHealthProvider) BuildRuleDefinition(config models.JSONB) (extensions.RuleDefinition, error) {
	policy := object(config["policy"])
	return extensions.RuleDefinition{
		ContractVersion: extensions.ContractVersion,
		Key:             "job-health",
		Name:            "作业健康状态",
		ExtensionKey:    JobHealthExtensionKey,
		ObjectType:      "slurm_job",
		Enabled:         boolValue(policy["enabled"], true),
		Condition:       extensions.RuleCondition{MetricKey: "job_health", Operator: "!=", Value: "ok"},
		CooldownSeconds: int(durationValue(policy["cooldown_seconds"], 7*24*time.Hour).Seconds()),
		DedupBy:         []string{"cluster_id", "job_id", "rule_key"},
	}, nil
}

func (SlurmOOMRiskProvider) BuildRuleDefinition(config models.JSONB) (extensions.RuleDefinition, error) {
	policy := object(config["policy"])
	threshold := floatValue(policy["memory_usage_threshold_ratio"], 0.60)
	if threshold < 0 || threshold > 1 {
		return extensions.RuleDefinition{}, fmt.Errorf("memory_usage_threshold_ratio must be between 0 and 1")
	}
	return extensions.RuleDefinition{
		ContractVersion: extensions.ContractVersion,
		Key:             "slurm-oom-risk",
		Name:            "Slurm 作业内存耗尽风险预警",
		ExtensionKey:    SlurmOOMRiskExtensionKey,
		ObjectType:      "slurm_job",
		Enabled:         boolValue(policy["enabled"], true),
		Conditions: []extensions.RuleCondition{
			{MetricKey: "job_state", Operator: "==", Value: "RUNNING"},
			{MetricKey: "node_memory_usage_percent", Operator: ">", Value: threshold * 100},
			{MetricKey: "oom_node_forecast_exceeds_available", Operator: "==", Value: true},
		},
		CooldownSeconds: int(durationValue(policy["cooldown_seconds"], 12*time.Hour).Seconds()),
		DedupBy:         []string{"cluster_id", "job_id"},
	}, nil
}

func (StorageQuotaProvider) BuildRuleDefinition(config models.JSONB) (extensions.RuleDefinition, error) {
	policy := object(config["policy"])
	threshold := floatValue(policy["threshold_ratio"], 0.8)
	if threshold < 0 || threshold > 1 {
		return extensions.RuleDefinition{}, fmt.Errorf("threshold_ratio must be between 0 and 1")
	}
	return extensions.RuleDefinition{
		ContractVersion: extensions.ContractVersion,
		Key:             "storage-quota-usage",
		Name:            "GPFS 用户存储使用率告警",
		ExtensionKey:    StorageQuotaExtensionKey,
		ObjectType:      "gpfs_user_quota",
		Enabled:         boolValue(policy["enabled"], false),
		Condition:       extensions.RuleCondition{MetricKey: "gpfs_usage_ratio", Operator: ">=", Value: threshold},
		Recovery:        &extensions.RuleCondition{MetricKey: "gpfs_usage_ratio", Operator: "<", Value: threshold},
		CooldownSeconds: int(durationValue(policy["cooldown_seconds"], 7*24*time.Hour).Seconds()),
		DedupBy:         []string{"cluster_id", "filesystem", "fileset", "user"},
	}, nil
}

func (JobHealthProvider) ShadowObjectIdentity(finding extensions.Finding) (extensions.ObjectIdentity, error) {
	return objectIdentity(finding, "slurm_job", "job_id")
}

func (SlurmOOMRiskProvider) ShadowObjectIdentity(finding extensions.Finding) (extensions.ObjectIdentity, error) {
	return objectIdentity(finding, "slurm_job", "job_id")
}

func (StorageQuotaProvider) ShadowObjectIdentity(finding extensions.Finding) (extensions.ObjectIdentity, error) {
	return objectIdentity(finding, "gpfs_user_quota", "object_name")
}

func objectIdentity(finding extensions.Finding, objectType, fallback string) (extensions.ObjectIdentity, error) {
	key := strings.TrimSpace(finding.DisplayID)
	if key == "" {
		key = strings.TrimSpace(fmt.Sprint(finding.Evidence[fallback]))
	}
	if key == "" {
		key = strings.TrimSpace(finding.Identity.ObjectKey)
	}
	if key == "" {
		return extensions.ObjectIdentity{}, fmt.Errorf("%s finding %s has no object identity", objectType, finding.DedupKey)
	}
	return extensions.NewObjectIdentity(extensions.ObjectDescriptor{
		Key: objectType, DisplayName: objectType, IdentityFields: []string{"cluster_id", fallback},
	}, models.JSONB{"cluster_id": finding.Identity.ClusterID, fallback: key, "object_key": finding.Identity.ObjectKey})
}

func (JobHealthProvider) ShadowLegacyResult(finding extensions.Finding, rule extensions.RuleDefinition) (bool, models.JSONB, error) {
	return findingStateMatches(finding, rule)
}

func (SlurmOOMRiskProvider) ShadowLegacyResult(finding extensions.Finding, rule extensions.RuleDefinition) (bool, models.JSONB, error) {
	return findingStateMatches(finding, rule)
}

func (StorageQuotaProvider) ShadowLegacyResult(finding extensions.Finding, rule extensions.RuleDefinition) (bool, models.JSONB, error) {
	ratio := floatValue(finding.Evidence["block_usage_ratio"], -1)
	threshold := floatValue(rule.Condition.Value, -1)
	if ratio < 0 || threshold < 0 {
		return false, nil, fmt.Errorf("GPFS finding has no usable ratio evidence")
	}
	return ratio >= threshold, models.JSONB{"legacy_metric_key": "gpfs_usage_ratio", "legacy_metric_value": ratio, "legacy_threshold": threshold}, nil
}

func findingStateMatches(finding extensions.Finding, rule extensions.RuleDefinition) (bool, models.JSONB, error) {
	if strings.TrimSpace(finding.State) == "" {
		return false, nil, fmt.Errorf("finding state is required")
	}
	return strings.EqualFold(finding.State, "firing"), models.JSONB{"state": finding.State, "rule_key": rule.Key}, nil
}
