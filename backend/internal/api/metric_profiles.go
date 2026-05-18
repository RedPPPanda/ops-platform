package api

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type MetricProfileRequest struct {
	Name         string       `json:"name" binding:"required"`
	DataSourceID uint         `json:"data_source_id" binding:"required"`
	ScopeType    string       `json:"scope_type"`
	ClusterID    *uint        `json:"cluster_id"`
	NodeID       *uint        `json:"node_id"`
	Priority     int          `json:"priority"`
	Enabled      bool         `json:"enabled"`
	Config       models.JSONB `json:"config"`
	Description  string       `json:"description"`
}

type MetricProfilePreviewRequest struct {
	DataSourceID uint         `json:"data_source_id" binding:"required"`
	ClusterID    *uint        `json:"cluster_id"`
	NodeID       *uint        `json:"node_id"`
	Config       models.JSONB `json:"config"`
	Query        string       `json:"query" binding:"required"`
	Variables    models.JSONB `json:"variables"`
}

type MetricProfilePreviewSample struct {
	Metric     map[string]string `json:"metric"`
	Value      *float64          `json:"value"`
	ObservedAt *time.Time        `json:"observed_at"`
}

type MetricProfilePreviewResponse struct {
	DataSourceID  uint                         `json:"data_source_id"`
	RenderedQuery string                       `json:"rendered_query"`
	Variables     map[string]string            `json:"variables"`
	LabelMapping  map[string]string            `json:"label_mapping"`
	ResultType    string                       `json:"result_type"`
	ResultCount   int                          `json:"result_count"`
	Samples       []MetricProfilePreviewSample `json:"samples"`
	Status        string                       `json:"status"`
	Message       string                       `json:"message"`
}

func ListMetricProfiles(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.MetricProfile{}).Preload("DataSource").Preload("Cluster").Preload("Node")

	if dataSourceID := strings.TrimSpace(c.Query("data_source_id")); dataSourceID != "" {
		query = query.Where("data_source_id = ?", dataSourceID)
	}
	if scopeType := strings.TrimSpace(c.Query("scope_type")); scopeType != "" {
		query = query.Where("scope_type = ?", scopeType)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		query = query.Where("name ILIKE ?", "%"+keyword+"%")
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count metric profiles failed"})
		return
	}

	var items []models.MetricProfile
	if err := query.Order("priority ASC, id ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list metric profiles failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func CreateMetricProfile(c *gin.Context) {
	var req MetricProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	item, err := metricProfileFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := database.DB.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create metric profile failed"})
		return
	}

	c.JSON(http.StatusCreated, item)
}

func UpdateMetricProfile(c *gin.Context) {
	var existing models.MetricProfile
	if err := database.DB.Where("id = ?", c.Param("id")).First(&existing).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "metric profile not found"})
		return
	}

	var req MetricProfileRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	item, err := metricProfileFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.ID = existing.ID
	item.CreatedAt = existing.CreatedAt

	if err := database.DB.Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update metric profile failed"})
		return
	}

	c.JSON(http.StatusOK, item)
}

func DeleteMetricProfile(c *gin.Context) {
	var item models.MetricProfile
	if err := database.DB.Where("id = ?", c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "metric profile not found"})
		return
	}
	if err := database.DB.Delete(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete metric profile failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func PreviewMetricProfile(c *gin.Context) {
	var req MetricProfilePreviewRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	var dataSource models.DataSource
	if err := database.DB.Where("id = ?", req.DataSourceID).First(&dataSource).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "data source not found"})
		return
	}
	if dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported data source type"})
		return
	}

	config := mergeJSONB(dataSource.Config, ensureJSONB(req.Config))
	variables := metricPreviewVariables(req, config)
	renderedQuery := renderMetricQueryWithVariables(strings.TrimSpace(req.Query), variables)
	response := MetricProfilePreviewResponse{
		DataSourceID:  dataSource.ID,
		RenderedQuery: renderedQuery,
		Variables:     variables,
		LabelMapping:  metricLabelMapping(config),
		Status:        "normal",
		Samples:       []MetricProfilePreviewSample{},
	}
	if strings.TrimSpace(renderedQuery) == "" {
		response.Status = "error"
		response.Message = "query is empty"
		c.JSON(http.StatusOK, response)
		return
	}

	result, err := queryPrometheus(c.Request.Context(), dataSource, renderedQuery)
	if err != nil {
		response.Status = "error"
		response.Message = err.Error()
		c.JSON(http.StatusOK, response)
		return
	}

	response.ResultType = result.Data.ResultType
	response.ResultCount = len(result.Data.Result)
	if len(result.Data.Result) == 0 {
		response.Status = "no_data"
		response.Message = "no data"
		c.JSON(http.StatusOK, response)
		return
	}

	limit := len(result.Data.Result)
	if limit > 20 {
		limit = 20
	}
	response.Samples = make([]MetricProfilePreviewSample, 0, limit)
	for _, item := range result.Data.Result[:limit] {
		value := prometheusSampleValue(item)
		response.Samples = append(response.Samples, MetricProfilePreviewSample{
			Metric:     item.Metric,
			Value:      &value,
			ObservedAt: prometheusSampleTimestamp(item),
		})
	}
	c.JSON(http.StatusOK, response)
}

func metricProfileFromRequest(req MetricProfileRequest) (models.MetricProfile, error) {
	scopeType := defaultString(req.ScopeType, "global")
	if scopeType != "global" && scopeType != "cluster" && scopeType != "node" {
		return models.MetricProfile{}, fmt.Errorf("invalid scope type")
	}
	if !dataSourceExists(req.DataSourceID) {
		return models.MetricProfile{}, fmt.Errorf("data source not found")
	}
	if scopeType == "cluster" && (req.ClusterID == nil || !clusterExists(*req.ClusterID)) {
		return models.MetricProfile{}, fmt.Errorf("cluster not found")
	}
	if scopeType == "node" && (req.NodeID == nil || !nodeExists(*req.NodeID)) {
		return models.MetricProfile{}, fmt.Errorf("node not found")
	}

	priority := req.Priority
	if priority == 0 {
		priority = 100
	}

	return models.MetricProfile{
		Name:         strings.TrimSpace(req.Name),
		DataSourceID: req.DataSourceID,
		ScopeType:    scopeType,
		ClusterID:    req.ClusterID,
		NodeID:       req.NodeID,
		Priority:     priority,
		Enabled:      req.Enabled,
		Config:       ensureJSONB(req.Config),
		Description:  strings.TrimSpace(req.Description),
	}, nil
}

func metricPreviewVariables(req MetricProfilePreviewRequest, config models.JSONB) map[string]string {
	variables := map[string]string{}
	for key, value := range configStringMap(configObjectFromJSONB(config, "variables")) {
		variables[key] = value
	}
	for key, value := range configStringMap(ensureJSONB(req.Variables)) {
		variables[key] = value
	}

	var cluster models.Cluster
	if req.ClusterID != nil && *req.ClusterID > 0 {
		if err := database.DB.Where("id = ?", *req.ClusterID).First(&cluster).Error; err == nil {
			variables["cluster"] = cluster.Code
			variables["cluster_code"] = cluster.Code
			variables["cluster_name"] = cluster.Name
			mergeMetricVariables(variables, cluster.Labels)
			mergeMetricVariables(variables, cluster.Metadata)
		}
	}

	var node models.Node
	if req.NodeID != nil && *req.NodeID > 0 {
		if err := database.DB.Preload("Cluster").Where("id = ?", *req.NodeID).First(&node).Error; err == nil {
			instance := firstNodeInstance(node)
			variables["node"] = node.Hostname
			variables["hostname"] = node.Hostname
			variables["instance"] = instance
			mergeMetricLabelAliasVariables(variables, config, node.Hostname, instance)
			mergeMetricVariables(variables, node.Labels)
			mergeMetricVariables(variables, node.Metadata)
			if variables["cluster"] == "" {
				variables["cluster"] = node.Cluster.Code
				variables["cluster_code"] = node.Cluster.Code
				variables["cluster_name"] = node.Cluster.Name
				mergeMetricVariables(variables, node.Cluster.Labels)
				mergeMetricVariables(variables, node.Cluster.Metadata)
			}
		}
	}

	return variables
}

func mergeMetricLabelAliasVariables(variables map[string]string, config models.JSONB, hostname string, instance string) {
	mapping := metricLabelMapping(config)
	for semantic, labelName := range mapping {
		switch semantic {
		case "node", "hostname":
			if labelName != "" {
				variables[labelName] = hostname
			}
		case "instance":
			if labelName != "" {
				variables[labelName] = instance
			}
		}
	}
}

func metricLabelMapping(config models.JSONB) map[string]string {
	result := map[string]string{
		"cluster":  metricLabelName(config, "cluster", "cluster"),
		"instance": metricLabelName(config, "instance", "instance"),
		"role":     metricLabelName(config, "role", "role"),
		"job":      metricLabelName(config, "job", "job"),
	}
	for key, value := range configStringMap(configObjectFromJSONB(config, "label_mapping")) {
		result[key] = value
	}
	return result
}

func configObjectFromJSONB(config models.JSONB, key string) models.JSONB {
	value, ok := config[key]
	if !ok || value == nil {
		return models.JSONB{}
	}
	switch typed := value.(type) {
	case map[string]any:
		return models.JSONB(typed)
	case models.JSONB:
		return typed
	default:
		return models.JSONB{}
	}
}

func configStringMap(config models.JSONB) map[string]string {
	result := map[string]string{}
	for key, value := range config {
		if text, ok := value.(string); ok && strings.TrimSpace(key) != "" && strings.TrimSpace(text) != "" {
			result[strings.TrimSpace(key)] = strings.TrimSpace(text)
		}
	}
	return result
}

func mergeMetricVariables(variables map[string]string, values models.JSONB) {
	for key, value := range ensureJSONB(values) {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				variables[key] = strings.TrimSpace(typed)
			}
		case float64:
			variables[key] = fmt.Sprintf("%g", typed)
		case int:
			variables[key] = fmt.Sprintf("%d", typed)
		case int64:
			variables[key] = fmt.Sprintf("%d", typed)
		case uint:
			variables[key] = fmt.Sprintf("%d", typed)
		case bool:
			variables[key] = fmt.Sprintf("%t", typed)
		}
	}
}
