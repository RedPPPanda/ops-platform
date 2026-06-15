package jobs

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/models"
)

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

func configBool(config models.JSONB, key string, fallback bool) bool {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(typed, "true") || typed == "1"
	default:
		return fallback
	}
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
		var parsed int
		if _, err := fmt.Sscanf(typed, "%d", &parsed); err == nil {
			return parsed
		}
		return fallback
	default:
		return fallback
	}
}

func configUintSet(config models.JSONB, key string) map[uint]struct{} {
	result := map[uint]struct{}{}
	if config == nil {
		return result
	}
	value, ok := config[key]
	if !ok || value == nil {
		return result
	}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if id, ok := numberToUint(item); ok && id > 0 {
				result[id] = struct{}{}
			}
		}
	case []uint:
		for _, id := range typed {
			if id > 0 {
				result[id] = struct{}{}
			}
		}
	}
	return result
}

func configStringSet(config models.JSONB, key string) map[string]struct{} {
	result := map[string]struct{}{}
	raw, ok := config[key]
	if !ok || raw == nil {
		return result
	}
	values, ok := raw.([]any)
	if !ok {
		return result
	}
	for _, item := range values {
		value := strings.TrimSpace(fmt.Sprint(item))
		if value != "" {
			result[value] = struct{}{}
		}
	}
	return result
}

func numberToUint(value any) (uint, bool) {
	switch typed := value.(type) {
	case uint:
		return typed, true
	case int:
		return uint(typed), typed > 0
	case int64:
		return uint(typed), typed > 0
	case float64:
		return uint(typed), typed > 0
	default:
		return 0, false
	}
}

func mapKeys(values map[uint]struct{}) []uint {
	result := make([]uint, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	return result
}

func mapStringKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}
