package api

import (
	"encoding/json"
	"testing"

	"ops-platform/backend/internal/automation"
	"ops-platform/backend/internal/models"
)

func TestAutomationNotificationPayloadUsesFeishuEnvelopeForConfiguredFeishuWebhook(t *testing.T) {
	payload := automationNotificationPayload(models.AlertNotificationChannel{
		Key:  "feishu-webhook",
		Type: "webhook",
		Config: models.JSONB{
			"template": `{"msg_type":"text","content":{"text":"{{message}}"}}`,
		},
	}, automation.NotificationRequest{
		Subject:   "OOM 风险预警",
		Content:   "JobID：123456\n风险节点：cnode01",
		Recipient: "alice",
	})

	if got := string(mustJSON(t, payload)); got != `{"content":{"text":"OOM 风险预警\n\nJobID：123456\n风险节点：cnode01"},"msg_type":"text"}` {
		t.Fatalf("unexpected Feishu payload: %s", got)
	}
}

func TestAutomationNotificationPayloadKeepsGenericWebhookPayload(t *testing.T) {
	payload := automationNotificationPayload(models.AlertNotificationChannel{
		Key:  "local-webhook",
		Type: "webhook",
		Config: models.JSONB{
			"template": `{"text":"{{message}}"}`,
		},
	}, automation.NotificationRequest{Subject: "subject", Content: "content", Recipient: "alice"})

	if got := string(mustJSON(t, payload)); got != `{"source":"automation","subject":"subject","text":"content","user":"alice"}` {
		t.Fatalf("unexpected generic webhook payload: %s", got)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func TestApplyAutomationRecipientOnlyClearsConfiguredCopies(t *testing.T) {
	channel := models.AlertNotificationChannel{
		Type: "email",
		Config: models.JSONB{
			"to":  []string{"old@example.com"},
			"cc":  []string{"operator@example.com"},
			"bcc": []string{"audit@example.com"},
		},
	}

	applyAutomationRecipient(&channel, "jiahao@runyuchina.com", "测试告警")
	applyAutomationRecipientOnly(&channel)

	if got := configStringListValue(channel.Config["to"]); len(got) != 1 || got[0] != "jiahao@runyuchina.com" {
		t.Fatalf("unexpected primary recipient: %#v", got)
	}
	if got := configStringListValue(channel.Config["cc"]); len(got) != 0 {
		t.Fatalf("recipient-only email must clear cc, got %#v", got)
	}
	if got := configStringListValue(channel.Config["bcc"]); len(got) != 0 {
		t.Fatalf("recipient-only email must clear bcc, got %#v", got)
	}
}
