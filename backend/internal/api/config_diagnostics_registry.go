package api

import (
	"strings"

	"ops-platform/backend/internal/models"
)

type configDiagnosticsContext struct {
	builder *configDiagnosticsBuilder

	dataSources []models.DataSource
	clusters    []models.Cluster
	nodes       []models.Node
	templates   []models.MetricTemplate
	bindings    []models.MetricTemplateBinding
	variables   []models.PlatformVariable
	alertRules  []models.AlertRule

	variableKeys   map[string]struct{}
	variablesByKey map[string]models.PlatformVariable
	templateIDs    map[uint]models.MetricTemplate
	templateKeys   map[string]struct{}
	clusterIDs     map[uint]struct{}
	nodeIDs        map[uint]struct{}
	dataSourceIDs  map[uint]struct{}
}

func newConfigDiagnosticsContext(builder *configDiagnosticsBuilder) *configDiagnosticsContext {
	ctx := &configDiagnosticsContext{builder: builder}
	ctx.dataSources = loadDiagnosticDataSources(builder)
	ctx.clusters = loadDiagnosticClusters(builder)
	ctx.nodes = loadDiagnosticNodes(builder)
	ctx.templates = loadDiagnosticMetricTemplates(builder)
	ctx.bindings = loadDiagnosticMetricTemplateBindings(builder)
	ctx.variables = loadDiagnosticPlatformVariables(builder)
	ctx.alertRules = loadDiagnosticAlertRules(builder)
	ctx.buildIndexes()
	return ctx
}

func (ctx *configDiagnosticsContext) buildIndexes() {
	ctx.variableKeys = map[string]struct{}{}
	ctx.variablesByKey = map[string]models.PlatformVariable{}
	for _, variable := range ctx.variables {
		ctx.variableKeys[variable.Key] = struct{}{}
		ctx.variablesByKey[variable.Key] = variable
	}
	ctx.templateIDs = map[uint]models.MetricTemplate{}
	ctx.templateKeys = map[string]struct{}{}
	for _, template := range ctx.templates {
		ctx.templateIDs[template.ID] = template
		if strings.TrimSpace(template.DefinitionKey) != "" {
			ctx.templateKeys[template.DefinitionKey] = struct{}{}
		}
	}
	ctx.clusterIDs = map[uint]struct{}{}
	for _, cluster := range ctx.clusters {
		ctx.clusterIDs[cluster.ID] = struct{}{}
	}
	ctx.nodeIDs = map[uint]struct{}{}
	for _, node := range ctx.nodes {
		ctx.nodeIDs[node.ID] = struct{}{}
	}
	ctx.dataSourceIDs = map[uint]struct{}{}
	for _, dataSource := range ctx.dataSources {
		ctx.dataSourceIDs[dataSource.ID] = struct{}{}
	}
}

func (ctx *configDiagnosticsContext) counts() map[string]int {
	return map[string]int{
		"data_sources":             len(ctx.dataSources),
		"clusters":                 len(ctx.clusters),
		"nodes":                    len(ctx.nodes),
		"metric_templates":         len(ctx.templates),
		"metric_template_bindings": len(ctx.bindings),
		"platform_variables":       len(ctx.variables),
		"alert_rules":              len(ctx.alertRules),
	}
}

func runConfigDiagnosticsModules(ctx *configDiagnosticsContext) {
	for _, key := range configProjectionDiagnosticOrder {
		projector, ok := configProjectionRegistry[key]
		if !ok || projector.Diagnose == nil {
			continue
		}
		projector.Diagnose(ctx)
	}
}

func syncConfigDiagnosticProjections(builder *configDiagnosticsBuilder) {
	for _, key := range configProjectionSyncAllOrder {
		projector, ok := configProjectionRegistry[key]
		if !ok || projector.Sync == nil {
			continue
		}
		if err := projector.Sync(false); err != nil {
			builder.addError("projection", key, "load config projection failed", map[string]any{
				"module": key,
				"error":  err.Error(),
			})
		}
	}
}

func configDiagnosticSummaries(errors []ConfigDiagnosticItem, warnings []ConfigDiagnosticItem) []ConfigDiagnosticSummary {
	summaryByKey := map[string]*ConfigDiagnosticSummary{}
	for _, key := range configProjectionDiagnosticOrder {
		projector := configProjectionRegistry[key]
		summaryByKey[projector.Key] = &ConfigDiagnosticSummary{Key: projector.Key, Title: projector.Title}
	}
	for _, item := range errors {
		summary := configDiagnosticSummaryForItem(summaryByKey, item)
		summary.Errors++
	}
	for _, item := range warnings {
		summary := configDiagnosticSummaryForItem(summaryByKey, item)
		summary.Warnings++
	}
	result := make([]ConfigDiagnosticSummary, 0, len(configProjectionDiagnosticOrder))
	for _, key := range configProjectionDiagnosticOrder {
		result = append(result, *summaryByKey[key])
	}
	return result
}

func configDiagnosticSummaryForItem(items map[string]*ConfigDiagnosticSummary, item ConfigDiagnosticItem) *ConfigDiagnosticSummary {
	key := strings.TrimSpace(item.Module)
	if key == "" || key == "projection" {
		key = diagnosticModule(item.Scope)
	}
	if summary, ok := items[key]; ok {
		return summary
	}
	summary := &ConfigDiagnosticSummary{Key: key, Title: key}
	items[key] = summary
	return summary
}
