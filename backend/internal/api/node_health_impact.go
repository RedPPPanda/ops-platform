package api

import (
	"net/http"
	"sort"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type nodeHealthImpactBinding struct {
	BindingID  uint         `json:"binding_id"`
	BindingKey string       `json:"binding_key"`
	TargetType string       `json:"target_type"`
	TargetKey  string       `json:"target_key"`
	Priority   int          `json:"priority"`
	Enabled    bool         `json:"enabled"`
	Selector   models.JSONB `json:"selector,omitempty"`
}

type nodeHealthImpactColumn struct {
	Key                    string   `json:"key"`
	Title                  string   `json:"title"`
	Type                   string   `json:"type"`
	Unit                   string   `json:"unit,omitempty"`
	VariableKey            string   `json:"variable_key,omitempty"`
	StableField            string   `json:"stable_field,omitempty"`
	SourceKind             string   `json:"source_kind"`
	Source                 string   `json:"source,omitempty"`
	Query                  string   `json:"query,omitempty"`
	RuntimeStages          []string `json:"runtime_stages"`
	MigrationStatus        string   `json:"migration_status"`
	RequiresConsumerSwitch bool     `json:"requires_consumer_switch"`
}

type nodeHealthImpactTemplate struct {
	TemplateID             uint                      `json:"template_id"`
	TemplateKey            string                    `json:"template_key"`
	TemplateName           string                    `json:"template_name"`
	Enabled                bool                      `json:"enabled"`
	Bindings               []nodeHealthImpactBinding `json:"bindings"`
	Columns                []nodeHealthImpactColumn  `json:"columns"`
	VariableBackedColumns  int                       `json:"variable_backed_columns"`
	DirectQueryColumns     int                       `json:"direct_query_columns"`
	RuntimeSourceColumns   int                       `json:"runtime_source_columns"`
	InvalidColumns         int                       `json:"invalid_columns"`
	RequiresConsumerSwitch bool                      `json:"requires_consumer_switch"`
}

type nodeHealthImpactVariable struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	StableField string `json:"stable_field,omitempty"`
	Query       string `json:"query,omitempty"`
	Enabled     bool   `json:"enabled"`
}

type nodeHealthImpactResponse struct {
	Mode                     string                     `json:"mode"`
	RuntimeEffect            string                     `json:"runtime_effect"`
	Templates                []nodeHealthImpactTemplate `json:"templates"`
	CandidateVariables       []nodeHealthImpactVariable `json:"candidate_variables"`
	UnusedVariables          []nodeHealthImpactVariable `json:"unused_variables"`
	TotalTemplates           int                        `json:"total_templates"`
	EnabledTemplates         int                        `json:"enabled_templates"`
	ActiveBindings           int                        `json:"active_bindings"`
	TotalColumns             int                        `json:"total_columns"`
	VariableBackedColumns    int                        `json:"variable_backed_columns"`
	DirectQueryColumns       int                        `json:"direct_query_columns"`
	RuntimeSourceColumns     int                        `json:"runtime_source_columns"`
	InvalidColumns           int                        `json:"invalid_columns"`
	CandidateVariablesTotal  int                        `json:"candidate_variables_total"`
	UnusedVariablesTotal     int                        `json:"unused_variables_total"`
	TemplatesRequiringSwitch int                        `json:"templates_requiring_consumer_switch"`
	ColumnsRequiringSwitch   int                        `json:"columns_requiring_consumer_switch"`
}

// GetNodeHealthImpact exposes the configured node-health consumer graph.
// It does not execute PromQL, populate caches, or change monitoring state.
func GetNodeHealthImpact(c *gin.Context) {
	if err := syncMetricTemplateConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template binding config failed"})
		return
	}
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variable config failed"})
		return
	}

	var templates []models.MetricTemplate
	if err := database.DB.Where("definition_source = ? AND type = ?", metricTemplateDefinitionSource, "node_health_table").Order("id").Find(&templates).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node health templates failed"})
		return
	}
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Preload("Cluster").Preload("Node").Where("definition_source = ?", metricTemplateBindingDefinitionSource).Order("priority, id").Find(&bindings).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node health bindings failed"})
		return
	}
	var variables []models.PlatformVariable
	if err := database.DB.Where("definition_source = ?", platformVariableDefinitionSource).Order("priority, id").Find(&variables).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variables failed"})
		return
	}

	c.JSON(http.StatusOK, buildNodeHealthImpact(templates, bindings, variables))
}

func buildNodeHealthImpact(templates []models.MetricTemplate, bindings []models.MetricTemplateBinding, variables []models.PlatformVariable) nodeHealthImpactResponse {
	variableByKey := map[string]models.PlatformVariable{}
	nodeVariables := []models.PlatformVariable{}
	for _, variable := range variables {
		variableByKey[variable.Key] = variable
		if strings.TrimSpace(configString(variable.Config, "runtime_type", "")) == "node_health" {
			nodeVariables = append(nodeVariables, variable)
		}
	}

	bindingsByTemplate := map[uint][]nodeHealthImpactBinding{}
	for _, binding := range bindings {
		bindingsByTemplate[binding.TemplateID] = append(bindingsByTemplate[binding.TemplateID], nodeHealthImpactBinding{
			BindingID: binding.ID, BindingKey: binding.DefinitionKey, TargetType: binding.TargetType,
			TargetKey: nodeHealthBindingTargetKey(binding), Priority: binding.Priority, Enabled: binding.Enabled, Selector: binding.Selector,
		})
	}

	response := nodeHealthImpactResponse{Mode: "read_only_impact_audit", RuntimeEffect: "read_only", Templates: []nodeHealthImpactTemplate{}, CandidateVariables: []nodeHealthImpactVariable{}, UnusedVariables: []nodeHealthImpactVariable{}}
	usedVariables := map[string]struct{}{}
	for _, template := range templates {
		item := nodeHealthImpactTemplate{
			TemplateID: template.ID, TemplateKey: template.DefinitionKey, TemplateName: template.Name, Enabled: template.Enabled,
			Bindings: bindingsByTemplate[template.ID], Columns: []nodeHealthImpactColumn{},
		}
		if template.Enabled {
			response.EnabledTemplates++
		}
		for _, binding := range item.Bindings {
			if binding.Enabled && template.Enabled {
				response.ActiveBindings++
			}
		}
		for _, columnMap := range nodeHealthRawColumns(template.Config) {
			column := buildNodeHealthImpactColumn(columnMap, variableByKey)
			if column.VariableKey != "" {
				usedVariables[column.VariableKey] = struct{}{}
			}
			switch column.SourceKind {
			case "platform_variable":
				item.VariableBackedColumns++
			case "direct_promql":
				item.DirectQueryColumns++
			case "runtime_source":
				item.RuntimeSourceColumns++
			default:
				item.InvalidColumns++
			}
			if column.RequiresConsumerSwitch {
				item.RequiresConsumerSwitch = true
				response.ColumnsRequiringSwitch++
			}
			item.Columns = append(item.Columns, column)
		}
		if item.RequiresConsumerSwitch {
			response.TemplatesRequiringSwitch++
		}
		response.TotalColumns += len(item.Columns)
		response.VariableBackedColumns += item.VariableBackedColumns
		response.DirectQueryColumns += item.DirectQueryColumns
		response.RuntimeSourceColumns += item.RuntimeSourceColumns
		response.InvalidColumns += item.InvalidColumns
		response.Templates = append(response.Templates, item)
	}
	response.TotalTemplates = len(response.Templates)

	for _, variable := range nodeVariables {
		if configString(variable.Config, "migration_group", "") == nodeHealthSchedulerMigrationGroup {
			response.CandidateVariables = append(response.CandidateVariables, nodeHealthImpactVariable{
				Key: variable.Key, Name: variable.Name, StableField: configString(variable.Config, "field", ""),
				Query: configString(variable.Config, "query", ""), Enabled: variable.Enabled,
			})
			continue
		}
		if _, used := usedVariables[variable.Key]; used {
			continue
		}
		response.UnusedVariables = append(response.UnusedVariables, nodeHealthImpactVariable{
			Key: variable.Key, Name: variable.Name, StableField: configString(variable.Config, "field", ""),
			Query: configString(variable.Config, "query", ""), Enabled: variable.Enabled,
		})
	}
	sort.Slice(response.CandidateVariables, func(i, j int) bool { return response.CandidateVariables[i].Key < response.CandidateVariables[j].Key })
	sort.Slice(response.UnusedVariables, func(i, j int) bool { return response.UnusedVariables[i].Key < response.UnusedVariables[j].Key })
	response.CandidateVariablesTotal = len(response.CandidateVariables)
	response.UnusedVariablesTotal = len(response.UnusedVariables)
	return response
}

func nodeHealthRawColumns(config models.JSONB) []models.JSONB {
	result := []models.JSONB{}
	for _, key := range []string{"columns", "node_table_columns"} {
		values, ok := config[key].([]any)
		if !ok {
			continue
		}
		for _, value := range values {
			if item, ok := jsonMap(value); ok {
				result = append(result, models.JSONB(item))
			}
		}
	}
	return result
}

func buildNodeHealthImpactColumn(column models.JSONB, variableByKey map[string]models.PlatformVariable) nodeHealthImpactColumn {
	item := nodeHealthImpactColumn{
		Key: strings.TrimSpace(configString(column, "key", "")), Title: strings.TrimSpace(configString(column, "title", "")),
		Type: strings.TrimSpace(configString(column, "type", "")), Unit: strings.TrimSpace(configString(column, "unit", "")),
		VariableKey: strings.TrimSpace(configString(column, "variable_key", "")), Source: strings.TrimSpace(configString(column, "source", "")),
		Query: strings.TrimSpace(configString(column, "query", "")), RuntimeStages: []string{"metric_template_binding", "node_health_table"},
	}
	if item.Title == "" {
		item.Title = item.Key
	}
	if item.VariableKey != "" {
		variable, exists := variableByKey[item.VariableKey]
		if !exists {
			item.SourceKind = "missing_variable"
			item.MigrationStatus = "missing_platform_variable"
			item.RequiresConsumerSwitch = true
			return item
		}
		item.StableField = strings.TrimSpace(configString(variable.Config, "field", ""))
		item.Query = strings.TrimSpace(configString(variable.Config, "query", ""))
		if variable.Name != "" {
			item.Title = variable.Name
		}
		if variable.Unit != "" {
			item.Unit = variable.Unit
		}
		item.RuntimeStages = append(item.RuntimeStages, "platform_variable_resolution", "prometheus_query", "redis_table_cache")
		if strings.TrimSpace(configString(variable.Config, "runtime_type", "")) != "node_health" {
			item.SourceKind = "incompatible_variable"
			item.MigrationStatus = "variable_runtime_type_mismatch"
			item.RequiresConsumerSwitch = true
		} else if item.Query == "" {
			item.SourceKind = "invalid_variable"
			item.MigrationStatus = "platform_variable_query_missing"
			item.RequiresConsumerSwitch = true
		} else {
			item.SourceKind = "platform_variable"
			item.MigrationStatus = "platform_variable_backed"
		}
		return item
	}
	if item.Source != "" {
		item.SourceKind = "runtime_source"
		item.MigrationStatus = "runtime_owned_source"
		if item.Source == "job_current" {
			item.RuntimeStages = append(item.RuntimeStages, "job_currents")
		}
		return item
	}
	if item.Query != "" {
		item.SourceKind = "direct_promql"
		item.MigrationStatus = "direct_query_requires_variable_binding"
		item.RequiresConsumerSwitch = true
		item.RuntimeStages = append(item.RuntimeStages, "prometheus_query", "redis_table_cache")
		return item
	}
	item.SourceKind = "unresolved"
	item.MigrationStatus = "column_source_missing"
	item.RequiresConsumerSwitch = true
	return item
}

func nodeHealthBindingTargetKey(binding models.MetricTemplateBinding) string {
	switch binding.TargetType {
	case "cluster":
		if binding.Cluster != nil {
			return binding.Cluster.Code
		}
	case "node":
		if binding.Node != nil {
			return binding.Node.Hostname
		}
	case "role":
		return binding.Role
	case "label":
		return "selector"
	case "global":
		return "global"
	}
	return ""
}
