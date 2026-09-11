package jobs

import (
	"context"
	"errors"
	"strings"
	"testing"

	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func withMonitorDefinitionDualReadRunner(t *testing.T, runner func(context.Context, uint, string) (gin.H, error)) {
	t.Helper()
	previous := runMonitorDefinitionCurrentJobDualRead
	previousWait := waitForJobMonitoringArchive
	runMonitorDefinitionCurrentJobDualRead = runner
	waitForJobMonitoringArchive = func(context.Context) error { return nil }
	t.Cleanup(func() {
		runMonitorDefinitionCurrentJobDualRead = previous
		waitForJobMonitoringArchive = previousWait
	})
}

func TestRunMonitorDefinitionDualReadPropagatesGateStatus(t *testing.T) {
	config := models.JSONB{
		"query":  models.JSONB{"monitor_definition_id": 42},
		"policy": models.JSONB{"enabled": true},
	}
	tests := []struct {
		name       string
		gateStatus string
		wantStatus string
		wantError  bool
	}{
		{name: "success", gateStatus: "success"},
		{name: "platform lag", gateStatus: "degraded", wantStatus: "degraded"},
		{name: "business mismatch", gateStatus: "failed", wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			withMonitorDefinitionDualReadRunner(t, func(context.Context, uint, string) (gin.H, error) {
				return gin.H{"gate_status": test.gateStatus, "matched": 8, "mismatched": 0, "missing_in_platform": 0, "missing_in_definition": 0}, nil
			})
			result, err := runMonitorDefinitionDualRead(context.Background(), config)
			if (err != nil) != test.wantError {
				t.Fatalf("runMonitorDefinitionDualRead() error = %v, wantError %v", err, test.wantError)
			}
			if result.Status != test.wantStatus {
				t.Fatalf("runMonitorDefinitionDualRead() status = %q, want %q", result.Status, test.wantStatus)
			}
			if !strings.Contains(result.Message, "gate="+test.gateStatus) {
				t.Fatalf("runMonitorDefinitionDualRead() message = %q", result.Message)
			}
		})
	}
}

func TestRunMonitorDefinitionDualReadPropagatesExecutionError(t *testing.T) {
	wantErr := errors.New("comparison unavailable")
	withMonitorDefinitionDualReadRunner(t, func(context.Context, uint, string) (gin.H, error) {
		return nil, wantErr
	})
	_, err := runMonitorDefinitionDualRead(context.Background(), models.JSONB{
		"query": models.JSONB{"monitor_definition_id": 42}, "policy": models.JSONB{"enabled": true},
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("runMonitorDefinitionDualRead() error = %v, want %v", err, wantErr)
	}
}

func TestRunMonitorDefinitionDualReadStopsWhenArchiveIsNotReady(t *testing.T) {
	previousWait := waitForJobMonitoringArchive
	waitForJobMonitoringArchive = func(context.Context) error { return errors.New("archive failed") }
	t.Cleanup(func() { waitForJobMonitoringArchive = previousWait })

	_, err := runMonitorDefinitionDualRead(context.Background(), models.JSONB{
		"query": models.JSONB{"monitor_definition_id": 42}, "policy": models.JSONB{"enabled": true},
	})
	if err == nil || !strings.Contains(err.Error(), "archive failed") {
		t.Fatalf("runMonitorDefinitionDualRead() error = %v", err)
	}
}

func TestNormalizeMonitorDefinitionCollectConfigAddsCleanupDefaults(t *testing.T) {
	normalized, err := normalizeMonitorDefinitionCollectConfig(models.JSONB{"policy": models.JSONB{"enabled": true}})
	if err != nil {
		t.Fatalf("normalizeMonitorDefinitionCollectConfig() error = %v", err)
	}
	policy, ok := configMap(normalized, "policy")
	if !ok || !taskSectionBool(policy, "cleanup_run_logs", false) {
		t.Fatalf("cleanup defaults missing: %#v", normalized)
	}
	for _, key := range []string{"success_retention_seconds", "failure_retention_seconds", "dual_read_retention_seconds", "cleanup_batch_size", "cleanup_max_batches"} {
		if taskSectionInt(policy, key, 0) <= 0 {
			t.Fatalf("cleanup default %s missing: %#v", key, policy)
		}
	}
}
