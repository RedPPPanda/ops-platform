package api

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

var jobTemplateVariablePattern = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*(?:\|[A-Za-z_][A-Za-z0-9_]*)?)\s*\}\}`)

func applyJobDerivedFields(item *JobMonitoringItem, config jobMetricConfig) {
	view := config.View
	fields := view.DerivedFields
	if len(fields) == 0 {
		fields = defaultJobMonitoringDerivedFields()
	}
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
	if item.Health == "" {
		item.Health = "normal"
		setJobDerivedField(item, config, "health", item.Health)
	}
	if item.HealthMessage == "" {
		item.HealthMessage = "资源使用正常"
		setJobDerivedField(item, config, "health_message", item.HealthMessage)
	}
	if item.AllocationHelp == "" {
		item.AllocationHelp = defaultJobAllocationHelp(item.AllocationAccuracy)
		setJobDerivedField(item, config, "allocation_help", item.AllocationHelp)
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

func jobDerivedRuleMatches(item *JobMonitoringItem, config jobMetricConfig, rule JobMonitoringDerivedRule) bool {
	if rule.Field == "" || rule.Operator == "" {
		return false
	}
	value, exists := jobDerivedFieldValue(item, config, rule.Field)
	switch strings.ToLower(rule.Operator) {
	case "missing":
		return !exists || strings.TrimSpace(value) == ""
	case "present":
		return exists && strings.TrimSpace(value) != ""
	case "eq":
		return strings.EqualFold(value, resolveJobDerivedRuleValue(rule.Value, config.View))
	case "ne":
		return !strings.EqualFold(value, resolveJobDerivedRuleValue(rule.Value, config.View))
	case "lt", "lte", "gt", "gte":
		left, ok := jobDerivedFieldNumber(item, config, rule.Field)
		if !ok {
			return false
		}
		right, err := strconv.ParseFloat(resolveJobDerivedRuleValue(rule.Value, config.View), 64)
		if err != nil {
			return false
		}
		switch strings.ToLower(rule.Operator) {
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
	case "$overloaded_cpu_usage_percent":
		return strconv.FormatFloat(view.OverloadedCPUUsagePercent, 'f', -1, 64)
	default:
		return value
	}
}

func setJobDerivedField(item *JobMonitoringItem, config jobMetricConfig, key string, value string) {
	setJobStringField(item, jobMetricConfig{}, key, value, false)
	setJobDerivedVariableValue(item, config, key, value)
}

func setJobDerivedNumericField(item *JobMonitoringItem, config jobMetricConfig, key string, value float64) {
	setJobNumericField(item, jobMetricConfig{}, key, value, false)
	setJobDerivedVariableValue(item, config, key, value)
}

func setJobDerivedVariableValue(item *JobMonitoringItem, config jobMetricConfig, key string, value any) {
	if item.Values == nil {
		item.Values = models.JSONB{}
	}
	if strings.TrimSpace(key) != "" {
		item.Values[key] = value
	}
	if definition, ok := config.Fields[key]; ok {
		if definition.Key != "" {
			item.Values[definition.Key] = value
		}
		if definition.VariableKey != "" {
			item.Values[definition.VariableKey] = value
		}
	}
}

func jobDerivedNumericValues(item *JobMonitoringItem, config jobMetricConfig) map[string]float64 {
	keys := []string{
		"cpu", "allocated_cpu", "cpu_usage_percent", "memory", "read_bps", "write_bps", "processes",
		"allocated_gpu", "gpu_memory", "gpu_processes", "gpu_usage_percent",
		"submit_time", "start_time", "elapsed_seconds", "queue_seconds", "time_limit_seconds", "time_left_seconds",
		"idle_cpu_usage_percent", "overloaded_cpu_usage_percent",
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

func renderJobDerivedTemplate(template string, item *JobMonitoringItem, config jobMetricConfig) string {
	return jobTemplateVariablePattern.ReplaceAllStringFunc(template, func(match string) string {
		name := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(match, "{{"), "}}"))
		value, _ := jobDerivedFormattedValue(item, config, name)
		return value
	})
}

func jobDerivedFormattedValue(item *JobMonitoringItem, config jobMetricConfig, raw string) (string, bool) {
	parts := strings.SplitN(raw, "|", 2)
	key := strings.TrimSpace(parts[0])
	format := ""
	if len(parts) == 2 {
		format = strings.TrimSpace(parts[1])
	}
	value, ok := jobDerivedFieldValue(item, config, key)
	if !ok {
		return "-", false
	}
	number, numeric := jobDerivedFieldNumber(item, config, key)
	if numeric {
		switch format {
		case "cores":
			return fmt.Sprintf("%.1f cores", number), true
		case "percent":
			return fmt.Sprintf("%.1f%%", number), true
		case "bytes":
			return formatBytesForDisplay(number), true
		case "duration":
			return formatDurationForDisplay(number), true
		case "time":
			t := unixSecondsTime(number)
			return formatJobTimeValue(t), t != nil
		}
	}
	return value, true
}

func jobDerivedFieldValue(item *JobMonitoringItem, config jobMetricConfig, key string) (string, bool) {
	switch key {
	case "allocation_help":
		return defaultString(item.AllocationHelp, defaultJobAllocationHelp(item.AllocationAccuracy)), true
	case "idle_cpu_usage_percent":
		return strconv.FormatFloat(config.View.IdleCPUUsagePercent, 'f', -1, 64), true
	case "overloaded_cpu_usage_percent":
		return strconv.FormatFloat(config.View.OverloadedCPUUsagePercent, 'f', -1, 64), true
	case "gpu_identity":
		if len(item.GPUIndexes) > 0 {
			return strings.Join(item.GPUIndexes, ", "), true
		}
		return strings.Join(item.GPUUUIDs, ", "), len(item.GPUUUIDs) > 0
	}
	if number, ok := jobDerivedFieldNumber(item, config, key); ok {
		return strconv.FormatFloat(number, 'f', -1, 64), true
	}
	value, ok := jobMonitoringValue(*item, config, key)
	if !ok || value == nil {
		return "", false
	}
	switch typed := value.(type) {
	case string:
		value := strings.TrimSpace(typed)
		return value, value != ""
	case bool:
		return strconv.FormatBool(typed), true
	case []string:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(item); value != "" {
				items = append(items, value)
			}
		}
		return strings.Join(items, ", "), len(items) > 0
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
				items = append(items, value)
			}
		}
		return strings.Join(items, ", "), len(items) > 0
	case *time.Time:
		return formatJobTimeValue(typed), typed != nil
	case time.Time:
		return formatJobTimeValue(&typed), !typed.IsZero()
	}
	valueText := strings.TrimSpace(fmt.Sprint(value))
	return valueText, valueText != ""
}

func jobDerivedFieldNumber(item *JobMonitoringItem, config jobMetricConfig, key string) (float64, bool) {
	switch key {
	case "idle_cpu_usage_percent":
		return config.View.IdleCPUUsagePercent, true
	case "overloaded_cpu_usage_percent":
		return config.View.OverloadedCPUUsagePercent, true
	default:
		return jobNumericFieldValue(*item, key, config)
	}
}

func defaultJobAllocationHelp(accuracy string) string {
	if accuracy == "job" {
		return "来自 Job 级 Slurm 申请 CPU 指标。"
	}
	return "缺少 Slurm 申请量指标。"
}

func formatBytesForDisplay(value float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	size := value
	unit := 0
	for size >= 1024 && unit < len(units)-1 {
		size /= 1024
		unit++
	}
	return fmt.Sprintf("%.1f %s", size, units[unit])
}

func formatDurationForDisplay(value float64) string {
	if value < 0 || !isFiniteFloat(value) {
		return "-"
	}
	seconds := int64(value + 0.5)
	days := seconds / 86400
	seconds %= 86400
	hours := seconds / 3600
	seconds %= 3600
	minutes := seconds / 60
	seconds %= 60
	if days > 0 {
		return fmt.Sprintf("%dd %02d:%02d:%02d", days, hours, minutes, seconds)
	}
	return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds)
}

func formatJobTimeValue(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.Format(time.RFC3339)
}

func unixSecondsTime(value float64) *time.Time {
	if value <= 0 || !isFiniteFloat(value) {
		return nil
	}
	seconds := int64(value)
	nanos := int64((value - float64(seconds)) * 1e9)
	t := time.Unix(seconds, nanos).UTC()
	return &t
}

func finitePointer(value float64) *float64 {
	if !isFiniteFloat(value) {
		return nil
	}
	return &value
}

func isFiniteFloat(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}
