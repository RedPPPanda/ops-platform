package automation

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestRenderValueReadsNestedContext(t *testing.T) {
	context := models.JSONB{"trigger": map[string]any{"user": "alice"}}
	value, err := renderValue("{{ trigger.user }}", context)
	if err != nil || value != "alice" {
		t.Fatalf("renderValue() = %q, %v", value, err)
	}
}

func TestEvaluateConditionSupportsComparisonAndTruthy(t *testing.T) {
	context := models.JSONB{"email": map[string]any{"address": "alice@example.com", "enabled": true}}
	tests := []struct {
		expression string
		want       bool
	}{
		{"{{ email.enabled }}", true},
		{"{{ email.address }} != ''", true},
		{"{{ email.address }} == 'other@example.com'", false},
	}
	for _, test := range tests {
		got, err := evaluateCondition(test.expression, context)
		if err != nil || got != test.want {
			t.Fatalf("evaluateCondition(%q) = %v, %v; want %v", test.expression, got, err, test.want)
		}
	}
}

func TestNextNodePrefersMatchingRoute(t *testing.T) {
	definition := Definition{Edges: []Edge{
		{From: "condition", To: "missing", Route: "false"},
		{From: "condition", To: "send", Route: "true"},
	}}
	got, ok := nextNode(definition, "condition", "true")
	if !ok || got != "send" {
		t.Fatalf("nextNode() = %q, %v", got, ok)
	}
}
