package jobs

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"ops-platform/backend/internal/config"
)

var scheduledTaskConfigMu sync.Mutex

const legacyJobArchiveCleanupConfigSHA256 = "c3536c61b5f1fdb4fb5d47c3fa92d8bc35c47817c5dc517d82eec37fd9fb52a4"

var legacyJobArchiveCleanupRetentionDefaults = map[string]any{
	"current_retention_seconds":            float64(604800),
	"event_retention_seconds":              float64(7776000),
	"history_retention_seconds":            float64(63072000),
	"hourly_rollup_retention_seconds":      float64(63072000),
	"unarchived_current_retention_seconds": float64(63072000),
}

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
		if entry.Name() == "job_archive_cleanup.json" {
			migrated, changed, err := reconcileLegacyJobArchiveCleanupConfig(data)
			if err != nil {
				return nil, fmt.Errorf("reconcile legacy job archive cleanup config: %w", err)
			}
			if changed {
				if err := replaceScheduledTaskConfigFile(filepath.Join(dir, entry.Name()), migrated); err != nil {
					log.Printf("persist legacy job archive cleanup config failed; applying migrated defaults in memory: %v", err)
				}
				data = migrated
			}
		}
		if entry.Name() == "job_history_backfill.json" {
			migrated, changed, err := reconcileLegacyJobHistoryBackfillCPUQueries(data)
			if err != nil {
				return nil, fmt.Errorf("reconcile legacy job history backfill CPU queries: %w", err)
			}
			if changed {
				if err := replaceScheduledTaskConfigFile(filepath.Join(dir, entry.Name()), migrated); err != nil {
					log.Printf("persist legacy job history backfill CPU query failed; applying migrated defaults in memory: %v", err)
				}
				data = migrated
			}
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

// reconcileLegacyJobArchiveCleanupConfig upgrades only the exact historical
// platform default. A changed hash is treated as a user/runtime override and
// is left byte-for-byte untouched.
func reconcileLegacyJobArchiveCleanupConfig(data []byte) ([]byte, bool, error) {
	var document map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&document); err != nil {
		return nil, false, err
	}
	canonical, err := json.Marshal(document)
	if err != nil {
		return nil, false, err
	}
	digest := sha256.Sum256(canonical)
	if hex.EncodeToString(digest[:]) != legacyJobArchiveCleanupConfigSHA256 {
		return data, false, nil
	}
	config, ok := document["config"].(map[string]any)
	if !ok {
		return data, false, nil
	}
	policy, ok := config["policy"].(map[string]any)
	if !ok {
		return data, false, nil
	}
	for key, value := range legacyJobArchiveCleanupRetentionDefaults {
		policy[key] = value
	}
	updated, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, false, err
	}
	return append(updated, '\n'), true, nil
}

func replaceScheduledTaskConfigFile(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".scheduled-task-config-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(info.Mode().Perm()); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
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
	dir, err := config.ResolveConfigDir("scheduled-tasks")
	if err != nil {
		return "", fmt.Errorf("resolve scheduled task config dir failed: %w", err)
	}
	return dir, nil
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
