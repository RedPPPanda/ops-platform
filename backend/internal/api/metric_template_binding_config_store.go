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

const metricTemplateBindingDefinitionSource = "config_file"

var metricTemplateBindingConfigMu sync.Mutex
var metricTemplateBindingConfigLastSyncedAt time.Time

type metricTemplateBindingConfigItem struct {
	Key          string       `json:"key"`
	TemplateKey  string       `json:"template_key"`
	TargetType   string       `json:"target_type"`
	ClusterCode  string       `json:"cluster_code,omitempty"`
	NodeHostname string       `json:"node_hostname,omitempty"`
	Role         string       `json:"role"`
	Selector     models.JSONB `json:"selector"`
	Priority     int          `json:"priority"`
	Enabled      bool         `json:"enabled"`
}

type metricTemplateBindingConfigPackage struct {
	Items []metricTemplateBindingConfigItem `json:"items"`
}

func syncMetricTemplateBindingConfigProjection() error {
	if err := syncMetricTemplateConfigProjection(); err != nil {
		return err
	}
	return syncMetricTemplateBindingConfigProjectionWithForce(false)
}

func forceSyncMetricTemplateBindingConfigProjection() error {
	if err := forceSyncMetricTemplateConfigProjection(); err != nil {
		return err
	}
	return syncMetricTemplateBindingConfigProjectionWithForce(true)
}

func syncMetricTemplateBindingConfigProjectionWithForce(force bool) error {
	metricTemplateBindingConfigMu.Lock()
	defer metricTemplateBindingConfigMu.Unlock()
	if !force && time.Since(metricTemplateBindingConfigLastSyncedAt) < configProjectionSyncInterval {
		return nil
	}
	err := syncMetricTemplateBindingConfigProjectionLocked()
	recordConfigProjectionSync("metric_template_bindings", err)
	return err
}

func syncMetricTemplateBindingConfigProjectionLocked() error {
	items, err := loadMetricTemplateBindingConfigFiles()
	if err != nil {
		return err
	}
	desired := map[string]struct{}{}
	for _, item := range items {
		if strings.TrimSpace(item.Key) == "" {
			return fmt.Errorf("metric template binding key is required")
		}
		if _, exists := desired[item.Key]; exists {
			return fmt.Errorf("duplicate metric template binding key: %s", item.Key)
		}
		desired[item.Key] = struct{}{}
		if err := upsertMetricTemplateBindingConfigProjection(item); err != nil {
			return err
		}
	}

	var current []models.MetricTemplateBinding
	if err := database.DB.Where("definition_source = ?", metricTemplateBindingDefinitionSource).Find(&current).Error; err != nil {
		return err
	}
	for _, item := range current {
		if _, ok := desired[item.DefinitionKey]; ok {
			continue
		}
		if err := database.DB.Delete(&item).Error; err != nil {
			return err
		}
	}
	metricTemplateBindingConfigLastSyncedAt = time.Now()
	return nil
}

func loadMetricTemplateBindingConfigFiles() ([]metricTemplateBindingConfigItem, error) {
	dir, err := metricTemplateBindingConfigDir()
	if err != nil {
		return nil, err
	}
	return loadConfigItemsFromDir(dir, parseMetricTemplateBindingConfigFile, func(item metricTemplateBindingConfigItem) string {
		return item.Key
	}, func(item metricTemplateBindingConfigItem, defaultKey string) metricTemplateBindingConfigItem {
		item.Key = defaultString(strings.TrimSpace(item.Key), defaultKey)
		return item
	})
}

func parseMetricTemplateBindingConfigFile(data []byte) ([]metricTemplateBindingConfigItem, error) {
	var single metricTemplateBindingConfigItem
	if err := json.Unmarshal(data, &single); err == nil && strings.TrimSpace(single.Key) != "" {
		return []metricTemplateBindingConfigItem{single}, nil
	}
	var items []metricTemplateBindingConfigItem
	if err := json.Unmarshal(data, &items); err == nil {
		return items, nil
	}
	var payload metricTemplateBindingConfigPackage
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func upsertMetricTemplateBindingConfigProjection(item metricTemplateBindingConfigItem) error {
	binding, err := metricTemplateBindingFromRequest(MetricTemplateBindingRequest{
		TemplateKey:  item.TemplateKey,
		TargetType:   item.TargetType,
		ClusterCode:  item.ClusterCode,
		NodeHostname: item.NodeHostname,
		Role:         item.Role,
		Selector:     item.Selector,
		Priority:     item.Priority,
		Enabled:      item.Enabled,
	})
	if err != nil {
		return fmt.Errorf("%s: %w", item.Key, err)
	}
	binding.DefinitionSource = metricTemplateBindingDefinitionSource
	binding.DefinitionKey = item.Key

	var existing models.MetricTemplateBinding
	err = database.DB.Where("definition_source = ? AND definition_key = ?", metricTemplateBindingDefinitionSource, item.Key).First(&existing).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return err
	}
	if err == nil {
		binding.ID = existing.ID
		binding.CreatedAt = existing.CreatedAt
		return database.DB.Save(&binding).Error
	}
	return database.DB.Create(&binding).Error
}

func writeMetricTemplateBindingConfigFile(binding models.MetricTemplateBinding) error {
	return writeMetricTemplateBindingConfigFileWithTemplateKey(binding, "")
}

func writeMetricTemplateBindingConfigFileWithTemplateKey(binding models.MetricTemplateBinding, templateKey string) error {
	metricTemplateBindingConfigMu.Lock()
	defer metricTemplateBindingConfigMu.Unlock()

	if templateKey == "" && binding.Template.DefinitionKey != "" {
		templateKey = binding.Template.DefinitionKey
	}
	if templateKey == "" {
		templateKey = metricTemplateKeyByID(binding.TemplateID)
	}

	item := metricTemplateBindingConfigItem{
		Key:          binding.DefinitionKey,
		TemplateKey:  templateKey,
		TargetType:   binding.TargetType,
		ClusterCode:  clusterCodeByID(binding.ClusterID),
		NodeHostname: nodeHostnameByID(binding.NodeID),
		Role:         binding.Role,
		Selector:     ensureJSONB(binding.Selector),
		Priority:     binding.Priority,
		Enabled:      binding.Enabled,
	}
	if item.Key == "" {
		item.Key = metricTemplateBindingConfigKey(binding)
	}
	return saveMetricTemplateBindingConfigItem(item)
}

func deleteMetricTemplateBindingConfigFile(key string) error {
	metricTemplateBindingConfigMu.Lock()
	defer metricTemplateBindingConfigMu.Unlock()

	dir, err := metricTemplateBindingConfigDir()
	if err != nil {
		return err
	}
	return removeConfigFile(dir, metricTemplateBindingConfigFileName(key), "invalid metric template binding key")
}

func saveMetricTemplateBindingConfigItem(item metricTemplateBindingConfigItem) error {
	dir, err := metricTemplateBindingConfigDir()
	if err != nil {
		return err
	}
	return writeConfigJSONFile(dir, metricTemplateBindingConfigFileName(item.Key), item)
}

func metricTemplateBindingConfigDir() (string, error) {
	dir, err := config.ResolveConfigDir("metric-template-bindings")
	if err != nil {
		return "", fmt.Errorf("resolve metric template binding config dir failed: %w", err)
	}
	return dir, nil
}

func metricTemplateBindingConfigKey(binding models.MetricTemplateBinding) string {
	templateKey := metricTemplateKeyByID(binding.TemplateID)
	if templateKey == "" {
		templateKey = fmt.Sprintf("template-%d", binding.TemplateID)
	}
	key := fmt.Sprintf("%s-%s", templateKey, binding.TargetType)
	if binding.ClusterID != nil {
		clusterCode := clusterCodeByID(binding.ClusterID)
		if clusterCode == "" {
			clusterCode = fmt.Sprintf("%d", *binding.ClusterID)
		}
		key = fmt.Sprintf("%s-cluster-%s", key, clusterCode)
	}
	if binding.NodeID != nil {
		hostname := nodeHostnameByID(binding.NodeID)
		if hostname == "" {
			hostname = fmt.Sprintf("%d", *binding.NodeID)
		}
		key = fmt.Sprintf("%s-node-%s", key, hostname)
	}
	if binding.Role != "" {
		key = fmt.Sprintf("%s-%s", key, binding.Role)
	}
	if binding.ID > 0 {
		key = fmt.Sprintf("%s-%d", key, binding.ID)
	}
	return key
}

func metricTemplateBindingConfigFileName(key string) string {
	return configFileNameForKey(key)
}
