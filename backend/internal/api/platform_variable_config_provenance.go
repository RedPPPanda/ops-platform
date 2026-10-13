package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

type platformVariableConfigFileFormat int

const (
	platformVariableConfigArray platformVariableConfigFileFormat = iota
	platformVariableConfigSingle
	platformVariableConfigPackageFormat
)

type platformVariableConfigSource struct {
	Filename string
	Format   platformVariableConfigFileFormat
	Items    []PlatformVariableRequest
	Dirty    bool
}

// These copies can be materialized by the legacy whole-set writer (including
// the v1.1.12 sampling reconciliation). They are safe to remove only when the
// patch-file copy is semantically identical to the platform-owned definition.
var legacyMaterializedPlatformVariableFiles = map[string]string{
	"gpfs.pdisk.ok.alert":           "gpfs-pdisk-ok-alert.json",
	"login_node.governance_metrics": "login-node-governance.json",
	"slurm.node.abnormal.alert":     "slurm-node-abnormal-alert.json",
}

func loadPlatformVariableConfigSources() ([]platformVariableConfigSource, error) {
	dir, err := platformVariableConfigDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []platformVariableConfigSource{}, nil
		}
		return nil, err
	}
	sources := make([]platformVariableConfigSource, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		items, err := parsePlatformVariableConfigFile(data)
		if err != nil {
			return nil, fmt.Errorf("platform-variables/%s: %w", entry.Name(), err)
		}
		format, err := platformVariableConfigFormat(data)
		if err != nil {
			return nil, fmt.Errorf("platform-variables/%s: %w", entry.Name(), err)
		}
		sources = append(sources, platformVariableConfigSource{Filename: entry.Name(), Format: format, Items: items})
	}
	return sources, nil
}

func platformVariableConfigFormat(data []byte) (platformVariableConfigFileFormat, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return 0, fmt.Errorf("empty platform variable config")
	}
	if trimmed[0] == '[' {
		return platformVariableConfigArray, nil
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &object); err != nil {
		return 0, err
	}
	if _, isDefinition := object["key"]; isDefinition {
		return platformVariableConfigSingle, nil
	}
	if _, isPackage := object["items"]; isPackage {
		return platformVariableConfigPackageFormat, nil
	}
	return 0, fmt.Errorf("unsupported platform variable config shape")
}

func flattenPlatformVariableConfigSources(sources []platformVariableConfigSource) []PlatformVariableRequest {
	items := make([]PlatformVariableRequest, 0)
	for _, source := range sources {
		items = append(items, source.Items...)
	}
	return items
}

func validateUniquePlatformVariableConfigSources(sources []platformVariableConfigSource) error {
	type origin struct {
		file string
	}
	seen := make(map[string]origin)
	for _, source := range sources {
		for _, item := range source.Items {
			key := strings.TrimSpace(item.Key)
			if key == "" {
				return fmt.Errorf("platform variable key is required: file=%q", "platform-variables/"+source.Filename)
			}
			if previous, ok := seen[key]; ok {
				return fmt.Errorf("duplicate platform variable key: key=%q file1=%q file2=%q", key, "platform-variables/"+previous.file, "platform-variables/"+source.Filename)
			}
			seen[key] = origin{file: source.Filename}
		}
	}
	return nil
}

func preparePlatformVariableConfigSources(sources []platformVariableConfigSource) (
	[]platformVariableConfigSource,
	[]PlatformVariableRequest,
	bool,
	bool,
	bool,
	bool,
	error,
) {
	var changed bool
	sources, materializedDuplicatesRemoved := reconcileLegacyMaterializedPlatformVariableDuplicates(sources)
	changed = materializedDuplicatesRemoved
	if err := validateUniquePlatformVariableConfigSources(sources); err != nil {
		return sources, nil, changed, false, false, false, err
	}

	items := flattenPlatformVariableConfigSources(sources)
	before := clonePlatformVariableRequests(items)
	items, jobHealthReconciled := reconcileLegacyJobHealthConfig(items)
	items, cpuReconciled := reconcileLegacyJobMonitoringCPUQuery(items)
	items, pendingJobsReconciled := reconcileLegacySchedulerPendingJobsSampling(items)

	itemIndex := 0
	for sourceIndex := range sources {
		for localIndex := range sources[sourceIndex].Items {
			if !reflect.DeepEqual(before[itemIndex], items[itemIndex]) {
				sources[sourceIndex].Items[localIndex] = items[itemIndex]
				sources[sourceIndex].Dirty = true
				changed = true
			}
			itemIndex++
		}
	}
	return sources, items, changed, jobHealthReconciled, cpuReconciled, pendingJobsReconciled, nil
}

func reconcileLegacyMaterializedPlatformVariableDuplicates(sources []platformVariableConfigSource) ([]platformVariableConfigSource, bool) {
	changed := false
	for key, canonicalFilename := range legacyMaterializedPlatformVariableFiles {
		canonicalSource, canonicalIndex := -1, -1
		patchSource, patchIndex := -1, -1
		occurrences := 0
		for sourceIndex := range sources {
			for itemIndex := range sources[sourceIndex].Items {
				if strings.TrimSpace(sources[sourceIndex].Items[itemIndex].Key) != key {
					continue
				}
				occurrences++
				switch sources[sourceIndex].Filename {
				case canonicalFilename:
					canonicalSource, canonicalIndex = sourceIndex, itemIndex
				case "variable-patches.json":
					patchSource, patchIndex = sourceIndex, itemIndex
				}
			}
		}
		if occurrences != 2 || canonicalSource < 0 || patchSource < 0 || reflect.DeepEqual(sources[canonicalSource].Items[canonicalIndex], sources[patchSource].Items[patchIndex]) == false {
			continue
		}
		items := sources[patchSource].Items
		sources[patchSource].Items = append(items[:patchIndex], items[patchIndex+1:]...)
		sources[patchSource].Dirty = true
		changed = true
	}
	return sources, changed
}

func persistChangedPlatformVariableConfigSources(sources []platformVariableConfigSource) error {
	dir, err := platformVariableConfigDir()
	if err != nil {
		return err
	}
	for _, source := range sources {
		if !source.Dirty {
			continue
		}
		if source.Format == platformVariableConfigSingle && len(source.Items) == 0 {
			if err := removeConfigFile(dir, source.Filename, "invalid platform variable config filename"); err != nil {
				return err
			}
			continue
		}
		var value any
		switch source.Format {
		case platformVariableConfigArray:
			value = source.Items
		case platformVariableConfigSingle:
			if len(source.Items) != 1 {
				return fmt.Errorf("cannot persist single-definition platform variable file %s with %d entries", source.Filename, len(source.Items))
			}
			value = source.Items[0]
		case platformVariableConfigPackageFormat:
			value = platformVariableConfigPackage{Items: source.Items}
		default:
			return fmt.Errorf("unknown platform variable config format for %s", source.Filename)
		}
		if err := writeConfigJSONFile(dir, source.Filename, value); err != nil {
			return fmt.Errorf("write platform-variables/%s: %w", source.Filename, err)
		}
	}
	return nil
}

func applyPlatformVariableConfigMutation(sources []platformVariableConfigSource, next []PlatformVariableRequest) ([]platformVariableConfigSource, error) {
	if err := validateUniquePlatformVariableConfigSources(sources); err != nil {
		return sources, err
	}
	nextByKey := make(map[string]PlatformVariableRequest, len(next))
	for _, item := range next {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			return sources, fmt.Errorf("platform variable key is required")
		}
		if _, exists := nextByKey[key]; exists {
			return sources, fmt.Errorf("duplicate platform variable key in mutation: key=%q", key)
		}
		nextByKey[key] = item
	}
	for sourceIndex := range sources {
		kept := make([]PlatformVariableRequest, 0, len(sources[sourceIndex].Items))
		for _, existing := range sources[sourceIndex].Items {
			key := strings.TrimSpace(existing.Key)
			updated, exists := nextByKey[key]
			if !exists {
				sources[sourceIndex].Dirty = true
				continue
			}
			kept = append(kept, updated)
			if !reflect.DeepEqual(existing, updated) {
				sources[sourceIndex].Dirty = true
			}
			delete(nextByKey, key)
		}
		sources[sourceIndex].Items = kept
	}
	if len(nextByKey) > 0 {
		patchIndex := -1
		for index := range sources {
			if sources[index].Filename == "variable-patches.json" {
				patchIndex = index
				break
			}
		}
		if patchIndex < 0 {
			sources = append(sources, platformVariableConfigSource{
				Filename: "variable-patches.json",
				Format:   platformVariableConfigArray,
				Dirty:    true,
			})
			patchIndex = len(sources) - 1
		}
		for _, item := range next {
			key := strings.TrimSpace(item.Key)
			if _, isNew := nextByKey[key]; !isNew {
				continue
			}
			sources[patchIndex].Items = append(sources[patchIndex].Items, item)
			delete(nextByKey, key)
		}
		sources[patchIndex].Dirty = true
	}
	return sources, nil
}

func clonePlatformVariableRequests(items []PlatformVariableRequest) []PlatformVariableRequest {
	cloned := make([]PlatformVariableRequest, len(items))
	for index, item := range items {
		data, err := json.Marshal(item)
		if err != nil {
			cloned[index] = item
			continue
		}
		if err := json.Unmarshal(data, &cloned[index]); err != nil {
			cloned[index] = item
		}
	}
	return cloned
}
