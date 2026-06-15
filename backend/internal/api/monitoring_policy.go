package api

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func monitoringConfigAutoRefreshSeconds(config models.JSONB) int {
	seconds := nestedConfigInt(config, "monitoring", "auto_refresh_seconds", configInt(config, "auto_refresh_seconds", 0))
	if seconds < 0 {
		return 0
	}
	return seconds
}

func monitoringInstantCacheTTL(config models.JSONB) time.Duration {
	refreshSeconds := monitoringConfigAutoRefreshSeconds(config)
	if refreshSeconds <= 0 {
		return 60 * time.Second
	}
	ttl := time.Duration(refreshSeconds)*time.Second + monitoringRefreshAheadLead(refreshSeconds)
	if ttl < 60*time.Second {
		return 60 * time.Second
	}
	if ttl > 5*time.Minute {
		return 5 * time.Minute
	}
	return ttl
}

func monitoringQueryCachePolicyFromRequest(c *gin.Context, defaultFreshTTL time.Duration) monitoringQueryCachePolicy {
	if defaultFreshTTL <= 0 {
		defaultFreshTTL = 60 * time.Second
	}
	enabled := queryBool(c, "cache_enabled", queryBool(c, "cache", true))
	freshTTL := queryDurationSeconds(c, "cache_ttl_seconds", defaultFreshTTL)
	if freshTTL <= 0 {
		freshTTL = defaultFreshTTL
	}
	staleTTL := queryDurationSeconds(c, "stale_ttl_seconds", 30*time.Minute)
	if staleTTL < freshTTL {
		staleTTL = freshTTL
	}
	mode := strings.ToLower(strings.TrimSpace(c.Query("cache_mode")))
	return monitoringQueryCachePolicy{
		Enabled:      enabled,
		Prefer:       mode == "prefer_cache" || mode == "cache_first",
		WarmOnlyMiss: mode == "prefer_cache",
		FreshTTL:     freshTTL,
		StoreTTL:     staleTTL,
	}
}

func monitoringResponseStale(freshUntil *time.Time) bool {
	if freshUntil == nil {
		return false
	}
	return time.Now().After(*freshUntil)
}

func queryDurationSeconds(c *gin.Context, key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(c.Query(key))
	if value == "" {
		return fallback
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds <= 0 {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}

func queryBool(c *gin.Context, key string, fallback bool) bool {
	value := strings.TrimSpace(c.Query(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func monitoringRefreshAheadLead(refreshSeconds int) time.Duration {
	if refreshSeconds <= 10 {
		return time.Duration(refreshSeconds/2) * time.Second
	}
	if refreshSeconds <= 60 {
		return 10 * time.Second
	}
	return 30 * time.Second
}

func nextMonitoringRangeWindow(start string, end string, step string, interval time.Duration) (string, string, bool) {
	startTime, startErr := time.Parse(time.RFC3339Nano, start)
	endTime, endErr := time.Parse(time.RFC3339Nano, end)
	if startErr != nil || endErr != nil || !endTime.After(startTime) || interval <= 0 {
		return "", "", false
	}
	window := endTime.Sub(startTime)
	nextEnd := endTime.Add(interval)
	nextStart := nextEnd.Add(-window)
	alignedStart, alignedEnd := alignedMonitoringRange(nextStart.UTC().Format(time.RFC3339), nextEnd.UTC().Format(time.RFC3339), step)
	return alignedStart, alignedEnd, true
}

func alignedMonitoringRange(start string, end string, step string) (string, string) {
	stepDuration, err := time.ParseDuration(step)
	if err != nil || stepDuration <= 0 {
		return start, end
	}

	startTime, err := time.Parse(time.RFC3339Nano, start)
	if err != nil {
		return start, end
	}
	endTime, err := time.Parse(time.RFC3339Nano, end)
	if err != nil {
		return start, end
	}
	if !endTime.After(startTime) {
		return start, end
	}

	window := endTime.Sub(startTime)
	alignedEnd := endTime.Truncate(stepDuration)
	if alignedEnd.Before(startTime) {
		alignedEnd = endTime
	}
	alignedStart := alignedEnd.Add(-window).Truncate(stepDuration)
	return alignedStart.UTC().Format(time.RFC3339), alignedEnd.UTC().Format(time.RFC3339)
}

func monitoringRangeScope(clusterID *uint, nodeID *uint) string {
	if nodeID != nil && *nodeID > 0 {
		return "node-" + strconv.FormatUint(uint64(*nodeID), 10)
	}
	if clusterID != nil && *clusterID > 0 {
		return "cluster-" + strconv.FormatUint(uint64(*clusterID), 10)
	}
	return "global"
}

func monitoringRangeQueryHash(query string) string {
	sum := sha256.Sum256([]byte(query))
	return hex.EncodeToString(sum[:])[:16]
}

func monitoringRangeCacheTTL(start string, end string) time.Duration {
	startTime, startErr := time.Parse(time.RFC3339Nano, start)
	endTime, endErr := time.Parse(time.RFC3339Nano, end)
	if startErr != nil || endErr != nil {
		return time.Minute
	}
	window := endTime.Sub(startTime)
	if window >= 24*time.Hour {
		return 5 * time.Minute
	}
	if window >= 6*time.Hour {
		return 2 * time.Minute
	}
	return time.Minute
}
