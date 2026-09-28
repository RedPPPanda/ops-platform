package api

import (
	"net/http"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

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
		renderedQuery := renderMetricQueryForCluster(panel.Query, node.Cluster, node.Hostname, instance)
		item := queryMetricPanel(c.Request.Context(), dataSource, panel, renderedQuery)
		response.Panels = append(response.Panels, item)
	}

	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, ttl); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache node metrics failed"})
		return
	}

	c.JSON(http.StatusOK, response)
}
