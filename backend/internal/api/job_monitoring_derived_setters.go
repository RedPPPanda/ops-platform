package api

import (
	"strings"

	"ops-platform/backend/internal/models"
)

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
