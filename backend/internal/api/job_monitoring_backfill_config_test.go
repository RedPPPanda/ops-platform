package api

import (
	"strings"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestJobBackfillMetricsRequiresVersionedConfiguration(t *testing.T) {
	_, err := jobBackfillMetrics(models.JSONB{}, "job_metrics")
	if err == nil || !strings.Contains(err.Error(), "job_metrics is required") {
		t.Fatalf("error = %v, want missing job_metrics configuration", err)
	}
}

func TestJobBackfillMetricsLoadsConfiguredQueries(t *testing.T) {
	metrics, err := jobBackfillMetrics(models.JSONB{
		"job_metrics": []any{
			map[string]any{"key": "cpu", "query": "configured_query", "unit": "core"},
			map[string]any{"key": "", "query": "ignored"},
		},
	}, "job_metrics")
	if err != nil {
		t.Fatalf("jobBackfillMetrics() error = %v", err)
	}
	if len(metrics) != 1 || metrics[0].Key != "cpu" || metrics[0].Query != "configured_query" || metrics[0].Unit != "core" {
		t.Fatalf("metrics = %#v", metrics)
	}
}

func TestRequiredMissingCurrentQueryUsesConfiguredTemplate(t *testing.T) {
	query, err := requiredMissingCurrentQuery(models.JSONB{
		"info_query": `job_info{site="$cluster",job_id="$job_id"}`,
	}, "info_query", "cluster-a", "42")
	if err != nil {
		t.Fatalf("requiredMissingCurrentQuery() error = %v", err)
	}
	if query != `job_info{site="cluster-a",job_id="42"}` {
		t.Fatalf("query = %q", query)
	}

	if _, err := requiredMissingCurrentQuery(models.JSONB{}, "info_query", "cluster-a", "42"); err == nil {
		t.Fatal("expected missing info_query to fail")
	}
}
