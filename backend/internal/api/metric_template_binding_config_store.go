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

const metricTemplateBindingDefinitionSource = "config_file"

var metricTemplateBindingConfigMu sync.Mutex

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
	metricTemplateBindingConfigMu.Lock()
	defer metricTemplateBindingConfigMu.Unlock()
	return syncMetricTemplateBindingConfigProjectionLocked()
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
	return nil
}

func loadMetricTemplateBindingConfigFiles() ([]metricTemplateBindingConfigItem, error) {
	dir, err := metricTemplateBindingConfigDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []metricTemplateBindingConfigItem{}, nil
		}
		return nil, err
	}
	items := []metricTemplateBindingConfigItem{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		parsed, err := parseMetricTemplateBindingConfigFile(data)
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
	metricTemplateBindingConfigMu.Lock()
	defer metricTemplateBindingConfigMu.Unlock()

	item := metricTemplateBindingConfigItem{
		Key:          binding.DefinitionKey,
		TemplateKey:  metricTemplateKeyByID(binding.TemplateID),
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
	err = os.Remove(filepath.Join(dir, metricTemplateBindingConfigFileName(key)))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func saveMetricTemplateBindingConfigItem(item metricTemplateBindingConfigItem) error {
	dir, err := metricTemplateBindingConfigDir()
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
	return os.WriteFile(filepath.Join(dir, metricTemplateBindingConfigFileName(item.Key)), data, 0o644)
}

func metricTemplateBindingConfigDir() (string, error) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("resolve metric template binding config dir failed")
	}
	dir := filepath.Dir(currentFile)
	for i := 0; i < 4; i++ {
		candidate := filepath.Join(dir, "configs", "metric-template-bindings")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
		dir = filepath.Dir(dir)
	}
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(currentFile)))), "configs", "metric-template-bindings"), nil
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
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	key = strings.ReplaceAll(key, string(filepath.Separator), "-")
	return key + ".json"
}
