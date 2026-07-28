package jobmonitoring

import (
	"errors"
	"strings"

	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

// MonitoringStore is the read boundary required by the live monitoring pipeline.
type MonitoringStore interface {
	IdleWindowStore
	FindNodeRoles(clusterID uint) (map[string]string, error)
	FindActiveCurrents(clusterID uint) ([]models.JobCurrent, error)
}

// JobNodeSourceStore provides the persisted fallback chain used to resolve a
// job's node names when they are not supplied by the request.
type JobNodeSourceStore interface {
	FindJobCurrent(clusterID uint, jobID string) (*models.JobCurrent, error)
	FindJobHistory(clusterID uint, jobID string) (*models.JobHistory, error)
	FindRecentJobNodeNames(clusterID uint, jobID string, limit int) ([]string, error)
}

func (repository *Repository) FindClusterNodes(clusterID uint) ([]models.Node, error) {
	var nodes []models.Node
	err := repository.db.Where("cluster_id = ?", clusterID).Order("hostname ASC").Find(&nodes).Error
	return nodes, err
}

func (repository *Repository) FindNodeRoles(clusterID uint) (map[string]string, error) {
	var nodes []models.Node
	if err := repository.db.Select("hostname", "role").Where("cluster_id = ?", clusterID).Find(&nodes).Error; err != nil {
		return nil, err
	}
	return NodeRoles(nodes), nil
}

func NodeRoles(nodes []models.Node) map[string]string {
	roles := make(map[string]string, len(nodes))
	for _, node := range nodes {
		hostname := strings.TrimSpace(node.Hostname)
		role := strings.TrimSpace(node.Role)
		if hostname != "" && role != "" {
			roles[hostname] = role
		}
	}
	return roles
}

func (repository *Repository) FindJobCurrent(clusterID uint, jobID string) (*models.JobCurrent, error) {
	if strings.TrimSpace(jobID) == "" {
		return nil, nil
	}
	var current models.JobCurrent
	err := repository.db.Where("cluster_id = ? AND job_id = ?", clusterID, jobID).Take(&current).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &current, err
}

func (repository *Repository) FindJobHistory(clusterID uint, jobID string) (*models.JobHistory, error) {
	if strings.TrimSpace(jobID) == "" {
		return nil, nil
	}
	var history models.JobHistory
	err := repository.db.Where("cluster_id = ? AND job_id = ?", clusterID, jobID).Take(&history).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &history, err
}

func (repository *Repository) FindRecentJobNodeNames(clusterID uint, jobID string, limit int) ([]string, error) {
	if strings.TrimSpace(jobID) == "" {
		return []string{}, nil
	}
	if limit <= 0 {
		limit = 500
	}
	var rows []models.JobNodeHistorySample
	err := repository.db.
		Where("cluster_id = ? AND job_id = ?", clusterID, jobID).
		Order("observed_at DESC, id DESC").
		Limit(limit).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	nodes := make([]string, 0, len(rows))
	for _, row := range rows {
		nodes = append(nodes, row.Node)
	}
	return nodes, nil
}
