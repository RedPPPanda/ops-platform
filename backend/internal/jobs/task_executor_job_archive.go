package jobs

import (
	"context"
	"fmt"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/models"
)

func archiveJobMonitoring(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	result, err := api.ArchiveJobMonitoring(ctx, config)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{Message: fmt.Sprintf("archived clusters=%d jobs=%d events=%d histories=%d samples=%d node_samples=%d skipped_samples=%d skipped_node_samples=%d backfill_jobs=%d backfill_samples=%d backfill_node_samples=%d backfill_errors=%d cleaned=%d skipped=%d query_ms=%d archive_ms=%d accounting_ms=%d cleanup_ms=%d", result.Clusters, result.Jobs, result.Events, result.Histories, result.Samples, result.NodeSamples, result.SkippedSamples, result.SkippedNodeSamples, result.BackfilledJobs, result.BackfilledSamples, result.BackfilledNodeSamples, result.BackfillErrors, result.Cleaned, result.Skipped, result.QueryDurationMS, result.ArchiveDurationMS, result.AccountingDurationMS, result.CleanupDurationMS)}, nil
}

func backfillJobHistory(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	result, err := api.BackfillJobHistory(ctx, config)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{Message: fmt.Sprintf("backfilled clusters=%d jobs=%d samples=%d node_samples=%d errors=%d missing_current_jobs=%d missing_current_skipped=%d missing_current_errors=%d skipped=%d", result.Clusters, result.BackfilledJobs, result.BackfilledSamples, result.BackfilledNodeSamples, result.BackfillErrors, result.MissingCurrentJobs, result.MissingCurrentSkipped, result.MissingCurrentErrors, result.Skipped)}, nil
}

func archiveJobAccounting(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	result, err := api.ArchiveJobAccounting(ctx, config)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{Message: fmt.Sprintf("accounting clusters=%d histories=%d skipped=%d accounting_ms=%d", result.Clusters, result.Histories, result.Skipped, result.AccountingDurationMS)}, nil
}

func cleanupJobArchive(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	result, err := api.CleanupJobArchive(ctx, config)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{Message: fmt.Sprintf("cleaned=%d", result.Cleaned)}, nil
}
