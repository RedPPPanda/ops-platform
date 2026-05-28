package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type MonitoringRangePoint struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

type MonitoringRangeSeries struct {
	Metric map[string]string      `json:"metric"`
	Points []MonitoringRangePoint `json:"points"`
}

type MonitoringRangeResponse struct {
	DataSourceID  uint                    `json:"data_source_id"`
	ClusterID     *uint                   `json:"cluster_id"`
	NodeID        *uint                   `json:"node_id"`
	RenderedQuery string                  `json:"rendered_query"`
	ResultType    string                  `json:"result_type"`
	Series        []MonitoringRangeSeries `json:"series"`
	Status        string                  `json:"status"`
	Message       string                  `json:"message"`
	CacheKey      string                  `json:"cache_key"`
	CacheHit      bool                    `json:"cache_hit"`
	CacheStale    bool                    `json:"cache_stale"`
	CachedAt      *time.Time              `json:"cached_at"`
	FreshUntil    *time.Time              `json:"fresh_until"`
}

type MonitoringInstantSample struct {
	Metric     map[string]string `json:"metric"`
	Value      float64           `json:"value"`
	ObservedAt *time.Time        `json:"observed_at"`
}

type MonitoringInstantResponse struct {
	DataSourceID  uint                      `json:"data_source_id"`
	ClusterID     *uint                     `json:"cluster_id"`
	NodeID        *uint                     `json:"node_id"`
	RenderedQuery string                    `json:"rendered_query"`
	ResultType    string                    `json:"result_type"`
	Samples       []MonitoringInstantSample `json:"samples"`
	Status        string                    `json:"status"`
	Message       string                    `json:"message"`
	CacheKey      string                    `json:"cache_key"`
	CacheHit      bool                      `json:"cache_hit"`
	CacheStale    bool                      `json:"cache_stale"`
	CachedAt      *time.Time                `json:"cached_at"`
	FreshUntil    *time.Time                `json:"fresh_until"`
}

type monitoringQueryCachePolicy struct {
	Enabled  bool
	Prefer   bool
	FreshTTL time.Duration
	StoreTTL time.Duration
}

func QueryMonitoringInstant(c *gin.Context) {
	query := strings.TrimSpace(c.Query("query"))
	if query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "query is required"})
		return
	}

	dataSource, config, clusterID, nodeID, err := monitoringRangeDataSource(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported data source type"})
		return
	}

	variables := monitoringRangeVariables(clusterID, nodeID, config)
	renderedQuery := renderMetricQueryWithVariables(query, variables)
	unit := strings.TrimSpace(c.Query("unit"))
	cachePolicy := monitoringQueryCachePolicyFromRequest(c, monitoringInstantCacheTTL(config))
	cacheKey := cache.MonitoringInstantKey(
		dataSource.ID,
		monitoringRangeScope(clusterID, nodeID),
		monitoringRangeQueryHash(renderedQuery),
		unit,
	)

	if cachePolicy.Enabled {
		var cached MonitoringInstantResponse
		if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "load monitoring instant cache failed"})
			return
		} else if ok {
			cached.CacheKey = cacheKey
			cached.CacheHit = true
			cached.CacheStale = monitoringResponseStale(cached.FreshUntil)
			if cached.CacheStale {
				refreshMonitoringInstantCache(c.Request.Context(), dataSource, clusterID, nodeID, renderedQuery, unit, cacheKey, cachePolicy, 0)
			} else {
				maybeRefreshMonitoringInstantAhead(c.Request.Context(), dataSource, config, clusterID, nodeID, renderedQuery, unit, cacheKey, false, cachePolicy)
			}
			if !cached.CacheStale || cachePolicy.Prefer {
				c.JSON(http.StatusOK, cached)
				return
			}
		}
		if cachePolicy.Prefer {
			refreshMonitoringInstantCache(c.Request.Context(), dataSource, clusterID, nodeID, renderedQuery, unit, cacheKey, cachePolicy, 0)
			c.JSON(http.StatusOK, MonitoringInstantResponse{
				DataSourceID:  dataSource.ID,
				ClusterID:     clusterID,
				NodeID:        nodeID,
				RenderedQuery: renderedQuery,
				Status:        "warming",
				Message:       "cache warming",
				Samples:       []MonitoringInstantSample{},
				CacheKey:      cacheKey,
			})
			return
		}
	}

	response := MonitoringInstantResponse{
		DataSourceID:  dataSource.ID,
		ClusterID:     clusterID,
		NodeID:        nodeID,
		RenderedQuery: renderedQuery,
		Status:        "normal",
		Samples:       []MonitoringInstantSample{},
		CacheKey:      cacheKey,
	}

	if err := fillMonitoringInstantResponse(c.Request.Context(), dataSource, renderedQuery, unit, &response); err != nil {
		response.Status = "error"
		response.Message = err.Error()
		c.JSON(http.StatusOK, response)
		return
	}
	if len(response.Samples) == 0 {
		response.Status = "no_data"
		response.Message = "no data"
	}

	cachedAt := time.Now()
	response.CachedAt = &cachedAt
	freshUntil := cachedAt.Add(cachePolicy.FreshTTL)
	response.FreshUntil = &freshUntil
	if cachePolicy.Enabled {
		if err := cache.SetJSON(c.Request.Context(), cacheKey, response, cachePolicy.StoreTTL); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "cache monitoring instant failed"})
			return
		}
		maybeRefreshMonitoringInstantAhead(c.Request.Context(), dataSource, config, clusterID, nodeID, renderedQuery, unit, cacheKey, true, cachePolicy)
	}
	response.CacheHit = false
	c.JSON(http.StatusOK, response)
}

func fillMonitoringInstantResponse(ctx context.Context, dataSource models.DataSource, renderedQuery string, unit string, response *MonitoringInstantResponse) error {
	result, err := queryPrometheus(ctx, dataSource, renderedQuery)
	response.ResultType = result.Data.ResultType
	response.Samples = []MonitoringInstantSample{}
	if err != nil {
		return err
	}
	for _, item := range result.Data.Result {
		response.Samples = append(response.Samples, MonitoringInstantSample{
			Metric:     item.Metric,
			Value:      normalizeMetricValue(unit, prometheusSampleValue(item)),
			ObservedAt: prometheusSampleTimestamp(item),
		})
	}
	return nil
}

func QueryMonitoringRange(c *gin.Context) {
	query := strings.TrimSpace(c.Query("query"))
	if query == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "query is required"})
		return
	}

	start := strings.TrimSpace(c.Query("start"))
	end := strings.TrimSpace(c.Query("end"))
	step := strings.TrimSpace(c.Query("step"))
	if step == "" {
		step = "5m"
	}
	if start == "" || end == "" {
		now := time.Now()
		end = now.Format(time.RFC3339)
		start = now.Add(-time.Hour).Format(time.RFC3339)
	}

	dataSource, config, clusterID, nodeID, err := monitoringRangeDataSource(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported data source type"})
		return
	}

	variables := monitoringRangeVariables(clusterID, nodeID, config)
	renderedQuery := renderMetricQueryWithVariables(query, variables)
	start, end = alignedMonitoringRange(start, end, step)
	unit := strings.TrimSpace(c.Query("unit"))
	cachePolicy := monitoringQueryCachePolicyFromRequest(c, monitoringRangeCacheTTL(start, end))
	cacheKey := cache.MonitoringRangeKey(
		dataSource.ID,
		monitoringRangeScope(clusterID, nodeID),
		monitoringRangeQueryHash(renderedQuery),
		start,
		end,
		step,
		unit,
	)

	if cachePolicy.Enabled {
		var cached MonitoringRangeResponse
		if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "load monitoring range cache failed"})
			return
		} else if ok {
			cached.CacheKey = cacheKey
			cached.CacheHit = true
			cached.CacheStale = monitoringResponseStale(cached.FreshUntil)
			if cached.CacheStale {
				refreshMonitoringRangeCache(c.Request.Context(), dataSource, clusterID, nodeID, renderedQuery, start, end, step, unit, cacheKey, cachePolicy, 0)
			} else {
				maybeRefreshMonitoringRangeAhead(c.Request.Context(), dataSource, config, clusterID, nodeID, renderedQuery, start, end, step, unit, cacheKey, false, cachePolicy)
			}
			if !cached.CacheStale || cachePolicy.Prefer {
				c.JSON(http.StatusOK, cached)
				return
			}
		}
	}

	response := MonitoringRangeResponse{
		DataSourceID:  dataSource.ID,
		ClusterID:     clusterID,
		NodeID:        nodeID,
		RenderedQuery: renderedQuery,
		Status:        "normal",
		Series:        []MonitoringRangeSeries{},
		CacheKey:      cacheKey,
	}
	if err := fillMonitoringRangeResponse(c.Request.Context(), dataSource, renderedQuery, start, end, step, unit, &response); err != nil {
		response.Status = "error"
		response.Message = err.Error()
		c.JSON(http.StatusOK, response)
		return
	}

	cachedAt := time.Now()
	response.CachedAt = &cachedAt
	freshUntil := cachedAt.Add(cachePolicy.FreshTTL)
	response.FreshUntil = &freshUntil
	if cachePolicy.Enabled {
		if err := cache.SetJSON(c.Request.Context(), cacheKey, response, cachePolicy.StoreTTL); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "cache monitoring range failed"})
			return
		}
		maybeRefreshMonitoringRangeAhead(c.Request.Context(), dataSource, config, clusterID, nodeID, renderedQuery, start, end, step, unit, cacheKey, true, cachePolicy)
	}
	response.CacheHit = false
	c.JSON(http.StatusOK, response)
}

func fillMonitoringRangeResponse(ctx context.Context, dataSource models.DataSource, renderedQuery string, start string, end string, step string, unit string, response *MonitoringRangeResponse) error {
	result, err := queryPrometheusRange(ctx, dataSource, renderedQuery, start, end, step)
	response.ResultType = result.Data.ResultType
	response.Series = []MonitoringRangeSeries{}
	if err != nil {
		return err
	}

	for _, item := range result.Data.Result {
		series := MonitoringRangeSeries{
			Metric: item.Metric,
			Points: []MonitoringRangePoint{},
		}
		for _, rawPoint := range item.Values {
			if len(rawPoint) < 2 {
				continue
			}
			timestamp, ok := prometheusRangeTimestamp(rawPoint[0])
			if !ok {
				continue
			}
			value, ok := prometheusRangeValue(rawPoint[1])
			if !ok {
				continue
			}
			value = normalizeMetricValue(unit, value)
			series.Points = append(series.Points, MonitoringRangePoint{Timestamp: timestamp, Value: value})
		}
		response.Series = append(response.Series, series)
	}

	return nil
}

func maybeRefreshMonitoringRangeAhead(ctx context.Context, dataSource models.DataSource, config models.JSONB, clusterID *uint, nodeID *uint, renderedQuery string, start string, end string, step string, unit string, currentCacheKey string, cacheMiss bool, cachePolicy monitoringQueryCachePolicy) {
	refreshSeconds := monitoringConfigAutoRefreshSeconds(config)
	if refreshSeconds <= 0 {
		return
	}

	lead := monitoringRefreshAheadLead(refreshSeconds)
	if !cacheMiss {
		ttl, ok, err := cache.TTL(ctx, currentCacheKey)
		if err != nil || !ok || ttl > lead {
			return
		}
	}

	nextStart, nextEnd, ok := nextMonitoringRangeWindow(start, end, step, time.Duration(refreshSeconds)*time.Second)
	if !ok {
		return
	}
	nextCacheKey := cache.MonitoringRangeKey(
		dataSource.ID,
		monitoringRangeScope(clusterID, nodeID),
		monitoringRangeQueryHash(renderedQuery),
		nextStart,
		nextEnd,
		step,
		unit,
	)
	lockTTL := time.Duration(refreshSeconds)*time.Second + 2*time.Minute
	lockKey := cache.RefreshAheadLockKey(nextCacheKey)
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

		var existing MonitoringRangeResponse
		if ok, _ := cache.GetJSON(ctx, nextCacheKey, &existing); ok {
			return
		}

		response := MonitoringRangeResponse{
			DataSourceID:  dataSource.ID,
			ClusterID:     clusterID,
			NodeID:        nodeID,
			RenderedQuery: renderedQuery,
			Status:        "normal",
			Series:        []MonitoringRangeSeries{},
			CacheKey:      nextCacheKey,
		}
		if err := fillMonitoringRangeResponse(ctx, dataSource, renderedQuery, nextStart, nextEnd, step, unit, &response); err != nil {
			return
		}
		cachedAt := time.Now()
		response.CachedAt = &cachedAt
		freshUntil := cachedAt.Add(cachePolicy.FreshTTL)
		response.FreshUntil = &freshUntil
		_ = cache.SetJSON(ctx, nextCacheKey, response, cachePolicy.StoreTTL)
	})
}

func maybeRefreshMonitoringInstantAhead(ctx context.Context, dataSource models.DataSource, config models.JSONB, clusterID *uint, nodeID *uint, renderedQuery string, unit string, currentCacheKey string, cacheMiss bool, cachePolicy monitoringQueryCachePolicy) {
	refreshSeconds := monitoringConfigAutoRefreshSeconds(config)
	if refreshSeconds <= 0 {
		return
	}

	lead := monitoringRefreshAheadLead(refreshSeconds)
	if !cacheMiss {
		ttl, ok, err := cache.TTL(ctx, currentCacheKey)
		if err != nil || !ok || ttl > lead {
			return
		}
	}

	lockTTL := time.Duration(refreshSeconds)*time.Second + 2*time.Minute
	lockKey := cache.RefreshAheadLockKey(currentCacheKey)
	if !cache.TryLock(ctx, lockKey, lockTTL) {
		return
	}

	delay := time.Duration(refreshSeconds)*time.Second - lead
	if delay < 0 {
		delay = 0
	}
	refreshMonitoringInstantCacheLocked(dataSource, clusterID, nodeID, renderedQuery, unit, currentCacheKey, cachePolicy, delay, lockKey)
}

func refreshMonitoringInstantCache(ctx context.Context, dataSource models.DataSource, clusterID *uint, nodeID *uint, renderedQuery string, unit string, cacheKey string, cachePolicy monitoringQueryCachePolicy, delay time.Duration) {
	lockKey := cache.RefreshAheadLockKey(cacheKey)
	if !cache.TryLock(ctx, lockKey, cachePolicy.StoreTTL+time.Minute) {
		return
	}
	refreshMonitoringInstantCacheLocked(dataSource, clusterID, nodeID, renderedQuery, unit, cacheKey, cachePolicy, delay, lockKey)
}

func refreshMonitoringInstantCacheLocked(dataSource models.DataSource, clusterID *uint, nodeID *uint, renderedQuery string, unit string, cacheKey string, cachePolicy monitoringQueryCachePolicy, delay time.Duration, lockKey string) {
	time.AfterFunc(delay, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		defer cache.Delete(ctx, lockKey)

		response := MonitoringInstantResponse{
			DataSourceID:  dataSource.ID,
			ClusterID:     clusterID,
			NodeID:        nodeID,
			RenderedQuery: renderedQuery,
			Status:        "normal",
			Samples:       []MonitoringInstantSample{},
			CacheKey:      cacheKey,
		}
		if err := fillMonitoringInstantResponse(ctx, dataSource, renderedQuery, unit, &response); err != nil {
			return
		}
		if len(response.Samples) == 0 {
			response.Status = "no_data"
			response.Message = "no data"
		}
		cachedAt := time.Now()
		response.CachedAt = &cachedAt
		freshUntil := cachedAt.Add(cachePolicy.FreshTTL)
		response.FreshUntil = &freshUntil
		_ = cache.SetJSON(ctx, cacheKey, response, cachePolicy.StoreTTL)
	})
}

func refreshMonitoringRangeCache(ctx context.Context, dataSource models.DataSource, clusterID *uint, nodeID *uint, renderedQuery string, start string, end string, step string, unit string, cacheKey string, cachePolicy monitoringQueryCachePolicy, delay time.Duration) {
	lockKey := cache.RefreshAheadLockKey(cacheKey)
	if !cache.TryLock(ctx, lockKey, cachePolicy.StoreTTL+time.Minute) {
		return
	}
	time.AfterFunc(delay, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		defer cache.Delete(ctx, lockKey)

		response := MonitoringRangeResponse{
			DataSourceID:  dataSource.ID,
			ClusterID:     clusterID,
			NodeID:        nodeID,
			RenderedQuery: renderedQuery,
			Status:        "normal",
			Series:        []MonitoringRangeSeries{},
			CacheKey:      cacheKey,
		}
		if err := fillMonitoringRangeResponse(ctx, dataSource, renderedQuery, start, end, step, unit, &response); err != nil {
			return
		}
		cachedAt := time.Now()
		response.CachedAt = &cachedAt
		freshUntil := cachedAt.Add(cachePolicy.FreshTTL)
		response.FreshUntil = &freshUntil
		_ = cache.SetJSON(ctx, cacheKey, response, cachePolicy.StoreTTL)
	})
}

func monitoringConfigAutoRefreshSeconds(config models.JSONB) int {
	seconds := nestedConfigInt(config, "monitoring", "auto_refresh_seconds", configInt(config, "auto_refresh_seconds", 0))
	if seconds < 0 {
		return 0
	}
	return seconds
}

func monitoringInstantCacheTTL(config models.JSONB) time.Duration {
	refreshSeconds := monitoringConfigAutoRefreshSeconds(config)
	if refreshSeconds <= 0 {
		return 60 * time.Second
	}
	ttl := time.Duration(refreshSeconds)*time.Second + monitoringRefreshAheadLead(refreshSeconds)
	if ttl < 60*time.Second {
		return 60 * time.Second
	}
	if ttl > 5*time.Minute {
		return 5 * time.Minute
	}
	return ttl
}

func monitoringQueryCachePolicyFromRequest(c *gin.Context, defaultFreshTTL time.Duration) monitoringQueryCachePolicy {
	if defaultFreshTTL <= 0 {
		defaultFreshTTL = 60 * time.Second
	}
	enabled := queryBool(c, "cache_enabled", queryBool(c, "cache", true))
	freshTTL := queryDurationSeconds(c, "cache_ttl_seconds", defaultFreshTTL)
	if freshTTL <= 0 {
		freshTTL = defaultFreshTTL
	}
	staleTTL := queryDurationSeconds(c, "stale_ttl_seconds", 30*time.Minute)
	if staleTTL < freshTTL {
		staleTTL = freshTTL
	}
	mode := strings.ToLower(strings.TrimSpace(c.Query("cache_mode")))
	return monitoringQueryCachePolicy{
		Enabled:  enabled,
		Prefer:   mode == "prefer_cache" || mode == "cache_first",
		FreshTTL: freshTTL,
		StoreTTL: staleTTL,
	}
}

func monitoringResponseStale(freshUntil *time.Time) bool {
	if freshUntil == nil {
		return false
	}
	return time.Now().After(*freshUntil)
}

func queryDurationSeconds(c *gin.Context, key string, fallback time.Duration) time.Duration {
	value := strings.TrimSpace(c.Query(key))
	if value == "" {
		return fallback
	}
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds <= 0 {
		return fallback
	}
	return time.Duration(seconds) * time.Second
}

func queryBool(c *gin.Context, key string, fallback bool) bool {
	value := strings.TrimSpace(c.Query(key))
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}

func monitoringRefreshAheadLead(refreshSeconds int) time.Duration {
	if refreshSeconds <= 10 {
		return time.Duration(refreshSeconds/2) * time.Second
	}
	if refreshSeconds <= 60 {
		return 10 * time.Second
	}
	return 30 * time.Second
}

func nextMonitoringRangeWindow(start string, end string, step string, interval time.Duration) (string, string, bool) {
	startTime, startErr := time.Parse(time.RFC3339Nano, start)
	endTime, endErr := time.Parse(time.RFC3339Nano, end)
	if startErr != nil || endErr != nil || !endTime.After(startTime) || interval <= 0 {
		return "", "", false
	}
	window := endTime.Sub(startTime)
	nextEnd := endTime.Add(interval)
	nextStart := nextEnd.Add(-window)
	alignedStart, alignedEnd := alignedMonitoringRange(nextStart.UTC().Format(time.RFC3339), nextEnd.UTC().Format(time.RFC3339), step)
	return alignedStart, alignedEnd, true
}

func alignedMonitoringRange(start string, end string, step string) (string, string) {
	stepDuration, err := time.ParseDuration(step)
	if err != nil || stepDuration <= 0 {
		return start, end
	}

	startTime, err := time.Parse(time.RFC3339Nano, start)
	if err != nil {
		return start, end
	}
	endTime, err := time.Parse(time.RFC3339Nano, end)
	if err != nil {
		return start, end
	}
	if !endTime.After(startTime) {
		return start, end
	}

	window := endTime.Sub(startTime)
	alignedEnd := endTime.Truncate(stepDuration)
	if alignedEnd.Before(startTime) {
		alignedEnd = endTime
	}
	alignedStart := alignedEnd.Add(-window).Truncate(stepDuration)
	return alignedStart.UTC().Format(time.RFC3339), alignedEnd.UTC().Format(time.RFC3339)
}

func monitoringRangeScope(clusterID *uint, nodeID *uint) string {
	if nodeID != nil && *nodeID > 0 {
		return "node-" + strconv.FormatUint(uint64(*nodeID), 10)
	}
	if clusterID != nil && *clusterID > 0 {
		return "cluster-" + strconv.FormatUint(uint64(*clusterID), 10)
	}
	return "global"
}

func monitoringRangeQueryHash(query string) string {
	sum := sha256.Sum256([]byte(query))
	return hex.EncodeToString(sum[:])[:16]
}

func monitoringRangeCacheTTL(start string, end string) time.Duration {
	startTime, startErr := time.Parse(time.RFC3339Nano, start)
	endTime, endErr := time.Parse(time.RFC3339Nano, end)
	if startErr != nil || endErr != nil {
		return time.Minute
	}
	window := endTime.Sub(startTime)
	if window >= 24*time.Hour {
		return 5 * time.Minute
	}
	if window >= 6*time.Hour {
		return 2 * time.Minute
	}
	return time.Minute
}

func monitoringRangeDataSource(c *gin.Context) (models.DataSource, models.JSONB, *uint, *uint, error) {
	if rawNodeID := strings.TrimSpace(c.Query("node_id")); rawNodeID != "" {
		id, err := strconv.ParseUint(rawNodeID, 10, 64)
		if err != nil || id == 0 {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("invalid node_id")
		}
		var node models.Node
		if err := database.DB.Preload("Cluster").Where("id = ?", uint(id)).First(&node).Error; err != nil {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("node not found")
		}
		dataSource, config, ok, err := nodeMonitoringDataSource(node)
		if err != nil {
			return models.DataSource{}, models.JSONB{}, nil, nil, err
		}
		if !ok {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("node monitoring data source not found")
		}
		clusterID := node.ClusterID
		nodeID := node.ID
		return dataSource, config, &clusterID, &nodeID, nil
	}

	if raw := strings.TrimSpace(c.Query("data_source_id")); raw != "" {
		if err := syncDataSourceConfigProjection(); err != nil {
			return models.DataSource{}, models.JSONB{}, nil, nil, err
		}
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("invalid data_source_id")
		}
		var dataSource models.DataSource
		if err := database.DB.Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, uint(id)).First(&dataSource).Error; err != nil {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("data source not found")
		}
		return dataSource, dataSource.Config, nil, nil, nil
	}

	rawClusterID := strings.TrimSpace(c.Query("cluster_id"))
	if rawClusterID == "" {
		return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("cluster_id, node_id or data_source_id is required")
	}
	id, err := strconv.ParseUint(rawClusterID, 10, 64)
	if err != nil || id == 0 {
		return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("invalid cluster_id")
	}

	var cluster models.Cluster
	if err := database.DB.Where("id = ?", uint(id)).First(&cluster).Error; err != nil {
		return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("cluster not found")
	}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil {
		return models.DataSource{}, models.JSONB{}, nil, nil, err
	}
	if !ok {
		return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("cluster monitoring data source not found")
	}

	clusterID := cluster.ID
	return dataSource, config, &clusterID, nil, nil
}

func monitoringRangeVariables(clusterID *uint, nodeID *uint, config models.JSONB) map[string]string {
	variables := map[string]string{}
	for key, value := range configStringMap(configObjectFromJSONB(config, "variables")) {
		variables[key] = value
	}
	if nodeID != nil && *nodeID > 0 {
		var node models.Node
		if err := database.DB.Preload("Cluster").Where("id = ?", *nodeID).First(&node).Error; err == nil {
			instance := firstNodeInstance(node)
			variables["node"] = node.Hostname
			variables["hostname"] = node.Hostname
			variables["instance"] = instance
			mergeMetricLabelAliasVariables(variables, config, node.Hostname, instance)
			mergeMetricVariables(variables, node.Labels)
			mergeMetricVariables(variables, node.Metadata)
			variables["cluster"] = node.Cluster.Code
			variables["cluster_code"] = node.Cluster.Code
			variables["cluster_name"] = node.Cluster.Name
			mergeMetricVariables(variables, node.Cluster.Labels)
			mergeMetricVariables(variables, node.Cluster.Metadata)
			return variables
		}
	}
	if clusterID == nil || *clusterID == 0 {
		return variables
	}

	var cluster models.Cluster
	if err := database.DB.Where("id = ?", *clusterID).First(&cluster).Error; err != nil {
		return variables
	}
	variables["cluster"] = cluster.Code
	variables["cluster_code"] = cluster.Code
	variables["cluster_name"] = cluster.Name
	mergeMetricVariables(variables, cluster.Labels)
	mergeMetricVariables(variables, cluster.Metadata)
	return variables
}

func prometheusRangeTimestamp(raw any) (time.Time, bool) {
	switch value := raw.(type) {
	case float64:
		seconds := int64(value)
		nanos := int64((value - float64(seconds)) * 1e9)
		return time.Unix(seconds, nanos), true
	case string:
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return time.Time{}, false
		}
		seconds := int64(parsed)
		nanos := int64((parsed - float64(seconds)) * 1e9)
		return time.Unix(seconds, nanos), true
	default:
		return time.Time{}, false
	}
}

func prometheusRangeValue(raw any) (float64, bool) {
	switch value := raw.(type) {
	case string:
		parsed, err := strconv.ParseFloat(value, 64)
		return parsed, err == nil
	case float64:
		return value, true
	default:
		return 0, false
	}
}

type invalidQueryError string

func (err invalidQueryError) Error() string {
	return string(err)
}

func errInvalidQuery(message string) error {
	return invalidQueryError(message)
}
