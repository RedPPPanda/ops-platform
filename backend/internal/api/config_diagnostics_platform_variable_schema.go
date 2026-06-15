package api

import (
	"strings"

	"ops-platform/backend/internal/models"
)

func (b *configDiagnosticsBuilder) validatePlatformVariableSchemaDiagnostics(item models.PlatformVariable) {
	config := ensureJSONB(item.Config)
	kind := strings.TrimSpace(configString(config, "parameter_kind", ""))
	schema, ok := platformVariableKindSchemaByKind(kind)
	if !ok {
		return
	}

	for _, field := range schema.Fields {
		if !field.Required || platformVariableFieldValidationLevel(field) != "diagnostic" {
			continue
		}
		if !platformVariableFieldAppliesToConfig(field, config) {
			continue
		}
		if platformVariableDiagnosticHandledBySpecificValidator(config, field.Key) {
			continue
		}
		if platformVariableSchemaPathHasValue(config, field.Key) {
			continue
		}
		key := strings.TrimSpace(item.Key)
		if key == "" {
			key = diagnosticDefinitionKey(item.DefinitionKey, item.Name, item.ID)
		}
		b.addWarning("platform-variables", key, "platform parameter diagnostic field is missing", map[string]any{
			"path":             field.Key,
			"field":            field.Key,
			"field_label":      field.Label,
			"parameter_kind":   kind,
			"validation_level": "diagnostic",
		})
	}
}

func platformVariableDiagnosticHandledBySpecificValidator(config models.JSONB, fieldKey string) bool {
	if configString(config, "runtime_type", "") != "job_monitoring" || configString(config, "subject_type", "") != "job" {
		return false
	}

	switch configString(config, "parameter_kind", "") {
	case "metric_query":
		return fieldKey == "config.identity"
	case "object_field":
		return fieldKey == "config.generated_by"
	default:
		return false
	}
}
