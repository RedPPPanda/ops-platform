package jobmonitoring

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestIdleWindowJobIDsSelectsEligibleRunningJobs(t *testing.T) {
	items := []Item{
		{JobID: "1001", State: "running", Health: "normal"},
		{JobID: "1001", State: "RUNNING", Health: "idle"},
		{JobID: "1002", State: "pending", Health: "normal"},
		{JobID: "1003", State: "completing", Health: "overloaded"},
		{JobID: "1004", State: "COMPLETING", Health: "gpu_low"},
		{JobID: "", State: "running", Health: "normal"},
	}

	want := []string{"1001", "1004"}
	if got := IdleWindowJobIDs(items); !reflect.DeepEqual(got, want) {
		t.Fatalf("job IDs = %#v, want %#v", got, want)
	}
}

func TestApplyIdleWindowHealthProjectsEvidence(t *testing.T) {
	first := time.Date(2026, 7, 7, 14, 0, 0, 0, time.UTC)
	last := first.Add(time.Hour)
	item := Item{JobID: "1001", State: "running", Health: "normal", Values: models.JSONB{"job_id": "1001"}}
	evidence := IdleWindowEvidence{
		JobID:           "1001",
		Samples:         10,
		IdleSamples:     6,
		IdleRatio:       0.6,
		CoverageSeconds: 3600,
		FirstObservedAt: first,
		LastObservedAt:  last,
		Rule:            IdleWindowRule{WindowSeconds: 3600, MinSamples: 6, RatioThreshold: 0.6},
	}

	ApplyIdleWindowHealth(&item, evidence)

	if item.Health != "idle" || item.Values["job.health"] != "idle" {
		t.Fatalf("health was not synchronized: %#v", item)
	}
	if item.Values["job.idle_window_samples"] != 10 || item.Values["job.idle_window_coverage_seconds"] != float64(3600) {
		t.Fatalf("evidence was not projected: %#v", item.Values)
	}
	if !strings.Contains(item.HealthMessage, "60.0%") || !strings.Contains(item.HealthMessage, "采样范围") {
		t.Fatalf("unexpected health message: %q", item.HealthMessage)
	}
}

func TestApplyIdleWindowHealthAcceptsNilItem(t *testing.T) {
	ApplyIdleWindowHealth(nil, IdleWindowEvidence{})
}
