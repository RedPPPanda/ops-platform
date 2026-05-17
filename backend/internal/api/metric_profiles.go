package api

import (
	"fmt"
	"net/http"
	"strings"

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
