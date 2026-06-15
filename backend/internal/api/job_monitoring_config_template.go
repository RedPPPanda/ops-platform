package api

import (
	"fmt"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func jobMonitoringTemplateConfig(cluster models.Cluster) (models.JSONB, configStatusResponse) {
	status := configStatusForDir("job monitoring template binding", metricTemplateBindingConfigDir)
	if err := syncMetricTemplateConfigProjection(); err != nil {
		status.Configured = false
		status.Message = fmt.Sprintf("sync job monitoring template failed: %v", err)
		return models.JSONB{}, status
	}
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		status.Configured = false
		status.Message = fmt.Sprintf("sync job monitoring template binding failed: %v", err)
		return models.JSONB{}, status
	}

	var nodes []models.Node
	_ = database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Preload("Template").
		Where("metric_template_bindings.enabled = ?", true).
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_template_bindings.definition_source = ? AND metric_templates.definition_source = ? AND metric_templates.enabled = ? AND metric_templates.type = ?", metricTemplateBindingDefinitionSource, metricTemplateDefinitionSource, true, "job_panel").
		Order("metric_template_bindings.priority ASC, metric_template_bindings.id ASC").
		Find(&bindings).Error; err != nil {
		status.Configured = false
		status.Message = fmt.Sprintf("load job monitoring template binding failed: %v", err)
		return models.JSONB{}, status
	}

	for _, binding := range bindings {
		if !metricTemplateBindingMatches(binding, cluster, nodes) {
			continue
		}
		templateConfig := ensureJSONB(binding.Template.Config)
		if len(templateConfig) == 0 {
			status.Configured = false
			status.Message = fmt.Sprintf("job monitoring template %s has empty config", binding.Template.DefinitionKey)
			return models.JSONB{}, status
		}
		status.Configured = true
		status.Message = ""
		return templateConfig, status
	}

	status.Configured = false
	if status.Message == "" {
		status.Message = fmt.Sprintf("no job monitoring template binding matched cluster %s", cluster.Code)
	}
	return models.JSONB{}, status
}
