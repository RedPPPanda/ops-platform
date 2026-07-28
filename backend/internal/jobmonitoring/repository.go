package jobmonitoring

import (
	"reflect"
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
			query = query.Where("NOT (values->>'backfill.source' = ? AND last_seen_at >= ?)", "prometheus_missing_current", batch.ObservedAt.Add(-10*time.Minute))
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
			"elapsed_seconds", "queue_seconds", "values", "first_observed_at", "last_observed_at", "last_seen_at",
			"active", "terminal", "updated_at",
		}),
	}).CreateInBatches(&items, 500).Error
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
	if existing.FirstObservedAt.Before(history.FirstObservedAt) {
		history.FirstObservedAt = existing.FirstObservedAt
	}
	if historiesEqual(existing, history) {
		return nil
	}
	return repository.db.Save(&history).Error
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

func (repository *Repository) MarkCurrentTerminal(id uint, state, reason string, now time.Time) error {
	return repository.db.Model(&models.JobCurrent{}).Where("id = ?", id).Updates(map[string]any{
		"active": false, "terminal": true, "state": state, "reason": reason, "updated_at": now,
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
