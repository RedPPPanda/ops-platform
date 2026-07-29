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
	input := jobHealthTriggerInput(models.AlertEventHistory{
		ID: 8, ClusterID: 2, Hostname: "123", AlertRule: models.AlertRule{DefinitionKey: "job-health-idle-window-ratio"},
	})
	if input["event_id"] != uint(8) || input["job_id"] != "123" || input["alert_rule_key"] != "job-health-idle-window-ratio" {
		t.Fatalf("unexpected trigger input: %#v", input)
	}
}
