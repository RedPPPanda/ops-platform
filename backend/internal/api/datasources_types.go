package api

import (
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

type DataSourceRequest struct {
	Name           string       `json:"name" binding:"required"`
	Type           string       `json:"type" binding:"required"`
	URL            string       `json:"url" binding:"required"`
	AuthType       string       `json:"auth_type"`
	Username       string       `json:"username"`
	Password       string       `json:"password"`
	Token          string       `json:"token"`
	TimeoutSeconds int          `json:"timeout_seconds"`
	Status         string       `json:"status"`
	Description    string       `json:"description"`
	Config         models.JSONB `json:"config"`
	ClusterCodes   []string     `json:"cluster_codes"`
}

type DataSourceResponse struct {
	ID               uint             `json:"id"`
	DefinitionSource string           `json:"definition_source"`
	DefinitionKey    string           `json:"definition_key"`
	Name             string           `json:"name"`
	Type             string           `json:"type"`
	URL              string           `json:"url"`
	AuthType         string           `json:"auth_type"`
	Username         string           `json:"username,omitempty"`
	SecretSet        bool             `json:"secret_set"`
	TimeoutSeconds   int              `json:"timeout_seconds"`
	Status           string           `json:"status"`
	Description      string           `json:"description"`
	Config           models.JSONB     `json:"config"`
	ClusterIDs       []uint           `json:"cluster_ids"`
	ClusterCodes     []string         `json:"cluster_codes"`
	Clusters         []models.Cluster `json:"clusters,omitempty"`
	LastCheckedAt    *time.Time       `json:"last_checked_at"`
	LastCheckMessage string           `json:"last_check_message"`
	CreatedAt        time.Time        `json:"created_at"`
	UpdatedAt        time.Time        `json:"updated_at"`
}

type PrometheusQueryResponse = jobmonitoring.PrometheusResponse
type PrometheusQueryResult = jobmonitoring.PrometheusResult

type DataSourceSyncResult struct {
	DataSourceID uint `json:"data_source_id"`
	Clusters     []struct {
		ClusterID    uint                 `json:"cluster_id"`
		Code         string               `json:"code"`
		Online       int64                `json:"online"`
		Stale        int64                `json:"stale"`
		Offline      int64                `json:"offline"`
		Total        int64                `json:"total"`
		StatusCounts []ClusterStatusCount `json:"status_counts"`
	} `json:"clusters"`
}

type DataSourceDiscoverResult struct {
	DataSourceID uint                              `json:"data_source_id"`
	Clusters     []DataSourceDiscoverClusterResult `json:"clusters"`
}

type DataSourceDiscoverClusterResult struct {
	ClusterID   uint                          `json:"cluster_id"`
	Code        string                        `json:"code"`
	Created     int64                         `json:"created"`
	Updated     int64                         `json:"updated"`
	Total       int64                         `json:"total"`
	Diagnostics DataSourceDiscoverDiagnostics `json:"diagnostics"`
}

type DataSourceDiscoverDiagnostics struct {
	Query                 string `json:"query"`
	PrometheusResultCount int64  `json:"prometheus_result_count"`
	RecognizedNodeCount   int64  `json:"recognized_node_count"`
	DiscardedResultCount  int64  `json:"discarded_result_count"`
}

type discoveredNode struct {
	Hostname    string
	Role        string
	Status      string
	ExporterSet map[string]struct{}
	Jobs        map[string]struct{}
	Instances   []string
	LastValue   float64
	ObservedAt  *time.Time
}
