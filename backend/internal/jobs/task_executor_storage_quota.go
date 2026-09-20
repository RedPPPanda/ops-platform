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

	"gorm.io/gorm/clause"
)

func archiveStorageQuotas(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	sourceConfig := taskSection(config, "source")
	queryConfig := taskSection(config, "query")
	sinkConfig := taskSection(config, "sink")
	policyConfig := taskSection(config, "policy")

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
		return taskRunResult{}, fmt.Errorf("no prometheus data sources matched for storage quota archive")
	}

	clusterCodes := taskSectionStringSet(sourceConfig, "cluster_codes")
	now := time.Now()
	cacheTTL := time.Duration(taskSectionInt(sinkConfig, "cache_ttl_seconds", 600)) * time.Second
	if cacheTTL < time.Minute {
		cacheTTL = time.Minute
	}

	var clusters int
	var rows int
	emptyClusters := make([]string, 0)
	for _, dataSource := range dataSources {
		for _, cluster := range dataSource.Clusters {
			if len(clusterCodes) > 0 {
				if _, ok := clusterCodes[cluster.Code]; !ok {
					continue
				}
			}
			items, err := collectStorageQuotaSamples(ctx, dataSource, cluster, queryConfig, now)
			if err != nil {
				return taskRunResult{}, fmt.Errorf("%s: %w", cluster.Code, err)
			}
			if len(items) == 0 {
				emptyClusters = append(emptyClusters, cluster.Code)
				clusters++
				continue
			}
			if err := upsertStorageQuotaSamples(items); err != nil {
				return taskRunResult{}, fmt.Errorf("%s: %w", cluster.Code, err)
			}
			warmStorageQuotaUserCache(ctx, items, cacheTTL)
			rows += len(items)
			clusters++
		}
	}

	if taskSectionBool(policyConfig, "cleanup_expired", true) {
		retention := time.Duration(taskSectionInt(policyConfig, "retention_seconds", 604800)) * time.Second
		batchSize := taskSectionInt(policyConfig, "cleanup_batch_size", 5000)
		if retention > 0 && batchSize > 0 {
			database.DB.Where("last_collected_at < ?", now.Add(-retention)).Limit(batchSize).Delete(&models.StorageQuotaSample{})
		}
	}
	message := fmt.Sprintf("archived storage quotas clusters=%d rows=%d cache_ttl=%s", clusters, rows, cacheTTL)
	if len(emptyClusters) > 0 {
		return taskRunResult{Message: message}, fmt.Errorf("storage quota source returned no rows for clusters: %s", strings.Join(emptyClusters, ","))
	}
	return taskRunResult{Message: message}, nil
}

func collectStorageQuotaSamples(ctx context.Context, dataSource models.DataSource, cluster models.Cluster, config models.JSONB, collectedAt time.Time) ([]models.StorageQuotaSample, error) {
	selector := fmt.Sprintf(`site="%s"`, escapePromLabelValue(cluster.Code))
	queries := map[string]string{
		"info":              storageQuotaMetricQuery(config, "info_metric", "cluster_ext_gpfs_api_quota_info", selector),
		"block_usage_bytes": storageQuotaMetricQuery(config, "block_usage_metric", "cluster_ext_gpfs_api_quota_block_usage_bytes", selector),
		"block_quota_bytes": storageQuotaMetricQuery(config, "block_quota_metric", "cluster_ext_gpfs_api_quota_block_quota_bytes", selector),
		"block_limit_bytes": storageQuotaMetricQuery(config, "block_limit_metric", "cluster_ext_gpfs_api_quota_block_limit_bytes", selector),
		"files_usage":       storageQuotaMetricQuery(config, "files_usage_metric", "cluster_ext_gpfs_api_quota_files_usage", selector),
		"files_quota":       storageQuotaMetricQuery(config, "files_quota_metric", "cluster_ext_gpfs_api_quota_files_quota", selector),
		"files_limit":       storageQuotaMetricQuery(config, "files_limit_metric", "cluster_ext_gpfs_api_quota_files_limit", selector),
	}

	rowMap := map[string]*models.StorageQuotaSample{}
	for key, query := range queries {
		result, err := queryPrometheus(ctx, dataSource, query)
		if err != nil {
			return nil, err
		}
		for _, sample := range result.Data.Result {
			row := storageQuotaSampleForMetric(rowMap, cluster, sample, collectedAt)
			value := sampleValue(sample)
			if observedAt := sampleTimestamp(sample); observedAt != nil && observedAt.After(row.ObservedAt) {
				row.ObservedAt = *observedAt
			}
			row.Values[key] = value
			switch key {
			case "block_usage_bytes":
				value = nonNegativeStorageQuotaValue(value)
				row.Values[key] = value
				row.BlockUsageBytes = &value
			case "block_quota_bytes":
				row.BlockQuotaBytes = &value
			case "block_limit_bytes":
				row.BlockLimitBytes = &value
			case "files_usage":
				value = nonNegativeStorageQuotaValue(value)
				row.Values[key] = value
				row.FilesUsage = &value
			case "files_quota":
				row.FilesQuota = &value
			case "files_limit":
				row.FilesLimit = &value
			}
		}
	}

	items := make([]models.StorageQuotaSample, 0, len(rowMap))
	logicalScopes := make(map[string]string, len(rowMap))
	for _, row := range rowMap {
		if normalized, ok := models.NormalizeStorageQuotaScope(row.QuotaScope); ok {
			row.QuotaScope = normalized
		}
		if err := models.ValidateStorageQuotaScope(row.QuotaScope, row.Fileset); err != nil {
			return nil, fmt.Errorf("quota identity filesystem=%q fileset=%q object_type=%q object_name=%q: %w", row.Filesystem, row.Fileset, row.ObjectType, row.ObjectName, err)
		}
		logicalKey := strings.Join([]string{fmt.Sprint(row.ClusterID), row.Filesystem, row.Fileset, row.ObjectType, row.ObjectName}, "\x00")
		if previousScope, exists := logicalScopes[logicalKey]; exists && previousScope != row.QuotaScope {
			return nil, fmt.Errorf("quota identity filesystem=%q fileset=%q object_type=%q object_name=%q returned multiple quota_scope values: %q and %q", row.Filesystem, row.Fileset, row.ObjectType, row.ObjectName, previousScope, row.QuotaScope)
		}
		logicalScopes[logicalKey] = row.QuotaScope
		row.BlockUsageRatio = ratioPtr(row.BlockUsageBytes, row.BlockLimitBytes)
		row.FilesUsageRatio = ratioPtr(row.FilesUsage, row.FilesLimit)
		items = append(items, *row)
	}
	return items, nil
}

func nonNegativeStorageQuotaValue(value float64) float64 {
	if value < 0 {
		return 0
	}
	return value
}

func storageQuotaMetricQuery(config models.JSONB, key string, fallback string, selector string) string {
	metric := taskSectionString(config, key, fallback)
	if strings.Contains(metric, "{") {
		return renderMetricQueryWithVariables(metric, map[string]string{"cluster": selectorValue(selector)})
	}
	return fmt.Sprintf("%s{%s}", metric, selector)
}

func selectorValue(selector string) string {
	const prefix = `site="`
	if strings.HasPrefix(selector, prefix) && strings.HasSuffix(selector, `"`) {
		return strings.TrimSuffix(strings.TrimPrefix(selector, prefix), `"`)
	}
	return selector
}

func storageQuotaSampleForMetric(rows map[string]*models.StorageQuotaSample, cluster models.Cluster, sample prometheusQueryResult, collectedAt time.Time) *models.StorageQuotaSample {
	filesystem := sample.Metric["filesystem"]
	fileset := sample.Metric["fileset"]
	quotaScope := strings.TrimSpace(sample.Metric["quota_scope"])
	if normalized, ok := models.NormalizeStorageQuotaScope(quotaScope); ok {
		quotaScope = normalized
	}
	objectType := storageQuotaDefaultString(sample.Metric["object_type"], "user")
	objectName := sample.Metric["object_name"]
	key := strings.Join([]string{fmt.Sprint(cluster.ID), quotaScope, filesystem, fileset, objectType, objectName}, "\x00")
	if row, ok := rows[key]; ok {
		return row
	}
	labels := labelsToJSONB(sample.Metric)
	row := &models.StorageQuotaSample{
		ClusterID:       cluster.ID,
		Filesystem:      filesystem,
		Fileset:         fileset,
		QuotaScope:      quotaScope,
		ObjectType:      objectType,
		ObjectName:      objectName,
		ObjectID:        storageQuotaDefaultString(sample.Metric["object_id"], sample.Metric["object"]),
		Labels:          labels,
		Values:          models.JSONB{},
		ObservedAt:      collectedAt,
		LastCollectedAt: collectedAt,
	}
	rows[key] = row
	return row
}

func upsertStorageQuotaSamples(items []models.StorageQuotaSample) error {
	return database.DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "cluster_id"},
			{Name: "filesystem"},
			{Name: "fileset"},
			{Name: "object_type"},
			{Name: "object_name"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"object_id",
			"quota_scope",
			"block_usage_bytes",
			"block_quota_bytes",
			"block_limit_bytes",
			"block_usage_ratio",
			"files_usage",
			"files_quota",
			"files_limit",
			"files_usage_ratio",
			"labels",
			"values",
			"observed_at",
			"last_collected_at",
			"updated_at",
		}),
	}).Create(&items).Error
}

func warmStorageQuotaUserCache(ctx context.Context, items []models.StorageQuotaSample, ttl time.Duration) {
	byUserAll := map[string][]models.StorageQuotaSample{}
	byUserCluster := map[string][]models.StorageQuotaSample{}
	for _, item := range items {
		if strings.TrimSpace(item.ObjectName) == "" {
			continue
		}
		byUserAll[item.ObjectName] = append(byUserAll[item.ObjectName], item)
		byUserCluster[fmt.Sprintf("%s\x00%d", item.ObjectName, item.ClusterID)] = append(byUserCluster[fmt.Sprintf("%s\x00%d", item.ObjectName, item.ClusterID)], item)
	}
	for username, rows := range byUserAll {
		_ = cache.SetJSON(ctx, cache.UserStorageQuotaKey(username, 0), storageQuotaCacheResponse(rows, "scheduled", cache.UserStorageQuotaKey(username, 0), false), ttl)
	}
	for key, rows := range byUserCluster {
		parts := strings.Split(key, "\x00")
		if len(parts) != 2 {
			continue
		}
		var clusterID uint
		if _, err := fmt.Sscanf(parts[1], "%d", &clusterID); err != nil || clusterID == 0 {
			continue
		}
		cacheKey := cache.UserStorageQuotaKey(parts[0], clusterID)
		_ = cache.SetJSON(ctx, cacheKey, storageQuotaCacheResponse(rows, "scheduled", cacheKey, false), ttl)
	}
}

func storageQuotaCacheResponse(items []models.StorageQuotaSample, source string, cacheKey string, cacheHit bool) map[string]any {
	rows := make([]map[string]any, 0, len(items))
	var cachedAt *time.Time
	now := time.Now()
	cachedAt = &now
	for _, item := range items {
		clusterCode := storageQuotaLabelString(item.Labels, "site")
		if clusterCode == "" {
			clusterCode = storageQuotaLabelString(item.Labels, "cluster")
		}
		rows = append(rows, map[string]any{
			"cluster_id":        item.ClusterID,
			"cluster_name":      clusterCode,
			"cluster_code":      clusterCode,
			"filesystem":        item.Filesystem,
			"fileset":           item.Fileset,
			"quota_scope":       item.QuotaScope,
			"object_name":       item.ObjectName,
			"object_id":         item.ObjectID,
			"block_usage_bytes": storageQuotaNonNegativePtr(item.BlockUsageBytes),
			"block_quota_bytes": item.BlockQuotaBytes,
			"block_limit_bytes": item.BlockLimitBytes,
			"block_usage_ratio": storageQuotaNonNegativePtr(item.BlockUsageRatio),
			"files_usage":       storageQuotaNonNegativePtr(item.FilesUsage),
			"files_quota":       item.FilesQuota,
			"files_limit":       item.FilesLimit,
			"files_usage_ratio": storageQuotaNonNegativePtr(item.FilesUsageRatio),
			"observed_at":       item.ObservedAt,
			"last_collected_at": item.LastCollectedAt,
		})
	}
	return map[string]any{
		"items":     rows,
		"total":     len(rows),
		"status":    storageQuotaDefaultString(storageQuotaStatus(rows), "normal"),
		"message":   "",
		"source":    source,
		"cache_key": cacheKey,
		"cache_hit": cacheHit,
		"cached_at": cachedAt,
	}
}

func storageQuotaNonNegativePtr(value *float64) *float64 {
	if value == nil || *value >= 0 {
		return value
	}
	zero := 0.0
	return &zero
}

func storageQuotaStatus(rows []map[string]any) string {
	if len(rows) == 0 {
		return "no_data"
	}
	return "normal"
}

func storageQuotaLabelString(labels models.JSONB, key string) string {
	if labels == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(labels[key]))
}

func storageQuotaDefaultString(value string, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func ratioPtr(numerator *float64, denominator *float64) *float64 {
	if numerator == nil || denominator == nil || *denominator == 0 {
		return nil
	}
	value := *numerator / *denominator
	return &value
}

func labelsToJSONB(labels map[string]string) models.JSONB {
	result := models.JSONB{}
	for key, value := range labels {
		result[key] = value
	}
	return result
}

func escapePromLabelValue(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, `\`, `\\`), `"`, `\"`)
}
