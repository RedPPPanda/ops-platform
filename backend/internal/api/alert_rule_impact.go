package api

import (
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

var alertVariableExpressionIdentifier = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_.]*`)

type alertRuleImpactSampleStatus struct {
	Count            int64      `json:"count"`
	LatestObservedAt *time.Time `json:"latest_observed_at,omitempty"`
}

type alertRuleImpactItem struct {
	RuleID                  uint                        `json:"rule_id"`
	RuleKey                 string                      `json:"rule_key"`
	RuleName                string                      `json:"rule_name"`
	RuleType                string                      `json:"rule_type"`
	Enabled                 bool                        `json:"enabled"`
	DirectVariable          string                      `json:"direct_variable,omitempty"`
	Variables               []string                    `json:"variables,omitempty"`
	StableFields            []string                    `json:"stable_fields,omitempty"`
	DerivedVariables        []string                    `json:"derived_variables,omitempty"`
	MonitorDefinitions      []string                    `json:"monitor_definitions,omitempty"`
	RuntimeStages           []string                    `json:"runtime_stages,omitempty"`
	LegacyProducerVariables []string                    `json:"legacy_producer_variables,omitempty"`
	MigrationStatus         string                      `json:"migration_status"`
	RequiresConsumerSwitch  bool                        `json:"requires_consumer_switch"`
	SampleStatus            alertRuleImpactSampleStatus `json:"sample_status"`
}

// GetAlertRuleImpact exposes a read-only, transitive view of alert consumers.
// It does not evaluate rules, update rule state, or dispatch notifications.
func GetAlertRuleImpact(c *gin.Context) {
	if err := syncAlertRuleConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rule config failed"})
		return
	}
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variable config failed"})
		return
	}

	var variables []models.PlatformVariable
	if err := database.DB.Where("definition_source = ?", platformVariableDefinitionSource).Order("priority, id").Find(&variables).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variables failed"})
		return
	}
	byKey, byField := alertImpactVariableIndexes(variables)

	var rules []models.AlertRule
	if err := database.DB.Preload("Variable").Where("definition_source = ?", alertRuleDefinitionSource).Order("priority, id").Find(&rules).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rules failed"})
		return
	}

	items := make([]alertRuleImpactItem, 0, len(rules))
	jobRules, legacyRules, switchRules := 0, 0, 0
	for _, rule := range rules {
		item := buildAlertRuleImpact(rule, byKey, byField)
		if item.DirectVariable != "" {
			item.SampleStatus = alertRuleImpactLatestSampleStatus(rule.VariableID)
		}
		if len(item.StableFields) > 0 || rule.RuleType == "job_idle_window" {
			jobRules++
		}
		if len(item.LegacyProducerVariables) > 0 {
			legacyRules++
		}
		if item.RequiresConsumerSwitch {
			switchRules++
		}
		items = append(items, item)
	}
	c.JSON(http.StatusOK, gin.H{
		"mode": "read_only_impact_audit", "runtime_effect": "read_only",
		"items": items, "total": len(items), "job_related_rules": jobRules,
		"legacy_dependency_rules": legacyRules, "rules_requiring_consumer_switch": switchRules,
	})
}

func alertImpactVariableIndexes(variables []models.PlatformVariable) (map[string]models.PlatformVariable, map[string]string) {
	byKey := map[string]models.PlatformVariable{}
	byField := map[string]string{}
	for _, variable := range variables {
		byKey[variable.Key] = variable
		field := strings.TrimSpace(configString(variable.Config, "field", ""))
		if field != "" {
			if _, exists := byField[field]; !exists {
				byField[field] = variable.Key
			}
		}
	}
	return byKey, byField
}

func buildAlertRuleImpact(rule models.AlertRule, byKey map[string]models.PlatformVariable, byField map[string]string) alertRuleImpactItem {
	item := alertRuleImpactItem{RuleID: rule.ID, RuleKey: rule.Key, RuleName: rule.Name, RuleType: rule.RuleType, Enabled: rule.Enabled}
	roots := []string{}
	if rule.Variable != nil {
		item.DirectVariable = rule.Variable.Key
		roots = append(roots, rule.Variable.Key)
	}
	if rule.RuleType == "job_idle_window" {
		roots = append(roots, "job.health", "job.elapsed_seconds", "job.nodes")
		item.RuntimeStages = append(item.RuntimeStages, "job_currents", "job_history_samples")
	}

	variables, stable, derived, definitions, stages, legacy := alertImpactResolveVariables(roots, byKey, byField)
	item.Variables = variables
	item.StableFields = stable
	item.DerivedVariables = derived
	item.MonitorDefinitions = definitions
	item.RuntimeStages = sortedUniqueStrings(append(item.RuntimeStages, stages...))
	item.LegacyProducerVariables = legacy
	switch {
	case len(stable) == 0 && rule.RuleType != "job_idle_window":
		item.MigrationStatus = "unrelated_to_job_field_migration"
	case len(legacy) > 0:
		item.MigrationStatus = "legacy_writer_dependency"
		item.RequiresConsumerSwitch = true
	case rule.RuleType == "job_idle_window":
		item.MigrationStatus = "archive_derived_from_stable_job_projection"
	default:
		item.MigrationStatus = "stable_projection_and_runtime_derived"
	}
	return item
}

func alertImpactResolveVariables(roots []string, byKey map[string]models.PlatformVariable, byField map[string]string) ([]string, []string, []string, []string, []string, []string) {
	queue := append([]string(nil), roots...)
	seen := map[string]struct{}{}
	stable, derived, definitions, stages, legacy := []string{}, []string{}, []string{}, []string{}, []string{}
	for len(queue) > 0 {
		key := strings.TrimSpace(queue[0])
		queue = queue[1:]
		if key == "" {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		variable, exists := byKey[key]
		if !exists {
			if strings.HasPrefix(key, "job.") {
				stable = append(stable, key)
			}
			continue
		}
		if strings.HasPrefix(variable.Key, "job.") {
			stable = append(stable, variable.Key)
		}
		generatedBy := configObjectFromJSONB(variable.Config, "generated_by")
		producerType := strings.TrimSpace(configString(generatedBy, "type", ""))
		switch producerType {
		case "monitor_definition":
			if definitionKey := strings.TrimSpace(configString(generatedBy, "definition_key", "")); definitionKey != "" {
				definitions = append(definitions, definitionKey)
			}
		case "derived_field":
			derived = append(derived, variable.Key)
			stages = append(stages, "job_monitoring_derived_field")
		case "aggregation_actions":
			legacy = append(legacy, variable.Key)
		case "aggregation_postprocess":
			stages = append(stages, "job_monitoring_aggregation_postprocess")
		}
		for _, dependency := range alertImpactVariableDependencies(variable, generatedBy, byField) {
			queue = append(queue, dependency)
		}
	}
	variables := make([]string, 0, len(seen))
	for key := range seen {
		variables = append(variables, key)
	}
	return sortedUniqueStrings(variables), sortedUniqueStrings(stable), sortedUniqueStrings(derived), sortedUniqueStrings(definitions), sortedUniqueStrings(stages), sortedUniqueStrings(legacy)
}

func alertImpactVariableDependencies(variable models.PlatformVariable, generatedBy models.JSONB, byField map[string]string) []string {
	fields := []string{}
	for _, identifier := range alertVariableExpressionIdentifier.FindAllString(configString(variable.Config, "expression", ""), -1) {
		fields = append(fields, identifier)
	}
	alertImpactCollectRuleFields(variable.Config["rules"], &fields)
	dependencies := []string{}
	for _, field := range fields {
		if key := byField[strings.TrimSpace(field)]; key != "" && key != variable.Key {
			dependencies = append(dependencies, key)
		}
	}
	for _, input := range configStringList(generatedBy, "inputs") {
		dependencies = append(dependencies, input)
	}
	return sortedUniqueStrings(dependencies)
}

func alertImpactCollectRuleFields(value any, fields *[]string) {
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			alertImpactCollectRuleFields(item, fields)
		}
	case map[string]any:
		if field := strings.TrimSpace(valueToString(typed["field"])); field != "" {
			*fields = append(*fields, field)
		}
		for _, item := range typed {
			alertImpactCollectRuleFields(item, fields)
		}
	case models.JSONB:
		alertImpactCollectRuleFields(map[string]any(typed), fields)
	}
}

func alertRuleImpactLatestSampleStatus(variableID *uint) alertRuleImpactSampleStatus {
	result := alertRuleImpactSampleStatus{}
	if variableID == nil {
		return result
	}
	row := struct {
		Count            int64
		LatestObservedAt *time.Time
	}{}
	_ = database.DB.Model(&models.PlatformVariableLatestSample{}).
		Select("COUNT(*) AS count, MAX(observed_at) AS latest_observed_at").
		Where("variable_id = ?", *variableID).Scan(&row).Error
	result.Count = row.Count
	result.LatestObservedAt = row.LatestObservedAt
	return result
}

func sortedUniqueStrings(values []string) []string {
	unique := map[string]struct{}{}
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			unique[value] = struct{}{}
		}
	}
	result := make([]string, 0, len(unique))
	for value := range unique {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
