package api

import "testing"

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
