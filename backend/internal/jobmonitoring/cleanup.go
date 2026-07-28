package jobmonitoring

import (
	"fmt"
	"strconv"
	"time"

	"gorm.io/gorm"

	"ops-platform/backend/internal/models"
)

const defaultArchiveRetention = 7 * 24 * time.Hour

// CleanupPolicy owns retention semantics for archived job data.
type CleanupPolicy struct {
	Enabled             bool
	ArchiveRetention    time.Duration
	SampleRetention     time.Duration
	NodeSampleRetention time.Duration
}

func ParseCleanupPolicy(config models.JSONB) CleanupPolicy {
	archiveRetention := durationSeconds(config, "retention_seconds", defaultArchiveRetention)
	sampleRetention := durationSeconds(config, "sample_retention_seconds", archiveRetention)
	nodeSampleRetention := durationSeconds(config, "node_sample_retention_seconds", sampleRetention)
	return CleanupPolicy{
		Enabled:             boolValue(config, "cleanup_expired", true),
		ArchiveRetention:    archiveRetention,
		SampleRetention:     sampleRetention,
		NodeSampleRetention: nodeSampleRetention,
	}
}

// CleanupArchive removes expired job data according to one normalized policy.
func CleanupArchive(db *gorm.DB, policy CleanupPolicy, now time.Time) (int64, error) {
	if !policy.Enabled {
		return 0, nil
	}

	var cleaned int64
	for _, item := range []struct {
		name  string
		query *gorm.DB
	}{
		{"job_events", db.Where("observed_at < ?", now.Add(-policy.ArchiveRetention)).Delete(&models.JobEvent{})},
		{"job_history", db.Where("last_seen_at < ?", now.Add(-policy.ArchiveRetention)).Delete(&models.JobHistory{})},
		{"job_current", db.Where("active = ? AND last_seen_at < ?", false, now.Add(-policy.ArchiveRetention)).Delete(&models.JobCurrent{})},
		{"job_history_samples", db.Where("observed_at < ?", now.Add(-policy.SampleRetention)).Delete(&models.JobHistorySample{})},
		{"job_node_history_samples", db.Where("observed_at < ?", now.Add(-policy.NodeSampleRetention)).Delete(&models.JobNodeHistorySample{})},
	} {
		if item.query.Error != nil {
			return cleaned, fmt.Errorf("cleanup %s: %w", item.name, item.query.Error)
		}
		cleaned += item.query.RowsAffected
	}
	return cleaned, nil
}

func durationSeconds(config models.JSONB, key string, fallback time.Duration) time.Duration {
	seconds := intValue(config, key, int(fallback/time.Second))
	if seconds <= 0 {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}

func intValue(config models.JSONB, key string, fallback int) int {
	value, ok := config[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		value, err := strconv.Atoi(typed)
		if err == nil {
			return value
		}
	}
	return fallback
}

func boolValue(config models.JSONB, key string, fallback bool) bool {
	value, ok := config[key]
	if !ok {
		return fallback
	}
	if typed, ok := value.(bool); ok {
		return typed
	}
	return fallback
}
