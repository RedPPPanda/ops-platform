package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

type alertNotificationTemplateContextItem struct {
	Key      string
	Path     string
	Fallback string
	Join     string
}

func renderAlertNotificationPayload(event models.AlertEvent, policy models.AlertNotificationPolicy, channel models.AlertNotificationChannel, route alertNotificationRoute) string {
	if strings.EqualFold(channel.Type, "user_email") {
		digest := AlertNotificationDigestPayload{
			DigestID:    event.Fingerprint,
			PolicyKey:   policy.Key,
			ChannelKey:  channel.Key,
			Cluster:     alertNotificationDigestGroupValue(event, "cluster"),
			User:        alertNotificationDigestGroupValue(event, "user"),
			RuleKey:     defaultString(event.AlertRule.Key, defaultString(event.AlertRule.DefinitionKey, event.MetricKey)),
			RuleName:    defaultString(event.AlertRule.Name, event.Title),
			Severity:    event.Severity,
			EventCount:  1,
			GeneratedAt: time.Now(),
			EventIDs:    []uint{event.ID},
			Events:      []AlertNotificationDigestEvent{alertNotificationDigestEvent(event)},
		}
		body, err := json.Marshal(map[string]any{
			"text":        alertNotificationUserEmailDigestText(digest),
			"policy_key":  policy.Key,
			"channel_key": channel.Key,
			"event":       event,
			"digest":      digest,
		})
		if err == nil {
			return string(body)
		}
	}
	text := route.Template
	if text == "" {
		text = configString(channel.Config, "template", "{{severity}} {{title}} {{status}}: {{message}}")
	}
	for key, value := range alertNotificationTemplateValues(event, policy, channel, route) {
		text = strings.ReplaceAll(text, "{{"+key+"}}", value)
	}
	if alertNotificationTemplateIsJSON(text) {
		return text
	}
	payload := map[string]any{
		"text":        text,
		"policy_key":  policy.Key,
		"channel_key": channel.Key,
		"event":       event,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return `{"text":"alert notification render failed"}`
	}
	return string(body)
}

func alertNotificationTemplateValues(event models.AlertEvent, policy models.AlertNotificationPolicy, channel models.AlertNotificationChannel, route alertNotificationRoute) map[string]string {
	values := alertNotificationDefaultTemplateValues(event, policy, channel)
	root := alertNotificationTemplateRoot(event, policy, channel)
	for _, item := range alertNotificationTemplateContextItems(configObjectFromJSONB(channel.Config, "context")) {
		if item.Key == "" || item.Path == "" {
			continue
		}
		values[item.Key] = alertNotificationContextValue(root, item)
	}
	for _, item := range alertNotificationTemplateContextItems(route.Context) {
		if item.Key == "" || item.Path == "" {
			continue
		}
		values[item.Key] = alertNotificationContextValue(root, item)
	}
	return values
}

func alertNotificationDefaultTemplateValues(event models.AlertEvent, policy models.AlertNotificationPolicy, channel models.AlertNotificationChannel) map[string]string {
	value := event.ValueText
	if value == "" {
		value = fmt.Sprintf("%.2f", event.Value)
	}
	return map[string]string{
		"policy_key":  policy.Key,
		"channel_key": channel.Key,
		"rule_key":    defaultString(event.AlertRule.Key, event.MetricKey),
		"rule_name":   defaultString(event.AlertRule.Name, event.Title),
		"title":       event.Title,
		"severity":    event.Severity,
		"status":      event.Status,
		"hostname":    event.Hostname,
		"cluster":     event.Cluster.Code,
		"metric_key":  event.MetricKey,
		"fingerprint": event.Fingerprint,
		"value":       value,
		"unit":        event.Unit,
		"message":     event.Message,
		"first_fired": alertNotificationTimeText(event.FirstFiredAt),
		"last_fired":  alertNotificationTimeText(event.LastFiredAt),
	}
}

func alertNotificationTemplateRoot(event models.AlertEvent, policy models.AlertNotificationPolicy, channel models.AlertNotificationChannel) map[string]any {
	eventMap := alertNotificationStructMap(event)
	eventMap["labels"] = ensureJSONB(event.Labels)
	return map[string]any{
		"event":   eventMap,
		"labels":  ensureJSONB(event.Labels),
		"rule":    alertNotificationStructMap(event.AlertRule),
		"cluster": alertNotificationStructMap(event.Cluster),
		"node":    alertNotificationStructMap(event.Node),
		"policy":  alertNotificationStructMap(policy),
		"channel": alertNotificationStructMap(channel),
	}
}

func alertNotificationTemplateContextItems(config models.JSONB) []alertNotificationTemplateContextItem {
	config = ensureJSONB(config)
	items := []alertNotificationTemplateContextItem{}
	rawItems, ok := config["items"].([]any)
	if ok {
		for _, raw := range rawItems {
			itemConfig, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			items = append(items, alertNotificationTemplateContextItem{
				Key:      alertNotificationConfigText(itemConfig, "key"),
				Path:     defaultString(alertNotificationConfigText(itemConfig, "path"), alertNotificationConfigText(itemConfig, "source")),
				Fallback: alertNotificationConfigText(itemConfig, "fallback"),
				Join:     alertNotificationConfigText(itemConfig, "join"),
			})
		}
	}
	for key, raw := range config {
		if key == "items" {
			continue
		}
		if strings.TrimSpace(key) == "" {
			continue
		}
		items = append(items, alertNotificationTemplateContextItem{
			Key:  strings.TrimSpace(key),
			Path: strings.TrimSpace(fmt.Sprint(raw)),
		})
	}
	return items
}

func alertNotificationContextValue(root map[string]any, item alertNotificationTemplateContextItem) string {
	value, ok := alertNotificationResolvePath(root, item.Path)
	if !ok {
		return item.Fallback
	}
	text := alertNotificationValueText(value, defaultString(item.Join, ", "))
	if text == "" {
		return item.Fallback
	}
	return text
}

func alertNotificationResolvePath(root map[string]any, path string) (any, bool) {
	path = strings.TrimPrefix(strings.TrimSpace(path), "$")
	path = strings.TrimPrefix(path, ".")
	if path == "" {
		return nil, false
	}
	parts := strings.Split(path, ".")
	var current any = root
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		currentMap, ok := current.(map[string]any)
		if !ok {
			jsonbMap, ok := current.(models.JSONB)
			if !ok {
				return nil, false
			}
			currentMap = map[string]any(jsonbMap)
		}
		current, ok = currentMap[part]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func alertNotificationConfigText(config map[string]any, key string) string {
	raw, ok := config[key]
	if !ok || raw == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(raw))
}

func alertNotificationValueText(value any, join string) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		if typed {
			return "true"
		}
		return "false"
	case float64:
		return fmt.Sprintf("%g", typed)
	case float32:
		return fmt.Sprintf("%g", typed)
	case int:
		return fmt.Sprintf("%d", typed)
	case int64:
		return fmt.Sprintf("%d", typed)
	case uint:
		return fmt.Sprintf("%d", typed)
	case uint64:
		return fmt.Sprintf("%d", typed)
	case time.Time:
		return alertNotificationTimeText(typed)
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := alertNotificationValueText(item, join); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, join)
	case []string:
		return strings.Join(typed, join)
	default:
		body, err := json.Marshal(typed)
		if err != nil {
			return strings.TrimSpace(fmt.Sprint(typed))
		}
		return string(body)
	}
}

func alertNotificationStructMap(value any) map[string]any {
	if value == nil {
		return map[string]any{}
	}
	body, err := json.Marshal(value)
	if err != nil {
		return map[string]any{}
	}
	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		return map[string]any{}
	}
	return result
}

func alertNotificationTemplateIsJSON(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" || text[0] != '{' && text[0] != '[' {
		return false
	}
	var parsed any
	return json.Unmarshal([]byte(text), &parsed) == nil
}

func alertNotificationTimeText(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.Format(time.RFC3339)
}

func configObjectFromMap(config map[string]any, key string) models.JSONB {
	raw, ok := config[key]
	if !ok || raw == nil {
		return models.JSONB{}
	}
	switch typed := raw.(type) {
	case map[string]any:
		return ensureJSONB(models.JSONB(typed))
	case models.JSONB:
		return ensureJSONB(typed)
	default:
		return models.JSONB{}
	}
}
