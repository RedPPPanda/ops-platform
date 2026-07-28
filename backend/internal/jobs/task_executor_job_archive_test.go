package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

type fakeJobMonitoringRunner struct {
	archiveResult jobmonitoring.ArchiveResult
	archiveErr    error
	called        string
}

func (runner *fakeJobMonitoringRunner) Archive(context.Context, models.JSONB) (jobmonitoring.ArchiveResult, error) {
	runner.called = "archive"
	return runner.archiveResult, runner.archiveErr
}

func (runner *fakeJobMonitoringRunner) Backfill(context.Context, models.JSONB) (jobmonitoring.ArchiveResult, error) {
	runner.called = "backfill"
	return runner.archiveResult, runner.archiveErr
}

func (runner *fakeJobMonitoringRunner) ArchiveAccounting(context.Context, models.JSONB) (jobmonitoring.ArchiveResult, error) {
	runner.called = "accounting"
	return runner.archiveResult, runner.archiveErr
}

func (runner *fakeJobMonitoringRunner) Cleanup(context.Context, models.JSONB) (jobmonitoring.ArchiveResult, error) {
	runner.called = "cleanup"
	return runner.archiveResult, runner.archiveErr
}

func withJobMonitoringRunner(t *testing.T, runner jobmonitoring.Runner) {
	t.Helper()
	jobMonitoringRunnerMu.Lock()
	previous := jobMonitoringRunner
	jobMonitoringRunner = runner
	jobMonitoringRunnerMu.Unlock()
	t.Cleanup(func() {
		jobMonitoringRunnerMu.Lock()
		jobMonitoringRunner = previous
		jobMonitoringRunnerMu.Unlock()
	})
}

func TestArchiveJobMonitoringUsesConfiguredRunner(t *testing.T) {
	runner := &fakeJobMonitoringRunner{archiveResult: jobmonitoring.ArchiveResult{Clusters: 2, Jobs: 7}}
	withJobMonitoringRunner(t, runner)

	result, err := archiveJobMonitoring(context.Background(), models.JSONB{"policy": models.JSONB{}})
	if err != nil {
		t.Fatalf("archiveJobMonitoring() error = %v", err)
	}
	if runner.called != "archive" {
		t.Fatalf("runner call = %q, want archive", runner.called)
	}
	if !strings.Contains(result.Message, "clusters=2 jobs=7") {
		t.Fatalf("unexpected result message: %q", result.Message)
	}
}

func TestBackfillJobHistoryPropagatesRunnerError(t *testing.T) {
	wantErr := errors.New("backfill unavailable")
	runner := &fakeJobMonitoringRunner{archiveErr: wantErr}
	withJobMonitoringRunner(t, runner)

	_, err := backfillJobHistory(context.Background(), models.JSONB{})
	if !errors.Is(err, wantErr) {
		t.Fatalf("backfillJobHistory() error = %v, want %v", err, wantErr)
	}
}
