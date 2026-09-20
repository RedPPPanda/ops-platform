package jobs

import (
	"context"
	"fmt"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

const cleanupMonitorDefinitionRunLogsSQL = `
WITH latest_success AS (
	SELECT DISTINCT ON (monitor_definition_id) id
	FROM monitor_publish_runs
	WHERE action = 'materialize' AND status = 'success'
	ORDER BY monitor_definition_id, created_at DESC, id DESC
), candidates AS (
	SELECT runs.id
	FROM monitor_publish_runs AS runs
	LEFT JOIN latest_success ON latest_success.id = runs.id
	WHERE (
		(runs.action = 'materialize' AND runs.status = 'success' AND runs.created_at < ? AND latest_success.id IS NULL)
		OR (runs.action = 'materialize' AND runs.status <> 'success' AND runs.created_at < ?)
		OR (runs.action = 'dual_read' AND runs.created_at < ?)
	)
	ORDER BY runs.created_at ASC, runs.id ASC
	LIMIT ?
)
DELETE FROM monitor_publish_runs AS runs
USING candidates
WHERE runs.id = candidates.id
`

func cleanupMonitorDefinitionRunLogs(ctx context.Context, policy models.JSONB) (int64, error) {
	if !taskSectionBool(policy, "cleanup_run_logs", true) {
		return 0, nil
	}
	successRetention := taskSectionInt(policy, "success_retention_seconds", 86400)
	failureRetention := taskSectionInt(policy, "failure_retention_seconds", 2592000)
	dualReadRetention := taskSectionInt(policy, "dual_read_retention_seconds", 2592000)
	batchSize := taskSectionInt(policy, "cleanup_batch_size", 2000)
	maxBatches := taskSectionInt(policy, "cleanup_max_batches", 5)
	if successRetention <= 0 || failureRetention <= 0 || dualReadRetention <= 0 || batchSize <= 0 || maxBatches <= 0 {
		return 0, fmt.Errorf("monitor definition run log cleanup policy must use positive retention and batch values")
	}

	now := time.Now()
	successCutoff := now.Add(-time.Duration(successRetention) * time.Second)
	failureCutoff := now.Add(-time.Duration(failureRetention) * time.Second)
	dualReadCutoff := now.Add(-time.Duration(dualReadRetention) * time.Second)
	var deleted int64
	for batch := 0; batch < maxBatches; batch++ {
		if err := ctx.Err(); err != nil {
			return deleted, err
		}
		result := database.DB.WithContext(ctx).Exec(cleanupMonitorDefinitionRunLogsSQL, successCutoff, failureCutoff, dualReadCutoff, batchSize)
		if result.Error != nil {
			return deleted, result.Error
		}
		deleted += result.RowsAffected
		if result.RowsAffected < int64(batchSize) {
			break
		}
	}
	return deleted, nil
}
