package jobs

import (
	"context"
	"fmt"
	"time"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

var runMonitorDefinitionCurrentJobDualRead = api.RunMonitorDefinitionCurrentJobDualRead
var waitForJobMonitoringArchive = waitForCompletedJobMonitoringArchive

func runMonitorDefinitionDualRead(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	policy := taskSection(config, "policy")
	if !taskSectionBool(policy, "enabled", true) {
		return taskRunResult{Message: "monitor definition dual read disabled"}, nil
	}
	// The comparison reads the Prometheus snapshot captured at the latest job
	// archive start and the current database projection produced by that run.
	// Both tasks are commonly due on the same scheduler tick, so comparing
	// before the archive commits mixes two observation times and creates false
	// array-field mismatches.
	if err := waitForJobMonitoringArchive(ctx); err != nil {
		return taskRunResult{}, fmt.Errorf("job monitoring archive is not ready for dual read: %w", err)
	}
	definitionID := uint(taskSectionInt(taskSection(config, "query"), "monitor_definition_id", 0))
	result, err := runMonitorDefinitionCurrentJobDualRead(ctx, definitionID, "scheduler")
	if err != nil {
		return taskRunResult{}, err
	}
	message := fmt.Sprintf("definition=%d gate=%v matched=%v mismatched=%v missing=%v missing_definition=%v sticky_nodes=%v legacy_node_writers=%v", definitionID, result["gate_status"], result["matched"], result["mismatched"], result["missing_in_platform"], result["missing_in_definition"], result["legacy_sticky_node_values"], result["active_legacy_node_writers"])
	switch fmt.Sprint(result["gate_status"]) {
	case "failed":
		return taskRunResult{Message: message}, fmt.Errorf("dual-read business gate failed: %s", message)
	case "degraded":
		return taskRunResult{Message: message, Status: "degraded"}, nil
	default:
		return taskRunResult{Message: message}, nil
	}
}

func waitForCompletedJobMonitoringArchive(ctx context.Context) error {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		var state models.ScheduledTaskState
		if err := database.DB.Where("key = ?", TaskJobMonitoringArchive).First(&state).Error; err != nil {
			return err
		}
		if state.Status != "running" {
			if state.Status != "success" {
				return fmt.Errorf("latest archive status is %s: %s", state.Status, state.LastError)
			}
			if state.LastStartedAt == nil || state.LastFinishedAt == nil || state.LastFinishedAt.Before(*state.LastStartedAt) {
				return fmt.Errorf("latest archive has no completed snapshot")
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
