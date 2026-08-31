package api

import (
	"net/http"
	"sort"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type monitorSourceCatalogItem struct {
	Key                string   `json:"key"`
	Name               string   `json:"name"`
	Origin             string   `json:"origin"`
	SourceMode         string   `json:"source_mode"`
	Query              string   `json:"query"`
	DataSource         string   `json:"data_source"`
	ValueType          string   `json:"value_type"`
	Unit               string   `json:"unit"`
	RefreshSeconds     int      `json:"refresh_seconds"`
	RetentionSeconds   int      `json:"retention_seconds"`
	OutputFields       []string `json:"output_fields"`
	RuntimeType        string   `json:"runtime_type"`
	SourceVariableKey  string   `json:"source_variable_key,omitempty"`
	Enabled            bool     `json:"enabled"`
	Published          bool     `json:"published"`
	DefinitionID       uint     `json:"definition_id,omitempty"`
	PlatformVariableID uint     `json:"platform_variable_id,omitempty"`
	EquivalentKeys     []string `json:"equivalent_keys"`
	DuplicateQuery     bool     `json:"duplicate_query"`
	RuleSummary        string   `json:"rule_summary"`
}

// ListMonitorSourceCatalog provides one readable inventory for both the new
// monitor definitions and the existing Prometheus query rules. It is
// intentionally read-only: inventorying a rule never changes its runtime.
func ListMonitorSourceCatalog(c *gin.Context) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load existing query rules failed"})
		return
	}
	var definitions []models.MonitorDefinition
	if err := database.DB.Preload("DataSource").Preload("FieldMappings").Order("key").Find(&definitions).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load monitor definitions failed"})
		return
	}
	var variables []models.PlatformVariable
	if err := database.DB.Preload("DataSource").Where("definition_source = ?", platformVariableDefinitionSource).Order("key").Find(&variables).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load existing query rules failed"})
		return
	}
	items := buildMonitorSourceCatalog(definitions, variables, jobMonitoringTemplateViews())
	c.JSON(http.StatusOK, gin.H{
		"items":                  items,
		"total":                  len(items),
		"definition_count":       countMonitorSourceCatalogOrigin(items, "monitor_definition"),
		"existing_rule_count":    countMonitorSourceCatalogOrigin(items, "platform_variable"),
		"duplicate_query_groups": countMonitorSourceCatalogDuplicateGroups(items),
	})
}

func buildMonitorSourceCatalog(definitions []models.MonitorDefinition, variables []models.PlatformVariable, jobViews []JobMonitoringViewConfig) []monitorSourceCatalogItem {
	items := make([]monitorSourceCatalogItem, 0, len(definitions)+len(variables))
	for _, definition := range definitions {
		query, _ := monitorDefinitionQuery(definition)
		fields := make([]string, 0, len(definition.FieldMappings))
		for _, mapping := range definition.FieldMappings {
			fields = append(fields, mapping.FieldKey)
		}
		sort.Strings(fields)
		dataSource := definition.DataSource.Name
		if dataSource == "" {
			dataSource = definition.DataSource.DefinitionKey
		}
		items = append(items, monitorSourceCatalogItem{
			Key: definition.Key, Name: definition.Name, Origin: "monitor_definition", SourceMode: definition.SourceMode,
			Query: query, DataSource: dataSource, RefreshSeconds: definition.SampleInterval,
			RetentionSeconds: definition.RetentionSeconds, OutputFields: fields, Enabled: definition.Enabled,
			Published: definition.PublishedVersionID != nil, DefinitionID: definition.ID,
		})
	}
	for _, variable := range variables {
		query := strings.TrimSpace(configString(variable.Config, "query", ""))
		kind := platformVariableParameterKind(variable.Config)
		if query == "" || (kind != "metric_query" && variable.SourceType != "prometheus") {
			continue
		}
		dataSource := ""
		if variable.DataSource != nil {
			dataSource = variable.DataSource.Name
			if dataSource == "" {
				dataSource = variable.DataSource.DefinitionKey
			}
		}
		sourceVariableKey := strings.TrimSpace(configString(variable.Config, "source_variable_key", ""))
		sourceMode := "promql"
		if sourceVariableKey != "" {
			sourceMode = "shared_variable"
		}
		items = append(items, monitorSourceCatalogItem{
			Key: variable.Key, Name: variable.Name, Origin: "platform_variable", SourceMode: sourceMode,
			Query: query, DataSource: dataSource, ValueType: variable.ValueType, Unit: variable.Unit,
			RefreshSeconds: variable.RefreshSeconds, RetentionSeconds: variable.RetentionSeconds,
			OutputFields: monitorSourceCatalogVariableOutputs(variable, jobViews),
			RuntimeType:  configString(variable.Config, "runtime_type", ""), SourceVariableKey: sourceVariableKey, Enabled: variable.Enabled,
			Published: variable.Enabled, PlatformVariableID: variable.ID,
			RuleSummary: monitorSourceCatalogRuleSummary(variable),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Origin == items[j].Origin {
			return items[i].Key < items[j].Key
		}
		return items[i].Origin < items[j].Origin
	})
	annotateMonitorSourceCatalogDuplicates(items)
	return items
}

func monitorSourceCatalogVariableOutputs(variable models.PlatformVariable, jobViews []JobMonitoringViewConfig) []string {
	fields := map[string]struct{}{}
	if configString(variable.Config, "runtime_type", "") == "job_monitoring" {
		for _, view := range jobViews {
			for _, rule := range view.AggregationRules {
				if rule.InputVariable != variable.Key {
					continue
				}
				for _, action := range rule.Actions {
					if action.TargetVariable != "" {
						fields[action.TargetVariable] = struct{}{}
					}
				}
			}
		}
	} else {
		fields[variable.Key] = struct{}{}
	}
	result := make([]string, 0, len(fields))
	for field := range fields {
		result = append(result, field)
	}
	sort.Strings(result)
	return result
}

func monitorSourceCatalogRuleSummary(variable models.PlatformVariable) string {
	if rule, ok := configMap(variable.Config, "extract_rule"); ok && len(rule) > 0 {
		return platformVariableRuleSummary(rule)
	}
	if runtimeType := configString(variable.Config, "runtime_type", ""); runtimeType != "" {
		return "runtime=" + runtimeType + ", kind=" + configString(variable.Config, "kind", "")
	}
	return ""
}

func annotateMonitorSourceCatalogDuplicates(items []monitorSourceCatalogItem) {
	groups := map[string][]int{}
	for index, item := range items {
		if item.SourceMode == "shared_variable" {
			continue
		}
		if item.Origin != "" && (!item.Enabled || !item.Published) {
			continue
		}
		fingerprint := strings.Join(strings.Fields(item.Query), " ")
		if fingerprint != "" {
			groups[fingerprint] = append(groups[fingerprint], index)
		}
	}
	for _, indexes := range groups {
		if len(indexes) < 2 {
			continue
		}
		for _, index := range indexes {
			items[index].DuplicateQuery = true
			items[index].EquivalentKeys = []string{}
			for _, otherIndex := range indexes {
				if otherIndex != index {
					items[index].EquivalentKeys = append(items[index].EquivalentKeys, items[otherIndex].Key)
				}
			}
			sort.Strings(items[index].EquivalentKeys)
		}
	}
}

func countMonitorSourceCatalogOrigin(items []monitorSourceCatalogItem, origin string) int {
	count := 0
	for _, item := range items {
		if item.Origin == origin {
			count++
		}
	}
	return count
}

func countMonitorSourceCatalogDuplicateGroups(items []monitorSourceCatalogItem) int {
	groups := map[string]struct{}{}
	for _, item := range items {
		if item.DuplicateQuery {
			groups[strings.Join(strings.Fields(item.Query), " ")] = struct{}{}
		}
	}
	return len(groups)
}
