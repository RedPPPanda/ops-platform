package jobs

import (
	"context"
	"fmt"
	"sync"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/models"
)

var (
	monitorDefinitionMaterializationMu sync.Mutex
	materializePublishedDefinitions    = api.MaterializePublishedMonitorDefinitions
)

func runMonitorDefinitionCollect(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	policy := taskSection(config, "policy")
	if !taskSectionBool(policy, "enabled", true) {
		return taskRunResult{Message: "monitor definition collection disabled"}, nil
	}
	monitorDefinitionMaterializationMu.Lock()
	defer monitorDefinitionMaterializationMu.Unlock()
	result, err := materializePublishedDefinitions(ctx, nil, "scheduler")
	deleted, cleanupErr := cleanupMonitorDefinitionRunLogs(ctx, policy)
	if err != nil && cleanupErr != nil {
		return taskRunResult{}, fmt.Errorf("materialize monitor definitions: %w; diagnostics=%v; cleanup run logs: %v", err, result, cleanupErr)
	}
	if err != nil {
		return taskRunResult{}, fmt.Errorf("materialize monitor definitions: %w; diagnostics=%v", err, result)
	}
	if cleanupErr != nil {
		return taskRunResult{}, fmt.Errorf("cleanup monitor definition run logs: %w", cleanupErr)
	}
	return taskRunResult{Message: fmt.Sprintf("definitions=%v stored_definitions=%v skipped_definitions=%v stored_rows=%v run_logs_deleted=%d", result["definitions"], result["stored_definitions"], result["skipped_definitions"], result["stored_rows"], deleted)}, nil
}
