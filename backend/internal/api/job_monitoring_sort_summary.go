package api

import (
	"sort"
	"strings"

	"ops-platform/backend/internal/models"
)

type jobSortComparable struct {
	number  float64
	text    string
	numeric bool
	exists  bool
}

func topJobs(items []JobMonitoringItem, sortBy string, limit int, config jobMetricConfig) []JobMonitoringItem {
	copied := sortJobs(items, sortBy, "desc", config)
	if limit > 0 && len(copied) > limit {
		copied = copied[:limit]
	}
	return copied
}

func sortJobs(items []JobMonitoringItem, sortBy string, sortOrder string, config jobMetricConfig) []JobMonitoringItem {
	copied := append([]JobMonitoringItem{}, items...)
	sort.SliceStable(copied, func(i, j int) bool {
		left := jobSortComparableValue(copied[i], sortBy, config)
		right := jobSortComparableValue(copied[j], sortBy, config)
		if equalJobSortComparable(left, right) {
			return copied[i].JobID < copied[j].JobID
		}
		if sortOrder == "asc" {
			return lessJobSortComparable(left, right)
		}
		return lessJobSortComparable(right, left)
	})
	return copied
}

func pageJobs(items []JobMonitoringItem, page int, pageSize int) []JobMonitoringItem {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	start := (page - 1) * pageSize
	if start >= len(items) {
		return []JobMonitoringItem{}
	}
	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}
	return items[start:end]
}

func topPositiveJobs(items []JobMonitoringItem, sortBy string, limit int, config jobMetricConfig) []JobMonitoringItem {
	filtered := make([]JobMonitoringItem, 0, len(items))
	for _, item := range items {
		if jobSortValue(item, sortBy, config) > 0 {
			filtered = append(filtered, item)
		}
	}
	return topJobs(filtered, sortBy, limit, config)
}

func jobSortValue(item JobMonitoringItem, sortBy string, config jobMetricConfig) float64 {
	sortBy = strings.TrimSpace(sortBy)
	if definition, ok := config.Fields[sortBy]; ok {
		if value, ok := jobConfiguredSortValue(item, definition, config); ok {
			return value
		}
	}
	return -1
}

func jobSortComparableValue(item JobMonitoringItem, sortBy string, config jobMetricConfig) jobSortComparable {
	sortBy = strings.TrimSpace(sortBy)
	if definition, ok := config.Fields[sortBy]; ok {
		if value, ok := jobConfiguredSortRawValue(item, definition, config); ok {
			return jobSortComparableFromValue(value)
		}
	}
	if value, ok := jobMonitoringValue(item, config, sortBy); ok {
		return jobSortComparableFromValue(value)
	}
	return jobSortComparable{}
}

func jobConfiguredSortValue(item JobMonitoringItem, definition JobMonitoringFieldDefinition, config jobMetricConfig) (float64, bool) {
	if expression := strings.TrimSpace(definition.SortExpression); expression != "" {
		value, err := evalNumericExpression(expression, jobDerivedNumericValues(&item, config))
		return value, err == nil && isFiniteFloat(value)
	}
	if field := strings.TrimSpace(definition.SortField); field != "" {
		return jobNumericFieldValue(item, field, config)
	}
	if value, ok := jobNumericFieldValue(item, definition.Key, config); ok {
		return value, true
	}
	return jobNumericFieldValue(item, definition.Field, config)
}

func jobConfiguredSortRawValue(item JobMonitoringItem, definition JobMonitoringFieldDefinition, config jobMetricConfig) (any, bool) {
	if expression := strings.TrimSpace(definition.SortExpression); expression != "" {
		value, err := evalNumericExpression(expression, jobDerivedNumericValues(&item, config))
		return value, err == nil && isFiniteFloat(value)
	}
	if field := strings.TrimSpace(definition.SortField); field != "" {
		return jobMonitoringValue(item, config, field)
	}
	if value, ok := jobMonitoringValue(item, config, definition.Key); ok && !jobMonitoringEmptyValue(value) {
		return value, true
	}
	if value, ok := jobMonitoringValue(item, config, definition.Field); ok && !jobMonitoringEmptyValue(value) {
		return value, true
	}
	for _, fallback := range definition.FallbackFields {
		if value, ok := jobMonitoringValue(item, config, fallback); ok && !jobMonitoringEmptyValue(value) {
			return value, true
		}
	}
	if value, ok := jobMonitoringValue(item, config, definition.Key); ok {
		return value, true
	}
	return jobMonitoringValue(item, config, definition.Field)
}

func jobSortComparableFromValue(value any) jobSortComparable {
	if value == nil || jobMonitoringEmptyValue(value) {
		return jobSortComparable{}
	}
	if number, ok := jobSortNumberFromValue(value); ok {
		return jobSortComparable{number: number, numeric: true, exists: true}
	}
	text := strings.ToLower(strings.TrimSpace(valueToString(value)))
	if text == "" {
		return jobSortComparable{}
	}
	return jobSortComparable{text: text, exists: true}
}

func jobSortNumberFromValue(value any) (float64, bool) {
	item := JobMonitoringItem{Values: models.JSONB{"sort": value}}
	return jobMonitoringNumericValue(item, jobMetricConfig{}, "sort")
}

func equalJobSortComparable(left jobSortComparable, right jobSortComparable) bool {
	if left.exists != right.exists || left.numeric != right.numeric {
		return false
	}
	if !left.exists {
		return true
	}
	if left.numeric {
		return left.number == right.number
	}
	return left.text == right.text
}

func lessJobSortComparable(left jobSortComparable, right jobSortComparable) bool {
	if left.exists != right.exists {
		return left.exists
	}
	if !left.exists {
		return false
	}
	if left.numeric && right.numeric {
		return left.number < right.number
	}
	if left.numeric != right.numeric {
		return left.numeric
	}
	return left.text < right.text
}

func jobNumericSortValue(item JobMonitoringItem, field string, config jobMetricConfig) float64 {
	if value, ok := jobNumericFieldValue(item, field, config); ok {
		return value
	}
	return -1
}

func jobNumericFieldValue(item JobMonitoringItem, field string, config jobMetricConfig) (float64, bool) {
	return jobMonitoringNumericValue(item, config, field)
}
