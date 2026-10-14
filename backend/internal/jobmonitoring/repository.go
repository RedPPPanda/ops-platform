package jobmonitoring

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"ops-platform/backend/internal/models"
)

// Repository owns persistence queries for the job-monitoring domain.
type Repository struct {
	db *gorm.DB
}

type ArchiveBatch struct {
	ClusterID      uint
	SeenJobIDs     []string
	ObservedAt     time.Time
	ArchiveCurrent bool
	Currents       []models.JobCurrent
	Events         []models.JobEvent
	Histories      []models.JobHistory
	Samples        []models.JobHistorySample
	NodeSamples    []models.JobNodeHistorySample
}

type MissingRunningCandidate struct {
	JobID      string
	User       string
	State      string
	Program    string
	Source     string
	Instance   string
	ObservedAt time.Time
}

type ActiveGapCandidate struct {
	models.JobCurrent
	LastSampleAt *time.Time
}

type InternalGapCandidate struct {
	models.JobCurrent
	PreviousSampleAt time.Time
	NextSampleAt     time.Time
}

type AccountingState struct {
	Current *models.JobCurrent
	History *models.JobHistory
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (repository *Repository) FindCurrents(clusterID uint, jobIDs []string) ([]models.JobCurrent, error) {
	if len(jobIDs) == 0 {
		return []models.JobCurrent{}, nil
	}
	var rows []models.JobCurrent
	err := repository.db.Where("cluster_id = ? AND job_id IN ?", clusterID, jobIDs).Find(&rows).Error
	return rows, err
}

func (repository *Repository) FindHistories(clusterID uint, jobIDs []string) (map[string]models.JobHistory, error) {
	result := make(map[string]models.JobHistory, len(jobIDs))
	if len(jobIDs) == 0 {
		return result, nil
	}
	var rows []models.JobHistory
	if err := repository.db.Where("cluster_id = ? AND job_id IN ?", clusterID, jobIDs).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.JobID] = row
	}
	return result, nil
}

// FindMissingAccountingAlertJobIDs returns distinct, recent alert job identities
// that have no retained current or historical job record. The result is bounded
// by the caller's time window and ordered newest-first so bounded Prometheus
// batches recover the Analysis-visible identities promptly.
func (repository *Repository) FindMissingAccountingAlertJobIDs(clusterID uint, since time.Time, retryAfter time.Time) ([]string, error) {
	var jobIDs []string
	err := repository.db.Raw(`
		SELECT ah.labels->>'job_id' AS job_id
		FROM alert_event_histories ah
		WHERE ah.cluster_id = ?
			AND ah.occurred_at >= ?
			AND ah.action IN ('firing', 'refiring')
			AND NULLIF(ah.labels->>'job_id', '') IS NOT NULL
			AND NOT EXISTS (
				SELECT 1 FROM job_histories h
				WHERE h.cluster_id = ah.cluster_id AND h.job_id = ah.labels->>'job_id'
			)
			AND NOT EXISTS (
				SELECT 1 FROM job_currents c
				WHERE c.cluster_id = ah.cluster_id AND c.job_id = ah.labels->>'job_id'
			)
			AND NOT EXISTS (
				SELECT 1 FROM job_accounting_alert_recovery_attempts r
				WHERE r.cluster_id = ah.cluster_id AND r.job_id = ah.labels->>'job_id'
					AND r.last_attempt_at >= ?
			)
		GROUP BY ah.labels->>'job_id'
		ORDER BY MAX(ah.occurred_at) DESC, ah.labels->>'job_id'
	`, clusterID, since, retryAfter).Scan(&jobIDs).Error
	return jobIDs, err
}

func (repository *Repository) RecordAccountingAlertRecoveryAttempt(clusterID uint, jobIDs []string, attemptedAt time.Time) error {
	if len(jobIDs) == 0 {
		return nil
	}
	rows := make([]models.JobAccountingAlertRecoveryAttempt, 0, len(jobIDs))
	for _, jobID := range jobIDs {
		jobID = strings.TrimSpace(jobID)
		if jobID == "" {
			continue
		}
		rows = append(rows, models.JobAccountingAlertRecoveryAttempt{ClusterID: clusterID, JobID: jobID, LastAttemptAt: attemptedAt, AttemptCount: 1})
	}
	if len(rows) == 0 {
		return nil
	}
	return repository.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "cluster_id"}, {Name: "job_id"}},
		DoUpdates: clause.Assignments(map[string]any{
			"last_attempt_at": attemptedAt,
			"attempt_count":   gorm.Expr("job_accounting_alert_recovery_attempts.attempt_count + 1"),
			"updated_at":      attemptedAt,
		}),
	}).CreateInBatches(&rows, 500).Error
}

func (repository *Repository) SaveArchiveBatch(batch ArchiveBatch, finalize func(*Repository) error) error {
	return repository.db.Transaction(func(tx *gorm.DB) error {
		transaction := NewRepository(tx)
		if batch.ArchiveCurrent && len(batch.Currents) > 0 {
			if err := transaction.UpsertCurrents(batch.Currents); err != nil {
				return err
			}
		}
		if len(batch.Events) > 0 {
			if err := tx.CreateInBatches(&batch.Events, 500).Error; err != nil {
				return err
			}
		}
		for _, history := range batch.Histories {
			if err := transaction.UpsertHistory(history); err != nil {
				return err
			}
		}
		if len(batch.Samples) > 0 {
			if err := tx.CreateInBatches(&batch.Samples, 1000).Error; err != nil {
				return err
			}
		}
		if len(batch.NodeSamples) > 0 {
			if err := tx.CreateInBatches(&batch.NodeSamples, 1000).Error; err != nil {
				return err
			}
		}
		if batch.ArchiveCurrent {
			query := tx.Model(&models.JobCurrent{}).Where("cluster_id = ? AND active = ?", batch.ClusterID, true)
			if len(batch.SeenJobIDs) > 0 {
				query = query.Where("job_id NOT IN ?", batch.SeenJobIDs)
			}
			// PostgreSQL's three-valued boolean logic makes NOT (NULL AND ...)
			// evaluate to NULL. Most ordinary jobs do not carry backfill.source,
			// so the previous predicate accidentally kept missing jobs active.
			// Only the explicitly backfilled, still-protected rows are exempt.
			query = query.Where("COALESCE(values->>'backfill.source', '') <> ? OR last_seen_at < ?", "prometheus_missing_current", batch.ObservedAt.Add(-10*time.Minute))
			if err := query.Updates(map[string]any{"active": false, "updated_at": batch.ObservedAt}).Error; err != nil {
				return err
			}
		}
		if finalize != nil {
			return finalize(transaction)
		}
		return nil
	})
}

func (repository *Repository) UpsertCurrents(items []models.JobCurrent) error {
	if len(items) == 0 {
		return nil
	}
	return repository.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "cluster_id"}, {Name: "job_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"user", "job_name", "state", "reason", "partition", "health", "health_message",
			"cpu", "allocated_cpu", "memory", "allocated_memory", "read_bps", "write_bps", "processes",
			"allocated_gpu", "gpu_memory", "gpu_processes", "gpu_usage_percent", "submit_time", "start_time",
			"elapsed_seconds", "queue_seconds", "labels", "values", "first_observed_at", "last_observed_at", "last_seen_at",
			"active", "terminal", "updated_at",
		}),
	}).CreateInBatches(&items, 500).Error
}

func (repository *Repository) FindHistoryBackfillCandidates(clusterID uint, cutoff time.Time, maxWindowSeconds, limit int) ([]models.JobHistory, error) {
	var rows []models.JobHistory
	err := repository.db.Where("cluster_id = ? AND start_time IS NOT NULL AND end_observed_at IS NOT NULL AND end_observed_at >= ?", clusterID, cutoff).
		Where("end_observed_at > start_time").Where("EXTRACT(EPOCH FROM (end_observed_at - start_time)) <= ?", maxWindowSeconds).
		// A historical row is usable for alert evaluation only after the new
		// quality marker says that the required resource metrics were observed.
		// Older rows may contain synthetic zeroes but have no provenance, so they
		// deliberately do not prevent a safe replay. They remain queryable and
		// are never deleted by this candidate selection.
		Where(`NOT EXISTS (SELECT 1 FROM job_history_samples WHERE job_history_samples.cluster_id = job_histories.cluster_id AND (job_history_samples.job_id = job_histories.job_id OR job_history_samples.labels->>'array_display_id' = job_histories.job_id OR job_history_samples.values->>'array_display_id' = job_histories.job_id OR job_history_samples.labels->>'internal_job_id' = job_histories.job_id OR job_history_samples.values->>'internal_job_id' = job_histories.job_id) AND job_history_samples.values->>'data_quality' = 'ok')`).
		Where(`NOT EXISTS (SELECT 1 FROM job_resource_hourly_rollups WHERE job_resource_hourly_rollups.cluster_id = job_histories.cluster_id AND (job_resource_hourly_rollups.job_id = job_histories.job_id OR job_resource_hourly_rollups.labels->>'array_display_id' = job_histories.job_id OR job_resource_hourly_rollups.values->>'array_display_id' = job_histories.job_id OR job_resource_hourly_rollups.labels->>'internal_job_id' = job_histories.job_id OR job_resource_hourly_rollups.values->>'internal_job_id' = job_histories.job_id) AND job_resource_hourly_rollups.values->>'data_quality' = 'ok')`).
		Order("(end_observed_at - start_time) DESC").Order("end_observed_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (repository *Repository) FindMissingRunningCandidates(clusterID uint, cutoff, notAfter time.Time, limit int) ([]MissingRunningCandidate, error) {
	var rows []MissingRunningCandidate
	err := repository.db.Raw(`WITH program_variable AS (SELECT id FROM platform_variables WHERE key = 'job.query.program_info' LIMIT 1), latest_program AS (
		SELECT DISTINCT ON (p.subject_key) p.subject_key AS job_id, COALESCE(NULLIF(p.labels->>'user', ''), '-') AS "user",
		COALESCE(NULLIF(p.labels->>'state', ''), '') AS state, COALESCE(NULLIF(p.labels->>'program', ''), '') AS program,
		COALESCE(NULLIF(p.labels->>'source', ''), '') AS source, COALESCE(NULLIF(p.labels->>'instance', ''), '') AS instance, p.observed_at
		FROM platform_variable_samples p JOIN program_variable v ON v.id = p.variable_id
		WHERE p.cluster_id = ? AND p.subject_type = 'job' AND p.subject_key <> '' AND p.observed_at >= ? AND p.observed_at <= ?
		AND lower(COALESCE(p.labels->>'state', '')) = 'running' ORDER BY p.subject_key, p.observed_at DESC)
		SELECT latest_program.* FROM latest_program
		LEFT JOIN job_currents jc ON jc.cluster_id = ? AND jc.job_id = latest_program.job_id
		LEFT JOIN job_histories jh ON jh.cluster_id = ? AND jh.job_id = latest_program.job_id
		WHERE jc.id IS NULL AND jh.id IS NULL ORDER BY latest_program.observed_at DESC LIMIT ?`,
		clusterID, cutoff, notAfter, clusterID, clusterID, limit).Scan(&rows).Error
	return rows, err
}

func (repository *Repository) SaveBackfillSamples(samples []models.JobHistorySample, nodeSamples []models.JobNodeHistorySample) error {
	if len(samples) == 0 && len(nodeSamples) == 0 {
		return nil
	}
	return repository.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", "job_resource_rollup").Error; err != nil {
			return err
		}
		if len(samples) > 0 {
			if err := tx.CreateInBatches(&samples, 1000).Error; err != nil {
				return err
			}
		}
		if len(nodeSamples) > 0 {
			if err := tx.CreateInBatches(&nodeSamples, 1000).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (repository *Repository) RollupAndCleanup(policy CleanupPolicy, now time.Time) (int64, error) {
	var cleaned int64
	err := repository.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", "job_resource_rollup").Error; err != nil {
			return err
		}
		if err := rollupJobResourceHours(tx, now.UTC().Truncate(time.Hour)); err != nil {
			return err
		}
		result, err := CleanupArchive(tx, policy, now)
		cleaned = result
		return err
	})
	return cleaned, err
}

func (repository *Repository) FindActiveGapCandidates(clusterID uint, cutoff time.Time, minGapSeconds, limit int) ([]ActiveGapCandidate, error) {
	var rows []ActiveGapCandidate
	err := repository.db.Model(&models.JobCurrent{}).Select(`job_currents.*, latest.last_sample_at`).
		Joins(`LEFT JOIN (SELECT cluster_id, job_id, MAX(observed_at) AS last_sample_at FROM job_history_samples WHERE cluster_id = ? GROUP BY cluster_id, job_id) latest ON latest.cluster_id = job_currents.cluster_id AND latest.job_id = job_currents.job_id`, clusterID).
		Where("job_currents.cluster_id = ? AND job_currents.active = ? AND job_currents.terminal = ?", clusterID, true, false).
		Where("job_currents.last_observed_at >= ?", cutoff).Where(`latest.last_sample_at IS NOT NULL`).
		Where("job_currents.last_observed_at > latest.last_sample_at + (? * interval '1 second')", minGapSeconds).
		Order("job_currents.last_observed_at - latest.last_sample_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (repository *Repository) FindInternalGapCandidates(clusterID uint, cutoff time.Time, minGapSeconds, limit int) ([]InternalGapCandidate, error) {
	var rows []InternalGapCandidate
	err := repository.db.Raw(`WITH samples AS (
		SELECT job_currents.id AS current_id, job_history_samples.observed_at AS previous_sample_at,
		LEAD(job_history_samples.observed_at) OVER (PARTITION BY job_history_samples.cluster_id, job_history_samples.job_id ORDER BY job_history_samples.observed_at ASC) AS next_sample_at
		FROM job_currents JOIN job_history_samples ON job_history_samples.cluster_id = job_currents.cluster_id AND job_history_samples.job_id = job_currents.job_id
		WHERE job_currents.cluster_id = ? AND job_currents.active = true AND job_currents.terminal = false AND job_history_samples.observed_at >= ?)
		SELECT job_currents.*, samples.previous_sample_at, samples.next_sample_at FROM samples
		JOIN job_currents ON job_currents.id = samples.current_id WHERE samples.next_sample_at IS NOT NULL
		AND samples.next_sample_at > samples.previous_sample_at + (? * interval '1 second')
		ORDER BY samples.next_sample_at - samples.previous_sample_at DESC LIMIT ?`, clusterID, cutoff, minGapSeconds, limit).Scan(&rows).Error
	return rows, err
}

func (repository *Repository) FindAccountingState(clusterID uint, jobID string) (AccountingState, error) {
	var current models.JobCurrent
	query := repository.db.Where("cluster_id = ? AND job_id = ?", clusterID, jobID).Limit(1).Find(&current)
	if query.Error != nil {
		return AccountingState{}, query.Error
	}
	if query.RowsAffected > 0 {
		return AccountingState{Current: &current}, nil
	}
	var history models.JobHistory
	query = repository.db.Where("cluster_id = ? AND job_id = ?", clusterID, jobID).Limit(1).Find(&history)
	if query.Error != nil {
		return AccountingState{}, query.Error
	}
	if query.RowsAffected > 0 {
		return AccountingState{History: &history}, nil
	}
	return AccountingState{}, nil
}

// FindAccountingStates loads reconciliation state in bounded batches. The
// accounting exporter can expose tens of thousands of completed jobs, so doing
// two point queries per job makes a scheduled run slower than its own interval.
func (repository *Repository) FindAccountingStates(clusterID uint, jobIDs []string) (map[string]AccountingState, error) {
	states := make(map[string]AccountingState, len(jobIDs))
	const batchSize = 5000
	for start := 0; start < len(jobIDs); start += batchSize {
		end := start + batchSize
		if end > len(jobIDs) {
			end = len(jobIDs)
		}
		batch := jobIDs[start:end]
		var currents []models.JobCurrent
		if err := repository.db.Where("cluster_id = ? AND job_id IN ?", clusterID, batch).Find(&currents).Error; err != nil {
			return nil, err
		}
		for index := range currents {
			item := currents[index]
			state := states[item.JobID]
			state.Current = &item
			states[item.JobID] = state
		}
		var histories []models.JobHistory
		if err := repository.db.Where("cluster_id = ? AND job_id IN ?", clusterID, batch).Find(&histories).Error; err != nil {
			return nil, err
		}
		for index := range histories {
			item := histories[index]
			state := states[item.JobID]
			state.History = &item
			states[item.JobID] = state
		}
	}
	return states, nil
}

func AccountingHistoriesEqual(left, right models.JobHistory) bool {
	return historiesEqual(left, right)
}

func (repository *Repository) LoadAccountingReconciliationCursor(dataSourceID uint, clusterID uint, initial time.Time) (models.JobAccountingReconciliationCursor, error) {
	cursor := models.JobAccountingReconciliationCursor{DataSourceID: dataSourceID, ClusterID: clusterID, CursorAt: initial}
	err := repository.db.Where("data_source_id = ? AND cluster_id = ?", dataSourceID, clusterID).FirstOrCreate(&cursor).Error
	return cursor, err
}

func (repository *Repository) AdvanceAccountingReconciliationCursor(id uint, cursorAt time.Time, succeededAt time.Time) error {
	return repository.db.Model(&models.JobAccountingReconciliationCursor{}).Where("id = ?", id).Updates(map[string]any{
		"cursor_at":       cursorAt,
		"last_success_at": &succeededAt,
	}).Error
}

// SaveAccounting persists one accounting reconciliation atomically.
func (repository *Repository) SaveAccounting(history models.JobHistory, currentID *uint, currentUpdates map[string]any, event *models.JobEvent) error {
	return repository.db.Transaction(func(tx *gorm.DB) error {
		transaction := NewRepository(tx)
		if err := transaction.UpsertHistory(history); err != nil {
			return err
		}
		if currentID != nil {
			if err := tx.Model(&models.JobCurrent{}).Where("id = ?", *currentID).Updates(currentUpdates).Error; err != nil {
				return err
			}
		}
		if event != nil {
			if err := tx.Create(event).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (repository *Repository) UpsertHistory(history models.JobHistory) error {
	var existing models.JobHistory
	query := repository.db.Where("cluster_id = ? AND job_id = ?", history.ClusterID, history.JobID).Limit(1).Find(&existing)
	if query.Error != nil {
		return query.Error
	}
	if query.RowsAffected == 0 {
		return repository.db.Create(&history).Error
	}
	history.ID = existing.ID
	history.CreatedAt = existing.CreatedAt
	preserveSyntheticTerminalAuditValues(&history, existing)
	if existing.FirstObservedAt.Before(history.FirstObservedAt) {
		history.FirstObservedAt = existing.FirstObservedAt
	}
	if historiesEqual(existing, history) {
		return nil
	}
	return repository.db.Save(&history).Error
}

func preserveSyntheticTerminalAuditValues(history *models.JobHistory, existing models.JobHistory) {
	if history == nil {
		return
	}
	for key, value := range existing.Values {
		if !strings.HasPrefix(key, "archive.synthetic_terminal_") {
			continue
		}
		if history.Values == nil {
			history.Values = models.JSONB{}
		}
		if _, present := history.Values[key]; !present {
			history.Values[key] = value
		}
	}
}

func (repository *Repository) FindMissingCurrents(clusterID uint, seen []string, cutoff time.Time) ([]models.JobCurrent, error) {
	query := repository.db.Where("cluster_id = ? AND terminal = ? AND last_seen_at <= ?", clusterID, false, cutoff).
		Where("(active = ? OR active = ?)", false, true)
	if len(seen) > 0 {
		query = query.Where("job_id NOT IN ?", seen)
	}
	var rows []models.JobCurrent
	err := query.Find(&rows).Error
	return rows, err
}

func (repository *Repository) MarkCurrentTerminal(row models.JobCurrent, state, reason string, now time.Time) error {
	values := make(models.JSONB, len(row.Values)+3)
	for key, value := range row.Values {
		values[key] = value
	}
	values["archive.synthetic_terminal_source"] = "missing_current_snapshot"
	values["archive.synthetic_terminal_previous_state"] = row.State
	values["archive.synthetic_terminal_marked_at"] = now.UTC().Format(time.RFC3339Nano)
	return repository.db.Model(&models.JobCurrent{}).Where("id = ?", row.ID).Updates(map[string]any{
		"active": false, "terminal": true, "state": state, "reason": reason, "updated_at": now,
		"values": values,
	}).Error
}

func (repository *Repository) MarkHistoryReopenedAfterSourceRecovery(clusterID uint, jobID, state string, now time.Time) error {
	var history models.JobHistory
	query := repository.db.Clauses(clause.Locking{Strength: "UPDATE"}).Where("cluster_id = ? AND job_id = ?", clusterID, jobID).First(&history)
	if query.Error == gorm.ErrRecordNotFound {
		return nil
	}
	if query.Error != nil {
		return query.Error
	}
	if !IsSyntheticMissingTerminal(history.FinalState, history.Values) {
		return fmt.Errorf("refuse to supersede non-synthetic terminal history for recovered job %s (state %q)", jobID, history.FinalState)
	}
	values := make(models.JSONB, len(history.Values)+4)
	for key, value := range history.Values {
		values[key] = value
	}
	if values["archive.synthetic_terminal_superseded"] == true {
		return nil
	}
	values["archive.synthetic_terminal_superseded"] = true
	values["archive.synthetic_terminal_previous_state"] = history.FinalState
	values["archive.synthetic_terminal_previous_end_observed_at"] = history.EndObservedAt.UTC().Format(time.RFC3339Nano)
	values["archive.synthetic_terminal_recovered_at"] = now.UTC().Format(time.RFC3339Nano)
	values["archive.synthetic_terminal_recovered_state"] = strings.ToUpper(strings.TrimSpace(state))
	return repository.db.Model(&models.JobHistory{}).Where("id = ?", history.ID).Updates(map[string]any{
		"final_state":     "SOURCE_RECOVERED",
		"reason":          "实时作业数据恢复；此前因快照缺失生成的终态记录已作废",
		"end_observed_at": time.Unix(0, 0).UTC(),
		"values":          values,
		"updated_at":      now,
	}).Error
}

func (repository *Repository) LatestHistorySampleTimes(clusterID uint, jobIDs []string) (map[string]time.Time, error) {
	result := map[string]time.Time{}
	if len(jobIDs) == 0 {
		return result, nil
	}
	var rows []latestSampleTimeRow
	err := repository.db.Model(&models.JobHistorySample{}).
		Select("job_id, MAX(observed_at) AS observed_at").
		Where("cluster_id = ? AND job_id IN ?", clusterID, jobIDs).
		Group("job_id").
		Scan(&rows).Error
	if err != nil {
		return result, err
	}
	for _, row := range rows {
		if row.JobID != "" && !row.ObservedAt.IsZero() {
			result[row.JobID] = row.ObservedAt
		}
	}
	return result, nil
}

func (repository *Repository) LatestNodeHistorySampleTimes(clusterID uint, jobIDs []string) (map[string]time.Time, error) {
	result := map[string]time.Time{}
	if len(jobIDs) == 0 {
		return result, nil
	}
	var rows []latestSampleTimeRow
	err := repository.db.Model(&models.JobNodeHistorySample{}).
		Select("job_id, node, MAX(observed_at) AS observed_at").
		Where("cluster_id = ? AND job_id IN ?", clusterID, jobIDs).
		Group("job_id, node").
		Scan(&rows).Error
	if err != nil {
		return result, err
	}
	for _, row := range rows {
		if row.JobID != "" && row.Node != "" && !row.ObservedAt.IsZero() {
			result[NodeSampleKey(row.JobID, row.Node)] = row.ObservedAt
		}
	}
	return result, nil
}

func (repository *Repository) Cleanup(policy CleanupPolicy, now time.Time) (int64, error) {
	return CleanupArchive(repository.db, policy, now)
}

func NodeSampleKey(jobID, node string) string {
	return jobID + "\x00" + node
}

type latestSampleTimeRow struct {
	JobID      string
	Node       string
	ObservedAt time.Time
}

func historiesEqual(left, right models.JobHistory) bool {
	return left.ClusterID == right.ClusterID && left.JobID == right.JobID && left.User == right.User &&
		left.JobName == right.JobName && left.FinalState == right.FinalState && left.Reason == right.Reason &&
		left.Partition == right.Partition && left.Health == right.Health && optionalTimesEqual(left.SubmitTime, right.SubmitTime) &&
		optionalTimesEqual(left.StartTime, right.StartTime) && left.EndObservedAt.Equal(right.EndObservedAt) &&
		left.FirstObservedAt.Equal(right.FirstObservedAt) && left.LastSeenAt.Equal(right.LastSeenAt) &&
		reflect.DeepEqual(left.Labels, right.Labels) && reflect.DeepEqual(left.Values, right.Values)
}

func optionalTimesEqual(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == right
	}
	return left.Equal(*right)
}
