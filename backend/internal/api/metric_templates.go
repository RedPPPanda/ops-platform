package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type MetricTemplateRequest struct {
	Name        string       `json:"name" binding:"required"`
	Type        string       `json:"type" binding:"required"`
	Enabled     bool         `json:"enabled"`
	Config      models.JSONB `json:"config"`
	Description string       `json:"description"`
}

type MetricTemplateBindingRequest struct {
	TemplateKey  string       `json:"template_key" binding:"required"`
	TargetType   string       `json:"target_type"`
	ClusterCode  string       `json:"cluster_code"`
	NodeHostname string       `json:"node_hostname"`
	Role         string       `json:"role"`
	Selector     models.JSONB `json:"selector"`
	Priority     int          `json:"priority"`
	Enabled      bool         `json:"enabled"`
}

type ImportMonitoringTemplatesRequest struct {
	ClusterID       uint   `json:"cluster_id" binding:"required"`
	Source          string `json:"source"`
	ReplaceBindings bool   `json:"replace_bindings"`
}

type ImportMonitoringTemplatesResponse struct {
	ClusterID        uint     `json:"cluster_id"`
	CreatedTemplates int      `json:"created_templates"`
	CreatedBindings  int      `json:"created_bindings"`
	UpdatedBindings  int      `json:"updated_bindings"`
	DisabledBindings int      `json:"disabled_bindings"`
	SkippedTemplates int      `json:"skipped_templates"`
	TemplateIDs      []uint   `json:"template_ids"`
	Messages         []string `json:"messages"`
}

type MonitoringPanelGroup struct {
	Type        string                    `json:"type"`
	Title       string                    `json:"title"`
	Description string                    `json:"description"`
	Blocks      []MonitoringTemplateBlock `json:"blocks"`
}

type MonitoringTemplatePanel struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	Unit      string `json:"unit"`
	Query     string `json:"query"`
	NodeQuery string `json:"node_query"`
}

type MonitoringTemplateBlock map[string]any

type DiagnoseMetricTemplateRequest struct {
	TemplateID uint   `json:"template_id" binding:"required"`
	PanelKey   string `json:"panel_key" binding:"required"`
	ClusterID  *uint  `json:"cluster_id"`
	NodeID     *uint  `json:"node_id"`
	Scope      string `json:"scope"`
}

type DiagnoseMetricTemplateSample struct {
	Metric     map[string]string `json:"metric"`
	Value      float64           `json:"value"`
	ObservedAt *time.Time        `json:"observed_at"`
}

type DiagnoseMetricTemplateResponse struct {
	TemplateID    uint                           `json:"template_id"`
	PanelKey      string                         `json:"panel_key"`
	PanelTitle    string                         `json:"panel_title"`
	Scope         string                         `json:"scope"`
	DataSourceID  uint                           `json:"data_source_id"`
	DataSource    string                         `json:"data_source"`
	RenderedQuery string                         `json:"rendered_query"`
	ResultType    string                         `json:"result_type"`
	SampleCount   int                            `json:"sample_count"`
	Status        string                         `json:"status"`
	Message       string                         `json:"message"`
	LatestAt      *time.Time                     `json:"latest_at"`
	Samples       []DiagnoseMetricTemplateSample `json:"samples"`
}

func ListMetricTemplates(c *gin.Context) {
	if err := syncMetricTemplateConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.MetricTemplate{}).Where("definition_source = ?", metricTemplateDefinitionSource)
	if templateType := strings.TrimSpace(c.Query("type")); templateType != "" {
		query = query.Where("type = ?", templateType)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		query = query.Where("name ILIKE ?", "%"+keyword+"%")
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count metric templates failed"})
		return
	}

	var items []models.MetricTemplate
	if err := query.Order("type ASC, id ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list metric templates failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"items":         items,
		"total":         total,
		"page":          page,
		"page_size":     pageSize,
		"config_status": configStatusForDir("metric template", metricTemplateConfigDir),
	})
}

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

func ListMonitoringPanelGroups(c *gin.Context) {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	rawClusterID := strings.TrimSpace(c.Query("cluster_id"))
	if rawClusterID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster_id is required"})
		return
	}
	parsedClusterID, err := strconv.ParseUint(rawClusterID, 10, 64)
	if err != nil || parsedClusterID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid cluster_id"})
		return
	}
	clusterID := uint(parsedClusterID)

	var cluster models.Cluster
	if err := database.DB.Where("id = ?", clusterID).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	var nodes []models.Node
	if err := database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list cluster nodes failed"})
		return
	}

	templateGroups := monitoringPanelGroupsFromBindings(cluster, nodes)
	c.JSON(http.StatusOK, gin.H{"groups": templateGroups})
}

func ImportMonitoringTemplates(c *gin.Context) {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	var req ImportMonitoringTemplatesRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.ClusterID == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	var cluster models.Cluster
	if err := database.DB.Where("id = ?", req.ClusterID).First(&cluster).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "cluster not found"})
		return
	}

	response := ImportMonitoringTemplatesResponse{
		ClusterID:   cluster.ID,
		TemplateIDs: []uint{},
		Messages:    []string{},
	}

	items := []monitoringTemplateImportItem{}
	source := strings.TrimSpace(req.Source)
	if source != "" {
		fileItems, messages, ok := loadMonitoringTemplateImportItems(source, cluster)
		if ok {
			items = fileItems
			response.Messages = append(response.Messages, messages...)
		} else {
			response.Messages = append(response.Messages, "未找到监控模板配置文件，未导入任何模板："+source)
		}
		if len(items) > 0 {
			response.Messages = append(response.Messages, "已从配置文件导入监控模板")
		}
	} else {
		response.Messages = append(response.Messages, "未指定监控模板配置源，未导入任何模板")
	}

	tx := database.DB.Begin()
	if req.ReplaceBindings {
		result := tx.Model(&models.MetricTemplateBinding{}).
			Where("definition_source = ? AND target_type = ? AND cluster_id = ?", metricTemplateBindingDefinitionSource, "cluster", cluster.ID).
			Where("template_id IN (?)", tx.Model(&models.MetricTemplate{}).Select("id").Where("definition_source = ? AND type IN ?", metricTemplateDefinitionSource, monitoringAllTemplateTypes())).
			Update("enabled", false)
		if result.Error != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "disable old monitoring template bindings failed"})
			return
		}
		response.DisabledBindings = int(result.RowsAffected)
		if response.DisabledBindings > 0 {
			response.Messages = append(response.Messages, "已停用当前集群旧监控模板绑定")
		}
	}

	for _, item := range items {
		if isMonitoringPanelTemplateType(item.Type) || item.Type == "node_panel" {
			item.Config = monitoringConfigPreferBlocks(item.Config)
		}
		var template models.MetricTemplate
		err := tx.Where("definition_source = ? AND name = ? AND type = ?", metricTemplateDefinitionSource, item.Name, item.Type).First(&template).Error
		if err != nil {
			template = models.MetricTemplate{
				DefinitionSource: metricTemplateDefinitionSource,
				DefinitionKey:    metricTemplateConfigKey(item.Name, 0),
				Name:             item.Name,
				Type:             item.Type,
				Enabled:          true,
				Config:           item.Config,
				Description:      item.Description,
			}
			if err := tx.Create(&template).Error; err != nil {
				tx.Rollback()
				c.JSON(http.StatusInternalServerError, gin.H{"error": "create monitoring template failed"})
				return
			}
			response.CreatedTemplates += 1
		} else {
			template.DefinitionSource = metricTemplateDefinitionSource
			template.DefinitionKey = defaultString(template.DefinitionKey, metricTemplateConfigKey(item.Name, template.ID))
			template.Enabled = true
			template.Config = item.Config
			template.Description = item.Description
			if err := tx.Save(&template).Error; err != nil {
				tx.Rollback()
				c.JSON(http.StatusInternalServerError, gin.H{"error": "update monitoring template failed"})
				return
			}
			response.SkippedTemplates += 1
		}
		if template.DefinitionKey == "" || template.DefinitionKey == "metric-template-0" {
			template.DefinitionKey = metricTemplateConfigKey(template.Name, template.ID)
			_ = tx.Model(&template).Updates(map[string]any{"definition_source": metricTemplateDefinitionSource, "definition_key": template.DefinitionKey}).Error
		}
		if err := writeMetricTemplateConfigFile(template); err != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "write monitoring template config failed"})
			return
		}
		response.TemplateIDs = append(response.TemplateIDs, template.ID)

		var count int64
		if err := tx.Model(&models.MetricTemplateBinding{}).
			Where("definition_source = ? AND template_id = ? AND target_type = ? AND cluster_id = ?", metricTemplateBindingDefinitionSource, template.ID, "cluster", cluster.ID).
			Count(&count).Error; err != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "count monitoring template bindings failed"})
			return
		}
		if count > 0 {
			var binding models.MetricTemplateBinding
			if err := tx.Where("definition_source = ? AND template_id = ? AND target_type = ? AND cluster_id = ?", metricTemplateBindingDefinitionSource, template.ID, "cluster", cluster.ID).First(&binding).Error; err != nil {
				tx.Rollback()
				c.JSON(http.StatusInternalServerError, gin.H{"error": "load monitoring template binding failed"})
				return
			}
			binding.Enabled = true
			binding.Priority = item.Priority
			if binding.DefinitionKey == "" {
				binding.DefinitionKey = metricTemplateBindingConfigKey(binding)
			}
			if err := tx.Model(&binding).
				Updates(map[string]any{"enabled": true, "priority": item.Priority}).Error; err != nil {
				tx.Rollback()
				c.JSON(http.StatusInternalServerError, gin.H{"error": "update monitoring template binding failed"})
				return
			}
			if err := writeMetricTemplateBindingConfigFile(binding); err != nil {
				tx.Rollback()
				c.JSON(http.StatusInternalServerError, gin.H{"error": "write monitoring template binding config failed"})
				return
			}
			response.UpdatedBindings += 1
			continue
		}

		clusterID := cluster.ID
		binding := models.MetricTemplateBinding{
			DefinitionSource: metricTemplateBindingDefinitionSource,
			TemplateID:       template.ID,
			TargetType:       "cluster",
			ClusterID:        &clusterID,
			Selector:         models.JSONB{},
			Priority:         item.Priority,
			Enabled:          true,
		}
		binding.DefinitionKey = metricTemplateBindingConfigKey(binding)
		if err := tx.Create(&binding).Error; err != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "create monitoring template binding failed"})
			return
		}
		if err := writeMetricTemplateBindingConfigFile(binding); err != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "write monitoring template binding config failed"})
			return
		}
		response.CreatedBindings += 1
	}

	if err := tx.Commit().Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "commit monitoring template import failed"})
		return
	}
	c.JSON(http.StatusOK, response)
}

func CreateMetricTemplate(c *gin.Context) {
	if err := syncMetricTemplateConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	var req MetricTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	item := metricTemplateFromRequest(req)
	if item.Type == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "template type is required"})
		return
	}
	if err := validateMetricTemplateConfig(item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.DefinitionSource = metricTemplateDefinitionSource
	item.DefinitionKey = metricTemplateConfigKey(item.Name, 0)
	var existingCount int64
	if err := database.DB.Model(&models.MetricTemplate{}).Where("definition_source = ? AND definition_key = ?", metricTemplateDefinitionSource, item.DefinitionKey).Count(&existingCount).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "check metric template config failed"})
		return
	}
	if existingCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "metric template config key already exists"})
		return
	}
	if err := database.DB.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create metric template failed"})
		return
	}
	if item.DefinitionKey == "" || item.DefinitionKey == "metric-template-0" {
		item.DefinitionKey = metricTemplateConfigKey(item.Name, item.ID)
		_ = database.DB.Model(&item).Updates(map[string]any{"definition_source": metricTemplateDefinitionSource, "definition_key": item.DefinitionKey}).Error
	}
	if err := writeMetricTemplateConfigFile(item); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write metric template config failed"})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func UpdateMetricTemplate(c *gin.Context) {
	if err := syncMetricTemplateConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	var existing models.MetricTemplate
	if err := database.DB.Where("definition_source = ? AND id = ?", metricTemplateDefinitionSource, c.Param("id")).First(&existing).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "metric template not found"})
		return
	}

	var req MetricTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item := metricTemplateFromRequest(req)
	item.ID = existing.ID
	item.CreatedAt = existing.CreatedAt
	item.DefinitionSource = metricTemplateDefinitionSource
	item.DefinitionKey = defaultString(existing.DefinitionKey, metricTemplateConfigKey(item.Name, item.ID))
	if item.Type == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "template type is required"})
		return
	}
	if err := validateMetricTemplateConfig(item); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := database.DB.Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update metric template failed"})
		return
	}
	if err := writeMetricTemplateConfigFile(item); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write metric template config failed"})
		return
	}
	c.JSON(http.StatusOK, item)
}

func DeleteMetricTemplate(c *gin.Context) {
	if err := syncMetricTemplateConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load metric template config failed"})
		return
	}
	var item models.MetricTemplate
	if err := database.DB.Where("definition_source = ? AND id = ?", metricTemplateDefinitionSource, c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "metric template not found"})
		return
	}
	if err := deleteMetricTemplateConfigFile(item.DefinitionKey); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete metric template config failed"})
		return
	}
	tx := database.DB.Begin()
	if err := tx.Where("template_id = ?", item.ID).Delete(&models.MetricTemplateBinding{}).Error; err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete metric template bindings failed"})
		return
	}
	if err := tx.Delete(&item).Error; err != nil {
		tx.Rollback()
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete metric template failed"})
		return
	}
	tx.Commit()
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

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

type monitoringTemplateImportItem struct {
	Name        string
	Type        string
	Description string
	Priority    int
	Config      models.JSONB
}

type monitoringTemplateFile struct {
	Messages  []string                     `json:"messages"`
	Templates []monitoringTemplateFileItem `json:"templates"`
}

type monitoringTemplateFileItem struct {
	Name        string       `json:"name"`
	Type        string       `json:"type"`
	Description string       `json:"description"`
	Priority    int          `json:"priority"`
	Config      models.JSONB `json:"config"`
}

func loadMonitoringTemplateImportItems(source string, cluster models.Cluster) ([]monitoringTemplateImportItem, []string, bool) {
	path, ok := monitoringTemplateFilePath(source)
	if !ok {
		return nil, nil, false
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, false
	}
	var file monitoringTemplateFile
	if err := json.Unmarshal(content, &file); err != nil {
		return nil, nil, false
	}
	prefix := cluster.Code
	if prefix == "" {
		prefix = cluster.Name
	}
	items := make([]monitoringTemplateImportItem, 0, len(file.Templates))
	for _, template := range file.Templates {
		if strings.TrimSpace(template.Name) == "" || strings.TrimSpace(template.Type) == "" {
			continue
		}
		items = append(items, monitoringTemplateImportItem{
			Name:        renderMonitoringTemplateString(template.Name, prefix),
			Type:        strings.TrimSpace(template.Type),
			Description: renderMonitoringTemplateString(template.Description, prefix),
			Priority:    template.Priority,
			Config:      renderMonitoringTemplateConfig(template.Config, prefix),
		})
	}
	if len(items) == 0 {
		return nil, nil, false
	}
	return items, file.Messages, true
}

func monitoringTemplateFilePath(source string) (string, bool) {
	filename := strings.TrimSpace(source) + ".json"
	for _, base := range []string{
		filepath.Join("configs", "monitoring-templates"),
		filepath.Join("..", "configs", "monitoring-templates"),
		filepath.Join("/root/ops-platform", "configs", "monitoring-templates"),
	} {
		path := filepath.Join(base, filename)
		if _, err := os.Stat(path); err == nil {
			return path, true
		}
	}
	return "", false
}

func renderMonitoringTemplateConfig(config models.JSONB, prefix string) models.JSONB {
	result := models.JSONB{}
	for key, value := range config {
		result[key] = renderMonitoringTemplateValue(value, prefix)
	}
	return result
}

func renderMonitoringTemplateValue(value any, prefix string) any {
	switch typed := value.(type) {
	case string:
		return renderMonitoringTemplateString(typed, prefix)
	case []any:
		result := make([]any, 0, len(typed))
		for _, item := range typed {
			result = append(result, renderMonitoringTemplateValue(item, prefix))
		}
		return result
	case map[string]any:
		result := map[string]any{}
		for key, item := range typed {
			result[key] = renderMonitoringTemplateValue(item, prefix)
		}
		return result
	case models.JSONB:
		return renderMonitoringTemplateConfig(typed, prefix)
	default:
		return value
	}
}

func renderMonitoringTemplateString(value string, prefix string) string {
	return strings.ReplaceAll(value, "{{prefix}}", prefix)
}

func monitoringPanelGroupsFromBindings(cluster models.Cluster, nodes []models.Node) []MonitoringPanelGroup {
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		return []MonitoringPanelGroup{}
	}
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Preload("Template").
		Where("metric_template_bindings.enabled = ?", true).
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_template_bindings.definition_source = ? AND metric_templates.definition_source = ? AND metric_templates.enabled = ? AND metric_templates.type IN ?", metricTemplateBindingDefinitionSource, metricTemplateDefinitionSource, true, monitoringPanelTemplateTypes()).
		Order("metric_template_bindings.priority ASC, metric_template_bindings.id ASC").
		Find(&bindings).Error; err != nil {
		return []MonitoringPanelGroup{}
	}

	groups := []MonitoringPanelGroup{}
	for _, binding := range bindings {
		if !metricTemplateBindingMatches(binding, cluster, nodes) {
			continue
		}

		group := MonitoringPanelGroup{
			Type:        binding.Template.Type,
			Title:       monitoringPanelGroupTitle(binding.Template.Type),
			Description: binding.Template.Description,
			Blocks:      monitoringTemplateBlocks(binding.Template.Config),
		}
		if title, ok := selectorString(binding.Template.Config, "title"); ok && title != "" {
			group.Title = title
		}
		if len(group.Blocks) == 0 {
			continue
		}
		groups = append(groups, group)
	}
	return groups
}

func monitoringPanelTemplateTypes() []string {
	return []string{"cluster_panel", "gpu_panel", "hardware_panel", "storage_panel", "job_panel", "user_panel", "custom"}
}

func isMonitoringPanelTemplateType(templateType string) bool {
	for _, item := range monitoringPanelTemplateTypes() {
		if item == templateType {
			return true
		}
	}
	return false
}

func monitoringAllTemplateTypes() []string {
	return append(monitoringPanelTemplateTypes(), "node_health_table", "node_panel")
}

func monitoringPanelGroupTitle(templateType string) string {
	switch templateType {
	case "cluster_panel":
		return "性能监控"
	case "gpu_panel":
		return "加速卡监控"
	case "hardware_panel":
		return "硬件监控"
	case "storage_panel":
		return "存储和文件系统监控"
	case "job_panel":
		return "作业调度监控"
	case "user_panel":
		return "用户监控"
	default:
		return "自定义监控"
	}
}

func monitoringTemplateBlocks(config models.JSONB) []MonitoringTemplateBlock {
	result := []MonitoringTemplateBlock{}
	seen := map[string]struct{}{}

	raw, ok := config["blocks"]
	if ok && raw != nil {
		if values, ok := raw.([]any); ok {
			result = make([]MonitoringTemplateBlock, 0, len(values))
			for index, value := range values {
				blockMap, ok := jsonMap(value)
				if !ok {
					continue
				}
				key, _ := blockMap["key"].(string)
				key = strings.TrimSpace(key)
				if key == "" {
					key = "block_" + strconv.Itoa(index+1)
				}
				if _, ok := seen[key]; ok {
					continue
				}
				seen[key] = struct{}{}
				block := MonitoringTemplateBlock{}
				for blockKey, blockValue := range blockMap {
					block[blockKey] = blockValue
				}
				block["key"] = key
				if _, ok := block["display_type"]; !ok {
					block["display_type"] = monitoringTemplateBlockDisplayType(block)
				}
				block = resolveMonitoringTemplateBlockVariable(block)
				block = resolveMonitoringTemplateBlockQueries(block)
				result = append(result, block)
			}
		}
	}
	return result
}

func resolveMonitoringTemplateBlockVariable(block MonitoringTemplateBlock) MonitoringTemplateBlock {
	panelMap := map[string]any{}
	for key, value := range block {
		panelMap[key] = value
	}
	resolved := resolveMetricPanelVariable(panelMap)
	next := MonitoringTemplateBlock{}
	for key, value := range resolved {
		next[key] = value
	}
	return next
}

func resolveMonitoringTemplateBlockQueries(block MonitoringTemplateBlock) MonitoringTemplateBlock {
	rawQueries, ok := block["queries"]
	if !ok || rawQueries == nil {
		return block
	}
	queryMap, ok := jsonMap(rawQueries)
	if !ok || len(queryMap) == 0 {
		return block
	}
	nextQueries := models.JSONB{}
	for key, rawQuery := range queryMap {
		if query, ok := rawQuery.(string); ok {
			nextQueries[key] = query
			continue
		}
		queryConfig, ok := jsonMap(rawQuery)
		if !ok {
			continue
		}
		resolved := resolveMetricPanelVariable(queryConfig)
		if query := strings.TrimSpace(stringFromMap(resolved, "query")); query != "" {
			nextQueries[key] = query
		}
	}
	if len(nextQueries) == 0 {
		return block
	}
	next := MonitoringTemplateBlock{}
	for key, value := range block {
		next[key] = value
	}
	next["queries"] = nextQueries
	return next
}

func monitoringConfigPreferBlocks(config models.JSONB) models.JSONB {
	next := models.JSONB{}
	for key, value := range config {
		next[key] = value
	}
	variableIndex := monitoringBlockVariableLookup()

	blocks := []any{}
	seen := map[string]struct{}{}

	if raw, ok := config["blocks"]; ok && raw != nil {
		if values, ok := raw.([]any); ok {
			blocks = make([]any, 0, len(values))
			for index, value := range values {
				blockMap, ok := jsonMap(value)
				if !ok {
					continue
				}
				key, _ := blockMap["key"].(string)
				if strings.TrimSpace(key) == "" {
					key = "block_" + strconv.Itoa(index+1)
				}
				if _, ok := seen[strings.TrimSpace(key)]; ok {
					continue
				}
				seen[strings.TrimSpace(key)] = struct{}{}
				block := MonitoringTemplateBlock{}
				for blockKey, blockValue := range blockMap {
					block[blockKey] = blockValue
				}
				block["key"] = strings.TrimSpace(key)
				if _, ok := block["display_type"]; !ok {
					block["display_type"] = monitoringTemplateBlockDisplayType(block)
				}
				block = monitoringBlockPreferPlatformVariable(block, variableIndex)
				blocks = append(blocks, block)
			}
		}
	}

	next["blocks"] = blocks
	if jobConfig, changed := monitoringJobConfigPreferPlatformVariables(next["job_monitoring"]); changed {
		next["job_monitoring"] = jobConfig
	}
	delete(next, "panels")
	delete(next, "trends")
	return next
}

type monitoringBlockVariableIndex struct {
	byBlockKey map[string]models.PlatformVariable
	byQuery    map[string]models.PlatformVariable
}

func monitoringBlockVariableLookup() monitoringBlockVariableIndex {
	index := monitoringBlockVariableIndex{
		byBlockKey: map[string]models.PlatformVariable{},
		byQuery:    map[string]models.PlatformVariable{},
	}
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return index
	}
	var variables []models.PlatformVariable
	if err := database.DB.
		Where("definition_source = ? AND enabled = ?", platformVariableDefinitionSource, true).
		Where("config->>'source_kind' = ? OR source_type = ?", "prometheus", "prometheus").
		Find(&variables).Error; err != nil {
		return index
	}
	for _, variable := range variables {
		if blockKey := configString(variable.Config, "block_key", ""); blockKey != "" {
			index.byBlockKey[blockKey] = variable
		}
		if field := configString(variable.Config, "field", ""); field != "" {
			index.byBlockKey[field] = variable
		}
		if query := normalizeQueryForLookup(configString(variable.Config, "query", "")); query != "" {
			index.byQuery[query] = variable
		}
	}
	return index
}

func monitoringBlockPreferPlatformVariable(block MonitoringTemplateBlock, index monitoringBlockVariableIndex) MonitoringTemplateBlock {
	if strings.TrimSpace(blockString(block, "variable_key")) != "" {
		return monitoringBlockRemoveVariableOwnedFields(block)
	}
	variable, ok := index.byBlockKey[blockString(block, "key")]
	if !ok {
		variable, ok = index.byQuery[normalizeQueryForLookup(blockString(block, "query"))]
	}
	if !ok {
		return block
	}
	next := MonitoringTemplateBlock{}
	for key, value := range block {
		next[key] = value
	}
	next["variable_key"] = variable.Key
	delete(next, "query")
	delete(next, "node_query")
	delete(next, "title")
	delete(next, "unit")
	return next
}

func monitoringBlockRemoveVariableOwnedFields(block MonitoringTemplateBlock) MonitoringTemplateBlock {
	next := MonitoringTemplateBlock{}
	for key, value := range block {
		next[key] = value
	}
	delete(next, "query")
	delete(next, "node_query")
	delete(next, "title")
	delete(next, "unit")
	return next
}

func monitoringJobConfigPreferPlatformVariables(raw any) (models.JSONB, bool) {
	jobConfig, ok := jsonMap(raw)
	if !ok {
		return nil, false
	}
	byKind := map[string]jobMonitoringQueryVariable{}
	byQuery := map[string]jobMonitoringQueryVariable{}
	for _, item := range jobMonitoringQueryVariables() {
		byKind[item.Kind] = item
		byQuery[normalizeQueryForLookup(item.Query)] = item
	}
	next := models.JSONB{}
	for key, value := range jobConfig {
		next[key] = value
	}
	rawQueries, ok := jobConfig["queries"].([]any)
	if !ok || len(rawQueries) == 0 {
		return next, false
	}
	changed := false
	queries := make([]any, 0, len(rawQueries))
	for _, rawQuery := range rawQueries {
		queryMap, ok := jsonMap(rawQuery)
		if !ok {
			continue
		}
		nextQuery := models.JSONB{}
		for key, value := range queryMap {
			nextQuery[key] = value
		}
		if strings.TrimSpace(stringFromMap(map[string]any(nextQuery), "variable_key")) == "" {
			variable, matched := byKind[stringFromMap(map[string]any(nextQuery), "kind")]
			if !matched {
				variable, matched = byQuery[normalizeQueryForLookup(stringFromMap(map[string]any(nextQuery), "query"))]
			}
			if matched {
				nextQuery["variable_key"] = variable.VariableKey
				changed = true
			}
		}
		if strings.TrimSpace(stringFromMap(map[string]any(nextQuery), "variable_key")) != "" {
			for _, key := range []string{"query", "title", "description"} {
				if _, exists := nextQuery[key]; exists {
					delete(nextQuery, key)
					changed = true
				}
			}
		}
		queries = append(queries, nextQuery)
	}
	if changed {
		next["queries"] = queries
	}
	return next, changed
}

func normalizeQueryForLookup(query string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(query)), " ")
}

func blockString(block MonitoringTemplateBlock, key string) string {
	value, _ := block[key].(string)
	return strings.TrimSpace(value)
}

func stringFromMap(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return strings.TrimSpace(value)
}

func monitoringTemplateBlockDisplayType(block MonitoringTemplateBlock) string {
	if displayType, _ := block["display_type"].(string); strings.TrimSpace(displayType) != "" {
		return strings.TrimSpace(displayType)
	}
	if blockType, _ := block["type"].(string); strings.TrimSpace(blockType) != "" {
		return strings.TrimSpace(blockType)
	}
	return "custom"
}

func metricTemplatePanelByKey(config models.JSONB, key string) (MonitoringTemplatePanel, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return MonitoringTemplatePanel{}, false
	}
	for _, listKey := range []string{"columns", "blocks"} {
		raw, ok := config[listKey]
		if !ok || raw == nil {
			continue
		}
		values, ok := raw.([]any)
		if !ok {
			continue
		}
		for index, value := range values {
			panelMap, ok := jsonMap(value)
			if !ok {
				continue
			}
			panelMap = resolveMetricPanelVariable(panelMap)
			panelKey, _ := panelMap["key"].(string)
			if strings.TrimSpace(panelKey) == "" {
				panelKey = "panel_" + strconv.Itoa(index+1)
			}
			if strings.TrimSpace(panelKey) != key {
				continue
			}
			if listKey == "blocks" {
				displayType := strings.TrimSpace(stringFromMap(panelMap, "display_type"))
				if displayType == "" {
					displayType = strings.TrimSpace(stringFromMap(panelMap, "type"))
				}
				if displayType != "line_chart" && displayType != "line" {
					continue
				}
			}
			title, _ := panelMap["title"].(string)
			if strings.TrimSpace(title) == "" {
				title = panelKey
			}
			panelType, _ := panelMap["type"].(string)
			if listKey == "blocks" && strings.TrimSpace(panelType) == "" {
				panelType = "line_chart"
			}
			unit, _ := panelMap["unit"].(string)
			query, _ := panelMap["query"].(string)
			nodeQuery, _ := panelMap["node_query"].(string)
			return MonitoringTemplatePanel{
				Key:       strings.TrimSpace(panelKey),
				Title:     strings.TrimSpace(title),
				Type:      strings.TrimSpace(panelType),
				Unit:      strings.TrimSpace(unit),
				Query:     strings.TrimSpace(query),
				NodeQuery: strings.TrimSpace(nodeQuery),
			}, true
		}
	}
	return MonitoringTemplatePanel{}, false
}

func mergeMonitoringPanelGroup(groups []MonitoringPanelGroup, next MonitoringPanelGroup) []MonitoringPanelGroup {
	for index := range groups {
		if groups[index].Type != next.Type {
			continue
		}
		seenBlocks := map[string]struct{}{}
		for _, block := range groups[index].Blocks {
			if key, _ := block["key"].(string); strings.TrimSpace(key) != "" {
				seenBlocks[strings.TrimSpace(key)] = struct{}{}
			}
		}
		for _, block := range next.Blocks {
			key, _ := block["key"].(string)
			if strings.TrimSpace(key) == "" {
				continue
			}
			if _, ok := seenBlocks[strings.TrimSpace(key)]; ok {
				continue
			}
			groups[index].Blocks = append(groups[index].Blocks, block)
		}
		return groups
	}
	return append(groups, next)
}

func metricTemplateFromRequest(req MetricTemplateRequest) models.MetricTemplate {
	templateType := strings.TrimSpace(req.Type)
	config := ensureJSONB(req.Config)
	if isMonitoringPanelTemplateType(templateType) || templateType == "node_panel" {
		config = monitoringConfigPreferBlocks(config)
	}
	return models.MetricTemplate{
		Name:        strings.TrimSpace(req.Name),
		Type:        templateType,
		Enabled:     req.Enabled,
		Config:      config,
		Description: strings.TrimSpace(req.Description),
	}
}

func validateMetricTemplateConfig(item models.MetricTemplate) error {
	if item.Type == "job_panel" {
		return validateJobMonitoringTemplateConfig(item.Config)
	}
	return nil
}

func metricTemplateBindingFromRequest(req MetricTemplateBindingRequest) (models.MetricTemplateBinding, error) {
	templateID, err := metricTemplateIDByKey(req.TemplateKey)
	if err != nil {
		return models.MetricTemplateBinding{}, errInvalidQuery(err.Error())
	}
	if templateID == nil {
		return models.MetricTemplateBinding{}, errInvalidQuery("template_key is required")
	}
	var template models.MetricTemplate
	if err := database.DB.Where("definition_source = ? AND id = ?", metricTemplateDefinitionSource, *templateID).First(&template).Error; err != nil {
		return models.MetricTemplateBinding{}, errInvalidQuery("metric template not found")
	}
	clusterID, err := clusterIDByCode(req.ClusterCode)
	if err != nil {
		return models.MetricTemplateBinding{}, errInvalidQuery(err.Error())
	}
	nodeID, err := nodeIDByHostname(req.NodeHostname)
	if err != nil {
		return models.MetricTemplateBinding{}, errInvalidQuery(err.Error())
	}

	targetType := strings.TrimSpace(req.TargetType)
	if targetType == "" {
		targetType = "global"
	}
	if targetType != "global" && targetType != "cluster" && targetType != "node" && targetType != "role" && targetType != "label" {
		return models.MetricTemplateBinding{}, errInvalidQuery("invalid target type")
	}
	if req.Priority <= 0 {
		req.Priority = 100
	}

	item := models.MetricTemplateBinding{
		TemplateID: *templateID,
		TargetType: targetType,
		Role:       strings.TrimSpace(req.Role),
		Selector:   ensureJSONB(req.Selector),
		Priority:   req.Priority,
		Enabled:    req.Enabled,
	}
	if targetType == "cluster" || targetType == "label" {
		if clusterID == nil {
			return models.MetricTemplateBinding{}, errInvalidQuery("cluster_code is required")
		}
		item.ClusterID = clusterID
	}
	if targetType == "node" {
		if nodeID == nil {
			return models.MetricTemplateBinding{}, errInvalidQuery("node_hostname is required")
		}
		item.NodeID = nodeID
	}
	return item, nil
}
