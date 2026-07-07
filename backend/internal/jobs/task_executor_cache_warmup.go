package jobs

import (
	"context"
	"fmt"
	"time"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func warmMonitoringCache(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	policyConfig := taskSection(config, "policy")
	if !taskSectionBool(policyConfig, "warm_cluster_monitoring", true) &&
		!taskSectionBool(policyConfig, "warm_node_table_metrics", false) {
		return taskRunResult{Message: "cache warmup disabled by config"}, nil
	}
	sourceConfig := taskSection(config, "source")
	queryConfig := taskSection(config, "query")
	sinkConfig := taskSection(config, "sink")
	if err := api.SyncDataSourceConfigProjection(); err != nil {
		return taskRunResult{}, err
	}
	var dataSourceCount int64
	if err := database.DB.Model(&models.DataSource{}).Where("definition_source = ? AND type = ?", "config_file", "prometheus").Count(&dataSourceCount).Error; err != nil {
		return taskRunResult{}, err
	}
	if dataSourceCount == 0 {
		return taskRunResult{}, fmt.Errorf("no prometheus data sources configured for cache warmup")
	}
	var clusters []models.Cluster
	if keys := taskSectionStringSet(sourceConfig, "data_source_keys"); len(keys) > 0 {
		var dataSources []models.DataSource
		query := database.DB.Preload("Clusters").Where("definition_source = ? AND type = ?", "config_file", "prometheus").Where("definition_key IN ?", mapStringKeys(keys))
		if err := query.Find(&dataSources).Error; err != nil {
			return taskRunResult{}, err
		}
		if len(dataSources) == 0 {
			return taskRunResult{}, fmt.Errorf("no prometheus data sources matched for cache warmup")
		}
		seen := map[uint]struct{}{}
		for _, dataSource := range dataSources {
			for _, cluster := range dataSource.Clusters {
				if _, ok := seen[cluster.ID]; ok {
					continue
				}
				seen[cluster.ID] = struct{}{}
				clusters = append(clusters, cluster)
			}
		}
	} else {
		query := database.DB
		if codes := taskSectionStringSet(sourceConfig, "cluster_codes"); len(codes) > 0 {
			query = query.Where("code IN ?", mapStringKeys(codes))
		}
		if err := query.Find(&clusters).Error; err != nil {
			return taskRunResult{}, err
		}
	}
	if len(clusters) == 0 {
		return taskRunResult{}, fmt.Errorf("no prometheus data sources or clusters matched for cache warmup")
	}
	_ = queryConfig
	fallbackTTL := time.Duration(taskSectionInt(policyConfig, "fallback_cache_ttl_seconds", 120)) * time.Second
	if fallbackTTL < 30*time.Second {
		fallbackTTL = 30 * time.Second
	}
	var warmedClusterMonitoring int
	var warmedTableMetrics int
	var skippedTableMetrics int
	for _, cluster := range clusters {
		if taskSectionBool(policyConfig, "warm_cluster_monitoring", true) {
			response, ttl, err := api.BuildClusterMonitoringSummary(ctx, cluster)
			if err != nil {
				return taskRunResult{}, err
			}
			if !taskSectionBool(policyConfig, "use_template_cache_ttl", true) || ttl <= 0 {
				ttl = fallbackTTL
			}
			response.CacheKey = cache.ClusterMonitoringKey(cluster.ID)
			cachedAt := time.Now()
			response.CachedAt = &cachedAt
			_ = cache.SetJSON(ctx, cache.ClusterMonitoringKey(cluster.ID), response, ttl)
			warmedClusterMonitoring++
		}
		if taskSectionBool(policyConfig, "warm_node_table_metrics", false) {
			result, err := api.WarmMonitoringTableBlockCaches(ctx, cluster)
			if err != nil {
				return taskRunResult{}, err
			}
			warmedTableMetrics += result.Warmed
			skippedTableMetrics += result.Skipped
		}
	}
	_ = sinkConfig
	return taskRunResult{Message: fmt.Sprintf("warmed cluster_monitoring=%d, table_metric_queries=%d, skipped_table_metric_queries=%d", warmedClusterMonitoring, warmedTableMetrics, skippedTableMetrics)}, nil
}
