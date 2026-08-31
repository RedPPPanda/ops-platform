package api

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

func setJobAggregationVariableNumber(group *jobAggregation, variableKey string, value float64, onlyIfZero bool) {
	if !isFiniteFloat(value) {
		return
	}
	if onlyIfZero {
		if current, ok := jobAggregationVariableNumber(group, variableKey); ok && current > 0 {
			return
		}
	}
	setJobAggregationVariableValue(group, variableKey, value)
}

func setJobAggregationVariableTime(group *jobAggregation, variableKey string, value float64) {
	if ts := unixSecondsTime(value); ts != nil {
		setJobAggregationVariableValue(group, variableKey, ts)
	}
}

func setJobAggregationVariableString(group *jobAggregation, variableKey string, value string, onlyIfEmpty bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	variableKey = strings.TrimSpace(variableKey)
	if onlyIfEmpty && variableKey != "" {
		if current, ok := group.variableValues[variableKey]; ok && strings.TrimSpace(fmt.Sprint(current)) != "" {
			return
		}
	}
	setJobAggregationVariableValue(group, variableKey, value)
}

func setJobAggregationVariableValue(group *jobAggregation, variableKey string, value any) {
	variableKey = strings.TrimSpace(variableKey)
	if variableKey == "" {
		return
	}
	if group.variableValues == nil {
		group.variableValues = models.JSONB{}
	}
	group.variableValues[variableKey] = value
}

func jobAggregationVariableNumber(group *jobAggregation, variableKey string) (float64, bool) {
	variableKey = strings.TrimSpace(variableKey)
	if variableKey == "" || group.variableValues == nil {
		return 0, false
	}
	switch value := group.variableValues[variableKey].(type) {
	case float64:
		return value, true
	case float32:
		return float64(value), true
	case int:
		return float64(value), true
	case int64:
		return float64(value), true
	default:
		return 0, false
	}
}

func setJobNumericField(item *JobMonitoringItem, config jobMetricConfig, target string, value float64, onlyIfZero bool) {
	field := jobMonitoringStorageField(config, target)
	structField := jobMonitoringItemField(item, field)
	if !structField.IsValid() || !structField.CanSet() {
		return
	}
	switch structField.Kind() {
	case reflect.Float64:
		if !onlyIfZero || structField.Float() <= 0 {
			structField.SetFloat(value)
		}
	case reflect.Pointer:
		if structField.Type().Elem().Kind() != reflect.Float64 {
			return
		}
		if onlyIfZero && !structField.IsNil() && structField.Elem().Float() > 0 {
			return
		}
		if pointer := finitePointer(value); pointer != nil {
			structField.Set(reflect.ValueOf(pointer))
		}
	}
}

func setJobTimeField(item *JobMonitoringItem, config jobMetricConfig, target string, value float64) {
	field := jobMonitoringStorageField(config, target)
	structField := jobMonitoringItemField(item, field)
	if !structField.IsValid() || !structField.CanSet() || structField.Kind() != reflect.Pointer || structField.Type() != reflect.TypeOf((*time.Time)(nil)) {
		return
	}
	if ts := unixSecondsTime(value); ts != nil {
		structField.Set(reflect.ValueOf(ts))
	}
}

func setJobStringField(item *JobMonitoringItem, config jobMetricConfig, target string, value string, onlyIfEmpty bool) {
	if value == "" {
		return
	}
	field := jobMonitoringStorageField(config, target)
	structField := jobMonitoringItemField(item, field)
	if !structField.IsValid() || !structField.CanSet() || structField.Kind() != reflect.String {
		return
	}
	if !onlyIfEmpty || strings.TrimSpace(structField.String()) == "" {
		structField.SetString(value)
	}
}

func setJobBoolField(item *JobMonitoringItem, config jobMetricConfig, target string, value bool) {
	field := jobMonitoringStorageField(config, target)
	structField := jobMonitoringItemField(item, field)
	if !structField.IsValid() || !structField.CanSet() || structField.Kind() != reflect.Bool {
		return
	}
	structField.SetBool(value)
}

func setJobStaticField(item *JobMonitoringItem, config jobMetricConfig, target string, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	field := jobMonitoringStorageField(config, target)
	structField := jobMonitoringItemField(item, field)
	if !structField.IsValid() || !structField.CanSet() {
		return
	}
	switch structField.Kind() {
	case reflect.String:
		structField.SetString(value)
	case reflect.Bool:
		switch strings.ToLower(value) {
		case "true", "1", "yes":
			structField.SetBool(true)
		case "false", "0", "no":
			structField.SetBool(false)
		}
	}
}

func jobAggregationNumberConditionMatched(actual float64, operator string, expectedText string) (bool, bool) {
	expected, err := strconv.ParseFloat(strings.TrimSpace(expectedText), 64)
	if err != nil {
		return false, false
	}
	switch strings.TrimSpace(operator) {
	case ">", "gt":
		return actual > expected, true
	case ">=", "gte":
		return actual >= expected, true
	case "<", "lt":
		return actual < expected, true
	case "<=", "lte":
		return actual <= expected, true
	case "=", "==", "eq":
		return actual == expected, true
	case "!=", "ne":
		return actual != expected, true
	default:
		return false, false
	}
}

func collectJobLabel(group *jobAggregation, target string, label string, sample PrometheusQueryResult) {
	if label == "" {
		return
	}
	collectJobSet(group, target, strings.TrimSpace(sample.Metric[label]))
}

func collectJobVariableLabel(group *jobAggregation, variableKey string, label string, sample PrometheusQueryResult) {
	if label == "" {
		return
	}
	collectJobVariableSet(group, variableKey, strings.TrimSpace(sample.Metric[label]))
}

func collectJobSet(group *jobAggregation, target string, value string) {
	if target == "nodes" {
		value = normalizeJobAggregationNodeName(value)
	}
	if value == "" {
		return
	}
	if group.sets == nil {
		group.sets = map[string]map[string]struct{}{}
	}
	if group.sets[target] == nil {
		group.sets[target] = map[string]struct{}{}
	}
	group.sets[target][value] = struct{}{}
	switch target {
	case "users":
		group.users[value] = struct{}{}
	case "nodes":
		group.nodes[value] = struct{}{}
	case "roles":
		group.roles[value] = struct{}{}
	case "programs":
		group.programs[value] = struct{}{}
	case "sources":
		group.sources[value] = struct{}{}
	case "gpu_uuids":
		group.gpus[value] = struct{}{}
	case "gpu_indexes":
		group.gpuIdx[value] = struct{}{}
	case "gpu_process_names":
		group.gpuProcs[value] = struct{}{}
	}
}

func collectJobVariableSet(group *jobAggregation, variableKey string, value string) {
	variableKey = strings.TrimSpace(variableKey)
	value = strings.TrimSpace(value)
	if variableKey == "job.nodes" {
		value = normalizeJobAggregationNodeName(value)
	}
	if variableKey == "" || value == "" {
		return
	}
	if group.variableSets == nil {
		group.variableSets = map[string]map[string]struct{}{}
	}
	if group.variableSets[variableKey] == nil {
		group.variableSets[variableKey] = map[string]struct{}{}
	}
	group.variableSets[variableKey][value] = struct{}{}
	setJobAggregationVariableValue(group, variableKey, sortedSet(group.variableSets[variableKey]))
}

func normalizeJobAggregationNodeName(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if hostname := hostnameFromInstance(value); hostname != "" {
		return hostname
	}
	return value
}

func setJobAggregationFinalVariableValues(group *jobAggregation, config jobMetricConfig) {
	for _, rule := range config.FinalizeRules {
		value, ok := jobMonitoringValue(group.item, config, rule.SourceField)
		if !ok {
			continue
		}
		if rule.SkipEmpty && jobMonitoringEmptyValue(value) {
			continue
		}
		setJobAggregationVariableValue(group, rule.TargetVariable, value)
	}
}

func mergeJobMonitoringValues(values models.JSONB, generated models.JSONB) models.JSONB {
	if values == nil {
		values = models.JSONB{}
	}
	for key, value := range generated {
		if strings.TrimSpace(key) == "" {
			continue
		}
		if _, exists := values[key]; exists {
			continue
		}
		values[key] = value
	}
	return values
}
