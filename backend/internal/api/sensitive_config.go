package api

import (
	"strings"

	"ops-platform/backend/internal/models"
)

var sensitiveConfigKeys = map[string]struct{}{
	"authorization": {},
	"auth":          {},
	"api_key":       {},
	"apikey":        {},
	"bearer":        {},
	"client_secret": {},
	"credential":    {},
	"headers":       {},
	"password":      {},
	"secret":        {},
	"token":         {},
	"webhook":       {},
	"webhook_url":   {},
}

func maskSensitiveConfig(config models.JSONB) models.JSONB {
	return maskSensitiveMap(ensureJSONB(config))
}

func maskSensitiveMap(config map[string]any) models.JSONB {
	next := models.JSONB{}
	for key, value := range config {
		if isSensitiveConfigKey(key) && strings.TrimSpace(valueString(value)) != "" {
			next[key] = "******"
			continue
		}
		next[key] = maskSensitiveValue(value)
	}
	return next
}

func maskSensitiveValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return maskSensitiveMap(typed)
	case models.JSONB:
		return maskSensitiveMap(typed)
	case []any:
		values := make([]any, 0, len(typed))
		for _, item := range typed {
			values = append(values, maskSensitiveValue(item))
		}
		return values
	default:
		return value
	}
}

func isSensitiveConfigKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	if normalized == "" {
		return false
	}
	if _, ok := sensitiveConfigKeys[normalized]; ok {
		return true
	}
	return strings.Contains(normalized, "password") ||
		strings.Contains(normalized, "secret") ||
		strings.Contains(normalized, "token") ||
		strings.Contains(normalized, "credential")
}
