package api

import (
	"fmt"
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
