package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/models"
)

func addScheduledTaskConfigReferences(index *platformVariableReferenceIndex, variable models.PlatformVariable) error {
	items, err := loadScheduledTaskReferenceConfigs()
	if err != nil {
		return err
	}
	for _, item := range items {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			name = strings.TrimSpace(item.Key)
		}
		index.addJSON(item.Config, variable.Key, PlatformVariableReference{
			SourceType:   "scheduled_task",
			SourceName:   name,
			RelationType: "task_config",
			Description:  "调度任务配置文件引用该变量。",
		})
	}
	return nil
}

func loadScheduledTaskReferenceConfigs() ([]scheduledTaskReferenceConfig, error) {
	dir, err := scheduledTaskReferenceConfigDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []scheduledTaskReferenceConfig{}, nil
		}
		return nil, err
	}
	items := []scheduledTaskReferenceConfig{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		parsed, err := parseScheduledTaskReferenceConfig(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		items = append(items, parsed...)
	}
	return items, nil
}

func scheduledTaskReferenceConfigDir() (string, error) {
	dir, err := config.ResolveConfigDir("scheduled-tasks")
	if err != nil {
		return "", fmt.Errorf("resolve scheduled task config dir failed: %w", err)
	}
	return dir, nil
}

func parseScheduledTaskReferenceConfig(data []byte) ([]scheduledTaskReferenceConfig, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return []scheduledTaskReferenceConfig{}, nil
	}
	var single scheduledTaskReferenceConfig
	if err := json.Unmarshal(data, &single); err == nil && strings.TrimSpace(single.Key) != "" {
		return []scheduledTaskReferenceConfig{single}, nil
	}
	var items []scheduledTaskReferenceConfig
	if err := json.Unmarshal(data, &items); err == nil {
		return items, nil
	}
	var payload scheduledTaskReferencePackage
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}
