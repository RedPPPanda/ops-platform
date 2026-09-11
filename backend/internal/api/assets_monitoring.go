package api

import (
	"net/http"
	"strings"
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

	_, config, ok, err := clusterMonitoringDataSource(cluster)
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
		c.JSON(http.StatusOK, ClusterMetricsResponse{ClusterID: cluster.ID, Source: "database", CacheKey: cacheKey, Panels: []NodeMetricPanel{}})
		return
	}

	now := time.Now()
	response := ClusterMetricsResponse{
		ClusterID: cluster.ID,
		Source:    "database",
		CacheKey:  cacheKey,
		Panels:    make([]NodeMetricPanel, 0, len(panels)),
	}
	ttl := monitoringConfigCacheTTL(config, 60)
	response.Panels = clusterMetricPanelsFromLatest(cluster.ID, panels, now)
	for _, panel := range response.Panels {
		if panel.ObservedAt != nil && (response.ObservedAt == nil || panel.ObservedAt.After(*response.ObservedAt)) {
			response.ObservedAt = panel.ObservedAt
		}
	}

	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, ttl); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache cluster metrics failed"})
		return
	}

	c.JSON(http.StatusOK, response)
}

func clusterMetricPanelsFromLatest(clusterID uint, panels []metricPanelConfig, now time.Time) []NodeMetricPanel {
	keys := make([]string, 0, len(panels))
	seen := map[string]struct{}{}
	for _, panel := range panels {
		key := strings.TrimSpace(panel.VariableKey)
		if key == "" {
			continue
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	latestByKey := map[string]models.PlatformVariableLatestSample{}
	var latestErr error
	if len(keys) > 0 {
		var samples []models.PlatformVariableLatestSample
		latestErr = database.DB.Preload("Variable").
			Joins("JOIN platform_variables ON platform_variables.id = platform_variable_latest_samples.variable_id").
			Where("platform_variables.key IN ? AND platform_variable_latest_samples.cluster_id = ?", keys, clusterID).
			Order("platform_variable_latest_samples.observed_at DESC, platform_variable_latest_samples.id DESC").
			Find(&samples).Error
		if latestErr == nil {
			for _, sample := range samples {
				key := strings.TrimSpace(sample.Variable.Key)
				if _, exists := latestByKey[key]; exists || !nodeTableLatestSampleFresh(sample, now) {
					continue
				}
				latestByKey[key] = sample
			}
		}
	}

	result := make([]NodeMetricPanel, 0, len(panels))
	for _, panel := range panels {
		item := NodeMetricPanel{Key: panel.Key, Title: panel.Title, Type: defaultString(panel.Type, "stat"), Unit: panel.Unit, Status: "no_data", Message: "数据库中暂无新鲜采样"}
		if latestErr != nil {
			item.Status = "error"
			item.Message = "读取数据库采样失败"
			result = append(result, item)
			continue
		}
		key := strings.TrimSpace(panel.VariableKey)
		if key == "" {
			item.Status = "error"
			item.Message = "监控面板未绑定平台变量"
			result = append(result, item)
			continue
		}
		if sample, exists := latestByKey[key]; exists {
			item.Status = defaultString(sample.Status, "normal")
			item.Message = ""
			item.ObservedAt = &sample.ObservedAt
			if sample.ValueNumber != nil {
				value := normalizeMetricValue(panel.Unit, *sample.ValueNumber)
				item.Value = &value
			}
		}
		result = append(result, item)
	}
	return result
}
