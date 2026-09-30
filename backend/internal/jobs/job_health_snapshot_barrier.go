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

func jobHealthLegacyEvaluationBoundaryStable(ctx context.Context, before jobHealthLegacyEvaluationBoundary) (bool, string, error) {
	after, ready, reason, err := readJobHealthLegacyEvaluationBoundary(ctx)
	if err != nil {
		return false, reason, err
	}
	if !ready {
		return false, reason, nil
	}
	return jobHealthLegacyEvaluationBoundaryStableValues(before, after)
}

func jobHealthLegacyEvaluationBoundaryStableValues(before, after jobHealthLegacyEvaluationBoundary) (bool, string, error) {
	if before.Status != after.Status || !before.LastStartedAt.Equal(after.LastStartedAt) || !before.LastFinishedAt.Equal(after.LastFinishedAt) {
		return false, "legacy_evaluator_boundary_changed_during_shadow", nil
	}
	return true, "", nil
}

// jobHealthShadowBarrier returns a stable legacy completion boundary.  A
// false result is a deferred diagnostic cycle, not a failed rule evaluation:
// no validation row or notification plan is written for an unstable input.
func jobHealthShadowBarrier(ctx context.Context) (jobHealthLegacyEvaluationBoundary, bool, string, error) {
	// Both compatibility tasks normally become due on the same scheduler tick.
	// Waiting briefly for the legacy evaluator to finish gives the comparison a
	// completed boundary instead of making every cycle disappear merely because
	// the tasks share an interval. A hung/overlong legacy run still fails closed
	// as a deferred cycle after the bounded wait.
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
