package jobs

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

func hydrateTaskDependencies(task *ScheduledTaskView) {
	task.Dependencies = taskDependencyStatuses(task.Type, task.Config)
}

func taskDependencyStatuses(taskType string, configs ...models.JSONB) []TaskDependencyStatus {
	handler, ok := taskHandlerRegistry.Get(taskType)
	if !ok {
		return []TaskDependencyStatus{}
	}
	config := models.JSONB{}
	if len(configs) > 0 {
		config = configs[0]
	}
	keys := handler.Manifest().Dependencies
	if dependencyProvider, ok := handler.(extensions.DependencyProvider); ok {
		keys = dependencyProvider.DependencyKeys(config)
	}
	return taskDependencyStatusesForKeys(keys)
}

func taskDependencyStatusesForKeys(keys []string) []TaskDependencyStatus {
	moduleStatuses := api.ConfigModuleDependencyStatuses(keys)
	result := make([]TaskDependencyStatus, 0, len(moduleStatuses))
	for _, item := range moduleStatuses {
		result = append(result, TaskDependencyStatus{
			Key:       item.Key,
			Title:     item.Title,
			Status:    item.Status,
			Items:     item.Items,
			LastError: item.LastError,
			Blocking:  item.Blocking,
		})
	}
	return result
}

func validateTaskDependencies(task ScheduledTaskView) error {
	dependencies := task.Dependencies
	if dependencies == nil {
		dependencies = taskDependencyStatuses(task.Type, task.Config)
	}
	blocking := make([]string, 0)
	for _, dependency := range dependencies {
		if !dependency.Blocking {
			continue
		}
		message := dependency.Title
		if strings.TrimSpace(message) == "" {
			message = dependency.Key
		}
		if strings.TrimSpace(dependency.LastError) != "" {
			message = fmt.Sprintf("%s: %s", message, dependency.LastError)
		}
		blocking = append(blocking, message)
	}
	if len(blocking) > 0 {
		return fmt.Errorf("config module dependencies are not ready: %s", strings.Join(blocking, "; "))
	}
	return nil
}
