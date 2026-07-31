package notification

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

func PayloadSubject(explicitSubject string, payload string, limit int) string {
	if subject := strings.TrimSpace(explicitSubject); subject != "" {
		return TruncateText(subject, limit)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(payload), &parsed); err != nil {
		return ""
	}
	for _, key := range []string{"subject", "title"} {
		if value := meaningfulPayloadText(parsed[key]); value != "" {
			return TruncateText(value, limit)
		}
	}
	if digest, ok := parsed["digest"].(map[string]any); ok {
		severity := meaningfulPayloadText(digest["severity"])
		ruleName := meaningfulPayloadText(digest["rule_name"])
		if ruleName != "" {
			if severity != "" {
				return TruncateText("【"+severity+"】"+ruleName, limit)
			}
			return TruncateText(ruleName, limit)
		}
	}
	return ""
}

func PayloadText(payload string) string {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(payload), &parsed); err != nil {
		return strings.TrimSpace(payload)
	}
	if content, ok := parsed["content"].(map[string]any); ok {
		if text := meaningfulPayloadText(content["text"]); text != "" {
			return text
		}
	}
	for _, key := range []string{"text", "message", "content", "body"} {
		if value := meaningfulPayloadText(parsed[key]); value != "" {
			return value
		}
	}
	if digest, ok := parsed["digest"].(map[string]any); ok {
		if events, ok := digest["events"].([]any); ok {
			lines := []string{}
			for _, raw := range events {
				event, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				lines = append(lines, strings.TrimSpace(strings.Join([]string{
					strings.TrimSpace(fmt.Sprint(event["job_id"])),
					strings.TrimSpace(fmt.Sprint(event["rule_name"])),
					strings.TrimSpace(fmt.Sprint(event["message"])),
				}, " ")))
			}
			return strings.Join(lines, "\n")
		}
	}
	return strings.TrimSpace(payload)
}

func MaskAddresses(items []string) string {
	masked := make([]string, 0, len(items))
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			masked = append(masked, MaskAddress(item))
		}
	}
	return strings.Join(masked, ",")
}

func MaskAddress(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	at := strings.Index(value, "@")
	if at <= 1 {
		return value
	}
	name, domain := value[:at], value[at+1:]
	if len(name) <= 2 {
		return name[:1] + "***@" + domain
	}
	return name[:2] + "***@" + domain
}

func MaskWebhookURL(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	idx := strings.LastIndex(value, "/")
	if idx < 0 || idx == len(value)-1 {
		if len(value) <= 12 {
			return "***"
		}
		return value[:8] + "***"
	}
	token := value[idx+1:]
	if len(token) <= 8 {
		return value[:idx+1] + "***"
	}
	return value[:idx+1] + token[:4] + "***" + token[len(token)-4:]
}

// TruncateText keeps values within the database byte limit without splitting
// a UTF-8 character at the boundary.
func TruncateText(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	for limit > 0 && !utf8.ValidString(value[:limit]) {
		limit--
	}
	return value[:limit]
}

func meaningfulPayloadText(raw any) string {
	value := strings.TrimSpace(fmt.Sprint(raw))
	if value == "" || value == "<nil>" {
		return ""
	}
	return value
}
