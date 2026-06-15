package jobs

import (
	"fmt"
	"strings"
)

func taskFromRequest(req TaskUpdateRequest, existing *ScheduledTaskView) (ScheduledTaskView, error) {
	task := ScheduledTaskView{
		Status: "idle",
	}
	if existing != nil {
		task = *existing
	}

	key := strings.TrimSpace(req.Key)
	if key == "" && existing != nil {
		key = existing.Key
	}
	if key == "" {
		return ScheduledTaskView{}, fmt.Errorf("task key is required")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" && existing != nil {
		name = existing.Name
	}
	if name == "" {
		return ScheduledTaskView{}, fmt.Errorf("task name is required")
	}
	taskType := strings.TrimSpace(req.Type)
	if taskType == "" && existing != nil {
		taskType = existing.Type
	}
	if !supportedTaskType(taskType) {
		return ScheduledTaskView{}, fmt.Errorf("unsupported task type")
	}
	interval := req.IntervalSeconds
	if interval < 30 {
		interval = 30
	}
	config, err := normalizeTaskConfig(taskType, req.Config)
	if err != nil {
		return ScheduledTaskView{}, err
	}

	task.Key = key
	task.Name = name
	task.Type = taskType
	task.Enabled = req.Enabled
	task.IntervalSeconds = interval
	task.Config = config
	if task.Status == "" || task.Status == "running" {
		task.Status = "idle"
	}
	return task, nil
}

func taskPackageItem(task ScheduledTaskView) TaskUpdateRequest {
	return TaskUpdateRequest{
		Key:             task.Key,
		Name:            task.Name,
		Type:            task.Type,
		Enabled:         task.Enabled,
		IntervalSeconds: task.IntervalSeconds,
		Config:          task.Config,
	}
}

func importScheduledTaskPackage(items []TaskUpdateRequest) (int, error) {
	normalized := make([]TaskUpdateRequest, 0, len(items))
	seen := map[string]struct{}{}
	for _, item := range items {
		task, err := taskFromRequest(item, nil)
		if err != nil {
			return len(normalized), fmt.Errorf("%s: %w", strings.TrimSpace(item.Key), err)
		}
		if _, exists := seen[task.Key]; exists {
			return len(normalized), fmt.Errorf("duplicate task key: %s", task.Key)
		}
		seen[task.Key] = struct{}{}
		normalized = append(normalized, taskPackageItem(task))
	}

	scheduledTaskConfigMu.Lock()
	defer scheduledTaskConfigMu.Unlock()

	if err := saveScheduledTaskPackageFile(normalized); err != nil {
		return len(normalized), err
	}
	if err := syncScheduledTaskStateFromPackage(normalized); err != nil {
		return len(normalized), err
	}
	return len(normalized), nil
}
