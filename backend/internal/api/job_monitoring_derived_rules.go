package api

import (
	"strconv"
	"strings"
)

func jobDerivedRuleMatches(item *JobMonitoringItem, config jobMetricConfig, rule JobMonitoringDerivedRule) bool {
	if !jobDerivedConditionsMatch(item, config, rule.Conditions) {
		return false
	}
	return jobDerivedConditionMatches(item, config, JobMonitoringDerivedCondition{
		Field:    rule.Field,
		Operator: rule.Operator,
		Value:    rule.Value,
	})
}

func jobDerivedConditionsMatch(item *JobMonitoringItem, config jobMetricConfig, conditions []JobMonitoringDerivedCondition) bool {
	for _, condition := range conditions {
		if !jobDerivedConditionMatches(item, config, condition) {
			return false
		}
	}
	return true
}

func jobDerivedConditionMatches(item *JobMonitoringItem, config jobMetricConfig, condition JobMonitoringDerivedCondition) bool {
	if condition.Field == "" || condition.Operator == "" {
		return false
	}
	value, exists := jobDerivedFieldValue(item, config, condition.Field)
	switch strings.ToLower(condition.Operator) {
	case "missing":
		return !exists || strings.TrimSpace(value) == ""
	case "present":
		return exists && strings.TrimSpace(value) != ""
	case "eq":
		return strings.EqualFold(value, resolveJobDerivedRuleValue(condition.Value, config.View))
	case "ne":
		return !strings.EqualFold(value, resolveJobDerivedRuleValue(condition.Value, config.View))
	case "lt", "lte", "gt", "gte":
		left, ok := jobDerivedFieldNumber(item, config, condition.Field)
		if !ok {
			return false
		}
		right, err := strconv.ParseFloat(resolveJobDerivedRuleValue(condition.Value, config.View), 64)
		if err != nil {
			return false
		}
		switch strings.ToLower(condition.Operator) {
		case "lt":
			return left < right
		case "lte":
			return left <= right
		case "gt":
			return left > right
		case "gte":
			return left >= right
		}
	}
	return false
}

func resolveJobDerivedRuleValue(value string, view JobMonitoringViewConfig) string {
	switch strings.TrimSpace(value) {
	case "$idle_cpu_usage_percent":
		return strconv.FormatFloat(view.IdleCPUUsagePercent, 'f', -1, 64)
	case "$idle_gpu_usage_percent":
		return strconv.FormatFloat(view.IdleGPUUsagePercent, 'f', -1, 64)
	case "$overloaded_cpu_usage_percent":
		return strconv.FormatFloat(view.OverloadedCPUUsagePercent, 'f', -1, 64)
	default:
		return value
	}
}
