package jobs

import (
	"fmt"
	"time"
)

func observedTargetStatus(value float64, observedAt *time.Time, now time.Time, staleAfter time.Duration, offlineAfter time.Duration) string {
	if value <= 0 {
		return "offline"
	}
	if observedAt == nil {
		return "stale"
	}
	age := now.Sub(*observedAt)
	if age > offlineAfter {
		return "offline"
	}
	if age > staleAfter {
		return "stale"
	}
	return "online"
}

func sampleValue(item prometheusQueryResult) float64 {
	if len(item.Value) < 2 {
		return 0
	}
	switch value := item.Value[1].(type) {
	case string:
		var parsed float64
		_, _ = fmt.Sscanf(value, "%f", &parsed)
		return parsed
	case float64:
		return value
	default:
		return 0
	}
}

func sampleTimestamp(item prometheusQueryResult) *time.Time {
	if len(item.Value) < 1 {
		return nil
	}
	var seconds float64
	switch value := item.Value[0].(type) {
	case float64:
		seconds = value
	default:
		return nil
	}
	timestamp := time.Unix(int64(seconds), int64((seconds-float64(int64(seconds)))*1e9))
	return &timestamp
}
