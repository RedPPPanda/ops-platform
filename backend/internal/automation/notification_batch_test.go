package automation

import (
	"strings"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestNotificationAggregationUsesAdjustableFlatConfig(t *testing.T) {
	node := Node{Config: models.JSONB{
		"aggregation_enabled": "true", "aggregation_group_key": "{{ resolve_email.email }}",
		"aggregation_delay_seconds": 120, "aggregation_max_wait_cycles": 4,
		"aggregation_item_template": "任务 {{ load_job.job.job_id }}",
	}}
	config := notificationAggregationFromNode(node)
	if !config.Enabled || config.DelaySeconds != 120 || config.MaxWaitCycles != 4 || config.GroupKey != "{{ resolve_email.email }}" || config.ItemTemplate == "" {
		t.Fatalf("unexpected aggregation config: %#v", config)
	}
}

func TestNotificationAggregationDefaultsToTenMinutesAndSixWaits(t *testing.T) {
	config := notificationAggregationFromNode(Node{Config: models.JSONB{"aggregation_enabled": true}})
	if config.DelaySeconds != 600 || config.MaxWaitCycles != 6 || !config.IncludeInlineImages {
		t.Fatalf("defaults = %#v, want 600 seconds and 6 waits", config)
	}
}

func TestNotificationBatchKeyDoesNotMixRecipients(t *testing.T) {
	first := notificationBatchKey(8, "send_email", "ops-email", "a@example.com")
	if first == notificationBatchKey(8, "send_email", "ops-email", "b@example.com") {
		t.Fatal("different recipients must not share a batch")
	}
	if first != notificationBatchKey(8, "send_email", "ops-email", "a@example.com") {
		t.Fatal("batch key must be stable for retry and restart safety")
	}
}

func TestNotificationBatchRequestBuildsOneDigest(t *testing.T) {
	batch := models.AutomationNotificationBatch{ID: 42, ChannelKey: "ops-email", Recipient: "user@example.com", Subject: "任务异常通知", ContentType: "text/html; charset=UTF-8", Items: models.JSONB{"items": []any{
		models.JSONB{"content": "<div>任务 A <img src=\"cid:job-resource-chart\"></div>", "inline_images": []InlineImage{{ContentID: "job-resource-chart", Filename: "a.png", MimeType: "image/png", Data: "AAA"}}},
		models.JSONB{"content": "<div>任务 B <img src=\"cid:job-resource-chart\"></div>", "inline_images": []InlineImage{{ContentID: "job-resource-chart", Filename: "b.png", MimeType: "image/png", Data: "BBB"}}},
	}}}
	request, err := notificationBatchRequest(batch)
	if err != nil {
		t.Fatal(err)
	}
	if request.IdempotencyKey != "automation:batch:42" || request.Recipient != "user@example.com" || !strings.Contains(request.Subject, "2 个任务") || !strings.Contains(request.Content, "任务 A") || !strings.Contains(request.Content, "任务 B") || strings.Contains(request.Content, "<ol>") || !strings.Contains(request.Content, "任务 1") || !strings.Contains(request.Content, "任务 2") || !strings.Contains(request.Content, "cid:job-resource-chart-1-1") || !strings.Contains(request.Content, "cid:job-resource-chart-2-1") || len(request.InlineImages) != 2 || request.InlineImages[0].ContentID == request.InlineImages[1].ContentID {
		t.Fatalf("unexpected digest request: %#v", request)
	}
}

func TestNotificationBatchUniqueItemsUsesStableTaskKey(t *testing.T) {
	items := []models.JSONB{
		{"item_key": "automation:cooldown:cluster:job-1:idle", "content": "first"},
		{"item_key": "automation:cooldown:cluster:job-1:idle", "content": "refiring"},
		{"item_key": "automation:cooldown:cluster:job-2:idle", "content": "second"},
	}
	unique := notificationBatchUniqueItems(items)
	if len(unique) != 2 || unique[0]["content"] != "first" || unique[1]["content"] != "second" {
		t.Fatalf("unexpected unique items: %#v", unique)
	}
}
