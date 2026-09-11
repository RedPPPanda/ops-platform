package api

import (
	"net/http"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

// queryMonitoringInstantFromDatabase serves the canonical latest-value read
// model populated by scheduled collectors. It deliberately has no Prometheus
// fallback: stale or missing projections must remain visible to consumers.
func queryMonitoringInstantFromDatabase(c *gin.Context, dataSource models.DataSource, clusterID *uint, nodeID *uint, variableKey string, renderedQuery string) {
	cachePolicy := monitoringQueryCachePolicyFromRequest(c, 30*time.Second)
	cacheKey := cache.MonitoringInstantKey(dataSource.ID, monitoringRangeScope(clusterID, nodeID), monitoringRangeQueryHash("database:platform_variable:"+variableKey), "")
	if cachePolicy.Enabled {
		var cached MonitoringInstantResponse
		if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err == nil && ok && !monitoringResponseStale(cached.FreshUntil) {
			cached.CacheKey = cacheKey
			cached.CacheHit = true
			c.JSON(http.StatusOK, cached)
			return
		}
	}

	response, err := buildPlatformVariableInstantResponse(dataSource.ID, clusterID, nodeID, variableKey, renderedQuery, time.Now())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load monitoring latest read model failed"})
		return
	}
	response.CacheKey = cacheKey
	cachedAt := time.Now()
	response.CachedAt = &cachedAt
	response.FreshUntil = timePointer(cachedAt.Add(cachePolicy.FreshTTL))
	if cachePolicy.Enabled {
		if err := cache.SetJSON(c.Request.Context(), cacheKey, response, cachePolicy.StoreTTL); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "cache monitoring latest failed"})
			return
		}
	}
	c.JSON(http.StatusOK, response)
}

func buildPlatformVariableInstantResponse(dataSourceID uint, clusterID *uint, nodeID *uint, variableKey string, renderedQuery string, now time.Time) (MonitoringInstantResponse, error) {
	response := MonitoringInstantResponse{DataSourceID: dataSourceID, ClusterID: clusterID, NodeID: nodeID, RenderedQuery: renderedQuery, ResultType: "vector", Samples: []MonitoringInstantSample{}, Status: "normal"}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND key = ? AND enabled = ?", platformVariableDefinitionSource, variableKey, true).First(&variable).Error; err != nil {
		response.Status = "no_data"
		response.Message = "当前变量未配置数据库采样"
		return response, nil
	}
	query := database.DB.Where("variable_id = ? AND (expires_at IS NULL OR expires_at > ?)", variable.ID, now)
	if clusterID != nil {
		query = query.Where("cluster_id = ?", *clusterID)
	}
	if nodeID != nil {
		query = query.Where("node_id = ?", *nodeID)
	}
	var rows []models.PlatformVariableLatestSample
	if err := query.Order("observed_at ASC, id ASC").Find(&rows).Error; err != nil {
		return response, err
	}
	var newest *time.Time
	for _, row := range rows {
		if row.ValueNumber == nil {
			continue
		}
		observedAt := row.ObservedAt
		response.Samples = append(response.Samples, MonitoringInstantSample{Metric: monitoringStringLabels(row.Labels), Value: *row.ValueNumber, ObservedAt: &observedAt})
		if newest == nil || observedAt.After(*newest) {
			value := observedAt
			newest = &value
		}
	}
	if len(response.Samples) == 0 {
		response.Status = "no_data"
		response.Message = "数据库中暂无该变量的当前采样"
		return response, nil
	}
	staleAfter := platformVariableFreshness(variable, "latest")
	if newest == nil || now.Sub(*newest) > staleAfter {
		response.Status = "stale"
		response.Message = "数据库当前采样已延迟"
	}
	return response, nil
}
