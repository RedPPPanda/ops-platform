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

const metricTemplateDefinitionSource = "config_file"

var metricTemplateConfigMu sync.Mutex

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
	metricTemplateConfigMu.Lock()
	defer metricTemplateConfigMu.Unlock()
	return syncMetricTemplateConfigProjectionLocked()
}

func syncMetricTemplateConfigProjectionLocked() error {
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
	return nil
}

func loadMetricTemplateConfigFiles() ([]metricTemplateConfigItem, error) {
	dir, err := metricTemplateConfigDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []metricTemplateConfigItem{}, nil
		}
		return nil, err
	}
	items := []metricTemplateConfigItem{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		parsed, err := parseMetricTemplateConfigFile(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		for _, item := range parsed {
			item.Key = defaultString(strings.TrimSpace(item.Key), strings.TrimSuffix(entry.Name(), ".json"))
			items = append(items, item)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].Key < items[j].Key
	})
	return items, nil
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
	filename := metricTemplateConfigFileName(key)
	if filename == "" {
		return fmt.Errorf("invalid metric template key")
	}
	err = os.Remove(filepath.Join(dir, filename))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func saveMetricTemplateConfigItem(item metricTemplateConfigItem) error {
	dir, err := metricTemplateConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(item, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(filepath.Join(dir, metricTemplateConfigFileName(item.Key)), data, 0o644)
}

func metricTemplateConfigDir() (string, error) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("resolve metric template config dir failed")
	}
	dir := filepath.Dir(currentFile)
	for i := 0; i < 4; i++ {
		candidate := filepath.Join(dir, "configs", "metric-templates")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
		dir = filepath.Dir(dir)
	}
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(currentFile)))), "configs", "metric-templates"), nil
}

func metricTemplateConfigKey(name string, id uint) string {
	key := strings.ToLower(strings.TrimSpace(name))
	replacer := strings.NewReplacer(" ", "-", "_", "-", "/", "-", "\\", "-", ":", "-", ".", "-")
	key = replacer.Replace(key)
	key = strings.Trim(key, "-")
	if key == "" {
		key = fmt.Sprintf("metric-template-%d", id)
	}
	return key
}

func metricTemplateConfigFileName(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	key = strings.ReplaceAll(key, string(filepath.Separator), "-")
	return key + ".json"
}
