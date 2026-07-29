package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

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
	err := integration.db.Where("fingerprint = ? AND status = ?", request.IdempotencyKey, "success").Order("id DESC").First(&existing).Error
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
	payload, err := json.Marshal(models.JSONB{
		"subject": request.Subject,
		"text":    request.Content,
		"user":    request.Recipient,
		"source":  "automation",
	})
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
		return nil, err
	}
	return models.JSONB{
		"delivery_id":     result.Delivery.ID,
		"status":          result.Delivery.Status,
		"response_status": result.ResponseStatus,
	}, nil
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
