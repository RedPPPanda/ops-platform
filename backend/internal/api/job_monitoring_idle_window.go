package api

import (
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

const (
	jobIdleWindowHistoryState = "idle"
)

func jobIdleWindowRunningStates() []string {
	return []string{"RUNNING", "COMPLETING"}
}

type jobIdleWindowHealthRow struct {
	JobID           string
	Samples         int
	IdleSamples     int
	IdleRatio       float64
	CoverageSeconds float64
	FirstObservedAt time.Time
	LastObservedAt  time.Time
	Rule            jobIdleWindowHealthRule `gorm:"-"`
}

type jobIdleWindowHealthRule struct {
	WindowSeconds    int
	MinSamples       int
	RatioThreshold   float64
	MinCoverageRatio float64
	MinCoverageSecs  float64
}

func applyJobIdleWindowHealth(clusterID uint, items []JobMonitoringItem) {
	jobIDs := jobIdleWindowJobIDs(items)
	if len(jobIDs) == 0 {
		return
	}
	rules, err := jobIdleWindowHealthRules(clusterID)
	if err != nil || len(rules) == 0 {
		return
	}
	byJobID := map[string]jobIdleWindowHealthRow{}
	now := time.Now()
	for _, rule := range rules {
		rows, err := jobIdleWindowHealthRows(clusterID, jobIDs, now.Add(-time.Duration(rule.WindowSeconds)*time.Second), rule)
		if err != nil || len(rows) == 0 {
			continue
		}
		for _, row := range rows {
			if _, exists := byJobID[row.JobID]; exists {
				continue
			}
			row.Rule = rule
			byJobID[row.JobID] = row
		}
	}
	if len(byJobID) == 0 {
		return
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
		if !jobIdleWindowStateIsRunning(state) {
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

func jobIdleWindowStateIsRunning(state string) bool {
	state = strings.ToUpper(strings.TrimSpace(state))
	for _, runningState := range jobIdleWindowRunningStates() {
		if state == runningState {
			return true
		}
	}
	return false
}

func jobIdleWindowHealthRules(clusterID uint) ([]jobIdleWindowHealthRule, error) {
	var rules []models.AlertRule
	if err := database.DB.
		Where("definition_source = ? AND enabled = ? AND rule_type = ?", alertRuleDefinitionSource, true, "job_idle_window").
		Where("(cluster_id IS NULL OR cluster_id = ?)", clusterID).
		Order("priority ASC, id ASC").
		Find(&rules).Error; err != nil {
		return nil, err
	}
	result := make([]jobIdleWindowHealthRule, 0, len(rules))
	for _, rule := range rules {
		result = append(result, jobIdleWindowHealthRuleFromRule(rule))
	}
	return result, nil
}

func jobIdleWindowHealthRuleFromRule(rule models.AlertRule) jobIdleWindowHealthRule {
	windowSeconds := configInt(rule.Selector, "window_seconds", 3600)
	if windowSeconds <= 0 {
		windowSeconds = 3600
	}
	minSamples := configInt(rule.Selector, "min_samples", 6)
	if minSamples <= 0 {
		minSamples = 1
	}
	ratioThreshold := configFloat(rule.Selector, "idle_ratio_threshold", rule.Threshold)
	if ratioThreshold <= 0 {
		ratioThreshold = 0.8
	}
	if ratioThreshold > 1 {
		ratioThreshold = ratioThreshold / 100
	}
	minCoverageRatio := configFloat(rule.Selector, "min_coverage_ratio", 0.8)
	if minCoverageRatio > 1 {
		minCoverageRatio = minCoverageRatio / 100
	}
	if minCoverageRatio < 0 {
		minCoverageRatio = 0
	}
	if minCoverageRatio > 1 {
		minCoverageRatio = 1
	}
	return jobIdleWindowHealthRule{
		WindowSeconds:    windowSeconds,
		MinSamples:       minSamples,
		RatioThreshold:   ratioThreshold,
		MinCoverageRatio: minCoverageRatio,
		MinCoverageSecs:  float64(windowSeconds) * minCoverageRatio,
	}
}

func jobIdleWindowHealthRows(clusterID uint, jobIDs []string, cutoff time.Time, rule jobIdleWindowHealthRule) ([]jobIdleWindowHealthRow, error) {
	var rows []jobIdleWindowHealthRow
	err := database.DB.Table("job_history_samples").
		Select(`job_id,
			COUNT(id) AS samples,
			COUNT(id) FILTER (WHERE lower(health) = ?) AS idle_samples,
			(COUNT(id) FILTER (WHERE lower(health) = ?)::float / NULLIF(COUNT(id), 0)) AS idle_ratio,
			EXTRACT(EPOCH FROM (MAX(observed_at) - MIN(observed_at))) AS coverage_seconds,
			MIN(observed_at) AS first_observed_at,
			MAX(observed_at) AS last_observed_at`, jobIdleWindowHistoryState, jobIdleWindowHistoryState).
		Where("cluster_id = ? AND job_id IN ? AND upper(state) IN ? AND observed_at >= ?",
			clusterID,
			jobIDs,
			jobIdleWindowRunningStates(),
			cutoff,
		).
		Group("job_id").
		Having(`COUNT(id) >= ?
			AND (COUNT(id) FILTER (WHERE lower(health) = ?)::float / NULLIF(COUNT(id), 0)) >= ?
			AND EXTRACT(EPOCH FROM (MAX(observed_at) - MIN(observed_at))) >= ?`,
			rule.MinSamples, jobIdleWindowHistoryState, rule.RatioThreshold, rule.MinCoverageSecs).
		Scan(&rows).Error
	return rows, err
}

func applyJobIdleWindowHealthRow(item *JobMonitoringItem, row jobIdleWindowHealthRow) {
	windowSeconds := row.Rule.WindowSeconds
	if windowSeconds <= 0 {
		windowSeconds = 3600
	}
	message := fmt.Sprintf("最近 %.0f 分钟运行态低利用采样占比 %.1f%%（%d/%d 个采样点，采样范围 %s 至 %s），满足窗口期疑似闲置规则",
		float64(windowSeconds)/60,
		row.IdleRatio*100,
		row.IdleSamples,
		row.Samples,
		row.FirstObservedAt.Format("2006-01-02 15:04:05"),
		row.LastObservedAt.Format("2006-01-02 15:04:05"),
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
	item.Values["idle_window_coverage_seconds"] = row.CoverageSeconds
	item.Values["job.idle_window_coverage_seconds"] = row.CoverageSeconds
	item.Values["idle_window_min_samples"] = row.Rule.MinSamples
	item.Values["job.idle_window_min_samples"] = row.Rule.MinSamples
	item.Values["idle_window_ratio_threshold"] = row.Rule.RatioThreshold
	item.Values["job.idle_window_ratio_threshold"] = row.Rule.RatioThreshold
	item.Values["idle_window_seconds"] = windowSeconds
	item.Values["job.idle_window_seconds"] = windowSeconds
	item.Values["idle_window_first_observed_at"] = row.FirstObservedAt.Format(time.RFC3339)
	item.Values["idle_window_last_observed_at"] = row.LastObservedAt.Format(time.RFC3339)
}
