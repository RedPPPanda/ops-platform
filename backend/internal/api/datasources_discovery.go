package api

import (
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func SyncDataSourceStatus(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var dataSource models.DataSource
	if err := database.DB.Preload("Clusters").Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}
	if dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported data source type"})
		return
	}
	if len(dataSource.Clusters) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "data source has no bound clusters"})
		return
	}

	result := DataSourceSyncResult{DataSourceID: dataSource.ID}
	now := time.Now()

	for _, cluster := range dataSource.Clusters {
		config := ensureJSONB(dataSource.Config)
		query := prometheusClusterQuery(config, cluster.Code)
		if strings.TrimSpace(query) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "datasource discovery query is not configured", "cluster": cluster.Code})
			return
		}
		queryResult, err := queryPrometheus(c.Request.Context(), dataSource, query)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "cluster": cluster.Code})
			return
		}

		staleAfter, offlineAfter := freshnessDurations(config)
		statusCounts := map[string]int64{"online": 0, "stale": 0, "offline": 0}
		for _, item := range queryResult.Data.Result {
			status := observedTargetStatus(prometheusSampleValue(item), prometheusSampleTimestamp(item), now, staleAfter, offlineAfter)
			statusCounts[status]++
		}

		counts := clusterStatusCounts(statusCounts)
		total := statusCounts["online"] + statusCounts["stale"] + statusCounts["offline"]
		ttl := monitoringConfigCacheTTL(config, 120)
		summary := ClusterStatusSummary{
			ClusterID:    cluster.ID,
			Source:       "prometheus",
			ObservedAt:   &now,
			StatusCounts: counts,
			Metrics: models.JSONB{
				"target_count":          total,
				"query":                 query,
				"stale_after_seconds":   int(staleAfter.Seconds()),
				"offline_after_seconds": int(offlineAfter.Seconds()),
			},
		}
		if err := cache.SetJSON(c.Request.Context(), cache.ClusterSummaryKey(cluster.ID), summary, ttl); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "cache cluster summary failed"})
			return
		}

		result.Clusters = append(result.Clusters, struct {
			ClusterID    uint                 `json:"cluster_id"`
			Code         string               `json:"code"`
			Online       int64                `json:"online"`
			Stale        int64                `json:"stale"`
			Offline      int64                `json:"offline"`
			Total        int64                `json:"total"`
			StatusCounts []ClusterStatusCount `json:"status_counts"`
		}{
			ClusterID:    cluster.ID,
			Code:         cluster.Code,
			Online:       statusCounts["online"],
			Stale:        statusCounts["stale"],
			Offline:      statusCounts["offline"],
			Total:        total,
			StatusCounts: counts,
		})
	}

	c.JSON(http.StatusOK, result)
}

func DiscoverDataSourceNodes(c *gin.Context) {
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var dataSource models.DataSource
	if err := database.DB.Preload("Clusters").Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, c.Param("id")).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "data source not found"})
		return
	}
	if dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported data source type"})
		return
	}
	if len(dataSource.Clusters) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "data source has no bound clusters"})
		return
	}

	result := DataSourceDiscoverResult{DataSourceID: dataSource.ID}
	now := time.Now()

	for _, cluster := range dataSource.Clusters {
		config := ensureJSONB(dataSource.Config)
		query := prometheusClusterQuery(config, cluster.Code)
		if strings.TrimSpace(query) == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "datasource discovery query is not configured", "cluster": cluster.Code})
			return
		}
		queryResult, err := queryPrometheus(c.Request.Context(), dataSource, query)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{"error": err.Error(), "cluster": cluster.Code})
			return
		}

		staleAfter, offlineAfter := freshnessDurations(config)
		discovered := aggregatePrometheusNodes(config, queryResult.Data.Result, now, staleAfter, offlineAfter)
		var created int64
		var updated int64

		ttl := monitoringConfigCacheTTL(config, 120)
		err = database.DB.Transaction(func(tx *gorm.DB) error {
			for _, item := range discovered {
				node, isCreated, err := upsertDiscoveredNode(tx, cluster.ID, item, now)
				if err != nil {
					return err
				}
				if isCreated {
					created++
				} else {
					updated++
				}

				snapshot := NodeStatusSnapshot{
					NodeID:     node.ID,
					ClusterID:  cluster.ID,
					Hostname:   node.Hostname,
					Status:     node.Status,
					Source:     "prometheus",
					ObservedAt: item.ObservedAt,
					Metrics: models.JSONB{
						"exporter_count":        len(item.ExporterSet),
						"instances":             item.Instances,
						"last_value":            item.LastValue,
						"stale_after_seconds":   int(staleAfter.Seconds()),
						"offline_after_seconds": int(offlineAfter.Seconds()),
					},
				}
				if err := cache.SetJSON(c.Request.Context(), cache.NodeStatusKey(node.ID), snapshot, ttl); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "discover nodes failed", "detail": err.Error()})
			return
		}

		result.Clusters = append(result.Clusters, struct {
			ClusterID uint   `json:"cluster_id"`
			Code      string `json:"code"`
			Created   int64  `json:"created"`
			Updated   int64  `json:"updated"`
			Total     int64  `json:"total"`
		}{
			ClusterID: cluster.ID,
			Code:      cluster.Code,
			Created:   created,
			Updated:   updated,
			Total:     int64(len(discovered)),
		})
	}

	c.JSON(http.StatusOK, result)
}
