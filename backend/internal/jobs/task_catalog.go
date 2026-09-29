package jobs

import (
	"net/http"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type ScheduledTaskTypeMetadata struct {
	Type                   string                 `json:"type"`
	Label                  string                 `json:"label"`
	ExtensionKey           string                 `json:"extension_key"`
	ExtensionVersion       string                 `json:"extension_version"`
	Runtime                string                 `json:"runtime"`
	Provider               string                 `json:"provider"`
	Capabilities           []string               `json:"capabilities,omitempty"`
	DefaultIntervalSeconds int                    `json:"default_interval_seconds"`
	DefaultConfig          models.JSONB           `json:"default_config"`
	DefaultSource          string                 `json:"default_source"`
	Dependencies           []TaskDependencyStatus `json:"dependencies"`
}

func ListTaskTypes(c *gin.Context) {
	items := scheduledTaskTypeMetadataItems()
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func scheduledTaskTypeMetadataItems() []ScheduledTaskTypeMetadata {
	configDefaults := loadScheduledTaskTypeConfigDefaults()
	handlers := taskHandlerRegistry.List()
	items := make([]ScheduledTaskTypeMetadata, 0, len(handlers))
	for _, handler := range handlers {
		items = append(items, scheduledTaskTypeMetadata(handler, configDefaults))
	}
	return items
}

func scheduledTaskTypeMetadata(handler extensions.TaskHandler, configDefaults map[string]TaskUpdateRequest) ScheduledTaskTypeMetadata {
	manifest := handler.Manifest()
	var config models.JSONB
	source := "missing"
	interval := 0
	if item, ok := configDefaults[handler.Type()]; ok {
		config = item.Config
		if item.IntervalSeconds >= 30 {
			interval = item.IntervalSeconds
		}
		source = "config"
	}
	metadata := ScheduledTaskTypeMetadata{
		Type:                   handler.Type(),
		Label:                  manifest.Name,
		ExtensionKey:           manifest.Key,
		ExtensionVersion:       manifest.Version,
		Runtime:                manifest.Runtime,
		Provider:               manifest.Provider,
		Capabilities:           append([]string{}, manifest.Capabilities...),
		DefaultIntervalSeconds: interval,
		DefaultConfig:          config,
		DefaultSource:          source,
		Dependencies:           taskDependencyStatuses(handler.Type(), config),
	}
	return metadata
}

func supportedTaskType(taskType string) bool {
	_, ok := taskHandlerRegistry.Get(taskType)
	return ok
}

func loadScheduledTaskTypeConfigDefaults() map[string]TaskUpdateRequest {
	items, err := loadScheduledTaskPackageFile()
	if err != nil {
		return map[string]TaskUpdateRequest{}
	}
	result := make(map[string]TaskUpdateRequest, len(items))
	for _, item := range items {
		if !supportedTaskType(item.Type) {
			continue
		}
		if _, exists := result[item.Type]; exists {
			continue
		}
		result[item.Type] = item
		// The job-health task type remains registered as a compatibility alias
		// for callers that still submit the old type. Its shipped definition now
		// uses the generic extension_evaluation runtime, so expose the same
		// versioned config to the alias without creating a second scheduled task.
		if item.Type == TaskExtensionEvaluation && taskSectionString(item.Config, "extension_key", "") == "job-health-alert" {
			if _, exists := result[TaskJobHealthAlert]; !exists {
				result[TaskJobHealthAlert] = item
			}
		}
	}
	return result
}
