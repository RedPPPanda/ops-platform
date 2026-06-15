package api

import (
	"strings"

	"ops-platform/backend/internal/models"
)

func metricLabelName(config models.JSONB, semantic string, fallback string) string {
	if labelMapping, ok := configMap(config, "label_mapping"); ok {
		if value, ok := labelMapping[semantic].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}

	return configString(config, semantic+"_label", fallback)
}

func mergeMetricLabelAliasVariables(variables map[string]string, config models.JSONB, hostname string, instance string) {
	mapping := metricLabelMapping(config)
	for semantic, labelName := range mapping {
		switch semantic {
		case "node", "hostname":
			if labelName != "" {
				variables[labelName] = hostname
			}
		case "instance":
			if labelName != "" {
				variables[labelName] = instance
			}
		}
	}
}

func metricLabelMapping(config models.JSONB) map[string]string {
	result := map[string]string{
		"cluster":  metricLabelName(config, "cluster", "cluster"),
		"instance": metricLabelName(config, "instance", "instance"),
		"role":     metricLabelName(config, "role", "role"),
		"job":      metricLabelName(config, "job", "job"),
	}
	for key, value := range configStringMap(configObjectFromJSONB(config, "label_mapping")) {
		result[key] = value
	}
	return result
}
