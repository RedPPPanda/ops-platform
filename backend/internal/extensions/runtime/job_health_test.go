package runtime

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestStableJobIDUsesStableJobLabelsOnly(t *testing.T) {
	if got := stableJobID(models.AlertEvent{Hostname: "cnode01"}); got != "" {
		t.Fatalf("missing job labels should not use hostname as job id: %q", got)
	}
	if got := stableJobID(models.AlertEvent{Hostname: "cnode01", Labels: models.JSONB{"job_id": "123"}}); got != "123" {
		t.Fatalf("job_id = %q, want 123", got)
	}
	if got := stableJobID(models.AlertEvent{Labels: models.JSONB{"job_id": "internal-123", "array_display_id": "123"}}); got != "123" {
		t.Fatalf("array_display_id should be preferred, got %q", got)
	}
}

func TestEligibleRunningJobRequiresFreshRunningState(t *testing.T) {
	now := time.Now().UTC()
	base := models.JobCurrent{Active: true, State: "RUNNING", User: "alice", LastSeenAt: now.Add(-time.Minute)}
	if !eligibleRunningJob(base, now, 5*time.Minute) {
		t.Fatal("running job should be eligible")
	}
	for _, state := range []string{"PENDING", "COMPLETED", "FAILED"} {
		job := base
		job.State = state
		if eligibleRunningJob(job, now, 5*time.Minute) {
			t.Fatalf("state %s should not be eligible", state)
		}
	}
}
