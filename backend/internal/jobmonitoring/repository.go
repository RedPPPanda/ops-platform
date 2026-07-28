package jobmonitoring

import (
	"time"

	"gorm.io/gorm"

	"ops-platform/backend/internal/models"
)

// Repository owns persistence queries for the job-monitoring domain.
type Repository struct {
	db *gorm.DB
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
