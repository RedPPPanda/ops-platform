package api

import (
	"encoding/json"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func jobIdentityInputLineage(variable models.PlatformVariable) []PlatformVariableLineageItem {
	generatedBy, ok := configMap(variable.Config, "generated_by")
	if !ok {
		return nil
	}
	selector, _ := configMap(generatedBy, "input_selector")
	target := configString(selector, "identity_target_variable", "")
	if target == "" {
		return nil
	}
	query := database.DB.Where("definition_source = ? AND enabled = ?", platformVariableDefinitionSource, true)
	if parameterKind := configString(selector, "parameter_kind", ""); parameterKind != "" {
		query = query.Where("config->>'parameter_kind' = ?", parameterKind)
	}
	if runtimeType := configString(selector, "runtime_type", ""); runtimeType != "" {
		query = query.Where("config->>'runtime_type' = ?", runtimeType)
	}
	if sourceKind := configString(selector, "source_kind", ""); sourceKind != "" {
		query = query.Where("config->>'source_kind' = ?", sourceKind)
	}
	if subjectType := configString(selector, "subject_type", ""); subjectType != "" {
		query = query.Where("config->>'subject_type' = ? OR scope_type = ?", subjectType, subjectType)
	}
	var inputs []models.PlatformVariable
	if err := query.
		Where("config->'identity'->>'target_variable' = ?", target).
		Order("priority ASC, id ASC").
		Find(&inputs).Error; err != nil {
		return nil
	}
	items := make([]PlatformVariableLineageItem, 0, len(inputs))
	for _, input := range inputs {
		items = append(items, PlatformVariableLineageItem{
			Stage:       "identity_input_query",
			Title:       defaultString(input.Name, input.Key),
			VariableKey: input.Key,
			Kind:        configString(input.Config, "kind", ""),
			Query:       configString(input.Config, "query", ""),
			Description: "该查询参数匹配 identity selector，并从 Prometheus 样本 labels 中提取 " + target + "。",
		})
	}
	return items
}

func generatedByActionLineage(variable models.PlatformVariable) []PlatformVariableLineageItem {
	generatedBy, ok := configMap(variable.Config, "generated_by")
	if !ok {
		return nil
	}
	actions, ok := generatedBy["actions"].([]any)
	if !ok || len(actions) == 0 {
		return nil
	}
	items := make([]PlatformVariableLineageItem, 0, len(actions))
	for _, raw := range actions {
		action, ok := jsonMap(raw)
		if !ok {
			continue
		}
		variableKey := configText(action, "variable_key")
		if variableKey == "" {
			continue
		}
		items = append(items, PlatformVariableLineageItem{
			Stage:       "generated_by_action",
			Title:       configText(action, "op"),
			VariableKey: variableKey,
			Field:       configText(action, "target"),
			Query:       platformVariableRuleSummary(models.JSONB(action)),
			Description: "该来源由参数配置里的 generated_by.actions 显式声明。",
		})
	}
	return items
}

func jobAggregationRuleLineage(kind string) *PlatformVariableLineageItem {
	if kind == "" {
		return nil
	}
	var variable models.PlatformVariable
	if err := database.DB.
		Where("definition_source = ? AND enabled = ?", platformVariableDefinitionSource, true).
		Where("config->>'parameter_kind' = ?", "aggregation_rule").
		Where("config->>'runtime_type' = ?", "job_monitoring").
		Where("config->>'kind' = ?", kind).
		Order("priority ASC, id ASC").
		First(&variable).Error; err != nil {
		return nil
	}
	return &PlatformVariableLineageItem{
		Stage:       "job_aggregation_rule",
		Title:       defaultString(variable.Name, kind),
		VariableKey: variable.Key,
		Kind:        kind,
		Query:       jobAggregationRuleSummary(variable.Config["actions"]),
		Description: defaultString(variable.Description, "作业监控模板通过该配置规则把同 kind 的查询样本合并到作业对象。"),
	}
}

func jobAggregationRuleSummary(raw any) string {
	return jobAggregationActionsSummary(parseJobMonitoringAggregationActions(raw))
}

func jobAggregationActionsSummary(actions []JobMonitoringAggregationAction) string {
	if len(actions) == 0 {
		return ""
	}
	if bytes, err := json.Marshal(actions); err == nil {
		return string(bytes)
	}
	return ""
}
