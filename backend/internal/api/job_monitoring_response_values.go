package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/models"
)

func jobMonitoringRecords(items []JobMonitoringItem, config jobMetricConfig) []JobMonitoringRecord {
	records := make([]JobMonitoringRecord, 0, len(items))
	for _, item := range items {
		records = append(records, jobMonitoringRecord(item, config))
	}
	return records
}

func jobMonitoringRecord(item JobMonitoringItem, config jobMetricConfig) JobMonitoringRecord {
	syncJobGPUIdentityValues(&item)
	values := item.Values
	if len(values) == 0 {
		values = jobMonitoringItemValues(item, config)
	}
	values = withJobMonitoringRecordTypeValues(item, values)
	id := item.JobID
	if field := strings.TrimSpace(config.View.Record.IDField); field != "" {
		if value, ok := jobMonitoringValue(item, config, field); ok && value != nil {
			id = strings.TrimSpace(valueToString(value))
		}
	}
	labels := models.JSONB{}
	for _, label := range config.View.Record.Labels {
		key := strings.TrimSpace(label.Key)
		field := strings.TrimSpace(label.Field)
		if key == "" || field == "" {
			continue
		}
		if value, ok := jobMonitoringValue(item, config, field); ok && value != nil {
			labels[key] = value
		}
	}
	return JobMonitoringRecord{
		ID:         id,
		Labels:     labels,
		Values:     values,
		Status:     item.Health,
		ObservedAt: item.ObservedAt,
	}
}

func withJobMonitoringRecordTypeValues(item JobMonitoringItem, values models.JSONB) models.JSONB {
	if values == nil {
		values = models.JSONB{}
	}
	recordType := classifyJobArchiveRecord(jobArchiveRecordContext{
		JobID:          item.JobID,
		State:          item.State,
		SubmitTime:     item.SubmitTime,
		StartTime:      item.StartTime,
		ElapsedSeconds: item.ElapsedSeconds,
		Values:         values,
	})
	values["record_type"] = recordType.Type
	values["record_type_label"] = recordType.Label
	values["record_note"] = recordType.Note
	values["job.record_type"] = recordType.Type
	values["job.record_type_label"] = recordType.Label
	values["job.record_note"] = recordType.Note
	return values
}

func valueToString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []string:
		return strings.Join(typed, ",")
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			text := strings.TrimSpace(valueToString(item))
			if text != "" {
				items = append(items, text)
			}
		}
		return strings.Join(items, ",")
	default:
		return strings.TrimSpace(fmt.Sprint(value))
	}
}

func jobMonitoringSummaryValues(items []JobMonitoringItem, config jobMetricConfig) models.JSONB {
	values := models.JSONB{}
	for _, item := range config.SummaryConfigs {
		if !item.Enabled || strings.TrimSpace(item.Target) == "" {
			continue
		}
		value := evaluateJobSummaryValue(items, item, config)
		jsonValue := jobMonitoringSummaryJSONNumber(value, item)
		values[item.Target] = jsonValue
		if item.VariableKey != "" {
			values[item.VariableKey] = jsonValue
		}
		if item.Key != "" {
			values[item.Key] = jsonValue
		}
	}
	return values
}

func jobMonitoringSummaryJSONNumber(value float64, item JobMonitoringSummaryConfig) any {
	switch strings.ToLower(strings.TrimSpace(item.ValueType)) {
	case "integer", "int", "count":
		return int64(value)
	}
	switch strings.ToLower(strings.TrimSpace(item.Formatter)) {
	case "integer", "integer_positive_optional":
		return int64(value)
	}
	switch strings.ToLower(strings.TrimSpace(item.Op)) {
	case "count", "unique_count", "count_unique", "count_eq", "count_false", "count_missing", "count_where":
		return int64(value)
	default:
		return value
	}
}

func jobMonitoringTopResults(items []JobMonitoringItem, config jobMetricConfig) map[string][]JobMonitoringRecord {
	results := map[string][]JobMonitoringRecord{}
	for _, item := range config.TopConfigs {
		if !item.Enabled || strings.TrimSpace(item.Key) == "" {
			continue
		}
		limit := item.Limit
		if limit <= 0 {
			limit = 5
		}
		if item.PositiveOnly {
			results[item.Key] = jobMonitoringRecords(topPositiveJobs(items, item.SortBy, limit, config), config)
			continue
		}
		results[item.Key] = jobMonitoringRecords(topJobs(items, item.SortBy, limit, config), config)
	}
	return results
}
