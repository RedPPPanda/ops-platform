package automation

import (
	"testing"
	"time"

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
	alertEventID := uint(7)
	observedAt := time.Date(2026, 8, 6, 8, 46, 54, 382677000, time.FixedZone("CST", 8*60*60))
	input := jobHealthTriggerInput(models.AlertEventHistory{
		ID: 8, AlertEventID: &alertEventID, ClusterID: 2, Hostname: "123", OccurredAt: observedAt,
		AlertRule: models.AlertRule{DefinitionKey: "job-health-idle-window-ratio"},
	})
	if input["event_id"] != uint(8) || input["alert_event_id"] != uint(7) || input["job_id"] != "123" || input["alert_rule_key"] != "job-health-idle-window-ratio" {
		t.Fatalf("unexpected trigger input: %#v", input)
	}
	if input["observed_at"] != "2026-08-06T08:46:54.382677+08:00" {
		t.Fatalf("observed_at = %#v; want RFC3339Nano", input["observed_at"])
	}
}

func TestJobHealthCooldownFingerprintMatchesPublishedDeliveryKey(t *testing.T) {
	event := models.AlertEventHistory{
		ClusterID: 7,
		Hostname:  "fallback-job",
		Labels:    models.JSONB{"job_id": "12345"},
		AlertRule: models.AlertRule{DefinitionKey: "job-health-idle-window-ratio"},
	}
	node := Node{ID: "send_email", Config: models.JSONB{
		"delivery_policy":   "once_per_interval",
		"deduplication_key": "{{ load_job.cluster.code }}:{{ load_job.job.job_id }}:{{ trigger.alert_rule_key }}",
	}}
	got, err := jobHealthCooldownFingerprint(9, event, node, "hanhai22")
	if err != nil {
		t.Fatal(err)
	}
	if got != "automation:9:send_email:hanhai22:12345:job-health-idle-window-ratio" {
		t.Fatalf("unexpected cooldown fingerprint: %s", got)
	}
}

func TestJobHealthCurrentEligibility(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.Local)
	tests := []struct {
		name string
		job  models.JobCurrent
		want bool
	}{
		{name: "fresh active", job: models.JobCurrent{Active: true, LastSeenAt: now.Add(-time.Minute)}, want: true},
		{name: "inactive", job: models.JobCurrent{Active: false, LastSeenAt: now.Add(-time.Minute)}},
		{name: "terminal", job: models.JobCurrent{Active: true, Terminal: true, LastSeenAt: now.Add(-time.Minute)}},
		{name: "stale", job: models.JobCurrent{Active: true, LastSeenAt: now.Add(-6 * time.Minute)}},
		{name: "unknown freshness", job: models.JobCurrent{Active: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, _, err := jobHealthCurrentEligibility(test.job, now, 5*time.Minute)
			if err != nil || got != test.want {
				t.Fatalf("eligible=%v err=%v, want %v", got, err, test.want)
			}
		})
	}
}

func TestJobHealthAlertEligibility(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name  string
		event models.AlertEvent
		want  bool
	}{
		{name: "firing", event: models.AlertEvent{Status: "firing"}, want: true},
		{name: "resolved status", event: models.AlertEvent{Status: "resolved"}},
		{name: "resolved timestamp", event: models.AlertEvent{Status: "firing", ResolvedAt: &now}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, _ := jobHealthAlertEligibility(test.event)
			if got != test.want {
				t.Fatalf("eligible=%v, want %v", got, test.want)
			}
		})
	}
}

func TestJobHealthRunRequiresEligibilityCheck(t *testing.T) {
	tests := []struct {
		name string
		run  *models.AutomationWorkflowRun
		want bool
	}{
		{name: "alert event", run: &models.AutomationWorkflowRun{TriggerType: "alert_event"}, want: true},
		{name: "job alert retry", run: &models.AutomationWorkflowRun{TriggerType: "retry", Input: models.JSONB{"event_type": "alert_firing"}}, want: true},
		{name: "unrelated retry", run: &models.AutomationWorkflowRun{TriggerType: "retry", Input: models.JSONB{"event_type": "manual"}}},
		{name: "manual preview", run: &models.AutomationWorkflowRun{TriggerType: "manual"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := jobHealthRunRequiresEligibilityCheck(test.run); got != test.want {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
}
