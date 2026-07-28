package api

import "strings"

type jobMonitoringQueryPlanItem struct {
	Kind        string
	VariableKey string
	Query       string
	Rule        JobMonitoringAggregationRule
}

func buildJobMonitoringQueryPlan(config jobMetricConfig, clusterCode, user, node string) []jobMonitoringQueryPlanItem {
	plan := make([]jobMonitoringQueryPlanItem, 0, len(config.Queries))
	for _, item := range config.Queries {
		if !item.Enabled || strings.TrimSpace(item.Kind) == "" || strings.TrimSpace(item.Query) == "" {
			continue
		}
		rule := config.AggregationRules[item.VariableKey]
		if len(rule.Actions) == 0 {
			rule = config.AggregationRules[item.Kind]
		}
		plan = append(plan, jobMonitoringQueryPlanItem{
			Kind: item.Kind, VariableKey: item.VariableKey,
			Query: renderJobMonitoringQuery(item.Query, clusterCode, config, user, node), Rule: rule,
		})
	}
	return plan
}
