package api

import (
	"context"
	"crypto/sha1"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type ClusterRequest struct {
	Name           string       `json:"name" binding:"required"`
	Code           string       `json:"code" binding:"required"`
	Type           string       `json:"type" binding:"required"`
	Environment    string       `json:"environment"`
	Status         string       `json:"status"`
	Endpoint       string       `json:"endpoint"`
	DataSourceType string       `json:"data_source_type"`
	Description    string       `json:"description"`
	Labels         models.JSONB `json:"labels"`
	Metadata       models.JSONB `json:"metadata"`
}

type NodeRequest struct {
	ClusterID    uint         `json:"cluster_id" binding:"required"`
	Hostname     string       `json:"hostname" binding:"required"`
	ManagementIP string       `json:"management_ip"`
	ServiceIP    string       `json:"service_ip"`
	Role         string       `json:"role"`
	Status       string       `json:"status"`
	CPUCoreCount int          `json:"cpu_core_count"`
	MemoryGB     int          `json:"memory_gb"`
	GPUCount     int          `json:"gpu_count"`
	OS           string       `json:"os"`
	Kernel       string       `json:"kernel"`
	Arch         string       `json:"arch"`
	Description  string       `json:"description"`
	Labels       models.JSONB `json:"labels"`
	Metadata     models.JSONB `json:"metadata"`
}

type NodeImportReport struct {
	Created int64    `json:"created"`
	Updated int64    `json:"updated"`
	Skipped int64    `json:"skipped"`
	Errors  []string `json:"errors"`
}

type ClusterStatusCount struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

type ClusterRoleCount struct {
	Role  string `json:"role"`
	Count int64  `json:"count"`
}

type ClusterCapacity struct {
	NodeCount int64 `json:"node_count"`
	CPUCore   int64 `json:"cpu_core"`
	MemoryGB  int64 `json:"memory_gb"`
	GPUCount  int64 `json:"gpu_count"`
}

type ClusterDetailResponse struct {
	Cluster      models.Cluster       `json:"cluster"`
	Capacity     ClusterCapacity      `json:"capacity"`
	StatusCounts []ClusterStatusCount `json:"status_counts"`
	RoleCounts   []ClusterRoleCount   `json:"role_counts"`
}

type NodeStatusSnapshot struct {
	NodeID     uint         `json:"node_id"`
	ClusterID  uint         `json:"cluster_id"`
	Hostname   string       `json:"hostname"`
	Status     string       `json:"status"`
	Source     string       `json:"source"`
	ObservedAt *time.Time   `json:"observed_at"`
	Message    string       `json:"message"`
	Metrics    models.JSONB `json:"metrics"`
}

type ClusterStatusSummary struct {
	ClusterID    uint                 `json:"cluster_id"`
	Source       string               `json:"source"`
	ObservedAt   *time.Time           `json:"observed_at"`
	StatusCounts []ClusterStatusCount `json:"status_counts"`
	Metrics      models.JSONB         `json:"metrics"`
}

type NodeMetricPanel struct {
	Key        string     `json:"key"`
	Title      string     `json:"title"`
	Type       string     `json:"type"`
	Unit       string     `json:"unit"`
	Value      *float64   `json:"value"`
	Status     string     `json:"status"`
	Message    string     `json:"message"`
	ObservedAt *time.Time `json:"observed_at"`
}

type NodeMetricsResponse struct {
	NodeID     uint              `json:"node_id"`
	Source     string            `json:"source"`
	ObservedAt *time.Time        `json:"observed_at"`
	CacheKey   string            `json:"cache_key"`
	CacheHit   bool              `json:"cache_hit"`
	Panels     []NodeMetricPanel `json:"panels"`
}

type ClusterMetricsResponse struct {
	ClusterID  uint              `json:"cluster_id"`
	Source     string            `json:"source"`
	ObservedAt *time.Time        `json:"observed_at"`
	CacheKey   string            `json:"cache_key"`
	CacheHit   bool              `json:"cache_hit"`
	Panels     []NodeMetricPanel `json:"panels"`
}

type NodeTableMetricValue struct {
	Value      *float64   `json:"value"`
	Status     string     `json:"status"`
	Message    string     `json:"message"`
	ObservedAt *time.Time `json:"observed_at"`
}

type NodeTableMetricColumn struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Unit  string `json:"unit"`
	Type  string `json:"type"`
}

type NodeTableMetricRow struct {
	NodeID   uint                            `json:"node_id"`
	Hostname string                          `json:"hostname"`
	Values   map[string]NodeTableMetricValue `json:"values"`
}

type NodeTableMetricsResponse struct {
	ClusterID  uint                    `json:"cluster_id"`
	Source     string                  `json:"source"`
	ObservedAt *time.Time              `json:"observed_at"`
	CacheKey   string                  `json:"cache_key"`
	CacheHit   bool                    `json:"cache_hit"`
	Columns    []NodeTableMetricColumn `json:"columns"`
	Rows       []NodeTableMetricRow    `json:"rows"`
}

type ClusterMonitoringSummary struct {
	ClusterID        uint                    `json:"cluster_id"`
	Source           string                  `json:"source"`
	ObservedAt       *time.Time              `json:"observed_at"`
	CacheKey         string                  `json:"cache_key"`
	CacheHit         bool                    `json:"cache_hit"`
	CachedAt         *time.Time              `json:"cached_at"`
	StatusCounts     []ClusterStatusCount    `json:"status_counts"`
	OfflineNodes     []ClusterMonitoringNode `json:"offline_nodes"`
	StaleNodes       []ClusterMonitoringNode `json:"stale_nodes"`
	UnknownNodes     []ClusterMonitoringNode `json:"unknown_nodes"`
	OldObservedNodes []ClusterMonitoringNode `json:"old_observed_nodes"`
	MetricAlerts     []ClusterMetricAlert    `json:"metric_alerts"`
}

type ClusterMonitoringNode struct {
	ID             uint       `json:"id"`
	Hostname       string     `json:"hostname"`
	ManagementIP   string     `json:"management_ip"`
	Role           string     `json:"role"`
	Status         string     `json:"status"`
	LastObservedAt *time.Time `json:"last_observed_at"`
	Message        string     `json:"message"`
}

type ClusterMetricAlert struct {
	Key        string     `json:"key"`
	Title      string     `json:"title"`
	Hostname   string     `json:"hostname"`
	Value      *float64   `json:"value"`
	Unit       string     `json:"unit"`
	Severity   string     `json:"severity"`
	ObservedAt *time.Time `json:"observed_at"`
	Message    string     `json:"message"`
}

type metricPanelConfig struct {
	Key         string
	Title       string
	Type        string
	Unit        string
	Query       string
	TTLSeconds  int
	VariableKey string
}

type monitoringRuleConfig struct {
	Key       string
	Title     string
	Query     string
	Unit      string
	Operator  string
	Threshold float64
	Severity  string
	Limit     int
	Hostnames map[string]struct{}
}

type observedNodeStatus struct {
	Status     string
	ObservedAt *time.Time
}

func ListClusters(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.Cluster{})

	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("name ILIKE ? OR code ILIKE ?", like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count clusters failed"})
		return
	}

	var clusters []models.Cluster
	if err := query.Order("id ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&clusters).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list clusters failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": clusters, "total": total, "page": page, "page_size": pageSize})
}

func GetCluster(c *gin.Context) {
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	var capacity ClusterCapacity
	if err := database.DB.Model(&models.Node{}).
		Select("COUNT(*) AS node_count, COALESCE(SUM(cpu_core_count), 0) AS cpu_core, COALESCE(SUM(memory_gb), 0) AS memory_gb, COALESCE(SUM(gpu_count), 0) AS gpu_count").
		Where("cluster_id = ?", cluster.ID).
		Scan(&capacity).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster capacity failed"})
		return
	}

	var statusCounts []ClusterStatusCount
	if err := database.DB.Model(&models.Node{}).
		Select("status, COUNT(*) AS count").
		Where("cluster_id = ?", cluster.ID).
		Group("status").
		Order("status ASC").
		Scan(&statusCounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster status counts failed"})
		return
	}

	var roleCounts []ClusterRoleCount
	if err := database.DB.Model(&models.Node{}).
		Select("role, COUNT(*) AS count").
		Where("cluster_id = ?", cluster.ID).
		Group("role").
		Order("count DESC").
		Scan(&roleCounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster role counts failed"})
		return
	}

	c.JSON(http.StatusOK, ClusterDetailResponse{
		Cluster:      cluster,
		Capacity:     capacity,
		StatusCounts: statusCounts,
		RoleCounts:   roleCounts,
	})
}

func GetClusterStatusSummary(c *gin.Context) {
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	var summary ClusterStatusSummary
	if ok, err := cache.GetJSON(c.Request.Context(), cache.ClusterSummaryKey(cluster.ID), &summary); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster status cache failed"})
		return
	} else if ok {
		if summary.Source == "" {
			summary.Source = "redis"
		}
		c.JSON(http.StatusOK, summary)
		return
	}

	var statusCounts []ClusterStatusCount
	if err := database.DB.Model(&models.Node{}).
		Select("status, COUNT(*) AS count").
		Where("cluster_id = ?", cluster.ID).
		Group("status").
		Order("status ASC").
		Scan(&statusCounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster status summary failed"})
		return
	}

	c.JSON(http.StatusOK, ClusterStatusSummary{
		ClusterID:    cluster.ID,
		Source:       "database",
		StatusCounts: statusCounts,
		Metrics:      models.JSONB{},
	})
}

func GetClusterMetrics(c *gin.Context) {
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	cacheKey := cache.ClusterMetricsKey(cluster.ID)
	var cached ClusterMetricsResponse
	if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster metrics cache failed"})
		return
	} else if ok {
		if cached.Source == "" {
			cached.Source = "redis"
		}
		cached.CacheKey = cacheKey
		cached.CacheHit = true
		normalizeMetricResponsePanels(cached.Panels)
		c.JSON(http.StatusOK, cached)
		return
	}

	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster monitoring data source failed"})
		return
	}
	if !ok {
		c.JSON(http.StatusOK, ClusterMetricsResponse{ClusterID: cluster.ID, Source: "none", CacheKey: cacheKey, Panels: []NodeMetricPanel{}})
		return
	}

	panels := metricPanelsFrom(config, "cluster_panels")
	if len(panels) == 0 {
		c.JSON(http.StatusOK, ClusterMetricsResponse{ClusterID: cluster.ID, Source: "prometheus", CacheKey: cacheKey, Panels: []NodeMetricPanel{}})
		return
	}

	now := time.Now()
	response := ClusterMetricsResponse{
		ClusterID:  cluster.ID,
		Source:     "prometheus",
		ObservedAt: &now,
		CacheKey:   cacheKey,
		Panels:     make([]NodeMetricPanel, 0, len(panels)),
	}
	ttl := monitoringConfigCacheTTL(config, 60)

	for _, panel := range panels {
		renderedQuery := renderMetricQuery(panel.Query, cluster.Code, "", "")
		item := queryMetricPanel(c.Request.Context(), dataSource, panel, renderedQuery)
		response.Panels = append(response.Panels, item)
	}

	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, ttl); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache cluster metrics failed"})
		return
	}

	c.JSON(http.StatusOK, response)
}

func GetClusterMonitoring(c *gin.Context) {
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	cacheKey := cache.ClusterMonitoringKey(cluster.ID)
	var cached ClusterMonitoringSummary
	if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster monitoring cache failed"})
		return
	} else if ok {
		cached.CacheKey = cacheKey
		cached.CacheHit = true
		if cached.Source == "" {
			cached.Source = "redis"
		}
		maybeRefreshClusterMonitoringAhead(c.Request.Context(), cluster, cacheKey, false)
		c.JSON(http.StatusOK, cached)
		return
	}

	response, ttl, err := BuildClusterMonitoringSummary(c.Request.Context(), cluster)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	response.CacheKey = cacheKey
	cachedAt := time.Now()
	response.CachedAt = &cachedAt
	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, ttl); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache cluster monitoring failed"})
		return
	}
	maybeRefreshClusterMonitoringAhead(c.Request.Context(), cluster, cacheKey, true)
	c.JSON(http.StatusOK, response)
}

func BuildClusterMonitoringSummary(ctx context.Context, cluster models.Cluster) (ClusterMonitoringSummary, time.Duration, error) {
	var nodes []models.Node
	if err := database.DB.Where("cluster_id = ?", cluster.ID).Order("hostname ASC").Find(&nodes).Error; err != nil {
		return ClusterMonitoringSummary{}, 0, err
	}

	now := time.Now()
	response := ClusterMonitoringSummary{
		ClusterID:        cluster.ID,
		Source:           "database",
		ObservedAt:       &now,
		StatusCounts:     []ClusterStatusCount{},
		OfflineNodes:     []ClusterMonitoringNode{},
		StaleNodes:       []ClusterMonitoringNode{},
		UnknownNodes:     []ClusterMonitoringNode{},
		OldObservedNodes: []ClusterMonitoringNode{},
		MetricAlerts:     []ClusterMetricAlert{},
	}

	_, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil {
		return ClusterMonitoringSummary{}, 0, err
	}
	ttl := monitoringConfigCacheTTL(config, 60)
	_, offlineAfter := freshnessDurations(config)
	observedAfter := offlineAfter
	if !ok {
		observedAfter = 30 * time.Minute
	}

	liveNodes := map[string]observedNodeStatus{}
	if ok {
		response.Source = "prometheus"
		liveNodes = liveClusterNodeStatuses(ctx, cluster, config)
	}

	statusCounts := map[string]int64{"online": 0, "stale": 0, "offline": 0, "unknown": 0, "maintenance": 0}
	for _, node := range nodes {
		effectiveStatus := defaultString(node.Status, "unknown")
		effectiveObservedAt := node.LastObservedAt
		if live, ok := liveNodes[node.Hostname]; ok {
			effectiveStatus = live.Status
			effectiveObservedAt = live.ObservedAt
		}
		statusCounts[effectiveStatus]++
		item := monitoringNode(node, effectiveStatus, effectiveObservedAt, now, observedAfter)
		switch effectiveStatus {
		case "offline":
			response.OfflineNodes = append(response.OfflineNodes, item)
		case "stale":
			response.StaleNodes = append(response.StaleNodes, item)
		case "", "unknown":
			response.UnknownNodes = append(response.UnknownNodes, item)
		}
		if effectiveObservedAt != nil && now.Sub(*effectiveObservedAt) > observedAfter {
			response.OldObservedNodes = append(response.OldObservedNodes, item)
		}
	}

	response.OfflineNodes = limitMonitoringNodes(response.OfflineNodes, 10)
	response.StaleNodes = limitMonitoringNodes(response.StaleNodes, 10)
	response.UnknownNodes = limitMonitoringNodes(response.UnknownNodes, 10)
	response.OldObservedNodes = limitMonitoringNodes(response.OldObservedNodes, 10)
	response.StatusCounts = monitoringStatusCountsFromMap(statusCounts)

	if ok {
		response.MetricAlerts = clusterMetricAlerts(ctx, cluster, config)
	}
	return response, ttl, nil
}

func maybeRefreshClusterMonitoringAhead(ctx context.Context, cluster models.Cluster, cacheKey string, cacheMiss bool) {
	_, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil || !ok {
		return
	}
	refreshSeconds := monitoringConfigAutoRefreshSeconds(config)
	if refreshSeconds <= 0 {
		return
	}

	lead := monitoringRefreshAheadLead(refreshSeconds)
	if !cacheMiss {
		ttl, ok, err := cache.TTL(ctx, cacheKey)
		if err != nil || !ok || ttl > lead {
			return
		}
	}

	lockKey := cache.RefreshAheadLockKey(cacheKey)
	lockTTL := time.Duration(refreshSeconds)*time.Second + 2*time.Minute
	if !cache.TryLock(ctx, lockKey, lockTTL) {
		return
	}

	delay := time.Duration(refreshSeconds)*time.Second - lead
	if delay < 0 {
		delay = 0
	}
	time.AfterFunc(delay, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		defer cache.Delete(ctx, lockKey)

		response, ttl, err := BuildClusterMonitoringSummary(ctx, cluster)
		if err != nil {
			return
		}
		response.CacheKey = cacheKey
		cachedAt := time.Now()
		response.CachedAt = &cachedAt
		_ = cache.SetJSON(ctx, cacheKey, response, ttl)
	})
}

func GetClusterNodeTableMetrics(c *gin.Context) {
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	var nodes []models.Node
	nodeIDs := uniqueUint(parseUintList(c.Query("node_ids")))
	query := database.DB.Where("cluster_id = ?", cluster.ID).Order("hostname ASC")
	if len(nodeIDs) > 0 {
		query = query.Where("id IN ?", nodeIDs)
	}
	if err := query.Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load nodes failed"})
		return
	}
	if len(nodes) == 0 {
		c.JSON(http.StatusOK, NodeTableMetricsResponse{ClusterID: cluster.ID, Source: "database", Columns: []NodeTableMetricColumn{}, Rows: []NodeTableMetricRow{}})
		return
	}

	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node table monitoring data source failed"})
		return
	}
	columns, templateSource := nodeHealthTableColumns(cluster, nodes, config)
	if !ok || len(columns) == 0 {
		c.JSON(http.StatusOK, nodeTableEmptyResponse(cluster.ID, nodes, "none"))
		return
	}

	cacheKey := cache.ClusterNodeTableMetricsKey(cluster.ID, nodeTableMetricsSignature(nodes, columns))
	var cached NodeTableMetricsResponse
	if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node table metrics cache failed"})
		return
	} else if ok {
		cached.CacheKey = cacheKey
		cached.CacheHit = true
		if cached.Source == "" {
			cached.Source = "redis"
		}
		maybeRefreshNodeTableMetricsAhead(c.Request.Context(), cluster, nodes, dataSource, config, columns, templateSource, cacheKey, false)
		c.JSON(http.StatusOK, cached)
		return
	}

	response, ttl := buildNodeTableMetricsResponse(c.Request.Context(), cluster, nodes, dataSource, config, columns, templateSource, cacheKey)
	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, ttl); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache node table metrics failed"})
		return
	}
	maybeRefreshNodeTableMetricsAhead(c.Request.Context(), cluster, nodes, dataSource, config, columns, templateSource, cacheKey, true)

	c.JSON(http.StatusOK, response)
}

func buildNodeTableMetricsResponse(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSource models.DataSource, config models.JSONB, columns []metricPanelConfig, templateSource string, cacheKey string) (NodeTableMetricsResponse, time.Duration) {
	now := time.Now()
	response := NodeTableMetricsResponse{
		ClusterID:  cluster.ID,
		Source:     defaultString(templateSource, "prometheus"),
		ObservedAt: &now,
		CacheKey:   cacheKey,
		Columns:    make([]NodeTableMetricColumn, 0, len(columns)),
		Rows:       nodeTableRows(nodes),
	}
	ttl := monitoringConfigCacheTTL(config, 60)

	rowIndex := make(map[string]int, len(nodes))
	for index, row := range response.Rows {
		rowIndex[row.Hostname] = index
	}
	nodeByHostname := make(map[string]models.Node, len(nodes))
	for _, node := range nodes {
		nodeByHostname[node.Hostname] = node
	}
	instanceLabel := metricLabelName(config, "instance", "instance")
	nodeLabel := metricLabelName(config, "node", "node")

	for _, column := range columns {
		response.Columns = append(response.Columns, NodeTableMetricColumn{
			Key:   column.Key,
			Title: column.Title,
			Unit:  column.Unit,
			Type:  defaultString(column.Type, "stat"),
		})

		renderedQuery := renderMetricQuery(column.Query, cluster.Code, "", "")
		if strings.TrimSpace(renderedQuery) == "" {
			fillTableColumnError(response.Rows, column.Key, "query is empty")
			continue
		}

		queryResult, err := queryPrometheus(ctx, dataSource, renderedQuery)
		if err != nil {
			fillTableColumnError(response.Rows, column.Key, err.Error())
			continue
		}

		for _, result := range queryResult.Data.Result {
			hostname := strings.TrimSpace(result.Metric[nodeLabel])
			if hostname == "" {
				hostname = hostnameFromInstance(result.Metric[instanceLabel])
			}
			if hostname == "" {
				continue
			}
			index, ok := rowIndex[hostname]
			if !ok {
				continue
			}
			value := normalizeMetricValue(column.Unit, prometheusSampleValue(result))
			item := NodeTableMetricValue{
				Value:      &value,
				Status:     "normal",
				ObservedAt: prometheusSampleTimestamp(result),
			}
			response.Rows[index].Values[column.Key] = item
			if column.TTLSeconds > 0 {
				if node, ok := nodeByHostname[hostname]; ok {
					_ = cache.SetJSON(ctx, cache.ClusterNodeTableMetricValueKey(cluster.ID, node.ID, column.Key), item, time.Duration(column.TTLSeconds)*time.Second)
				}
			}
		}

		if column.TTLSeconds > 0 {
			for index, row := range response.Rows {
				if _, ok := row.Values[column.Key]; ok {
					continue
				}
				var cached NodeTableMetricValue
				if ok, err := cache.GetJSON(ctx, cache.ClusterNodeTableMetricValueKey(cluster.ID, row.NodeID, column.Key), &cached); err == nil && ok {
					if cached.Status == "" {
						cached.Status = "normal"
					}
					response.Rows[index].Values[column.Key] = cached
				}
			}
		}
	}

	return response, ttl
}

func maybeRefreshNodeTableMetricsAhead(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSource models.DataSource, config models.JSONB, columns []metricPanelConfig, templateSource string, cacheKey string, cacheMiss bool) {
	refreshSeconds := monitoringConfigAutoRefreshSeconds(config)
	if refreshSeconds <= 0 {
		return
	}

	lead := monitoringRefreshAheadLead(refreshSeconds)
	if !cacheMiss {
		ttl, ok, err := cache.TTL(ctx, cacheKey)
		if err != nil || !ok || ttl > lead {
			return
		}
	}

	lockKey := cache.RefreshAheadLockKey(cacheKey)
	lockTTL := time.Duration(refreshSeconds)*time.Second + 2*time.Minute
	if !cache.TryLock(ctx, lockKey, lockTTL) {
		return
	}

	delay := time.Duration(refreshSeconds)*time.Second - lead
	if delay < 0 {
		delay = 0
	}
	time.AfterFunc(delay, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		defer cache.Delete(ctx, lockKey)

		response, ttl := buildNodeTableMetricsResponse(ctx, cluster, nodes, dataSource, config, columns, templateSource, cacheKey)
		cachedAt := time.Now()
		response.ObservedAt = &cachedAt
		_ = cache.SetJSON(ctx, cacheKey, response, ttl)
	})
}

func ListClusterNodes(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.Node{}).Preload("Cluster").Where("cluster_id = ?", c.Param("id"))

	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if role := strings.TrimSpace(c.Query("role")); role != "" {
		query = query.Where("role = ?", role)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("hostname ILIKE ? OR management_ip ILIKE ? OR service_ip ILIKE ?", like, like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count cluster nodes failed"})
		return
	}

	var nodes []models.Node
	if err := query.Order(nodeOrder(c, false)).Limit(pageSize).Offset((page - 1) * pageSize).Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list cluster nodes failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": nodes, "total": total, "page": page, "page_size": pageSize})
}

func CreateCluster(c *gin.Context) {
	var req ClusterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	cluster := clusterFromRequest(req)
	if err := database.DB.Create(&cluster).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create cluster failed"})
		return
	}

	c.JSON(http.StatusCreated, cluster)
}

func UpdateCluster(c *gin.Context) {
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	var req ClusterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	updated := clusterFromRequest(req)
	updated.ID = cluster.ID
	updated.CreatedAt = cluster.CreatedAt
	if err := database.DB.Save(&updated).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update cluster failed"})
		return
	}

	c.JSON(http.StatusOK, updated)
}

func DeleteCluster(c *gin.Context) {
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	var nodeCount int64
	if err := database.DB.Model(&models.Node{}).Where("cluster_id = ?", cluster.ID).Count(&nodeCount).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count cluster nodes failed"})
		return
	}
	if nodeCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster has nodes"})
		return
	}

	if err := database.DB.Delete(&cluster).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete cluster failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func ListNodes(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.Node{}).Preload("Cluster").Joins("LEFT JOIN clusters ON clusters.id = nodes.cluster_id")

	if clusterID := strings.TrimSpace(c.Query("cluster_id")); clusterID != "" {
		query = query.Where("cluster_id = ?", clusterID)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if role := strings.TrimSpace(c.Query("role")); role != "" {
		query = query.Where("role = ?", role)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("hostname ILIKE ? OR management_ip ILIKE ? OR service_ip ILIKE ?", like, like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count nodes failed"})
		return
	}

	var nodes []models.Node
	if err := query.Order(nodeOrder(c, true)).Limit(pageSize).Offset((page - 1) * pageSize).Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list nodes failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": nodes, "total": total, "page": page, "page_size": pageSize})
}

func GetNode(c *gin.Context) {
	var node models.Node
	if err := database.DB.Preload("Cluster").Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}

	c.JSON(http.StatusOK, node)
}

func GetNodeStatus(c *gin.Context) {
	var node models.Node
	if err := database.DB.Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}

	var snapshot NodeStatusSnapshot
	if ok, err := cache.GetJSON(c.Request.Context(), cache.NodeStatusKey(node.ID), &snapshot); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node status cache failed"})
		return
	} else if ok {
		if snapshot.Source == "" {
			snapshot.Source = "redis"
		}
		c.JSON(http.StatusOK, snapshot)
		return
	}

	c.JSON(http.StatusOK, NodeStatusSnapshot{
		NodeID:     node.ID,
		ClusterID:  node.ClusterID,
		Hostname:   node.Hostname,
		Status:     defaultString(node.Status, "unknown"),
		Source:     "database",
		ObservedAt: node.LastObservedAt,
		Metrics:    models.JSONB{},
	})
}

func GetNodeMetrics(c *gin.Context) {
	var node models.Node
	if err := database.DB.Preload("Cluster").Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}

	cacheKey := cache.NodeMetricsKey(node.ID)
	var cached NodeMetricsResponse
	if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node metrics cache failed"})
		return
	} else if ok {
		if cached.Source == "" {
			cached.Source = "redis"
		}
		cached.CacheKey = cacheKey
		cached.CacheHit = true
		normalizeMetricResponsePanels(cached.Panels)
		c.JSON(http.StatusOK, cached)
		return
	}

	dataSource, config, ok, err := nodeMonitoringDataSource(node)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node monitoring data source failed"})
		return
	}
	if !ok {
		c.JSON(http.StatusOK, NodeMetricsResponse{NodeID: node.ID, Source: "none", CacheKey: cacheKey, Panels: []NodeMetricPanel{}})
		return
	}

	panels := nodeMetricPanelsFromBindings(node)
	if len(panels) == 0 {
		panels = metricPanels(config)
	}
	if len(panels) == 0 {
		c.JSON(http.StatusOK, NodeMetricsResponse{NodeID: node.ID, Source: "prometheus", CacheKey: cacheKey, Panels: []NodeMetricPanel{}})
		return
	}

	now := time.Now()
	instance := firstNodeInstance(node)
	response := NodeMetricsResponse{
		NodeID:     node.ID,
		Source:     "prometheus",
		ObservedAt: &now,
		CacheKey:   cacheKey,
		Panels:     make([]NodeMetricPanel, 0, len(panels)),
	}
	ttl := monitoringConfigCacheTTL(config, 60)

	for _, panel := range panels {
		renderedQuery := renderMetricQuery(panel.Query, node.Cluster.Code, node.Hostname, instance)
		item := queryMetricPanel(c.Request.Context(), dataSource, panel, renderedQuery)
		response.Panels = append(response.Panels, item)
	}

	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, ttl); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache node metrics failed"})
		return
	}

	c.JSON(http.StatusOK, response)
}

func CreateNode(c *gin.Context) {
	var req NodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if !clusterExists(req.ClusterID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster not found"})
		return
	}

	node := nodeFromRequest(req)
	if err := database.DB.Create(&node).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create node failed"})
		return
	}

	c.JSON(http.StatusCreated, node)
}

func UpdateNode(c *gin.Context) {
	var node models.Node
	if err := database.DB.Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}

	var req NodeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if !clusterExists(req.ClusterID) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster not found"})
		return
	}

	updated := nodeFromRequest(req)
	updated.ID = node.ID
	updated.CreatedAt = node.CreatedAt
	if err := database.DB.Save(&updated).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update node failed"})
		return
	}

	c.JSON(http.StatusOK, updated)
}

func DeleteNode(c *gin.Context) {
	var node models.Node
	if err := database.DB.Where("id = ?", c.Param("id")).First(&node).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
		return
	}

	if err := database.DB.Delete(&node).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete node failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func ExportNodes(c *gin.Context) {
	query := database.DB.Model(&models.Node{}).Preload("Cluster").Joins("LEFT JOIN clusters ON clusters.id = nodes.cluster_id")
	if clusterID := strings.TrimSpace(c.Query("cluster_id")); clusterID != "" {
		query = query.Where("cluster_id = ?", clusterID)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("nodes.status = ?", status)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("hostname ILIKE ? OR management_ip ILIKE ? OR service_ip ILIKE ?", like, like, like)
	}

	var nodes []models.Node
	if err := query.Order(nodeOrder(c, true)).Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "export nodes failed"})
		return
	}

	c.Header("Content-Disposition", `attachment; filename="nodes.csv"`)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	writer := csv.NewWriter(c.Writer)
	_ = writer.Write([]string{"cluster_code", "hostname", "management_ip", "service_ip", "role", "status", "cpu_core_count", "memory_gb", "gpu_count", "os", "kernel", "arch", "description"})
	for _, node := range nodes {
		_ = writer.Write([]string{
			node.Cluster.Code,
			node.Hostname,
			node.ManagementIP,
			node.ServiceIP,
			node.Role,
			node.Status,
			strconv.Itoa(node.CPUCoreCount),
			strconv.Itoa(node.MemoryGB),
			strconv.Itoa(node.GPUCount),
			node.OS,
			node.Kernel,
			node.Arch,
			node.Description,
		})
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		c.Status(http.StatusInternalServerError)
	}
}

func ImportNodes(c *gin.Context) {
	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "file is required"})
		return
	}
	handle, err := file.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "open file failed"})
		return
	}
	defer handle.Close()

	reader := csv.NewReader(handle)
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid csv"})
		return
	}
	report := importNodeRows(rows)
	c.JSON(http.StatusOK, report)
}

func clusterFromRequest(req ClusterRequest) models.Cluster {
	return models.Cluster{
		Name:           strings.TrimSpace(req.Name),
		Code:           strings.TrimSpace(req.Code),
		Type:           defaultString(req.Type, "hpc"),
		Environment:    defaultString(req.Environment, "prod"),
		Status:         defaultString(req.Status, "active"),
		Endpoint:       strings.TrimSpace(req.Endpoint),
		DataSourceType: strings.TrimSpace(req.DataSourceType),
		Description:    strings.TrimSpace(req.Description),
		Labels:         ensureJSONB(req.Labels),
		Metadata:       ensureJSONB(req.Metadata),
	}
}

func nodeFromRequest(req NodeRequest) models.Node {
	return models.Node{
		ClusterID:    req.ClusterID,
		Hostname:     strings.TrimSpace(req.Hostname),
		ManagementIP: strings.TrimSpace(req.ManagementIP),
		ServiceIP:    strings.TrimSpace(req.ServiceIP),
		Role:         strings.TrimSpace(req.Role),
		Status:       defaultString(req.Status, "unknown"),
		CPUCoreCount: req.CPUCoreCount,
		MemoryGB:     req.MemoryGB,
		GPUCount:     req.GPUCount,
		OS:           strings.TrimSpace(req.OS),
		Kernel:       strings.TrimSpace(req.Kernel),
		Arch:         strings.TrimSpace(req.Arch),
		Description:  strings.TrimSpace(req.Description),
		Labels:       ensureJSONB(req.Labels),
		Metadata:     ensureJSONB(req.Metadata),
	}
}

func importNodeRows(rows [][]string) NodeImportReport {
	report := NodeImportReport{Errors: []string{}}
	if len(rows) == 0 {
		return report
	}

	header := map[string]int{}
	for index, name := range rows[0] {
		header[strings.TrimSpace(name)] = index
	}
	required := []string{"cluster_code", "hostname"}
	for _, name := range required {
		if _, ok := header[name]; !ok {
			report.Errors = append(report.Errors, fmt.Sprintf("missing column %s", name))
			return report
		}
	}

	for rowIndex, row := range rows[1:] {
		line := rowIndex + 2
		clusterCode := csvValue(row, header, "cluster_code")
		hostname := csvValue(row, header, "hostname")
		if clusterCode == "" || hostname == "" {
			report.Skipped++
			report.Errors = append(report.Errors, fmt.Sprintf("line %d: cluster_code and hostname are required", line))
			continue
		}

		var cluster models.Cluster
		if err := database.DB.Where("code = ?", clusterCode).First(&cluster).Error; err != nil {
			report.Skipped++
			report.Errors = append(report.Errors, fmt.Sprintf("line %d: cluster %s not found", line, clusterCode))
			continue
		}

		var node models.Node
		err := database.DB.Where("cluster_id = ? AND hostname = ?", cluster.ID, hostname).First(&node).Error
		isCreate := errors.Is(err, gorm.ErrRecordNotFound)
		if err != nil && !isCreate {
			report.Skipped++
			report.Errors = append(report.Errors, fmt.Sprintf("line %d: load node failed", line))
			continue
		}

		node.ClusterID = cluster.ID
		node.Hostname = hostname
		node.ManagementIP = csvValue(row, header, "management_ip")
		node.ServiceIP = csvValue(row, header, "service_ip")
		node.Role = csvValue(row, header, "role")
		node.Status = defaultString(csvValue(row, header, "status"), "unknown")
		node.CPUCoreCount = csvInt(row, header, "cpu_core_count")
		node.MemoryGB = csvInt(row, header, "memory_gb")
		node.GPUCount = csvInt(row, header, "gpu_count")
		node.OS = csvValue(row, header, "os")
		node.Kernel = csvValue(row, header, "kernel")
		node.Arch = csvValue(row, header, "arch")
		node.Description = csvValue(row, header, "description")
		node.Labels = ensureJSONB(node.Labels)
		node.Metadata = ensureJSONB(node.Metadata)

		if err := database.DB.Save(&node).Error; err != nil {
			report.Skipped++
			report.Errors = append(report.Errors, fmt.Sprintf("line %d: save node failed", line))
			continue
		}
		if isCreate {
			report.Created++
		} else {
			report.Updated++
		}
	}

	return report
}

func csvValue(row []string, header map[string]int, name string) string {
	index, ok := header[name]
	if !ok || index >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[index])
}

func csvInt(row []string, header map[string]int, name string) int {
	value := csvValue(row, header, name)
	if value == "" {
		return 0
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return parsed
}

func clusterExists(id uint) bool {
	var count int64
	err := database.DB.Model(&models.Cluster{}).Where("id = ?", id).Count(&count).Error
	return err == nil && count > 0
}

func nodeExists(id uint) bool {
	var count int64
	err := database.DB.Model(&models.Node{}).Where("id = ?", id).Count(&count).Error
	return err == nil && count > 0
}

func dataSourceExists(id uint) bool {
	var count int64
	err := database.DB.Model(&models.DataSource{}).Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, id).Count(&count).Error
	return err == nil && count > 0
}

func clusterMonitoringDataSource(cluster models.Cluster) (models.DataSource, models.JSONB, bool, error) {
	if err := syncDataSourceConfigProjection(); err != nil {
		return models.DataSource{}, nil, false, err
	}
	var dataSource models.DataSource
	err := database.DB.Joins("JOIN data_source_clusters ON data_source_clusters.data_source_id = data_sources.id").
		Where("data_sources.definition_source = ? AND data_sources.type = ? AND data_source_clusters.cluster_id = ?", dataSourceDefinitionSource, "prometheus", cluster.ID).
		Order("data_sources.id ASC").
		First(&dataSource).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.DataSource{}, nil, false, nil
		}
		return models.DataSource{}, nil, false, err
	}

	return dataSource, ensureJSONB(dataSource.Config), true, nil
}

func nodeMonitoringDataSource(node models.Node) (models.DataSource, models.JSONB, bool, error) {
	if err := syncDataSourceConfigProjection(); err != nil {
		return models.DataSource{}, nil, false, err
	}
	var dataSource models.DataSource
	err := database.DB.Joins("JOIN data_source_clusters ON data_source_clusters.data_source_id = data_sources.id").
		Where("data_sources.definition_source = ? AND data_sources.type = ? AND data_source_clusters.cluster_id = ?", dataSourceDefinitionSource, "prometheus", node.ClusterID).
		Order("data_sources.id ASC").
		First(&dataSource).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.DataSource{}, nil, false, nil
		}
		return models.DataSource{}, nil, false, err
	}

	return dataSource, ensureJSONB(dataSource.Config), true, nil
}

func metricPanels(config models.JSONB) []metricPanelConfig {
	if panels := metricPanelsFrom(config, "node_panels"); len(panels) > 0 {
		return panels
	}
	return metricPanelsFrom(config, "panels")
}

func nodeMetricPanelsFromBindings(node models.Node) []metricPanelConfig {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		return []metricPanelConfig{}
	}
	if node.Cluster.ID == 0 {
		var cluster models.Cluster
		if err := database.DB.Where("id = ?", node.ClusterID).First(&cluster).Error; err == nil {
			node.Cluster = cluster
		}
	}
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Preload("Template").
		Where("metric_template_bindings.enabled = ?", true).
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_template_bindings.definition_source = ? AND metric_templates.definition_source = ? AND metric_templates.enabled = ? AND metric_templates.type = ?", metricTemplateBindingDefinitionSource, metricTemplateDefinitionSource, true, "node_panel").
		Order("metric_template_bindings.priority ASC, metric_template_bindings.id ASC").
		Find(&bindings).Error; err != nil {
		return []metricPanelConfig{}
	}

	panels := []metricPanelConfig{}
	seen := map[string]struct{}{}
	for _, binding := range bindings {
		if !metricTemplateBindingMatches(binding, node.Cluster, []models.Node{node}) {
			continue
		}
		for _, panel := range metricPanelsFromBlocks(binding.Template.Config) {
			if panel.Key == "" {
				continue
			}
			if _, ok := seen[panel.Key]; ok {
				continue
			}
			seen[panel.Key] = struct{}{}
			panels = append(panels, panel)
		}
	}
	return panels
}

func metricPanelsFrom(config models.JSONB, key string) []metricPanelConfig {
	raw, ok := config[key]
	if !ok || raw == nil {
		if key == "panels" || key == "node_panels" || key == "trends" {
			return metricPanelsFromBlocks(config)
		}
		return []metricPanelConfig{}
	}

	var values []any
	switch typed := raw.(type) {
	case []any:
		values = typed
	default:
		return []metricPanelConfig{}
	}

	panels := make([]metricPanelConfig, 0, len(values))
	for index, value := range values {
		panelMap, ok := jsonMap(value)
		if !ok {
			continue
		}
		panelMap = resolveMetricPanelVariable(panelMap)
		query, _ := panelMap["query"].(string)
		if strings.TrimSpace(query) == "" {
			continue
		}
		key, _ := panelMap["key"].(string)
		if strings.TrimSpace(key) == "" {
			key = fmt.Sprintf("panel_%d", index+1)
		}
		title, _ := panelMap["title"].(string)
		if strings.TrimSpace(title) == "" {
			title = key
		}
		panelType, _ := panelMap["type"].(string)
		unit, _ := panelMap["unit"].(string)
		panels = append(panels, metricPanelConfig{
			Key:         strings.TrimSpace(key),
			Title:       strings.TrimSpace(title),
			Type:        normalizeMetricPanelType(panelType, key, title, query, unit),
			Unit:        strings.TrimSpace(unit),
			Query:       strings.TrimSpace(query),
			TTLSeconds:  configInt(models.JSONB(panelMap), "ttl_seconds", 0),
			VariableKey: strings.TrimSpace(fmt.Sprint(panelMap["variable_key"])),
		})
	}

	return panels
}

func resolveMetricPanelVariable(panelMap map[string]any) map[string]any {
	rawVariableKey, exists := panelMap["variable_key"]
	if !exists || rawVariableKey == nil {
		return panelMap
	}
	variableKey := strings.TrimSpace(fmt.Sprint(rawVariableKey))
	if variableKey == "" {
		return panelMap
	}
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return panelMap
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND key = ?", platformVariableDefinitionSource, variableKey).First(&variable).Error; err != nil {
		return panelMap
	}
	next := map[string]any{}
	for key, value := range panelMap {
		next[key] = value
	}
	if blockKey := configString(variable.Config, "block_key", ""); blockKey != "" {
		next["key"] = blockKey
	} else if field := configString(variable.Config, "field", ""); field != "" {
		next["key"] = field
	} else if strings.TrimSpace(fmt.Sprint(next["key"])) == "" {
		next["key"] = variable.Key
	}
	if variable.Name != "" {
		next["title"] = variable.Name
	}
	if variable.Unit != "" {
		next["unit"] = variable.Unit
	}
	if query := configString(variable.Config, "query", ""); query != "" {
		next["query"] = configString(variable.Config, "query", "")
	}
	if nodeQuery := configString(variable.Config, "node_query", ""); nodeQuery != "" {
		next["node_query"] = configString(variable.Config, "node_query", "")
	}
	if columnType := configString(variable.Config, "column_type", ""); columnType != "" {
		next["type"] = configString(variable.Config, "column_type", "")
	}
	if ttl := configInt(variable.Config, "ttl_seconds", 0); ttl > 0 {
		next["ttl_seconds"] = configInt(variable.Config, "ttl_seconds", 0)
	}
	return next
}

func metricPanelsFromBlocks(config models.JSONB) []metricPanelConfig {
	raw, ok := config["blocks"]
	if !ok || raw == nil {
		return []metricPanelConfig{}
	}
	values, ok := raw.([]any)
	if !ok {
		return []metricPanelConfig{}
	}
	panels := make([]metricPanelConfig, 0, len(values))
	for index, value := range values {
		blockMap, ok := jsonMap(value)
		if !ok {
			continue
		}
		blockMap = resolveMetricPanelVariable(blockMap)
		query, _ := blockMap["query"].(string)
		if strings.TrimSpace(query) == "" {
			continue
		}
		displayType := strings.TrimSpace(fmt.Sprint(blockMap["display_type"]))
		blockType := strings.TrimSpace(fmt.Sprint(blockMap["type"]))
		if displayType == "" {
			displayType = blockType
		}
		if displayType == "table" || displayType == "top_list" || displayType == "stat_grid" {
			continue
		}
		key, _ := blockMap["key"].(string)
		if strings.TrimSpace(key) == "" {
			key = fmt.Sprintf("block_%d", index+1)
		}
		title, _ := blockMap["title"].(string)
		if strings.TrimSpace(title) == "" {
			title = key
		}
		unit, _ := blockMap["unit"].(string)
		panelType := blockType
		if panelType == "" {
			panelType = displayType
		}
		if panelType == "line_chart" {
			panelType = "line"
		}
		panels = append(panels, metricPanelConfig{
			Key:        strings.TrimSpace(key),
			Title:      strings.TrimSpace(title),
			Type:       normalizeMetricPanelType(panelType, key, title, query, unit),
			Unit:       strings.TrimSpace(unit),
			Query:      strings.TrimSpace(query),
			TTLSeconds: configInt(models.JSONB(blockMap), "ttl_seconds", 0),
		})
	}
	return panels
}

func jsonMap(value any) (map[string]any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		return typed, true
	case models.JSONB:
		return map[string]any(typed), true
	default:
		return nil, false
	}
}

func nodeHealthTableColumns(cluster models.Cluster, nodes []models.Node, fallbackConfig models.JSONB) ([]metricPanelConfig, string) {
	templateColumns := nodeHealthColumnsFromBindings(cluster, nodes)
	if len(templateColumns) > 0 {
		return templateColumns, "metric_template"
	}
	return []metricPanelConfig{}, "metric_template"
}

func nodeHealthColumnsFromBindings(cluster models.Cluster, nodes []models.Node) []metricPanelConfig {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		return []metricPanelConfig{}
	}
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Preload("Template").
		Where("metric_template_bindings.enabled = ?", true).
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_template_bindings.definition_source = ? AND metric_templates.definition_source = ? AND metric_templates.enabled = ? AND metric_templates.type = ?", metricTemplateBindingDefinitionSource, metricTemplateDefinitionSource, true, "node_health_table").
		Order("metric_template_bindings.priority ASC, metric_template_bindings.id ASC").
		Find(&bindings).Error; err != nil {
		return []metricPanelConfig{}
	}

	columns := []metricPanelConfig{}
	seen := map[string]struct{}{}
	for _, binding := range bindings {
		if !metricTemplateBindingMatches(binding, cluster, nodes) {
			continue
		}
		for _, column := range metricPanelsFrom(binding.Template.Config, "columns") {
			if column.Key == "" {
				continue
			}
			if _, ok := seen[column.Key]; ok {
				continue
			}
			seen[column.Key] = struct{}{}
			columns = append(columns, column)
		}
		for _, column := range metricPanelsFrom(binding.Template.Config, "node_table_columns") {
			if column.Key == "" {
				continue
			}
			if _, ok := seen[column.Key]; ok {
				continue
			}
			seen[column.Key] = struct{}{}
			columns = append(columns, column)
		}
	}
	return columns
}

func metricTemplateBindingMatches(binding models.MetricTemplateBinding, cluster models.Cluster, nodes []models.Node) bool {
	switch binding.TargetType {
	case "global":
		return true
	case "cluster":
		return binding.ClusterID != nil && *binding.ClusterID == cluster.ID
	case "node":
		if binding.NodeID == nil {
			return false
		}
		for _, node := range nodes {
			if node.ID == *binding.NodeID {
				return true
			}
		}
		return false
	case "role":
		role := strings.TrimSpace(binding.Role)
		if role == "" {
			return false
		}
		for _, node := range nodes {
			if node.Role == role {
				return true
			}
		}
		return false
	case "label":
		return metricTemplateSelectorMatches(binding.Selector, cluster, nodes)
	default:
		return false
	}
}

func metricTemplateSelectorMatches(selector models.JSONB, cluster models.Cluster, nodes []models.Node) bool {
	if len(selector) == 0 {
		return false
	}
	if id, ok := selectorString(selector, "cluster"); ok && id != "" && id != cluster.Code && id != cluster.Name {
		return false
	}
	for _, node := range nodes {
		nodeSelector := models.JSONB{}
		for key, value := range selector {
			if key != "cluster" {
				nodeSelector[key] = value
			}
		}
		if selectorMatchesNode(nodeSelector, node) {
			return true
		}
	}
	return false
}

func selectorString(selector models.JSONB, key string) (string, bool) {
	value, ok := selector[key]
	if !ok {
		return "", false
	}
	return strings.TrimSpace(fmt.Sprint(value)), true
}

func normalizeMetricPanelType(panelType string, key string, title string, query string, unit string) string {
	panelType = strings.TrimSpace(panelType)
	if panelType != "" && panelType != "stat" {
		return panelType
	}

	key = strings.ToLower(strings.TrimSpace(key))
	title = strings.TrimSpace(title)
	query = strings.TrimSpace(query)
	unit = strings.TrimSpace(unit)
	if unit == "" && (key == "node_up" || key == "up" || title == "在线" || title == "状态" || query == "up" || strings.HasPrefix(query, "up{")) {
		return "status"
	}
	return defaultString(panelType, "stat")
}

func queryMetricPanel(ctx context.Context, dataSource models.DataSource, panel metricPanelConfig, renderedQuery string) NodeMetricPanel {
	item := NodeMetricPanel{
		Key:    panel.Key,
		Title:  panel.Title,
		Type:   defaultString(panel.Type, "stat"),
		Unit:   panel.Unit,
		Status: "normal",
	}
	if strings.TrimSpace(renderedQuery) == "" {
		item.Status = "error"
		item.Message = "query is empty"
		return item
	}

	queryResult, err := queryPrometheus(ctx, dataSource, renderedQuery)
	if err != nil {
		item.Status = "error"
		item.Message = err.Error()
		return item
	}
	if len(queryResult.Data.Result) == 0 {
		item.Status = "no_data"
		item.Message = "no data"
		return item
	}

	value := normalizeMetricValue(panel.Unit, prometheusSampleValue(queryResult.Data.Result[0]))
	item.Value = &value
	item.ObservedAt = prometheusSampleTimestamp(queryResult.Data.Result[0])
	return item
}

func normalizeMetricValue(unit string, value float64) float64 {
	if strings.TrimSpace(unit) == "%" && value < 0 {
		return 0
	}
	return value
}

func normalizeMetricResponsePanels(panels []NodeMetricPanel) {
	for index := range panels {
		panels[index].Type = normalizeMetricPanelType(panels[index].Type, panels[index].Key, panels[index].Title, "", panels[index].Unit)
	}
}

func firstNodeInstance(node models.Node) string {
	raw, ok := node.Metadata["instances"]
	if !ok {
		return node.Hostname
	}
	candidates := make([]string, 0)
	switch values := raw.(type) {
	case []any:
		for _, value := range values {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				candidates = append(candidates, strings.TrimSpace(text))
			}
		}
	case []string:
		for _, value := range values {
			if strings.TrimSpace(value) != "" {
				candidates = append(candidates, strings.TrimSpace(value))
			}
		}
	}
	for _, candidate := range candidates {
		if strings.HasSuffix(candidate, ":9100") {
			return candidate
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return node.Hostname
}

var metricVariablePattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)

func renderMetricQuery(query string, clusterCode string, hostname string, instance string) string {
	return renderMetricQueryWithVariables(query, map[string]string{
		"cluster":  clusterCode,
		"hostname": hostname,
		"node":     hostname,
		"instance": instance,
	})
}

func renderMetricQueryWithVariables(query string, variables map[string]string) string {
	return metricVariablePattern.ReplaceAllStringFunc(query, func(match string) string {
		name := strings.TrimPrefix(match, "$")
		name = strings.TrimPrefix(strings.TrimSuffix(name, "}"), "{")
		if value, ok := variables[name]; ok {
			return value
		}
		return match
	})
}

func nodeTableEmptyResponse(clusterID uint, nodes []models.Node, source string) NodeTableMetricsResponse {
	return NodeTableMetricsResponse{
		ClusterID: clusterID,
		Source:    source,
		Columns:   []NodeTableMetricColumn{},
		Rows:      nodeTableRows(nodes),
	}
}

func nodeTableRows(nodes []models.Node) []NodeTableMetricRow {
	rows := make([]NodeTableMetricRow, 0, len(nodes))
	for _, node := range nodes {
		rows = append(rows, NodeTableMetricRow{
			NodeID:   node.ID,
			Hostname: node.Hostname,
			Values:   map[string]NodeTableMetricValue{},
		})
	}
	return rows
}

func fillTableColumnError(rows []NodeTableMetricRow, key string, message string) {
	for index := range rows {
		rows[index].Values[key] = NodeTableMetricValue{
			Status:  "error",
			Message: message,
		}
	}
}

func nodeTableMetricsSignature(nodes []models.Node, columns []metricPanelConfig) string {
	parts := make([]string, 0, len(nodes)+len(columns))
	for _, node := range nodes {
		parts = append(parts, fmt.Sprintf("node:%d:%s", node.ID, node.Hostname))
	}
	for _, column := range columns {
		parts = append(parts, fmt.Sprintf("column:%s:%s:%s:%s:%s:%d", column.Key, column.Title, column.Type, column.Unit, column.Query, column.TTLSeconds))
	}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "|")))
	return fmt.Sprintf("%x", sum)
}

func monitoringStatusCounts(nodes []models.Node) []ClusterStatusCount {
	counts := map[string]int64{"online": 0, "stale": 0, "offline": 0, "unknown": 0, "maintenance": 0}
	for _, node := range nodes {
		status := defaultString(node.Status, "unknown")
		if _, ok := counts[status]; !ok {
			counts[status] = 0
		}
		counts[status]++
	}
	return monitoringStatusCountsFromMap(counts)
}

func monitoringStatusCountsFromMap(counts map[string]int64) []ClusterStatusCount {
	statuses := []string{"online", "stale", "offline", "unknown", "maintenance"}
	result := make([]ClusterStatusCount, 0, len(statuses))
	for _, status := range statuses {
		result = append(result, ClusterStatusCount{Status: status, Count: counts[status]})
	}
	return result
}

func monitoringNode(node models.Node, status string, observedAt *time.Time, now time.Time, observedAfter time.Duration) ClusterMonitoringNode {
	message := ""
	if observedAt == nil {
		message = "无观测时间"
	} else {
		age := now.Sub(*observedAt)
		if age > observedAfter {
			message = fmt.Sprintf("超过 %.0f 分钟未观测", age.Minutes())
		}
	}
	return ClusterMonitoringNode{
		ID:             node.ID,
		Hostname:       node.Hostname,
		ManagementIP:   node.ManagementIP,
		Role:           node.Role,
		Status:         defaultString(status, "unknown"),
		LastObservedAt: observedAt,
		Message:        message,
	}
}

func liveClusterNodeStatuses(ctx context.Context, cluster models.Cluster, config models.JSONB) map[string]observedNodeStatus {
	dataSource, _, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil || !ok {
		return map[string]observedNodeStatus{}
	}

	query := prometheusClusterQuery(config, cluster.Code)
	if strings.TrimSpace(query) == "" {
		return map[string]observedNodeStatus{}
	}

	result, err := queryPrometheus(ctx, dataSource, query)
	if err != nil {
		return map[string]observedNodeStatus{}
	}

	now := time.Now()
	staleAfter, offlineAfter := freshnessDurations(config)
	instanceLabel := metricLabelName(config, "instance", "instance")
	values := map[string]observedNodeStatus{}
	for _, item := range result.Data.Result {
		hostname := hostnameFromInstance(item.Metric[instanceLabel])
		if hostname == "" {
			hostname = strings.TrimSpace(item.Metric["hostname"])
		}
		if hostname == "" {
			continue
		}

		status := observedTargetStatus(prometheusSampleValue(item), prometheusSampleTimestamp(item), now, staleAfter, offlineAfter)
		observedAt := prometheusSampleTimestamp(item)
		current, exists := values[hostname]
		if !exists || statusRank(status) > statusRank(current.Status) {
			values[hostname] = observedNodeStatus{Status: status, ObservedAt: observedAt}
			continue
		}
		if exists && current.ObservedAt == nil && observedAt != nil {
			current.ObservedAt = observedAt
			values[hostname] = current
		}
	}
	return values
}

func limitMonitoringNodes(nodes []ClusterMonitoringNode, limit int) []ClusterMonitoringNode {
	if len(nodes) <= limit {
		return nodes
	}
	return nodes[:limit]
}

func clusterMetricAlerts(ctx context.Context, cluster models.Cluster, config models.JSONB) []ClusterMetricAlert {
	dataSource, _, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil || !ok {
		return []ClusterMetricAlert{}
	}
	rules := monitoringRulesForCluster(cluster, config)
	if len(rules) == 0 {
		return []ClusterMetricAlert{}
	}

	instanceLabel := metricLabelName(config, "instance", "instance")
	alerts := make([]ClusterMetricAlert, 0)
	for _, rule := range rules {
		query := renderMetricQuery(rule.Query, cluster.Code, "", "")
		if strings.TrimSpace(query) == "" {
			continue
		}
		queryResult, err := queryPrometheus(ctx, dataSource, query)
		if err != nil {
			alerts = append(alerts, ClusterMetricAlert{
				Key:      rule.Key,
				Title:    rule.Title,
				Severity: defaultString(rule.Severity, "warning"),
				Message:  err.Error(),
			})
			continue
		}
		matches := make([]ClusterMetricAlert, 0)
		for _, result := range queryResult.Data.Result {
			value := normalizeMetricValue(rule.Unit, prometheusSampleValue(result))
			if !monitoringRuleMatched(value, rule.Operator, rule.Threshold) {
				continue
			}
			hostname := hostnameFromInstance(result.Metric[instanceLabel])
			if hostname == "" {
				hostname = result.Metric["hostname"]
			}
			if len(rule.Hostnames) > 0 {
				if _, ok := rule.Hostnames[hostname]; !ok {
					continue
				}
			}
			valueCopy := value
			matches = append(matches, ClusterMetricAlert{
				Key:        rule.Key,
				Title:      rule.Title,
				Hostname:   hostname,
				Value:      &valueCopy,
				Unit:       rule.Unit,
				Severity:   defaultString(rule.Severity, "warning"),
				ObservedAt: prometheusSampleTimestamp(result),
			})
		}
		sortMetricAlerts(matches, rule.Operator)
		limit := rule.Limit
		if limit <= 0 {
			limit = 10
		}
		if len(matches) > limit {
			matches = matches[:limit]
		}
		alerts = append(alerts, matches...)
	}
	return alerts
}

func monitoringRulesFrom(config models.JSONB) []monitoringRuleConfig {
	raw, ok := config["monitoring_rules"]
	if !ok || raw == nil {
		return []monitoringRuleConfig{}
	}
	values, ok := raw.([]any)
	if !ok {
		return []monitoringRuleConfig{}
	}
	rules := make([]monitoringRuleConfig, 0, len(values))
	for index, value := range values {
		item, ok := value.(map[string]any)
		if !ok {
			continue
		}
		query, _ := item["query"].(string)
		if strings.TrimSpace(query) == "" {
			continue
		}
		key, _ := item["key"].(string)
		if strings.TrimSpace(key) == "" {
			key = fmt.Sprintf("rule_%d", index+1)
		}
		title, _ := item["title"].(string)
		if strings.TrimSpace(title) == "" {
			title = key
		}
		operator, _ := item["operator"].(string)
		unit, _ := item["unit"].(string)
		severity, _ := item["severity"].(string)
		rules = append(rules, monitoringRuleConfig{
			Key:       strings.TrimSpace(key),
			Title:     strings.TrimSpace(title),
			Query:     strings.TrimSpace(query),
			Unit:      strings.TrimSpace(unit),
			Operator:  defaultString(operator, ">"),
			Threshold: configFloat(models.JSONB(item), "threshold", 0),
			Severity:  defaultString(severity, "warning"),
			Limit:     configInt(models.JSONB(item), "limit", 10),
		})
	}
	return rules
}

func monitoringRulesForCluster(cluster models.Cluster, config models.JSONB) []monitoringRuleConfig {
	rules := monitoringRulesFrom(config)

	var dbRules []models.AlertRule
	if err := syncAlertRuleConfigProjection(); err != nil {
		return rules
	}
	if err := database.DB.Where("definition_source = ? AND enabled = ? AND rule_type = ? AND data_source_id IN (?)", alertRuleDefinitionSource, true, "promql", clusterAlertDataSourceIDs(cluster.ID)).
		Order("priority ASC, id ASC").
		Find(&dbRules).Error; err != nil {
		return rules
	}

	var nodes []models.Node
	_ = database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error

	for _, item := range dbRules {
		rule, ok := alertRuleForCluster(item, cluster, nodes)
		if ok {
			rules = append(rules, rule)
		}
	}
	return rules
}

func clusterAlertDataSourceIDs(clusterID uint) []uint {
	if err := syncDataSourceConfigProjection(); err != nil {
		return []uint{}
	}
	var ids []uint
	_ = database.DB.Table("data_sources").
		Select("data_sources.id").
		Joins("JOIN data_source_clusters ON data_source_clusters.data_source_id = data_sources.id").
		Where("data_sources.definition_source = ? AND data_source_clusters.cluster_id = ?", dataSourceDefinitionSource, clusterID).
		Pluck("data_sources.id", &ids).Error
	return ids
}

func alertRuleForCluster(rule models.AlertRule, cluster models.Cluster, nodes []models.Node) (monitoringRuleConfig, bool) {
	hostnames := map[string]struct{}{}
	switch rule.ScopeType {
	case "global":
	case "cluster":
		if rule.ClusterID == nil || *rule.ClusterID != cluster.ID {
			return monitoringRuleConfig{}, false
		}
	case "node":
		if rule.NodeID == nil {
			return monitoringRuleConfig{}, false
		}
		found := false
		for _, node := range nodes {
			if node.ID == *rule.NodeID {
				hostnames[node.Hostname] = struct{}{}
				found = true
				break
			}
		}
		if !found {
			return monitoringRuleConfig{}, false
		}
	case "label":
		if selectorMatchesCluster(rule.Selector, cluster) {
			break
		}
		for _, node := range nodes {
			if selectorMatchesNode(rule.Selector, node) {
				hostnames[node.Hostname] = struct{}{}
			}
		}
		if len(hostnames) == 0 {
			return monitoringRuleConfig{}, false
		}
	default:
		return monitoringRuleConfig{}, false
	}

	limit := rule.Limit
	if limit <= 0 {
		limit = 10
	}
	return monitoringRuleConfig{
		Key:       rule.Key,
		Title:     rule.Name,
		Query:     rule.Query,
		Unit:      rule.Unit,
		Operator:  defaultString(rule.Operator, ">"),
		Threshold: rule.Threshold,
		Severity:  defaultString(rule.Severity, "warning"),
		Limit:     limit,
		Hostnames: hostnames,
	}, true
}

func selectorMatchesCluster(selector models.JSONB, cluster models.Cluster) bool {
	if len(selector) == 0 {
		return false
	}
	values := mergeJSONB(cluster.Labels, cluster.Metadata)
	values["code"] = cluster.Code
	values["name"] = cluster.Name
	values["environment"] = cluster.Environment
	values["type"] = cluster.Type
	values["status"] = cluster.Status
	return selectorMatchesValues(selector, values)
}

func selectorMatchesNode(selector models.JSONB, node models.Node) bool {
	if len(selector) == 0 {
		return false
	}
	values := mergeJSONB(node.Labels, node.Metadata)
	values["hostname"] = node.Hostname
	values["role"] = node.Role
	values["status"] = node.Status
	values["management_ip"] = node.ManagementIP
	return selectorMatchesValues(selector, values)
}

func selectorMatchesValues(selector models.JSONB, values models.JSONB) bool {
	for key, expected := range selector {
		actual, ok := values[key]
		if !ok || fmt.Sprint(actual) != fmt.Sprint(expected) {
			return false
		}
	}
	return true
}

func monitoringRuleMatched(value float64, operator string, threshold float64) bool {
	switch strings.TrimSpace(operator) {
	case ">":
		return value > threshold
	case ">=":
		return value >= threshold
	case "<":
		return value < threshold
	case "<=":
		return value <= threshold
	case "==", "=":
		return value == threshold
	case "!=":
		return value != threshold
	default:
		return value > threshold
	}
}

func sortMetricAlerts(alerts []ClusterMetricAlert, operator string) {
	desc := operator == ">" || operator == ">="
	sort.SliceStable(alerts, func(i, j int) bool {
		left, right := 0.0, 0.0
		if alerts[i].Value != nil {
			left = *alerts[i].Value
		}
		if alerts[j].Value != nil {
			right = *alerts[j].Value
		}
		if desc {
			return left > right
		}
		return left < right
	})
}

func configFloat(config models.JSONB, key string, fallback float64) float64 {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case float64:
		return typed
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case string:
		parsed, err := strconv.ParseFloat(typed, 64)
		if err != nil {
			return fallback
		}
		return parsed
	default:
		return fallback
	}
}

func ensureJSONB(value models.JSONB) models.JSONB {
	if value == nil {
		return models.JSONB{}
	}
	return value
}

func parseUintList(value string) []uint {
	parts := strings.Split(value, ",")
	result := make([]uint, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		parsed, err := strconv.ParseUint(part, 10, 64)
		if err != nil || parsed == 0 {
			continue
		}
		result = append(result, uint(parsed))
	}
	return result
}

func defaultString(value string, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func nodeOrder(c *gin.Context, allowClusterSort bool) string {
	direction := "ASC"
	if strings.EqualFold(c.Query("sort_order"), "desc") || strings.EqualFold(c.Query("sort_order"), "descending") {
		direction = "DESC"
	}

	switch strings.TrimSpace(c.Query("sort_by")) {
	case "hostname":
		return "nodes.hostname " + direction + ", nodes.id ASC"
	case "cluster":
		if allowClusterSort {
			return "clusters.name " + direction + ", nodes.hostname ASC, nodes.id ASC"
		}
	case "role":
		return "nodes.role " + direction + ", nodes.hostname ASC, nodes.id ASC"
	case "status":
		return "nodes.status " + direction + ", nodes.hostname ASC, nodes.id ASC"
	case "last_observed_at":
		return "nodes.last_observed_at " + direction + " NULLS LAST, nodes.hostname ASC, nodes.id ASC"
	}

	return "nodes.hostname ASC, nodes.id ASC"
}

func pagination(c *gin.Context) (int, int) {
	page := parsePositiveInt(c.Query("page"), 1)
	pageSize := parsePositiveInt(c.Query("page_size"), 20)
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}
