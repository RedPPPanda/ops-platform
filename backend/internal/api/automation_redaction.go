package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/automation"
	"ops-platform/backend/internal/models"
)

func sanitizeAutomationRunDetail(source *automation.RunDetail) *automation.RunDetail {
	if source == nil {
		return nil
	}
	result := *source
	result.Run = sanitizeAutomationRun(source.Run)
	result.Steps = append([]models.AutomationWorkflowStepRun(nil), source.Steps...)
	for index := range result.Steps {
		result.Steps[index].Input = redactAutomationJSON(result.Steps[index].Input)
		result.Steps[index].Output = redactAutomationJSON(result.Steps[index].Output)
	}
	return &result
}

func sanitizeAutomationRun(source models.AutomationWorkflowRun) models.AutomationWorkflowRun {
	result := source
	result.Input = redactAutomationJSON(source.Input)
	result.Context = redactAutomationJSON(source.Context)
	result.Output = redactAutomationJSON(source.Output)
	return result
}

func redactAutomationJSON(source models.JSONB) models.JSONB {
	result := models.JSONB{}
	for key, value := range source {
		result[key] = redactAutomationValue(key, value)
	}
	return result
}

func redactAutomationValue(key string, value any) any {
	lowerKey := strings.ToLower(strings.TrimSpace(key))
	if strings.Contains(lowerKey, "password") || strings.Contains(lowerKey, "secret") || strings.Contains(lowerKey, "token") || strings.Contains(lowerKey, "authorization") {
		return "[REDACTED]"
	}
	if strings.Contains(lowerKey, "email") {
		return maskAutomationEmail(fmt.Sprint(value))
	}
	switch typed := value.(type) {
	case models.JSONB:
		return redactAutomationJSON(typed)
	case map[string]any:
		return redactAutomationJSON(models.JSONB(typed))
	case []any:
		items := make([]any, len(typed))
		for index, item := range typed {
			items[index] = redactAutomationValue("", item)
		}
		return items
	default:
		return value
	}
}

func maskAutomationEmail(value string) string {
	value = strings.TrimSpace(value)
	parts := strings.SplitN(value, "@", 2)
	if len(parts) != 2 || parts[0] == "" {
		return "[REDACTED]"
	}
	return string([]rune(parts[0])[:1]) + "***@" + parts[1]
}
