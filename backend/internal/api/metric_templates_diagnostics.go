package api

import (
	"net/http"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func DiagnoseMetricTemplate(c *gin.Context) {
	if err := syncMetricTemplateConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	var req DiagnoseMetricTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	var template models.MetricTemplate
	if err := database.DB.Where("definition_source = ? AND id = ?", metricTemplateDefinitionSource, req.TemplateID).First(&template).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "metric template not found"})
		return
	}

	panel, ok := metricTemplatePanelByKey(template.Config, req.PanelKey)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "template panel not found"})
		return
	}

	scope := strings.TrimSpace(req.Scope)
	if scope == "" {
		if req.NodeID != nil && *req.NodeID > 0 {
			scope = "node"
		} else {
			scope = "cluster"
		}
	}

	var dataSource models.DataSource
	var config models.JSONB
	var clusterID *uint
	var nodeID *uint
	var err error
	if scope == "node" {
		if req.NodeID == nil || *req.NodeID == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "node_id is required for node scope"})
			return
		}
		var node models.Node
		if err := database.DB.Preload("Cluster").Where("id = ?", *req.NodeID).First(&node).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "node not found"})
			return
		}
		var found bool
		dataSource, config, found, err = nodeMonitoringDataSource(node)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "load node monitoring data source failed"})
			return
		}
		if !found {
			c.JSON(http.StatusBadRequest, gin.H{"error": "node monitoring data source not found"})
			return
		}
		cid := node.ClusterID
		nid := node.ID
		clusterID = &cid
		nodeID = &nid
	} else {
		if req.ClusterID == nil || *req.ClusterID == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "cluster_id is required for cluster scope"})
			return
		}
		var cluster models.Cluster
		if err := database.DB.Where("id = ?", *req.ClusterID).First(&cluster).Error; err != nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
			return
		}
		var found bool
		dataSource, config, found, err = clusterMonitoringDataSource(cluster)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster monitoring data source failed"})
			return
		}
		if !found {
			c.JSON(http.StatusBadRequest, gin.H{"error": "cluster monitoring data source not found"})
			return
		}
		cid := cluster.ID
		clusterID = &cid
	}

	rawQuery := panel.Query
	if scope == "node" && strings.TrimSpace(panel.NodeQuery) != "" {
		rawQuery = panel.NodeQuery
	}
	if strings.TrimSpace(rawQuery) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "panel query is empty"})
		return
	}

	variables := monitoringRangeVariables(clusterID, nodeID, config)
	renderedQuery := renderMetricQueryWithVariables(rawQuery, variables)
	response := DiagnoseMetricTemplateResponse{
		TemplateID:    template.ID,
		PanelKey:      panel.Key,
		PanelTitle:    panel.Title,
		Scope:         scope,
		DataSourceID:  dataSource.ID,
		DataSource:    dataSource.Name,
		RenderedQuery: renderedQuery,
		Status:        "normal",
		Samples:       []DiagnoseMetricTemplateSample{},
	}

	result, err := queryPrometheus(c.Request.Context(), dataSource, renderedQuery)
	response.ResultType = result.Data.ResultType
	if err != nil {
		response.Status = "error"
		response.Message = err.Error()
		c.JSON(http.StatusOK, response)
		return
	}

	response.SampleCount = len(result.Data.Result)
	if response.SampleCount == 0 {
		response.Status = "no_data"
		response.Message = "Prometheus 查询成功，但没有返回样本"
		c.JSON(http.StatusOK, response)
		return
	}

	for _, item := range result.Data.Result {
		observedAt := prometheusSampleTimestamp(item)
		if observedAt != nil && (response.LatestAt == nil || observedAt.After(*response.LatestAt)) {
			response.LatestAt = observedAt
		}
		if len(response.Samples) >= 5 {
			continue
		}
		response.Samples = append(response.Samples, DiagnoseMetricTemplateSample{
			Metric:     item.Metric,
			Value:      normalizeMetricValue(panel.Unit, prometheusSampleValue(item)),
			ObservedAt: observedAt,
		})
	}

	c.JSON(http.StatusOK, response)
}
