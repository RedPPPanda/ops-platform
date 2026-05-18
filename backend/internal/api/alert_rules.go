package api

import (
	"fmt"
	"net/http"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type AlertRuleRequest struct {
	Name         string       `json:"name" binding:"required"`
	Key          string       `json:"key" binding:"required"`
	DataSourceID uint         `json:"data_source_id" binding:"required"`
	ScopeType    string       `json:"scope_type"`
	ClusterID    *uint        `json:"cluster_id"`
	NodeID       *uint        `json:"node_id"`
	Selector     models.JSONB `json:"selector"`
	Query        string       `json:"query" binding:"required"`
	Operator     string       `json:"operator"`
	Threshold    float64      `json:"threshold"`
	Severity     string       `json:"severity"`
	Unit         string       `json:"unit"`
	Limit        int          `json:"limit"`
	Priority     int          `json:"priority"`
	Enabled      bool         `json:"enabled"`
	Description  string       `json:"description"`
}

func ListAlertRules(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.AlertRule{}).Preload("DataSource").Preload("Cluster").Preload("Node")

	if dataSourceID := strings.TrimSpace(c.Query("data_source_id")); dataSourceID != "" {
		query = query.Where("data_source_id = ?", dataSourceID)
	}
	if scopeType := strings.TrimSpace(c.Query("scope_type")); scopeType != "" {
		query = query.Where("scope_type = ?", scopeType)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("name ILIKE ? OR key ILIKE ?", like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count alert rules failed"})
		return
	}

	var items []models.AlertRule
	if err := query.Order("priority ASC, id ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list alert rules failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func CreateAlertRule(c *gin.Context) {
	var req AlertRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	item, err := alertRuleFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := database.DB.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create alert rule failed"})
		return
	}

	c.JSON(http.StatusCreated, item)
}

func UpdateAlertRule(c *gin.Context) {
	var existing models.AlertRule
	if err := database.DB.Where("id = ?", c.Param("id")).First(&existing).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert rule not found"})
		return
	}

	var req AlertRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	item, err := alertRuleFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.ID = existing.ID
	if err := database.DB.Session(&gorm.Session{FullSaveAssociations: false}).Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update alert rule failed"})
		return
	}

	c.JSON(http.StatusOK, item)
}

func DeleteAlertRule(c *gin.Context) {
	var item models.AlertRule
	if err := database.DB.Where("id = ?", c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert rule not found"})
		return
	}
	if err := database.DB.Delete(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete alert rule failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func alertRuleFromRequest(req AlertRuleRequest) (models.AlertRule, error) {
	scopeType := defaultString(req.ScopeType, "global")
	if scopeType != "global" && scopeType != "cluster" && scopeType != "node" && scopeType != "label" {
		return models.AlertRule{}, fmt.Errorf("invalid scope type")
	}
	if !dataSourceExists(req.DataSourceID) {
		return models.AlertRule{}, fmt.Errorf("data source not found")
	}
	if scopeType == "cluster" && (req.ClusterID == nil || !clusterExists(*req.ClusterID)) {
		return models.AlertRule{}, fmt.Errorf("cluster not found")
	}
	if scopeType == "node" && (req.NodeID == nil || !nodeExists(*req.NodeID)) {
		return models.AlertRule{}, fmt.Errorf("node not found")
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	priority := req.Priority
	if priority <= 0 {
		priority = 100
	}

	return models.AlertRule{
		Name:         strings.TrimSpace(req.Name),
		Key:          strings.TrimSpace(req.Key),
		DataSourceID: req.DataSourceID,
		ScopeType:    scopeType,
		ClusterID:    req.ClusterID,
		NodeID:       req.NodeID,
		Selector:     ensureJSONB(req.Selector),
		Query:        strings.TrimSpace(req.Query),
		Operator:     defaultString(req.Operator, ">"),
		Threshold:    req.Threshold,
		Severity:     defaultString(req.Severity, "warning"),
		Unit:         strings.TrimSpace(req.Unit),
		Limit:        limit,
		Priority:     priority,
		Enabled:      req.Enabled,
		Description:  strings.TrimSpace(req.Description),
	}, nil
}
