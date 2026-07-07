package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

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

func updatePlatformMessagesForResolvedAlert(event models.AlertEvent, now time.Time) (int, error) {
	var messages []models.UserMessage
	if err := database.DB.Where(
		"alert_event_id = ? AND source_type = ? AND source_key LIKE ?",
		event.ID, "alert", "%:firing:%",
	).Find(&messages).Error; err != nil {
		return 0, err
	}

	resolvedAt := now
	if event.ResolvedAt != nil {
		resolvedAt = *event.ResolvedAt
	}
	updated := 0
	for _, message := range messages {
		context := ensureJSONB(message.Context)
		context["event_status"] = "resolved"
		context["notify_action"] = "resolved"
		context["recovered"] = true
		context["resolved_at"] = resolvedAt.Format(time.RFC3339)

		title := platformRecoveredMessageTitle(message.Title)
		content := platformRecoveredMessageContent(message.Content, resolvedAt)
		if err := database.DB.Model(&models.UserMessage{}).Where("id = ?", message.ID).Updates(map[string]any{
			"title":   title,
			"content": content,
			"context": context,
		}).Error; err != nil {
			return updated, err
		}
		updated++
	}
	return updated, nil
}

func platformRecoveredMessageTitle(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "告警通知"
	}
	if strings.Contains(title, "已恢复") {
		return truncateRunes(title, 160)
	}
	return truncateRunes(title+"（已恢复）", 160)
}

func platformRecoveredMessageContent(content string, resolvedAt time.Time) string {
	content = strings.TrimSpace(content)
	if content == "" {
		content = "告警通知"
	}
	lines := strings.Split(content, "\n")
	replaced := false
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "状态：") {
			lines[i] = "状态：已恢复"
			replaced = true
			break
		}
	}
	if !replaced {
		lines = append(lines, "状态：已恢复")
	}
	resolvedText := "恢复时间：" + resolvedAt.Format("2006-01-02 15:04:05")
	for _, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "恢复时间：") {
			return strings.Join(lines, "\n")
		}
	}
	lines = append(lines, resolvedText)
	return strings.Join(lines, "\n")
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if limit <= 0 || len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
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
