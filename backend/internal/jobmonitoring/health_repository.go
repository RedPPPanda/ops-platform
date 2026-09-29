package jobmonitoring

import (
	"time"

	"ops-platform/backend/internal/models"
)

func (repository *Repository) FindIdleWindowRules(clusterID uint) ([]models.AlertRule, error) {
	var rules []models.AlertRule
	err := repository.db.
		Where("definition_source = ? AND enabled = ? AND rule_type = ?", "config_file", true, "job_idle_window").
		Where("(cluster_id IS NULL OR cluster_id = ?)", clusterID).
		Order("priority ASC, id ASC").
		Find(&rules).Error
	return rules, err
}

func (repository *Repository) FindIdleWindowEvidence(clusterID uint, jobIDs []string, cutoff time.Time, rule IdleWindowRule) ([]IdleWindowEvidence, error) {
	if len(jobIDs) == 0 {
		return []IdleWindowEvidence{}, nil
	}
	var rows []IdleWindowEvidence
	canonicalJobID := `COALESCE(NULLIF(job_history_samples.labels->>'array_display_id', ''), NULLIF(job_history_samples.values->>'array_display_id', ''), job_history_samples.job_id)`
	err := repository.db.Table("job_history_samples").
		Select(canonicalJobID+` AS job_id,
			COUNT(id) AS samples,
			COUNT(id) FILTER (WHERE lower(health) = ?) AS idle_samples,
			(COUNT(id) FILTER (WHERE lower(health) = ?)::float / NULLIF(COUNT(id), 0)) AS idle_ratio,
			EXTRACT(EPOCH FROM (MAX(observed_at) - MIN(observed_at))) AS coverage_seconds,
			MIN(observed_at) AS first_observed_at,
			MAX(observed_at) AS last_observed_at`, idleWindowHistoryState, idleWindowHistoryState).
		Where("cluster_id = ? AND (job_id IN ? OR labels->>'array_display_id' IN ? OR values->>'array_display_id' IN ? OR labels->>'internal_job_id' IN ? OR values->>'internal_job_id' IN ?) AND upper(state) IN ? AND observed_at >= ?", clusterID, jobIDs, jobIDs, jobIDs, jobIDs, jobIDs, IdleWindowRunningStates(), cutoff).
		Where("values->>'data_quality' = ? AND values->>'data_quality.cpu' IN ? AND values->>'data_quality.memory' IN ? AND values->>'data_quality.processes' IN ?", "ok", []string{"observed", "observed_zero"}, []string{"observed", "observed_zero"}, []string{"observed", "observed_zero"}).
		Group(canonicalJobID).
		Having(`COUNT(id) >= ?
			AND (COUNT(id) FILTER (WHERE lower(health) = ?)::float / NULLIF(COUNT(id), 0)) >= ?
			AND EXTRACT(EPOCH FROM (MAX(observed_at) - MIN(observed_at))) >= ?`,
			rule.MinSamples, idleWindowHistoryState, rule.RatioThreshold, rule.MinCoverageSecs).
		Scan(&rows).Error
	return rows, err
}
