package api

import (
	"strings"
)

func applyJobDerivedFields(item *JobMonitoringItem, config jobMetricConfig) {
	view := config.View
	fields := view.DerivedFields
	for _, field := range fields {
		if !strings.EqualFold(field.Type, "expression") {
			continue
		}
		if value, ok := evaluateJobDerivedExpression(item, config, field); ok {
			setJobDerivedNumericField(item, config, field.Key, value)
		}
	}
	for _, field := range fields {
		if strings.EqualFold(field.Type, "expression") {
			continue
		}
		value := evaluateJobDerivedField(item, config, field)
		if value == "" {
			continue
		}
		setJobDerivedField(item, config, field.Key, value)
	}
}

func evaluateJobDerivedExpression(item *JobMonitoringItem, config jobMetricConfig, field JobMonitoringDerivedField) (float64, bool) {
	for _, rule := range field.Rules {
		if jobDerivedRuleMatches(item, config, rule) && rule.Skip {
			return 0, false
		}
	}
	expression := strings.TrimSpace(field.Expression)
	if expression == "" {
		expression = strings.TrimSpace(field.DefaultValue)
	}
	if expression == "" {
		return 0, false
	}
	value, err := evalNumericExpression(expression, jobDerivedNumericValues(item, config))
	return value, err == nil && isFiniteFloat(value)
}

func evaluateJobDerivedField(item *JobMonitoringItem, config jobMetricConfig, field JobMonitoringDerivedField) string {
	for _, rule := range field.Rules {
		if jobDerivedRuleMatches(item, config, rule) {
			if rule.Skip {
				return ""
			}
			if rule.Template != "" {
				return renderJobDerivedTemplate(rule.Template, item, config)
			}
			if rule.Result != "" {
				return renderJobDerivedTemplate(rule.Result, item, config)
			}
		}
	}
	if field.Template != "" {
		return renderJobDerivedTemplate(field.Template, item, config)
	}
	return renderJobDerivedTemplate(field.DefaultValue, item, config)
}

func jobDerivedNumericValues(item *JobMonitoringItem, config jobMetricConfig) map[string]float64 {
	keys := []string{
		"cpu", "allocated_cpu", "cpu_usage_percent", "memory", "read_bps", "write_bps", "processes",
		"allocated_gpu", "gpu_memory", "gpu_processes", "gpu_usage_percent",
		"submit_time", "start_time", "elapsed_seconds", "queue_seconds", "time_limit_seconds", "time_left_seconds",
		"idle_cpu_usage_percent", "idle_gpu_usage_percent", "overloaded_cpu_usage_percent",
	}
	values := map[string]float64{}
	for _, key := range keys {
		if value, ok := jobDerivedFieldNumber(item, config, key); ok {
			values[key] = value
		}
	}
	for key := range config.Fields {
		if value, ok := jobDerivedFieldNumber(item, config, key); ok {
			values[key] = value
		}
	}
	for key := range item.Values {
		if value, ok := jobDerivedFieldNumber(item, config, key); ok {
			values[key] = value
		}
	}
	return values
}
