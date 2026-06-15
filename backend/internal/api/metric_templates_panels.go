package api

import (
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func monitoringPanelGroupsFromBindings(cluster models.Cluster, nodes []models.Node) []MonitoringPanelGroup {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		return []MonitoringPanelGroup{}
	}
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Preload("Template").
		Where("metric_template_bindings.enabled = ?", true).
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_template_bindings.definition_source = ? AND metric_templates.definition_source = ? AND metric_templates.enabled = ? AND metric_templates.type IN ?", metricTemplateBindingDefinitionSource, metricTemplateDefinitionSource, true, monitoringPanelTemplateTypes()).
		Order("metric_template_bindings.priority ASC, metric_template_bindings.id ASC").
		Find(&bindings).Error; err != nil {
		return []MonitoringPanelGroup{}
	}

	groups := []MonitoringPanelGroup{}
	for _, binding := range bindings {
		if !metricTemplateBindingMatches(binding, cluster, nodes) {
			continue
		}

		group := MonitoringPanelGroup{
			Type:        binding.Template.Type,
			Title:       monitoringPanelGroupTitle(binding.Template.Type),
			Description: binding.Template.Description,
			Blocks:      monitoringTemplateBlocks(binding.Template.Config),
		}
		if title, ok := selectorString(binding.Template.Config, "title"); ok && title != "" {
			group.Title = title
		}
		if len(group.Blocks) == 0 {
			continue
		}
		groups = append(groups, group)
	}
	return groups
}

func monitoringPanelTemplateTypes() []string {
	return []string{"cluster_panel", "gpu_panel", "hardware_panel", "storage_panel", "job_panel", "user_panel", "custom"}
}

func isMonitoringPanelTemplateType(templateType string) bool {
	for _, item := range monitoringPanelTemplateTypes() {
		if item == templateType {
			return true
		}
	}
	return false
}

func monitoringAllTemplateTypes() []string {
	return append(monitoringPanelTemplateTypes(), "node_health_table", "node_panel")
}

func monitoringPanelGroupTitle(templateType string) string {
	switch templateType {
	case "cluster_panel":
		return "性能监控"
	case "gpu_panel":
		return "加速卡监控"
	case "hardware_panel":
		return "硬件监控"
	case "storage_panel":
		return "存储和文件系统监控"
	case "job_panel":
		return "作业调度监控"
	case "user_panel":
		return "用户监控"
	default:
		return "自定义监控"
	}
}

func mergeMonitoringPanelGroup(groups []MonitoringPanelGroup, next MonitoringPanelGroup) []MonitoringPanelGroup {
	for index := range groups {
		if groups[index].Type != next.Type {
			continue
		}
		seenBlocks := map[string]struct{}{}
		for _, block := range groups[index].Blocks {
			if key, _ := block["key"].(string); strings.TrimSpace(key) != "" {
				seenBlocks[strings.TrimSpace(key)] = struct{}{}
			}
		}
		for _, block := range next.Blocks {
			key, _ := block["key"].(string)
			if strings.TrimSpace(key) == "" {
				continue
			}
			if _, ok := seenBlocks[strings.TrimSpace(key)]; ok {
				continue
			}
			groups[index].Blocks = append(groups[index].Blocks, block)
		}
		return groups
	}
	return append(groups, next)
}
