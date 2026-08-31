package jobs

import (
	"context"
	"fmt"
	"sync"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

var (
	jobMonitoringRunnerMu sync.RWMutex
	jobMonitoringRunner   jobmonitoring.Runner
)

// ConfigureJobMonitoringRunner wires the job-monitoring application service.
// It must be called once during process composition, before tasks can run.
func ConfigureJobMonitoringRunner(runner jobmonitoring.Runner) {
	jobMonitoringRunnerMu.Lock()
	defer jobMonitoringRunnerMu.Unlock()
	jobMonitoringRunner = runner
}

func configuredJobMonitoringRunner() (jobmonitoring.Runner, error) {
	jobMonitoringRunnerMu.RLock()
	defer jobMonitoringRunnerMu.RUnlock()
	if jobMonitoringRunner == nil {
		return nil, fmt.Errorf("job monitoring runner is not configured")
	}
	return jobMonitoringRunner, nil
}

func archiveJobMonitoring(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	policy := taskSection(config, "policy")
	refreshMessage := ""
	if taskSectionBool(policy, "refresh_monitor_definitions", false) {
		monitorDefinitionMaterializationMu.Lock()
		refreshResult, refreshErr := materializePublishedDefinitions(ctx, nil, "job_monitoring_archive")
		monitorDefinitionMaterializationMu.Unlock()
		if refreshErr != nil {
			return taskRunResult{}, fmt.Errorf("refresh published monitor definitions before archive: %w; diagnostics=%v", refreshErr, refreshResult)
		}
		refreshMessage = fmt.Sprintf(" definitions=%v stored_definitions=%v skipped_definitions=%v", refreshResult["definitions"], refreshResult["stored_definitions"], refreshResult["skipped_definitions"])
	}
	runner, err := configuredJobMonitoringRunner()
	if err != nil {
		return taskRunResult{}, err
	}
	result, err := runner.Archive(ctx, config)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{Message: fmt.Sprintf("archived clusters=%d jobs=%d events=%d histories=%d samples=%d node_samples=%d skipped_samples=%d skipped_node_samples=%d backfill_jobs=%d backfill_samples=%d backfill_node_samples=%d backfill_errors=%d cleaned=%d skipped=%d query_ms=%d archive_ms=%d accounting_ms=%d cleanup_ms=%d%s", result.Clusters, result.Jobs, result.Events, result.Histories, result.Samples, result.NodeSamples, result.SkippedSamples, result.SkippedNodeSamples, result.BackfilledJobs, result.BackfilledSamples, result.BackfilledNodeSamples, result.BackfillErrors, result.Cleaned, result.Skipped, result.QueryDurationMS, result.ArchiveDurationMS, result.AccountingDurationMS, result.CleanupDurationMS, refreshMessage)}, nil
}

func backfillJobHistory(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	runner, err := configuredJobMonitoringRunner()
	if err != nil {
		return taskRunResult{}, err
	}
	result, err := runner.Backfill(ctx, config)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{Message: fmt.Sprintf("backfilled clusters=%d jobs=%d samples=%d node_samples=%d errors=%d missing_current_jobs=%d missing_current_skipped=%d missing_current_errors=%d skipped=%d", result.Clusters, result.BackfilledJobs, result.BackfilledSamples, result.BackfilledNodeSamples, result.BackfillErrors, result.MissingCurrentJobs, result.MissingCurrentSkipped, result.MissingCurrentErrors, result.Skipped)}, nil
}

func archiveJobAccounting(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	runner, err := configuredJobMonitoringRunner()
	if err != nil {
		return taskRunResult{}, err
	}
	result, err := runner.ArchiveAccounting(ctx, config)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{Message: fmt.Sprintf("accounting clusters=%d histories=%d skipped=%d accounting_ms=%d", result.Clusters, result.Histories, result.Skipped, result.AccountingDurationMS)}, nil
}

func cleanupJobArchive(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	runner, err := configuredJobMonitoringRunner()
	if err != nil {
		return taskRunResult{}, err
	}
	result, err := runner.Cleanup(ctx, config)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{Message: fmt.Sprintf("cleaned=%d", result.Cleaned)}, nil
}
