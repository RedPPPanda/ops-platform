package api

import (
	"encoding/json"
	"testing"
)

func TestReconcileJobNodeAllocationDefaultsIsNarrowAndIdempotent(t *testing.T) {
	input := []byte(`{
  "key":"job-monitoring-default",
  "type":"job_panel",
  "config":{"job_monitoring":{
    "aggregation_rules":[{"input_variable":"job.query.node_allocation_info","target_kind":"node_allocation_info","actions":[{"op":"add_source","value":"cluster_ext_slurm_job_node_info","target_variable":"job.sources"},{"op":"touch"}]}],
    "node_detail":{"queries":[{"key":"job_node_cpus_allocated","query":` + mustJSONString(legacyJobNodeCPUAllocationQuery) + `},{"key":"node_cpu_usage","query":"custom_node_cpu_query"}]},
    "unrelated":"preserve"
  }}
}`)

	updated, changed, err := reconcileJobNodeAllocationJSON(input)
	if err != nil {
		t.Fatal(err)
	}
	if changed != 2 {
		t.Fatalf("changed=%d, want the allocation action and its exact default query", changed)
	}
	var parsed struct {
		Config struct {
			JobMonitoring struct {
				AggregationRules []struct {
					Actions []map[string]any `json:"actions"`
				} `json:"aggregation_rules"`
				NodeDetail struct {
					Queries []struct {
						Key   string `json:"key"`
						Query string `json:"query"`
					} `json:"queries"`
				} `json:"node_detail"`
				Unrelated string `json:"unrelated"`
			} `json:"job_monitoring"`
		} `json:"config"`
	}
	if err := json.Unmarshal(updated, &parsed); err != nil {
		t.Fatal(err)
	}
	rule := parsed.Config.JobMonitoring.AggregationRules[0]
	if len(rule.Actions) != 3 || rule.Actions[2]["op"] != "collect_variable_from_label" || rule.Actions[2]["target_variable"] != "job.nodes" || rule.Actions[2]["label"] != "node" {
		t.Fatalf("node allocation action not migrated: %#v", rule.Actions)
	}
	queries := parsed.Config.JobMonitoring.NodeDetail.Queries
	if queries[0].Query != defaultJobNodeCPUAllocationQuery || queries[1].Query != "custom_node_cpu_query" {
		t.Fatalf("unexpected query migration: %#v", queries)
	}
	if parsed.Config.JobMonitoring.Unrelated != "preserve" {
		t.Fatalf("unrelated config changed: %#v", parsed.Config.JobMonitoring)
	}
	second, secondChanged, err := reconcileJobNodeAllocationJSON(updated)
	if err != nil {
		t.Fatal(err)
	}
	if secondChanged != 0 || string(second) != string(updated) {
		t.Fatalf("reconciliation is not idempotent: changed=%d", secondChanged)
	}
}

func TestReconcileJobNodeAllocationPreservesCustomizedActionsAndQuery(t *testing.T) {
	input := []byte(`{
  "key":"job-monitoring-default",
  "type":"job_panel",
  "config":{"job_monitoring":{
    "aggregation_rules":[{"input_variable":"job.query.node_allocation_info","target_kind":"node_allocation_info","actions":[{"op":"add_source","value":"cluster_ext_slurm_job_node_info","target_variable":"job.sources"},{"op":"touch"},{"op":"set_static_field","target":"custom","value":"user"}]}],
    "node_detail":{"queries":[{"key":"job_node_cpus_allocated","query":"custom allocation query"}]}
  }}
}`)
	updated, changed, err := reconcileJobNodeAllocationJSON(input)
	if err != nil {
		t.Fatal(err)
	}
	if changed != 0 || string(updated) != string(input) {
		t.Fatalf("customized config was changed: changed=%d", changed)
	}
}

func mustJSONString(value string) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}
