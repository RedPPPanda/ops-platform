package builtin

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

func (provider *StorageQuotaProvider) BuildRuleDefinition(config models.JSONB) (extensions.RuleDefinition, error) {
	return StorageQuotaRuleDefinition(config)
}

func (provider *StorageQuotaProvider) ShadowObjectIdentity(finding extensions.Finding) (extensions.ObjectIdentity, error) {
	evidence := finding.Evidence
	user := strings.TrimSpace(finding.Identity.SubjectKey)
	if user == "" {
		user = shadowString(evidence["object_name"])
	}
	if user == "" {
		return extensions.ObjectIdentity{}, fmt.Errorf("GPFS shadow finding %s has no user identity", finding.DedupKey)
	}
	return extensions.NewObjectIdentity(gpfsUserQuotaObjectDescriptor(), models.JSONB{
		"cluster_id":   finding.Identity.ClusterID,
		"cluster_code": shadowString(evidence["cluster_code"]),
		"filesystem":   shadowString(evidence["filesystem"]),
		"fileset":      shadowString(evidence["fileset"]),
		"quota_scope":  shadowString(evidence["quota_scope"]),
		"object_type":  shadowString(evidence["object_type"]),
		"object_name":  user,
		"object_id":    shadowString(evidence["object_id"]),
		"user":         user,
	})
}

func (provider *StorageQuotaProvider) ShadowLegacyResult(finding extensions.Finding, rule extensions.RuleDefinition) (bool, models.JSONB, error) {
	ratio, ok := shadowFloat(finding.Evidence["block_usage_ratio"])
	if !ok {
		return false, nil, fmt.Errorf("GPFS shadow finding %s has no finite block_usage_ratio", finding.DedupKey)
	}
	threshold, ok := shadowFloat(rule.Condition.Value)
	if !ok {
		return false, nil, fmt.Errorf("GPFS shadow rule has no finite threshold")
	}
	result := ratio >= threshold
	evidence := cloneJSONB(finding.Evidence)
	evidence["legacy_metric_key"] = "gpfs_usage_ratio"
	evidence["legacy_metric_value"] = ratio
	evidence["legacy_operator"] = ">="
	evidence["legacy_threshold"] = threshold
	evidence["legacy_condition_result"] = result
	return result, evidence, nil
}

func (provider *SlurmOOMRiskProvider) BuildRuleDefinition(config models.JSONB) (extensions.RuleDefinition, error) {
	return SlurmOOMRiskRuleDefinition(config)
}

func (provider *SlurmOOMRiskProvider) ShadowObjectIdentity(finding extensions.Finding) (extensions.ObjectIdentity, error) {
	evidence := finding.Evidence
	jobID := strings.TrimSpace(finding.DisplayID)
	if jobID == "" {
		jobID = shadowString(evidence["job_id"])
	}
	if jobID == "" {
		return extensions.ObjectIdentity{}, fmt.Errorf("Slurm OOM shadow finding %s has no job_id", finding.DedupKey)
	}
	return extensions.NewObjectIdentity(slurmJobObjectDescriptor(), models.JSONB{
		"cluster_id":   finding.Identity.ClusterID,
		"cluster_code": shadowString(evidence["cluster_code"]),
		"job_id":       jobID,
		"user":         shadowString(evidence["user"]),
		"job_name":     shadowString(evidence["job_name"]),
		"partition":    shadowString(evidence["partition"]),
	})
}

func (provider *SlurmOOMRiskProvider) ShadowLegacyResult(finding extensions.Finding, rule extensions.RuleDefinition) (bool, models.JSONB, error) {
	result := strings.EqualFold(strings.TrimSpace(finding.State), "firing")
	evidence := cloneJSONB(finding.Evidence)
	evidence["legacy_metric_key"] = "oom_risk_detected"
	evidence["legacy_metric_value"] = result
	evidence["legacy_operator"] = "=="
	evidence["legacy_threshold"] = true
	evidence["legacy_condition_result"] = result
	return result, evidence, nil
}

func shadowString(raw any) string {
	value := strings.TrimSpace(fmt.Sprint(raw))
	if value == "<nil>" {
		return ""
	}
	return value
}

func shadowFloat(raw any) (float64, bool) {
	var value float64
	switch typed := raw.(type) {
	case float64:
		value = typed
	case float32:
		value = float64(typed)
	case int:
		value = float64(typed)
	case int64:
		value = float64(typed)
	case json.Number:
		parsed, err := typed.Float64()
		if err != nil {
			return 0, false
		}
		value = parsed
	default:
		if _, err := fmt.Sscanf(strings.TrimSpace(fmt.Sprint(raw)), "%f", &value); err != nil {
			return 0, false
		}
	}
	return value, !math.IsNaN(value) && !math.IsInf(value, 0)
}
