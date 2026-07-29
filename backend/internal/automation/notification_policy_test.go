package automation

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestNotificationIdempotencyKeyOncePerJob(t *testing.T) {
	run := &models.AutomationWorkflowRun{ID: 99, WorkflowID: 9, Context: models.JSONB{
		"load_job": models.JSONB{"cluster": models.JSONB{"code": "hanhai25"}, "job": models.JSONB{"job_id": "180942"}},
	}}
	node := Node{ID: "send_email", Config: models.JSONB{
		"delivery_policy": "once_per_key", "deduplication_key": "{{ load_job.cluster.code }}:{{ load_job.job.job_id }}",
	}}
	got, err := notificationIdempotencyKey(run, node)
	if err != nil {
		t.Fatal(err)
	}
	if got != "automation:9:send_email:hanhai25:180942" {
		t.Fatalf("unexpected idempotency key: %s", got)
	}
}

func TestJobResourceNoticeDoesNotExposeInternalStatus(t *testing.T) {
	title, summary := jobResourceNotice("idle")
	if title != "计算资源持续低利用" || summary == "" {
		t.Fatalf("unexpected notice: %q %q", title, summary)
	}
}
