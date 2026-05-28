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

const alertRuleDefinitionSource = "config_file"

var alertRuleConfigMu sync.Mutex

type alertRuleConfigItem struct {
	Key           string       `json:"key"`
	Name          string       `json:"name"`
	RuleType      string       `json:"rule_type"`
	DataSourceKey string       `json:"data_source_key,omitempty"`
	VariableKey   string       `json:"variable_key,omitempty"`
	ScopeType     string       `json:"scope_type"`
	ClusterCode   string       `json:"cluster_code,omitempty"`
	NodeHostname  string       `json:"node_hostname,omitempty"`
	Selector      models.JSONB `json:"selector"`
	Query         string       `json:"query"`
	Operator      string       `json:"operator"`
	Threshold     float64      `json:"threshold"`
	ValueString   string       `json:"value_string"`
	ForSeconds    int          `json:"for_seconds"`
	GroupBy       models.JSONB `json:"group_by"`
	Severity      string       `json:"severity"`
	Unit          string       `json:"unit"`
	Limit         int          `json:"limit"`
	Priority      int          `json:"priority"`
	Enabled       bool         `json:"enabled"`
	Description   string       `json:"description"`
}

type alertRuleConfigPackage struct {
	Items []alertRuleConfigItem `json:"items"`
}

func syncAlertRuleConfigProjection() error {
	alertRuleConfigMu.Lock()
	defer alertRuleConfigMu.Unlock()
	return syncAlertRuleConfigProjectionLocked()
}

func syncAlertRuleConfigProjectionLocked() error {
	items, err := loadAlertRuleConfigFiles()
	if err != nil {
		return err
	}
	desired := map[string]struct{}{}
	for _, item := range items {
		if strings.TrimSpace(item.Key) == "" {
			return fmt.Errorf("alert rule key is required")
		}
		if _, exists := desired[item.Key]; exists {
			return fmt.Errorf("duplicate alert rule key: %s", item.Key)
		}
		desired[item.Key] = struct{}{}
		if err := upsertAlertRuleConfigProjection(item); err != nil {
			return err
		}
	}

	var current []models.AlertRule
	if err := database.DB.Where("definition_source = ?", alertRuleDefinitionSource).Find(&current).Error; err != nil {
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

func loadAlertRuleConfigFiles() ([]alertRuleConfigItem, error) {
	dir, err := alertRuleConfigDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return []alertRuleConfigItem{}, nil
		}
		return nil, err
	}
	items := []alertRuleConfigItem{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		parsed, err := parseAlertRuleConfigFile(data)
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

func parseAlertRuleConfigFile(data []byte) ([]alertRuleConfigItem, error) {
	var single alertRuleConfigItem
	if err := json.Unmarshal(data, &single); err == nil && strings.TrimSpace(single.Name) != "" {
		return []alertRuleConfigItem{single}, nil
	}
	var items []alertRuleConfigItem
	if err := json.Unmarshal(data, &items); err == nil {
		return items, nil
	}
	var payload alertRuleConfigPackage
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return payload.Items, nil
}

func upsertAlertRuleConfigProjection(item alertRuleConfigItem) error {
	enabled := item.Enabled
	rule, err := alertRuleFromRequest(AlertRuleRequest{
		Name:          item.Name,
		Key:           item.Key,
		RuleType:      item.RuleType,
		DataSourceKey: item.DataSourceKey,
		VariableKey:   item.VariableKey,
		ScopeType:     item.ScopeType,
		ClusterCode:   item.ClusterCode,
		NodeHostname:  item.NodeHostname,
		Selector:      item.Selector,
		Query:         item.Query,
		Operator:      item.Operator,
		Threshold:     item.Threshold,
		ValueString:   item.ValueString,
		ForSeconds:    item.ForSeconds,
		GroupBy:       item.GroupBy,
		Severity:      item.Severity,
		Unit:          item.Unit,
		Limit:         item.Limit,
		Priority:      item.Priority,
		Enabled:       &enabled,
		Description:   item.Description,
	})
	if err != nil {
		return fmt.Errorf("%s: %w", item.Key, err)
	}
	rule.DefinitionSource = alertRuleDefinitionSource
	rule.DefinitionKey = item.Key
	rule.Key = item.Key

	return database.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.AlertRule
		err := tx.Where("definition_source = ? AND definition_key = ?", alertRuleDefinitionSource, item.Key).First(&existing).Error
		if err != nil && err != gorm.ErrRecordNotFound {
			return err
		}
		if err == nil {
			rule.ID = existing.ID
			rule.CreatedAt = existing.CreatedAt
			return tx.Save(&rule).Error
		}
		return tx.Create(&rule).Error
	})
}

func writeAlertRuleConfigFile(rule models.AlertRule) error {
	alertRuleConfigMu.Lock()
	defer alertRuleConfigMu.Unlock()

	item := alertRuleConfigItem{
		Key:           rule.DefinitionKey,
		Name:          rule.Name,
		RuleType:      rule.RuleType,
		DataSourceKey: dataSourceKeyByID(rule.DataSourceID),
		VariableKey:   platformVariableKeyByID(rule.VariableID),
		ScopeType:     rule.ScopeType,
		ClusterCode:   clusterCodeByID(rule.ClusterID),
		NodeHostname:  nodeHostnameByID(rule.NodeID),
		Selector:      ensureJSONB(rule.Selector),
		Query:         rule.Query,
		Operator:      rule.Operator,
		Threshold:     rule.Threshold,
		ValueString:   rule.ValueString,
		ForSeconds:    rule.ForSeconds,
		GroupBy:       ensureJSONB(rule.GroupBy),
		Severity:      rule.Severity,
		Unit:          rule.Unit,
		Limit:         rule.Limit,
		Priority:      rule.Priority,
		Enabled:       rule.Enabled,
		Description:   rule.Description,
	}
	if item.Key == "" {
		item.Key = alertRuleConfigKey(rule.Name, rule.ID)
	}
	return saveAlertRuleConfigItem(item)
}

func deleteAlertRuleConfigFile(key string) error {
	alertRuleConfigMu.Lock()
	defer alertRuleConfigMu.Unlock()

	dir, err := alertRuleConfigDir()
	if err != nil {
		return err
	}
	filename := alertRuleConfigFileName(key)
	if filename == "" {
		return fmt.Errorf("invalid alert rule key")
	}
	err = os.Remove(filepath.Join(dir, filename))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func saveAlertRuleConfigItem(item alertRuleConfigItem) error {
	dir, err := alertRuleConfigDir()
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
	return os.WriteFile(filepath.Join(dir, alertRuleConfigFileName(item.Key)), data, 0o644)
}

func alertRuleConfigDir() (string, error) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("resolve alert rule config dir failed")
	}
	dir := filepath.Dir(currentFile)
	for i := 0; i < 4; i++ {
		candidate := filepath.Join(dir, "configs", "alert-rules")
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
		dir = filepath.Dir(dir)
	}
	return filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(currentFile)))), "configs", "alert-rules"), nil
}

func alertRuleConfigKey(name string, id uint) string {
	key := strings.ToLower(strings.TrimSpace(name))
	replacer := strings.NewReplacer(" ", "-", "_", "-", "/", "-", "\\", "-", ":", "-", ".", "-")
	key = replacer.Replace(key)
	key = strings.Trim(key, "-")
	if key == "" {
		key = fmt.Sprintf("alert-rule-%d", id)
	}
	return key
}

func alertRuleConfigFileName(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	key = strings.ReplaceAll(key, string(filepath.Separator), "-")
	return key + ".json"
}
