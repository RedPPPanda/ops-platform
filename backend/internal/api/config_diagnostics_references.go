package api

import (
	"fmt"
	"sort"
	"strings"

	"ops-platform/backend/internal/models"
)

func (b *configDiagnosticsBuilder) validateTemplateKeyReferences(templates []models.MetricTemplate, bindings []models.MetricTemplateBinding, templateKeys map[string]struct{}) {
	b.validateBindingTemplateKeyReferences(bindings, templateKeys)
	b.validateTemplateConfigReferences(templates, templateKeys)
}

func (b *configDiagnosticsBuilder) validateBindingTemplateKeyReferences(bindings []models.MetricTemplateBinding, templateKeys map[string]struct{}) {
	for _, binding := range bindings {
		if !binding.Enabled {
			continue
		}
		key := diagnosticDefinitionKey(binding.DefinitionKey, "", binding.ID)
		for _, ref := range collectNamedStringValues(binding.Selector, "template_key") {
			if _, ok := templateKeys[ref]; !ok {
				b.addError("metric-template-bindings", key, "selector references missing template_key", map[string]any{"path": "selector.template_key", "template_key": ref})
			}
		}
	}
}

func (b *configDiagnosticsBuilder) validateTemplateConfigReferences(templates []models.MetricTemplate, templateKeys map[string]struct{}) {
	for _, template := range templates {
		if !template.Enabled {
			continue
		}
		key := diagnosticDefinitionKey(template.DefinitionKey, template.Name, template.ID)
		for _, ref := range collectNamedStringValues(template.Config, "template_key") {
			if _, ok := templateKeys[ref]; !ok {
				b.addError("metric-templates", key, "config references missing template_key", map[string]any{"path": "config.template_key", "template_key": ref})
			}
		}
	}
}

func (b *configDiagnosticsBuilder) validateVariableReferences(scope string, key string, value any, variableKeys map[string]struct{}) {
	refs := collectVariableReferenceKeys(value)
	for _, ref := range refs {
		if _, ok := variableKeys[ref]; !ok {
			b.addError(scope, key, "references missing platform variable", map[string]any{"path": "config", "variable_key": ref})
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
	case models.JSONB:
		collectVariableReferenceKeysInto(map[string]any(typed), refs)
	case map[string]any:
		for key, raw := range typed {
			if isVariableReferenceField(key) || isVariableInputKeyField(key, raw) {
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
	case "variable_key", "target_variable", "source_variable", "source_variable_key", "input_variable_key", "identity_target_variable":
		return true
	default:
		key = strings.TrimSpace(key)
		return strings.HasSuffix(key, "_variable_key") || strings.HasSuffix(key, "variablekey")
	}
}

func isVariableInputKeyField(key string, value any) bool {
	if strings.TrimSpace(key) != "key" {
		return false
	}
	switch typed := value.(type) {
	case string:
		return strings.Contains(strings.TrimSpace(typed), ".")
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
	case models.JSONB:
		collectNamedStringValuesInto(map[string]any(typed), targetKey, refs)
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
