package api

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type ConfigDiagnosticItem struct {
	Level   string         `json:"level"`
	Scope   string         `json:"scope"`
	Key     string         `json:"key"`
	Message string         `json:"message"`
	Detail  map[string]any `json:"detail,omitempty"`
}

type ConfigDiagnosticsResponse struct {
	Status      string                 `json:"status"`
	GeneratedAt time.Time              `json:"generated_at"`
	Counts      map[string]int         `json:"counts"`
	Errors      []ConfigDiagnosticItem `json:"errors"`
	Warnings    []ConfigDiagnosticItem `json:"warnings"`
}

type configDiagnosticsBuilder struct {
	errors   []ConfigDiagnosticItem
	warnings []ConfigDiagnosticItem
}

func GetConfigDiagnostics(c *gin.Context) {
	builder := &configDiagnosticsBuilder{}

	if err := syncDataSourceConfigProjection(); err != nil {
		builder.addError("projection", "datasources", "load data source config failed", map[string]any{"error": err.Error()})
	}
	if err := syncMetricTemplateConfigProjection(); err != nil {
		builder.addError("projection", "metric-templates", "load metric template config failed", map[string]any{"error": err.Error()})
	}
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		builder.addError("projection", "metric-template-bindings", "load metric template binding config failed", map[string]any{"error": err.Error()})
	}
	if err := syncPlatformVariableConfigProjection(); err != nil {
		builder.addError("projection", "platform-variables", "load platform variable config failed", map[string]any{"error": err.Error()})
	}
	if err := syncAlertRuleConfigProjection(); err != nil {
		builder.addError("projection", "alert-rules", "load alert rule config failed", map[string]any{"error": err.Error()})
	}

	dataSources := loadDiagnosticDataSources(builder)
	clusters := loadDiagnosticClusters(builder)
	nodes := loadDiagnosticNodes(builder)
	templates := loadDiagnosticMetricTemplates(builder)
	bindings := loadDiagnosticMetricTemplateBindings(builder)
	variables := loadDiagnosticPlatformVariables(builder)
	alertRules := loadDiagnosticAlertRules(builder)

	variableKeys := map[string]struct{}{}
	for _, variable := range variables {
		variableKeys[variable.Key] = struct{}{}
	}
	templateIDs := map[uint]models.MetricTemplate{}
	templateKeys := map[string]struct{}{}
	for _, template := range templates {
		templateIDs[template.ID] = template
		if strings.TrimSpace(template.DefinitionKey) != "" {
			templateKeys[template.DefinitionKey] = struct{}{}
		}
	}
	clusterIDs := map[uint]struct{}{}
	for _, cluster := range clusters {
		clusterIDs[cluster.ID] = struct{}{}
	}
	nodeIDs := map[uint]struct{}{}
	for _, node := range nodes {
		nodeIDs[node.ID] = struct{}{}
	}
	dataSourceIDs := map[uint]struct{}{}
	for _, dataSource := range dataSources {
		dataSourceIDs[dataSource.ID] = struct{}{}
	}

	builder.validateDataSources(dataSources)
	builder.validateMetricTemplates(templates, variableKeys)
	builder.validateMetricTemplateBindings(bindings, templateIDs, clusterIDs, nodeIDs)
	builder.validatePlatformVariables(variables, dataSourceIDs, templateIDs, variableKeys)
	builder.validateAlertRules(alertRules, dataSourceIDs, variableKeys, clusterIDs, nodeIDs)
	builder.validateTemplateKeyReferences(templates, bindings, templateKeys)

	status := "ok"
	if len(builder.errors) > 0 {
		status = "error"
	} else if len(builder.warnings) > 0 {
		status = "warning"
	}

	c.JSON(http.StatusOK, ConfigDiagnosticsResponse{
		Status:      status,
		GeneratedAt: time.Now(),
		Counts: map[string]int{
			"data_sources":             len(dataSources),
			"clusters":                 len(clusters),
			"nodes":                    len(nodes),
			"metric_templates":         len(templates),
			"metric_template_bindings": len(bindings),
			"platform_variables":       len(variables),
			"alert_rules":              len(alertRules),
		},
		Errors:   builder.errors,
		Warnings: builder.warnings,
	})
}

func (b *configDiagnosticsBuilder) addError(scope string, key string, message string, detail map[string]any) {
	b.errors = append(b.errors, ConfigDiagnosticItem{Level: "error", Scope: scope, Key: key, Message: message, Detail: detail})
}

func (b *configDiagnosticsBuilder) addWarning(scope string, key string, message string, detail map[string]any) {
	b.warnings = append(b.warnings, ConfigDiagnosticItem{Level: "warning", Scope: scope, Key: key, Message: message, Detail: detail})
}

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
	if err := database.DB.Where("definition_source = ?", alertRuleDefinitionSource).Find(&items).Error; err != nil {
		builder.addError("alert-rules", "load", "load alert rules failed", map[string]any{"error": err.Error()})
	}
	return items
}

func (b *configDiagnosticsBuilder) validateDataSources(items []models.DataSource) {
	seen := map[string]struct{}{}
	for _, item := range items {
		key := diagnosticDefinitionKey(item.DefinitionKey, item.Name, item.ID)
		if strings.TrimSpace(item.DefinitionKey) == "" {
			b.addError("datasources", key, "definition_key is required", nil)
		} else if _, ok := seen[item.DefinitionKey]; ok {
			b.addError("datasources", item.DefinitionKey, "duplicate definition_key", nil)
		} else {
			seen[item.DefinitionKey] = struct{}{}
		}
		if strings.TrimSpace(item.Name) == "" {
			b.addError("datasources", key, "name is required", nil)
		}
		if strings.TrimSpace(item.Type) == "" {
			b.addError("datasources", key, "type is required", nil)
		}
		if strings.TrimSpace(item.URL) == "" {
			b.addError("datasources", key, "url is required", nil)
		}
		if len(item.Clusters) == 0 {
			b.addWarning("datasources", key, "data source is not bound to any cluster", nil)
		}
	}
}

func (b *configDiagnosticsBuilder) validateMetricTemplates(items []models.MetricTemplate, variableKeys map[string]struct{}) {
	seen := map[string]struct{}{}
	for _, item := range items {
		key := diagnosticDefinitionKey(item.DefinitionKey, item.Name, item.ID)
		if strings.TrimSpace(item.DefinitionKey) == "" {
			b.addError("metric-templates", key, "definition_key is required", nil)
		} else if _, ok := seen[item.DefinitionKey]; ok {
			b.addError("metric-templates", item.DefinitionKey, "duplicate definition_key", nil)
		} else {
			seen[item.DefinitionKey] = struct{}{}
		}
		if strings.TrimSpace(item.Name) == "" {
			b.addError("metric-templates", key, "name is required", nil)
		}
		if strings.TrimSpace(item.Type) == "" {
			b.addError("metric-templates", key, "type is required", nil)
		}
		b.validateVariableReferences("metric-templates", key, item.Config, variableKeys)
	}
}

func (b *configDiagnosticsBuilder) validateMetricTemplateBindings(items []models.MetricTemplateBinding, templateIDs map[uint]models.MetricTemplate, clusterIDs map[uint]struct{}, nodeIDs map[uint]struct{}) {
	seen := map[string]struct{}{}
	for _, item := range items {
		key := diagnosticDefinitionKey(item.DefinitionKey, "", item.ID)
		if strings.TrimSpace(item.DefinitionKey) == "" {
			b.addError("metric-template-bindings", key, "definition_key is required", nil)
		} else if _, ok := seen[item.DefinitionKey]; ok {
			b.addError("metric-template-bindings", item.DefinitionKey, "duplicate definition_key", nil)
		} else {
			seen[item.DefinitionKey] = struct{}{}
		}
		if _, ok := templateIDs[item.TemplateID]; item.TemplateID == 0 || !ok {
			b.addError("metric-template-bindings", key, "template reference is missing or invalid", map[string]any{"template_id": item.TemplateID})
		}
		if !item.Enabled {
			continue
		}
		switch strings.TrimSpace(item.TargetType) {
		case "", "global":
		case "cluster":
			if item.ClusterID == nil || *item.ClusterID == 0 {
				b.addError("metric-template-bindings", key, "cluster target requires cluster_id", nil)
			} else if _, ok := clusterIDs[*item.ClusterID]; !ok {
				b.addError("metric-template-bindings", key, "cluster target references missing cluster", map[string]any{"cluster_id": *item.ClusterID})
			}
		case "node":
			if item.NodeID == nil || *item.NodeID == 0 {
				b.addError("metric-template-bindings", key, "node target requires node_id", nil)
			} else if _, ok := nodeIDs[*item.NodeID]; !ok {
				b.addError("metric-template-bindings", key, "node target references missing node", map[string]any{"node_id": *item.NodeID})
			}
		case "role":
			if strings.TrimSpace(item.Role) == "" {
				b.addError("metric-template-bindings", key, "role target requires role", nil)
			}
		default:
			b.addWarning("metric-template-bindings", key, "unknown target_type", map[string]any{"target_type": item.TargetType})
		}
	}
}

func (b *configDiagnosticsBuilder) validatePlatformVariables(items []models.PlatformVariable, dataSourceIDs map[uint]struct{}, templateIDs map[uint]models.MetricTemplate, variableKeys map[string]struct{}) {
	seen := map[string]struct{}{}
	for _, item := range items {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			key = diagnosticDefinitionKey(item.DefinitionKey, item.Name, item.ID)
		}
		if strings.TrimSpace(item.DefinitionKey) == "" {
			b.addWarning("platform-variables", key, "definition_key is empty", nil)
		}
		if strings.TrimSpace(item.Key) == "" {
			b.addError("platform-variables", key, "key is required", nil)
		} else if _, ok := seen[item.Key]; ok {
			b.addError("platform-variables", item.Key, "duplicate key", nil)
		} else {
			seen[item.Key] = struct{}{}
		}
		if strings.TrimSpace(item.SourceType) == "" {
			b.addError("platform-variables", key, "source_type is required", nil)
		}
		if strings.TrimSpace(item.ValueType) == "" {
			b.addError("platform-variables", key, "value_type is required", nil)
		}
		if item.DataSourceID != nil {
			if _, ok := dataSourceIDs[*item.DataSourceID]; !ok {
				b.addError("platform-variables", key, "data_source_id references missing config data source", map[string]any{"data_source_id": *item.DataSourceID})
			}
		}
		if item.MetricTemplateID != nil {
			if _, ok := templateIDs[*item.MetricTemplateID]; !ok {
				b.addError("platform-variables", key, "metric_template_id references missing config template", map[string]any{"metric_template_id": *item.MetricTemplateID})
			}
		}
		b.validateEnabledMetricQuery(item)
		b.validateVariableReferences("platform-variables", key, item.Config, variableKeys)
	}
}

func (b *configDiagnosticsBuilder) validateEnabledMetricQuery(item models.PlatformVariable) {
	if !item.Enabled {
		return
	}
	if configString(item.Config, "parameter_kind", "") != "metric_query" {
		return
	}
	key := strings.TrimSpace(item.Key)
	if configString(item.Config, "query", "") == "" {
		b.addError("platform-variables", key, "enabled metric_query requires config.query", nil)
	}
	if configString(item.Config, "runtime_type", "") == "" {
		b.addError("platform-variables", key, "enabled metric_query requires config.runtime_type", nil)
	}
	if configString(item.Config, "subject_type", "") == "" {
		b.addError("platform-variables", key, "enabled metric_query requires config.subject_type", nil)
	}

	// config.kind is not a generic requirement for every metric_query. It is only
	// required by the job-monitoring query pipeline, where query results are
	// dispatched to aggregation rules by kind.
	if configString(item.Config, "runtime_type", "") == "job_monitoring" &&
		configString(item.Config, "subject_type", "") == "job" &&
		configString(item.Config, "kind", "") == "" {
		b.addError("platform-variables", key, "enabled job_monitoring metric_query requires config.kind", nil)
	}
}

func (b *configDiagnosticsBuilder) validateAlertRules(items []models.AlertRule, dataSourceIDs map[uint]struct{}, variableKeys map[string]struct{}, clusterIDs map[uint]struct{}, nodeIDs map[uint]struct{}) {
	seen := map[string]struct{}{}
	for _, item := range items {
		key := diagnosticDefinitionKey(item.DefinitionKey, item.Key, item.ID)
		if strings.TrimSpace(item.DefinitionKey) == "" {
			b.addError("alert-rules", key, "definition_key is required", nil)
		} else if _, ok := seen[item.DefinitionKey]; ok {
			b.addError("alert-rules", item.DefinitionKey, "duplicate definition_key", nil)
		} else {
			seen[item.DefinitionKey] = struct{}{}
		}
		if !item.Enabled {
			continue
		}
		if item.DataSourceID != nil {
			if _, ok := dataSourceIDs[*item.DataSourceID]; !ok {
				b.addError("alert-rules", key, "data_source_id references missing config data source", map[string]any{"data_source_id": *item.DataSourceID})
			}
		}
		if item.Variable != nil {
			if _, ok := variableKeys[item.Variable.Key]; !ok {
				b.addError("alert-rules", key, "variable reference is missing", map[string]any{"variable_key": item.Variable.Key})
			}
		}
		if item.ClusterID != nil {
			if _, ok := clusterIDs[*item.ClusterID]; !ok {
				b.addError("alert-rules", key, "cluster_id references missing cluster", map[string]any{"cluster_id": *item.ClusterID})
			}
		}
		if item.NodeID != nil {
			if _, ok := nodeIDs[*item.NodeID]; !ok {
				b.addError("alert-rules", key, "node_id references missing node", map[string]any{"node_id": *item.NodeID})
			}
		}
		if strings.TrimSpace(item.Query) == "" && item.VariableID == nil {
			b.addWarning("alert-rules", key, "enabled alert rule has neither query nor variable reference", nil)
		}
	}
}

func (b *configDiagnosticsBuilder) validateTemplateKeyReferences(templates []models.MetricTemplate, bindings []models.MetricTemplateBinding, templateKeys map[string]struct{}) {
	for _, binding := range bindings {
		if !binding.Enabled {
			continue
		}
		key := diagnosticDefinitionKey(binding.DefinitionKey, "", binding.ID)
		for _, ref := range collectNamedStringValues(binding.Selector, "template_key") {
			if _, ok := templateKeys[ref]; !ok {
				b.addError("metric-template-bindings", key, "selector references missing template_key", map[string]any{"template_key": ref})
			}
		}
	}
	for _, template := range templates {
		if !template.Enabled {
			continue
		}
		key := diagnosticDefinitionKey(template.DefinitionKey, template.Name, template.ID)
		for _, ref := range collectNamedStringValues(template.Config, "template_key") {
			if _, ok := templateKeys[ref]; !ok {
				b.addError("metric-templates", key, "config references missing template_key", map[string]any{"template_key": ref})
			}
		}
	}
}

func (b *configDiagnosticsBuilder) validateVariableReferences(scope string, key string, value any, variableKeys map[string]struct{}) {
	refs := collectVariableReferenceKeys(value)
	for _, ref := range refs {
		if _, ok := variableKeys[ref]; !ok {
			b.addError(scope, key, "references missing platform variable", map[string]any{"variable_key": ref})
		}
	}
}

func collectVariableReferenceKeys(value any) []string {
	refs := map[string]struct{}{}
	collectVariableReferenceKeysInto(value, refs)
	return sortedMapKeys(refs)
}

func collectVariableReferenceKeysInto(value any, refs map[string]struct{}) {
	switch typed := value.(type) {
	case map[string]any:
		for key, raw := range typed {
			if isVariableReferenceField(key) {
				for _, ref := range stringValues(raw) {
					refs[ref] = struct{}{}
				}
			}
			collectVariableReferenceKeysInto(raw, refs)
		}
	case []any:
		for _, item := range typed {
			collectVariableReferenceKeysInto(item, refs)
		}
	}
}

func isVariableReferenceField(key string) bool {
	switch strings.TrimSpace(key) {
	case "variable_key", "target_variable", "source_variable", "identity_target_variable":
		return true
	default:
		return false
	}
}

func collectNamedStringValues(value any, targetKey string) []string {
	refs := map[string]struct{}{}
	collectNamedStringValuesInto(value, targetKey, refs)
	return sortedMapKeys(refs)
}

func collectNamedStringValuesInto(value any, targetKey string, refs map[string]struct{}) {
	switch typed := value.(type) {
	case map[string]any:
		for key, raw := range typed {
			if strings.TrimSpace(key) == targetKey {
				for _, ref := range stringValues(raw) {
					refs[ref] = struct{}{}
				}
			}
			collectNamedStringValuesInto(raw, targetKey, refs)
		}
	case []any:
		for _, item := range typed {
			collectNamedStringValuesInto(item, targetKey, refs)
		}
	}
}

func stringValues(value any) []string {
	switch typed := value.(type) {
	case string:
		if trimmed := strings.TrimSpace(typed); trimmed != "" && !strings.HasPrefix(trimmed, "$") {
			return []string{trimmed}
		}
	case []string:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if trimmed := strings.TrimSpace(item); trimmed != "" && !strings.HasPrefix(trimmed, "$") {
				values = append(values, trimmed)
			}
		}
		return values
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			values = append(values, stringValues(item)...)
		}
		return values
	}
	return nil
}

func sortedMapKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func diagnosticDefinitionKey(definitionKey string, fallback string, id uint) string {
	if value := strings.TrimSpace(definitionKey); value != "" {
		return value
	}
	if value := strings.TrimSpace(fallback); value != "" {
		return value
	}
	return fmt.Sprintf("id:%d", id)
}
