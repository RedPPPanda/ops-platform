package jobmonitoring

import (
	"encoding/json"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestItemJSONContract(t *testing.T) {
	encoded, err := json.Marshal(Item{
		JobID:  "42",
		User:   "alice",
		State:  "RUNNING",
		Values: models.JSONB{"custom": 7},
	})
	if err != nil {
		t.Fatalf("marshal item: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("unmarshal item: %v", err)
	}
	if payload["job_id"] != "42" || payload["user"] != "alice" || payload["state"] != "RUNNING" {
		t.Fatalf("unexpected stable fields: %#v", payload)
	}
	if _, exists := payload["allocated_cpu"]; exists {
		t.Fatalf("allocated_cpu must remain omitted when nil: %#v", payload)
	}
	values, ok := payload["values"].(map[string]any)
	if !ok || values["custom"] != float64(7) {
		t.Fatalf("unexpected values projection: %#v", payload["values"])
	}
}

func TestRecordJSONContract(t *testing.T) {
	encoded, err := json.Marshal(Record{ID: "42", Labels: models.JSONB{}, Values: models.JSONB{}})
	if err != nil {
		t.Fatalf("marshal record: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatalf("unmarshal record: %v", err)
	}
	if payload["id"] != "42" {
		t.Fatalf("unexpected id: %#v", payload)
	}
	if _, exists := payload["status"]; exists {
		t.Fatalf("status must remain omitted when empty: %#v", payload)
	}
	if _, exists := payload["observed_at"]; exists {
		t.Fatalf("observed_at must remain omitted when nil: %#v", payload)
	}
}
