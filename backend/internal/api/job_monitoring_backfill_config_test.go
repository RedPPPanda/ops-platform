package api

import (
	"strings"
	"testing"

	"ops-platform/backend/internal/jobmonitoring"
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
	if query != `(job_info{site="cluster-a",job_id="42"}) or (job_info{site="cluster-a",array_display_id="42"})` {
		t.Fatalf("query = %q", query)
	}

	if _, err := requiredMissingCurrentQuery(models.JSONB{}, "info_query", "cluster-a", "42"); err == nil {
		t.Fatal("expected missing info_query to fail")
	}
}

func TestRenderJobBackfillQueryKeepsOrdinaryAndArraySelectorsExact(t *testing.T) {
	query := renderJobBackfillQuery(`sum by (job_id) (metric{site="$cluster",job_id="$job_id"})`, "hanhai22", "1184371_4", "5m")
	want := `(sum by (job_id) (metric{site="hanhai22",job_id="1184371_4"})) or (sum by (array_display_id) (metric{site="hanhai22",array_display_id="1184371_4"}))`
	if query != want {
		t.Fatalf("rendered query = %q, want %q", query, want)
	}
	if strings.Contains(query, `job_id=~`) || strings.Contains(query, `array_display_id=~`) {
		t.Fatal("array query must not use a fuzzy selector")
	}
}

func TestRenderJobBackfillQueryDoesNotRewriteRelatedIdentityLabels(t *testing.T) {
	identity := jobmonitoring.JobIdentity{
		DisplayJobID:   "1184371_4",
		InternalJobID:  "1184462",
		ArrayDisplayID: "1184371_4",
		ArrayJobID:     "1184371",
		ArrayTaskID:    "4",
	}
	query := renderJobBackfillQueryForIdentity(`sum by (job_id, internal_job_id, array_job_id) (metric{job_id="$job_id", internal_job_id="$internal_job_id", array_job_id="$array_job_id"})`, "hanhai22", identity, "5m")
	if !strings.Contains(query, `internal_job_id="1184462"`) || !strings.Contains(query, `array_job_id="1184371"`) {
		t.Fatalf("related identity labels were changed or not rendered: %q", query)
	}
	if strings.Contains(query, "array_internal_job_id") || strings.Contains(query, "array_array_job_id") {
		t.Fatalf("array selector rewrite corrupted related labels: %q", query)
	}
}
