package automation

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestValidateDefinitionAcceptsConfiguredLinearWorkflow(t *testing.T) {
	definition := Definition{
		SchemaVersion: DefinitionSchemaVersion,
		Nodes: []Node{
			{ID: "trigger", Type: "manual_trigger", Config: models.JSONB{}},
			{ID: "email", Type: "resolve_user_email", Config: models.JSONB{"source": "local_mapping", "username": "{{ trigger.user }}"}},
			{ID: "end", Type: "end", Config: models.JSONB{"status": "succeeded"}},
		},
		Edges: []Edge{
			{ID: "trigger-email", From: "trigger", To: "email", Route: "success"},
			{ID: "email-end", From: "email", To: "end", Route: "success"},
		},
	}

	result := ValidateDefinition(definition, BuiltinRegistry())

	if !result.Valid || len(result.Issues) != 0 {
		t.Fatalf("expected valid workflow, got %#v", result)
	}
}

func TestValidateDefinitionReportsGraphAndConfigProblems(t *testing.T) {
	definition := Definition{
		SchemaVersion: DefinitionSchemaVersion,
		Nodes: []Node{
			{ID: "trigger", Type: "manual_trigger"},
			{ID: "condition", Type: "condition", Config: models.JSONB{}},
		},
		Edges: []Edge{
			{ID: "loop-a", From: "trigger", To: "condition", Route: "success"},
			{ID: "loop-b", From: "condition", To: "trigger", Route: "true"},
		},
	}

	result := ValidateDefinition(definition, BuiltinRegistry())

	if result.Valid {
		t.Fatalf("expected invalid workflow: %#v", result)
	}
	wanted := map[string]bool{"required_config": false, "single_entry_required": false, "cycle_or_unreachable_nodes": false}
	for _, issue := range result.Issues {
		if _, ok := wanted[issue.Code]; ok {
			wanted[issue.Code] = true
		}
	}
	for code, found := range wanted {
		if !found {
			t.Fatalf("missing issue %s in %#v", code, result.Issues)
		}
	}
}

func TestBuiltinRegistryExposesSchemasForFrontend(t *testing.T) {
	items := BuiltinRegistry().List()
	if len(items) != len(builtinNodeTypeOrder) {
		t.Fatalf("unexpected node type count: %d", len(items))
	}
	resolveEmail, ok := BuiltinRegistry().Find("resolve_user_email")
	if !ok || len(resolveEmail.Config) == 0 || len(resolveEmail.Routes) < 2 {
		t.Fatalf("resolve_user_email metadata is incomplete: %#v", resolveEmail)
	}
}

func TestValidateDefinitionRejectsUnknownOrDownstreamContextFields(t *testing.T) {
	definition := Definition{SchemaVersion: 1, Nodes: []Node{
		{ID: "trigger", Type: "job_health_trigger", Config: models.JSONB{"conditions": []any{"idle"}}},
		{ID: "message", Type: "render_template", Config: models.JSONB{"subject_template": "{{ trigger.missing }}", "content_template": "{{ done.status }}"}},
		{ID: "done", Type: "end", Config: models.JSONB{"status": "succeeded"}},
	}, Edges: []Edge{{ID: "e1", From: "trigger", To: "message", Route: "success"}, {ID: "e2", From: "message", To: "done", Route: "success"}}}
	result := ValidateDefinition(definition, BuiltinRegistry())
	if result.Valid {
		t.Fatalf("expected invalid context references")
	}
	codes := map[string]bool{}
	for _, issue := range result.Issues {
		codes[issue.Code] = true
	}
	if !codes["unknown_context_field"] || !codes["context_node_not_upstream"] {
		t.Fatalf("unexpected validation issues: %#v", result.Issues)
	}
}
