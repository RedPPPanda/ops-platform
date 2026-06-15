package api

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

func platformVariableSample(variable models.PlatformVariable, clusterID *uint, nodeID *uint, subjectType string, subjectKey string, labels models.JSONB, number *float64, text string, boolValue *bool, observedAt time.Time) PlatformVariablePreviewSample {
	sample := PlatformVariablePreviewSample{
		ClusterID:   clusterID,
		NodeID:      nodeID,
		SubjectType: defaultString(subjectType, variable.ScopeType),
		SubjectKey:  subjectKey,
		Labels:      labels,
		Status:      "normal",
		ObservedAt:  observedAt,
	}
	switch variable.ValueType {
	case "number":
		sample.ValueNumber = number
	case "bool":
		sample.ValueBool = boolValue
		if sample.ValueBool == nil && text != "" {
			value := text == "true" || text == "1" || strings.EqualFold(text, "yes")
			sample.ValueBool = &value
		}
	default:
		if text == "" && number != nil {
			text = strconv.FormatFloat(*number, 'f', -1, 64)
		}
		sample.ValueString = text
	}
	return sample
}

func jobRecordVariableValue(item JobMonitoringRecord, field string) (*float64, string, *bool, bool) {
	value, ok := item.Values[field]
	if !ok {
		value, ok = item.Labels[field]
	}
	if !ok && field == "job_id" {
		value = item.ID
		ok = true
	}
	if !ok && field == "health" {
		value = item.Status
		ok = true
	}
	if !ok {
		return nil, "", nil, false
	}
	return variableScalarValue(value)
}

func jobRecordLabels(item JobMonitoringRecord) models.JSONB {
	labels := models.JSONB{}
	for key, value := range item.Labels {
		labels[key] = value
	}
	for _, key := range []string{"gpu_indexes", "gpu_uuids"} {
		if value, ok := item.Values[key]; ok {
			labels[key] = value
		}
	}
	if _, ok := labels["job_id"]; !ok {
		labels["job_id"] = item.ID
	}
	return labels
}

func variableScalarValue(value any) (*float64, string, *bool, bool) {
	switch typed := value.(type) {
	case float64:
		return &typed, "", nil, true
	case float32:
		number := float64(typed)
		return &number, "", nil, true
	case int:
		number := float64(typed)
		return &number, "", nil, true
	case int64:
		number := float64(typed)
		return &number, "", nil, true
	case int32:
		number := float64(typed)
		return &number, "", nil, true
	case uint:
		number := float64(typed)
		return &number, "", nil, true
	case uint64:
		number := float64(typed)
		return &number, "", nil, true
	case uint32:
		number := float64(typed)
		return &number, "", nil, true
	case string:
		return nil, typed, nil, true
	case bool:
		return nil, "", &typed, true
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, fmt.Sprint(item))
		}
		return nil, strings.Join(parts, ", "), nil, true
	case []string:
		return nil, strings.Join(typed, ", "), nil, true
	case nil:
		return nil, "", nil, false
	default:
		return nil, fmt.Sprint(typed), nil, true
	}
}

func prometheusSampleTimestampOrNow(item PrometheusQueryResult) time.Time {
	if observedAt := prometheusSampleTimestamp(item); observedAt != nil {
		return *observedAt
	}
	return time.Now()
}

func sortedMetricLabels(labels map[string]string) []string {
	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, key+"="+labels[key])
	}
	return values
}

func defaultPlatformVariablePreviewColumns() []PlatformVariablePreviewColumn {
	return []PlatformVariablePreviewColumn{
		{Key: "subject_type", Title: "对象类型", Type: "string"},
		{Key: "subject_key", Title: "对象", Type: "string"},
		{Key: "value", Title: "值", Type: "mixed"},
		{Key: "labels", Title: "标签", Type: "json"},
		{Key: "observed_at", Title: "观测时间", Type: "time"},
	}
}
