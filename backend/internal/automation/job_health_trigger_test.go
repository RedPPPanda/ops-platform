package automation

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestJobHealthCondition(t *testing.T) {
	tests := map[string]string{"idle": "idle", "overloaded": "overrun", "overrun": "overrun", "gpu_low": "unhealthy", "normal": ""}
	for input, want := range tests {
		if got := jobHealthCondition(input); got != want {
			t.Fatalf("jobHealthCondition(%q) = %q; want %q", input, got, want)
		}
	}
}

func TestJobHealthTriggerInput(t *testing.T) {
	input := jobHealthTriggerInput(models.JobEvent{ID: 8, ClusterID: 2, JobID: "123", FromHealth: "normal", ToHealth: "idle"})
	if input["event_id"] != uint(8) || input["job_id"] != "123" || input["to_health"] != "idle" {
		t.Fatalf("unexpected trigger input: %#v", input)
	}
}
