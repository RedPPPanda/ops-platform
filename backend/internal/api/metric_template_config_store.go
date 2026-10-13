package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

const metricTemplateDefinitionSource = "config_file"

var metricTemplateConfigMu sync.Mutex
var metricTemplateConfigLastSyncedAt time.Time

type metricTemplateConfigItem struct {
	ID          uint         `json:"id,omitempty"`
	Key         string       `json:"key"`
	Name        string       `json:"name"`
	Type        string       `json:"type"`
	Enabled     bool         `json:"enabled"`
	Config      models.JSONB `json:"config"`
	Description string       `json:"description"`
}

type metricTemplateConfigPackage struct {
	Items []metricTemplateConfigItem `json:"items"`
}

func syncMetricTemplateConfigProjection() error {
	return syncMetricTemplateConfigProjectionWithForce(false)
}

func forceSyncMetricTemplateConfigProjection() error {
	return syncMetricTemplateConfigProjectionWithForce(true)
}

func syncMetricTemplateConfigProjectionWithForce(force bool) error {
	metricTemplateConfigMu.Lock()
	defer metricTemplateConfigMu.Unlock()
	if !force && time.Since(metricTemplateConfigLastSyncedAt) < configProjectionSyncInterval {
		return nil
	}
	err := syncMetricTemplateConfigProjectionLocked()
	recordConfigProjectionSync("metric_templates", err)
	return err
}

func syncMetricTemplateConfigProjectionLocked() error {
	if _, err := reconcileDefaultMonitoringDescriptions(); err != nil {
		return err
	}
	if _, err := reconcileDefaultJobMonitoringCPUQuery(); err != nil {
		return err
	}
	if _, err := reconcileDefaultJobNodeAllocation(); err != nil {
		return err
	}
	items, err := loadMetricTemplateConfigFiles()
	if err != nil {
		return err
	}
	desired := map[string]struct{}{}
	for _, item := range items {
		if strings.TrimSpace(item.Key) == "" {
			return fmt.Errorf("metric template key is required")
		}
		if _, exists := desired[item.Key]; exists {
			return fmt.Errorf("duplicate metric template key: %s", item.Key)
		}
		desired[item.Key] = struct{}{}
		if err := upsertMetricTemplateConfigProjection(item); err != nil {
			return err
		}
	}

	var current []models.MetricTemplate
	if err := database.DB.Where("definition_source = ?", metricTemplateDefinitionSource).Find(&current).Error; err != nil {
		return err
	}
	for _, item := range current {
		if _, ok := desired[item.DefinitionKey]; ok {
			continue
		}
		if err := database.DB.Transaction(func(tx *gorm.DB) error {
			if err := tx.Where("template_id = ?", item.ID).Delete(&models.MetricTemplateBinding{}).Error; err != nil {
				return err
			}
			return tx.Delete(&item).Error
		}); err != nil {
			return err
		}
	}
	metricTemplateConfigLastSyncedAt = time.Now()
	return nil
}

func loadMetricTemplateConfigFiles() ([]metricTemplateConfigItem, error) {
	dir, err := metricTemplateConfigDir()
	if err != nil {
		return nil, err
	}
	return loadConfigItemsFromDir(dir, parseMetricTemplateConfigFile, func(item metricTemplateConfigItem) string {
		return item.Key
	}, func(item metricTemplateConfigItem, defaultKey string) metricTemplateConfigItem {
		item.Key = defaultString(strings.TrimSpace(item.Key), defaultKey)
		return item
	})
}

func parseMetricTemplateConfigFile(data []byte) ([]metricTemplateConfigItem, error) {
	var single metricTemplateConfigItem
	if err := json.Unmarshal(data, &single); err == nil && strings.TrimSpace(single.Name) != "" {
		return []metricTemplateConfigItem{single}, nil
	}
	var items []metricTemplateConfigItem
	if err := json.Unmarshal(data, &items); err == nil {
		return items, nil
	}
	var payload metricTemplateConfigPackage
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func upsertMetricTemplateConfigProjection(item metricTemplateConfigItem) error {
	template := metricTemplateFromRequest(MetricTemplateRequest{
		Name:        item.Name,
		Type:        item.Type,
		Enabled:     item.Enabled,
		Config:      item.Config,
		Description: item.Description,
	})
	if template.Type == "" {
		return fmt.Errorf("%s: template type is required", item.Key)
	}
	if err := validateMetricTemplateConfig(template); err != nil {
		return fmt.Errorf("%s: %w", item.Key, err)
	}
	template.ID = item.ID
	template.DefinitionSource = metricTemplateDefinitionSource
	template.DefinitionKey = item.Key

	return database.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.MetricTemplate
		err := tx.Where("definition_source = ? AND definition_key = ?", metricTemplateDefinitionSource, item.Key).First(&existing).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		if err == gorm.ErrRecordNotFound && item.ID > 0 {
			err = tx.Where("definition_source = ? AND id = ?", metricTemplateDefinitionSource, item.ID).First(&existing).Error
			if err != nil && err != gorm.ErrRecordNotFound {
				return err
			}
		}
		if err == nil {
			template.ID = existing.ID
			template.CreatedAt = existing.CreatedAt
			return tx.Save(&template).Error
		}
		return tx.Create(&template).Error
	})
}

func writeMetricTemplateConfigFile(template models.MetricTemplate) error {
	metricTemplateConfigMu.Lock()
	defer metricTemplateConfigMu.Unlock()

	item := metricTemplateConfigItem{
		ID:          template.ID,
		Key:         template.DefinitionKey,
		Name:        template.Name,
		Type:        template.Type,
		Enabled:     template.Enabled,
		Config:      ensureJSONB(template.Config),
		Description: template.Description,
	}
	if item.Key == "" {
		item.Key = metricTemplateConfigKey(template.Name, template.ID)
	}
	return saveMetricTemplateConfigItem(item)
}

func deleteMetricTemplateConfigFile(key string) error {
	metricTemplateConfigMu.Lock()
	defer metricTemplateConfigMu.Unlock()

	dir, err := metricTemplateConfigDir()
	if err != nil {
		return err
	}
	return removeConfigFile(dir, metricTemplateConfigFileName(key), "invalid metric template key")
}

func saveMetricTemplateConfigItem(item metricTemplateConfigItem) error {
	dir, err := metricTemplateConfigDir()
	if err != nil {
		return err
	}
	return writeConfigJSONFile(dir, metricTemplateConfigFileName(item.Key), item)
}

func metricTemplateConfigDir() (string, error) {
	dir, err := config.ResolveConfigDir("metric-templates")
	if err != nil {
		return "", fmt.Errorf("resolve metric template config dir failed: %w", err)
	}
	return dir, nil
}

func metricTemplateConfigKey(name string, id uint) string {
	return configKeyFromName(name, id, "metric-template")
}

func metricTemplateConfigFileName(key string) string {
	return configFileNameForKey(key)
}
