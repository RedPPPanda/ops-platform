package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func queryMonitoringRangeFromDatabase(c *gin.Context, dataSource models.DataSource, clusterID *uint, nodeID *uint, variableKey string, renderedQuery string, startText string, endText string, stepText string) {
	start, startOK := parseArchiveTime(startText)
	end, endOK := parseArchiveTime(endText)
	if !startOK || !endOK || !end.After(start) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid monitoring time range"})
		return
	}
	cachePolicy := monitoringQueryCachePolicyFromRequest(c, monitoringRangeCacheTTL(startText, endText))
	cacheKey := cache.MonitoringRangeKey(dataSource.ID, monitoringRangeScope(clusterID, nodeID), monitoringRangeQueryHash("database:platform_variable:"+variableKey), startText, endText, stepText, "")
	if cachePolicy.Enabled {
		var cached MonitoringRangeResponse
		if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err == nil && ok && !monitoringResponseStale(cached.FreshUntil) {
			cached.CacheKey = cacheKey
			cached.CacheHit = true
			c.JSON(http.StatusOK, cached)
			return
		}
	}

	response, err := buildPlatformVariableRangeResponse(dataSource.ID, clusterID, nodeID, variableKey, renderedQuery, start, end, stepText)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load monitoring trend read model failed"})
		return
	}
	response.CacheKey = cacheKey
	cachedAt := time.Now()
	response.CachedAt = &cachedAt
	response.FreshUntil = timePointer(cachedAt.Add(cachePolicy.FreshTTL))
	if cachePolicy.Enabled {
		if err := cache.SetJSON(c.Request.Context(), cacheKey, response, cachePolicy.StoreTTL); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "cache monitoring trend failed"})
			return
		}
	}
	c.JSON(http.StatusOK, response)
}

func buildPlatformVariableRangeResponse(dataSourceID uint, clusterID *uint, nodeID *uint, variableKey string, renderedQuery string, start time.Time, end time.Time, stepText string) (MonitoringRangeResponse, error) {
	response := MonitoringRangeResponse{DataSourceID: dataSourceID, ClusterID: clusterID, NodeID: nodeID, RenderedQuery: renderedQuery, ResultType: "matrix", Series: []MonitoringRangeSeries{}, Status: "normal", RequestedFrom: &start, RequestedTo: &end}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND key = ? AND enabled = ?", platformVariableDefinitionSource, variableKey, true).First(&variable).Error; err != nil {
		response.Status = "no_data"
		response.Message = "趋势变量未配置数据库采样"
		return response, nil
	}
	query := database.DB.Where("variable_id = ? AND observed_at >= ? AND observed_at < ? AND value_number IS NOT NULL", variable.ID, start, end)
	if clusterID != nil {
		query = query.Where("cluster_id = ?", *clusterID)
	}
	if nodeID != nil {
		query = query.Where("node_id = ?", *nodeID)
	}
	var rows []models.PlatformVariableSample
	if err := query.Order("observed_at ASC, id ASC").Find(&rows).Error; err != nil {
		return response, err
	}
	step, err := time.ParseDuration(stepText)
	if err != nil || step <= 0 {
		step = time.Minute
	}
	type bucketValue struct {
		Sum   float64
		Count int
	}
	type rangeBuildSeries struct {
		Labels  map[string]string
		Buckets map[int64]*bucketValue
	}
	groups := map[string]*rangeBuildSeries{}
	var oldest *time.Time
	var newest *time.Time
	for _, row := range rows {
		if row.ValueNumber == nil {
			continue
		}
		labels := monitoringStringLabels(row.Labels)
		identity := monitoringLabelsIdentity(labels)
		group := groups[identity]
		if group == nil {
			group = &rangeBuildSeries{Labels: labels, Buckets: map[int64]*bucketValue{}}
			groups[identity] = group
		}
		bucket := monitoringRangeBucketTime(row.ObservedAt, start, step).UnixNano()
		value := group.Buckets[bucket]
		if value == nil {
			value = &bucketValue{}
			group.Buckets[bucket] = value
		}
		value.Sum += *row.ValueNumber
		value.Count++
		if newest == nil || row.ObservedAt.After(*newest) {
			observedAt := row.ObservedAt
			newest = &observedAt
		}
		if oldest == nil || row.ObservedAt.Before(*oldest) {
			observedAt := row.ObservedAt
			oldest = &observedAt
		}
	}
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		group := groups[key]
		bucketTimes := make([]int64, 0, len(group.Buckets))
		for bucket := range group.Buckets {
			bucketTimes = append(bucketTimes, bucket)
		}
		sort.Slice(bucketTimes, func(i, j int) bool { return bucketTimes[i] < bucketTimes[j] })
		series := MonitoringRangeSeries{Metric: group.Labels, Points: make([]MonitoringRangePoint, 0, len(bucketTimes))}
		for _, bucket := range bucketTimes {
			value := group.Buckets[bucket]
			series.Points = append(series.Points, MonitoringRangePoint{Timestamp: time.Unix(0, bucket), Value: value.Sum / float64(value.Count)})
		}
		response.Series = append(response.Series, series)
	}
	if len(response.Series) == 0 {
		response.Status = "no_data"
		response.Message = "数据库中暂无该时间段趋势采样"
		return response, nil
	}
	response.ActualFrom = oldest
	response.ActualTo = newest
	coverageTolerance := step
	refreshTolerance := platformVariableFreshness(variable, "history")
	if coverageTolerance < refreshTolerance {
		coverageTolerance = refreshTolerance
	}
	response.CoverageComplete = oldest != nil && !oldest.After(start.Add(coverageTolerance))
	if !response.CoverageComplete {
		response.Status = "partial"
		response.Message = "数据库仅覆盖所选时间范围的一部分"
	}
	if end.After(time.Now().Add(-10 * time.Minute)) {
		staleAfter := platformVariableFreshness(variable, "history")
		if newest == nil || time.Since(*newest) > staleAfter {
			response.Status = "stale"
			response.Message = "数据库趋势采样已延迟"
		}
	}
	return response, nil
}

func monitoringStringLabels(labels models.JSONB) map[string]string {
	result := make(map[string]string, len(labels))
	for key, value := range labels {
		result[key] = strings.TrimSpace(fmt.Sprint(value))
	}
	return result
}

func monitoringLabelsIdentity(labels map[string]string) string {
	encoded, _ := json.Marshal(labels)
	return string(encoded)
}

func timePointer(value time.Time) *time.Time { return &value }

func monitoringRangeBucketTime(observed time.Time, start time.Time, step time.Duration) time.Time {
	if step <= 0 || observed.Before(start) {
		return observed
	}
	return start.Add(observed.Sub(start) / step * step)
}

func platformVariableFreshness(variable models.PlatformVariable, mode string) time.Duration {
	intervalSeconds := variable.RefreshSeconds
	if policy, ok := configMap(variable.Config, "sample_policy"); ok {
		key := mode + "_interval_seconds"
		if configured := configInt(policy, key, 0); configured > 0 {
			intervalSeconds = configured
		} else if mode == "latest" {
			if _, explicitlyConfigured := policy["latest_enabled"]; !explicitlyConfigured {
				if historyInterval := configInt(policy, "history_interval_seconds", 0); historyInterval > 0 {
					intervalSeconds = historyInterval
				}
			}
		}
	}
	if intervalSeconds <= 0 {
		intervalSeconds = 60
	}
	staleAfter := time.Duration(intervalSeconds*3) * time.Second
	if staleAfter < 3*time.Minute {
		staleAfter = 3 * time.Minute
	}
	if configString(variable.Config, "runtime_type", "") == "node_health" && staleAfter < 15*time.Minute {
		staleAfter = 15 * time.Minute
	}
	return staleAfter
}
