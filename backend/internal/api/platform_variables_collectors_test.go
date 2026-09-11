package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestNodeHealthColumnsForVariablesOnlyCollectsDueFields(t *testing.T) {
	columns := []metricPanelConfig{
		{Key: "cpu_usage", VariableKey: "node_ext.cpu_usage_percent"},
		{Key: "memory_usage", VariableKey: "node_ext.memory_usage_percent"},
	}
	variables := []models.PlatformVariable{{
		Key:    "node_ext.memory_usage_percent",
		Config: models.JSONB{"field": "memory_usage"},
	}}
	selected := nodeHealthColumnsForVariables(columns, variables)
	if len(selected) != 1 || selected[0].Key != "memory_usage" {
		t.Fatalf("expected only the due memory column, got %#v", selected)
	}
}

func TestNodeHealthColumnsForVariablesAddsDetailOnlyVariable(t *testing.T) {
	variables := []models.PlatformVariable{{
		Key: "node_ext.io_wait_percent", Name: "IO Wait", Unit: "%",
		Config: models.JSONB{"field": "iowait", "query": "node_iowait * 100", "column_type": "stat"},
	}}
	selected := nodeHealthColumnsForVariables(nil, variables)
	if len(selected) != 1 {
		t.Fatalf("expected one synthesized column, got %#v", selected)
	}
	if selected[0].Key != "iowait" || selected[0].VariableKey != "node_ext.io_wait_percent" || selected[0].Query != "node_iowait * 100" {
		t.Fatalf("unexpected synthesized column: %#v", selected[0])
	}
}

func TestNodeTableMetricSampleTextPreservesLabelValue(t *testing.T) {
	value := NodeTableMetricValue{Text: "drain", Status: "normal"}
	if got := nodeTableMetricSampleText(value); got != "drain" {
		t.Fatalf("sample text = %q, want drain", got)
	}
	if got := nodeTableMetricSampleText(NodeTableMetricValue{Status: "normal"}); got != "normal" {
		t.Fatalf("fallback sample text = %q, want normal", got)
	}
}
