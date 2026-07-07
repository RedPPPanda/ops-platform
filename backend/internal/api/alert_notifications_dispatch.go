package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

type AlertNotificationDispatchOptions struct {
	PolicyKeys  map[string]struct{}
	ChannelKeys map[string]struct{}
	Status      map[string]struct{}
	Limit       int
}

type AlertNotificationDispatchResult struct {
	Events     int `json:"events"`
	Matched    int `json:"matched"`
	Sent       int `json:"sent"`
	Skipped    int `json:"skipped"`
	Failed     int `json:"failed"`
	Configured int `json:"configured"`
}

type AlertNotificationSendResult struct {
	Delivery       AlertNotificationDeliveryResponse `json:"delivery"`
	ResponseStatus int                               `json:"response_status"`
	ResponseBody   string                            `json:"response_body"`
	Error          string                            `json:"error"`
}

type alertNotificationRoute struct {
	ChannelKey            string
	On                    map[string]struct{}
	RepeatIntervalSeconds int
	Template              string
	Context               models.JSONB
}

func DispatchAlertNotificationsNow(ctx context.Context, options AlertNotificationDispatchOptions) (AlertNotificationDispatchResult, error) {
	if err := syncAlertNotificationConfigProjection(); err != nil {
		return AlertNotificationDispatchResult{}, err
	}
	result := AlertNotificationDispatchResult{}
	var policies []models.AlertNotificationPolicy
	if err := database.DB.Where("definition_source = ? AND enabled = ?", alertNotificationDefinitionSource, true).
		Order("priority ASC, id ASC").
		Find(&policies).Error; err != nil {
		return result, err
	}
	var channels []models.AlertNotificationChannel
	if err := database.DB.Where("definition_source = ? AND enabled = ?", alertNotificationDefinitionSource, true).Find(&channels).Error; err != nil {
		return result, err
	}
	channelByKey := map[string]models.AlertNotificationChannel{}
	for _, channel := range channels {
		channelByKey[channel.Key] = channel
	}
	result.Configured = len(policies)

	statuses := notificationStringKeys(options.Status)
	if len(statuses) == 0 {
		statuses = []string{"firing", "acknowledged", "resolved"}
	}
	limit := options.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var events []models.AlertEvent
	if err := database.DB.Preload("AlertRule").Preload("Cluster").Preload("Node").
		Where("status IN ?", statuses).
		Order("updated_at DESC, last_fired_at DESC, id DESC").
		Limit(limit).
		Find(&events).Error; err != nil {
		return result, err
	}
	result.Events = len(events)

	now := time.Now()
	for _, event := range events {
		if event.Status != "firing" {
			if event.Status == "resolved" {
				if _, err := updatePlatformMessagesForResolvedAlert(event, now); err != nil {
					result.Failed++
				}
			}
			continue
		}
		for _, policy := range policies {
			if !alertNotificationPolicyAllowed(policy, options.PolicyKeys) || !alertNotificationPolicyMatches(policy, event) {
				continue
			}
			for _, route := range alertNotificationPolicyRoutes(policy) {
				if !alertNotificationActionAllowed(route, event.Status) {
					continue
				}
				channel, ok := channelByKey[route.ChannelKey]
				if !ok || !alertNotificationChannelAllowed(channel, options.ChannelKeys) {
					result.Skipped++
					continue
				}
				result.Matched++
				if !shouldSendAlertNotification(event, policy, channel, route, now) {
					result.Skipped++
					continue
				}
				if err := sendAlertNotification(ctx, event, policy, channel, route, now); err != nil {
					result.Failed++
					continue
				}
				result.Sent++
			}
		}
	}
	return result, nil
}

func alertNotificationPolicyAllowed(policy models.AlertNotificationPolicy, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	if _, ok := allowed[policy.DefinitionKey]; ok {
		return true
	}
	_, ok := allowed[policy.Key]
	return ok
}

func alertNotificationChannelAllowed(channel models.AlertNotificationChannel, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	if _, ok := allowed[channel.DefinitionKey]; ok {
		return true
	}
	_, ok := allowed[channel.Key]
	return ok
}

func alertNotificationPolicyMatches(policy models.AlertNotificationPolicy, event models.AlertEvent) bool {
	match := ensureJSONB(policy.Match)
	if !alertNotificationMatchStringList(match, "severity", event.Severity) {
		return false
	}
	if !alertNotificationMatchStringList(match, "status", event.Status) {
		return false
	}
	if !alertNotificationMatchStringList(match, "rule_key", event.AlertRule.Key, event.AlertRule.DefinitionKey, event.MetricKey) {
		return false
	}
	if !alertNotificationMatchStringList(match, "cluster_code", event.Cluster.Code) {
		return false
	}
	if !alertNotificationMatchStringList(match, "hostname", event.Hostname) {
		return false
	}
	return true
}

func alertNotificationMatchStringList(config models.JSONB, key string, values ...string) bool {
	raw, ok := config[key]
	if !ok || raw == nil {
		return true
	}
	allowed := stringSetFromAny(raw)
	if len(allowed) == 0 {
		return true
	}
	for _, value := range values {
		if _, ok := allowed[strings.TrimSpace(value)]; ok {
			return true
		}
	}
	return false
}

func alertNotificationPolicyRoutes(policy models.AlertNotificationPolicy) []alertNotificationRoute {
	raw := ensureJSONB(policy.Routes)["items"]
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	routes := make([]alertNotificationRoute, 0, len(items))
	for _, item := range items {
		routeConfig, ok := item.(map[string]any)
		if !ok {
			continue
		}
		repeat := policy.RepeatIntervalSeconds
		if rawRepeat, ok := routeConfig["repeat_interval_seconds"]; ok {
			repeat = intFromAny(rawRepeat, policy.RepeatIntervalSeconds)
		}
		if repeat < 0 {
			repeat = policy.RepeatIntervalSeconds
		}
		routes = append(routes, alertNotificationRoute{
			ChannelKey:            strings.TrimSpace(fmt.Sprint(routeConfig["channel_key"])),
			On:                    stringSetFromAny(routeConfig["on"]),
			RepeatIntervalSeconds: repeat,
			Template:              strings.TrimSpace(fmt.Sprint(routeConfig["template"])),
			Context:               configObjectFromMap(routeConfig, "context"),
		})
	}
	return routes
}

func alertNotificationActionAllowed(route alertNotificationRoute, status string) bool {
	if strings.TrimSpace(route.ChannelKey) == "" {
		return false
	}
	if len(route.On) == 0 {
		return status == "firing"
	}
	_, ok := route.On[status]
	return ok
}

func shouldSendAlertNotification(event models.AlertEvent, policy models.AlertNotificationPolicy, channel models.AlertNotificationChannel, route alertNotificationRoute, now time.Time) bool {
	if event.Status != "firing" {
		return false
	}
	var delivery models.AlertNotificationDelivery
	err := database.DB.Where(
		"alert_event_id = ? AND policy_id = ? AND channel_id = ? AND event_status = ?",
		event.ID, policy.ID, channel.ID, event.Status,
	).Order("sent_at DESC NULLS LAST, id DESC").First(&delivery).Error
	if err != nil {
		return true
	}
	if delivery.SentAt == nil {
		return false
	}
	return route.RepeatIntervalSeconds > 0 && now.Sub(*delivery.SentAt) >= time.Duration(route.RepeatIntervalSeconds)*time.Second
}

func alertNotificationHasSuccessfulStatus(event models.AlertEvent, policy models.AlertNotificationPolicy, channel models.AlertNotificationChannel, status string) bool {
	var count int64
	if err := database.DB.Model(&models.AlertNotificationDelivery{}).Where(
		"alert_event_id = ? AND policy_id = ? AND channel_id = ? AND event_status = ? AND status = ?",
		event.ID, policy.ID, channel.ID, status, "success",
	).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

func sendAlertNotification(ctx context.Context, event models.AlertEvent, policy models.AlertNotificationPolicy, channel models.AlertNotificationChannel, route alertNotificationRoute, now time.Time) error {
	payload := renderAlertNotificationPayload(event, policy, channel, route)
	delivery := models.AlertNotificationDelivery{
		AlertEventID:   notificationUintPtr(event.ID),
		AlertRuleID:    notificationUintPtr(event.AlertRuleID),
		PolicyID:       notificationUintPtr(policy.ID),
		PolicyKey:      policy.Key,
		ChannelID:      channel.ID,
		ChannelKey:     channel.Key,
		Fingerprint:    event.Fingerprint,
		EventStatus:    event.Status,
		NotifyAction:   event.Status,
		Status:         "pending",
		RequestPayload: payload,
		Attempt:        1,
	}
	_, err := executeAlertNotificationDelivery(ctx, channel, delivery, now)
	return err
}

func executeAlertNotificationDelivery(ctx context.Context, channel models.AlertNotificationChannel, delivery models.AlertNotificationDelivery, now time.Time) (AlertNotificationSendResult, error) {
	if err := database.DB.Create(&delivery).Error; err != nil {
		return AlertNotificationSendResult{}, err
	}
	responseStatus, responseBody, err := executeAlertNotification(ctx, channel, delivery)
	sentAt := now
	updates := map[string]any{
		"response_status": responseStatus,
		"response_body":   truncateNotificationText(responseBody, 4096),
		"sent_at":         &sentAt,
	}
	if err != nil {
		updates["status"] = "failed"
		updates["error"] = truncateNotificationText(err.Error(), 4096)
		_ = database.DB.Model(&models.AlertNotificationDelivery{}).Where("id = ?", delivery.ID).Updates(updates).Error
		_ = database.DB.Preload("Channel").Preload("Policy").Preload("AlertEvent").Preload("AlertRule").First(&delivery, delivery.ID).Error
		return AlertNotificationSendResult{
			Delivery:       alertNotificationDeliveryResponse(delivery),
			ResponseStatus: responseStatus,
			ResponseBody:   truncateNotificationText(responseBody, 4096),
			Error:          truncateNotificationText(err.Error(), 4096),
		}, err
	}
	updates["status"] = "success"
	if err := database.DB.Model(&models.AlertNotificationDelivery{}).Where("id = ?", delivery.ID).Updates(updates).Error; err != nil {
		return AlertNotificationSendResult{}, err
	}
	_ = database.DB.Preload("Channel").Preload("Policy").Preload("AlertEvent").Preload("AlertRule").First(&delivery, delivery.ID).Error
	return AlertNotificationSendResult{
		Delivery:       alertNotificationDeliveryResponse(delivery),
		ResponseStatus: responseStatus,
		ResponseBody:   truncateNotificationText(responseBody, 4096),
	}, nil
}

func executeAlertNotification(ctx context.Context, channel models.AlertNotificationChannel, delivery models.AlertNotificationDelivery) (int, string, error) {
	switch strings.ToLower(strings.TrimSpace(channel.Type)) {
	case "webhook":
		return executeWebhookAlertNotification(ctx, channel, delivery.RequestPayload)
	case "email":
		return executeEmailAlertNotification(ctx, channel, delivery.RequestPayload)
	case "platform":
		return executePlatformAlertNotification(ctx, channel, delivery)
	default:
		return 0, "", fmt.Errorf("unsupported alert notification channel type: %s", channel.Type)
	}
}

func executePlatformAlertNotification(ctx context.Context, channel models.AlertNotificationChannel, delivery models.AlertNotificationDelivery) (int, string, error) {
	select {
	case <-ctx.Done():
		return 0, "", ctx.Err()
	default:
	}
	recipients, err := resolvePlatformNotificationRecipients(channel, delivery)
	if err != nil {
		return 0, "", err
	}
	if len(recipients) == 0 {
		return 0, "", fmt.Errorf("no platform message recipients resolved")
	}
	title, content := platformNotificationTitleContent(delivery.RequestPayload)
	config := ensureJSONB(channel.Config)
	category := defaultString(configString(config, "category", ""), "alert")
	severity := configString(config, "severity", "")
	actionURL := platformNotificationActionURL(config, delivery)
	created := 0
	for _, recipient := range recipients {
		message, err := CreateUserMessage(UserMessageCreateInput{
			RecipientID:  recipient.ID,
			SourceType:   "alert",
			SourceID:     delivery.Fingerprint,
			SourceKey:    platformMessageSourceKey(delivery, recipient.ID),
			Category:     category,
			Severity:     defaultString(severity, alertDeliverySeverity(delivery)),
			Title:        title,
			Content:      content,
			ActionURL:    actionURL,
			Context:      platformMessageContext(delivery),
			DeliveryID:   &delivery.ID,
			AlertEventID: delivery.AlertEventID,
			AlertRuleID:  delivery.AlertRuleID,
		})
		if err != nil {
			return 0, "", err
		}
		if message.ID != 0 {
			created++
		}
	}
	return 200, fmt.Sprintf("platform messages delivered: %d", created), nil
}

func executeWebhookAlertNotification(ctx context.Context, channel models.AlertNotificationChannel, payload string) (int, string, error) {
	url := configString(channel.Config, "url", "")
	if url == "" {
		return 0, "", fmt.Errorf("webhook url is required")
	}
	method := strings.ToUpper(configString(channel.Config, "method", "POST"))
	timeout := time.Duration(configInt(channel.Config, "timeout_seconds", 5)) * time.Second
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, url, bytes.NewBufferString(payload))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", defaultString(configString(channel.Config, "content_type", ""), "application/json"))
	for key, value := range configStringMap(configObjectFromJSONB(channel.Config, "headers")) {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, string(body), fmt.Errorf("webhook returned status %d", resp.StatusCode)
	}
	if err := alertNotificationWebhookBusinessError(body); err != nil {
		return resp.StatusCode, string(body), err
	}
	return resp.StatusCode, string(body), nil
}

func alertNotificationWebhookBusinessError(body []byte) error {
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}
	for _, key := range []string{"code", "errcode"} {
		if raw, ok := parsed[key]; ok && notificationResponseCode(raw) != 0 {
			message := defaultString(strings.TrimSpace(fmt.Sprint(parsed["msg"])), strings.TrimSpace(fmt.Sprint(parsed["errmsg"])))
			if message == "" {
				message = "webhook business error"
			}
			return fmt.Errorf("%s=%v: %s", key, raw, message)
		}
	}
	return nil
}

func notificationResponseCode(raw any) int {
	switch typed := raw.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case int64:
		return int(typed)
	case string:
		value, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil {
			return value
		}
	}
	return 0
}

func stringSetFromAny(raw any) map[string]struct{} {
	result := map[string]struct{}{}
	switch typed := raw.(type) {
	case []any:
		for _, item := range typed {
			if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
				result[value] = struct{}{}
			}
		}
	case []string:
		for _, item := range typed {
			if value := strings.TrimSpace(item); value != "" {
				result[value] = struct{}{}
			}
		}
	case string:
		if value := strings.TrimSpace(typed); value != "" {
			result[value] = struct{}{}
		}
	}
	return result
}

func intFromAny(raw any, fallback int) int {
	switch typed := raw.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return fallback
	}
}

func truncateNotificationText(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	return value[:limit]
}

func notificationUintPtr(value uint) *uint {
	if value == 0 {
		return nil
	}
	return &value
}

func notificationStringKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}
