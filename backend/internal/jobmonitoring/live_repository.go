package jobmonitoring

import "ops-platform/backend/internal/models"

func (repository *Repository) FindActiveCurrents(clusterID uint) ([]models.JobCurrent, error) {
	var rows []models.JobCurrent
	err := repository.db.
		Where("cluster_id = ? AND active = ?", clusterID, true).
		Order("last_seen_at DESC").
		Find(&rows).Error
	return rows, err
}
