package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type JobNodeDetailResponse struct {
	ClusterID      uint                            `json:"cluster_id"`
	JobID          string                          `json:"job_id"`
	Source         string                          `json:"source"`
	CacheKey       string                          `json:"cache_key,omitempty"`
	CacheHit       bool                            `json:"cache_hit"`
	CachedAt       *time.Time                      `json:"cached_at,omitempty"`
	SourceVariable string                          `json:"source_variable"`
	SourceField    string                          `json:"source_field"`
	RequestedNodes []string                        `json:"requested_nodes"`
	MatchedNodes   []JobNodeResolveItem            `json:"matched_nodes"`
	UnmatchedNodes []string                        `json:"unmatched_nodes"`
	Columns        []JobMonitoringNodeDetailColumn `json:"columns"`
	Rows           []JobNodeDetailRow              `json:"rows"`
	Relation       JobMonitoringNodeRelationConfig `json:"relation"`
	Message        string                          `json:"message"`
}

type JobNodeDetailRow struct {
	Name      string                        `json:"name"`
	MatchedBy string                        `json:"matched_by"`
	Node      models.Node                   `json:"node"`
	Values    map[string]JobNodeDetailValue `json:"values"`
}

type JobNodeDetailValue struct {
	Value      *float64   `json:"value,omitempty"`
	Text       string     `json:"text,omitempty"`
	Status     string     `json:"status"`
	Message    string     `json:"message,omitempty"`
	ObservedAt *time.Time `json:"observed_at,omitempty"`
}

func GetJobNodeDetails(c *gin.Context) {
	repository := jobmonitoring.NewRepository(database.DB)
	monitoringContext, err := jobMonitoringContextFromRequestWithRepository(c, repository, true)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !monitoringContext.DataSourceFound {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster monitoring data source not found"})
		return
	}

	cluster := monitoringContext.Cluster
	dataSource := monitoringContext.DataSource
	config := parseJobMetricConfig(monitoringContext.DataSourceConfig, monitoringContext.TemplateConfig)
	relation := config.View.NodeRelation
	if relation.SourceField == "" && relation.SourceVariable == "" {
		relation = defaultJobMonitoringNodeRelationConfig()
	}

	jobID := strings.TrimSpace(c.Query("job_id"))
	if jobID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "job_id is required"})
		return
	}
	scope, ok := resolveJobAccessScope(c, "job_read_node_detail")
	if !ok {
		return
	}
	if !requireJobOwnershipForScope(c, scope, cluster.ID, jobID) {
		return
	}
	nodeNames := uniqueJobNodeStrings(splitNodeNames(c.Query("nodes")))
	if scope.SelfOnly {
		nodeNames = nil
	}
	if len(nodeNames) == 0 {
		nodeNames = uniqueJobNodeStrings(jobNodeNamesFromStore(repository, cluster.ID, jobID, relation))
	}
	nodeNames = uniqueJobNodeStringsByRelation(nodeNames, relation)
	observedAt := parseJobNodeDetailObservedAt(c.Query("observed_at"))

	assetNodes, err := repository.FindClusterNodes(cluster.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster nodes failed"})
		return
	}
	matched, unmatched := resolveJobNodeAssets(nodeNames, assetNodes, relation)
	rows := jobNodeDetailRows(matched)
	cacheKey := jobNodeDetailCacheKey(cluster.ID, jobID, nodeNames, observedAt, jobMonitoringConfigSignature(config))
	response := JobNodeDetailResponse{
		ClusterID:      cluster.ID,
		JobID:          jobID,
		Source:         "metric_template",
		CacheKey:       cacheKey,
		SourceVariable: defaultString(relation.SourceVariable, "job.nodes"),
		SourceField:    defaultString(relation.SourceField, "nodes"),
		RequestedNodes: nodeNames,
		MatchedNodes:   matched,
		UnmatchedNodes: unmatched,
		Columns:        config.View.NodeDetail.Columns,
		Rows:           rows,
		Relation:       relation,
	}
	if !config.View.NodeDetail.Enabled {
		response.Source = "disabled"
		response.Message = "job node detail is disabled"
		c.JSON(http.StatusOK, response)
		return
	}
	cacheTTL := jobNodeDetailCacheTTL(config)
	if config.View.NodeDetail.CacheEnabled && cacheTTL > 0 {
		var cached JobNodeDetailResponse
		if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "load job node detail cache failed"})
			return
		} else if ok {
			cached.CacheKey = cacheKey
			cached.CacheHit = true
			c.JSON(http.StatusOK, cached)
			return
		}
	}
	fillJobNodeDetailValues(c.Request.Context(), repository, jobNodeDetailPrometheusClient{}, dataSource, cluster, config, jobID, rows, observedAt)
	fillJobNodeDetailArchiveFallback(repository, cluster.ID, jobID, rows, config.View.NodeRelation, observedAt)
	applyJobNodeDetailDerivedFields(config, rows)
	response.Rows = rows
	cachedAt := time.Now()
	response.CachedAt = &cachedAt
	if config.View.NodeDetail.CacheEnabled && cacheTTL > 0 {
		_ = cache.SetJSON(c.Request.Context(), cacheKey, response, cacheTTL)
	}
	c.JSON(http.StatusOK, response)
}

func jobNodeDetailCacheKey(clusterID uint, jobID string, nodeNames []string, observedAt *time.Time, signature string) string {
	timePart := "latest"
	if observedAt != nil && !observedAt.IsZero() {
		timePart = observedAt.UTC().Format(time.RFC3339Nano)
	}
	parts := []string{
		fmt.Sprintf("cluster=%d", clusterID),
		"job=" + strings.ReplaceAll(jobID, ":", "_"),
		"nodes=" + strings.ReplaceAll(strings.Join(nodeNames, ","), ":", "_"),
		"observed_at=" + timePart,
		"signature=" + signature,
	}
	return "ops:jobs:node-detail:v1:" + monitoringRangeQueryHash(strings.Join(parts, "|"))
}

func parseJobNodeDetailObservedAt(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, raw); err == nil && !parsed.IsZero() {
			return &parsed
		}
	}
	return nil
}

func jobNodeDetailCacheTTL(config jobMetricConfig) time.Duration {
	seconds := config.View.NodeDetail.CacheTTLSeconds
	if seconds <= 0 {
		return config.CacheTTL
	}
	if seconds < 5 {
		seconds = 5
	}
	return time.Duration(seconds) * time.Second
}

func jobNodeDetailRows(items []JobNodeResolveItem) []JobNodeDetailRow {
	rows := make([]JobNodeDetailRow, 0, len(items))
	for _, item := range items {
		rows = append(rows, JobNodeDetailRow{
			Name:      item.Name,
			MatchedBy: item.MatchedBy,
			Node:      item.Node,
			Values:    map[string]JobNodeDetailValue{},
		})
	}
	return rows
}
