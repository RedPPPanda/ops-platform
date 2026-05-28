package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

const platformVariableDefinitionSource = "config_file"

var platformVariableConfigMu sync.Mutex

type platformVariableConfigPackage struct {
	Items []PlatformVariableRequest `json:"items"`
}

func syncPlatformVariableConfigProjection() error {
	platformVariableConfigMu.Lock()
	defer platformVariableConfigMu.Unlock()
	return syncPlatformVariableConfigProjectionLocked()
}

func SyncPlatformVariableConfigProjection() error {
	return syncPlatformVariableConfigProjection()
}

func syncPlatformVariableConfigProjectionLocked() error {
	items, err := loadPlatformVariableConfigFiles()
	if err != nil {
		return err
	}
	desired := map[string]struct{}{}
	for _, item := range items {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			return fmt.Errorf("platform variable key is required")
		}
		if _, exists := desired[key]; exists {
			return fmt.Errorf("duplicate platform variable key: %s", key)
		}
		desired[key] = struct{}{}
		if err := upsertPlatformVariableConfigProjection(item); err != nil {
			return err
		}
	}

	var current []models.PlatformVariable
	if err := database.DB.Where("definition_source = ?", platformVariableDefinitionSource).Find(&current).Error; err != nil {
		return err
	}
	for _, item := range current {
		if _, ok := desired[item.DefinitionKey]; ok {
			continue
		}
		if err := database.DB.Transaction(func(tx *gorm.DB) error {
			var rules []models.AlertRule
			if err := tx.Where("variable_id = ?", item.ID).Find(&rules).Error; err != nil {
				return err
			}
			for _, rule := range rules {
				if err := tx.Where("alert_rule_id = ?", rule.ID).Delete(&models.AlertEvent{}).Error; err != nil {
					return err
				}
				if err := tx.Where("alert_rule_id = ?", rule.ID).Delete(&models.AlertRuleState{}).Error; err != nil {
					return err
				}
			}
			if err := tx.Where("variable_id = ?", item.ID).Delete(&models.AlertRuleState{}).Error; err != nil {
				return err
			}
			if err := tx.Where("variable_id = ?", item.ID).Delete(&models.AlertRule{}).Error; err != nil {
				return err
			}
			if err := tx.Where("variable_id = ?", item.ID).Delete(&models.PlatformVariableSample{}).Error; err != nil {
				return err
			}
			return tx.Delete(&item).Error
		}); err != nil {
			return err
		}
	}
	return nil
}

func loadPlatformVariableConfigFiles() ([]PlatformVariableRequest, error) {
	dir, err := platformVariableConfigDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []PlatformVariableRequest{}, nil
		}
		return nil, err
	}
	items := []PlatformVariableRequest{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		parsed, err := parsePlatformVariableConfigFile(data)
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

func parsePlatformVariableConfigFile(data []byte) ([]PlatformVariableRequest, error) {
	var single PlatformVariableRequest
	if err := json.Unmarshal(data, &single); err == nil && strings.TrimSpace(single.Key) != "" {
		return []PlatformVariableRequest{single}, nil
	}
	var items []PlatformVariableRequest
	if err := json.Unmarshal(data, &items); err == nil {
		return items, nil
	}
	var payload platformVariableConfigPackage
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func upsertPlatformVariableConfigProjection(req PlatformVariableRequest) error {
	var existing models.PlatformVariable
	err := database.DB.Where("definition_source = ? AND definition_key = ?", platformVariableDefinitionSource, strings.TrimSpace(req.Key)).First(&existing).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return err
	}
	if err == gorm.ErrRecordNotFound {
		err = database.DB.Where("key = ?", strings.TrimSpace(req.Key)).First(&existing).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
	}

	item, err := platformVariableFromRequest(req, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", req.Key, err)
	}
	item.DefinitionSource = platformVariableDefinitionSource
	item.DefinitionKey = item.Key
	if err == nil {
		item.ID = existing.ID
		item.CreatedAt = existing.CreatedAt
		return database.DB.Save(&item).Error
	}
	return database.DB.Create(&item).Error
}

func mutatePlatformVariableConfigPackage(mutator func([]PlatformVariableRequest) ([]PlatformVariableRequest, error)) ([]PlatformVariableRequest, error) {
	platformVariableConfigMu.Lock()
	defer platformVariableConfigMu.Unlock()

	items, err := loadPlatformVariableConfigFiles()
	if err != nil {
		return nil, err
	}
	next, err := mutator(items)
	if err != nil {
		return nil, err
	}
	if err := savePlatformVariableConfigPackage(next); err != nil {
		return nil, err
	}
	return next, syncPlatformVariableConfigProjectionLocked()
}

func savePlatformVariableConfigPackage(items []PlatformVariableRequest) error {
	dir, err := platformVariableConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Key < items[j].Key
	})
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(filepath.Join(dir, "variable-patches.json"), data, 0o644)
}

func platformVariableRequestFromModel(variable models.PlatformVariable) PlatformVariableRequest {
	editable := variable.Editable
	return PlatformVariableRequest{
		Key:               variable.Key,
		Name:              variable.Name,
		SourceType:        variable.SourceType,
		ValueType:         variable.ValueType,
		ScopeType:         variable.ScopeType,
		DataSourceKey:     dataSourceKeyByID(variable.DataSourceID),
		MetricTemplateKey: metricTemplateKeyByPointer(variable.MetricTemplateID),
		Unit:              variable.Unit,
		ManagedBy:         variable.ManagedBy,
		Category:          variable.Category,
		Visibility:        variable.Visibility,
		Editable:          &editable,
		LockFields:        ensureJSONB(variable.LockFields),
		Dimensions:        ensureJSONB(variable.Dimensions),
		Config:            ensureJSONB(variable.Config),
		RefreshSeconds:    variable.RefreshSeconds,
		RetentionSeconds:  variable.RetentionSeconds,
		Priority:          variable.Priority,
		Enabled:           variable.Enabled,
		Description:       variable.Description,
	}
}

func platformVariableConfigDir() (string, error) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("resolve platform variable config dir failed")
	}
	dir := filepath.Dir(currentFile)
	for i := 0; i < 4; i++ {
		candidate := filepath.Join(dir, "configs", "platform-variables")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
		dir = filepath.Dir(dir)
	}
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(currentFile)))), "configs", "platform-variables"), nil
}
