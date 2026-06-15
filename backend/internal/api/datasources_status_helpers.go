package api

import (
	"time"

	"ops-platform/backend/internal/models"
)

func monitoringConfigCacheTTL(config models.JSONB, fallbackSeconds int) time.Duration {
	seconds := nestedConfigInt(config, "status", "cache_ttl_seconds", configInt(config, "cache_ttl_seconds", fallbackSeconds))
	if seconds < 10 {
		seconds = 10
	}
	return time.Duration(seconds) * time.Second
}

func freshnessDurations(config models.JSONB) (time.Duration, time.Duration) {
	staleSeconds := nestedConfigInt(config, "status", "stale_after_seconds", configInt(config, "stale_after_seconds", 300))
	offlineSeconds := nestedConfigInt(config, "status", "offline_after_seconds", configInt(config, "offline_after_seconds", 900))
	if staleSeconds <= 0 {
		staleSeconds = 300
	}
	if offlineSeconds <= staleSeconds {
		offlineSeconds = staleSeconds * 3
	}
	return time.Duration(staleSeconds) * time.Second, time.Duration(offlineSeconds) * time.Second
}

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

func mergeObservedStatus(current string, next string) string {
	if statusRank(next) > statusRank(current) {
		return next
	}
	return current
}

func statusRank(status string) int {
	switch status {
	case "online":
		return 3
	case "stale":
		return 2
	case "offline":
		return 1
	default:
		return 0
	}
}

func clusterStatusCounts(values map[string]int64) []ClusterStatusCount {
	statuses := []string{"online", "stale", "offline"}
	counts := make([]ClusterStatusCount, 0, len(statuses))
	for _, status := range statuses {
		counts = append(counts, ClusterStatusCount{Status: status, Count: values[status]})
	}
	return counts
}
