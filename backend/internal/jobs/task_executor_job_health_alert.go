package jobs

import (
	"context"
	"strings"

	"ops-platform/backend/internal/models"
)

func evaluateJobHealthAlerts(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	if strings.TrimSpace(taskSectionString(config, "extension_key", "")) == "" {
		config = cloneTaskConfig(config)
		config["extension_key"] = "job-health-alert"
	}
	return evaluateConfiguredExtension(ctx, config)
}

func cloneTaskConfig(config models.JSONB) models.JSONB {
	result := models.JSONB{}
	for key, value := range config {
		result[key] = value
	}
	return result
}
