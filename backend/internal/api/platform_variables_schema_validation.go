package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/models"
)

func validatePlatformParameterSchema(config models.JSONB) error {
	parameterKind := strings.TrimSpace(configString(config, "parameter_kind", ""))
	if !validPlatformParameterKind(parameterKind) {
		return fmt.Errorf("unsupported parameter_kind")
	}
	parameterRole := strings.TrimSpace(configString(config, "parameter_role", ""))
	if !validPlatformParameterRole(parameterRole) {
		return fmt.Errorf("unsupported parameter_role")
	}
	sourceKind := strings.TrimSpace(configString(config, "source_kind", ""))
	if sourceKind != "prometheus" && sourceKind != "variable" {
		return fmt.Errorf("unsupported source_kind")
	}
	runtimeType := strings.TrimSpace(configString(config, "runtime_type", ""))
	if !validPlatformParameterRuntimeType(runtimeType) {
		return fmt.Errorf("unsupported runtime_type")
	}
	if sourceKind == "prometheus" && runtimeType != "promql" {
		return fmt.Errorf("runtime_type must be promql when source_kind is prometheus")
	}
	if sourceKind == "variable" && runtimeType == "promql" {
		return fmt.Errorf("runtime_type promql requires source_kind prometheus")
	}
	if strings.TrimSpace(configString(config, "subject_type", "")) == "" {
		return fmt.Errorf("subject_type is required")
	}
	availability, ok := configMap(config, "availability")
	if !ok {
		return fmt.Errorf("availability is required")
	}
	scope := strings.TrimSpace(configString(availability, "scope", ""))
	if !validPlatformParameterAvailabilityScope(scope) {
		return fmt.Errorf("unsupported availability.scope")
	}
	visibility := strings.TrimSpace(configString(availability, "visibility", ""))
	if !validPlatformParameterAvailabilityVisibility(visibility) {
		return fmt.Errorf("unsupported availability.visibility")
	}
	callableRaw, ok := availability["callable"]
	if !ok {
		return fmt.Errorf("availability.callable is required")
	}
	callable, ok := callableRaw.(bool)
	if !ok {
		return fmt.Errorf("availability.callable must be boolean")
	}
	contexts, ok := availability["contexts"].([]any)
	if !ok {
		return fmt.Errorf("availability.contexts is required")
	}
	if callable && len(contexts) == 0 {
		return fmt.Errorf("availability.contexts is required when callable is true")
	}
	for _, context := range contexts {
		if strings.TrimSpace(fmt.Sprint(context)) == "" {
			return fmt.Errorf("availability.contexts contains empty value")
		}
	}
	if err := validatePlatformParameterKindSchema(config); err != nil {
		return err
	}
	return nil
}

func validatePlatformParameterKindSchema(config models.JSONB) error {
	parameterKind := strings.TrimSpace(configString(config, "parameter_kind", ""))
	schema, ok := platformVariableKindSchemaByKind(parameterKind)
	if !ok {
		return nil
	}
	for _, field := range schema.Fields {
		if !field.Required || platformVariableFieldValidationLevel(field) != "blocking" {
			continue
		}
		if !platformVariableFieldAppliesToConfig(field, config) {
			continue
		}
		if !platformVariableSchemaPathHasValue(config, field.Key) {
			return fmt.Errorf("%s is required", field.Key)
		}
	}
	sourceType := platformVariableSchemaSourceType(config)
	if len(schema.SourceTypes) > 0 && sourceType != "" && !stringInSlice(sourceType, schema.SourceTypes) {
		return fmt.Errorf("%s does not support source_type %s", parameterKind, sourceType)
	}
	runtimeType := strings.TrimSpace(configString(config, "runtime_type", ""))
	if len(schema.RuntimeTypes) > 0 && runtimeType != "" && !stringInSlice(runtimeType, schema.RuntimeTypes) {
		return fmt.Errorf("%s does not support runtime_type %s", parameterKind, runtimeType)
	}
	return nil
}

func platformVariableFieldAppliesToConfig(field PlatformVariableFieldSchema, config models.JSONB) bool {
	for _, condition := range field.AppliesTo {
		if !platformVariableFieldConditionMatches(config, condition) {
			return false
		}
	}
	return true
}

func platformVariableFieldConditionMatches(config models.JSONB, condition string) bool {
	condition = strings.TrimSpace(condition)
	if condition == "" {
		return true
	}
	key, want, ok := strings.Cut(condition, "=")
	if !ok {
		return false
	}
	key = strings.TrimSpace(key)
	want = strings.TrimSpace(want)
	if key == "" {
		return false
	}
	value, ok := platformVariableSchemaPathValue(config, key)
	if !ok || value == nil {
		return want == ""
	}
	return strings.TrimSpace(fmt.Sprint(value)) == want
}

func platformVariableFieldValidationLevel(field PlatformVariableFieldSchema) string {
	value := strings.TrimSpace(field.ValidationLevel)
	if value != "" {
		return value
	}
	if field.Required {
		return "blocking"
	}
	return ""
}

func platformVariableKindSchemaByKind(kind string) (PlatformVariableKindSchema, bool) {
	for _, schema := range platformVariableKindSchemas() {
		if schema.Kind == kind {
			return schema, true
		}
	}
	return PlatformVariableKindSchema{}, false
}

func platformVariableSchemaPathHasValue(config models.JSONB, path string) bool {
	value, ok := platformVariableSchemaPathValue(config, path)
	if !ok || value == nil {
		return false
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed) != ""
	case []any:
		return len(typed) > 0
	case map[string]any:
		return len(typed) > 0
	case models.JSONB:
		return len(typed) > 0
	default:
		return strings.TrimSpace(fmt.Sprint(value)) != ""
	}
}

func platformVariableSchemaPathValue(config models.JSONB, path string) (any, bool) {
	parts := strings.Split(path, ".")
	if len(parts) == 0 {
		return nil, false
	}
	if parts[0] == "config" {
		parts = parts[1:]
	}
	var current any = config
	for _, part := range parts {
		switch typed := current.(type) {
		case models.JSONB:
			value, ok := typed[part]
			if !ok {
				return nil, false
			}
			current = value
		case map[string]any:
			value, ok := typed[part]
			if !ok {
				return nil, false
			}
			current = value
		default:
			return nil, false
		}
	}
	return current, true
}

func platformVariableSchemaSourceType(config models.JSONB) string {
	switch strings.TrimSpace(configString(config, "source_kind", "")) {
	case "prometheus":
		return "promql"
	case "variable":
		return "transform"
	default:
		return ""
	}
}

func stringInSlice(value string, items []string) bool {
	for _, item := range items {
		if value == item {
			return true
		}
	}
	return false
}

func validPlatformParameterKind(value string) bool {
	switch value {
	case "metric_query", "object_identity", "object_field", "derived", "aggregation_rule", "display", "top", "summary", "scheduler_rule", "discovery_rule", "constant":
		return true
	default:
		return false
	}
}

func validPlatformParameterRole(value string) bool {
	switch value {
	case "identity", "source", "field", "rule", "summary", "top", "support", "config":
		return true
	default:
		return false
	}
}

func validPlatformParameterRuntimeType(value string) bool {
	switch value {
	case "promql", "transform", "job_monitoring", "node_health", "datasource", "scheduler":
		return true
	default:
		return false
	}
}

func validPlatformParameterAvailabilityScope(value string) bool {
	switch value {
	case "global", "subject", "cluster", "internal":
		return true
	default:
		return false
	}
}

func validPlatformParameterAvailabilityVisibility(value string) bool {
	switch value {
	case "normal", "advanced", "internal":
		return true
	default:
		return false
	}
}

func normalizePlatformVariableSourceType(sourceType string, config models.JSONB) (string, error) {
	sourceType = strings.TrimSpace(sourceType)
	switch sourceType {
	case "prometheus", "variable":
		return sourceType, nil
	default:
		return "", fmt.Errorf("unsupported source_type")
	}
}
