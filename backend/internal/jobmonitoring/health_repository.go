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
	err := repository.db.Table("job_history_samples").
		Select(`job_id,
			COUNT(id) AS samples,
			COUNT(id) FILTER (WHERE lower(health) = ?) AS idle_samples,
			(COUNT(id) FILTER (WHERE lower(health) = ?)::float / NULLIF(COUNT(id), 0)) AS idle_ratio,
			EXTRACT(EPOCH FROM (MAX(observed_at) - MIN(observed_at))) AS coverage_seconds,
			MIN(observed_at) AS first_observed_at,
			MAX(observed_at) AS last_observed_at`, idleWindowHistoryState, idleWindowHistoryState).
		Where("cluster_id = ? AND job_id IN ? AND upper(state) IN ? AND observed_at >= ?", clusterID, jobIDs, IdleWindowRunningStates(), cutoff).
		Group("job_id").
		Having(`COUNT(id) >= ?
			AND (COUNT(id) FILTER (WHERE lower(health) = ?)::float / NULLIF(COUNT(id), 0)) >= ?
			AND EXTRACT(EPOCH FROM (MAX(observed_at) - MIN(observed_at))) >= ?`,
			rule.MinSamples, idleWindowHistoryState, rule.RatioThreshold, rule.MinCoverageSecs).
		Scan(&rows).Error
	return rows, err
}
