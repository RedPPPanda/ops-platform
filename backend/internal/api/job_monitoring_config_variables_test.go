package api

import "testing"

func TestResolveJobMonitoringAggregationRulesUsesPublishedActions(t *testing.T) {
	templateRules := []JobMonitoringAggregationRule{
		{
			Kind:          "cluster_info",
			InputVariable: "job.query.cluster_info",
			Actions:       []JobMonitoringAggregationAction{{Op: "touch"}},
		},
		{
			Kind:          "cpu",
			InputVariable: "job.query.cpu",
			Actions:       []JobMonitoringAggregationAction{{Op: "touch"}},
		},
	}
	variableRules := []JobMonitoringAggregationRule{
		{
			Kind:        "cluster_info",
			VariableKey: "job.aggregation.cluster_info",
			Title:       "聚合作业信息",
			Actions: []JobMonitoringAggregationAction{
				{Op: "set_from_label_if_empty", Target: "user", Label: "$user_label"},
				{Op: "touch"},
			},
		},
	}

	resolved := resolveJobMonitoringAggregationRules(templateRules, variableRules)
	if len(resolved) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(resolved))
	}
	if resolved[0].InputVariable != "job.query.cluster_info" {
		t.Fatalf("template input variable was not preserved: %#v", resolved[0])
	}
	if resolved[0].VariableKey != "job.aggregation.cluster_info" || resolved[0].Title != "聚合作业信息" {
		t.Fatalf("published rule metadata was not applied: %#v", resolved[0])
	}
	if len(resolved[0].Actions) != 2 || resolved[0].Actions[0].Op != "set_from_label_if_empty" {
		t.Fatalf("published actions were not applied: %#v", resolved[0].Actions)
	}
	if len(resolved[1].Actions) != 1 || resolved[1].Actions[0].Op != "touch" {
		t.Fatalf("template fallback changed unexpectedly: %#v", resolved[1])
	}
}

func TestResolveJobMonitoringAggregationRulesIgnoresIncompletePublishedRule(t *testing.T) {
	templateRules := []JobMonitoringAggregationRule{{
		Kind:          "cluster_state",
		InputVariable: "job.query.cluster_state",
		Actions:       []JobMonitoringAggregationAction{{Op: "touch"}},
	}}
	variableRules := []JobMonitoringAggregationRule{{Kind: "cluster_state"}}

	resolved := resolveJobMonitoringAggregationRules(templateRules, variableRules)
	if len(resolved) != 1 || resolved[0].VariableKey != "" || len(resolved[0].Actions) != 1 {
		t.Fatalf("incomplete published rule should not replace template fallback: %#v", resolved)
	}
}
