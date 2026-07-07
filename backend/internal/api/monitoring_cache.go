package api

import (
	"context"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/models"
)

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
		_ = storeMonitoringInstantCache(ctx, cacheKey, response, cachePolicy.StoreTTL)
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
