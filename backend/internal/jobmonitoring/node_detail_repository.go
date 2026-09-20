package jobmonitoring

import (
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

// NodeDetailStore contains the persisted reads required to build node details.
// Keeping this boundary in the domain package lets the API focus on response
// projection and makes the data source replaceable in tests.
type NodeDetailStore interface {
	FindClusterNodes(clusterID uint) ([]models.Node, error)
	FindNodeVariableSamples(query NodeVariableSampleQuery) ([]models.PlatformVariableSample, error)
	FindJobNodeHistorySamples(query JobNodeHistorySampleQuery) ([]models.JobNodeHistorySample, error)
}

type NodeVariableSampleQuery struct {
	ClusterID   uint
	VariableKey string
	NodeIDs     []uint
	SubjectKeys []string
	MaxAge      time.Duration
	Limit       int
}

type JobNodeHistorySampleQuery struct {
	ClusterID uint
	JobID     string
	NotAfter  *time.Time
	Limit     int
}

func (repository *Repository) FindNodeVariableSamples(query NodeVariableSampleQuery) ([]models.PlatformVariableSample, error) {
	variableKey := strings.TrimSpace(query.VariableKey)
	if variableKey == "" || query.ClusterID == 0 || query.Limit <= 0 {
		return nil, nil
	}

	var variable models.PlatformVariable
	if err := repository.db.Where("key = ? AND enabled = ?", variableKey, true).First(&variable).Error; err != nil {
		return nil, err
	}

	dbQuery := repository.db.
		Where("variable_id = ? AND cluster_id = ? AND subject_type = ?", variable.ID, query.ClusterID, "node").
		Order("observed_at DESC, id DESC").
		Limit(query.Limit)
	if query.MaxAge > 0 {
		dbQuery = dbQuery.Where("observed_at >= ?", time.Now().Add(-query.MaxAge))
	}
	if len(query.NodeIDs) > 0 && len(query.SubjectKeys) > 0 {
		dbQuery = dbQuery.Where("(node_id IN ? OR subject_key IN ?)", query.NodeIDs, query.SubjectKeys)
	} else if len(query.NodeIDs) > 0 {
		dbQuery = dbQuery.Where("node_id IN ?", query.NodeIDs)
	} else if len(query.SubjectKeys) > 0 {
		dbQuery = dbQuery.Where("subject_key IN ?", query.SubjectKeys)
	} else {
		return nil, nil
	}

	var samples []models.PlatformVariableSample
	if err := dbQuery.Find(&samples).Error; err != nil {
		return nil, err
	}
	return samples, nil
}

func (repository *Repository) FindJobNodeHistorySamples(query JobNodeHistorySampleQuery) ([]models.JobNodeHistorySample, error) {
	jobID := strings.TrimSpace(query.JobID)
	if query.ClusterID == 0 || jobID == "" || query.Limit <= 0 {
		return nil, nil
	}
	dbQuery := repository.db.
		Where("cluster_id = ? AND job_id = ?", query.ClusterID, jobID).
		Order("observed_at DESC, id DESC").
		Limit(query.Limit)
	if query.NotAfter != nil && !query.NotAfter.IsZero() {
		dbQuery = dbQuery.Where("observed_at <= ?", *query.NotAfter)
	}
	var samples []models.JobNodeHistorySample
	if err := dbQuery.Find(&samples).Error; err != nil {
		return nil, err
	}
	return samples, nil
}
