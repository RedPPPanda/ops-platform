package api

import (
	"strings"

	"ops-platform/backend/internal/models"
)

func (b *configDiagnosticsBuilder) validateJobMonitoringVariables(items []models.PlatformVariable, templates []models.MetricTemplate, variableKeys map[string]struct{}, variablesByKey map[string]models.PlatformVariable) {
	metricQueriesByKind := map[string][]models.PlatformVariable{}
	aggregationRulesByKind := map[string]models.PlatformVariable{}
	templateAggregationRulesByKind := jobMonitoringTemplateAggregationRuleKinds(templates)
	objectFieldsByField := map[string][]models.PlatformVariable{}
	objectFieldsByKey := map[string]models.PlatformVariable{}

	for _, item := range items {
		if !item.Enabled || configString(item.Config, "runtime_type", "") != "job_monitoring" || configString(item.Config, "subject_type", "") != "job" {
			continue
		}
		switch configString(item.Config, "parameter_kind", "") {
		case "metric_query":
			if kind := configString(item.Config, "kind", ""); kind != "" {
				metricQueriesByKind[kind] = append(metricQueriesByKind[kind], item)
			}
			b.validateJobMetricQueryIdentity(item, variableKeys)
		case "aggregation_rule":
			if kind := configString(item.Config, "kind", ""); kind != "" {
				if existing, ok := aggregationRulesByKind[kind]; ok {
					b.addError("platform-variables", item.Key, "duplicate job_monitoring aggregation_rule kind", map[string]any{"path": "config.kind", "kind": kind, "existing_variable_key": existing.Key})
				}
				aggregationRulesByKind[kind] = item
			}
		case "object_field", "object_identity":
			field := configString(item.Config, "field", "")
			if field != "" {
				objectFieldsByField[field] = append(objectFieldsByField[field], item)
			}
			objectFieldsByKey[item.Key] = item
		}
	}

	for kind, queries := range metricQueriesByKind {
		if _, ok := aggregationRulesByKind[kind]; !ok {
			if _, ok := templateAggregationRulesByKind[kind]; ok {
				continue
			}
			for _, query := range queries {
				b.addWarning("platform-variables", query.Key, "job_monitoring metric_query kind has no platform-variable aggregation_rule", map[string]any{"path": "config.kind", "kind": kind})
			}
		}
	}

	for kind, rule := range aggregationRulesByKind {
		actions := parseJobMonitoringAggregationActions(rule.Config["actions"])
		if len(actions) == 0 {
			b.addError("platform-variables", rule.Key, "job_monitoring aggregation_rule requires non-empty actions", map[string]any{"path": "config.actions", "kind": kind})
		}
		if _, ok := metricQueriesByKind[kind]; !ok {
			b.addWarning("platform-variables", rule.Key, "job_monitoring aggregation_rule has no matching metric_query kind", map[string]any{"path": "config.kind", "kind": kind})
		}
		for _, action := range actions {
			b.validateJobAggregationAction(rule, action, variableKeys, objectFieldsByField)
		}
	}

	for _, item := range items {
		if !item.Enabled || configString(item.Config, "runtime_type", "") != "job_monitoring" || configString(item.Config, "subject_type", "") != "job" {
			continue
		}
		switch configString(item.Config, "parameter_kind", "") {
		case "object_identity":
			b.validateJobObjectIdentity(item, metricQueriesByKind, variablesByKey)
		case "object_field":
			b.validateJobObjectField(item, objectFieldsByKey)
		case "derived":
			if configString(item.Config, "parameter_role", "") != "support" {
				b.validateJobDerivedVariable(item, variableKeys)
			}
		}
	}
}

func jobMonitoringTemplateAggregationRuleKinds(templates []models.MetricTemplate) map[string]struct{} {
	result := map[string]struct{}{}
	for _, template := range templates {
		if !template.Enabled {
			continue
		}
		jobConfig := configObjectFromJSONB(template.Config, "job_monitoring")
		for _, rule := range parseJobMonitoringAggregationRules(jobConfig["aggregation_rules"]) {
			if kind := strings.TrimSpace(rule.Kind); kind != "" {
				result[kind] = struct{}{}
			}
		}
	}
	return result
}

func (b *configDiagnosticsBuilder) validateJobAggregationAction(rule models.PlatformVariable, action JobMonitoringAggregationAction, variableKeys map[string]struct{}, objectFieldsByField map[string][]models.PlatformVariable) {
	if strings.TrimSpace(action.Op) == "" {
		b.addError("platform-variables", rule.Key, "aggregation action requires op", map[string]any{"path": "config.actions[].op"})
		return
	}
	spec, ok := jobAggregationActionRegistry[strings.TrimSpace(action.Op)]
	if !ok {
		b.addError("platform-variables", rule.Key, "aggregation action op is unsupported", map[string]any{"path": "config.actions[].op", "op": action.Op})
		return
	}
	for _, field := range spec.required {
		if !jobAggregationDiagnosticActionFieldConfigured(action, field) {
			b.addError("platform-variables", rule.Key, "aggregation action required field is missing", map[string]any{"path": "config.actions[]." + field, "op": action.Op, "field": field})
		}
	}
	if strings.TrimSpace(action.TargetVariable) != "" {
		if _, ok := variableKeys[action.TargetVariable]; !ok {
			b.addError("platform-variables", rule.Key, "aggregation action target_variable references missing platform variable", map[string]any{"path": "config.actions[].target_variable", "target_variable": action.TargetVariable, "op": action.Op})
		}
	}
	if strings.TrimSpace(action.Target) != "" {
		if _, ok := objectFieldsByField[action.Target]; !ok {
			b.addWarning("platform-variables", rule.Key, "aggregation action target has no object_field variable", map[string]any{"path": "config.actions[].target", "target": action.Target, "op": action.Op})
		}
	}
}

func jobAggregationDiagnosticActionFieldConfigured(action JobMonitoringAggregationAction, field string) bool {
	switch field {
	case "target":
		return strings.TrimSpace(action.Target) != ""
	case "target_variable":
		return strings.TrimSpace(action.TargetVariable) != ""
	case "label":
		return strings.TrimSpace(action.Label) != ""
	case "labels":
		return len(action.Labels) > 0
	case "value":
		return strings.TrimSpace(action.Value) != ""
	case "operator":
		return strings.TrimSpace(action.Operator) != ""
	case "device_mapping":
		return strings.TrimSpace(action.DeviceMapping) != ""
	default:
		return true
	}
}

func (b *configDiagnosticsBuilder) validateJobMetricQueryIdentity(item models.PlatformVariable, variableKeys map[string]struct{}) {
	identity, ok := configMap(item.Config, "identity")
	if !ok {
		b.addError("platform-variables", item.Key, "job_monitoring metric_query requires identity", map[string]any{"path": "config.identity"})
		return
	}
	target := configString(identity, "target_variable", "")
	if target == "" {
		b.addError("platform-variables", item.Key, "job_monitoring metric_query identity requires target_variable", map[string]any{"path": "config.identity.target_variable"})
	} else if _, ok := variableKeys[target]; !ok {
		b.addError("platform-variables", item.Key, "job_monitoring metric_query identity target_variable references missing platform variable", map[string]any{"path": "config.identity.target_variable", "target_variable": target})
	}
	if len(configStringList(identity, "labels")) == 0 {
		b.addError("platform-variables", item.Key, "job_monitoring metric_query identity requires labels", map[string]any{"path": "config.identity.labels"})
	}
}

func (b *configDiagnosticsBuilder) validateJobObjectIdentity(item models.PlatformVariable, metricQueriesByKind map[string][]models.PlatformVariable, variablesByKey map[string]models.PlatformVariable) {
	if configString(item.Config, "field", "") == "" {
		b.addError("platform-variables", item.Key, "job_monitoring object_identity requires config.field", map[string]any{"path": "config.field"})
	}
	generatedBy, ok := configMap(item.Config, "generated_by")
	if !ok {
		return
	}
	selector, ok := configMap(generatedBy, "input_selector")
	if !ok {
		b.addError("platform-variables", item.Key, "object_identity generated_by requires input_selector", map[string]any{"path": "config.generated_by.input_selector"})
		return
	}
	target := configString(selector, "identity_target_variable", "")
	if target == "" {
		b.addError("platform-variables", item.Key, "object_identity input_selector requires identity_target_variable", map[string]any{"path": "config.generated_by.input_selector.identity_target_variable"})
		return
	}
	if target != item.Key {
		b.addWarning("platform-variables", item.Key, "object_identity input_selector target differs from variable key", map[string]any{"path": "config.generated_by.input_selector.identity_target_variable", "identity_target_variable": target})
	}
	if _, ok := variablesByKey[target]; !ok {
		b.addError("platform-variables", item.Key, "object_identity input_selector target variable is missing", map[string]any{"path": "config.generated_by.input_selector.identity_target_variable", "identity_target_variable": target})
		return
	}
	if !jobIdentitySelectorHasMatchingQuery(selector, metricQueriesByKind, target) {
		b.addError("platform-variables", item.Key, "object_identity selector matches no metric_query identity source", map[string]any{"path": "config.generated_by.input_selector", "identity_target_variable": target})
	}
}

func jobIdentitySelectorHasMatchingQuery(selector models.JSONB, metricQueriesByKind map[string][]models.PlatformVariable, target string) bool {
	for _, queries := range metricQueriesByKind {
		for _, query := range queries {
			if selectorValue := configString(selector, "parameter_kind", ""); selectorValue != "" && selectorValue != configString(query.Config, "parameter_kind", "") {
				continue
			}
			if selectorValue := configString(selector, "runtime_type", ""); selectorValue != "" && selectorValue != configString(query.Config, "runtime_type", "") {
				continue
			}
			if selectorValue := configString(selector, "source_kind", ""); selectorValue != "" && selectorValue != configString(query.Config, "source_kind", "") {
				continue
			}
			if selectorValue := configString(selector, "subject_type", ""); selectorValue != "" && selectorValue != configString(query.Config, "subject_type", "") {
				continue
			}
			identity, ok := configMap(query.Config, "identity")
			if !ok || configString(identity, "target_variable", "") != target {
				continue
			}
			return true
		}
	}
	return false
}

func (b *configDiagnosticsBuilder) validateJobObjectField(item models.PlatformVariable, objectFieldsByKey map[string]models.PlatformVariable) {
	if configString(item.Config, "field", "") == "" {
		b.addError("platform-variables", item.Key, "job_monitoring object_field requires config.field", map[string]any{"path": "config.field"})
	}
	if _, ok := configMap(item.Config, "generated_by"); !ok {
		b.addWarning("platform-variables", item.Key, "job_monitoring object_field should declare config.generated_by for lineage", map[string]any{"path": "config.generated_by"})
	}
	if variableKey := configString(mapConfigValue(item.Config["generated_by"]), "variable_key", ""); variableKey != "" {
		if _, ok := objectFieldsByKey[variableKey]; !ok {
			b.addError("platform-variables", item.Key, "object_field generated_by variable_key references missing object field", map[string]any{"path": "config.generated_by.variable_key", "variable_key": variableKey})
		}
	}
}

func (b *configDiagnosticsBuilder) validateJobDerivedVariable(item models.PlatformVariable, variableKeys map[string]struct{}) {
	if configString(item.Config, "field", "") == "" {
		b.addError("platform-variables", item.Key, "job_monitoring derived variable requires config.field", map[string]any{"path": "config.field"})
	}
	for _, ref := range collectVariableReferenceKeys(item.Config["inputs"]) {
		if _, ok := variableKeys[ref]; !ok {
			b.addError("platform-variables", item.Key, "derived input references missing platform variable", map[string]any{"path": "config.inputs", "variable_key": ref})
		}
	}
}
