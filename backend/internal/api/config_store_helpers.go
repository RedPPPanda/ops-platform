package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const configProjectionSyncInterval = 30 * time.Second

func loadConfigItemsFromDir[T any](dir string, parse func([]byte) ([]T, error), key func(T) string, applyDefaultKey func(T, string) T) ([]T, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []T{}, nil
		}
		return nil, err
	}
	items := []T{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		parsed, err := parse(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		defaultKey := strings.TrimSuffix(entry.Name(), ".json")
		for _, item := range parsed {
			if applyDefaultKey != nil {
				item = applyDefaultKey(item, defaultKey)
			}
			items = append(items, item)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return key(items[i]) < key(items[j])
	})
	return items, nil
}

func writeConfigJSONFile(dir string, filename string, value any) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(filepath.Join(dir, filename), data, 0o644)
}

func removeConfigFile(dir string, filename string, invalidMessage string) error {
	if filename == "" {
		return fmt.Errorf("%s", invalidMessage)
	}
	err := os.Remove(filepath.Join(dir, filename))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func configKeyFromName(name string, id uint, fallbackPrefix string) string {
	key := strings.ToLower(strings.TrimSpace(name))
	replacer := strings.NewReplacer(" ", "-", "_", "-", "/", "-", "\\", "-", ":", "-", ".", "-")
	key = replacer.Replace(key)
	key = strings.Trim(key, "-")
	if key == "" {
		key = fmt.Sprintf("%s-%d", fallbackPrefix, id)
	}
	return key
}

func configFileNameForKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	key = strings.ReplaceAll(key, string(filepath.Separator), "-")
	return key + ".json"
}

func resolveConfigEnvString(value string) string {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "${") || !strings.HasSuffix(value, "}") {
		return value
	}
	expression := strings.TrimSuffix(strings.TrimPrefix(value, "${"), "}")
	parts := strings.SplitN(expression, ":", 2)
	envKey := strings.TrimSpace(parts[0])
	if envKey == "" {
		return value
	}
	if envValue := os.Getenv(envKey); envValue != "" {
		return envValue
	}
	if len(parts) == 2 {
		return parts[1]
	}
	return ""
}
