package api

import (
	"fmt"
	"strconv"
	"strings"

	"ops-platform/backend/internal/models"
)

func configObjectFromJSONB(config models.JSONB, key string) models.JSONB {
	value, ok := config[key]
	if !ok || value == nil {
		return models.JSONB{}
	}
	switch typed := value.(type) {
	case map[string]any:
		return models.JSONB(typed)
	case models.JSONB:
		return typed
	default:
		return models.JSONB{}
	}
}

func configStringMap(config models.JSONB) map[string]string {
	result := map[string]string{}
	for key, value := range config {
		if text, ok := value.(string); ok && strings.TrimSpace(key) != "" && strings.TrimSpace(text) != "" {
			result[strings.TrimSpace(key)] = strings.TrimSpace(text)
		}
	}
	return result
}

func mergeMetricVariables(variables map[string]string, values models.JSONB) {
	for key, value := range ensureJSONB(values) {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				variables[key] = strings.TrimSpace(typed)
			}
		case float64:
			variables[key] = fmt.Sprintf("%g", typed)
		case int:
			variables[key] = fmt.Sprintf("%d", typed)
		case int64:
			variables[key] = fmt.Sprintf("%d", typed)
		case uint:
			variables[key] = fmt.Sprintf("%d", typed)
		case bool:
			variables[key] = fmt.Sprintf("%t", typed)
		}
	}
}

func statusQuery(config models.JSONB) string {
	if status, ok := configMap(config, "status"); ok {
		if value, ok := status["query"].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}

	return configString(config, "status_query", "up")
}

func mergeJSONB(base models.JSONB, extra models.JSONB) models.JSONB {
	merged := ensureJSONB(base)
	for key, value := range extra {
		merged[key] = value
	}
	return merged
}

func configString(config models.JSONB, key string, fallback string) string {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok {
		return fallback
	}
	typed, ok := value.(string)
	if !ok || strings.TrimSpace(typed) == "" {
		return fallback
	}
	return strings.TrimSpace(typed)
}

func configInt(config models.JSONB, key string, fallback int) int {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		parsed, err := strconv.Atoi(typed)
		if err != nil {
			return fallback
		}
		return parsed
	default:
		return fallback
	}
}

func nestedConfigInt(config models.JSONB, section string, key string, fallback int) int {
	value, ok := configMap(config, section)
	if !ok {
		return fallback
	}
	return configInt(value, key, fallback)
}

func configMap(config models.JSONB, key string) (models.JSONB, bool) {
	if config == nil {
		return nil, false
	}
	value, ok := config[key]
	if !ok || value == nil {
		return nil, false
	}

	switch typed := value.(type) {
	case models.JSONB:
		return typed, true
	case map[string]any:
		return models.JSONB(typed), true
	default:
		return nil, false
	}
}
