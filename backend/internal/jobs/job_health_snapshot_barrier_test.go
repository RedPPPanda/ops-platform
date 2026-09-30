package jobs

import (
	"testing"
	"time"
)

func TestJobHealthShadowBoundaryAllowsStableRunningLegacySnapshot(t *testing.T) {
	cutoff := time.Date(2026, 9, 30, 3, 0, 0, 0, time.UTC)
	before := jobHealthLegacyEvaluationBoundary{
		Status:         "running",
		LastStartedAt:  cutoff,
		LastFinishedAt: cutoff,
	}

	stable, reason, err := jobHealthLegacyEvaluationBoundaryStableValues(before, before)
	if err != nil || !stable || reason != "" {
		t.Fatalf("stable completed boundary changed while legacy evaluator was running: stable=%t reason=%q err=%v", stable, reason, err)
	}
}

func TestJobHealthShadowBoundaryRejectsCompletedLegacyChange(t *testing.T) {
	cutoff := time.Date(2026, 9, 30, 3, 0, 0, 0, time.UTC)
	changed := cutoff.Add(time.Minute)
	before := jobHealthLegacyEvaluationBoundary{Status: "running", LastStartedAt: cutoff, LastFinishedAt: cutoff}
	after := jobHealthLegacyEvaluationBoundary{Status: "success", LastStartedAt: changed.Add(-30 * time.Second), LastFinishedAt: changed}

	stable, reason, err := jobHealthLegacyEvaluationBoundaryStableValues(before, after)
	if err != nil || stable || reason != "legacy_evaluator_boundary_changed_during_shadow" {
		t.Fatalf("completed legacy boundary change was not rejected: stable=%t reason=%q err=%v", stable, reason, err)
	}
}
