package api

import (
	"net/http"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func ListMetricTemplateBindings(c *gin.Context) {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.MetricTemplateBinding{}).Preload("Template").Preload("Cluster").Preload("Node").
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_template_bindings.definition_source = ? AND metric_templates.definition_source = ?", metricTemplateBindingDefinitionSource, metricTemplateDefinitionSource)
	if templateType := strings.TrimSpace(c.Query("type")); templateType != "" {
		query = query.Where("metric_templates.type = ?", templateType)
	}
	if targetType := strings.TrimSpace(c.Query("target_type")); targetType != "" {
		query = query.Where("target_type = ?", targetType)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count metric template bindings failed"})
		return
	}

	var items []models.MetricTemplateBinding
	if err := query.Order("priority ASC, id ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list metric template bindings failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"items":         items,
		"total":         total,
		"page":          page,
		"page_size":     pageSize,
		"config_status": configStatusForDir("metric template binding", metricTemplateBindingConfigDir),
	})
}

func CreateMetricTemplateBinding(c *gin.Context) {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	var req MetricTemplateBindingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item, err := metricTemplateBindingFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.DefinitionSource = metricTemplateBindingDefinitionSource
	item.DefinitionKey = metricTemplateBindingConfigKey(item)
	if err := database.DB.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create metric template binding failed"})
		return
	}
	if item.DefinitionKey == "" {
		item.DefinitionKey = metricTemplateBindingConfigKey(item)
		_ = database.DB.Model(&item).Updates(map[string]any{"definition_source": metricTemplateBindingDefinitionSource, "definition_key": item.DefinitionKey}).Error
	}
	if err := writeMetricTemplateBindingConfigFile(item); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write metric template binding config failed"})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func UpdateMetricTemplateBinding(c *gin.Context) {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	var existing models.MetricTemplateBinding
	if err := database.DB.Where("definition_source = ? AND id = ?", metricTemplateBindingDefinitionSource, c.Param("id")).First(&existing).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "metric template binding not found"})
		return
	}

	var req MetricTemplateBindingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item, err := metricTemplateBindingFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.ID = existing.ID
	item.CreatedAt = existing.CreatedAt
	item.DefinitionSource = metricTemplateBindingDefinitionSource
	item.DefinitionKey = defaultString(existing.DefinitionKey, metricTemplateBindingConfigKey(item))
	if err := database.DB.Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update metric template binding failed"})
		return
	}
	if err := writeMetricTemplateBindingConfigFile(item); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write metric template binding config failed"})
		return
	}
	c.JSON(http.StatusOK, item)
}

func DeleteMetricTemplateBinding(c *gin.Context) {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	var item models.MetricTemplateBinding
	if err := database.DB.Where("definition_source = ? AND id = ?", metricTemplateBindingDefinitionSource, c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "metric template binding not found"})
		return
	}
	if err := deleteMetricTemplateBindingConfigFile(item.DefinitionKey); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete metric template binding config failed"})
		return
	}
	if err := database.DB.Delete(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete metric template binding failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}
