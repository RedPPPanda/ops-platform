package api

import (
	"net/http/httptest"
	"testing"

	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func TestRenderMetricQueryForClusterUsesMetadataJobSuffix(t *testing.T) {
	cluster := models.Cluster{Code: "local-cluster", Metadata: models.JSONB{"job_suffix": "local"}}
	query := `node_ext_node_cpu_usage_ratio{site="$cluster",job="node-metrics-fast-$job_suffix"} or node_ext_ipmi_power_watts{site="$cluster",job="node-metrics-long-$job_suffix"} or node_ext_service_up{site="$cluster",job="node-metrics-slow-$job_suffix"} or node_ext_slurm_job_processes{site="$cluster",job="node-metrics-jobs-$job_suffix"}`
	got := renderMetricQueryForCluster(query, cluster, "", "")
	want := `node_ext_node_cpu_usage_ratio{site="local-cluster",job="node-metrics-fast-local"} or node_ext_ipmi_power_watts{site="local-cluster",job="node-metrics-long-local"} or node_ext_service_up{site="local-cluster",job="node-metrics-slow-local"} or node_ext_slurm_job_processes{site="local-cluster",job="node-metrics-jobs-local"}`
	if got != want {
		t.Fatalf("rendered query mismatch\nwant: %s\n got: %s", want, got)
	}
}

func TestRenderMetricQueryForClusterFallsBackToClusterCode(t *testing.T) {
	cluster := models.Cluster{Code: "hanhai25"}
	got := renderMetricQueryForCluster(`metric{site="$cluster",job="node-metrics-fast-$job_suffix"}`, cluster, "", "")
	want := `metric{site="hanhai25",job="node-metrics-fast-hanhai25"}`
	if got != want {
		t.Fatalf("rendered query mismatch\nwant: %s\n got: %s", want, got)
	}
}

func TestRenderJobMonitoringQueryUsesConfiguredJobSuffix(t *testing.T) {
	got := renderJobMonitoringQuery(`metric{site="$cluster",job="node-metrics-jobs-$job_suffix"}`, "local-cluster", jobMetricConfig{JobSuffix: "local"}, "", "")
	want := `metric{site="local-cluster",job="node-metrics-jobs-local"}`
	if got != want {
		t.Fatalf("job monitoring query mismatch\nwant: %s\n got: %s", want, got)
	}
}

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

func TestSortClusterNodesByHealthPrioritizesNodeAndSlurmIssues(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/?sort_by=health&sort_order=asc", nil)
	nodes := []models.Node{
		{Hostname: "f-online-no-slurm", Status: "online"},
		{Hostname: "d-slurm-draining", Status: "online"},
		{Hostname: "b-slurm-down", Status: "online"},
		{Hostname: "e-online-normal", Status: "online"},
		{Hostname: "c-node-stale", Status: "stale"},
		{Hostname: "a-node-offline", Status: "offline"},
	}
	sortClusterNodes(nodes, c, map[string]string{
		"b-slurm-down":     "down",
		"d-slurm-draining": "draining",
		"e-online-normal":  "mixed",
	})
	want := []string{"a-node-offline", "b-slurm-down", "c-node-stale", "d-slurm-draining", "e-online-normal", "f-online-no-slurm"}
	for index, hostname := range want {
		if nodes[index].Hostname != hostname {
			t.Fatalf("node order mismatch at %d: want %s, got %s", index, hostname, nodes[index].Hostname)
		}
	}
}
