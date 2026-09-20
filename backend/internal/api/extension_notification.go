package api

import (
	"context"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"ops-platform/backend/internal/automation"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

const extensionDevelopmentEmail = "jiahao@runyuchina.com"

// ExtensionNotificationSender adapts the common extension notification
// capability to the platform's existing channel and delivery implementation.
// Extensions provide logical user recipients; this adapter alone is allowed to
// resolve an email address or materialize a channel-specific payload.
type ExtensionNotificationSender struct {
	integration *AutomationIntegration
}

func NewExtensionNotificationSender(db *gorm.DB) *ExtensionNotificationSender {
	return &ExtensionNotificationSender{integration: NewAutomationIntegration(db)}
}

func (sender *ExtensionNotificationSender) Send(ctx context.Context, request extensions.NotificationRequest) (extensions.NotificationResult, error) {
	if sender == nil || sender.integration == nil {
		return extensions.NotificationResult{}, fmt.Errorf("extension notification integration is not configured")
	}
	if strings.TrimSpace(request.IdempotencyKey) == "" {
		return extensions.NotificationResult{}, fmt.Errorf("extension notification idempotency key is required")
	}
	if len(request.Recipients) != 1 {
		return extensions.NotificationResult{}, fmt.Errorf("extension notification currently requires exactly one logical recipient")
	}
	metadata := ensureJSONB(request.Metadata)
	channelKey := strings.TrimSpace(fmt.Sprint(metadata["channel_key"]))
	if channelKey == "" || channelKey == "<nil>" {
		return extensions.NotificationResult{}, fmt.Errorf("extension notification channel_key is required")
	}
	var channel models.AlertNotificationChannel
	if err := sender.integration.db.Where("(key = ? OR definition_key = ?) AND enabled = ?", channelKey, channelKey, true).Order("id DESC").First(&channel).Error; err != nil {
		return extensions.NotificationResult{}, fmt.Errorf("enabled notification channel not found: %s", channelKey)
	}
	recipientRef := request.Recipients[0]
	recipient := strings.TrimSpace(recipientRef.Key)
	if recipient == "" {
		return extensions.NotificationResult{}, fmt.Errorf("extension notification recipient is empty")
	}
	recipientOnly := false
	switch strings.ToLower(strings.TrimSpace(channel.Type)) {
	case "email":
		if !strings.EqualFold(strings.TrimSpace(recipientRef.Type), "user") {
			return extensions.NotificationResult{}, fmt.Errorf("email extension notifications require a logical user recipient")
		}
		connectorKey := strings.TrimSpace(fmt.Sprint(metadata["email_connector_key"]))
		resolved, err := resolveExtensionEmailRecipient(ctx, sender.integration, recipient, connectorKey)
		if err != nil {
			return extensions.NotificationResult{}, err
		}
		recipient = resolved
		recipientOnly = true
	case "webhook", "platform":
		// Webhook and platform channels keep the logical username in their
		// payload/recipient selector. They never need a guessed email address.
	default:
		return extensions.NotificationResult{}, fmt.Errorf("unsupported extension notification channel type: %s", channel.Type)
	}
	inlineImages := make([]automation.InlineImage, 0, len(request.InlineImages))
	for _, image := range request.InlineImages {
		inlineImages = append(inlineImages, automation.InlineImage{ContentID: image.ContentID, Filename: image.Filename, MimeType: image.MimeType, Data: image.Data})
	}
	output, err := sender.integration.SendNotification(ctx, automation.NotificationRequest{
		ChannelKey:            channelKey,
		Recipient:             recipient,
		RecipientOnly:         recipientOnly,
		Subject:               request.Subject,
		Content:               request.Content,
		IdempotencyKey:        request.IdempotencyKey,
		ContentType:           request.ContentType,
		RepeatIntervalSeconds: request.RepeatIntervalSeconds,
		InlineImages:          inlineImages,
	})
	partialResult := extensionNotificationResultFromOutput(output)
	if err != nil {
		return partialResult, err
	}
	if !strings.EqualFold(strings.TrimSpace(fmt.Sprint(output["status"])), "success") {
		return partialResult, fmt.Errorf("extension notification delivery did not succeed: %s", strings.TrimSpace(fmt.Sprint(output["status"])))
	}
	deliveryID := storageQuotaAlertUint(output["delivery_id"])
	if deliveryID == 0 {
		return partialResult, fmt.Errorf("extension notification delivery returned no delivery id")
	}
	var delivery models.AlertNotificationDelivery
	if err := sender.integration.db.Where("id = ?", deliveryID).First(&delivery).Error; err != nil {
		return partialResult, err
	}
	if !strings.EqualFold(strings.TrimSpace(delivery.Status), "success") {
		partialResult.DeliveryID = deliveryID
		partialResult.Status = delivery.Status
		partialResult.ProviderStatus = delivery.ResponseStatus
		partialResult.ResponseBody = delivery.ResponseBody
		partialResult.ProviderError = delivery.Error
		return partialResult, fmt.Errorf("notification delivery %d has status %s", deliveryID, delivery.Status)
	}
	sentAt := time.Now().UTC()
	if delivery.SentAt != nil {
		sentAt = delivery.SentAt.UTC()
	}
	return extensions.NotificationResult{
		DeliveryID: deliveryID, Status: delivery.Status, SentAt: &sentAt,
		ProviderStatus: delivery.ResponseStatus, ResponseBody: delivery.ResponseBody,
		ProviderError: delivery.Error,
	}, nil
}

func extensionNotificationResultFromOutput(output models.JSONB) extensions.NotificationResult {
	result := extensions.NotificationResult{
		DeliveryID:     storageQuotaAlertUint(output["delivery_id"]),
		Status:         strings.TrimSpace(fmt.Sprint(output["status"])),
		ProviderStatus: intFromNotificationOutput(output["response_status"]),
		ResponseBody:   strings.TrimSpace(fmt.Sprint(output["response_body"])),
		ProviderError:  strings.TrimSpace(fmt.Sprint(output["error"])),
	}
	if result.ResponseBody == "<nil>" {
		result.ResponseBody = ""
	}
	if result.ProviderError == "<nil>" {
		result.ProviderError = ""
	}
	return result
}

func intFromNotificationOutput(raw any) int {
	switch value := raw.(type) {
	case int:
		return value
	case int8:
		return int(value)
	case int16:
		return int(value)
	case int32:
		return int(value)
	case int64:
		return int(value)
	case uint:
		return int(value)
	case uint64:
		return int(value)
	case float64:
		return int(value)
	case float32:
		return int(value)
	default:
		return 0
	}
}

func resolveExtensionEmailRecipient(ctx context.Context, integration *AutomationIntegration, username, connectorKey string) (string, error) {
	username = strings.TrimSpace(username)
	connectorKey = strings.TrimSpace(connectorKey)
	if username == "" || connectorKey == "" {
		return "", fmt.Errorf("extension email recipient and connector are required")
	}
	var config models.UserEmailSyncConfig
	if err := integration.db.Where("key = ? AND enabled = ?", connectorKey, true).First(&config).Error; err != nil {
		return "", fmt.Errorf("enabled email connector not found: %s", connectorKey)
	}
	endpoint, err := url.Parse(strings.TrimSpace(config.URL))
	if err != nil || endpoint.Scheme == "" || endpoint.Hostname() == "" {
		return "", fmt.Errorf("email connector %s has an invalid endpoint", connectorKey)
	}
	if endpoint.Scheme != "http" && endpoint.Scheme != "https" {
		return "", fmt.Errorf("email connector %s has an unsupported endpoint scheme", connectorKey)
	}
	if extensionEndpointIsLoopback(endpoint) {
		// A loopback connector is the explicit development boundary. Do not
		// query it and do not allow a real user's address to enter the send path.
		return extensionDevelopmentEmail, nil
	}
	output, found, err := integration.ResolveUserEmail(ctx, username, connectorKey)
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("user email not found from connector: %s", username)
	}
	address, err := mail.ParseAddress(strings.TrimSpace(fmt.Sprint(output["email"])))
	if err != nil || strings.TrimSpace(address.Address) == "" {
		return "", fmt.Errorf("connector returned an invalid email for user: %s", username)
	}
	return strings.TrimSpace(address.Address), nil
}

func extensionEndpointIsLoopback(endpoint *url.URL) bool {
	host := strings.ToLower(strings.TrimSpace(endpoint.Hostname()))
	if host == "localhost" {
		return true
	}
	if parsed := net.ParseIP(host); parsed != nil {
		return parsed.IsLoopback()
	}
	return false
}
