package notification

import (
	"encoding/json"
	"fmt"
	"strings"
)

// UsernamesFromPayload extracts user identities from single-event and digest
// payloads while preserving their appearance order.
func UsernamesFromPayload(payload string) []string {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(payload), &parsed); err != nil {
		return nil
	}
	result := []string{}
	for _, key := range []string{"user", "username", "job_user", "owner"} {
		if value := meaningfulText(parsed[key]); value != "" {
			result = append(result, value)
		}
	}
	if digest, ok := parsed["digest"].(map[string]any); ok {
		if value := meaningfulText(digest["user"]); value != "" {
			result = append(result, value)
		}
		if events, ok := digest["events"].([]any); ok {
			for _, rawEvent := range events {
				event, ok := rawEvent.(map[string]any)
				if !ok {
					continue
				}
				if value := meaningfulText(event["user"]); value != "" {
					result = append(result, value)
				}
			}
		}
	}
	return result
}

// UniqueNonEmptyStrings trims values and removes case-insensitive duplicates.
// The spelling and order of the first occurrence are retained.
func UniqueNonEmptyStrings(values []string) []string {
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

func meaningfulText(raw any) string {
	value := strings.TrimSpace(fmt.Sprint(raw))
	if value == "" || value == "<nil>" || value == "-" {
		return ""
	}
	return value
}
