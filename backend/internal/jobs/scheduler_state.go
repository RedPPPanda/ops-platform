package jobs

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func scheduledTaskViewByID(id string) (ScheduledTaskView, bool, error) {
	items, err := loadScheduledTaskViews()
	if err != nil {
		return ScheduledTaskView{}, false, err
	}
	for _, item := range items {
		if fmt.Sprint(item.ID) == strings.TrimSpace(id) {
			return item, true, nil
		}
	}
	return ScheduledTaskView{}, false, nil
}

func syncScheduledTaskStateFromFile() error {
	items, err := loadScheduledTaskPackageFile()
	if err != nil {
		return err
	}
	return syncScheduledTaskStateFromPackage(items)
}

func loadScheduledTaskViews() ([]ScheduledTaskView, error) {
	items, err := loadScheduledTaskPackageFile()
	if err != nil {
		return nil, err
	}
	items = supportedScheduledTaskItems(items)
	if err := syncScheduledTaskStateFromPackage(items); err != nil {
		return nil, err
	}
	var states []models.ScheduledTaskState
	if err := database.DB.Order("id ASC").Find(&states).Error; err != nil {
		return nil, err
	}
	stateByKey := make(map[string]models.ScheduledTaskState, len(states))
	for _, item := range states {
		stateByKey[item.Key] = item
	}
	views := make([]ScheduledTaskView, 0, len(items))
	for _, item := range items {
		task, err := taskFromRequest(item, nil)
		if err != nil {
			return nil, err
		}
		applyScheduledTaskState(&task, stateByKey[item.Key])
		hydrateTaskDependencies(&task)
		views = append(views, task)
	}
	return views, nil
}

func syncScheduledTaskStateFromPackage(items []TaskUpdateRequest) error {
	items = supportedScheduledTaskItems(items)
	var states []models.ScheduledTaskState
	if err := database.DB.Order("id ASC").Find(&states).Error; err != nil {
		return err
	}
	stateByKey := make(map[string]models.ScheduledTaskState, len(states))
	for _, item := range states {
		stateByKey[item.Key] = item
	}
	desiredKeys := map[string]struct{}{}

	for _, item := range items {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			return fmt.Errorf("task key is required")
		}
		if _, err := taskFromRequest(item, nil); err != nil {
			return err
		}
		desiredKeys[key] = struct{}{}
		if _, ok := stateByKey[key]; !ok {
			state := models.ScheduledTaskState{
				Key:    key,
				Status: "idle",
			}
			if err := database.DB.Create(&state).Error; err != nil {
				return err
			}
		}
	}

	for _, state := range states {
		if _, ok := desiredKeys[state.Key]; ok {
			continue
		}
		if err := database.DB.Delete(&state).Error; err != nil {
			return err
		}
	}
	return nil
}

// supportedScheduledTaskItems keeps legacy or edition-specific definitions
// from making the public scheduler projection fail as a whole. Supported
// tasks continue through normal validation and state synchronization.
func supportedScheduledTaskItems(items []TaskUpdateRequest) []TaskUpdateRequest {
	filtered := make([]TaskUpdateRequest, 0, len(items))
	for _, item := range items {
		if supportedTaskType(item.Type) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func applyScheduledTaskState(task *ScheduledTaskView, state models.ScheduledTaskState) {
	task.ID = state.ID
	task.Status = state.Status
	if task.Status == "" {
		task.Status = "idle"
	}
	task.LastStartedAt = state.LastStartedAt
	task.LastFinishedAt = state.LastFinishedAt
	task.LastDurationMS = state.LastDurationMS
	task.LastMessage = state.LastMessage
	task.LastError = state.LastError
	task.LastDetails = state.LastDetails
	task.RunCount = state.RunCount
	task.FailCount = state.FailCount
	task.CreatedAt = state.CreatedAt
	task.UpdatedAt = state.UpdatedAt
}
