package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/models"
)

func loadMonitoringTemplateImportItems(source string, cluster models.Cluster) ([]monitoringTemplateImportItem, []string, bool) {
	path, ok := monitoringTemplateFilePath(source)
	if !ok {
		return nil, nil, false
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, false
	}
	var file monitoringTemplateFile
	if err := json.Unmarshal(content, &file); err != nil {
		return nil, nil, false
	}
	prefix := cluster.Code
	if prefix == "" {
		prefix = cluster.Name
	}
	items := make([]monitoringTemplateImportItem, 0, len(file.Templates))
	for _, template := range file.Templates {
		if strings.TrimSpace(template.Name) == "" || strings.TrimSpace(template.Type) == "" {
			continue
		}
		itemConfig := renderMonitoringTemplateConfig(template.Config, prefix)
		if strings.TrimSpace(template.Type) == "job_panel" {
			candidate := models.MetricTemplate{Type: "job_panel", Config: itemConfig}
			if err := validateMetricTemplateConfig(candidate); err != nil {
				if defaultConfig, ok := defaultJobMonitoringTemplateConfig(); ok {
					itemConfig["job_monitoring"] = defaultConfig
					if err := validateMetricTemplateConfig(candidate); err != nil {
						return nil, nil, false
					}
				}
			}
		}
		items = append(items, monitoringTemplateImportItem{
			Name:        renderMonitoringTemplateString(template.Name, prefix),
			Type:        strings.TrimSpace(template.Type),
			Description: renderMonitoringTemplateString(template.Description, prefix),
			Priority:    template.Priority,
			Config:      itemConfig,
		})
	}
	if len(items) == 0 {
		return nil, nil, false
	}
	return items, file.Messages, true
}

func monitoringTemplateFilePath(source string) (string, bool) {
	filename := strings.TrimSpace(source) + ".json"
	dir, err := config.ResolveConfigDir("monitoring-templates")
	if err != nil {
		return "", false
	}
	path := filepath.Join(dir, filename)
	if _, err := os.Stat(path); err == nil {
		return path, true
	}
	return "", false
}

func defaultJobMonitoringTemplateConfig() (models.JSONB, bool) {
	dir, err := config.ResolveConfigDir("metric-templates")
	if err != nil {
		return nil, false
	}
	content, err := os.ReadFile(filepath.Join(dir, "job-monitoring-default.json"))
	if err != nil {
		return nil, false
	}
	var item metricTemplateConfigItem
	if err := json.Unmarshal(content, &item); err != nil {
		return nil, false
	}
	jobConfig := configObjectFromJSONB(item.Config, "job_monitoring")
	return jobConfig, len(jobConfig) > 0
}

func renderMonitoringTemplateConfig(config models.JSONB, prefix string) models.JSONB {
	result := models.JSONB{}
	for key, value := range config {
		result[key] = renderMonitoringTemplateValue(value, prefix)
	}
	return result
}

func renderMonitoringTemplateValue(value any, prefix string) any {
	switch typed := value.(type) {
	case string:
		return renderMonitoringTemplateString(typed, prefix)
	case []any:
		result := make([]any, 0, len(typed))
		for _, item := range typed {
			result = append(result, renderMonitoringTemplateValue(item, prefix))
		}
		return result
	case map[string]any:
		result := map[string]any{}
		for key, item := range typed {
			result[key] = renderMonitoringTemplateValue(item, prefix)
		}
		return result
	case models.JSONB:
		return renderMonitoringTemplateConfig(typed, prefix)
	default:
		return value
	}
}

func renderMonitoringTemplateString(value string, prefix string) string {
	return strings.ReplaceAll(value, "{{prefix}}", prefix)
}
