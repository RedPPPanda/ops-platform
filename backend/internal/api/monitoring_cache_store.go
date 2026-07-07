package api

import (
	"context"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

type MonitoringTableBlockWarmupResult struct {
	Attempted int
	Warmed    int
	Skipped   int
}

func monitoringInstantCacheUsable(response MonitoringInstantResponse) bool {
	return !(response.Status == "no_data" && len(response.Samples) == 0)
}

func storeMonitoringInstantCache(ctx context.Context, cacheKey string, response MonitoringInstantResponse, ttl time.Duration) error {
	if !monitoringInstantCacheUsable(response) {
		return nil
	}
	return cache.SetJSON(ctx, cacheKey, response, ttl)
}

func WarmMonitoringTableBlockCaches(ctx context.Context, cluster models.Cluster) (MonitoringTableBlockWarmupResult, error) {
	result := MonitoringTableBlockWarmupResult{}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil || !ok {
		return result, err
	}
	var nodes []models.Node
	if err := database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error; err != nil {
		return result, err
	}

	variables := monitoringRangeVariables(&cluster.ID, nil, config)
	for _, group := range monitoringPanelGroupsFromBindings(cluster, nodes) {
		for _, block := range group.Blocks {
			displayType := blockString(block, "display_type")
			if displayType == "" {
				displayType = blockString(block, "type")
			}
			if displayType != "table" || !configBool(block, "cache_enabled", true) {
				continue
			}
			queryMap, ok := jsonMap(block["queries"])
			if !ok || len(queryMap) == 0 {
				continue
			}
			policy := monitoringTableBlockCachePolicy(config, block)
			for _, rawQuery := range queryMap {
				query, ok := rawQuery.(string)
				if !ok || strings.TrimSpace(query) == "" {
					continue
				}
				result.Attempted++
				renderedQuery := renderMetricQueryWithVariables(query, variables)
				cacheKey := cache.MonitoringInstantKey(
					dataSource.ID,
					monitoringRangeScope(&cluster.ID, nil),
					monitoringRangeQueryHash(renderedQuery),
					"",
				)
				response := MonitoringInstantResponse{
					DataSourceID:  dataSource.ID,
					ClusterID:     &cluster.ID,
					RenderedQuery: renderedQuery,
					Status:        "normal",
					Samples:       []MonitoringInstantSample{},
					CacheKey:      cacheKey,
				}
				if err := fillMonitoringInstantResponse(ctx, dataSource, renderedQuery, "", &response); err != nil {
					result.Skipped++
					continue
				}
				if len(response.Samples) == 0 {
					result.Skipped++
					continue
				}
				cachedAt := time.Now()
				response.CachedAt = &cachedAt
				freshUntil := cachedAt.Add(policy.FreshTTL)
				response.FreshUntil = &freshUntil
				if err := storeMonitoringInstantCache(ctx, cacheKey, response, policy.StoreTTL); err != nil {
					result.Skipped++
					continue
				}
				result.Warmed++
			}
		}
	}
	return result, nil
}

func monitoringTableBlockCachePolicy(config models.JSONB, block MonitoringTemplateBlock) monitoringQueryCachePolicy {
	freshTTL := monitoringInstantCacheTTL(config)
	if seconds := configInteger(block, "cache_ttl_seconds", 0); seconds > 0 {
		freshTTL = time.Duration(seconds) * time.Second
	}
	storeTTL := 30 * time.Minute
	if seconds := configInteger(block, "stale_ttl_seconds", 0); seconds > 0 {
		storeTTL = time.Duration(seconds) * time.Second
	}
	if storeTTL < freshTTL {
		storeTTL = freshTTL
	}
	return monitoringQueryCachePolicy{
		Enabled:  true,
		Prefer:   blockString(block, "cache_mode") == "cache_first" || blockString(block, "cache_mode") == "prefer_cache",
		FreshTTL: freshTTL,
		StoreTTL: storeTTL,
	}
}
