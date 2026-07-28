package api

import (
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

const (
	jobIdleWindowHistoryState = "idle"
)

func jobIdleWindowRunningStates() []string {
	return jobmonitoring.IdleWindowRunningStates()
}

type jobIdleWindowHealthRow = jobmonitoring.IdleWindowEvidence
type jobIdleWindowHealthRule = jobmonitoring.IdleWindowRule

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
	return jobmonitoring.IdleWindowJobIDs(items)
}

func jobIdleWindowStateIsRunning(state string) bool {
	return jobmonitoring.IdleWindowStateIsRunning(state)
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
	jobmonitoring.ApplyIdleWindowHealth(item, row)
}
