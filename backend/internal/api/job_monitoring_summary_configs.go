package api

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

func applyJobSummaryConfigs(summary *JobMonitoringSummary, items []JobMonitoringItem, config jobMetricConfig) {
	for _, summaryConfig := range config.SummaryConfigs {
		if !summaryConfig.Enabled {
			continue
		}
		value := evaluateJobSummaryValue(items, summaryConfig, config)
		setJobSummaryValue(summary, summaryConfig.Target, value)
	}
}

func evaluateJobSummaryValue(items []JobMonitoringItem, summaryConfig JobMonitoringSummaryConfig, config jobMetricConfig) float64 {
	switch strings.ToLower(strings.TrimSpace(summaryConfig.Op)) {
	case "count":
		return float64(len(items))
	case "sum":
		total := 0.0
		for _, item := range items {
			if value := jobNumericSortValue(item, summaryConfig.Field, config); value >= 0 {
				total += value
			}
		}
		return total
	case "unique_count":
		values := map[string]struct{}{}
		for _, item := range items {
			collectJobSummaryUniqueValues(values, item, summaryConfig.Field, config)
		}
		return float64(len(values))
	case "count_eq":
		total := 0
		for _, item := range items {
			if strings.EqualFold(jobStringValue(item, summaryConfig.Field, config), summaryConfig.Value) {
				total++
			}
		}
		return float64(total)
	case "count_false":
		total := 0
		for _, item := range items {
			if value, ok := jobBoolValue(item, summaryConfig.Field, config); ok && !value {
				total++
			}
		}
		return float64(total)
	case "count_missing":
		total := 0
		for _, item := range items {
			if jobFieldMissing(item, summaryConfig.Field, config) {
				total++
			}
		}
		return float64(total)
	default:
		return 0
	}
}

func setJobSummaryValue(summary *JobMonitoringSummary, target string, value float64) {
	field := jobMonitoringSummaryField(summary, target)
	if !field.IsValid() || !field.CanSet() {
		return
	}
	switch field.Kind() {
	case reflect.Int:
		field.SetInt(int64(value))
	case reflect.Float64:
		field.SetFloat(value)
	}
}

func jobMonitoringSummaryField(summary *JobMonitoringSummary, jsonField string) reflect.Value {
	value := reflect.ValueOf(summary)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return reflect.Value{}
	}
	elem := value.Elem()
	typ := elem.Type()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag := strings.Split(field.Tag.Get("json"), ",")[0]
		if tag == jsonField {
			return elem.Field(i)
		}
	}
	return reflect.Value{}
}

func collectJobSummaryUniqueValues(values map[string]struct{}, item JobMonitoringItem, field string, config jobMetricConfig) {
	value, ok := jobMonitoringValue(item, config, field)
	if !ok || value == nil {
		return
	}
	switch typed := value.(type) {
	case []string:
		for _, item := range typed {
			if value := strings.TrimSpace(item); value != "" {
				values[value] = struct{}{}
			}
		}
	case []any:
		for _, item := range typed {
			if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
				values[value] = struct{}{}
			}
		}
	default:
		if value := strings.TrimSpace(fmt.Sprint(typed)); value != "" {
			values[value] = struct{}{}
		}
	}
}

func jobStringValue(item JobMonitoringItem, field string, config jobMetricConfig) string {
	value, ok := jobMonitoringValue(item, config, field)
	if !ok || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func jobBoolValue(item JobMonitoringItem, field string, config jobMetricConfig) (bool, bool) {
	value, ok := jobMonitoringValue(item, config, field)
	if !ok || value == nil {
		return false, false
	}
	switch typed := value.(type) {
	case bool:
		return typed, true
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(typed))
		return parsed, err == nil
	default:
		return false, false
	}
}

func jobFieldMissing(item JobMonitoringItem, field string, config jobMetricConfig) bool {
	value, ok := jobMonitoringValue(item, config, field)
	if !ok || value == nil {
		return true
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed) == ""
	case []string:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	case bool:
		return !typed
	default:
		if number, ok := jobMonitoringNumericValue(item, config, field); ok {
			return number <= 0
		}
		return false
	}
}
