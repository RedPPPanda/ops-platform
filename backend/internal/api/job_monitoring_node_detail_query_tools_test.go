package api

import (
	"strings"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestRenderJobNodeDetailQueryExpandsNodeVariables(t *testing.T) {
	config := jobMetricConfig{RateWindow: "5m"}
	rows := []JobNodeDetailRow{{Name: "node-1", Node: models.Node{Hostname: "node-1"}}}

	rendered := renderJobNodeDetailQuery(`metric{node=~"$node_regex",host="$single_node",job="$job_id"}[$rate_window]`, "cluster-a", config, `12"3`, rows)

	for _, expected := range []string{`node=~"node-1"`, `host="node-1"`, `job="12\"3"`, `[5m]`} {
		if !strings.Contains(rendered, expected) {
			t.Fatalf("rendered query %q does not contain %q", rendered, expected)
		}
	}
}

func TestRenderJobNodeDetailQueryUsesArrayTaskAllocationIdentity(t *testing.T) {
	config := jobMetricConfig{}
	query := `cluster_ext_slurm_job_node_cpus_allocated{array_job_id="$array_job_id",array_task_id="$array_task_id"}`
	got := renderJobNodeDetailQuery(query, "hanhai25", config, "285733_0", nil)
	want := `cluster_ext_slurm_job_node_cpus_allocated{array_job_id="285733",array_task_id="0"}`
	if got != want {
		t.Fatalf("rendered array allocation selector = %q, want %q", got, want)
	}
	nonArray := renderJobNodeDetailQuery(query, "hanhai25", config, "285734", nil)
	if strings.Contains(nonArray, `array_job_id=""`) || strings.Contains(nonArray, `array_task_id=""`) {
		t.Fatalf("non-array selector may match series with absent labels: %q", nonArray)
	}
}

func TestJobNodeDetailQueryToolsMatchNormalizedNodes(t *testing.T) {
	relation := JobMonitoringNodeRelationConfig{Normalizers: []string{"trim_instance_port", "short_hostname", "lowercase"}}
	rows := []JobNodeDetailRow{{Name: "NODE-1.EXAMPLE", Node: models.Node{Hostname: "NODE-1.EXAMPLE"}}}
	index := jobNodeDetailRowIndex(rows, relation)

	row, ok := findJobNodeDetailRow("node-1.example:9100", relation, index)
	if !ok || row != 0 {
		t.Fatalf("normalized node did not match: row=%d ok=%t index=%#v", row, ok, index)
	}
}

func TestJobNodeDetailSampleNodeNameFallsBackToInstance(t *testing.T) {
	config := jobMetricConfig{}
	if got := jobNodeDetailSampleNodeName(map[string]string{"instance": "node-2:9100"}, JobMonitoringNodeDetailQuery{}, config); got != "node-2" {
		t.Fatalf("unexpected instance fallback: %q", got)
	}
}

func TestJobNodeDetailQueryCacheModeDefaultsFromVariable(t *testing.T) {
	if got := jobNodeDetailQueryCacheMode(JobMonitoringNodeDetailQuery{CacheVariableKey: "node.cpu"}); got != "prefer_cache" {
		t.Fatalf("unexpected cache mode: %q", got)
	}
	if got := jobNodeDetailQueryCacheMode(JobMonitoringNodeDetailQuery{}); got != "disabled" {
		t.Fatalf("unexpected empty cache mode: %q", got)
	}
}
