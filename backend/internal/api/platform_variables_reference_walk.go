package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/models"
)

func walkPlatformVariableReferences(value any, variableKey string, path string, parentKey string, add func(path string, relationType string)) {
	switch typed := value.(type) {
	case models.JSONB:
		walkPlatformVariableReferences(map[string]any(typed), variableKey, path, parentKey, add)
	case map[string]any:
		for key, child := range typed {
			childPath := key
			if path != "" {
				childPath = path + "." + key
			}
			walkPlatformVariableReferences(child, variableKey, childPath, key, add)
		}
	case []any:
		for i, child := range typed {
			childPath := fmt.Sprintf("[%d]", i)
			if path != "" {
				childPath = fmt.Sprintf("%s[%d]", path, i)
			}
			walkPlatformVariableReferences(child, variableKey, childPath, parentKey, add)
		}
	case string:
		if platformVariableStringReferences(typed, variableKey, path, parentKey) {
			add(path, platformVariableReferenceRelation(parentKey, path))
		}
	}
}

func platformVariableStringReferences(value string, variableKey string, path string, parentKey string) bool {
	text := strings.TrimSpace(value)
	if text == "" || variableKey == "" {
		return false
	}
	if text == variableKey && platformVariableReferenceField(parentKey, path) {
		return true
	}
	if strings.Contains(text, "{{"+variableKey+"}}") || strings.Contains(text, "${"+variableKey+"}") {
		return true
	}
	return false
}

func platformVariableReferenceField(parentKey string, path string) bool {
	key := strings.ToLower(parentKey)
	switch key {
	case "variable_key", "variablekey", "variable", "target_variable", "targetvariable", "source_variable_key", "sourcevariablekey", "input_variable_key", "inputvariablekey":
		return true
	case "key":
		return strings.Contains(path, "inputs[") || strings.Contains(path, "dependencies[") || strings.Contains(path, "variables[")
	default:
		return strings.HasSuffix(key, "_variable_key") || strings.HasSuffix(key, "variablekey") || strings.HasSuffix(key, "_variable")
	}
}

func platformVariableReferenceRelation(parentKey string, path string) string {
	key := strings.ToLower(parentKey)
	switch {
	case strings.Contains(path, "inputs["):
		return "variable_input"
	case strings.Contains(path, "tooltip"):
		return "tooltip_template"
	case strings.Contains(path, "blocks[") || strings.Contains(path, "panels[") || strings.Contains(path, "tables["):
		return "display_block"
	case key == "variable_key" || key == "target_variable" || strings.HasSuffix(key, "_variable_key") || strings.HasSuffix(key, "variablekey") || strings.HasSuffix(key, "_variable"):
		return "variable_key"
	default:
		return "template_reference"
	}
}
