package jobs

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestJobHealthBoundaryUsesLastCompletedRunWhileLegacyIsRunning(t *testing.T) {
	finished := time.Date(2026, 9, 30, 3, 0, 0, 0, time.UTC)
	started := finished.Add(time.Minute)
	state := models.ScheduledTaskState{Status: "running", LastStartedAt: &started, LastFinishedAt: &finished}

	boundary, ready, reason, err := jobHealthLegacyEvaluationBoundaryFromState(state)
	if err != nil || !ready || reason != "" {
		t.Fatalf("running legacy task should expose its last completed boundary: ready=%t reason=%q err=%v", ready, reason, err)
	}
	if boundary.Status != "running" || !boundary.LastStartedAt.Equal(finished) || !boundary.LastFinishedAt.Equal(finished) {
		t.Fatalf("unexpected completed boundary: %#v", boundary)
	}
}

func TestJobHealthBoundaryRequiresOneCompletedRun(t *testing.T) {
	started := time.Date(2026, 9, 30, 3, 0, 0, 0, time.UTC)
	state := models.ScheduledTaskState{Status: "running", LastStartedAt: &started}

	_, ready, reason, err := jobHealthLegacyEvaluationBoundaryFromState(state)
	if err != nil || ready || reason != "legacy_evaluator_has_no_completed_run" {
		t.Fatalf("missing completed boundary should defer: ready=%t reason=%q err=%v", ready, reason, err)
	}
}
