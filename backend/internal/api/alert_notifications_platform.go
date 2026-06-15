package api

import (
	"encoding/json"
	"fmt"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func resolvePlatformNotificationRecipients(channel models.AlertNotificationChannel, delivery models.AlertNotificationDelivery) ([]models.User, error) {
	config := ensureJSONB(channel.Config)
	targetType := defaultString(configString(config, "target_type", ""), "event_user")
	usersByID := map[uint]models.User{}

	for _, username := range configStringListValue(config["usernames"]) {
		addPlatformNotificationUserByName(usersByID, username)
	}
	for _, role := range configStringListValue(config["roles"]) {
		addPlatformNotificationUsersByRole(usersByID, role)
	}

	if targetType == "event_user" || targetType == "event_and_fixed" {
		eventUsers, err := platformNotificationEventUsers(delivery, config)
		if err != nil {
			return nil, err
		}
		for _, user := range eventUsers {
			usersByID[user.ID] = user
		}
	}

	result := make([]models.User, 0, len(usersByID))
	for _, user := range usersByID {
		result = append(result, user)
	}
	return result, nil
}

func addPlatformNotificationUserByName(users map[uint]models.User, username string) {
	username = strings.TrimSpace(username)
	if username == "" {
		return
	}
	var user models.User
	if err := database.DB.Where("username = ? AND status = ?", username, "active").First(&user).Error; err == nil {
		users[user.ID] = user
	}
}

func addPlatformNotificationUsersByRole(users map[uint]models.User, role string) {
	role = strings.TrimSpace(role)
	if role == "" {
		return
	}
	var rows []models.User
	if err := database.DB.Where("role = ? AND status = ?", role, "active").Find(&rows).Error; err != nil {
		return
	}
	for _, user := range rows {
		users[user.ID] = user
	}
}

func platformNotificationEventUsers(delivery models.AlertNotificationDelivery, config models.JSONB) ([]models.User, error) {
	var event models.AlertEvent
	if delivery.AlertEventID == nil || *delivery.AlertEventID == 0 {
		return nil, nil
	}
	if err := database.DB.Where("id = ?", *delivery.AlertEventID).First(&event).Error; err != nil {
		return nil, err
	}
	labelKeys := configStringListValue(config["event_user_label_keys"])
	if len(labelKeys) == 0 {
		labelKeys = []string{"user", "job_user", "owner", "username", "account"}
	}
	usernames := map[string]struct{}{}
	labels := ensureJSONB(event.Labels)
	for _, key := range labelKeys {
		if value := strings.TrimSpace(fmt.Sprint(labels[key])); value != "" && value != "<nil>" {
			usernames[value] = struct{}{}
		}
	}
	result := make([]models.User, 0, len(usernames))
	for username := range usernames {
		var user models.User
		if err := database.DB.Where("username = ? AND status = ?", username, "active").First(&user).Error; err == nil {
			result = append(result, user)
		}
	}
	return result, nil
}

func platformNotificationTitleContent(payload string) (string, string) {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(payload), &parsed); err == nil {
		if text := strings.TrimSpace(fmt.Sprint(parsed["text"])); text != "" && text != "<nil>" {
			lines := strings.Split(text, "\n")
			title := strings.TrimSpace(lines[0])
			if len([]rune(title)) > 80 {
				title = string([]rune(title)[:80])
			}
			return defaultString(title, "告警通知"), text
		}
	}
	text := strings.TrimSpace(payload)
	if text == "" {
		text = "告警通知"
	}
	title := text
	if len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}
	return title, text
}

func platformNotificationActionURL(config models.JSONB, delivery models.AlertNotificationDelivery) string {
	if actionURL := strings.TrimSpace(configString(config, "action_url", "")); actionURL != "" {
		return actionURL
	}
	if delivery.AlertEventID != nil && *delivery.AlertEventID != 0 {
		return "/alert-events"
	}
	return "/"
}

func platformMessageSourceKey(delivery models.AlertNotificationDelivery, recipientID uint) string {
	return fmt.Sprintf(
		"alert:%s:%s:%s:%s:%d",
		delivery.PolicyKey,
		delivery.ChannelKey,
		delivery.Fingerprint,
		delivery.EventStatus,
		recipientID,
	)
}

func platformMessageContext(delivery models.AlertNotificationDelivery) models.JSONB {
	return models.JSONB{
		"policy_key":     delivery.PolicyKey,
		"channel_key":    delivery.ChannelKey,
		"fingerprint":    delivery.Fingerprint,
		"event_status":   delivery.EventStatus,
		"notify_action":  delivery.NotifyAction,
		"alert_event_id": delivery.AlertEventID,
		"alert_rule_id":  delivery.AlertRuleID,
	}
}

func alertDeliverySeverity(delivery models.AlertNotificationDelivery) string {
	if delivery.AlertEventID == nil || *delivery.AlertEventID == 0 {
		return "info"
	}
	var event models.AlertEvent
	if err := database.DB.Select("severity").Where("id = ?", *delivery.AlertEventID).First(&event).Error; err != nil {
		return "info"
	}
	return defaultString(event.Severity, "info")
}
