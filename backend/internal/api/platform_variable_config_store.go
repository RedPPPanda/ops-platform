package api

import (
	"encoding/json"
	"fmt"
	"log"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

const platformVariableDefinitionSource = "config_file"

var platformVariableConfigMu sync.Mutex
var platformVariableConfigLastSyncedAt time.Time

type platformVariableConfigPackage struct {
	Items []PlatformVariableRequest `json:"items"`
}

func syncPlatformVariableConfigProjection() error {
	return syncPlatformVariableConfigProjectionWithForce(false)
}

func forceSyncPlatformVariableConfigProjection() error {
	return syncPlatformVariableConfigProjectionWithForce(true)
}

func syncPlatformVariableConfigProjectionWithForce(force bool) error {
	platformVariableConfigMu.Lock()
	defer platformVariableConfigMu.Unlock()
	if !force && time.Since(platformVariableConfigLastSyncedAt) < configProjectionSyncInterval {
		return nil
	}
	err := syncPlatformVariableConfigProjectionLocked()
	recordConfigProjectionSync("platform_variables", err)
	return err
}

func SyncPlatformVariableConfigProjection() error {
	return syncPlatformVariableConfigProjection()
}

func syncPlatformVariableConfigProjectionLocked() error {
	items, err := loadPlatformVariableConfigFiles()
	if err != nil {
		return err
	}
	items, reconciled := reconcileLegacyJobHealthConfig(items)
	if reconciled {
		if err := savePlatformVariableConfigPackage(items); err != nil {
			return fmt.Errorf("persist legacy job health config reconciliation: %w", err)
		}
		log.Printf("legacy config reconciliation: variable=job.health history_enabled=true cache_only=false")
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
			if err := tx.Where("variable_id = ?", item.ID).Delete(&models.PlatformVariableLatestSample{}).Error; err != nil {
				return err
			}
			return tx.Delete(&item).Error
		}); err != nil {
			return err
		}
	}
	platformVariableConfigLastSyncedAt = time.Now()
	return nil
}

// reconcileLegacyJobHealthConfig fixes only the old sampling flags that make
// Job Health history unavailable. Other policy values, including a deliberate
// non-default sampling interval, are preserved.
func reconcileLegacyJobHealthConfig(items []PlatformVariableRequest) ([]PlatformVariableRequest, bool) {
	reconciled := false
	for index := range items {
		if strings.TrimSpace(items[index].Key) != "job.health" {
			continue
		}
		policy, ok := configMap(items[index].Config, "sample_policy")
		if !ok {
			continue
		}
		_, cacheOnlyConfigured := policy["cache_only"]
		_, historyEnabledConfigured := policy["history_enabled"]
		legacy := (cacheOnlyConfigured && configBool(policy, "cache_only", false)) ||
			(historyEnabledConfigured && !configBool(policy, "history_enabled", false))
		if !legacy {
			continue
		}

		policy["cache_only"] = false
		policy["history_enabled"] = true
		if configInt(policy, "history_interval_seconds", 0) <= 0 {
			policy["history_interval_seconds"] = 60
		}
		if items[index].Config == nil {
			items[index].Config = models.JSONB{}
		}
		items[index].Config["sample_policy"] = policy
		reconciled = true
	}
	return items, reconciled
}

func loadPlatformVariableConfigFiles() ([]PlatformVariableRequest, error) {
	dir, err := platformVariableConfigDir()
	if err != nil {
		return nil, err
	}
	return loadConfigItemsFromDir(dir, parsePlatformVariableConfigFile, func(item PlatformVariableRequest) string {
		return item.Key
	}, nil)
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
		if platformVariableConfigProjectionEqual(existing, item) {
			return nil
		}
		return database.DB.Save(&item).Error
	}
	return database.DB.Create(&item).Error
}

func platformVariableConfigProjectionEqual(existing models.PlatformVariable, next models.PlatformVariable) bool {
	return strings.TrimSpace(existing.DefinitionSource) == strings.TrimSpace(next.DefinitionSource) &&
		strings.TrimSpace(existing.DefinitionKey) == strings.TrimSpace(next.DefinitionKey) &&
		strings.TrimSpace(existing.Key) == strings.TrimSpace(next.Key) &&
		strings.TrimSpace(existing.Name) == strings.TrimSpace(next.Name) &&
		strings.TrimSpace(existing.SourceType) == strings.TrimSpace(next.SourceType) &&
		strings.TrimSpace(existing.ValueType) == strings.TrimSpace(next.ValueType) &&
		strings.TrimSpace(existing.ScopeType) == strings.TrimSpace(next.ScopeType) &&
		uintPointersEqual(existing.DataSourceID, next.DataSourceID) &&
		uintPointersEqual(existing.MetricTemplateID, next.MetricTemplateID) &&
		strings.TrimSpace(existing.Unit) == strings.TrimSpace(next.Unit) &&
		strings.TrimSpace(existing.ManagedBy) == strings.TrimSpace(next.ManagedBy) &&
		strings.TrimSpace(existing.Category) == strings.TrimSpace(next.Category) &&
		strings.TrimSpace(existing.Visibility) == strings.TrimSpace(next.Visibility) &&
		existing.Editable == next.Editable &&
		reflect.DeepEqual(ensureJSONB(existing.LockFields), ensureJSONB(next.LockFields)) &&
		reflect.DeepEqual(ensureJSONB(existing.Dimensions), ensureJSONB(next.Dimensions)) &&
		reflect.DeepEqual(ensureJSONB(existing.Config), ensureJSONB(next.Config)) &&
		existing.RefreshSeconds == next.RefreshSeconds &&
		existing.RetentionSeconds == next.RetentionSeconds &&
		existing.Priority == next.Priority &&
		existing.Enabled == next.Enabled &&
		strings.TrimSpace(existing.Description) == strings.TrimSpace(next.Description)
}

func uintPointersEqual(left *uint, right *uint) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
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
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Key < items[j].Key
	})
	return writeConfigJSONFile(dir, "variable-patches.json", items)
}

func platformVariableRequestFromModel(variable models.PlatformVariable) PlatformVariableRequest {
	editable := true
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
		Enabled:           &variable.Enabled,
		Description:       variable.Description,
	}
}

func platformVariableConfigDir() (string, error) {
	dir, err := config.ResolveConfigDir("platform-variables")
	if err != nil {
		return "", fmt.Errorf("resolve platform variable config dir failed: %w", err)
	}
	return dir, nil
}
