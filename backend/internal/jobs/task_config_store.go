package jobs

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

var scheduledTaskConfigMu sync.Mutex

func loadScheduledTaskPackageFile() ([]TaskUpdateRequest, error) {
	dir, err := scheduledTaskConfigDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []TaskUpdateRequest{}, nil
		}
		return nil, err
	}
	items := make([]TaskUpdateRequest, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		parsed, err := parseScheduledTaskPackage(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		items = append(items, parsed...)
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Key < items[j].Key
	})
	return items, nil
}

func saveScheduledTaskPackageFile(items []TaskUpdateRequest) error {
	dir, err := scheduledTaskConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	desired := map[string]struct{}{}
	for _, item := range items {
		filename := scheduledTaskConfigFileName(item.Key)
		if filename == "" {
			return fmt.Errorf("invalid task key: %s", item.Key)
		}
		desired[filename] = struct{}{}
		data, err := json.MarshalIndent(item, "", "  ")
		if err != nil {
			return err
		}
		data = append(data, '\n')
		if err := os.WriteFile(filepath.Join(dir, filename), data, 0o644); err != nil {
			return err
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		if _, ok := desired[entry.Name()]; ok {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func mutateScheduledTaskPackage(mutator func([]TaskUpdateRequest) ([]TaskUpdateRequest, error)) ([]TaskUpdateRequest, error) {
	scheduledTaskConfigMu.Lock()
	defer scheduledTaskConfigMu.Unlock()

	items, err := loadScheduledTaskPackageFile()
	if err != nil {
		return nil, err
	}
	next, err := mutator(items)
	if err != nil {
		return nil, err
	}
	if err := saveScheduledTaskPackageFile(next); err != nil {
		return nil, err
	}
	return next, nil
}

func scheduledTaskConfigDir() (string, error) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("resolve scheduled task config dir failed")
	}
	dir := filepath.Dir(currentFile)
	for i := 0; i < 4; i++ {
		candidate := filepath.Join(dir, "configs", "scheduled-tasks")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
		dir = filepath.Dir(dir)
	}
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(currentFile)))), "configs", "scheduled-tasks"), nil
}

func scheduledTaskConfigFileName(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	key = strings.ReplaceAll(key, string(filepath.Separator), "_")
	return key + ".json"
}

func parseScheduledTaskPackage(data []byte) ([]TaskUpdateRequest, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return []TaskUpdateRequest{}, nil
	}

	var single TaskUpdateRequest
	if err := json.Unmarshal(data, &single); err == nil && strings.TrimSpace(single.Key) != "" {
		return []TaskUpdateRequest{single}, nil
	}

	var items []TaskUpdateRequest
	if err := json.Unmarshal(data, &items); err != nil {
		var payload TaskConfigPackage
		if err := json.Unmarshal(data, &payload); err == nil && len(payload.Items) > 0 {
			return payload.Items, nil
		}
		return nil, err
	}
	return items, nil
}
