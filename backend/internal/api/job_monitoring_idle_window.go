package api

import (
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

const (
	jobIdleWindowSeconds      = 3600
	jobIdleWindowMinSamples   = 6
	jobIdleWindowRatio        = 0.8
	jobIdleWindowHistoryState = "idle"
)

type jobIdleWindowHealthRow struct {
	JobID           string
	Samples         int
	IdleSamples     int
	IdleRatio       float64
	FirstObservedAt time.Time
	LastObservedAt  time.Time
}

func applyJobIdleWindowHealth(clusterID uint, items []JobMonitoringItem) {
	jobIDs := jobIdleWindowJobIDs(items)
	if len(jobIDs) == 0 {
		return
	}
	rows, err := jobIdleWindowHealthRows(clusterID, jobIDs, time.Now().Add(-jobIdleWindowSeconds*time.Second))
	if err != nil || len(rows) == 0 {
		return
	}
	byJobID := map[string]jobIdleWindowHealthRow{}
	for _, row := range rows {
		byJobID[row.JobID] = row
	}
	for index := range items {
		row, ok := byJobID[items[index].JobID]
		if !ok {
			continue
		}
		applyJobIdleWindowHealthRow(&items[index], row)
	}
}

func jobIdleWindowJobIDs(items []JobMonitoringItem) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(items))
	for _, item := range items {
		jobID := strings.TrimSpace(item.JobID)
		if jobID == "" {
			continue
		}
		if _, ok := seen[jobID]; ok {
			continue
		}
		state := strings.ToUpper(strings.TrimSpace(item.State))
		if state != "RUNNING" && state != "COMPLETING" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(item.Health), "overloaded") {
			continue
		}
		seen[jobID] = struct{}{}
		result = append(result, jobID)
	}
	return result
}

func jobIdleWindowHealthRows(clusterID uint, jobIDs []string, cutoff time.Time) ([]jobIdleWindowHealthRow, error) {
	var rows []jobIdleWindowHealthRow
	err := database.DB.Table("job_history_samples").
		Select(`job_id,
			COUNT(id) AS samples,
			COUNT(id) FILTER (WHERE lower(health) = ?) AS idle_samples,
			(COUNT(id) FILTER (WHERE lower(health) = ?)::float / NULLIF(COUNT(id), 0)) AS idle_ratio,
			MIN(observed_at) AS first_observed_at,
			MAX(observed_at) AS last_observed_at`, jobIdleWindowHistoryState, jobIdleWindowHistoryState).
		Where("cluster_id = ? AND job_id IN ? AND observed_at >= ?", clusterID, jobIDs, cutoff).
		Group("job_id").
		Having("COUNT(id) >= ? AND (COUNT(id) FILTER (WHERE lower(health) = ?)::float / NULLIF(COUNT(id), 0)) >= ?", jobIdleWindowMinSamples, jobIdleWindowHistoryState, jobIdleWindowRatio).
		Scan(&rows).Error
	return rows, err
}

func applyJobIdleWindowHealthRow(item *JobMonitoringItem, row jobIdleWindowHealthRow) {
	message := fmt.Sprintf("最近 %.0f 分钟低利用采样占比 %.1f%%（%d/%d 个采样点），满足窗口期疑似闲置规则",
		float64(jobIdleWindowSeconds)/60,
		row.IdleRatio*100,
		row.IdleSamples,
		row.Samples,
	)
	item.Health = "idle"
	item.HealthMessage = message
	if item.Values == nil {
		item.Values = models.JSONB{}
	}
	item.Values["health"] = item.Health
	item.Values["job.health"] = item.Health
	item.Values["health_message"] = message
	item.Values["job.health_message"] = message
	item.Values["idle_window_ratio"] = row.IdleRatio
	item.Values["job.idle_window_ratio"] = row.IdleRatio
	item.Values["idle_window_samples"] = row.Samples
	item.Values["job.idle_window_samples"] = row.Samples
	item.Values["idle_window_idle_samples"] = row.IdleSamples
	item.Values["job.idle_window_idle_samples"] = row.IdleSamples
	item.Values["idle_window_first_observed_at"] = row.FirstObservedAt.Format(time.RFC3339)
	item.Values["idle_window_last_observed_at"] = row.LastObservedAt.Format(time.RFC3339)
}
