package api

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var jobTemplateVariablePattern = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*(?:\|[A-Za-z_][A-Za-z0-9_]*)?)\s*\}\}`)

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
	case "idle_cpu_usage_percent":
		return strconv.FormatFloat(config.View.IdleCPUUsagePercent, 'f', -1, 64), true
	case "idle_gpu_usage_percent":
		return strconv.FormatFloat(config.View.IdleGPUUsagePercent, 'f', -1, 64), true
	case "overloaded_cpu_usage_percent":
		return strconv.FormatFloat(config.View.OverloadedCPUUsagePercent, 'f', -1, 64), true
	}
	if definition, ok := config.Fields[key]; ok {
		if value, ok := jobMonitoringConfiguredFieldJSONValue(*item, config, definition); ok {
			return jobDerivedValueText(value)
		}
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

func jobDerivedValueText(value any) (string, bool) {
	switch typed := value.(type) {
	case nil:
		return "", false
	case string:
		value := strings.TrimSpace(typed)
		return value, value != ""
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
	default:
		valueText := strings.TrimSpace(fmt.Sprint(value))
		return valueText, valueText != ""
	}
}

func jobDerivedFieldNumber(item *JobMonitoringItem, config jobMetricConfig, key string) (float64, bool) {
	switch key {
	case "idle_cpu_usage_percent":
		return config.View.IdleCPUUsagePercent, true
	case "idle_gpu_usage_percent":
		return config.View.IdleGPUUsagePercent, true
	case "overloaded_cpu_usage_percent":
		return config.View.OverloadedCPUUsagePercent, true
	default:
		return jobNumericFieldValue(*item, key, config)
	}
}
