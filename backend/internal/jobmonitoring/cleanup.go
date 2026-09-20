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
	Enabled               bool
	ArchiveRetention      time.Duration
	CurrentRetention      time.Duration
	UnarchivedRetention   time.Duration
	HistoryRetention      time.Duration
	EventRetention        time.Duration
	SampleRetention       time.Duration
	NodeSampleRetention   time.Duration
	HourlyRollupRetention time.Duration
}

func ParseCleanupPolicy(config models.JSONB) CleanupPolicy {
	archiveRetention := durationSeconds(config, "retention_seconds", defaultArchiveRetention)
	currentRetention := durationSeconds(config, "current_retention_seconds", archiveRetention)
	historyRetention := durationSeconds(config, "history_retention_seconds", archiveRetention)
	unarchivedRetention := durationSeconds(config, "unarchived_current_retention_seconds", historyRetention)
	eventRetention := durationSeconds(config, "event_retention_seconds", archiveRetention)
	sampleRetention := durationSeconds(config, "sample_retention_seconds", archiveRetention)
	nodeSampleRetention := durationSeconds(config, "node_sample_retention_seconds", sampleRetention)
	hourlyRollupRetention := durationSeconds(config, "hourly_rollup_retention_seconds", historyRetention)
	return CleanupPolicy{
		Enabled:               boolValue(config, "cleanup_expired", true),
		ArchiveRetention:      archiveRetention,
		CurrentRetention:      currentRetention,
		UnarchivedRetention:   unarchivedRetention,
		HistoryRetention:      historyRetention,
		EventRetention:        eventRetention,
		SampleRetention:       sampleRetention,
		NodeSampleRetention:   nodeSampleRetention,
		HourlyRollupRetention: hourlyRollupRetention,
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
		{"job_events", db.Where("observed_at < ?", now.Add(-policy.EventRetention)).Delete(&models.JobEvent{})},
		{"job_history", db.Where("last_seen_at < ?", now.Add(-policy.HistoryRetention)).Delete(&models.JobHistory{})},
		{"job_current", db.Where("active = ? AND last_seen_at < ?", false, now.Add(-policy.CurrentRetention)).
			Where(`EXISTS (SELECT 1 FROM job_histories history WHERE history.cluster_id = job_currents.cluster_id AND history.job_id = job_currents.job_id)
				OR job_currents.last_seen_at < ?`, now.Add(-policy.UnarchivedRetention)).Delete(&models.JobCurrent{})},
		{"job_history_samples", db.Where("observed_at < ?", now.Add(-policy.SampleRetention)).Delete(&models.JobHistorySample{})},
		{"job_node_history_samples", db.Where("observed_at < ?", now.Add(-policy.NodeSampleRetention)).Delete(&models.JobNodeHistorySample{})},
		{"job_resource_hourly_rollups", db.Where("window_start < ?", now.Add(-policy.HourlyRollupRetention)).Delete(&models.JobResourceHourlyRollup{})},
		{"job_node_resource_hourly_rollups", db.Where("window_start < ?", now.Add(-policy.HourlyRollupRetention)).Delete(&models.JobNodeResourceHourlyRollup{})},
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
