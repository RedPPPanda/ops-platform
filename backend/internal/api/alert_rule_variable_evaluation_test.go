package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestPlatformVariableSampleFromJobCurrentUsesCanonicalCPUValues(t *testing.T) {
	allocated := 8.0
	variableID := uint(100)
	variable := models.PlatformVariable{ID: variableID, Key: "job.cpu_usage_percent", ScopeType: "job", ValueType: "number"}
	rule := models.AlertRule{Key: "cpu", VariableID: &variableID, Variable: &variable}
	observedAt := time.Date(2026, 9, 9, 8, 0, 0, 0, time.Local)
	job := models.JobCurrent{
		ClusterID: 1, JobID: "123", User: "alice", JobName: "train", Partition: "cpu",
		State: "RUNNING", CPU: 4, AllocatedCPU: &allocated, LastObservedAt: observedAt,
		Labels: models.JSONB{"source": "archive"},
	}

	sample, err := platformVariableSampleFromJobCurrent(rule, job)
	if err != nil {
		t.Fatalf("build sample: %v", err)
	}
	if sample.ValueNumber == nil || *sample.ValueNumber != 50 {
		t.Fatalf("expected canonical CPU percentage 50, got %v", sample.ValueNumber)
	}
	if sample.SubjectKey != "123" || sample.Labels["user"] != "alice" || sample.ObservedAt != observedAt {
		t.Fatalf("unexpected sample identity/labels: %#v", sample)
	}
}

func TestPlatformVariableSampleFromJobCurrentUsesCanonicalHealth(t *testing.T) {
	variableID := uint(107)
	variable := models.PlatformVariable{ID: variableID, Key: "job.health", ScopeType: "job", ValueType: "enum"}
	rule := models.AlertRule{Key: "health", VariableID: &variableID, Variable: &variable}
	job := models.JobCurrent{ClusterID: 2, JobID: "456", State: "RUNNING", Health: "overloaded"}

	sample, err := platformVariableSampleFromJobCurrent(rule, job)
	if err != nil {
		t.Fatalf("build sample: %v", err)
	}
	if sample.ValueString != "overloaded" {
		t.Fatalf("expected canonical health, got %q", sample.ValueString)
	}
}

func TestPlatformVariableSampleFromJobCurrentRejectsUnknownMapping(t *testing.T) {
	variableID := uint(999)
	variable := models.PlatformVariable{ID: variableID, Key: "job.unknown", ScopeType: "job"}
	rule := models.AlertRule{Key: "unknown", VariableID: &variableID, Variable: &variable}
	if _, err := platformVariableSampleFromJobCurrent(rule, models.JobCurrent{ClusterID: 1, JobID: "1"}); err == nil {
		t.Fatal("expected unsupported current-field mapping to fail closed")
	}
}
