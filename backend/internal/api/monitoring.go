package api

import (
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"

	"github.com/gin-gonic/gin"
)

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
	if variableKey := strings.TrimSpace(c.Query("variable_key")); variableKey != "" {
		queryMonitoringInstantFromDatabase(c, dataSource, clusterID, nodeID, variableKey, renderedQuery)
		return
	}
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
			if !monitoringInstantCacheUsable(cached) {
				_ = cache.Delete(c.Request.Context(), cacheKey)
			} else {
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
		}
		if cachePolicy.WarmOnlyMiss {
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
		if err := storeMonitoringInstantCache(c.Request.Context(), cacheKey, response, cachePolicy.StoreTTL); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "cache monitoring instant failed"})
			return
		}
		maybeRefreshMonitoringInstantAhead(c.Request.Context(), dataSource, config, clusterID, nodeID, renderedQuery, unit, cacheKey, true, cachePolicy)
	}
	response.CacheHit = false
	c.JSON(http.StatusOK, response)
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
	if variableKey := strings.TrimSpace(c.Query("variable_key")); variableKey != "" {
		queryMonitoringRangeFromDatabase(c, dataSource, clusterID, nodeID, variableKey, renderedQuery, start, end, step)
		return
	}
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
