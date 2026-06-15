package jobs

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/api"
)

func hydrateTaskDependencies(task *ScheduledTaskView) {
	task.Dependencies = taskDependencyStatuses(task.Type)
}

func taskDependencyStatuses(taskType string) []TaskDependencyStatus {
	definition, ok := taskTypeDefinitionFor(taskType)
	if !ok {
		return []TaskDependencyStatus{}
	}
	return taskDependencyStatusesForKeys(definition.Dependencies)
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
		dependencies = taskDependencyStatuses(task.Type)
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
