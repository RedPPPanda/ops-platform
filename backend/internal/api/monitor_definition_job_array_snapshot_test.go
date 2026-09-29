package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestMonitorDefinitionCompletedTaskStart(t *testing.T) {
	finished := time.Date(2026, 9, 9, 10, 24, 7, 452000000, time.FixedZone("CST", 8*60*60))
	got, err := monitorDefinitionCompletedTaskStart(models.ScheduledTaskState{
		LastFinishedAt: &finished,
		LastDurationMS: 20045,
	})
	if err != nil {
		t.Fatalf("monitorDefinitionCompletedTaskStart() error = %v", err)
	}
	want := finished.UTC().Add(-20045 * time.Millisecond)
	if !got.Equal(want) {
		t.Fatalf("monitorDefinitionCompletedTaskStart() = %v, want %v", got, want)
	}
}

func TestMonitorDefinitionCompletedTaskStartRequiresCompletedRun(t *testing.T) {
	if _, err := monitorDefinitionCompletedTaskStart(models.ScheduledTaskState{}); err == nil {
		t.Fatal("monitorDefinitionCompletedTaskStart() error = nil, want error")
	}
}
