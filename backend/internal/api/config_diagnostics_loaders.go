package api

import (
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func loadDiagnosticDataSources(builder *configDiagnosticsBuilder) []models.DataSource {
	var items []models.DataSource
	if err := database.DB.Preload("Clusters").Where("definition_source = ?", dataSourceDefinitionSource).Find(&items).Error; err != nil {
		builder.addError("datasources", "load", "load data sources failed", map[string]any{"error": err.Error()})
	}
	return items
}

func loadDiagnosticClusters(builder *configDiagnosticsBuilder) []models.Cluster {
	var items []models.Cluster
	if err := database.DB.Find(&items).Error; err != nil {
		builder.addError("clusters", "load", "load clusters failed", map[string]any{"error": err.Error()})
	}
	return items
}

func loadDiagnosticNodes(builder *configDiagnosticsBuilder) []models.Node {
	var items []models.Node
	if err := database.DB.Find(&items).Error; err != nil {
		builder.addError("nodes", "load", "load nodes failed", map[string]any{"error": err.Error()})
	}
	return items
}

func loadDiagnosticMetricTemplates(builder *configDiagnosticsBuilder) []models.MetricTemplate {
	var items []models.MetricTemplate
	if err := database.DB.Where("definition_source = ?", metricTemplateDefinitionSource).Find(&items).Error; err != nil {
		builder.addError("metric-templates", "load", "load metric templates failed", map[string]any{"error": err.Error()})
	}
	return items
}

func loadDiagnosticMetricTemplateBindings(builder *configDiagnosticsBuilder) []models.MetricTemplateBinding {
	var items []models.MetricTemplateBinding
	if err := database.DB.Where("definition_source = ?", metricTemplateBindingDefinitionSource).Find(&items).Error; err != nil {
		builder.addError("metric-template-bindings", "load", "load metric template bindings failed", map[string]any{"error": err.Error()})
	}
	return items
}

func loadDiagnosticPlatformVariables(builder *configDiagnosticsBuilder) []models.PlatformVariable {
	var items []models.PlatformVariable
	if err := database.DB.Where("definition_source = ?", platformVariableDefinitionSource).Find(&items).Error; err != nil {
		builder.addError("platform-variables", "load", "load platform variables failed", map[string]any{"error": err.Error()})
	}
	return items
}

func loadDiagnosticAlertRules(builder *configDiagnosticsBuilder) []models.AlertRule {
	var items []models.AlertRule
	if err := database.DB.Preload("Variable").Where("definition_source = ?", alertRuleDefinitionSource).Find(&items).Error; err != nil {
		builder.addError("alert-rules", "load", "load alert rules failed", map[string]any{"error": err.Error()})
	}
	return items
}
