package builtin

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestStorageQuotaRuleDefinitionPreservesCurrentThresholdAndRearm(t *testing.T) {
	rule, err := StorageQuotaRuleDefinition(models.JSONB{
		"policy": models.JSONB{
			"enabled": true, "threshold_ratio": 0.8,
			"sample_max_age_seconds": 900, "cooldown_seconds": 604800,
		},
		"notification": models.JSONB{"channel_key": "feishu-webhook"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rule.Condition.MetricKey != "gpfs_usage_ratio" || rule.Condition.Operator != ">=" || rule.Condition.Value != 0.8 {
		t.Fatalf("unexpected GPFS condition: %#v", rule.Condition)
	}
	if rule.Recovery == nil || rule.Recovery.Operator != "<" || rule.Recovery.Value != 0.8 {
		t.Fatalf("unexpected GPFS recovery: %#v", rule.Recovery)
	}
	if rule.CooldownSeconds != 604800 || rule.MaxAgeSeconds != 900 {
		t.Fatalf("unexpected GPFS timing: %#v", rule)
	}
	if err := rule.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestSlurmOOMRiskRuleDefinitionUsesBusinessConditionsNotBaselineRisk(t *testing.T) {
	rule, err := SlurmOOMRiskRuleDefinition(models.JSONB{
		"policy": models.JSONB{"max_sample_age_seconds": 180, "cooldown_seconds": 43200},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rule.Conditions) != 4 || rule.Condition.MetricKey != "" {
		t.Fatalf("OOM rule did not use the flat business condition list: %#v", rule)
	}
	want := []string{"job_state", "node_memory_usage_percent", "oom_node_forecast_exceeds_available", "oom_job_memory_growth_positive"}
	for index, condition := range rule.Conditions {
		if condition.MetricKey != want[index] {
			t.Fatalf("OOM condition %d = %#v, want metric %s", index, condition, want[index])
		}
	}
	if rule.CooldownSeconds != 43200 || rule.MaxAgeSeconds != 180 {
		t.Fatalf("unexpected OOM timing: %#v", rule)
	}
	if err := rule.Validate(); err != nil {
		t.Fatal(err)
	}
}
