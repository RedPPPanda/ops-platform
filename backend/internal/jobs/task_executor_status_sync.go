package jobs

import (
	"context"
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func syncPrometheusStatus(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	policyConfig := taskSection(config, "policy")
	if !taskSectionBool(policyConfig, "sync_cluster_status", true) {
		return taskRunResult{Message: "cluster status sync disabled by config"}, nil
	}
	sourceConfig := taskSection(config, "source")
	queryConfig := taskSection(config, "query")
	sinkConfig := taskSection(config, "sink")
	if err := api.SyncDataSourceConfigProjection(); err != nil {
		return taskRunResult{}, err
	}
	var dataSources []models.DataSource
	query := database.DB.Preload("Clusters").Where("definition_source = ? AND type = ?", "config_file", "prometheus")
	if keys := taskSectionStringSet(sourceConfig, "data_source_keys"); len(keys) > 0 {
		query = query.Where("definition_key IN ?", mapStringKeys(keys))
	}
	if err := query.Find(&dataSources).Error; err != nil {
		return taskRunResult{}, err
	}
	if len(dataSources) == 0 {
		return taskRunResult{}, fmt.Errorf("no prometheus data sources matched for status sync")
	}

	now := time.Now()
	clusterCodes := taskSectionStringSet(sourceConfig, "cluster_codes")
	cacheTTL := time.Duration(taskSectionInt(sinkConfig, "ttl_seconds", 120)) * time.Second
	if cacheTTL < 30*time.Second {
		cacheTTL = 30 * time.Second
	}
	var clusters int
	var targets int64
	for _, dataSource := range dataSources {
		dataSourceClusters := 0
		var dataSourceTargets int64
		for _, cluster := range dataSource.Clusters {
			if len(clusterCodes) > 0 {
				if _, ok := clusterCodes[cluster.Code]; !ok {
					continue
				}
			}
			queryText := taskSectionString(queryConfig, "template", "")
			query := queryText
			if strings.TrimSpace(query) == "" {
				query = prometheusClusterQuery(dataSource.Config, cluster.Code)
			} else {
				query = renderMetricQueryWithVariables(query, map[string]string{
					"cluster":       cluster.Code,
					"cluster_label": configString(dataSource.Config, "cluster_label", "cluster"),
				})
			}
			if strings.TrimSpace(query) == "" {
				return taskRunResult{}, fmt.Errorf("%s: datasource discovery query is not configured", cluster.Code)
			}
			result, err := queryPrometheus(ctx, dataSource, query)
			if err != nil {
				checkedAt := time.Now()
				_ = database.DB.Model(&models.DataSource{}).Where("id = ?", dataSource.ID).Updates(map[string]any{
					"status": "unhealthy", "last_checked_at": checkedAt, "last_check_message": truncateTaskMessage(err.Error()),
				}).Error
				return taskRunResult{}, fmt.Errorf("%s: %w", cluster.Code, err)
			}
			statusCounts := map[string]int64{"online": 0, "stale": 0, "offline": 0}
			for _, item := range result.Data.Result {
				status := observedTargetStatus(sampleValue(item), sampleTimestamp(item), now, 300*time.Second, 900*time.Second)
				statusCounts[status]++
			}
			total := statusCounts["online"] + statusCounts["stale"] + statusCounts["offline"]
			targets += total
			dataSourceTargets += total
			summary := map[string]any{
				"cluster_id":    cluster.ID,
				"source":        "scheduled",
				"observed_at":   now,
				"status_counts": clusterStatusCounts(statusCounts),
				"metrics": map[string]any{
					"target_count": total,
					"query":        query,
				},
				"sink": map[string]any{
					"kind":        taskSectionString(sinkConfig, "kind", "cache"),
					"target":      taskSectionString(sinkConfig, "target", "cluster_summary"),
					"ttl_seconds": taskSectionInt(sinkConfig, "ttl_seconds", 120),
				},
			}
			_ = cache.SetJSON(ctx, cache.ClusterSummaryKey(cluster.ID), summary, cacheTTL)
			clusters++
			dataSourceClusters++
		}
		checkedAt := time.Now()
		message := fmt.Sprintf("scheduled status sync: clusters=%d targets=%d", dataSourceClusters, dataSourceTargets)
		if err := database.DB.Model(&models.DataSource{}).Where("id = ?", dataSource.ID).Updates(map[string]any{
			"status": "healthy", "last_checked_at": checkedAt, "last_check_message": message,
		}).Error; err != nil {
			return taskRunResult{}, err
		}
	}
	return taskRunResult{Message: fmt.Sprintf("synced %d clusters, %d targets, ttl=%s", clusters, targets, cacheTTL)}, nil
}
