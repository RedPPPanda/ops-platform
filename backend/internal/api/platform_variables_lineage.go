package api

import (
	"encoding/json"
	"strings"

	"ops-platform/backend/internal/models"
)

func platformVariableLineage(variable models.PlatformVariable) []PlatformVariableLineageItem {
	schema := platformVariableSchemaFor(variable)
	switch schema.RuntimeType {
	case "job_monitoring":
		return jobMonitoringVariableLineage(variable)
	case "node_health":
		return []PlatformVariableLineageItem{
			{
				Stage:       "node_table_query",
				Title:       "节点健康列查询",
				Field:       configString(variable.Config, "field", ""),
				Query:       configString(variable.Config, "query", ""),
				Description: "节点健康页按模板列查询 Prometheus，按 instance 合并到节点行后，再从 field 指定的列读取变量值。",
			},
		}
	case "promql":
		lineage := []PlatformVariableLineageItem{}
		if sourceKey := strings.TrimSpace(configString(variable.Config, "source_variable_key", "")); sourceKey != "" {
			lineage = append(lineage, PlatformVariableLineageItem{
				Stage:       "shared_promql_source",
				Title:       "共享 PromQL 来源",
				VariableKey: sourceKey,
				Description: "查询和数据源取自该平台变量；当前变量继续使用自己的稳定键、提取规则和历史策略。",
			})
		}
		lineage = append(lineage,
			PlatformVariableLineageItem{
				Stage:       "promql_query",
				Title:       "直接 PromQL 查询",
				Query:       configString(variable.Config, "query", ""),
				Description: "平台直接执行该 PromQL，并按返回标签生成样本对象。",
			},
		)
		if rule, ok := configMap(variable.Config, "extract_rule"); ok && len(rule) > 0 {
			lineage = append(lineage, PlatformVariableLineageItem{
				Stage:       "extract_rule",
				Title:       "样本提取规则",
				Query:       platformVariableRuleSummary(rule),
				Description: "按 extract_rule 将 Prometheus 的 labels/value/timestamp 转换成平台变量样本。",
			})
		}
		return lineage
	case "transform":
		lineage := []PlatformVariableLineageItem{}
		for _, input := range transformRuleInputs(variable.Config) {
			lineage = append(lineage, PlatformVariableLineageItem{
				Stage:       "transform_input",
				Title:       input.Alias,
				VariableKey: input.Key,
				Description: "转换变量输入样本，表达式和模板通过 alias 引用该输入值。",
			})
		}
		if rule, ok := configMap(variable.Config, "transform_rule"); ok && len(rule) > 0 {
			lineage = append(lineage, PlatformVariableLineageItem{
				Stage:       "transform_rule",
				Title:       "转换规则",
				Query:       platformVariableRuleSummary(rule),
				Description: "按 transform_rule 对输入变量样本分组、过滤、计算，并生成新的平台变量样本。",
			})
		}
		return lineage
	case "datasource":
		return []PlatformVariableLineageItem{
			{
				Stage:       "datasource_rule",
				Title:       defaultString(variable.Name, variable.Key),
				VariableKey: variable.Key,
				Query:       configString(variable.Config, "query", ""),
				Description: "这是数据源发现或同步规则变量。数据源相关任务读取该变量配置生成实际查询，并把结果写入资产或缓存。",
			},
		}
	case "scheduler":
		return []PlatformVariableLineageItem{
			{
				Stage:       "scheduler_rule",
				Title:       defaultString(variable.Name, variable.Key),
				VariableKey: variable.Key,
				Query:       platformVariableRuleSummary(variable.Config),
				Description: "这是调度器规则变量。作业监控、告警和后台任务可引用该变量，统一使用平台维护的调度判断规则。",
			},
		}
	default:
		return nil
	}
}

func platformVariableRuleSummary(rule models.JSONB) string {
	bytes, err := json.Marshal(rule)
	if err != nil {
		return ""
	}
	return string(bytes)
}

func jobMonitoringVariableLineage(variable models.PlatformVariable) []PlatformVariableLineageItem {
	field := configString(variable.Config, "field", "")
	parameterKind := platformVariableParameterKind(variable.Config)
	lineage := []PlatformVariableLineageItem{}
	if platformVariableParameterRole(variable.Config) == "identity" {
		lineage = append(lineage, PlatformVariableLineageItem{
			Stage:       "object_identity",
			Title:       defaultString(variable.Name, variable.Key),
			VariableKey: variable.Key,
			Field:       field,
			Query:       jobMonitoringTemplateIdentitySummary(variable.Key),
			Description: "这是对象身份参数。它不直接执行单条 PromQL，而是由作业监控模板 identity_rules 显式声明哪些查询变量可以从 labels 中提取对象主键。",
		})
		lineage = append(lineage, jobMonitoringIdentityInputLineage(variable.Key)...)
		return lineage
	}
	if parameterKind == "metric_query" {
		lineage = append(lineage, PlatformVariableLineageItem{
			Stage:       "job_query",
			Title:       defaultString(variable.Name, variable.Key),
			VariableKey: variable.Key,
			Kind:        configString(variable.Config, "kind", ""),
			Query:       configString(variable.Config, "query", ""),
			Description: "这是作业聚合的输入查询。作业监控模板 execution_plan 决定是否执行它，identity_rules 决定如何提取对象主键，aggregation_rules 决定样本写入哪些作业变量。",
		})
		lineage = append(lineage, jobMonitoringExecutionPlanLineage(variable.Key)...)
		lineage = append(lineage, jobMonitoringAggregationRuleLineage(variable.Key)...)
		return lineage
	}
	if parameterKind == "aggregation_rule" {
		lineage = append(lineage, PlatformVariableLineageItem{
			Stage:       "job_aggregation_rule",
			Title:       defaultString(variable.Name, variable.Key),
			VariableKey: variable.Key,
			Kind:        configString(variable.Config, "kind", ""),
			Query:       jobAggregationRuleSummary(variable.Config["actions"]),
			Description: "这是作业聚合规则变量。作业监控模板通过 variable_key 引用它，用 actions 声明查询样本如何生成作业平台变量；target 仍作为当前内部聚合对象的执行落点。",
		})
		return lineage
	}
	if parameterKind == "object_field" || field != "" {
		lineage = append(lineage, PlatformVariableLineageItem{
			Stage:       "job_table_field",
			Title:       "读取作业明细字段",
			Field:       field,
			Query:       jobMonitoringTemplateFieldSummary(variable.Key, field),
			Description: "该参数不单独查询 Prometheus，而是由作业监控模板的 aggregation_rules、derived_fields、finalize_rules 或 fields 显式生成并展示。",
		})
		lineage = append(lineage, jobMonitoringFieldProducerLineage(variable.Key, field)...)
		return lineage
	}
	return lineage
}

func jobMonitoringTemplateViews() []JobMonitoringViewConfig {
	items, err := loadMetricTemplateConfigFiles()
	if err != nil {
		return nil
	}
	views := make([]JobMonitoringViewConfig, 0, len(items))
	for _, item := range items {
		if !item.Enabled || item.Type != "job_panel" {
			continue
		}
		config := configObjectFromJSONB(ensureJSONB(item.Config), "job_monitoring")
		if len(config) == 0 {
			continue
		}
		view := parseJobMonitoringViewConfig(config)
		views = append(views, view)
	}
	return views
}

func jobMonitoringTemplateIdentitySummary(variableKey string) string {
	for _, view := range jobMonitoringTemplateViews() {
		for _, rule := range view.IdentityRules {
			if rule.TargetVariable == variableKey {
				return platformVariableRuleSummary(models.JSONB{
					"target_variable": rule.TargetVariable,
					"target_field":    rule.TargetField,
					"inputs":          rule.Inputs,
				})
			}
		}
	}
	return ""
}

func jobMonitoringIdentityInputLineage(variableKey string) []PlatformVariableLineageItem {
	items := []PlatformVariableLineageItem{}
	for _, view := range jobMonitoringTemplateViews() {
		queries := jobMonitoringQueryByVariableKey(view.Queries)
		for _, rule := range view.IdentityRules {
			if rule.TargetVariable != variableKey {
				continue
			}
			for _, input := range rule.Inputs {
				query := queries[input.VariableKey]
				items = append(items, PlatformVariableLineageItem{
					Stage:       "identity_input_query",
					Title:       defaultString(query.Title, input.VariableKey),
					VariableKey: input.VariableKey,
					Kind:        query.Kind,
					Field:       rule.TargetField,
					Query:       platformVariableRuleSummary(models.JSONB{"value_from": input.ValueFrom, "label_candidates": input.LabelCandidates}),
					Description: "该查询变量由 identity_rules 引用，从 Prometheus 样本 labels 中提取 " + variableKey + "。",
				})
			}
		}
	}
	return items
}

func jobMonitoringExecutionPlanLineage(variableKey string) []PlatformVariableLineageItem {
	items := []PlatformVariableLineageItem{}
	for _, view := range jobMonitoringTemplateViews() {
		for _, query := range view.ExecutionPlan.Queries {
			if query.VariableKey != variableKey {
				continue
			}
			items = append(items, PlatformVariableLineageItem{
				Stage:       "execution_plan",
				Title:       "作业监控执行计划",
				VariableKey: variableKey,
				Query:       platformVariableRuleSummary(models.JSONB{"required": query.Required, "enabled": query.Enabled, "order": query.Order, "merge": view.ExecutionPlan.Merge}),
				Description: "模板 execution_plan 显式声明该查询变量是否执行、是否必需、执行顺序以及合并策略。",
			})
		}
	}
	return items
}

func jobMonitoringAggregationRuleLineage(inputVariable string) []PlatformVariableLineageItem {
	items := []PlatformVariableLineageItem{}
	for _, view := range jobMonitoringTemplateViews() {
		for _, rule := range view.AggregationRules {
			if rule.InputVariable != inputVariable {
				continue
			}
			items = append(items, PlatformVariableLineageItem{
				Stage:       "job_aggregation_rule",
				Title:       defaultString(rule.Title, rule.Kind),
				VariableKey: inputVariable,
				Kind:        rule.Kind,
				Query:       jobAggregationActionsSummary(rule.Actions),
				Description: "模板 aggregation_rules 显式声明该查询样本如何写入作业对象字段和 job.* 平台变量。",
			})
		}
	}
	return items
}

func jobMonitoringTemplateFieldSummary(variableKey string, field string) string {
	for _, view := range jobMonitoringTemplateViews() {
		for _, item := range view.Fields {
			if item.VariableKey == variableKey || item.Key == variableKey || item.Field == field {
				return platformVariableRuleSummary(models.JSONB{
					"field":           item.Field,
					"formatter":       item.Formatter,
					"sort_expression": item.SortExpression,
					"fallback_fields": item.FallbackFields,
				})
			}
		}
	}
	return ""
}

func jobMonitoringFieldProducerLineage(variableKey string, field string) []PlatformVariableLineageItem {
	items := []PlatformVariableLineageItem{}
	for _, view := range jobMonitoringTemplateViews() {
		for _, rule := range view.AggregationRules {
			for _, action := range rule.Actions {
				if action.TargetVariable == variableKey || action.Target == field {
					items = append(items, PlatformVariableLineageItem{
						Stage:       "aggregation_action",
						Title:       action.Op,
						VariableKey: rule.InputVariable,
						Kind:        rule.Kind,
						Field:       action.Target,
						Query:       platformVariableRuleSummary(models.JSONB{"op": action.Op, "target": action.Target, "target_variable": action.TargetVariable, "label": action.Label, "labels": action.Labels, "value": action.Value, "device_mapping": action.DeviceMapping, "require_valid_state": action.RequireValidState}),
						Description: "模板 aggregation_rules 中的 action 会写入该字段或变量。",
					})
				}
			}
		}
		for _, derived := range view.DerivedFields {
			if derived.VariableKey == variableKey || derived.Key == field {
				items = append(items, PlatformVariableLineageItem{
					Stage:       "derived_field",
					Title:       defaultString(derived.Title, derived.Key),
					VariableKey: derived.VariableKey,
					Field:       derived.Key,
					Query:       platformVariableRuleSummary(models.JSONB{"type": derived.Type, "expression": derived.Expression, "template": derived.Template, "default_value": derived.DefaultValue, "rules": derived.Rules}),
					Description: "模板 derived_fields 会根据表达式、模板或条件规则生成该变量。",
				})
			}
		}
		for _, rule := range view.FinalizeRules {
			if rule.TargetVariable == variableKey || rule.SourceField == field {
				items = append(items, PlatformVariableLineageItem{
					Stage:       "finalize_rule",
					Title:       "最终写回",
					VariableKey: rule.TargetVariable,
					Field:       rule.SourceField,
					Query:       platformVariableRuleSummary(models.JSONB{"target_variable": rule.TargetVariable, "source_field": rule.SourceField, "skip_empty": rule.SkipEmpty}),
					Description: "模板 finalize_rules 会在聚合结束后把对象字段写回变量值。",
				})
			}
		}
	}
	return items
}

func jobMonitoringQueryByVariableKey(queries []JobMonitoringQuery) map[string]JobMonitoringQuery {
	result := map[string]JobMonitoringQuery{}
	for _, query := range queries {
		if query.VariableKey != "" {
			result[query.VariableKey] = query
		}
	}
	return result
}

func mapConfigValue(value any) models.JSONB {
	switch typed := value.(type) {
	case models.JSONB:
		return typed
	case map[string]any:
		return models.JSONB(typed)
	default:
		return models.JSONB{}
	}
}

func platformVariableParameterRole(config models.JSONB) string {
	return strings.TrimSpace(configString(config, "parameter_role", ""))
}

func platformVariableParameterKind(config models.JSONB) string {
	return strings.TrimSpace(configString(config, "parameter_kind", ""))
}
