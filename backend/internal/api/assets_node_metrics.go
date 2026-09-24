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
		// Rebuild the summary from the cached panel values as well. This keeps
		// an older cached no-data response from retaining the previous
		// unknown-status interpretation.
		cached.HardwareHealth = hardwareHealthFromCachedPanels(cached.Panels)
		c.JSON(http.StatusOK, cached)
		return
	}

	_, config, ok, err := nodeMonitoringDataSource(node)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node monitoring data source failed"})
		return
	}
	if !ok {
		c.JSON(http.StatusOK, NodeMetricsResponse{NodeID: node.ID, Source: "none", CacheKey: cacheKey, Panels: []NodeMetricPanel{}, HardwareHealth: unavailableHardwareHealth("当前节点未接入监控数据源")})
		return
	}

	panels := nodeMetricPanelsFromBindings(node)
	if len(panels) == 0 {
		panels = metricPanels(config)
	}
	if len(panels) == 0 {
		c.JSON(http.StatusOK, NodeMetricsResponse{NodeID: node.ID, Source: "database", CacheKey: cacheKey, Panels: []NodeMetricPanel{}, HardwareHealth: unavailableHardwareHealth("当前节点未配置监控面板")})
		return
	}

	now := time.Now()
	response := NodeMetricsResponse{
		NodeID:   node.ID,
		Source:   "database",
		CacheKey: cacheKey,
		Panels:   make([]NodeMetricPanel, 0, len(panels)),
	}
	ttl := monitoringConfigCacheTTL(config, 60)
	latestValues, latestErr := loadNodeTableLatestValues(node.ClusterID, []models.Node{node}, panels, now)
	for _, panel := range panels {
		item := NodeMetricPanel{
			Key:     panel.Key,
			Title:   panel.Title,
			Type:    defaultString(panel.Type, "stat"),
			Unit:    panel.Unit,
			Status:  "no_data",
			Message: "数据库中暂无新鲜采样",
		}
		if latestErr != nil {
			item.Status = "error"
			item.Message = "读取数据库采样失败"
		} else if panel.VariableKey == "" {
			item.Status = "error"
			item.Message = "监控面板未绑定平台变量"
		} else if value, exists := latestValues[panel.VariableKey][node.ID]; exists {
			item.Value = value.Value
			item.Status = defaultString(value.Status, "normal")
			item.Message = value.Message
			item.ObservedAt = value.ObservedAt
			if response.ObservedAt == nil || (value.ObservedAt != nil && value.ObservedAt.After(*response.ObservedAt)) {
				response.ObservedAt = value.ObservedAt
			}
		}
		response.Panels = append(response.Panels, item)
	}
	response.HardwareHealth = buildHardwareHealthSummary(panels, latestValues, node.ID, latestErr)

	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, ttl); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache node metrics failed"})
		return
	}

	c.JSON(http.StatusOK, response)
}
