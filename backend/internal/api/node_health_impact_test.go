package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestBuildNodeHealthImpactClassifiesConsumerSources(t *testing.T) {
	templates := []models.MetricTemplate{{
		ID: 1, DefinitionKey: "node-table", Name: "Node table", Type: "node_health_table", Enabled: true,
		Config: models.JSONB{"columns": []any{
			map[string]any{"key": "cpu", "variable_key": "node.cpu"},
			map[string]any{"key": "scheduler", "query": "scheduler_metric{site=\"$cluster\"}"},
			map[string]any{"key": "jobs", "source": "job_current"},
		}},
	}}
	bindings := []models.MetricTemplateBinding{{ID: 4, TemplateID: 1, DefinitionKey: "binding", TargetType: "global", Enabled: true}}
	variables := []models.PlatformVariable{{
		Key: "node.cpu", Name: "CPU", Enabled: true,
		Config: models.JSONB{"runtime_type": "node_health", "field": "cpu", "query": "cpu_metric{site=\"$cluster\"}"},
	}}

	result := buildNodeHealthImpact(templates, bindings, variables)
	if result.TotalTemplates != 1 || result.ActiveBindings != 1 || result.TotalColumns != 3 {
		t.Fatalf("unexpected summary: %#v", result)
	}
	if result.VariableBackedColumns != 1 || result.DirectQueryColumns != 1 || result.RuntimeSourceColumns != 1 {
		t.Fatalf("unexpected source counts: %#v", result)
	}
	if result.ColumnsRequiringSwitch != 1 || result.TemplatesRequiringSwitch != 1 {
		t.Fatalf("direct query should be a migration candidate: %#v", result)
	}
	if got := result.Templates[0].Columns[0]; got.SourceKind != "platform_variable" || got.Query == "" || got.RequiresConsumerSwitch {
		t.Fatalf("unexpected variable column: %#v", got)
	}
	if got := result.Templates[0].Columns[2]; got.SourceKind != "runtime_source" || got.RequiresConsumerSwitch {
		t.Fatalf("runtime-owned source must not require a switch: %#v", got)
	}
}

func TestBuildNodeHealthImpactFindsInvalidAndUnusedVariables(t *testing.T) {
	templates := []models.MetricTemplate{{
		ID: 2, DefinitionKey: "broken", Type: "node_health_table", Enabled: true,
		Config: models.JSONB{"columns": []any{
			map[string]any{"key": "missing", "variable_key": "node.missing"},
			map[string]any{"key": "empty"},
		}},
	}}
	variables := []models.PlatformVariable{
		{
			Key: "node.unused", Name: "Unused", Enabled: true,
			Config: models.JSONB{"runtime_type": "node_health", "field": "unused", "query": "unused_metric"},
		},
		{
			Key: "node.candidate", Name: "Candidate", Enabled: false,
			Config: models.JSONB{"runtime_type": "node_health", "migration_group": nodeHealthSchedulerMigrationGroup, "field": "candidate", "query": "candidate_metric"},
		},
	}

	result := buildNodeHealthImpact(templates, nil, variables)
	if result.InvalidColumns != 2 || result.ColumnsRequiringSwitch != 2 {
		t.Fatalf("unexpected invalid summary: %#v", result)
	}
	if result.UnusedVariablesTotal != 1 || result.UnusedVariables[0].Key != "node.unused" {
		t.Fatalf("unexpected unused variables: %#v", result.UnusedVariables)
	}
	if result.CandidateVariablesTotal != 1 || result.CandidateVariables[0].Key != "node.candidate" {
		t.Fatalf("unexpected candidate variables: %#v", result.CandidateVariables)
	}
}
