package api

import "testing"

func TestBuildJobMonitoringQueryPlanFiltersAndRendersQueries(t *testing.T) {
	variableRule := JobMonitoringAggregationRule{Actions: []JobMonitoringAggregationAction{{Op: "set_field"}}}
	kindRule := JobMonitoringAggregationRule{Actions: []JobMonitoringAggregationAction{{Op: "set_value"}}}
	config := jobMetricConfig{
		RateWindow:   "5m",
		LabelAliases: map[string]string{"$user_label": "user"},
		Queries: []JobMonitoringQuery{
			{Kind: "cpu", VariableKey: "job.query.cpu", Query: `rate(cpu_total{site="$cluster",$user_matcher}[$rate_window])`, Enabled: true},
			{Kind: "memory", VariableKey: "job.query.memory", Query: "memory_bytes", Enabled: false},
			{Kind: "", Query: "invalid", Enabled: true},
		},
		AggregationRules: map[string]JobMonitoringAggregationRule{
			"job.query.cpu": variableRule,
			"cpu":           kindRule,
		},
	}

	plan := buildJobMonitoringQueryPlan(config, "alpha", "alice", "")
	if len(plan) != 1 {
		t.Fatalf("plan length = %d, want 1: %#v", len(plan), plan)
	}
	if plan[0].Kind != "cpu" || plan[0].VariableKey != "job.query.cpu" {
		t.Fatalf("unexpected plan identity: %#v", plan[0])
	}
	if plan[0].Query != `rate(cpu_total{site="alpha",user="alice"}[5m])` {
		t.Fatalf("rendered query = %q", plan[0].Query)
	}
	if len(plan[0].Rule.Actions) != 1 || plan[0].Rule.Actions[0].Op != "set_field" {
		t.Fatalf("expected variable-specific rule, got %#v", plan[0].Rule)
	}
}

func TestBuildJobMonitoringQueryPlanFallsBackToKindRule(t *testing.T) {
	config := jobMetricConfig{
		Queries: []JobMonitoringQuery{{Kind: "cpu", VariableKey: "job.query.cpu", Query: "up", Enabled: true}},
		AggregationRules: map[string]JobMonitoringAggregationRule{
			"cpu": {Actions: []JobMonitoringAggregationAction{{Op: "set_value"}}},
		},
	}
	plan := buildJobMonitoringQueryPlan(config, "alpha", "", "")
	if len(plan) != 1 || len(plan[0].Rule.Actions) != 1 || plan[0].Rule.Actions[0].Op != "set_value" {
		t.Fatalf("expected kind fallback rule, got %#v", plan)
	}
}

func TestBuildJobMonitoringQueryPlanUsesConfiguredJobSuffix(t *testing.T) {
	config := jobMetricConfig{
		JobSuffix: "local",
		Queries:   []JobMonitoringQuery{{Kind: "jobs", VariableKey: "job.query.jobs", Query: `metric{site="$cluster",job="node-metrics-jobs-$job_suffix"}`, Enabled: true}},
	}
	plan := buildJobMonitoringQueryPlan(config, "local-cluster", "", "")
	if len(plan) != 1 || plan[0].Query != `metric{site="local-cluster",job="node-metrics-jobs-local"}` {
		t.Fatalf("rendered job query = %#v", plan)
	}
}

func TestBuildJobMonitoringQueryPlanFallsBackToClusterCodeForJobSuffix(t *testing.T) {
	config := jobMetricConfig{
		Queries: []JobMonitoringQuery{{Kind: "jobs", VariableKey: "job.query.jobs", Query: `metric{site="$cluster",job="node-metrics-jobs-$job_suffix"}`, Enabled: true}},
	}
	plan := buildJobMonitoringQueryPlan(config, "hanhai25", "", "")
	if len(plan) != 1 || plan[0].Query != `metric{site="hanhai25",job="node-metrics-jobs-hanhai25"}` {
		t.Fatalf("rendered fallback job query = %#v", plan)
	}
}
