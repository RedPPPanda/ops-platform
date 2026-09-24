package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func GetClusterNodeTableMetrics(c *gin.Context) {
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", c.Param("id")).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	var nodes []models.Node
	nodeIDs := uniqueUint(parseUintList(c.Query("node_ids")))
	query := database.DB.Where("cluster_id = ?", cluster.ID).Order("hostname ASC")
	if len(nodeIDs) > 0 {
		query = query.Where("id IN ?", nodeIDs)
	}
	if err := query.Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load nodes failed"})
		return
	}
	if len(nodes) == 0 {
		c.JSON(http.StatusOK, NodeTableMetricsResponse{ClusterID: cluster.ID, Source: "database", Columns: []NodeTableMetricColumn{}, Rows: []NodeTableMetricRow{}})
		return
	}

	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node table monitoring data source failed"})
		return
	}
	columns, templateSource := nodeHealthTableColumns(cluster, nodes, config)
	if !ok || len(columns) == 0 {
		c.JSON(http.StatusOK, nodeTableEmptyResponse(cluster.ID, nodes, "none"))
		return
	}
	columns = appendNodeRunningJobsColumn(columns)

	cacheKey := cache.ClusterNodeTableMetricsKey(cluster.ID, nodeTableMetricsSignature(nodes, columns))
	var cached NodeTableMetricsResponse
	if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load node table metrics cache failed"})
		return
	} else if ok {
		cached.CacheKey = cacheKey
		cached.CacheHit = true
		if cached.Source == "" {
			cached.Source = "redis"
		}
		maybeRefreshNodeTableMetricsAhead(c.Request.Context(), cluster, nodes, dataSource, config, columns, templateSource, cacheKey, false)
		c.JSON(http.StatusOK, cached)
		return
	}

	response, ttl := buildNodeTableMetricsResponse(c.Request.Context(), cluster, nodes, dataSource, config, columns, templateSource, cacheKey)
	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, ttl); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache node table metrics failed"})
		return
	}
	maybeRefreshNodeTableMetricsAhead(c.Request.Context(), cluster, nodes, dataSource, config, columns, templateSource, cacheKey, true)

	c.JSON(http.StatusOK, response)
}

func buildNodeTableMetricsResponse(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSource models.DataSource, config models.JSONB, columns []metricPanelConfig, templateSource string, cacheKey string) (NodeTableMetricsResponse, time.Duration) {
	return buildNodeTableMetricsResponseWithLatest(ctx, cluster, nodes, dataSource, config, columns, templateSource, cacheKey, true)
}

func buildNodeTableMetricsResponseWithLatest(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSource models.DataSource, config models.JSONB, columns []metricPanelConfig, templateSource string, cacheKey string, useDatabaseLatest bool) (NodeTableMetricsResponse, time.Duration) {
	now := time.Now()
	response := NodeTableMetricsResponse{
		ClusterID: cluster.ID,
		Source:    defaultString(templateSource, "prometheus"),
		CacheKey:  cacheKey,
		Columns:   make([]NodeTableMetricColumn, 0, len(columns)),
		Rows:      nodeTableRows(nodes),
	}
	if useDatabaseLatest {
		response.Source = "database"
	}
	ttl := monitoringConfigCacheTTL(config, 60)

	rowIndex := make(map[string]int, len(nodes))
	for index, row := range response.Rows {
		rowIndex[row.Hostname] = index
	}
	nodeByHostname := make(map[string]models.Node, len(nodes))
	for _, node := range nodes {
		nodeByHostname[node.Hostname] = node
	}
	latestValues := map[string]map[uint]NodeTableMetricValue{}
	var latestValuesErr error
	if useDatabaseLatest {
		latestValues, latestValuesErr = loadNodeTableLatestValues(cluster.ID, nodes, columns, now)
	}
	instanceLabel := metricLabelName(config, "instance", "instance")
	nodeLabel := metricLabelName(config, "node", "node")

	for _, column := range columns {
		response.Columns = append(response.Columns, NodeTableMetricColumn{
			Key:          column.Key,
			Title:        column.Title,
			Unit:         column.Unit,
			Type:         defaultString(column.Type, "stat"),
			Category:     column.Category,
			DisplayOrder: column.DisplayOrder,
		})

		if column.Source == nodeTableRunningJobsColumnSource || column.Type == nodeTableRunningJobsColumnType {
			fillNodeTableRunningJobs(ctx, cluster, nodes, config, response.Rows, column.Key, now)
			continue
		}
		if latestValuesErr != nil {
			fillTableColumnError(response.Rows, column.Key, "读取数据库采样失败")
			continue
		}

		databaseValues := latestValues[column.VariableKey]
		for nodeID, item := range databaseValues {
			for index := range response.Rows {
				if response.Rows[index].NodeID == nodeID {
					response.Rows[index].Values[column.Key] = item
					break
				}
			}
		}
		if len(databaseValues) == len(nodes) {
			continue
		}
		if useDatabaseLatest {
			fillTableColumnNoData(response.Rows, column.Key, "数据库中暂无新鲜采样")
			continue
		}

		renderedQuery := renderMetricQueryForCluster(column.Query, cluster, "", "")
		if strings.TrimSpace(renderedQuery) == "" {
			fillTableColumnError(response.Rows, column.Key, "query is empty")
			continue
		}

		queryResult, err := queryPrometheus(ctx, dataSource, renderedQuery)
		if err != nil {
			fillTableColumnError(response.Rows, column.Key, err.Error())
			continue
		}

		for _, result := range queryResult.Data.Result {
			hostname := strings.TrimSpace(result.Metric[nodeLabel])
			if hostname == "" {
				hostname = hostnameFromInstance(result.Metric[instanceLabel])
			}
			if hostname == "" {
				continue
			}
			index, ok := rowIndex[hostname]
			if !ok {
				continue
			}
			if _, exists := response.Rows[index].Values[column.Key]; exists {
				continue
			}
			value := normalizeMetricValue(column.Unit, prometheusSampleValue(result))
			item := NodeTableMetricValue{
				Value:      &value,
				Status:     "normal",
				ObservedAt: prometheusSampleTimestamp(result),
			}
			if column.ValueLabel != "" {
				item.Text = strings.TrimSpace(result.Metric[column.ValueLabel])
			}
			if column.ValueLabel != "" {
				current := response.Rows[index].Values[column.Key]
				item.Text = appendUniqueText(current.Text, item.Text)
				if current.ObservedAt != nil && item.ObservedAt != nil && current.ObservedAt.After(*item.ObservedAt) {
					item.ObservedAt = current.ObservedAt
				}
			}
			response.Rows[index].Values[column.Key] = item
			if column.TTLSeconds > 0 {
				if node, ok := nodeByHostname[hostname]; ok {
					_ = cache.SetJSON(ctx, cache.ClusterNodeTableMetricValueKey(cluster.ID, node.ID, column.Key), item, time.Duration(column.TTLSeconds)*time.Second)
				}
			}
		}

		if column.TTLSeconds > 0 {
			for index, row := range response.Rows {
				if _, ok := row.Values[column.Key]; ok {
					continue
				}
				var cached NodeTableMetricValue
				if ok, err := cache.GetJSON(ctx, cache.ClusterNodeTableMetricValueKey(cluster.ID, row.NodeID, column.Key), &cached); err == nil && ok {
					if cached.Status == "" {
						cached.Status = "normal"
					}
					response.Rows[index].Values[column.Key] = cached
				}
			}
		}
	}
	for index := range response.Rows {
		response.Rows[index].HardwareHealth = hardwareHealthFromNodeTableRow(response.Rows[index], columns, latestValuesErr)
		row := response.Rows[index]
		for _, value := range row.Values {
			if value.ObservedAt != nil && (response.ObservedAt == nil || value.ObservedAt.After(*response.ObservedAt)) {
				response.ObservedAt = value.ObservedAt
			}
		}
	}

	return response, ttl
}

func fillTableColumnNoData(rows []NodeTableMetricRow, key string, message string) {
	for index := range rows {
		if _, exists := rows[index].Values[key]; exists {
			continue
		}
		rows[index].Values[key] = NodeTableMetricValue{Status: "no_data", Message: message}
	}
}

func loadNodeTableLatestValues(clusterID uint, nodes []models.Node, columns []metricPanelConfig, now time.Time) (map[string]map[uint]NodeTableMetricValue, error) {
	result := map[string]map[uint]NodeTableMetricValue{}
	variableKeys := make([]string, 0, len(columns))
	seenKeys := map[string]struct{}{}
	for _, column := range columns {
		key := strings.TrimSpace(column.VariableKey)
		if key == "" {
			continue
		}
		if _, exists := seenKeys[key]; exists {
			continue
		}
		seenKeys[key] = struct{}{}
		variableKeys = append(variableKeys, key)
	}
	if len(variableKeys) == 0 || len(nodes) == 0 {
		return result, nil
	}
	nodeIDs := make([]uint, 0, len(nodes))
	nodeIDByHostname := make(map[string]uint, len(nodes))
	for _, node := range nodes {
		nodeIDs = append(nodeIDs, node.ID)
		nodeIDByHostname[node.Hostname] = node.ID
	}
	var samples []models.PlatformVariableLatestSample
	if err := database.DB.Preload("Variable").
		Joins("JOIN platform_variables ON platform_variables.id = platform_variable_latest_samples.variable_id").
		Where("platform_variables.key IN ? AND platform_variable_latest_samples.cluster_id = ?", variableKeys, clusterID).
		Where("platform_variable_latest_samples.node_id IN ? OR platform_variable_latest_samples.subject_key IN ?", nodeIDs, mapStringKeysFromNodeMap(nodeIDByHostname)).
		Find(&samples).Error; err != nil {
		return result, err
	}
	for _, sample := range samples {
		key := strings.TrimSpace(sample.Variable.Key)
		if key == "" || !nodeTableLatestSampleFresh(sample, now) {
			continue
		}
		nodeID := uint(0)
		if sample.NodeID != nil {
			nodeID = *sample.NodeID
		}
		if nodeID == 0 {
			nodeID = nodeIDByHostname[strings.TrimSpace(sample.SubjectKey)]
		}
		if nodeID == 0 {
			continue
		}
		value := NodeTableMetricValue{Status: defaultString(sample.Status, "normal"), ObservedAt: &sample.ObservedAt}
		if sample.ValueNumber != nil {
			normalized := normalizeMetricValue(sample.Variable.Unit, *sample.ValueNumber)
			value.Value = &normalized
		}
		if sample.ValueString != "" {
			value.Text = sample.ValueString
		}
		if result[key] == nil {
			result[key] = map[uint]NodeTableMetricValue{}
		}
		result[key][nodeID] = value
	}
	return result, nil
}

func nodeTableLatestSampleFresh(sample models.PlatformVariableLatestSample, now time.Time) bool {
	staleAfter := platformVariableFreshness(sample.Variable, "latest")
	return !sample.ObservedAt.IsZero() && !sample.ObservedAt.Before(now.Add(-staleAfter))
}

func mapStringKeysFromNodeMap(values map[string]uint) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}

func appendUniqueText(current string, next string) string {
	current = strings.TrimSpace(current)
	next = strings.TrimSpace(next)
	if next == "" {
		return current
	}
	if current == "" {
		return next
	}
	parts := strings.Split(current, ",")
	for _, part := range parts {
		if strings.EqualFold(strings.TrimSpace(part), next) {
			return current
		}
	}
	return current + ", " + next
}

func maybeRefreshNodeTableMetricsAhead(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSource models.DataSource, config models.JSONB, columns []metricPanelConfig, templateSource string, cacheKey string, cacheMiss bool) {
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

		response, ttl := buildNodeTableMetricsResponse(ctx, cluster, nodes, dataSource, config, columns, templateSource, cacheKey)
		cachedAt := time.Now()
		response.ObservedAt = &cachedAt
		_ = cache.SetJSON(ctx, cacheKey, response, ttl)
	})
}
