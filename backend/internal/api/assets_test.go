package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestRenderMetricQueryWithBareVariableInBraces(t *testing.T) {
	query := `sum by (job_id) (rate(node_ext_slurm_job_cpu_seconds_total{$selector}[$rate_window]))`
	rendered := renderMetricQueryWithVariables(query, map[string]string{
		"selector":    `site="hanhai22"`,
		"rate_window": "5m",
	})
	expected := `sum by (job_id) (rate(node_ext_slurm_job_cpu_seconds_total{site="hanhai22"}[5m]))`
	if rendered != expected {
		t.Fatalf("rendered query mismatch\nwant: %s\n got: %s", expected, rendered)
	}
}

func TestRenderMetricQueryWithBracedVariable(t *testing.T) {
	query := `sum by (${label}) (node_ext_slurm_job_processes{${selector}})`
	rendered := renderMetricQueryWithVariables(query, map[string]string{
		"label":    "job_id",
		"selector": `cluster="hanhai22"`,
	})
	expected := `sum by (job_id) (node_ext_slurm_job_processes{cluster="hanhai22"})`
	if rendered != expected {
		t.Fatalf("rendered query mismatch\nwant: %s\n got: %s", expected, rendered)
	}
}

func TestRenderMetricQueryForClusterUsesMetadataJobSuffix(t *testing.T) {
	query := `node_ext_node_cpu_usage_ratio{site="$cluster",job="node-metrics-fast-$job_suffix"}`
	rendered := renderMetricQueryForCluster(query, models.Cluster{Code: "local-cluster", Metadata: models.JSONB{"job_suffix": "local"}}, "", "")
	want := `node_ext_node_cpu_usage_ratio{site="local-cluster",job="node-metrics-fast-local"}`
	if rendered != want {
		t.Fatalf("rendered query mismatch\nwant: %s\n got: %s", want, rendered)
	}
}

func TestRenderMetricQueryForClusterFallsBackToClusterCode(t *testing.T) {
	query := `job="node-metrics-fast-$job_suffix",site="$cluster"`
	rendered := renderMetricQueryForCluster(query, models.Cluster{Code: "hanhai25"}, "", "")
	want := `job="node-metrics-fast-hanhai25",site="hanhai25"`
	if rendered != want {
		t.Fatalf("rendered query mismatch\nwant: %s\n got: %s", want, rendered)
	}
}
