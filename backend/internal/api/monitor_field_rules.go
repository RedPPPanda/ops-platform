package api

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"ops-platform/backend/internal/models"
)

type monitorDefinitionMappedSample struct {
	Text             map[string]string
	Fields           map[string]any
	Rejected         bool
	ConversionErrors int
	DefaultedFields  int
	IgnoredFields    int
}

// mapMonitorDefinitionSampleWithRules is the single mapping implementation
// used by validation, runtime preview, and materialization. Keeping those paths
// together prevents a definition from validating differently from how it runs.
func mapMonitorDefinitionSampleWithRules(sample PrometheusQueryResult, mappings []models.MonitorFieldMapping) monitorDefinitionMappedSample {
	result := monitorDefinitionMappedSample{Text: map[string]string{}, Fields: map[string]any{}}
	for _, mapping := range sortedMonitorFieldMappings(mappings) {
		raw, present := monitorDefinitionSourceValue(sample, mapping)
		if monitorDefinitionIgnoreConditionsMatch(raw, present, result.Text, mapping.IgnoreWhen) {
			present = false
			result.IgnoredFields++
		}
		if present && monitorDefinitionIgnoredValue(raw, mapping.IgnoredValues) {
			present = false
			result.IgnoredFields++
		}
		if !present {
			policy := normalizedMonitorMissingPolicy(mapping.MissingPolicy)
			if policy == "default" {
				raw = mapping.DefaultValue
				present = true
				result.DefaultedFields++
			} else if mapping.Required || mapping.UniqueKeyPart || policy == "reject" {
				result.Rejected = true
				continue
			} else {
				continue
			}
		}
		value, text, err := convertMonitorFieldValue(raw, mapping.ValueType)
		if err != nil {
			result.ConversionErrors++
			result.Rejected = true
			continue
		}
		result.Text[mapping.FieldKey] = text
		result.Fields[mapping.FieldKey] = value
	}
	return result
}

func monitorDefinitionIgnoreConditionsMatch(raw string, present bool, mapped map[string]string, conditions models.MonitorFieldConditions) bool {
	if len(conditions) == 0 {
		return false
	}
	for _, condition := range conditions {
		value, exists := raw, present
		if condition.FieldKey != "$value" {
			value, exists = mapped[condition.FieldKey]
		}
		switch condition.Operator {
		case "equals":
			if !exists || strings.TrimSpace(value) != condition.Value {
				return false
			}
		case "not_equals":
			if !exists || strings.TrimSpace(value) == condition.Value {
				return false
			}
		case "equals_ci":
			if !exists || !strings.EqualFold(strings.TrimSpace(value), condition.Value) {
				return false
			}
		case "present":
			if !exists || strings.TrimSpace(value) == "" {
				return false
			}
		case "missing":
			if exists && strings.TrimSpace(value) != "" {
				return false
			}
		case "slurm_node_list":
			if !exists || len(expandSlurmNodeList(value)) == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func monitorDefinitionIgnoredValue(raw string, ignored models.StringList) bool {
	raw = strings.TrimSpace(raw)
	for _, value := range ignored {
		if raw == strings.TrimSpace(value) {
			return true
		}
	}
	return false
}

func monitorDefinitionSourceValue(sample PrometheusQueryResult, mapping models.MonitorFieldMapping) (string, bool) {
	if mapping.SourceKind == "value" {
		value := fmt.Sprint(prometheusSampleValue(sample))
		return value, strings.TrimSpace(value) != ""
	}
	value, exists := sample.Metric[mapping.SourceKey]
	value = strings.TrimSpace(value)
	return value, exists && value != ""
}

func convertMonitorFieldValue(raw, valueType string) (any, string, error) {
	raw = strings.TrimSpace(raw)
	switch strings.ToLower(strings.TrimSpace(valueType)) {
	case "", "string":
		return raw, raw, nil
	case "number":
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return nil, "", fmt.Errorf("%q is not a finite number", raw)
		}
		return value, strconv.FormatFloat(value, 'g', -1, 64), nil
	case "integer":
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			floatValue, floatErr := strconv.ParseFloat(raw, 64)
			if floatErr != nil || math.Trunc(floatValue) != floatValue || floatValue > math.MaxInt64 || floatValue < math.MinInt64 {
				return nil, "", fmt.Errorf("%q is not an integer", raw)
			}
			value = int64(floatValue)
		}
		return value, strconv.FormatInt(value, 10), nil
	case "boolean":
		switch strings.ToLower(raw) {
		case "true", "1", "yes", "on":
			return true, "true", nil
		case "false", "0", "no", "off":
			return false, "false", nil
		}
		number, err := strconv.ParseFloat(raw, 64)
		if err == nil && !math.IsNaN(number) && !math.IsInf(number, 0) {
			value := number > 0
			return value, strconv.FormatBool(value), nil
		}
		return nil, "", fmt.Errorf("%q is not a boolean", raw)
	case "string_list":
		if raw == "" {
			return []string{}, "", nil
		}
		return []string{raw}, raw, nil
	default:
		return nil, "", fmt.Errorf("unsupported value type %q", valueType)
	}
}

func mergeMonitorDefinitionFields(current map[string]any, incoming map[string]any, mappings []models.MonitorFieldMapping) (bool, int) {
	rejected := false
	conflicts := 0
	for _, mapping := range sortedMonitorFieldMappings(mappings) {
		incomingValue, incomingExists := incoming[mapping.FieldKey]
		if !incomingExists {
			continue
		}
		currentValue, currentExists := current[mapping.FieldKey]
		if !currentExists || monitorDefinitionEmptyValue(currentValue) {
			current[mapping.FieldKey] = incomingValue
			continue
		}
		if reflect.DeepEqual(currentValue, incomingValue) {
			continue
		}
		conflicts++
		switch normalizedMonitorConflictPolicy(mapping.ConflictPolicy) {
		case "union":
			current[mapping.FieldKey] = mergeMonitorDefinitionStringLists(currentValue, incomingValue)
		case "replace":
			current[mapping.FieldKey] = incomingValue
		case "reject":
			rejected = true
		case "keep_first", "fill_if_empty":
			// The current non-empty value remains authoritative.
		}
	}
	return rejected, conflicts
}

func monitorDefinitionEmptyValue(value any) bool {
	if value == nil {
		return true
	}
	switch typed := value.(type) {
	case []string:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	default:
		return strings.TrimSpace(fmt.Sprint(value)) == ""
	}
}

func mergeMonitorDefinitionStringLists(values ...any) []string {
	seen := map[string]struct{}{}
	for _, value := range values {
		switch typed := value.(type) {
		case string:
			if text := strings.TrimSpace(typed); text != "" {
				seen[text] = struct{}{}
			}
		case []string:
			for _, item := range typed {
				if text := strings.TrimSpace(item); text != "" {
					seen[text] = struct{}{}
				}
			}
		case []any:
			for _, item := range typed {
				if item == nil {
					continue
				}
				if text := strings.TrimSpace(fmt.Sprint(item)); text != "" {
					seen[text] = struct{}{}
				}
			}
		}
	}
	result := make([]string, 0, len(seen))
	for value := range seen {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func sortedMonitorFieldMappings(mappings []models.MonitorFieldMapping) []models.MonitorFieldMapping {
	result := append([]models.MonitorFieldMapping(nil), mappings...)
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Priority == result[j].Priority {
			return result[i].FieldKey < result[j].FieldKey
		}
		return result[i].Priority < result[j].Priority
	})
	return result
}

func normalizedMonitorMissingPolicy(policy string) string {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "reject", "default", "skip_field":
		return strings.ToLower(strings.TrimSpace(policy))
	case "", "empty":
		return "skip_field"
	default:
		return strings.ToLower(strings.TrimSpace(policy))
	}
}

func normalizedMonitorConflictPolicy(policy string) string {
	switch strings.ToLower(strings.TrimSpace(policy)) {
	case "reject", "replace", "keep_first", "fill_if_empty", "union":
		return strings.ToLower(strings.TrimSpace(policy))
	case "":
		return "fill_if_empty"
	default:
		return strings.ToLower(strings.TrimSpace(policy))
	}
}

func normalizedMonitorIgnoredValues(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func normalizedMonitorFieldConditions(conditions []models.MonitorFieldCondition) []models.MonitorFieldCondition {
	result := make([]models.MonitorFieldCondition, 0, len(conditions))
	for _, condition := range conditions {
		condition.FieldKey = strings.TrimSpace(condition.FieldKey)
		condition.Operator = strings.ToLower(strings.TrimSpace(condition.Operator))
		condition.Value = strings.TrimSpace(condition.Value)
		result = append(result, condition)
	}
	return result
}

func validateMonitorFieldConditions(mappings []models.MonitorFieldMapping) error {
	ordered := sortedMonitorFieldMappings(mappings)
	available := map[string]struct{}{}
	for _, mapping := range ordered {
		for _, condition := range mapping.IgnoreWhen {
			switch condition.Operator {
			case "equals", "not_equals", "equals_ci":
				if condition.Value == "" {
					return fmt.Errorf("ignore_when for %s requires a comparison value", mapping.FieldKey)
				}
			case "present", "missing":
			case "slurm_node_list":
				if condition.FieldKey != "$value" {
					return fmt.Errorf("slurm_node_list for %s can only inspect $value", mapping.FieldKey)
				}
			default:
				return fmt.Errorf("unsupported ignore_when operator for %s: %s", mapping.FieldKey, condition.Operator)
			}
			if condition.FieldKey == "$value" {
				continue
			}
			if condition.FieldKey == "" {
				return fmt.Errorf("ignore_when for %s requires field_key", mapping.FieldKey)
			}
			if _, ok := available[condition.FieldKey]; !ok {
				return fmt.Errorf("ignore_when for %s must reference a field mapped earlier: %s", mapping.FieldKey, condition.FieldKey)
			}
		}
		available[mapping.FieldKey] = struct{}{}
	}
	return nil
}
