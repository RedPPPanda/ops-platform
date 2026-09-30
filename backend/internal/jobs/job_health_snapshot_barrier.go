package jobs

import (
	"context"
	"errors"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

// jobHealthLegacyEvaluationBoundary identifies the last completed legacy
// evaluator run which a Job Health shadow comparison is allowed to observe.
// LastStartedAt is the logical evaluation snapshot: the legacy evaluator
// fixes its `now` before issuing its history query, and rows committed after
// that boundary were not visible to that run even if their source timestamp
// is older. LastFinishedAt is retained as the completion/coordination fence.
type jobHealthLegacyEvaluationBoundary struct {
	Status         string
	LastStartedAt  time.Time
	LastFinishedAt time.Time
}

func (boundary jobHealthLegacyEvaluationBoundary) snapshot(extensionKey string, evaluatedAt time.Time) extensions.EvaluationSnapshot {
	cutoff := boundary.LastStartedAt
	if cutoff.IsZero() {
		cutoff = boundary.LastFinishedAt
	}
	if cutoff.IsZero() {
		cutoff = evaluatedAt
	}
	return extensions.NewEvaluationSnapshotAtCutoffs(extensionKey, cutoff, cutoff, boundary.LastFinishedAt)
}

func readJobHealthLegacyEvaluationBoundary(ctx context.Context) (jobHealthLegacyEvaluationBoundary, bool, string, error) {
	if database.DB == nil {
		return jobHealthLegacyEvaluationBoundary{}, false, "database_unavailable", nil
	}
	var state models.ScheduledTaskState
	err := database.DB.WithContext(ctx).Where("key = ?", TaskAlertRuleEvaluation).First(&state).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return jobHealthLegacyEvaluationBoundary{}, false, "legacy_evaluator_state_missing", nil
	}
	if err != nil {
		return jobHealthLegacyEvaluationBoundary{}, false, "legacy_evaluator_state_query_failed", err
	}
	return jobHealthLegacyEvaluationBoundaryFromState(state)
}

func jobHealthLegacyEvaluationBoundaryFromState(state models.ScheduledTaskState) (jobHealthLegacyEvaluationBoundary, bool, string, error) {
	if state.LastFinishedAt == nil {
		return jobHealthLegacyEvaluationBoundary{}, false, "legacy_evaluator_has_no_completed_run", nil
	}
	boundary := jobHealthLegacyEvaluationBoundary{
		Status:         strings.TrimSpace(state.Status),
		LastFinishedAt: state.LastFinishedAt.UTC(),
	}
	if state.Status == "running" && (state.LastStartedAt == nil || !state.LastFinishedAt.After(*state.LastStartedAt)) {
		// A currently running legacy evaluation cannot be used as the
		// comparison boundary, but its last completed run is a valid
		// read-only snapshot. Do not wait for the next scheduler tick: the
		// legacy task and Job Health normally start together every minute,
		// which otherwise makes the shadow task miss the short stable window
		// and defer indefinitely. The stability check below still rejects a
		// boundary that completes while this comparison is in progress.
		boundary.Status = "running"
		boundary.LastStartedAt = boundary.LastFinishedAt
		return boundary, true, "", nil
	}
	if state.LastStartedAt != nil {
		boundary.LastStartedAt = state.LastStartedAt.UTC()
	}
	return boundary, true, "", nil
}

// jobHealthShadowBarrier returns the latest completed legacy evaluation
// boundary. A currently running legacy evaluator does not invalidate that
// already-completed snapshot: all provider reads use its cutoff, so later
// legacy writes cannot enter this shadow comparison.
func jobHealthShadowBarrier(ctx context.Context) (jobHealthLegacyEvaluationBoundary, bool, string, error) {
	// If no completed run exists yet, wait briefly for the first one. Once a
	// completed boundary exists, readJobHealthLegacyEvaluationBoundary returns
	// it immediately even when the next legacy run is in progress.
	const waitLimit = 90 * time.Second
	deadline := time.Now().Add(waitLimit)
	for {
		boundary, ready, reason, err := readJobHealthLegacyEvaluationBoundary(ctx)
		if err != nil || ready || reason != "legacy_evaluator_running" || time.Now().After(deadline) {
			return boundary, ready, reason, err
		}
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return jobHealthLegacyEvaluationBoundary{}, false, "legacy_evaluator_wait_cancelled", ctx.Err()
		case <-timer.C:
		}
	}
}
