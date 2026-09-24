package api

import (
	"net/http"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func ListAlertRules(c *gin.Context) {
	if err := syncAlertRuleConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rule config failed"})
		return
	}
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.AlertRule{}).Preload("DataSource").Preload("Variable").Preload("Cluster").Preload("Node").
		Where("definition_source = ?", alertRuleDefinitionSource)

	if dataSourceID := strings.TrimSpace(c.Query("data_source_id")); dataSourceID != "" {
		query = query.Where("data_source_id = ?", dataSourceID)
	}
	if variableID := strings.TrimSpace(c.Query("variable_id")); variableID != "" {
		query = query.Where("variable_id = ?", variableID)
	}
	if ruleType := strings.TrimSpace(c.Query("rule_type")); ruleType != "" {
		query = query.Where("rule_type = ?", ruleType)
	}
	if scopeType := strings.TrimSpace(c.Query("scope_type")); scopeType != "" {
		query = query.Where("scope_type = ?", scopeType)
	}
	if severity := strings.TrimSpace(c.Query("severity")); severity != "" {
		query = query.Where("severity = ?", severity)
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

	c.JSON(http.StatusOK, gin.H{
		"items":         items,
		"total":         total,
		"page":          page,
		"page_size":     pageSize,
		"config_status": configStatusForDir("alert rule", alertRuleConfigDir),
	})
}

func CreateAlertRule(c *gin.Context) {
	if err := syncAlertRuleConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rule config failed"})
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
	requestedEnabled := item.Enabled
	item.DefinitionSource = alertRuleDefinitionSource
	item.DefinitionKey = alertRuleConfigKey(item.Key, 0)
	if item.DefinitionKey == "" || item.DefinitionKey == "alert-rule-0" {
		item.DefinitionKey = alertRuleConfigKey(item.Name, 0)
	}
	var existingCount int64
	if err := database.DB.Model(&models.AlertRule{}).Where("definition_source = ? AND definition_key = ?", alertRuleDefinitionSource, item.DefinitionKey).Count(&existingCount).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "check alert rule config failed"})
		return
	}
	if existingCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "alert rule config key already exists"})
		return
	}
	if err := database.DB.Select("*").Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create alert rule failed"})
		return
	}
	if !requestedEnabled {
		item.Enabled = false
		_ = database.DB.Model(&item).Update("enabled", false).Error
	}
	if item.DefinitionKey == "" || item.DefinitionKey == "alert-rule-0" {
		item.DefinitionKey = alertRuleConfigKey(item.Name, item.ID)
		_ = database.DB.Model(&item).Updates(map[string]any{"definition_source": alertRuleDefinitionSource, "definition_key": item.DefinitionKey}).Error
	}
	if err := writeAlertRuleConfigFile(item); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write alert rule config failed"})
		return
	}

	c.JSON(http.StatusCreated, item)
}

func UpdateAlertRule(c *gin.Context) {
	if err := syncAlertRuleConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rule config failed"})
		return
	}
	var existing models.AlertRule
	if err := database.DB.Where("definition_source = ? AND id = ?", alertRuleDefinitionSource, c.Param("id")).First(&existing).Error; err != nil {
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
	item.CreatedAt = existing.CreatedAt
	item.DefinitionSource = alertRuleDefinitionSource
	item.DefinitionKey = defaultString(existing.DefinitionKey, alertRuleConfigKey(item.Key, item.ID))
	if err := database.DB.Session(&gorm.Session{FullSaveAssociations: false}).Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update alert rule failed"})
		return
	}
	if err := writeAlertRuleConfigFile(item); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write alert rule config failed"})
		return
	}

	c.JSON(http.StatusOK, item)
}

func DeleteAlertRule(c *gin.Context) {
	if err := syncAlertRuleConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert rule config failed"})
		return
	}
	var item models.AlertRule
	if err := database.DB.Where("definition_source = ? AND id = ?", alertRuleDefinitionSource, c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert rule not found"})
		return
	}
	if err := deleteAlertRuleConfigFile(item.DefinitionKey); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete alert rule config failed"})
		return
	}
	if err := database.DB.Delete(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete alert rule failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}
