package api

import (
	"context"
	"net/http"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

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
