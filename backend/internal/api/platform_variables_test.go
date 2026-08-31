package api

import (
	"fmt"
	"strings"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestNormalizePlatformVariableSourceType(t *testing.T) {
	tests := []struct {
		name       string
		sourceType string
		config     models.JSONB
		want       string
	}{
		{name: "prometheus", sourceType: "prometheus", want: "prometheus"},
		{name: "variable transform", sourceType: "variable", want: "variable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizePlatformVariableSourceType(tt.sourceType, tt.config)
			if err != nil {
				t.Fatalf("unexpected normalize error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("expected %q, got %q", tt.want, got)
			}
		})
	}
}

func TestPlatformVariableSchemaForJobVariable(t *testing.T) {
	variable := models.PlatformVariable{
		Key:        "job.cpu",
		SourceType: "variable",
		ScopeType:  "job",
		Config: models.JSONB{
			"source_kind":  "variable",
			"runtime_type": "job_monitoring",
			"subject_type": "job",
			"field":        "cpu",
		},
	}
	schema := platformVariableSchemaFor(variable)
	if schema.SourceKind != "variable" {
		t.Fatalf("expected source_kind variable, got %q", schema.SourceKind)
	}
	if schema.RuntimeType != "job_monitoring" {
		t.Fatalf("expected runtime job_monitoring, got %q", schema.RuntimeType)
	}
	if schema.SubjectType != "job" {
		t.Fatalf("expected subject job, got %q", schema.SubjectType)
	}
}

func TestPlatformVariableSchemaMetadataMatchesValidators(t *testing.T) {
	schema := platformVariableSchemaMetadata()
	for _, option := range schema.ParameterKinds {
		if !validPlatformParameterKind(option.Value) {
			t.Fatalf("schema exposes unsupported parameter kind %q", option.Value)
		}
	}
	for _, option := range schema.RuntimeTypes {
		if !validPlatformParameterRuntimeType(option.Value) {
			t.Fatalf("schema exposes unsupported runtime type %q", option.Value)
		}
	}
	for _, option := range schema.ParameterRoles {
		if !validPlatformParameterRole(option.Value) {
			t.Fatalf("schema exposes unsupported parameter role %q", option.Value)
		}
	}
	for _, option := range schema.AvailabilityScopes {
		if !validPlatformParameterAvailabilityScope(option.Value) {
			t.Fatalf("schema exposes unsupported availability scope %q", option.Value)
		}
	}
	for _, option := range schema.AvailabilityVisibles {
		if !validPlatformParameterAvailabilityVisibility(option.Value) {
			t.Fatalf("schema exposes unsupported availability visibility %q", option.Value)
		}
	}
	if schema.Defaults.RefreshSeconds <= 0 || schema.Defaults.RetentionSeconds <= 0 {
		t.Fatalf("schema defaults should include positive refresh and retention values: %#v", schema.Defaults)
	}
	kindSchemas := map[string]PlatformVariableKindSchema{}
	for _, item := range schema.ParameterKindSchemas {
		kindSchemas[item.Kind] = item
	}
	if !schemaRequiresField(kindSchemas["metric_query"], "config.query") {
		t.Fatalf("metric_query schema should require config.query: %#v", kindSchemas["metric_query"])
	}
	if !schemaHasDiagnosticField(kindSchemas["derived"], "config.inputs") {
		t.Fatalf("derived schema should expose diagnostic inputs field: %#v", kindSchemas["derived"])
	}
	if schemaRequiresBlockingField(kindSchemas["derived"], "config.inputs") {
		t.Fatalf("derived schema should not universally require config.inputs: %#v", kindSchemas["derived"])
	}
	if !schemaRequiresField(kindSchemas["aggregation_rule"], "config.actions") {
		t.Fatalf("aggregation_rule schema should require config.actions: %#v", kindSchemas["aggregation_rule"])
	}
}

func schemaRequiresField(schema PlatformVariableKindSchema, key string) bool {
	for _, field := range schema.Fields {
		if field.Key == key && field.Required {
			return true
		}
	}
	return false
}

func schemaRequiresBlockingField(schema PlatformVariableKindSchema, key string) bool {
	for _, field := range schema.Fields {
		if field.Key == key && field.Required && platformVariableFieldValidationLevel(field) == "blocking" {
			return true
		}
	}
	return false
}

func schemaHasDiagnosticField(schema PlatformVariableKindSchema, key string) bool {
	for _, field := range schema.Fields {
		if field.Key == key && field.Required && platformVariableFieldValidationLevel(field) == "diagnostic" {
			return true
		}
	}
	return false
}

func TestNormalizePlatformVariableConfigWritesNewSchema(t *testing.T) {
	config := normalizePlatformVariableConfig(PlatformVariableRequest{
		SourceType: "prometheus",
		ScopeType:  "node",
		Config: models.JSONB{
			"query": "up",
		},
	})
	if got := fmt.Sprint(config["query"]); got != "up" {
		t.Fatalf("expected query to remain untouched, got %q", got)
	}
	if _, ok := config["source_kind"]; ok {
		t.Fatalf("expected source_kind to stay unset, got %#v", config["source_kind"])
	}
	if _, ok := config["subject_type"]; ok {
		t.Fatalf("expected subject_type to stay unset, got %#v", config["subject_type"])
	}
	if _, ok := config["parameter_kind"]; ok {
		t.Fatalf("expected parameter_kind to stay unset, got %#v", config["parameter_kind"])
	}
	if _, ok := config["parameter_role"]; ok {
		t.Fatalf("expected parameter_role to stay unset, got %#v", config["parameter_role"])
	}
	if _, ok := config["availability"]; ok {
		t.Fatalf("expected availability to stay unset, got %#v", config["availability"])
	}
}

func TestValidatePlatformParameterKindSchemaRequiresQuery(t *testing.T) {
	config := validPlatformParameterConfig("metric_query")
	delete(config, "query")
	err := validatePlatformParameterSchema(config)
	if err == nil || !strings.Contains(err.Error(), "config.query is required") {
		t.Fatalf("expected missing query error, got %v", err)
	}
}

func TestValidatePlatformParameterKindSchemaAcceptsPromQLMetricQuery(t *testing.T) {
	config := validPlatformParameterConfig("metric_query")
	config["source_kind"] = "prometheus"
	config["runtime_type"] = "promql"
	config["query"] = "up"
	config["extract_rule"] = models.JSONB{
		"subject_type": "node",
		"subject_key":  "{{labels.instance}}",
		"value":        "{{value}}",
	}
	if err := validatePlatformParameterSchema(config); err != nil {
		t.Fatalf("expected schema to pass, got %v", err)
	}
}

func TestValidatePlatformParameterKindSchemaAcceptsJobMonitoringMetricQuery(t *testing.T) {
	config := validPlatformParameterConfig("metric_query")
	config["source_kind"] = "variable"
	config["runtime_type"] = "job_monitoring"
	config["subject_type"] = "job"
	config["query"] = "cluster_ext_slurm_job_info"
	config["identity"] = models.JSONB{
		"target_variable": "job.id",
		"value_from":      "labels",
		"labels":          []any{"job_id"},
	}
	if err := validatePlatformParameterSchema(config); err != nil {
		t.Fatalf("expected schema to pass, got %v", err)
	}
}

func TestValidatePlatformParameterKindSchemaDoesNotBlockDiagnosticFields(t *testing.T) {
	config := validPlatformParameterConfig("derived")
	config["source_kind"] = "variable"
	config["runtime_type"] = "job_monitoring"
	config["subject_type"] = "job"
	config["parameter_role"] = "support"
	delete(config, "query")
	if err := validatePlatformParameterSchema(config); err != nil {
		t.Fatalf("expected diagnostic-only fields not to block, got %v", err)
	}
}

func TestPlatformVariableDiagnosticFieldAppliesToConfig(t *testing.T) {
	field := PlatformVariableFieldSchema{
		Key:             "config.identity",
		Required:        true,
		ValidationLevel: "diagnostic",
		AppliesTo:       []string{"runtime_type=job_monitoring", "subject_type=job"},
	}
	jobConfig := validPlatformParameterConfig("metric_query")
	jobConfig["source_kind"] = "variable"
	jobConfig["runtime_type"] = "job_monitoring"
	jobConfig["subject_type"] = "job"
	if !platformVariableFieldAppliesToConfig(field, jobConfig) {
		t.Fatalf("expected job_monitoring job field to apply")
	}

	clusterConfig := validPlatformParameterConfig("metric_query")
	clusterConfig["source_kind"] = "prometheus"
	clusterConfig["runtime_type"] = "promql"
	clusterConfig["subject_type"] = "cluster"
	if platformVariableFieldAppliesToConfig(field, clusterConfig) {
		t.Fatalf("expected promql cluster field not to apply")
	}
}

func TestValidatePlatformParameterKindSchemaRejectsInvalidRuntime(t *testing.T) {
	config := validPlatformParameterConfig("aggregation_rule")
	config["source_kind"] = "variable"
	config["runtime_type"] = "promql"
	config["kind"] = "cpu"
	config["actions"] = []any{map[string]any{"op": "touch"}}
	err := validatePlatformParameterSchema(config)
	if err == nil || !strings.Contains(err.Error(), "runtime_type promql requires source_kind prometheus") {
		t.Fatalf("expected runtime/source error, got %v", err)
	}
}

func validPlatformParameterConfig(kind string) models.JSONB {
	return models.JSONB{
		"parameter_kind": kind,
		"parameter_role": "source",
		"source_kind":    "prometheus",
		"runtime_type":   "promql",
		"subject_type":   "node",
		"availability": models.JSONB{
			"scope":      "subject",
			"visibility": "normal",
			"callable":   true,
			"contexts":   []any{"dashboard"},
		},
		"query": "up",
	}
}

func TestPlatformParameterRoleDetectsJobIdentity(t *testing.T) {
	config := models.JSONB{
		"parameter_role": "identity",
		"generated_by":   map[string]any{"type": "job_identity"},
	}
	if got := platformVariableParameterRole(config); got != "identity" {
		t.Fatalf("expected identity role, got %q", got)
	}
}

func TestPlatformParameterRoleDoesNotInferFromGeneratedBy(t *testing.T) {
	config := models.JSONB{
		"generated_by": map[string]any{"type": "job_identity"},
	}
	if got := platformVariableParameterRole(config); got != "" {
		t.Fatalf("expected empty role without explicit parameter_role, got %q", got)
	}
}

func TestPlatformVariableReferenceFieldAcceptsTargetVariable(t *testing.T) {
	if !platformVariableReferenceField("target_variable", "config.actions[0].target_variable") {
		t.Fatal("expected target_variable to be treated as a platform variable reference")
	}
	if relation := platformVariableReferenceRelation("target_variable", "config.actions[0].target_variable"); relation != "variable_key" {
		t.Fatalf("expected variable_key relation, got %q", relation)
	}
}

func TestPromQLExecutionVariableRejectsSelfReference(t *testing.T) {
	variable := models.PlatformVariable{Key: "gpu.cluster", Config: models.JSONB{"source_variable_key": "gpu.cluster"}}
	if _, err := promQLExecutionVariable(variable); err == nil {
		t.Fatal("expected self-referencing PromQL source to fail")
	}
}

func TestPlatformVariableLineageIncludesSharedPromQLSource(t *testing.T) {
	variable := models.PlatformVariable{Key: "gpu.history", Config: models.JSONB{
		"runtime_type": "promql", "source_variable_key": "gpu.current", "query": "avg(gpu_usage)",
	}}
	lineage := platformVariableLineage(variable)
	if len(lineage) < 2 || lineage[0].Stage != "shared_promql_source" || lineage[0].VariableKey != "gpu.current" {
		t.Fatalf("shared source lineage is missing: %#v", lineage)
	}
}
