package api

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

func jobMonitoringStorageField(config jobMetricConfig, target string) string {
	target = strings.TrimSpace(target)
	if target == "" {
		return ""
	}
	if definition, ok := config.Fields[target]; ok {
		if definition.Field != "" {
			return definition.Field
		}
	}
	return target
}

func jobMonitoringItemField(item *JobMonitoringItem, jsonField string) reflect.Value {
	if jsonField == "" {
		return reflect.Value{}
	}
	value := reflect.ValueOf(item)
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

func jobMonitoringItemValueField(value reflect.Value, jsonField string) reflect.Value {
	if jsonField == "" {
		return reflect.Value{}
	}
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	typ := value.Type()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag := strings.Split(field.Tag.Get("json"), ",")[0]
		if tag == jsonField {
			return value.Field(i)
		}
	}
	return reflect.Value{}
}

func jobMonitoringItemValues(item JobMonitoringItem, config jobMetricConfig) models.JSONB {
	values := models.JSONB{}
	for key, field := range config.Fields {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(field.Field) == "" {
			continue
		}
		if value, ok := jobMonitoringConfiguredFieldJSONValue(item, config, field); ok {
			values[key] = value
		}
	}
	for _, column := range config.View.Columns {
		if !column.Enabled || strings.TrimSpace(column.Key) == "" {
			continue
		}
		key := column.Key
		field := jobMonitoringStorageField(config, key)
		if definition, ok := config.Fields[key]; ok {
			if value, ok := jobMonitoringConfiguredFieldJSONValue(item, config, definition); ok {
				values[key] = value
				continue
			}
		}
		if value, ok := jobMonitoringItemJSONValue(item, field); ok {
			values[key] = value
		}
	}
	return values
}

func jobMonitoringConfiguredFieldJSONValue(item JobMonitoringItem, config jobMetricConfig, field JobMonitoringFieldDefinition) (any, bool) {
	if expression := strings.TrimSpace(field.SortExpression); expression != "" {
		value, err := evalNumericExpression(expression, jobDerivedNumericValues(&item, config))
		return value, err == nil && isFiniteFloat(value)
	}
	if field.SortField != "" {
		if value, ok := jobMonitoringItemJSONValue(item, field.SortField); ok {
			return value, true
		}
	}
	if value, ok := jobMonitoringItemJSONValue(item, field.Field); ok && !jobMonitoringEmptyValue(value) {
		return value, true
	}
	for _, fallback := range field.FallbackFields {
		if value, ok := jobMonitoringItemJSONValue(item, fallback); ok && !jobMonitoringEmptyValue(value) {
			return value, true
		}
	}
	if value, ok := jobMonitoringItemJSONValue(item, field.Field); ok {
		return value, true
	}
	return nil, false
}

func jobMonitoringEmptyValue(value any) bool {
	if value == nil {
		return true
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed) == ""
	case []string:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	}
	return false
}

func jobMonitoringItemJSONValue(item JobMonitoringItem, field string) (any, bool) {
	if value, ok := jobMonitoringValue(item, jobMetricConfig{}, field); ok {
		return value, true
	}
	return nil, false
}

func jobMonitoringValue(item JobMonitoringItem, config jobMetricConfig, key string) (any, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, false
	}
	foundNull := false
	for _, candidate := range jobMonitoringValueCandidates(config, key) {
		if item.Values != nil {
			if value, ok := item.Values[candidate]; ok {
				if value != nil {
					return value, true
				}
				foundNull = true
			}
		}
	}
	for _, candidate := range jobMonitoringValueCandidates(config, key) {
		if value, ok := jobMonitoringStructValue(item, candidate); ok {
			if value != nil {
				return value, true
			}
			foundNull = true
		}
	}
	if foundNull {
		return nil, true
	}
	return nil, false
}

func jobMonitoringValueCandidates(config jobMetricConfig, key string) []string {
	key = strings.TrimSpace(key)
	if candidates, ok := config.FieldCandidates[key]; ok {
		return candidates
	}
	candidates := []string{}
	add := func(values ...string) {
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value != "" {
				candidates = append(candidates, value)
			}
		}
	}
	add(key)
	if definition, ok := config.Fields[key]; ok {
		add(definition.Key, definition.VariableKey, definition.Field, definition.SortField)
		add(definition.FallbackFields...)
	}
	for _, definition := range config.Fields {
		if !jobMonitoringFieldDefinitionMatches(definition, key) {
			continue
		}
		add(definition.Key, definition.VariableKey, definition.Field, definition.SortField)
		add(definition.FallbackFields...)
	}
	return uniqueJobMonitoringValueCandidates(candidates)
}

func jobMonitoringFieldCandidateMap(fields map[string]JobMonitoringFieldDefinition) map[string][]string {
	result := map[string][]string{}
	for key, definition := range fields {
		candidates := jobMonitoringFieldDefinitionCandidates(key, definition)
		for _, alias := range candidates {
			if strings.TrimSpace(alias) == "" {
				continue
			}
			result[alias] = uniqueJobMonitoringValueCandidates(append(result[alias], candidates...))
		}
	}
	return result
}

func jobMonitoringFieldDefinitionCandidates(key string, definition JobMonitoringFieldDefinition) []string {
	candidates := []string{}
	add := func(values ...string) {
		for _, value := range values {
			value = strings.TrimSpace(value)
			if value != "" {
				candidates = append(candidates, value)
			}
		}
	}
	add(key, definition.Key, definition.VariableKey, definition.Field, definition.SortField)
	add(definition.FallbackFields...)
	return uniqueJobMonitoringValueCandidates(candidates)
}

func jobMonitoringFieldDefinitionMatches(definition JobMonitoringFieldDefinition, key string) bool {
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	for _, candidate := range append([]string{definition.Key, definition.VariableKey, definition.Field, definition.SortField}, definition.FallbackFields...) {
		if strings.TrimSpace(candidate) == key {
			return true
		}
	}
	return false
}

func uniqueJobMonitoringValueCandidates(values []string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func jobMonitoringStructValue(item JobMonitoringItem, field string) (any, bool) {
	structField := jobMonitoringItemValueField(reflect.ValueOf(item), field)
	if !structField.IsValid() {
		return nil, false
	}
	switch structField.Kind() {
	case reflect.String:
		return structField.String(), true
	case reflect.Bool:
		return structField.Bool(), true
	case reflect.Float64:
		return structField.Float(), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return structField.Int(), true
	case reflect.Slice:
		values := make([]string, 0, structField.Len())
		for i := 0; i < structField.Len(); i++ {
			values = append(values, fmt.Sprint(structField.Index(i).Interface()))
		}
		return values, true
	case reflect.Pointer:
		if structField.IsNil() {
			return nil, true
		}
		if structField.Type() == reflect.TypeOf((*time.Time)(nil)) {
			return structField.Interface().(*time.Time), true
		}
		if structField.Type().Elem().Kind() == reflect.Float64 {
			return structField.Elem().Float(), true
		}
	}
	return nil, false
}

func jobMonitoringNumericValue(item JobMonitoringItem, config jobMetricConfig, key string) (float64, bool) {
	value, ok := jobMonitoringValue(item, config, key)
	if !ok || value == nil {
		return 0, false
	}
	switch typed := value.(type) {
	case float64:
		return typed, isFiniteFloat(typed)
	case float32:
		value := float64(typed)
		return value, isFiniteFloat(value)
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil && isFiniteFloat(parsed)
	case *time.Time:
		if typed == nil || typed.IsZero() {
			return 0, false
		}
		return float64(typed.Unix()), true
	case time.Time:
		if typed.IsZero() {
			return 0, false
		}
		return float64(typed.Unix()), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed, err == nil && isFiniteFloat(parsed)
	default:
		return 0, false
	}
}
