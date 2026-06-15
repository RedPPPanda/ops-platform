package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func nodeHealthTableColumns(cluster models.Cluster, nodes []models.Node, fallbackConfig models.JSONB) ([]metricPanelConfig, string) {
	templateColumns := nodeHealthColumnsFromBindings(cluster, nodes)
	if len(templateColumns) > 0 {
		return templateColumns, "metric_template"
	}
	return []metricPanelConfig{}, "metric_template"
}

func nodeHealthColumnsFromBindings(cluster models.Cluster, nodes []models.Node) []metricPanelConfig {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		return []metricPanelConfig{}
	}
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Preload("Template").
		Where("metric_template_bindings.enabled = ?", true).
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_template_bindings.definition_source = ? AND metric_templates.definition_source = ? AND metric_templates.enabled = ? AND metric_templates.type = ?", metricTemplateBindingDefinitionSource, metricTemplateDefinitionSource, true, "node_health_table").
		Order("metric_template_bindings.priority ASC, metric_template_bindings.id ASC").
		Find(&bindings).Error; err != nil {
		return []metricPanelConfig{}
	}

	columns := []metricPanelConfig{}
	seen := map[string]struct{}{}
	for _, binding := range bindings {
		if !metricTemplateBindingMatches(binding, cluster, nodes) {
			continue
		}
		for _, column := range metricPanelsFrom(binding.Template.Config, "columns") {
			if column.Key == "" {
				continue
			}
			if _, ok := seen[column.Key]; ok {
				continue
			}
			seen[column.Key] = struct{}{}
			columns = append(columns, column)
		}
		for _, column := range metricPanelsFrom(binding.Template.Config, "node_table_columns") {
			if column.Key == "" {
				continue
			}
			if _, ok := seen[column.Key]; ok {
				continue
			}
			seen[column.Key] = struct{}{}
			columns = append(columns, column)
		}
	}
	return columns
}

func metricTemplateBindingMatches(binding models.MetricTemplateBinding, cluster models.Cluster, nodes []models.Node) bool {
	switch binding.TargetType {
	case "global":
		return true
	case "cluster":
		return binding.ClusterID != nil && *binding.ClusterID == cluster.ID
	case "node":
		if binding.NodeID == nil {
			return false
		}
		for _, node := range nodes {
			if node.ID == *binding.NodeID {
				return true
			}
		}
		return false
	case "role":
		role := strings.TrimSpace(binding.Role)
		if role == "" {
			return false
		}
		for _, node := range nodes {
			if node.Role == role {
				return true
			}
		}
		return false
	case "label":
		return metricTemplateSelectorMatches(binding.Selector, cluster, nodes)
	default:
		return false
	}
}

func metricTemplateSelectorMatches(selector models.JSONB, cluster models.Cluster, nodes []models.Node) bool {
	if len(selector) == 0 {
		return false
	}
	if id, ok := selectorString(selector, "cluster"); ok && id != "" && id != cluster.Code && id != cluster.Name {
		return false
	}
	for _, node := range nodes {
		nodeSelector := models.JSONB{}
		for key, value := range selector {
			if key != "cluster" {
				nodeSelector[key] = value
			}
		}
		if selectorMatchesNode(nodeSelector, node) {
			return true
		}
	}
	return false
}

func selectorString(selector models.JSONB, key string) (string, bool) {
	value, ok := selector[key]
	if !ok {
		return "", false
	}
	return strings.TrimSpace(fmt.Sprint(value)), true
}
