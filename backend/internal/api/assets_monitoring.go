package api

import (
	"net/http"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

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
		renderedQuery := renderMetricQueryForCluster(panel.Query, cluster, "", "")
		item := queryMetricPanel(c.Request.Context(), dataSource, panel, renderedQuery)
		response.Panels = append(response.Panels, item)
	}

	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, ttl); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache cluster metrics failed"})
		return
	}

	c.JSON(http.StatusOK, response)
}
