package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestBuildAlertRuleImpactResolvesDerivedDefinitionInputs(t *testing.T) {
	variables := []models.PlatformVariable{
		{Key: "job.cpu_usage_cores", Config: models.JSONB{"field": "cpu", "generated_by": models.JSONB{"type": "monitor_definition", "definition_key": "job.runtime_cpu"}}},
		{Key: "job.allocated_cpu_cores", Config: models.JSONB{"field": "allocated_cpu", "generated_by": models.JSONB{"type": "monitor_definition", "definition_key": "job.allocated_cpu"}}},
		{Key: "job.cpu_usage_percent", Config: models.JSONB{"field": "cpu_usage_percent", "expression": "cpu / allocated_cpu * 100", "generated_by": models.JSONB{"type": "derived_field"}}},
	}
	byKey, byField := alertImpactVariableIndexes(variables)
	direct := byKey["job.cpu_usage_percent"]
	item := buildAlertRuleImpact(models.AlertRule{ID: 1, Key: "cpu", RuleType: "variable", Enabled: true, Variable: &direct}, byKey, byField)
	if item.RequiresConsumerSwitch || item.MigrationStatus != "stable_projection_and_runtime_derived" {
		t.Fatalf("unexpected migration result: %#v", item)
	}
	if got := stringsForTest(item.MonitorDefinitions); got != "job.allocated_cpu,job.runtime_cpu" {
		t.Fatalf("definitions = %q", got)
	}
	if got := stringsForTest(item.DerivedVariables); got != "job.cpu_usage_percent" {
		t.Fatalf("derived variables = %q", got)
	}
}

func TestBuildAlertRuleImpactKeepsLegacyDependencyActionable(t *testing.T) {
	variables := []models.PlatformVariable{
		{Key: "job.legacy", Config: models.JSONB{"field": "legacy", "generated_by": models.JSONB{"type": "aggregation_actions"}}},
	}
	byKey, byField := alertImpactVariableIndexes(variables)
	direct := byKey["job.legacy"]
	item := buildAlertRuleImpact(models.AlertRule{ID: 2, Key: "legacy", RuleType: "variable", Variable: &direct}, byKey, byField)
	if !item.RequiresConsumerSwitch || item.MigrationStatus != "legacy_writer_dependency" {
		t.Fatalf("legacy dependency was not actionable: %#v", item)
	}
}

func stringsForTest(values []string) string {
	result := ""
	for _, value := range values {
		if result != "" {
			result += ","
		}
		result += value
	}
	return result
}
