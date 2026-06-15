package api

import (
	"strings"
	"unicode"
)

func (b *configDiagnosticsBuilder) addError(scope string, key string, message string, detail map[string]any) {
	b.errors = append(b.errors, buildConfigDiagnosticItem("error", scope, key, message, detail))
}

func (b *configDiagnosticsBuilder) addWarning(scope string, key string, message string, detail map[string]any) {
	b.warnings = append(b.warnings, buildConfigDiagnosticItem("warning", scope, key, message, detail))
}

func buildConfigDiagnosticItem(level string, scope string, key string, message string, detail map[string]any) ConfigDiagnosticItem {
	category := diagnosticCategory(scope)
	code := diagnosticCode(category, message)
	module := diagnosticModule(scope)
	path := ""
	suggestion := diagnosticSuggestion(message)
	if detail != nil {
		if value, ok := detail["module"].(string); ok && strings.TrimSpace(value) != "" {
			module = strings.TrimSpace(value)
			delete(detail, "module")
		}
		if value, ok := detail["category"].(string); ok && strings.TrimSpace(value) != "" {
			category = strings.TrimSpace(value)
			delete(detail, "category")
		}
		if value, ok := detail["code"].(string); ok && strings.TrimSpace(value) != "" {
			code = strings.TrimSpace(value)
			delete(detail, "code")
		}
		if value, ok := detail["path"].(string); ok && strings.TrimSpace(value) != "" {
			path = strings.TrimSpace(value)
			delete(detail, "path")
		}
		if value, ok := detail["suggestion"].(string); ok && strings.TrimSpace(value) != "" {
			suggestion = strings.TrimSpace(value)
			delete(detail, "suggestion")
		}
		if len(detail) == 0 {
			detail = nil
		}
	}
	return ConfigDiagnosticItem{
		Level:      level,
		Module:     module,
		Category:   category,
		Code:       code,
		Scope:      scope,
		Key:        key,
		Path:       path,
		Message:    message,
		Suggestion: suggestion,
		Detail:     detail,
	}
}

func diagnosticModule(scope string) string {
	scope = strings.TrimSpace(scope)
	switch scope {
	case "datasources":
		return "datasources"
	case "metric-templates":
		return "metric_templates"
	case "metric-template-bindings":
		return "metric_template_bindings"
	case "platform-variables":
		return "platform_variables"
	case "alert-rules":
		return "alert_rules"
	case "alert-notifications", "alert-notification-channels", "alert-notification-policies":
		return "alert_notifications"
	case "projection":
		return "projection"
	default:
		return slugIdentifier(scope)
	}
}

func diagnosticCategory(scope string) string {
	switch scope {
	case "projection":
		return "projection"
	case "datasources":
		return "data_source"
	case "clusters":
		return "cluster"
	case "nodes":
		return "node"
	case "metric-templates":
		return "metric_template"
	case "metric-template-bindings":
		return "metric_template_binding"
	case "platform-variables":
		return "platform_parameter"
	case "alert-rules":
		return "alert_rule"
	default:
		return slugIdentifier(scope)
	}
}

func diagnosticCode(category string, message string) string {
	code := slugIdentifier(message)
	if category == "" {
		return code
	}
	return category + "." + code
}

func slugIdentifier(value string) string {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" {
		return "unknown"
	}
	var builder strings.Builder
	lastUnderscore := false
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			builder.WriteRune(r)
			lastUnderscore = false
			continue
		}
		if !lastUnderscore {
			builder.WriteByte('_')
			lastUnderscore = true
		}
	}
	result := strings.Trim(builder.String(), "_")
	if result == "" {
		return "unknown"
	}
	return result
}

func diagnosticSuggestion(message string) string {
	switch {
	case strings.Contains(message, "definition_key is required"):
		return "为该配置补充稳定的 key，并重新同步配置投影。"
	case strings.Contains(message, "duplicate"):
		return "确保同一配置类型下 key 唯一，合并或重命名重复配置。"
	case strings.Contains(message, "name is required"):
		return "在配置文件中补充 name，便于展示、审计和诊断定位。"
	case strings.Contains(message, "type is required"):
		return "在配置文件中补充 type，并确认该类型已被当前平台支持。"
	case strings.Contains(message, "url is required"):
		return "为数据源配置补充 url。"
	case strings.Contains(message, "not bound to any cluster"):
		return "如果该数据源需要参与监控或发现，请在配置中绑定至少一个集群。"
	case strings.Contains(message, "references missing platform variable"):
		return "补齐被引用的平台参数，或修正当前配置中的 variable_key。"
	case strings.Contains(message, "references missing template_key"):
		return "补齐被引用的监控模板，或修正 template_key。"
	case strings.Contains(message, "schema is invalid"):
		return "按平台参数 schema 补齐 parameter_kind、parameter_role、source_kind、runtime_type、subject_type 和 availability。"
	case strings.Contains(message, "platform parameter diagnostic field is missing"):
		return "补充该字段可完善配置血缘、预览或专项诊断；不影响基础保存和投影。"
	case strings.Contains(message, "metric_query requires config.query"):
		return "为 metric_query 参数补充 config.query。"
	case strings.Contains(message, "metric_query requires config.runtime_type"):
		return "为 metric_query 参数补充 config.runtime_type。"
	case strings.Contains(message, "metric_query requires config.subject_type"):
		return "为 metric_query 参数补充 config.subject_type。"
	case strings.Contains(message, "metric_query kind has no platform-variable aggregation_rule"):
		return "如果该查询用于作业对象聚合，请在作业监控模板 aggregation_rules 或平台参数中声明对应处理规则。"
	case strings.Contains(message, "metric_query kind has no aggregation_rule"):
		return "为该 kind 增加对应的 aggregation_rule，或调整 metric_query.kind。"
	case strings.Contains(message, "metric_query requires identity"):
		return "为作业监控查询补充 config.identity，声明如何从 Prometheus labels 提取 job.id。"
	case strings.Contains(message, "aggregation action required field is missing"):
		return "按 action 类型补齐 target、target_variable、label、value 等必填字段。"
	case strings.Contains(message, "aggregation_rule requires non-empty actions"):
		return "为 aggregation_rule 配置 actions，声明样本如何写入对象字段或平台参数。"
	case strings.Contains(message, "object_identity requires"):
		return "按对象身份参数模型补齐 field、generated_by 和 input_selector。"
	case strings.Contains(message, "object_field should declare config.generated_by"):
		return "补充 generated_by，说明该字段由哪个查询、聚合动作或派生规则生成。"
	case strings.Contains(message, "derived input references missing"):
		return "补齐 derived 输入参数，或修正 inputs 中的 key。"
	case strings.Contains(message, "enabled alert rule has neither query nor variable reference"):
		return "为告警规则配置 query 或绑定平台参数。"
	default:
		return ""
	}
}
