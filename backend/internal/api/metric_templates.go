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
	TemplateID uint         `json:"template_id" binding:"required"`
	TargetType string       `json:"target_type"`
	ClusterID  *uint        `json:"cluster_id"`
	NodeID     *uint        `json:"node_id"`
	Role       string       `json:"role"`
	Selector   models.JSONB `json:"selector"`
	Priority   int          `json:"priority"`
	Enabled    bool         `json:"enabled"`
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
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.MetricTemplate{})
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

	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func DiagnoseMetricTemplate(c *gin.Context) {
	var req DiagnoseMetricTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	var template models.MetricTemplate
	if err := database.DB.Where("id = ?", req.TemplateID).First(&template).Error; err != nil {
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
	groups := templateGroups
	if len(groups) == 0 {
		groups = defaultMonitoringPanelGroups()
	}

	c.JSON(http.StatusOK, gin.H{"groups": groups})
}

func ImportMonitoringTemplates(c *gin.Context) {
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

	items := monitoringTemplateImportItems(cluster)
	source := strings.TrimSpace(req.Source)
	if source == "unified_exporter" {
		fileItems, messages, ok := loadMonitoringTemplateImportItems(source, cluster)
		if ok {
			items = fileItems
			response.Messages = append(response.Messages, messages...)
		} else {
			items = unifiedExporterMonitoringTemplateImportItems(cluster)
		}
		response.Messages = append(response.Messages, "已导入新 exporter 监控模板")
	}

	tx := database.DB.Begin()
	if req.ReplaceBindings {
		result := tx.Model(&models.MetricTemplateBinding{}).
			Where("target_type = ? AND cluster_id = ?", "cluster", cluster.ID).
			Where("template_id IN (?)", tx.Model(&models.MetricTemplate{}).Select("id").Where("type IN ?", monitoringAllTemplateTypes())).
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
		err := tx.Where("name = ? AND type = ?", item.Name, item.Type).First(&template).Error
		if err != nil {
			template = models.MetricTemplate{
				Name:        item.Name,
				Type:        item.Type,
				Enabled:     true,
				Config:      item.Config,
				Description: item.Description,
			}
			if err := tx.Create(&template).Error; err != nil {
				tx.Rollback()
				c.JSON(http.StatusInternalServerError, gin.H{"error": "create monitoring template failed"})
				return
			}
			response.CreatedTemplates += 1
		} else {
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
		response.TemplateIDs = append(response.TemplateIDs, template.ID)

		var count int64
		if err := tx.Model(&models.MetricTemplateBinding{}).
			Where("template_id = ? AND target_type = ? AND cluster_id = ?", template.ID, "cluster", cluster.ID).
			Count(&count).Error; err != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "count monitoring template bindings failed"})
			return
		}
		if count > 0 {
			if err := tx.Model(&models.MetricTemplateBinding{}).
				Where("template_id = ? AND target_type = ? AND cluster_id = ?", template.ID, "cluster", cluster.ID).
				Updates(map[string]any{"enabled": true, "priority": item.Priority}).Error; err != nil {
				tx.Rollback()
				c.JSON(http.StatusInternalServerError, gin.H{"error": "update monitoring template binding failed"})
				return
			}
			response.UpdatedBindings += 1
			continue
		}

		clusterID := cluster.ID
		binding := models.MetricTemplateBinding{
			TemplateID: template.ID,
			TargetType: "cluster",
			ClusterID:  &clusterID,
			Selector:   models.JSONB{},
			Priority:   item.Priority,
			Enabled:    true,
		}
		if err := tx.Create(&binding).Error; err != nil {
			tx.Rollback()
			c.JSON(http.StatusInternalServerError, gin.H{"error": "create monitoring template binding failed"})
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
	if err := database.DB.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create metric template failed"})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func UpdateMetricTemplate(c *gin.Context) {
	var existing models.MetricTemplate
	if err := database.DB.Where("id = ?", c.Param("id")).First(&existing).Error; err != nil {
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
	if item.Type == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "template type is required"})
		return
	}
	if err := database.DB.Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update metric template failed"})
		return
	}
	c.JSON(http.StatusOK, item)
}

func DeleteMetricTemplate(c *gin.Context) {
	var item models.MetricTemplate
	if err := database.DB.Where("id = ?", c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "metric template not found"})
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
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.MetricTemplateBinding{}).Preload("Template").Preload("Cluster").Preload("Node")
	if templateType := strings.TrimSpace(c.Query("type")); templateType != "" {
		query = query.Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").Where("metric_templates.type = ?", templateType)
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
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func CreateMetricTemplateBinding(c *gin.Context) {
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
	if err := database.DB.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create metric template binding failed"})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func UpdateMetricTemplateBinding(c *gin.Context) {
	var existing models.MetricTemplateBinding
	if err := database.DB.Where("id = ?", c.Param("id")).First(&existing).Error; err != nil {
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
	if err := database.DB.Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update metric template binding failed"})
		return
	}
	c.JSON(http.StatusOK, item)
}

func DeleteMetricTemplateBinding(c *gin.Context) {
	var item models.MetricTemplateBinding
	if err := database.DB.Where("id = ?", c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "metric template binding not found"})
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

func monitoringTemplateImportItems(cluster models.Cluster) []monitoringTemplateImportItem {
	prefix := cluster.Code
	if prefix == "" {
		prefix = cluster.Name
	}
	return normalizeMonitoringTemplateImportItems([]monitoringTemplateImportItem{
		{
			Name:        prefix + " 性能监控",
			Type:        "cluster_panel",
			Description: "当前集群整体平均 CPU、内存、负载和总网络传输趋势，用于容量规划和性能分析",
			Priority:    100,
			Config: models.JSONB{
				"title": "性能监控",
				"blocks": []any{
					monitoringImportPanel("cpu_usage", "集群平均 CPU 使用率", "line", "%", `(1 - avg by (cluster) (rate(node_cpu_seconds_total{cluster="$cluster",mode="idle"}[5m]))) * 100`, `(1 - avg (rate(node_cpu_seconds_total{cluster="$cluster",instance="$instance",mode="idle"}[5m]))) * 100`),
					monitoringImportPanel("memory_usage", "集群整体内存使用率", "line", "%", `(1 - sum by (cluster) (node_memory_MemAvailable_bytes{cluster="$cluster"}) / sum by (cluster) (node_memory_MemTotal_bytes{cluster="$cluster"})) * 100`, `(1 - node_memory_MemAvailable_bytes{cluster="$cluster",instance="$instance"} / node_memory_MemTotal_bytes{cluster="$cluster",instance="$instance"}) * 100`),
					monitoringImportPanel("load1", "集群平均 Load1", "line", "", `avg by (cluster) (ce_node_load1{cluster="$cluster"}) or avg by (cluster) (node_load1{cluster="$cluster"})`, `ce_node_load1{cluster="$cluster",instance=~"$hostname:.*"} or node_load1{cluster="$cluster",instance="$instance"}`),
					monitoringImportPanel("network_rx", "集群总接收带宽", "line", "B/s", `sum by (cluster) (rate(node_network_receive_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))`, `sum (rate(node_network_receive_bytes_total{cluster="$cluster",instance="$instance",device!~"lo|docker.*|veth.*|br.*"}[5m]))`),
					monitoringImportPanel("network_tx", "集群总发送带宽", "line", "B/s", `sum by (cluster) (rate(node_network_transmit_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))`, `sum (rate(node_network_transmit_bytes_total{cluster="$cluster",instance="$instance",device!~"lo|docker.*|veth.*|br.*"}[5m]))`),
				},
			},
		},
		{
			Name:        prefix + " 加速卡监控",
			Type:        "gpu_panel",
			Description: "当前集群 GPU/加速卡利用率、温度、功率和显存使用率趋势",
			Priority:    120,
			Config: models.JSONB{
				"title": "加速卡监控",
				"blocks": []any{
					monitoringImportPanel("gpu_utilization", "GPU 利用率", "line", "%", `avg by (cluster) (nvidia_smi_utilization_gpu_ratio{cluster="$cluster"} * 100)`, `avg (nvidia_smi_utilization_gpu_ratio{cluster="$cluster",instance=~"$hostname:.*"} * 100)`),
					monitoringImportPanel("gpu_memory_usage", "显存使用率", "line", "%", `(sum by (cluster) (nvidia_smi_memory_used_bytes{cluster="$cluster"}) / sum by (cluster) (nvidia_smi_memory_total_bytes{cluster="$cluster"})) * 100`, `(sum (nvidia_smi_memory_used_bytes{cluster="$cluster",instance=~"$hostname:.*"}) / sum (nvidia_smi_memory_total_bytes{cluster="$cluster",instance=~"$hostname:.*"})) * 100`),
					monitoringImportPanel("gpu_temperature", "GPU 温度", "line", "C", `avg by (cluster) (nvidia_smi_temperature_gpu{cluster="$cluster"})`, `avg (nvidia_smi_temperature_gpu{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpu_power", "GPU 功率", "line", "W", `avg by (cluster) (nvidia_smi_power_draw_watts{cluster="$cluster"}) or avg by (cluster) (nvidia_smi_power_draw_instant_watts{cluster="$cluster"})`, `avg (nvidia_smi_power_draw_watts{cluster="$cluster",instance=~"$hostname:.*"}) or avg (nvidia_smi_power_draw_instant_watts{cluster="$cluster",instance=~"$hostname:.*"})`),
				},
			},
		},
		{
			Name:        prefix + " 硬件监控",
			Type:        "hardware_panel",
			Description: "当前集群 IPMI 整机功耗、供电功耗和风扇转速趋势",
			Priority:    130,
			Config: models.JSONB{
				"title": "硬件监控",
				"blocks": []any{
					monitoringImportPanel("fan_speed", "风扇转速", "line", "RPM", `avg by (cluster) (ipmi_fan_speed_rpm{cluster="$cluster"})`, `avg (ipmi_fan_speed_rpm{cluster="$cluster",node="$hostname"}) or avg (ipmi_fan_speed_rpm{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("node_power", "平均整机功耗", "line", "W", `avg by (cluster) (ipmi_power_watts{cluster="$cluster",sensor="Power"}) or avg by (cluster) (ipmi_total_power_watts{cluster="$cluster"})`, `avg (ipmi_power_watts{cluster="$cluster",node="$hostname",sensor="Power"}) or avg (ipmi_power_watts{cluster="$cluster",instance=~"$hostname:.*",sensor="Power"}) or avg (ipmi_total_power_watts{cluster="$cluster",node="$hostname"}) or avg (ipmi_total_power_watts{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("psu1_power", "平均 PSU1 功耗", "line", "W", `avg by (cluster) (ipmi_power_watts{cluster="$cluster",sensor="Power1"})`, `avg (ipmi_power_watts{cluster="$cluster",node="$hostname",sensor="Power1"}) or avg (ipmi_power_watts{cluster="$cluster",instance=~"$hostname:.*",sensor="Power1"})`),
					monitoringImportPanel("psu2_power", "平均 PSU2 功耗", "line", "W", `avg by (cluster) (ipmi_power_watts{cluster="$cluster",sensor="Power2"})`, `avg (ipmi_power_watts{cluster="$cluster",node="$hostname",sensor="Power2"}) or avg (ipmi_power_watts{cluster="$cluster",instance=~"$hostname:.*",sensor="Power2"})`),
				},
			},
		},
		{
			Name:        prefix + " 存储监控",
			Type:        "storage_panel",
			Description: "当前集群 GPFS 文件系统容量、inode、吞吐和 IOPS 趋势",
			Priority:    140,
			Config: models.JSONB{
				"title": "存储和文件系统监控",
				"blocks": []any{
					monitoringImportPanel("gpfs_usage", "GPFS 容量使用率", "line", "%", `(1 - sum by (cluster) (gpfs_fs_free_bytes{cluster="$cluster",endpoint="textfile_mmdf"}) / sum by (cluster) (gpfs_fs_size_bytes{cluster="$cluster",endpoint="textfile_mmdf"})) * 100 or avg by (cluster) (gpfs_fs_used_inodes{cluster="$cluster",endpoint="textfile_mmdf"} / gpfs_fs_inodes{cluster="$cluster",endpoint="textfile_mmdf"} * 100)`, ``),
					monitoringImportPanel("gpfs_read_bps", "GPFS 读取", "line", "B/s", `sum by (cluster) (gpfs_api_cluster_read_bps{cluster="$cluster",endpoint="textfile_mmdf"}) or sum by (cluster) (gpfs_api_cluster_read_bytes_per_second{cluster="$cluster",endpoint="textfile_mmdf"})`, `sum (gpfs_api_node_read_bps{cluster="$cluster",endpoint="textfile_mmdf",node="$hostname"}) or sum (gpfs_api_node_read_bps{cluster="$cluster",endpoint="textfile_mmdf",instance=~"$hostname:.*"}) or sum (gpfs_api_node_read_bytes_per_second{cluster="$cluster",endpoint="textfile_mmdf",node="$hostname"}) or sum (gpfs_api_node_read_bytes_per_second{cluster="$cluster",endpoint="textfile_mmdf",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpfs_write_bps", "GPFS 写入", "line", "B/s", `sum by (cluster) (gpfs_api_cluster_write_bps{cluster="$cluster",endpoint="textfile_mmdf"}) or sum by (cluster) (gpfs_api_cluster_write_bytes_per_second{cluster="$cluster",endpoint="textfile_mmdf"})`, `sum (gpfs_api_node_write_bps{cluster="$cluster",endpoint="textfile_mmdf",node="$hostname"}) or sum (gpfs_api_node_write_bps{cluster="$cluster",endpoint="textfile_mmdf",instance=~"$hostname:.*"}) or sum (gpfs_api_node_write_bytes_per_second{cluster="$cluster",endpoint="textfile_mmdf",node="$hostname"}) or sum (gpfs_api_node_write_bytes_per_second{cluster="$cluster",endpoint="textfile_mmdf",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpfs_read_iops", "GPFS 读 IOPS", "line", "", `sum by (cluster) (gpfs_api_cluster_read_iops{cluster="$cluster",endpoint="textfile_mmdf"})`, `sum (gpfs_api_node_read_iops{cluster="$cluster",endpoint="textfile_mmdf",node="$hostname"}) or sum (gpfs_api_node_read_iops{cluster="$cluster",endpoint="textfile_mmdf",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpfs_write_iops", "GPFS 写 IOPS", "line", "", `sum by (cluster) (gpfs_api_cluster_write_iops{cluster="$cluster",endpoint="textfile_mmdf"})`, `sum (gpfs_api_node_write_iops{cluster="$cluster",endpoint="textfile_mmdf",node="$hostname"}) or sum (gpfs_api_node_write_iops{cluster="$cluster",endpoint="textfile_mmdf",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpfs_waiters", "GPFS Waiters", "line", "", `sum by (cluster) (gpfs_waiter_info_count{cluster="$cluster"})`, `sum (gpfs_waiter_info_count{cluster="$cluster",node="$hostname"}) or sum (gpfs_waiter_info_count{cluster="$cluster",instance=~"$hostname:.*"})`),
				},
			},
		},
		{
			Name:        prefix + " 作业调度监控",
			Type:        "job_panel",
			Description: "当前集群 Job 级 CPU、内存、IO 和进程数趋势，优先适配 hpc_job_* 指标",
			Priority:    150,
			Config: models.JSONB{
				"title": "作业调度监控",
				"blocks": []any{
					monitoringImportPanel("running_jobs", "运行作业数", "line", "", `count by (cluster) (sum by (cluster,jobid,user) (hpc_job_processes{cluster="$cluster"})) or sum by (cluster) (slurm_queue_running{cluster="$cluster"}) or sum by (cluster) (slurm_account_jobs_running{cluster="$cluster"})`, `count (sum by (jobid,user) (hpc_job_processes{cluster="$cluster",instance=~"$hostname:.*"}))`),
					monitoringImportPanel("job_cpu_rate", "Job CPU 速率", "line", "cores", `sum by (cluster) (rate(hpc_job_cpu_seconds_total{cluster="$cluster"}[5m]))`, `sum (rate(hpc_job_cpu_seconds_total{cluster="$cluster",instance=~"$hostname:.*"}[5m]))`),
					monitoringImportPanel("job_memory_rss", "Job RSS 内存", "line", "B", `sum by (cluster) (hpc_job_memory_rss_bytes{cluster="$cluster"})`, `sum (hpc_job_memory_rss_bytes{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("job_io_read", "Job 读取", "line", "B/s", `sum by (cluster) (rate(hpc_job_io_read_bytes_total{cluster="$cluster"}[5m]))`, `sum (rate(hpc_job_io_read_bytes_total{cluster="$cluster",instance=~"$hostname:.*"}[5m]))`),
					monitoringImportPanel("job_io_write", "Job 写入", "line", "B/s", `sum by (cluster) (rate(hpc_job_io_write_bytes_total{cluster="$cluster"}[5m]))`, `sum (rate(hpc_job_io_write_bytes_total{cluster="$cluster",instance=~"$hostname:.*"}[5m]))`),
					monitoringImportPanel("job_processes", "Job 进程数", "line", "", `sum by (cluster) (hpc_job_processes{cluster="$cluster"})`, `sum (hpc_job_processes{cluster="$cluster",instance=~"$hostname:.*"})`),
				},
			},
		},
		{
			Name:        prefix + " 节点监控列表",
			Type:        "node_health_table",
			Description: "当前集群节点级 CPU、内存、网络、GPU、IPMI 和节点 IO 列表",
			Priority:    160,
			Config: models.JSONB{
				"title": "节点监控列表",
				"columns": []any{
					monitoringImportPanel("node_up", "在线", "status", "", `up{cluster="$cluster"}`, ``),
					monitoringImportPanel("cpu_usage", "CPU", "stat", "%", `(1 - avg by (instance) (rate(node_cpu_seconds_total{cluster="$cluster",mode="idle"}[5m]))) * 100`, ``),
					monitoringImportPanel("memory_usage", "内存", "stat", "%", `(1 - node_memory_MemAvailable_bytes{cluster="$cluster"} / node_memory_MemTotal_bytes{cluster="$cluster"}) * 100`, ``),
					monitoringImportPanel("load1", "Load1", "stat", "", `ce_node_load1{cluster="$cluster"} or node_load1{cluster="$cluster"}`, ``),
					monitoringImportPanel("network_rx", "入站带宽", "stat", "B/s", `sum by (instance) (rate(node_network_receive_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))`, ``),
					monitoringImportPanel("network_tx", "出站带宽", "stat", "B/s", `sum by (instance) (rate(node_network_transmit_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))`, ``),
					monitoringImportPanel("gpu_utilization", "GPU", "stat", "%", `avg by (instance) (nvidia_smi_utilization_gpu_ratio{cluster="$cluster"} * 100)`, ``),
					monitoringImportPanel("gpu_temperature", "GPU 温度", "stat", "C", `avg by (instance) (nvidia_smi_temperature_gpu{cluster="$cluster"})`, ``),
					monitoringImportPanelWithTTL("ipmi_inlet_temperature", "进风温度", "stat", "C", `avg by (node, instance) (ipmi_inlet_temp_celsius{cluster="$cluster"}) or avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~".*Inlet Temp"})`, ``, 1800),
					monitoringImportPanelWithTTL("ipmi_outlet_temperature", "出风温度", "stat", "C", `avg by (node, instance) (ipmi_outlet_temp_celsius{cluster="$cluster"}) or avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~".*Outlet.*Temp"})`, ``, 1800),
					monitoringImportPanelWithTTL("ipmi_cpu_temperature", "CPU 温度", "stat", "C", `avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~"CPU.*(DTS|MEM Temp|VRD Temp|VDDQ Temp|Core Rem)"})`, ``, 1800),
					monitoringImportPanelWithTTL("ipmi_gpu_temperature", "GPU IPMI 温度", "stat", "C", `avg by (node, instance) (ipmi_gpu_temp_celsius{cluster="$cluster"}) or avg by (node, instance) (ipmi_temperature_celsius{cluster="$cluster",sensor=~"GPU.*Temp"})`, ``, 1800),
					monitoringImportPanelWithTTL("ipmi_power", "整机功耗", "stat", "W", `avg by (node, instance) (ipmi_power_watts{cluster="$cluster",sensor="Power"}) or avg by (node, instance) (ipmi_total_power_watts{cluster="$cluster"})`, ``, 1800),
					monitoringImportPanelWithTTL("psu1_power", "PSU1 功耗", "stat", "W", `avg by (node, instance) (ipmi_power_watts{cluster="$cluster",sensor="Power1"})`, ``, 1800),
					monitoringImportPanelWithTTL("psu2_power", "PSU2 功耗", "stat", "W", `avg by (node, instance) (ipmi_power_watts{cluster="$cluster",sensor="Power2"})`, ``, 1800),
					monitoringImportPanel("local_disk_read_iops", "本地盘读 IOPS", "stat", "IOPS", `sum by (instance) (rate(node_disk_reads_completed_total{cluster="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, ``),
					monitoringImportPanel("local_disk_write_iops", "本地盘写 IOPS", "stat", "IOPS", `sum by (instance) (rate(node_disk_writes_completed_total{cluster="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, ``),
				},
			},
		},
	})
}

func unifiedExporterMonitoringTemplateImportItems(cluster models.Cluster) []monitoringTemplateImportItem {
	prefix := cluster.Code
	if prefix == "" {
		prefix = cluster.Name
	}
	return normalizeMonitoringTemplateImportItems([]monitoringTemplateImportItem{
		{
			Name:        prefix + " 新 Exporter 性能监控",
			Type:        "cluster_panel",
			Description: "基于 node_ext 指标展示集群整体平均 CPU、内存、负载和网络传输趋势",
			Priority:    100,
			Config: models.JSONB{
				"title": "性能监控",
				"blocks": []any{
					monitoringImportPanel("cpu_usage", "集群平均 CPU 使用率", "line", "%", `avg by (site) (node_ext_node_cpu_usage_ratio{site="$cluster"} * 100)`, `avg (node_ext_node_cpu_usage_ratio{site="$cluster",instance=~"$hostname:.*"} * 100)`),
					monitoringImportPanel("memory_usage", "集群平均内存使用率", "line", "%", `avg by (site) (node_ext_node_memory_usage_ratio{site="$cluster"} * 100)`, `avg (node_ext_node_memory_usage_ratio{site="$cluster",instance=~"$hostname:.*"} * 100)`),
					monitoringImportPanel("load1", "集群平均 Load1", "line", "", `avg by (site) (node_ext_node_load1{site="$cluster"})`, `node_ext_node_load1{site="$cluster",instance=~"$hostname:.*"}`),
					monitoringImportPanel("network_rx", "集群总接收带宽", "line", "B/s", `sum by (site) (node_ext_node_network_receive_bytes_per_second{site="$cluster",device!~"lo|docker.*|veth.*|br.*"})`, `sum (node_ext_node_network_receive_bytes_per_second{site="$cluster",instance=~"$hostname:.*",device!~"lo|docker.*|veth.*|br.*"})`),
					monitoringImportPanel("network_tx", "集群总发送带宽", "line", "B/s", `sum by (site) (node_ext_node_network_transmit_bytes_per_second{site="$cluster",device!~"lo|docker.*|veth.*|br.*"})`, `sum (node_ext_node_network_transmit_bytes_per_second{site="$cluster",instance=~"$hostname:.*",device!~"lo|docker.*|veth.*|br.*"})`),
					monitoringImportPanel("io_wait", "集群平均 IO Wait", "line", "%", `avg by (site) (node_ext_node_cpu_iowait_ratio{site="$cluster"} * 100)`, `avg (node_ext_node_cpu_iowait_ratio{site="$cluster",instance=~"$hostname:.*"} * 100)`),
				},
			},
		},
		{
			Name:        prefix + " 新 Exporter 加速卡监控",
			Type:        "gpu_panel",
			Description: "基于 node_ext GPU 指标展示利用率、显存、温度和功率趋势",
			Priority:    120,
			Config: models.JSONB{
				"title": "加速卡监控",
				"blocks": []any{
					monitoringImportPanel("gpu_utilization", "GPU 利用率", "line", "%", `avg by (site) (node_ext_gpu_utilization_ratio{site="$cluster"} * 100)`, `avg (node_ext_gpu_utilization_ratio{site="$cluster",instance=~"$hostname:.*"} * 100)`),
					monitoringImportPanel("gpu_memory_usage", "显存使用率", "line", "%", `(sum by (site) (node_ext_gpu_memory_used_bytes{site="$cluster"}) / sum by (site) (node_ext_gpu_memory_total_bytes{site="$cluster"})) * 100`, `(sum (node_ext_gpu_memory_used_bytes{site="$cluster",instance=~"$hostname:.*"}) / sum (node_ext_gpu_memory_total_bytes{site="$cluster",instance=~"$hostname:.*"})) * 100`),
					monitoringImportPanel("gpu_temperature", "GPU 温度", "line", "C", `avg by (site) (node_ext_gpu_temperature_celsius{site="$cluster"})`, `avg (node_ext_gpu_temperature_celsius{site="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpu_power", "GPU 功率", "line", "W", `avg by (site) (node_ext_gpu_power_watts{site="$cluster"})`, `avg (node_ext_gpu_power_watts{site="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpu_memory_clock", "GPU 显存频率", "line", "MHz", `avg by (site) (node_ext_gpu_clock_memory_mhz{site="$cluster"})`, `avg (node_ext_gpu_clock_memory_mhz{site="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpu_process_memory", "GPU 进程显存", "line", "B", `sum by (site) (node_ext_gpu_process_memory_used_bytes{site="$cluster"})`, `sum (node_ext_gpu_process_memory_used_bytes{site="$cluster",instance=~"$hostname:.*"})`),
				},
			},
		},
		{
			Name:        prefix + " 新 Exporter 硬件监控",
			Type:        "hardware_panel",
			Description: "基于 node_ext IPMI 指标展示风扇、整机功耗和温度趋势",
			Priority:    130,
			Config: models.JSONB{
				"title": "硬件监控",
				"blocks": []any{
					monitoringImportPanel("fan_speed", "风扇转速", "line", "RPM", `avg by (site) (node_ext_ipmi_fan_speed_rpm{site="$cluster"})`, `avg (node_ext_ipmi_fan_speed_rpm{site="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanelWithTTL("node_power", "平均整机功耗", "line", "W", `avg by (site) (node_ext_ipmi_power_watts{site="$cluster",name=~".*Total.*Power.*|.*total.*power.*|Sys_Total_Power"})`, `avg (node_ext_ipmi_power_watts{site="$cluster",instance=~"$hostname:.*",name=~".*Total.*Power.*|.*total.*power.*|Sys_Total_Power"})`, 1800),
					monitoringImportPanelWithTTL("inlet_temperature", "进风温度", "line", "C", `avg by (site) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~".*Inlet.*Temp.*|.*inlet.*temp.*"})`, `avg (node_ext_ipmi_temperature_celsius{site="$cluster",instance=~"$hostname:.*",name=~".*Inlet.*Temp.*|.*inlet.*temp.*"})`, 1800),
					monitoringImportPanelWithTTL("outlet_temperature", "出风温度", "line", "C", `avg by (site) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~".*Outlet.*Temp.*|.*outlet.*temp.*"})`, `avg (node_ext_ipmi_temperature_celsius{site="$cluster",instance=~"$hostname:.*",name=~".*Outlet.*Temp.*|.*outlet.*temp.*"})`, 1800),
					monitoringImportPanelWithTTL("cpu_temperature", "CPU 温度", "line", "C", `avg by (site) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~"CPU.*Temp.*|.*CPU.*Temp.*"})`, `avg (node_ext_ipmi_temperature_celsius{site="$cluster",instance=~"$hostname:.*",name=~"CPU.*Temp.*|.*CPU.*Temp.*"})`, 1800),
					monitoringImportPanelWithTTL("psu_temperature", "PSU 温度", "line", "C", `avg by (site) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~".*PSU.*Temp.*"})`, `avg (node_ext_ipmi_temperature_celsius{site="$cluster",instance=~"$hostname:.*",name=~".*PSU.*Temp.*"})`, 1800),
				},
			},
		},
		{
			Name:        prefix + " 新 Exporter GPFS 监控",
			Type:        "storage_panel",
			Description: "基于 cluster_ext_gpfs_api 指标展示 GPFS 集群吞吐、IOPS、延迟和容量",
			Priority:    140,
			Config: models.JSONB{
				"title": "存储和文件系统监控",
				"blocks": []any{
					monitoringImportPanel("gpfs_scrape_up", "GPFS API 采集状态", "line", "", `min by (site) (cluster_ext_gpfs_api_scrape_up{site="$cluster"})`, ``),
					monitoringImportPanel("gpfs_read_bps", "GPFS 读取", "line", "B/s", `sum by (site) (cluster_ext_gpfs_api_cluster_read_bps{site="$cluster"})`, `sum (cluster_ext_gpfs_api_node_read_bps{site="$cluster",node="$hostname"})`),
					monitoringImportPanel("gpfs_write_bps", "GPFS 写入", "line", "B/s", `sum by (site) (cluster_ext_gpfs_api_cluster_write_bps{site="$cluster"})`, `sum (cluster_ext_gpfs_api_node_write_bps{site="$cluster",node="$hostname"})`),
					monitoringImportPanel("gpfs_overall_bps", "GPFS 总吞吐", "line", "B/s", `sum by (site) (cluster_ext_gpfs_api_cluster_overall_bps{site="$cluster"})`, `sum (cluster_ext_gpfs_api_node_overall_bps{site="$cluster",node="$hostname"})`),
					monitoringImportPanel("gpfs_read_iops", "GPFS 读 IOPS", "line", "IOPS", `sum by (site) (cluster_ext_gpfs_api_cluster_read_iops{site="$cluster"})`, `sum (cluster_ext_gpfs_api_node_read_iops{site="$cluster",node="$hostname"})`),
					monitoringImportPanel("gpfs_write_iops", "GPFS 写 IOPS", "line", "IOPS", `sum by (site) (cluster_ext_gpfs_api_cluster_write_iops{site="$cluster"})`, `sum (cluster_ext_gpfs_api_node_write_iops{site="$cluster",node="$hostname"})`),
					monitoringImportPanel("gpfs_overall_iops", "GPFS 总 IOPS", "line", "IOPS", `sum by (site) (cluster_ext_gpfs_api_cluster_overall_iops{site="$cluster"})`, `sum (cluster_ext_gpfs_api_node_overall_iops{site="$cluster",node="$hostname"})`),
					monitoringImportPanel("gpfs_read_latency", "GPFS 读延迟", "line", "s", `avg by (site) (cluster_ext_gpfs_api_cluster_read_latency_seconds{site="$cluster"})`, `avg (cluster_ext_gpfs_api_node_read_latency_seconds{site="$cluster",node="$hostname"})`),
					monitoringImportPanel("gpfs_write_latency", "GPFS 写延迟", "line", "s", `avg by (site) (cluster_ext_gpfs_api_cluster_write_latency_seconds{site="$cluster"})`, `avg (cluster_ext_gpfs_api_node_write_latency_seconds{site="$cluster",node="$hostname"})`),
					monitoringImportPanel("gpfs_pool_data_usage", "Storage Pool 数据使用率", "line", "%", `(sum by (site) (cluster_ext_gpfs_api_storage_pool_data_used_bytes{site="$cluster"}) / sum by (site) (cluster_ext_gpfs_api_storage_pool_data_total_bytes{site="$cluster"})) * 100`, ``),
					monitoringImportPanel("gpfs_pool_metadata_usage", "Storage Pool 元数据使用率", "line", "%", `(sum by (site) (cluster_ext_gpfs_api_storage_pool_metadata_used_bytes{site="$cluster"}) / sum by (site) (cluster_ext_gpfs_api_storage_pool_metadata_total_bytes{site="$cluster"})) * 100`, ``),
					monitoringImportPanel("gpfs_pool_data_free", "Storage Pool 数据可用", "line", "B", `sum by (site) (cluster_ext_gpfs_api_storage_pool_data_free_bytes{site="$cluster"})`, ``),
					monitoringImportPanel("gpfs_pool_metadata_free", "Storage Pool 元数据可用", "line", "B", `sum by (site) (cluster_ext_gpfs_api_storage_pool_metadata_free_bytes{site="$cluster"})`, ``),
					monitoringImportPanel("gpfs_pdisk_read", "GPFS 物理盘读取", "line", "B/s", `sum by (site) (rate(cluster_ext_gpfs_api_pdisk_read_bytes_total{site="$cluster"}[5m]))`, ``),
					monitoringImportPanel("gpfs_pdisk_write", "GPFS 物理盘写入", "line", "B/s", `sum by (site) (rate(cluster_ext_gpfs_api_pdisk_written_bytes_total{site="$cluster"}[5m]))`, ``),
					monitoringImportTableBlock(
						"gpfs_storage_pools",
						"GPFS Storage Pool 容量",
						"来自 cluster_ext_gpfs_api_storage_pool_*，按文件系统和 Pool 展示 Data/Meta 容量",
						[]string{"filesystem", "pool"},
						models.JSONB{
							"info":                 `cluster_ext_gpfs_api_storage_pool_info{site="$cluster"}`,
							"data_total_bytes":     `cluster_ext_gpfs_api_storage_pool_data_total_bytes{site="$cluster"}`,
							"data_used_bytes":      `cluster_ext_gpfs_api_storage_pool_data_used_bytes{site="$cluster"}`,
							"data_free_bytes":      `cluster_ext_gpfs_api_storage_pool_data_free_bytes{site="$cluster"}`,
							"data_usage_ratio":     `cluster_ext_gpfs_api_storage_pool_data_usage_ratio{site="$cluster"}`,
							"metadata_total_bytes": `cluster_ext_gpfs_api_storage_pool_metadata_total_bytes{site="$cluster"}`,
							"metadata_used_bytes":  `cluster_ext_gpfs_api_storage_pool_metadata_used_bytes{site="$cluster"}`,
							"metadata_free_bytes":  `cluster_ext_gpfs_api_storage_pool_metadata_free_bytes{site="$cluster"}`,
							"metadata_usage_ratio": `cluster_ext_gpfs_api_storage_pool_metadata_usage_ratio{site="$cluster"}`,
						},
						[]any{
							monitoringImportTableColumn("filesystem", "文件系统", "label", "filesystem", "", "text"),
							monitoringImportTableColumn("pool", "Pool", "label", "pool", "", "text"),
							monitoringImportTableColumn("data_usage_ratio", "Data 使用率", "metric", "", "data_usage_ratio", "ratio_percent"),
							monitoringImportTableColumn("data_total_bytes", "Data 总量", "metric", "", "data_total_bytes", "bytes"),
							monitoringImportTableColumn("data_used_bytes", "Data 已用", "metric", "", "data_used_bytes", "bytes"),
							monitoringImportTableColumn("data_free_bytes", "Data 可用", "metric", "", "data_free_bytes", "bytes"),
							monitoringImportTableColumn("metadata_usage_ratio", "Meta 使用率", "metric", "", "metadata_usage_ratio", "ratio_percent"),
							monitoringImportTableColumn("metadata_total_bytes", "Meta 总量", "metric", "", "metadata_total_bytes", "bytes"),
							monitoringImportTableColumn("metadata_used_bytes", "Meta 已用", "metric", "", "metadata_used_bytes", "bytes"),
							monitoringImportTableColumn("metadata_free_bytes", "Meta 可用", "metric", "", "metadata_free_bytes", "bytes"),
						},
					),
					monitoringImportTableBlock(
						"gpfs_pdisk_status",
						"GPFS 物理盘状态",
						"来自 cluster_ext_gpfs_api_pdisk_*，按 Recovery Group 和 Pdisk 展示磁盘状态",
						[]string{"recovery_group", "pdisk"},
						models.JSONB{
							"state":           `cluster_ext_gpfs_api_pdisk_state{site="$cluster"}`,
							"info":            `cluster_ext_gpfs_api_pdisk_info{site="$cluster"}`,
							"ok":              `cluster_ext_gpfs_api_pdisk_ok{site="$cluster"}`,
							"capacity_bytes":  `cluster_ext_gpfs_api_pdisk_capacity_bytes{site="$cluster"}`,
							"free_bytes":      `cluster_ext_gpfs_api_pdisk_free_bytes{site="$cluster"}`,
							"io_errors":       `cluster_ext_gpfs_api_pdisk_io_errors_total{site="$cluster"}`,
							"media_errors":    `cluster_ext_gpfs_api_pdisk_media_errors_total{site="$cluster"}`,
							"checksum_errors": `cluster_ext_gpfs_api_pdisk_checksum_errors_total{site="$cluster"}`,
							"path_errors":     `cluster_ext_gpfs_api_pdisk_path_errors_total{site="$cluster"}`,
							"timeout_errors":  `cluster_ext_gpfs_api_pdisk_io_timeouts_total{site="$cluster"}`,
						},
						[]any{
							monitoringImportTableColumn("recovery_group", "Recovery Group", "label", "recovery_group", "", "text"),
							monitoringImportTableColumn("pdisk", "Pdisk", "label", "pdisk", "", "text"),
							monitoringImportTableColumn("state", "状态", "label", "state", "", "text"),
							monitoringImportTableColumn("health_state", "健康", "label", "health_state", "", "text"),
							monitoringImportTableColumn("ok", "OK", "metric", "", "ok", "status"),
							monitoringImportTableColumn("capacity_bytes", "容量", "metric", "", "capacity_bytes", "bytes"),
							monitoringImportTableColumn("free_bytes", "可用", "metric", "", "free_bytes", "bytes"),
							models.JSONB{"key": "errors_total", "title": "错误", "source": "computed", "compute": "sum", "fields": []any{"io_errors", "media_errors", "checksum_errors", "path_errors", "timeout_errors"}, "format": "number", "sortable": true},
							monitoringImportTableColumn("server", "Server", "label", "server", "", "text"),
							monitoringImportTableColumn("location", "Location", "label", "location", "", "text"),
							monitoringImportTableColumn("state_info", "说明", "label", "state_info", "", "text"),
						},
					),
				},
			},
		},
		{
			Name:        prefix + " 新 Exporter 作业调度监控",
			Type:        "job_panel",
			Description: "基于 cluster_ext_slurm 和 node_ext_slurm 指标展示作业状态、申请量和实际资源消耗",
			Priority:    150,
			Config: models.JSONB{
				"title": "作业调度监控",
				"blocks": []any{
					monitoringImportPanel("running_jobs", "运行作业数", "line", "", `sum by (site) (cluster_ext_slurm_jobs{site="$cluster",state="running"})`, ``),
					monitoringImportPanel("pending_jobs", "排队作业数", "line", "", `sum by (site) (cluster_ext_slurm_jobs{site="$cluster",state="pending"})`, ``),
					monitoringImportPanel("allocated_cpus", "申请 CPU 核数", "line", "cores", `sum by (site) (cluster_ext_slurm_job_cpus_requested{site="$cluster",state="running"})`, ``),
					monitoringImportPanel("allocated_memory", "申请内存", "line", "B", `sum by (site) (cluster_ext_slurm_job_memory_requested_megabytes{site="$cluster",state="running"}) * 1024 * 1024`, ``),
					monitoringImportPanel("allocated_nodes", "申请节点数", "line", "", `sum by (site) (cluster_ext_slurm_job_nodes_requested{site="$cluster",state="running"})`, ``),
					monitoringImportPanel("allocated_gpus", "申请 GPU 数", "line", "GPUs", `sum by (site) (cluster_ext_slurm_job_gpus_requested{site="$cluster",state="running"})`, ``),
					monitoringImportPanel("slurm_allocated_cpus", "节点已分配 CPU", "line", "cores", `sum by (site) (cluster_ext_slurm_node_cpus_allocated{site="$cluster"})`, ``),
					monitoringImportPanel("slurm_allocated_memory", "节点已分配内存", "line", "B", `sum by (site) (cluster_ext_slurm_node_memory_allocated_megabytes{site="$cluster"}) * 1024 * 1024`, ``),
					monitoringImportPanel("job_cpu_rate", "Job 实际 CPU", "line", "cores", `sum by (site) (rate(node_ext_slurm_job_cpu_seconds_total{site="$cluster"}[5m]))`, `sum (rate(node_ext_slurm_job_cpu_seconds_total{site="$cluster",instance=~"$hostname:.*"}[5m]))`),
					monitoringImportPanel("job_memory_rss", "Job RSS 内存", "line", "B", `sum by (site) (node_ext_slurm_job_memory_rss_bytes{site="$cluster"})`, `sum (node_ext_slurm_job_memory_rss_bytes{site="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("job_io_read", "Job 读取", "line", "B/s", `sum by (site) (rate(node_ext_slurm_job_read_bytes_total{site="$cluster"}[5m]))`, `sum (rate(node_ext_slurm_job_read_bytes_total{site="$cluster",instance=~"$hostname:.*"}[5m]))`),
					monitoringImportPanel("job_io_write", "Job 写入", "line", "B/s", `sum by (site) (rate(node_ext_slurm_job_write_bytes_total{site="$cluster"}[5m]))`, `sum (rate(node_ext_slurm_job_write_bytes_total{site="$cluster",instance=~"$hostname:.*"}[5m]))`),
					monitoringImportPanel("job_gpu_usage", "Job GPU 利用率", "line", "%", `avg by (site) (node_ext_gpu_utilization_ratio{site="$cluster"} * 100)`, `avg (node_ext_gpu_utilization_ratio{site="$cluster",instance=~"$hostname:.*"} * 100)`),
					monitoringImportPanel("job_gpu_memory", "Job GPU 显存", "line", "B", `sum by (site) (node_ext_slurm_job_gpu_memory_used_bytes{site="$cluster"})`, `sum (node_ext_slurm_job_gpu_memory_used_bytes{site="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("job_gpu_processes", "Job GPU 进程", "line", "", `sum by (site) (node_ext_slurm_job_gpu_processes{site="$cluster"})`, `sum (node_ext_slurm_job_gpu_processes{site="$cluster",instance=~"$hostname:.*"})`),
				},
				"job_monitoring": defaultJobMonitoringTemplateConfig(),
			},
		},
		{
			Name:        prefix + " 新 Exporter 节点监控列表",
			Type:        "node_health_table",
			Description: "基于 node_ext 指标展示节点级 CPU、内存、网络、GPU、IPMI 和本地 IO 列表",
			Priority:    160,
			Config: models.JSONB{
				"title": "节点监控列表",
				"columns": []any{
					monitoringImportPanel("node_up", "在线", "status", "", `node_ext_exporter_collector_up{site="$cluster",collector="system"}`, ``),
					monitoringImportPanel("cpu_usage", "CPU", "stat", "%", `node_ext_node_cpu_usage_ratio{site="$cluster"} * 100`, ``),
					monitoringImportPanel("memory_usage", "内存", "stat", "%", `node_ext_node_memory_usage_ratio{site="$cluster"} * 100`, ``),
					monitoringImportPanel("load1", "Load1", "stat", "", `node_ext_node_load1{site="$cluster"}`, ``),
					monitoringImportPanel("network_rx", "接收带宽", "stat", "B/s", `sum by (instance) (node_ext_node_network_receive_bytes_per_second{site="$cluster",device!~"lo|docker.*|veth.*|br.*"})`, ``),
					monitoringImportPanel("network_tx", "发送带宽", "stat", "B/s", `sum by (instance) (node_ext_node_network_transmit_bytes_per_second{site="$cluster",device!~"lo|docker.*|veth.*|br.*"})`, ``),
					monitoringImportPanel("gpu_utilization", "GPU", "stat", "%", `avg by (instance) (node_ext_gpu_utilization_ratio{site="$cluster"} * 100)`, ``),
					monitoringImportPanel("gpu_temperature", "GPU 温度", "stat", "C", `avg by (instance) (node_ext_gpu_temperature_celsius{site="$cluster"})`, ``),
					monitoringImportPanelWithTTL("ipmi_inlet_temperature", "进风温度", "stat", "C", `avg by (instance) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~".*Inlet.*Temp.*|.*inlet.*temp.*"})`, ``, 1800),
					monitoringImportPanelWithTTL("ipmi_outlet_temperature", "出风温度", "stat", "C", `avg by (instance) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~".*Outlet.*Temp.*|.*outlet.*temp.*"})`, ``, 1800),
					monitoringImportPanelWithTTL("ipmi_cpu_temperature", "CPU 温度", "stat", "C", `avg by (instance) (node_ext_ipmi_temperature_celsius{site="$cluster",name=~"CPU.*Temp.*|.*CPU.*Temp.*"})`, ``, 1800),
					monitoringImportPanelWithTTL("ipmi_power", "整机功耗", "stat", "W", `avg by (instance) (node_ext_ipmi_power_watts{site="$cluster",name=~".*Total.*Power.*|.*total.*power.*|Sys_Total_Power"})`, ``, 1800),
					monitoringImportPanelWithTTL("psu_power", "PSU 功耗", "stat", "W", `avg by (instance) (node_ext_ipmi_power_watts{site="$cluster",name=~".*PSU.*Power.*|.*PwrSupply.*|Power[0-9]+"})`, ``, 1800),
					monitoringImportPanel("local_disk_read_iops", "本地盘读 IOPS", "stat", "IOPS", `sum by (instance) (rate(node_ext_node_disk_reads_completed_total{site="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, ``),
					monitoringImportPanel("local_disk_write_iops", "本地盘写 IOPS", "stat", "IOPS", `sum by (instance) (rate(node_ext_node_disk_writes_completed_total{site="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, ``),
					monitoringImportPanel("local_disk_read_bps", "本地盘读取", "stat", "B/s", `sum by (instance) (rate(node_ext_node_disk_read_bytes_total{site="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, ``),
					monitoringImportPanel("local_disk_write_bps", "本地盘写入", "stat", "B/s", `sum by (instance) (rate(node_ext_node_disk_written_bytes_total{site="$cluster",device!~"loop.*|dm-.*|ram.*"}[5m]))`, ``),
					monitoringImportPanel("filesystem_usage", "本地文件系统", "stat", "%", `max by (instance) (node_ext_node_filesystem_usage_ratio{site="$cluster",mountpoint!~"/run.*|/sys.*|/var/lib/docker.*"} * 100)`, ``),
					monitoringImportPanel("ib_up", "IB", "status", "", `min by (instance) (node_ext_ib_port_up{site="$cluster"})`, ``),
					monitoringImportPanel("service_up", "服务", "status", "", `min by (instance) (node_ext_service_up{site="$cluster"})`, ``),
					monitoringImportPanel("edac_errors", "内存纠错", "stat", "", `sum by (instance) (node_ext_edac_memory_ce_count_total{site="$cluster"} + node_ext_edac_memory_ue_count_total{site="$cluster"})`, ``),
					monitoringImportPanel("pcie_errors", "PCIe AER", "stat", "", `sum by (instance) (node_ext_pcie_aer_correctable_total{site="$cluster"})`, ``),
				},
			},
		},
		{
			Name:        prefix + " 新 Exporter 节点详情监控",
			Type:        "node_panel",
			Description: "基于 node_ext 指标展示单节点系统、网络、磁盘、IB、GPU、IPMI 和硬件错误细节",
			Priority:    170,
			Config: models.JSONB{
				"title": "节点详情监控",
				"blocks": []any{
					monitoringImportPanel("cpu_usage", "CPU 使用率", "stat", "%", `node_ext_node_cpu_usage_ratio{site="$cluster",instance=~"$hostname:.*"} * 100`, ``),
					monitoringImportPanel("iowait", "IO Wait", "stat", "%", `node_ext_node_cpu_iowait_ratio{site="$cluster",instance=~"$hostname:.*"} * 100`, ``),
					monitoringImportPanel("memory_usage", "内存使用率", "stat", "%", `node_ext_node_memory_usage_ratio{site="$cluster",instance=~"$hostname:.*"} * 100`, ``),
					monitoringImportPanel("swap_used", "Swap 使用", "stat", "B", `node_ext_node_swap_used_bytes{site="$cluster",instance=~"$hostname:.*"}`, ``),
					monitoringImportPanel("load1", "Load1", "stat", "", `node_ext_node_load1{site="$cluster",instance=~"$hostname:.*"}`, ``),
					monitoringImportPanel("processes", "进程数", "stat", "", `node_ext_node_processes_total{site="$cluster",instance=~"$hostname:.*"}`, ``),
					monitoringImportPanel("zombies", "僵尸进程", "stat", "", `node_ext_node_processes_zombie{site="$cluster",instance=~"$hostname:.*"}`, ``),
					monitoringImportPanel("pressure_cpu", "CPU Pressure", "stat", "%", `node_ext_node_pressure_avg10{site="$cluster",instance=~"$hostname:.*",resource="cpu",type="some"}`, ``),
					monitoringImportPanel("pressure_memory", "内存 Pressure", "stat", "%", `node_ext_node_pressure_avg10{site="$cluster",instance=~"$hostname:.*",resource="memory",type="some"}`, ``),
					monitoringImportPanel("pressure_io", "IO Pressure", "stat", "%", `node_ext_node_pressure_avg10{site="$cluster",instance=~"$hostname:.*",resource="io",type="some"}`, ``),
					monitoringImportPanel("network_rx", "接收带宽", "stat", "B/s", `sum (node_ext_node_network_receive_bytes_per_second{site="$cluster",instance=~"$hostname:.*",device!~"lo|docker.*|veth.*|br.*"})`, ``),
					monitoringImportPanel("network_tx", "发送带宽", "stat", "B/s", `sum (node_ext_node_network_transmit_bytes_per_second{site="$cluster",instance=~"$hostname:.*",device!~"lo|docker.*|veth.*|br.*"})`, ``),
					monitoringImportPanel("network_errors", "网络错误", "stat", "", `sum (rate(node_ext_node_network_receive_errors_total{site="$cluster",instance=~"$hostname:.*"}[5m]) + rate(node_ext_node_network_transmit_errors_total{site="$cluster",instance=~"$hostname:.*"}[5m]))`, ``),
					monitoringImportPanel("tcp_retrans", "TCP 重传", "stat", "ops/s", `sum (rate(node_ext_node_netstat_tcp_retranssegs{site="$cluster",instance=~"$hostname:.*"}[5m]))`, ``),
					monitoringImportPanel("disk_read", "本地盘读取", "stat", "B/s", `sum (rate(node_ext_node_disk_read_bytes_total{site="$cluster",instance=~"$hostname:.*",device!~"loop.*|dm-.*|ram.*"}[5m]))`, ``),
					monitoringImportPanel("disk_write", "本地盘写入", "stat", "B/s", `sum (rate(node_ext_node_disk_written_bytes_total{site="$cluster",instance=~"$hostname:.*",device!~"loop.*|dm-.*|ram.*"}[5m]))`, ``),
					monitoringImportPanel("disk_busy", "磁盘繁忙时间", "stat", "s/s", `sum (rate(node_ext_node_disk_io_time_seconds_total{site="$cluster",instance=~"$hostname:.*",device!~"loop.*|dm-.*|ram.*"}[5m]))`, ``),
					monitoringImportPanel("filesystem_usage", "文件系统最高使用率", "stat", "%", `max (node_ext_node_filesystem_usage_ratio{site="$cluster",instance=~"$hostname:.*",mountpoint!~"/run.*|/sys.*|/var/lib/docker.*"} * 100)`, ``),
					monitoringImportPanel("ib_up", "IB 端口在线", "status", "", `min (node_ext_ib_port_up{site="$cluster",instance=~"$hostname:.*"})`, ``),
					monitoringImportPanel("service_up", "关键服务", "status", "", `min (node_ext_service_up{site="$cluster",instance=~"$hostname:.*"})`, ``),
					monitoringImportPanel("gpu_utilization", "GPU 利用率", "stat", "%", `avg (node_ext_gpu_utilization_ratio{site="$cluster",instance=~"$hostname:.*"} * 100)`, ``),
					monitoringImportPanel("gpu_memory_usage", "显存使用率", "stat", "%", `(sum (node_ext_gpu_memory_used_bytes{site="$cluster",instance=~"$hostname:.*"}) / sum (node_ext_gpu_memory_total_bytes{site="$cluster",instance=~"$hostname:.*"})) * 100`, ``),
					monitoringImportPanel("gpu_temperature", "GPU 温度", "stat", "C", `avg (node_ext_gpu_temperature_celsius{site="$cluster",instance=~"$hostname:.*"})`, ``),
					monitoringImportPanelWithTTL("node_power", "整机功耗", "stat", "W", `avg (node_ext_ipmi_power_watts{site="$cluster",instance=~"$hostname:.*",name=~".*Total.*Power.*|.*total.*power.*|Sys_Total_Power"})`, ``, 1800),
					monitoringImportPanelWithTTL("psu_power", "PSU 功耗", "stat", "W", `avg (node_ext_ipmi_power_watts{site="$cluster",instance=~"$hostname:.*",name=~".*PSU.*Power.*|.*PwrSupply.*|Power[0-9]+"})`, ``, 1800),
					monitoringImportPanelWithTTL("inlet_temperature", "进风温度", "stat", "C", `avg (node_ext_ipmi_temperature_celsius{site="$cluster",instance=~"$hostname:.*",name=~".*Inlet.*Temp.*|.*inlet.*temp.*"})`, ``, 1800),
					monitoringImportPanelWithTTL("outlet_temperature", "出风温度", "stat", "C", `avg (node_ext_ipmi_temperature_celsius{site="$cluster",instance=~"$hostname:.*",name=~".*Outlet.*Temp.*|.*outlet.*temp.*"})`, ``, 1800),
					monitoringImportPanel("edac_errors", "内存纠错错误", "stat", "", `sum (node_ext_edac_memory_ce_count_total{site="$cluster",instance=~"$hostname:.*"} + node_ext_edac_memory_ue_count_total{site="$cluster",instance=~"$hostname:.*"})`, ``),
					monitoringImportPanel("pcie_errors", "PCIe AER 错误", "stat", "", `sum (node_ext_pcie_aer_correctable_total{site="$cluster",instance=~"$hostname:.*"})`, ``),
					monitoringImportPanel("collector_failures", "采集器失败数", "stat", "", `count (node_ext_exporter_collector_up{site="$cluster",instance=~"$hostname:.*"} == 0) or vector(0)`, ``),
				},
			},
		},
	})
}

func normalizeMonitoringTemplateImportItems(items []monitoringTemplateImportItem) []monitoringTemplateImportItem {
	for index := range items {
		if isMonitoringPanelTemplateType(items[index].Type) || items[index].Type == "node_panel" {
			items[index].Config = monitoringConfigPreferBlocks(items[index].Config)
		}
	}
	return items
}

func monitoringImportPanel(key string, title string, panelType string, unit string, query string, nodeQuery string) models.JSONB {
	displayType := strings.TrimSpace(panelType)
	if displayType == "" || displayType == "line" {
		displayType = "line_chart"
	}
	return models.JSONB{
		"key":          key,
		"title":        title,
		"type":         displayType,
		"display_type": displayType,
		"unit":         unit,
		"query":        query,
		"node_query":   nodeQuery,
	}
}

func monitoringImportPanelWithTTL(key string, title string, panelType string, unit string, query string, nodeQuery string, ttlSeconds int) models.JSONB {
	panel := monitoringImportPanel(key, title, panelType, unit, query, nodeQuery)
	panel["ttl_seconds"] = ttlSeconds
	return panel
}

func monitoringImportTableBlock(key string, title string, description string, rowKey []string, queries models.JSONB, columns []any) models.JSONB {
	return models.JSONB{
		"key":               key,
		"title":             title,
		"description":       description,
		"type":              "table",
		"display_type":      "table",
		"row_key":           rowKey,
		"queries":           queries,
		"columns":           columns,
		"page_size":         50,
		"page_sizes":        []any{20, 50, 100, 200},
		"cache_enabled":     true,
		"cache_mode":        "prefer_cache",
		"cache_ttl_seconds": 60,
		"stale_ttl_seconds": 1800,
	}
}

func monitoringImportTableColumn(key string, title string, source string, label string, query string, format string) models.JSONB {
	return models.JSONB{
		"key":      key,
		"title":    title,
		"source":   source,
		"label":    label,
		"query":    query,
		"format":   format,
		"sortable": true,
	}
}

func defaultJobMonitoringTemplateConfig() models.JSONB {
	return models.JSONB{
		"idle_cpu_usage_percent":       10,
		"overloaded_cpu_usage_percent": 120,
		"show_unbounded_memory":        false,
		"columns": []any{
			jobMonitoringTemplateColumn("job_id", "Job ID"),
			jobMonitoringTemplateColumn("user", "用户"),
			jobMonitoringTemplateColumn("job_name", "名称"),
			jobMonitoringTemplateColumn("state", "状态"),
			jobMonitoringTemplateColumn("health", "健康"),
			jobMonitoringTemplateColumn("nodes", "节点"),
			jobMonitoringTemplateColumn("programs", "程序"),
			jobMonitoringTemplateColumn("partition", "分区"),
			jobMonitoringTemplateColumn("roles", "节点类型"),
			jobMonitoringTemplateColumn("cpu", "CPU 使用核数"),
			jobMonitoringTemplateColumn("allocated_cpu", "申请核数"),
			jobMonitoringTemplateColumn("cpu_usage_percent", "CPU 利用率"),
			jobMonitoringTemplateColumn("memory", "作业内存"),
			jobMonitoringTemplateColumn("read_bps", "读取"),
			jobMonitoringTemplateColumn("write_bps", "写入"),
			jobMonitoringTemplateColumn("processes", "进程"),
			jobMonitoringTemplateColumn("allocated_gpu", "申请 GPU"),
			jobMonitoringTemplateColumn("gpu_usage_percent", "GPU 利用率"),
			jobMonitoringTemplateColumn("gpu_memory", "GPU 显存"),
			jobMonitoringTemplateColumn("gpu_processes", "GPU 进程"),
			jobMonitoringTemplateColumn("gpu_identity", "GPU 序号"),
			jobMonitoringTemplateColumn("observed_at", "观测时间"),
		},
		"queries":        defaultJobMonitoringTemplateQueries(),
		"derived_fields": defaultJobMonitoringTemplateDerivedFields(),
	}
}

func jobMonitoringTemplateColumn(key string, title string) models.JSONB {
	column := models.JSONB{"key": key, "title": title, "enabled": true}
	if tooltip := defaultJobMonitoringColumnTooltip(key); tooltip != "" {
		column["tooltip_template"] = tooltip
	}
	if variables := defaultJobMonitoringTooltipVariables(key); len(variables) > 0 {
		items := make([]any, 0, len(variables))
		for _, variable := range variables {
			items = append(items, models.JSONB{
				"name":   variable.Name,
				"title":  variable.Title,
				"source": variable.Source,
				"format": variable.Format,
				"join":   variable.Join,
			})
		}
		column["tooltip_variables"] = items
	}
	return column
}

func defaultJobMonitoringTemplateQueries() []any {
	queries := defaultJobMonitoringQueries()
	items := make([]any, 0, len(queries))
	for _, query := range queries {
		items = append(items, models.JSONB{
			"kind":        query.Kind,
			"title":       query.Title,
			"query":       query.Query,
			"enabled":     query.Enabled,
			"description": query.Description,
		})
	}
	return items
}

func defaultJobMonitoringTemplateDerivedFields() []any {
	fields := defaultJobMonitoringDerivedFields()
	items := make([]any, 0, len(fields))
	for _, field := range fields {
		rules := make([]any, 0, len(field.Rules))
		for _, rule := range field.Rules {
			rules = append(rules, models.JSONB{
				"field":    rule.Field,
				"operator": rule.Operator,
				"value":    rule.Value,
				"result":   rule.Result,
				"template": rule.Template,
			})
		}
		items = append(items, models.JSONB{
			"key":           field.Key,
			"title":         field.Title,
			"type":          field.Type,
			"template":      field.Template,
			"default_value": field.DefaultValue,
			"rules":         rules,
		})
	}
	return items
}

func defaultMonitoringPanelGroups() []MonitoringPanelGroup {
	return []MonitoringPanelGroup{
		{
			Type:        "system_resource",
			Title:       "集群资源监控",
			Description: "集群整体平均资源使用率、平均负载和总网络传输趋势",
			Blocks: []MonitoringTemplateBlock{
				MonitoringTemplateBlock(monitoringImportPanel("cpu_usage", "集群平均 CPU 使用率", "line_chart", "%", `(1 - avg by (cluster) (rate(node_cpu_seconds_total{cluster="$cluster",mode="idle"}[5m]))) * 100`, `(1 - avg (rate(node_cpu_seconds_total{cluster="$cluster",instance="$instance",mode="idle"}[5m]))) * 100`)),
				MonitoringTemplateBlock(monitoringImportPanel("memory_usage", "集群整体内存使用率", "line_chart", "%", `(1 - sum by (cluster) (node_memory_MemAvailable_bytes{cluster="$cluster"}) / sum by (cluster) (node_memory_MemTotal_bytes{cluster="$cluster"})) * 100`, `(1 - node_memory_MemAvailable_bytes{cluster="$cluster",instance="$instance"} / node_memory_MemTotal_bytes{cluster="$cluster",instance="$instance"}) * 100`)),
				MonitoringTemplateBlock(monitoringImportPanel("load1", "集群平均 Load1", "line_chart", "", `avg by (cluster) (ce_node_load1{cluster="$cluster"})`, `ce_node_load1{cluster="$cluster",instance=~"$hostname:.*"} or node_load1{cluster="$cluster",instance="$instance"}`)),
				MonitoringTemplateBlock(monitoringImportPanel("network_rx", "集群总接收带宽", "line_chart", "B/s", `sum by (cluster) (rate(node_network_receive_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))`, `sum (rate(node_network_receive_bytes_total{cluster="$cluster",instance="$instance",device!~"lo|docker.*|veth.*|br.*"}[5m]))`)),
				MonitoringTemplateBlock(monitoringImportPanel("network_tx", "集群总发送带宽", "line_chart", "B/s", `sum by (cluster) (rate(node_network_transmit_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))`, `sum (rate(node_network_transmit_bytes_total{cluster="$cluster",instance="$instance",device!~"lo|docker.*|veth.*|br.*"}[5m]))`)),
			},
		},
	}
}

func monitoringPanelGroupsFromBindings(cluster models.Cluster, nodes []models.Node) []MonitoringPanelGroup {
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Preload("Template").
		Where("metric_template_bindings.enabled = ?", true).
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_templates.enabled = ? AND metric_templates.type IN ?", true, monitoringPanelTemplateTypes()).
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
				result = append(result, block)
			}
		}
	}
	return result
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
	var variables []models.PlatformVariable
	if err := database.DB.Where("enabled = ? AND source_type = ?", true, "promql").Find(&variables).Error; err != nil {
		return index
	}
	for _, variable := range variables {
		if blockKey := configString(variable.Config, "block_key", ""); blockKey != "" {
			index.byBlockKey[blockKey] = variable
		}
		if field := configString(variable.Config, "field", ""); field != "" {
			index.byBlockKey[field] = variable
		}
		if query := normalizePromQLForLookup(configString(variable.Config, "query", "")); query != "" {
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
		variable, ok = index.byQuery[normalizePromQLForLookup(blockString(block, "query"))]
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
		byQuery[normalizePromQLForLookup(item.Query)] = item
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
				variable, matched = byQuery[normalizePromQLForLookup(stringFromMap(map[string]any(nextQuery), "query"))]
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

func normalizePromQLForLookup(query string) string {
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

func metricTemplateBindingFromRequest(req MetricTemplateBindingRequest) (models.MetricTemplateBinding, error) {
	var template models.MetricTemplate
	if err := database.DB.Where("id = ?", req.TemplateID).First(&template).Error; err != nil {
		return models.MetricTemplateBinding{}, errInvalidQuery("metric template not found")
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
		TemplateID: req.TemplateID,
		TargetType: targetType,
		Role:       strings.TrimSpace(req.Role),
		Selector:   ensureJSONB(req.Selector),
		Priority:   req.Priority,
		Enabled:    req.Enabled,
	}
	if targetType == "cluster" || targetType == "label" {
		item.ClusterID = req.ClusterID
	}
	if targetType == "node" {
		item.NodeID = req.NodeID
	}
	return item, nil
}
