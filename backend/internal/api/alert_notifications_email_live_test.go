package api

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestEmailChannelLive(t *testing.T) {
	if os.Getenv("OPS_RUN_EMAIL_TEST") != "1" {
		t.Skip("set OPS_RUN_EMAIL_TEST=1 to send a real test email")
	}
	configPath := strings.TrimSpace(os.Getenv("OPS_EMAIL_TEST_CONFIG"))
	if configPath == "" {
		t.Fatal("OPS_EMAIL_TEST_CONFIG must point to an external email channel JSON file")
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var channel models.AlertNotificationChannel
	if err := json.Unmarshal(data, &channel); err != nil {
		t.Fatal(err)
	}
	channel.Config["subject"] = "运维平台邮件通道测试"
	status, response, err := executeEmailAlertNotification(context.Background(), channel, `{"message":"邮件查询接口与 SMTP 通道已接通。这是一封受控测试邮件，无需处理。","status":"test","severity":"info"}`)
	if err != nil {
		t.Fatal(err)
	}
	if status != 250 || response != "email sent" {
		t.Fatalf("unexpected SMTP response: status=%d response=%q", status, response)
	}
}
