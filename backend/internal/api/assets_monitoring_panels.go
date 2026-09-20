package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func metricPanels(config models.JSONB) []metricPanelConfig {
	if panels := metricPanelsFrom(config, "node_panels"); len(panels) > 0 {
		return panels
	}
	return metricPanelsFrom(config, "panels")
}

func nodeMetricPanelsFromBindings(node models.Node) []metricPanelConfig {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		return []metricPanelConfig{}
	}
	if node.Cluster.ID == 0 {
		var cluster models.Cluster
		if err := database.DB.Where("id = ?", node.ClusterID).First(&cluster).Error; err == nil {
			node.Cluster = cluster
		}
	}
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Preload("Template").
		Where("metric_template_bindings.enabled = ?", true).
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_template_bindings.definition_source = ? AND metric_templates.definition_source = ? AND metric_templates.enabled = ? AND metric_templates.type = ?", metricTemplateBindingDefinitionSource, metricTemplateDefinitionSource, true, "node_panel").
		Order("metric_template_bindings.priority ASC, metric_template_bindings.id ASC").
		Find(&bindings).Error; err != nil {
		return []metricPanelConfig{}
	}

	panels := []metricPanelConfig{}
	seen := map[string]struct{}{}
	for _, binding := range bindings {
		if !metricTemplateBindingMatches(binding, node.Cluster, []models.Node{node}) {
			continue
		}
		for _, panel := range metricPanelsFromBlocks(binding.Template.Config) {
			if panel.Key == "" {
				continue
			}
			if _, ok := seen[panel.Key]; ok {
				continue
			}
			seen[panel.Key] = struct{}{}
			panels = append(panels, panel)
		}
	}
	return panels
}

func metricPanelsFrom(config models.JSONB, key string) []metricPanelConfig {
	raw, ok := config[key]
	if !ok || raw == nil {
		if key == "panels" || key == "node_panels" || key == "trends" {
			return metricPanelsFromBlocks(config)
		}
		return []metricPanelConfig{}
	}

	values, ok := raw.([]any)
	if !ok {
		return []metricPanelConfig{}
	}

	panels := make([]metricPanelConfig, 0, len(values))
	for index, value := range values {
		panelMap, ok := jsonMap(value)
		if !ok {
			continue
		}
		panelMap = resolveMetricPanelVariable(panelMap)
		query, _ := panelMap["query"].(string)
		source := strings.TrimSpace(fmt.Sprint(panelMap["source"]))
		if strings.TrimSpace(query) == "" && source == "" {
			continue
		}
		key, _ := panelMap["key"].(string)
		if strings.TrimSpace(key) == "" {
			key = fmt.Sprintf("panel_%d", index+1)
		}
		title, _ := panelMap["title"].(string)
		if strings.TrimSpace(title) == "" {
			title = key
		}
		panelType, _ := panelMap["type"].(string)
		unit, _ := panelMap["unit"].(string)
		panels = append(panels, metricPanelConfig{
			Key:          strings.TrimSpace(key),
			Title:        strings.TrimSpace(title),
			Type:         normalizeMetricPanelType(panelType, key, title, query, unit),
			Unit:         strings.TrimSpace(unit),
			Category:     strings.TrimSpace(fmt.Sprint(panelMap["category"])),
			DisplayOrder: configInt(models.JSONB(panelMap), "display_order", index+1),
			Source:       source,
			Query:        strings.TrimSpace(query),
			TTLSeconds:   configInt(models.JSONB(panelMap), "ttl_seconds", 0),
			VariableKey:  strings.TrimSpace(fmt.Sprint(panelMap["variable_key"])),
			ValueLabel:   strings.TrimSpace(fmt.Sprint(panelMap["value_label"])),
		})
	}

	return panels
}

func resolveMetricPanelVariable(panelMap map[string]any) map[string]any {
	rawVariableKey, exists := panelMap["variable_key"]
	if !exists || rawVariableKey == nil {
		return panelMap
	}
	variableKey := strings.TrimSpace(fmt.Sprint(rawVariableKey))
	if variableKey == "" {
		return panelMap
	}
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return panelMap
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND key = ?", platformVariableDefinitionSource, variableKey).First(&variable).Error; err != nil {
		return panelMap
	}
	next := map[string]any{}
	for key, value := range panelMap {
		next[key] = value
	}
	if blockKey := configString(variable.Config, "block_key", ""); blockKey != "" {
		next["key"] = blockKey
	} else if field := configString(variable.Config, "field", ""); field != "" {
		next["key"] = field
	} else if strings.TrimSpace(fmt.Sprint(next["key"])) == "" {
		next["key"] = variable.Key
	}
	preservePresentation := configBool(variable.Config, "preserve_template_presentation", false)
	if !preservePresentation {
		if variable.Name != "" {
			next["title"] = variable.Name
		}
		if variable.Unit != "" {
			next["unit"] = variable.Unit
		}
	}
	if query := configString(variable.Config, "query", ""); query != "" {
		next["query"] = configString(variable.Config, "query", "")
	}
	if nodeQuery := configString(variable.Config, "node_query", ""); nodeQuery != "" {
		next["node_query"] = configString(variable.Config, "node_query", "")
	}
	if !preservePresentation {
		if columnType := configString(variable.Config, "column_type", ""); columnType != "" {
			next["type"] = configString(variable.Config, "column_type", "")
		}
		if category := configString(variable.Config, "category", ""); category != "" {
			next["category"] = category
		}
		if displayOrder := configInt(variable.Config, "display_order", 0); displayOrder > 0 {
			next["display_order"] = displayOrder
		}
	}
	if ttl := configInt(variable.Config, "ttl_seconds", 0); ttl > 0 {
		next["ttl_seconds"] = configInt(variable.Config, "ttl_seconds", 0)
	}
	return next
}

func metricPanelsFromBlocks(config models.JSONB) []metricPanelConfig {
	raw, ok := config["blocks"]
	if !ok || raw == nil {
		return []metricPanelConfig{}
	}
	values, ok := raw.([]any)
	if !ok {
		return []metricPanelConfig{}
	}
	panels := make([]metricPanelConfig, 0, len(values))
	for index, value := range values {
		blockMap, ok := jsonMap(value)
		if !ok {
			continue
		}
		blockMap = resolveMetricPanelVariable(blockMap)
		query, _ := blockMap["query"].(string)
		source := strings.TrimSpace(fmt.Sprint(blockMap["source"]))
		if strings.TrimSpace(query) == "" && source == "" {
			continue
		}
		displayType := strings.TrimSpace(fmt.Sprint(blockMap["display_type"]))
		blockType := strings.TrimSpace(fmt.Sprint(blockMap["type"]))
		if displayType == "" {
			displayType = blockType
		}
		if displayType == "table" || displayType == "top_list" || displayType == "stat_grid" {
			continue
		}
		key, _ := blockMap["key"].(string)
		if strings.TrimSpace(key) == "" {
			key = fmt.Sprintf("block_%d", index+1)
		}
		title, _ := blockMap["title"].(string)
		if strings.TrimSpace(title) == "" {
			title = key
		}
		unit, _ := blockMap["unit"].(string)
		panelType := blockType
		if panelType == "" {
			panelType = displayType
		}
		if panelType == "line_chart" {
			panelType = "line"
		}
		panels = append(panels, metricPanelConfig{
			Key:          strings.TrimSpace(key),
			Title:        strings.TrimSpace(title),
			Type:         normalizeMetricPanelType(panelType, key, title, query, unit),
			Unit:         strings.TrimSpace(unit),
			Category:     strings.TrimSpace(fmt.Sprint(blockMap["category"])),
			DisplayOrder: configInt(models.JSONB(blockMap), "display_order", index+1),
			Source:       source,
			Query:        strings.TrimSpace(query),
			TTLSeconds:   configInt(models.JSONB(blockMap), "ttl_seconds", 0),
			VariableKey:  strings.TrimSpace(fmt.Sprint(blockMap["variable_key"])),
			ValueLabel:   strings.TrimSpace(fmt.Sprint(blockMap["value_label"])),
		})
	}
	return panels
}

func normalizeMetricPanelType(panelType string, key string, title string, query string, unit string) string {
	panelType = strings.TrimSpace(panelType)
	if panelType != "" && panelType != "stat" {
		return panelType
	}

	key = strings.ToLower(strings.TrimSpace(key))
	title = strings.TrimSpace(title)
	query = strings.TrimSpace(query)
	unit = strings.TrimSpace(unit)
	if unit == "" && (key == "node_up" || key == "up" || title == "在线" || title == "状态" || query == "up" || strings.HasPrefix(query, "up{")) {
		return "status"
	}
	return defaultString(panelType, "stat")
}
