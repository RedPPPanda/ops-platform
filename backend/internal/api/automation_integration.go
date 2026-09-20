package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	alertnotification "ops-platform/backend/internal/alert/notification"
	"ops-platform/backend/internal/automation"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

type AutomationIntegration struct {
	db *gorm.DB
}

func NewAutomationIntegration(db *gorm.DB) *AutomationIntegration {
	return &AutomationIntegration{db: db}
}

func (integration *AutomationIntegration) ExecuteHTTPRequest(ctx context.Context, request automation.HTTPRequest) (models.JSONB, error) {
	connectorKey := strings.TrimSpace(request.ConnectorKey)
	if connectorKey == "" {
		return nil, fmt.Errorf("HTTP connector is required")
	}
	var connector models.AlertNotificationChannel
	if err := integration.db.Where("(key = ? OR definition_key = ?) AND enabled = ?", connectorKey, connectorKey, true).Order("id DESC").First(&connector).Error; err != nil {
		return nil, fmt.Errorf("enabled HTTP connector not found: %s", connectorKey)
	}
	if strings.ToLower(strings.TrimSpace(connector.Type)) != "webhook" {
		return nil, fmt.Errorf("connector %s is not an HTTP webhook", connectorKey)
	}
	timeoutSeconds := request.TimeoutSeconds
	if timeoutSeconds <= 0 {
		timeoutSeconds = 10
	}
	if timeoutSeconds > 300 {
		timeoutSeconds = 300
	}
	config := ensureJSONB(connector.Config)
	result, err := (alertnotification.WebhookSender{MaxBodyBytes: 2 << 20}).Send(ctx, alertnotification.WebhookRequest{
		URL: configString(config, "url", ""), Method: configString(config, "method", http.MethodPost),
		ContentType: configString(config, "content_type", "application/json"),
		Headers:     configStringMap(configObjectFromJSONB(config, "headers")), Payload: request.Body,
		Timeout: time.Duration(timeoutSeconds) * time.Second,
	})
	if err != nil {
		return nil, err
	}
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP connector %s returned status %d", connectorKey, result.StatusCode)
	}
	var responseBody map[string]any
	if err := json.Unmarshal([]byte(result.Body), &responseBody); err != nil {
		return nil, fmt.Errorf("decode HTTP connector response: %w", err)
	}
	return models.JSONB{"status_code": result.StatusCode, "body": responseBody, "operation": request.Operation}, nil
}

func (integration *AutomationIntegration) ResolveUserEmail(ctx context.Context, username, connectorKey string) (models.JSONB, bool, error) {
	username = strings.TrimSpace(username)
	connectorKey = strings.TrimSpace(connectorKey)
	if username == "" || connectorKey == "" {
		return nil, false, fmt.Errorf("username and email connector are required")
	}
	var config models.UserEmailSyncConfig
	if err := integration.db.Where("key = ? AND enabled = ?", connectorKey, true).First(&config).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, fmt.Errorf("enabled email connector not found: %s", connectorKey)
		}
		return nil, false, err
	}
	if _, err := SyncUserEmailOneNow(ctx, username, config.ID); err != nil {
		if strings.Contains(err.Error(), "user email not found") {
			return nil, false, nil
		}
		return nil, false, err
	}
	var mapping models.UserEmailMapping
	if err := integration.db.Where("LOWER(username) = LOWER(?) AND enabled = ?", username, true).First(&mapping).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return models.JSONB{"username": username, "email": mapping.Email, "source": "connector", "connector": connectorKey}, true, nil
}

func (integration *AutomationIntegration) SendNotification(ctx context.Context, request automation.NotificationRequest) (models.JSONB, error) {
	if strings.TrimSpace(request.IdempotencyKey) == "" {
		return nil, fmt.Errorf("notification idempotency key is required")
	}
	var existing models.AlertNotificationDelivery
	deduplicationQuery := integration.db.Where("fingerprint = ? AND status = ?", request.IdempotencyKey, "success")
	if request.RepeatIntervalSeconds > 0 {
		cutoff := time.Now().Add(-time.Duration(request.RepeatIntervalSeconds) * time.Second)
		deduplicationQuery = deduplicationQuery.Where("COALESCE(sent_at, created_at) >= ?", cutoff)
	}
	err := deduplicationQuery.Order("COALESCE(sent_at, created_at) DESC").First(&existing).Error
	if err == nil {
		return automationNotificationOutput(existing), nil
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	var channel models.AlertNotificationChannel
	err = integration.db.Where("(key = ? OR definition_key = ?) AND enabled = ?", request.ChannelKey, request.ChannelKey, true).Order("id DESC").First(&channel).Error
	if err != nil {
		return nil, fmt.Errorf("enabled notification channel not found: %s", request.ChannelKey)
	}
	channel.Config = cloneNotificationConfig(channel.Config)
	applyAutomationRecipient(&channel, request.Recipient, request.Subject)
	if request.RecipientOnly {
		applyAutomationRecipientOnly(&channel)
	}
	if strings.TrimSpace(request.ContentType) != "" {
		channel.Config["content_type"] = request.ContentType
	}
	if len(request.InlineImages) > 0 {
		channel.Config["inline_images"] = request.InlineImages
	}
	payload, err := json.Marshal(automationNotificationPayload(channel, request))
	if err != nil {
		return nil, err
	}
	delivery := models.AlertNotificationDelivery{
		PolicyKey: "automation", ChannelID: channel.ID, ChannelKey: channel.Key,
		Fingerprint: request.IdempotencyKey, EventStatus: "automation", NotifyAction: "workflow",
		Status: "pending", RequestPayload: string(payload), Subject: request.Subject, Attempt: 1,
	}
	result, err := executeAlertNotificationDelivery(ctx, channel, delivery, time.Now())
	if err != nil {
		// The delivery row is still useful on failure: callers that persist
		// extension delivery outcomes need the HTTP/provider status and the
		// durable delivery id even when the sender returns an error.
		return automationNotificationSendOutput(result), err
	}
	if request.RepeatIntervalSeconds > 0 && strings.TrimSpace(request.CooldownKey) != "" && result.Delivery.Status == "success" {
		sentAt := time.Now()
		if result.Delivery.SentAt != nil {
			sentAt = *result.Delivery.SentAt
		}
		cooldown := models.AutomationNotificationCooldown{
			CooldownKey: request.CooldownKey,
			ExpiresAt:   sentAt.Add(time.Duration(request.RepeatIntervalSeconds) * time.Second),
		}
		if result.Delivery.ID > 0 {
			cooldown.SourceDeliveryID = &result.Delivery.ID
		}
		if err := integration.db.Where("cooldown_key = ?", cooldown.CooldownKey).Assign(cooldown).FirstOrCreate(&cooldown).Error; err != nil {
			return nil, err
		}
	}
	return automationNotificationSendOutput(result), nil
}

func automationNotificationPayload(channel models.AlertNotificationChannel, request automation.NotificationRequest) models.JSONB {
	config := ensureJSONB(channel.Config)
	payload := models.JSONB{
		"subject": request.Subject,
		"text":    request.Content,
		"user":    request.Recipient,
		"source":  "automation",
	}
	if !strings.EqualFold(strings.TrimSpace(channel.Type), "webhook") {
		return payload
	}

	// The regular alert-event path renders the configured Feishu template.
	// Automation notifications do not have an AlertEvent to render, so use
	// the same Feishu bot envelope when the webhook configuration declares a
	// msg_type template. Other webhook consumers keep the historical generic
	// automation payload unchanged.
	template := strings.ToLower(configString(config, "template", ""))
	if !strings.Contains(strings.ToLower(strings.TrimSpace(channel.Key)), "feishu") && !strings.Contains(template, "msg_type") {
		return payload
	}
	text := strings.TrimSpace(request.Content)
	if subject := strings.TrimSpace(request.Subject); subject != "" {
		if text != "" {
			text = subject + "\n\n" + text
		} else {
			text = subject
		}
	}
	return models.JSONB{
		"msg_type": "text",
		"content":  models.JSONB{"text": text},
	}
}

func applyAutomationRecipient(channel *models.AlertNotificationChannel, recipient, subject string) {
	switch strings.ToLower(strings.TrimSpace(channel.Type)) {
	case "email":
		channel.Config["to"] = []string{recipient}
		channel.Config["subject"] = subject
	case "platform":
		channel.Config["target_type"] = "fixed"
		channel.Config["usernames"] = []string{recipient}
	}
}

func applyAutomationRecipientOnly(channel *models.AlertNotificationChannel) {
	if !strings.EqualFold(strings.TrimSpace(channel.Type), "email") {
		return
	}
	// Some configured email channels may carry operational cc/bcc values.
	// A caller that explicitly requests recipient-only delivery must not
	// inherit those additional recipients.
	channel.Config["cc"] = []string{}
	channel.Config["bcc"] = []string{}
}

func cloneNotificationConfig(source models.JSONB) models.JSONB {
	result := models.JSONB{}
	for key, value := range source {
		result[key] = value
	}
	return result
}

func automationNotificationOutput(delivery models.AlertNotificationDelivery) models.JSONB {
	return models.JSONB{"delivery_id": delivery.ID, "status": delivery.Status, "response_status": delivery.ResponseStatus}
}

func automationNotificationSendOutput(result AlertNotificationSendResult) models.JSONB {
	output := models.JSONB{
		"delivery_id":     result.Delivery.ID,
		"status":          result.Delivery.Status,
		"response_status": result.ResponseStatus,
	}
	if strings.TrimSpace(result.ResponseBody) != "" {
		output["response_body"] = result.ResponseBody
	}
	if strings.TrimSpace(result.Error) != "" {
		output["error"] = result.Error
	}
	return output
}
