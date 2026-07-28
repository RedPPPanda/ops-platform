package api

import (
	"context"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

type jobMonitoringRunner struct{}

// NewJobMonitoringRunner adapts the existing implementation to the application
// boundary. Its internals can now move without changing scheduler callers.
func NewJobMonitoringRunner() jobmonitoring.Runner {
	return jobMonitoringRunner{}
}

func (jobMonitoringRunner) Archive(ctx context.Context, config models.JSONB) (jobmonitoring.ArchiveResult, error) {
	return ArchiveJobMonitoring(ctx, config)
}

func (jobMonitoringRunner) Backfill(ctx context.Context, config models.JSONB) (jobmonitoring.ArchiveResult, error) {
	return BackfillJobHistory(ctx, config)
}

func (jobMonitoringRunner) ArchiveAccounting(ctx context.Context, config models.JSONB) (jobmonitoring.ArchiveResult, error) {
	return ArchiveJobAccounting(ctx, config)
}

func (jobMonitoringRunner) Cleanup(ctx context.Context, config models.JSONB) (jobmonitoring.ArchiveResult, error) {
	return CleanupJobArchive(ctx, config)
}
