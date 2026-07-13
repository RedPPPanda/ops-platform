package api

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func executeUserEmailAlertNotification(ctx context.Context, channel models.AlertNotificationChannel, delivery models.AlertNotificationDelivery) (int, string, error) {
	config := ensureJSONB(channel.Config)
	usernames, err := userEmailNotificationUsernames(delivery, config)
	if err != nil {
		return 0, "", err
	}
	if len(usernames) == 0 {
		return userEmailMissingRecipientResult(ctx, channel, delivery, config, "no user resolved")
	}
	recipients := make([]string, 0, len(usernames))
	missing := make([]string, 0)
	suppressed := make([]string, 0)
	severity := userEmailNotificationSeverity(delivery)
	for _, username := range usernames {
		if !userEmailNotificationPreferenceAllows(username, severity, config) {
			suppressed = append(suppressed, username)
			continue
		}
		mapping, ok, err := findEnabledUserEmailMapping(username)
		if err != nil {
			return 0, "", err
		}
		if !ok || strings.TrimSpace(mapping.Email) == "" {
			missing = append(missing, username)
			continue
		}
		recipients = append(recipients, strings.TrimSpace(mapping.Email))
	}
	recipients = uniqueNonEmptyStrings(recipients)
	if len(recipients) == 0 {
		return userEmailMissingRecipientResult(ctx, channel, delivery, config, "no enabled email mapping for users: "+strings.Join(missing, ", "))
	}
	smtpChannel, err := userEmailSMTPChannel(channel, recipients)
	if err != nil {
		return 0, "", err
	}
	status, body, err := executeUserEmailWithRetry(ctx, smtpChannel, delivery.RequestPayload, config)
	detail := fmt.Sprintf("user email delivered to %d recipient(s)", len(recipients))
	if len(missing) > 0 {
		detail += "; missing mappings: " + strings.Join(missing, ", ")
	}
	if len(suppressed) > 0 {
		detail += "; suppressed by preferences: " + strings.Join(suppressed, ", ")
	}
	if strings.TrimSpace(body) != "" {
		detail += "; " + body
	}
	return status, detail, err
}

func userEmailNotificationSeverity(delivery models.AlertNotificationDelivery) string {
	if delivery.AlertEventID != nil && *delivery.AlertEventID != 0 {
		var event models.AlertEvent
		if err := database.DB.Select("severity").Where("id = ?", *delivery.AlertEventID).First(&event).Error; err == nil {
			return event.Severity
		}
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(delivery.RequestPayload), &parsed); err == nil {
		if value := strings.TrimSpace(fmt.Sprint(parsed["severity"])); value != "" && value != "<nil>" {
			return value
		}
	}
	return "warning"
}

func userEmailNotificationPreferenceAllows(username string, severity string, config models.JSONB) bool {
	if !boolFromAnyWithDefault(config["respect_user_preferences"], true) {
		return true
	}
	var pref models.UserNotificationPreference
	if err := database.DB.Where("LOWER(username) = LOWER(?)", strings.TrimSpace(username)).First(&pref).Error; err != nil {
		return true
	}
	if !pref.EmailEnabled {
		return false
	}
	return severityRank(severity) >= severityRank(defaultString(pref.MinSeverity, "warning"))
}

func boolFromAnyWithDefault(raw any, fallback bool) bool {
	if raw == nil {
		return fallback
	}
	return boolFromAny(raw)
}

func severityRank(severity string) int {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "critical":
		return 3
	case "warning":
		return 2
	case "info":
		return 1
	default:
		return 2
	}
}

func executeUserEmailWithRetry(ctx context.Context, smtpChannel models.AlertNotificationChannel, payload string, config models.JSONB) (int, string, error) {
	attempts := configInt(config, "retry_attempts", 1)
	if attempts <= 0 {
		attempts = 1
	}
	delay := time.Duration(configInt(config, "retry_delay_seconds", 2)) * time.Second
	var lastStatus int
	var lastBody string
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		lastStatus, lastBody, lastErr = executeEmailAlertNotification(ctx, smtpChannel, payload)
		if lastErr == nil {
			if attempt > 1 {
				lastBody = fmt.Sprintf("%s; succeeded after %d attempts", strings.TrimSpace(lastBody), attempt)
			}
			return lastStatus, lastBody, nil
		}
		if attempt < attempts && delay > 0 {
			select {
			case <-ctx.Done():
				return lastStatus, lastBody, ctx.Err()
			case <-time.After(delay):
			}
		}
	}
	if attempts > 1 && lastErr != nil {
		lastErr = fmt.Errorf("%w; failed after %d attempts", lastErr, attempts)
	}
	return lastStatus, lastBody, lastErr
}

func userEmailNotificationUsernames(delivery models.AlertNotificationDelivery, config models.JSONB) ([]string, error) {
	usernames := []string{}
	usernames = append(usernames, userEmailUsernamesFromPayload(delivery.RequestPayload)...)
	if delivery.AlertEventID != nil && *delivery.AlertEventID != 0 {
		var event models.AlertEvent
		if err := database.DB.Where("id = ?", *delivery.AlertEventID).First(&event).Error; err != nil {
			return nil, err
		}
		usernames = append(usernames, userEmailUsernamesFromEvent(event, config)...)
	}
	return uniqueNonEmptyStrings(usernames), nil
}

func userEmailUsernamesFromPayload(payload string) []string {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(payload), &parsed); err != nil {
		return nil
	}
	result := []string{}
	for _, key := range []string{"user", "username", "job_user", "owner"} {
		if value := strings.TrimSpace(fmt.Sprint(parsed[key])); value != "" && value != "<nil>" && value != "-" {
			result = append(result, value)
		}
	}
	if rawDigest, ok := parsed["digest"].(map[string]any); ok {
		if value := strings.TrimSpace(fmt.Sprint(rawDigest["user"])); value != "" && value != "<nil>" && value != "-" {
			result = append(result, value)
		}
		if rawEvents, ok := rawDigest["events"].([]any); ok {
			for _, rawEvent := range rawEvents {
				event, ok := rawEvent.(map[string]any)
				if !ok {
					continue
				}
				if value := strings.TrimSpace(fmt.Sprint(event["user"])); value != "" && value != "<nil>" && value != "-" {
					result = append(result, value)
				}
			}
		}
	}
	return result
}

func userEmailUsernamesFromEvent(event models.AlertEvent, config models.JSONB) []string {
	keys := configStringListValue(config["recipient_user_fields"])
	if len(keys) == 0 {
		keys = []string{"user", "job_user", "owner", "username", "account"}
	}
	labels := ensureJSONB(event.Labels)
	result := make([]string, 0, len(keys))
	for _, key := range keys {
		if value := strings.TrimSpace(fmt.Sprint(labels[key])); value != "" && value != "<nil>" && value != "-" {
			result = append(result, value)
		}
	}
	return result
}

func userEmailSMTPChannel(channel models.AlertNotificationChannel, recipients []string) (models.AlertNotificationChannel, error) {
	config := ensureJSONB(channel.Config)
	smtpKey := strings.TrimSpace(configString(config, "smtp_channel_key", ""))
	var smtpChannel models.AlertNotificationChannel
	if smtpKey != "" {
		if err := database.DB.
			Where("(key = ? OR definition_key = ?) AND type = ?", smtpKey, smtpKey, "email").
			First(&smtpChannel).Error; err != nil {
			return models.AlertNotificationChannel{}, fmt.Errorf("smtp channel not found: %s", smtpKey)
		}
	} else {
		smtpChannel = channel
	}
	smtpConfig := ensureJSONB(smtpChannel.Config)
	for key, value := range config {
		switch key {
		case "smtp_channel_key", "recipient_user_fields", "missing_recipient_action", "fallback_channel_key":
			continue
		default:
			smtpConfig[key] = value
		}
	}
	smtpConfig["to"] = recipients
	if subject := strings.TrimSpace(configString(config, "subject", "")); subject != "" {
		smtpConfig["subject"] = subject
	}
	if _, ok := smtpConfig["content_type"]; !ok {
		smtpConfig["content_type"] = "text/plain; charset=UTF-8"
	}
	smtpChannel.Type = "email"
	smtpChannel.Config = smtpConfig
	return smtpChannel, nil
}

func userEmailMissingRecipientResult(ctx context.Context, channel models.AlertNotificationChannel, delivery models.AlertNotificationDelivery, config models.JSONB, reason string) (int, string, error) {
	if status, body, ok, err := executeUserEmailFallback(ctx, channel, delivery, config, reason); ok || err != nil {
		return status, body, err
	}
	action := defaultString(strings.ToLower(strings.TrimSpace(configString(config, "missing_recipient_action", ""))), "skip")
	message := "skipped: " + reason
	if action == "fail" {
		return 0, "", fmt.Errorf("%s", message)
	}
	return 204, message, nil
}

func executeUserEmailFallback(ctx context.Context, channel models.AlertNotificationChannel, delivery models.AlertNotificationDelivery, config models.JSONB, reason string) (int, string, bool, error) {
	fallbackKey := strings.TrimSpace(configString(config, "fallback_channel_key", ""))
	if fallbackKey == "" {
		return 0, "", false, nil
	}
	var fallback models.AlertNotificationChannel
	if err := database.DB.Where("(key = ? OR definition_key = ?) AND enabled = ?", fallbackKey, fallbackKey, true).First(&fallback).Error; err != nil {
		return 0, "", true, fmt.Errorf("fallback channel not found: %s", fallbackKey)
	}
	if strings.EqualFold(fallback.Type, "user_email") || fallback.ID == channel.ID {
		return 0, "", true, fmt.Errorf("fallback channel cannot be user_email itself")
	}
	fallbackDelivery := delivery
	fallbackDelivery.ChannelID = fallback.ID
	fallbackDelivery.ChannelKey = fallback.Key
	status, body, err := executeAlertNotification(ctx, fallback, fallbackDelivery)
	if err != nil {
		return status, body, true, err
	}
	return status, "fallback delivered: " + reason + "; " + strings.TrimSpace(body), true, nil
}

func uniqueNonEmptyStrings(values []string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		key := strings.ToLower(value)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, value)
	}
	return result
}
