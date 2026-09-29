package jobmonitoring

import (
	"encoding/json"
	"testing"
	"time"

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

func TestItemFromCurrentMapsPersistedDomainFields(t *testing.T) {
	observedAt := time.Date(2026, 7, 28, 8, 30, 0, 0, time.UTC)
	allocatedCPU := 16.0
	row := models.JobCurrent{
		JobID: "42", User: "alice", JobName: "simulation", State: "RUNNING", Reason: "None", Partition: "compute",
		CPU: 8.5, AllocatedCPU: &allocatedCPU, Memory: 1024, ReadBPS: 12, WriteBPS: 34, Processes: 5,
		Health: "normal", HealthMessage: "ok", LastObservedAt: observedAt,
	}

	item := ItemFromCurrent(row)
	if item.JobID != "42" || item.User != "alice" || item.State != "running" || item.CPU != 8.5 || item.AllocatedCPU == nil || *item.AllocatedCPU != 16 {
		t.Fatalf("unexpected mapped item: %#v", item)
	}
	if item.ObservedAt == nil || !item.ObservedAt.Equal(observedAt) {
		t.Fatalf("observed_at = %v, want %v", item.ObservedAt, observedAt)
	}
	if item.Values == nil {
		t.Fatal("nil persisted values must map to an empty object")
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
