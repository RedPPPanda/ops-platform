package api

import (
	"strconv"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func parseJobMonitoringExecutionPlan(raw any) JobMonitoringExecutionPlan {
	item, ok := jsonMap(raw)
	if !ok {
		return JobMonitoringExecutionPlan{}
	}
	merge, _ := configMap(item, "merge")
	return JobMonitoringExecutionPlan{
		SubjectType:      configString(item, "subject_type", ""),
		IdentityVariable: configString(item, "identity_variable", ""),
		Merge: JobMonitoringMergeConfig{
			Strategy: configString(merge, "strategy", ""),
		},
		Queries: parseJobMonitoringPlanQueries(item["queries"]),
	}
}

func parseJobMonitoringPlanQueries(raw any) []JobMonitoringPlanQuery {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	queries := make([]JobMonitoringPlanQuery, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		variableKey := configString(item, "variable_key", "")
		if variableKey == "" {
			continue
		}
		queries = append(queries, JobMonitoringPlanQuery{
			VariableKey: variableKey,
			Required:    configBool(item, "required", false),
			Enabled:     configBool(item, "enabled", true),
			Order:       configInt(item, "order", 0),
		})
	}
	return queries
}

func parseJobMonitoringIdentityRules(raw any) []JobMonitoringIdentityRule {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	rules := make([]JobMonitoringIdentityRule, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		rule := JobMonitoringIdentityRule{
			TargetVariable: configString(item, "target_variable", ""),
			TargetField:    configString(item, "target_field", ""),
			Inputs:         parseJobMonitoringIdentityRuleInputs(item["inputs"]),
		}
		if rule.TargetVariable != "" && len(rule.Inputs) > 0 {
			rules = append(rules, rule)
		}
	}
	return rules
}

func parseJobMonitoringIdentityRuleInputs(raw any) []JobMonitoringIdentityRuleInput {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	inputs := make([]JobMonitoringIdentityRuleInput, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		variableKey := configString(item, "variable_key", "")
		labels := configStringList(item, "label_candidates")
		if variableKey == "" || len(labels) == 0 {
			continue
		}
		inputs = append(inputs, JobMonitoringIdentityRuleInput{
			VariableKey:     variableKey,
			ValueFrom:       defaultString(configString(item, "value_from", ""), "labels"),
			LabelCandidates: labels,
		})
	}
	return inputs
}

func parseJobMonitoringExecutionQueries(planQueries []JobMonitoringPlanQuery, identityRules []JobMonitoringIdentityRule) []JobMonitoringQuery {
	if len(planQueries) == 0 {
		return nil
	}
	variablesByKey := map[string]jobMonitoringQueryVariable{}
	for _, item := range jobMonitoringQueryVariables() {
		if item.VariableKey != "" {
			variablesByKey[item.VariableKey] = item
		}
	}
	identitiesByVariable := jobMonitoringIdentityRulesByInput(identityRules)
	queries := make([]JobMonitoringQuery, 0, len(planQueries))
	for _, planQuery := range planQueries {
		if !planQuery.Enabled {
			continue
		}
		variable, ok := variablesByKey[planQuery.VariableKey]
		if !ok || variable.Kind == "" || variable.Query == "" {
			continue
		}
		query := JobMonitoringQuery{
			Kind:        variable.Kind,
			VariableKey: variable.VariableKey,
			Title:       variable.Title,
			Query:       variable.Query,
			Enabled:     true,
			Description: variable.Description,
		}
		if identity, ok := identitiesByVariable[planQuery.VariableKey]; ok {
			query.Identity = identity
		}
		queries = append(queries, query)
	}
	return queries
}

func jobMonitoringIdentityRulesByInput(rules []JobMonitoringIdentityRule) map[string]JobMonitoringIdentityConfig {
	result := map[string]JobMonitoringIdentityConfig{}
	for _, rule := range rules {
		for _, input := range rule.Inputs {
			if strings.TrimSpace(input.VariableKey) == "" {
				continue
			}
			result[input.VariableKey] = JobMonitoringIdentityConfig{
				TargetVariable: rule.TargetVariable,
				SubjectType:    "job",
				ValueFrom:      defaultString(input.ValueFrom, "labels"),
				Labels:         input.LabelCandidates,
			}
		}
	}
	return result
}

type jobMonitoringQueryVariable struct {
	Kind        string
	VariableKey string
	Title       string
	Query       string
	Description string
	Identity    JobMonitoringIdentityConfig
	Order       int
}

func resolveJobMonitoringQueryConfig(variableKey string) jobMonitoringQueryVariable {
	variableKey = strings.TrimSpace(variableKey)
	if variableKey != "" {
		if item, ok := jobMonitoringQueryVariableByKey(variableKey); ok {
			return item
		}
	}
	return jobMonitoringQueryVariable{}
}

func jobMonitoringQueryVariableByKey(key string) (jobMonitoringQueryVariable, bool) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return jobMonitoringQueryVariable{}, false
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND enabled = ? AND key = ?", platformVariableDefinitionSource, true, key).First(&variable).Error; err != nil {
		return jobMonitoringQueryVariable{}, false
	}
	item := jobMonitoringQueryVariableFromPlatformVariable(variable)
	return item, item.Kind != "" && item.Query != ""
}

func jobMonitoringQueryVariableFromPlatformVariable(variable models.PlatformVariable) jobMonitoringQueryVariable {
	return jobMonitoringQueryVariable{
		Kind:        configString(variable.Config, "kind", ""),
		VariableKey: variable.Key,
		Title:       defaultString(variable.Name, configString(variable.Config, "title", "")),
		Query:       configString(variable.Config, "query", ""),
		Description: defaultString(variable.Description, configString(variable.Config, "description", "")),
		Identity:    jobMonitoringIdentityConfigFromConfig(variable.Config["identity"]),
		Order:       configInt(variable.Config, "display_order", variable.Priority),
	}
}

func jobMonitoringIdentityConfigFromConfig(raw any) JobMonitoringIdentityConfig {
	item, ok := jsonMap(raw)
	if !ok {
		return JobMonitoringIdentityConfig{}
	}
	return JobMonitoringIdentityConfig{
		TargetVariable: configText(item, "target_variable"),
		SubjectType:    configText(item, "subject_type"),
		ValueFrom:      configText(item, "value_from"),
		Labels:         configTextList(item, "labels"),
	}
}

func jobMonitoringQueryVariables() []jobMonitoringQueryVariable {
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterKind: "metric_query",
		RuntimeType:   "job_monitoring",
		SourceKind:    "variable",
		SubjectType:   "job",
	})
	items := make([]jobMonitoringQueryVariable, 0, len(variables))
	for _, variable := range variables {
		item := jobMonitoringQueryVariableFromPlatformVariable(variable)
		if item.Kind == "" || item.Query == "" {
			continue
		}
		items = append(items, item)
	}
	return items
}

func jobMonitoringAggregationRuleVariables() []JobMonitoringAggregationRule {
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterKind: "aggregation_rule",
		ParameterRole: "rule",
		RuntimeType:   "job_monitoring",
		SourceKind:    "variable",
		SubjectType:   "job",
	})
	rules := make([]JobMonitoringAggregationRule, 0, len(variables))
	for _, variable := range variables {
		kind := configString(variable.Config, "kind", "")
		actions := parseJobMonitoringAggregationActions(variable.Config["actions"])
		if kind == "" || len(actions) == 0 {
			continue
		}
		rules = append(rules, JobMonitoringAggregationRule{
			Kind:        kind,
			VariableKey: variable.Key,
			Title:       defaultString(variable.Name, configString(variable.Config, "title", "")),
			Description: defaultString(variable.Description, configString(variable.Config, "description", "")),
			Actions:     actions,
		})
	}
	return rules
}

// resolveJobMonitoringAggregationRules keeps the template responsible for
// wiring query variables to metric kinds, while sourcing the business actions
// from published platform variables. A template action remains the compatible
// fallback when its corresponding platform variable is absent or disabled.
func resolveJobMonitoringAggregationRules(templateRules, variableRules []JobMonitoringAggregationRule) []JobMonitoringAggregationRule {
	variablesByKind := make(map[string]JobMonitoringAggregationRule, len(variableRules))
	for _, rule := range variableRules {
		if kind := strings.TrimSpace(rule.Kind); kind != "" && len(rule.Actions) > 0 {
			variablesByKind[kind] = rule
		}
	}
	resolved := make([]JobMonitoringAggregationRule, 0, len(templateRules))
	for _, templateRule := range templateRules {
		variableRule, ok := variablesByKind[strings.TrimSpace(templateRule.Kind)]
		if !ok {
			resolved = append(resolved, templateRule)
			continue
		}
		templateRule.VariableKey = variableRule.VariableKey
		templateRule.Actions = variableRule.Actions
		if variableRule.Title != "" {
			templateRule.Title = variableRule.Title
		}
		if variableRule.Description != "" {
			templateRule.Description = variableRule.Description
		}
		resolved = append(resolved, templateRule)
	}
	return resolved
}

type platformVariableSelector struct {
	ParameterKind string
	ParameterRole string
	RuntimeType   string
	SourceKind    string
	SubjectType   string
	DerivedField  *bool
}

func jobMonitoringVariablesBySchema(selector platformVariableSelector) []models.PlatformVariable {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return nil
	}
	query := database.DB.Where("definition_source = ? AND enabled = ?", platformVariableDefinitionSource, true)
	if value := strings.TrimSpace(selector.ParameterKind); value != "" {
		query = query.Where("config->>'parameter_kind' = ?", value)
	}
	if value := strings.TrimSpace(selector.ParameterRole); value != "" {
		query = query.Where("config->>'parameter_role' = ?", value)
	}
	if value := strings.TrimSpace(selector.RuntimeType); value != "" {
		query = query.Where("config->>'runtime_type' = ?", value)
	}
	if value := strings.TrimSpace(selector.SourceKind); value != "" {
		query = query.Where("config->>'source_kind' = ?", value)
	}
	if value := strings.TrimSpace(selector.SubjectType); value != "" {
		query = query.Where("config->>'subject_type' = ? OR scope_type = ?", value, value)
	}
	if selector.DerivedField != nil {
		query = query.Where("config->>'derived_field' = ?", strconv.FormatBool(*selector.DerivedField))
	}
	var variables []models.PlatformVariable
	err := query.Order("(config->>'display_order')::int ASC, priority ASC, id ASC").Find(&variables).Error
	if err != nil {
		return nil
	}
	return variables
}
