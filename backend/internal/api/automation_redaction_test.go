package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestRedactAutomationJSON(t *testing.T) {
	result := redactAutomationJSON(models.JSONB{
		"email":  "alice@example.com",
		"nested": map[string]any{"access_token": "secret", "visible": "ok"},
	})
	if result["email"] != "a***@example.com" {
		t.Fatalf("email was not masked: %#v", result["email"])
	}
	nested := result["nested"].(models.JSONB)
	if nested["access_token"] != "[REDACTED]" || nested["visible"] != "ok" {
		t.Fatalf("nested sensitive values were not redacted: %#v", nested)
	}
}
