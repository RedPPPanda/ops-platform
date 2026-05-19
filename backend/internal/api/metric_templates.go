package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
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
	ClusterID uint `json:"cluster_id" binding:"required"`
}

type MigrateMetricProfilesRequest struct {
	ProfileID *uint `json:"profile_id"`
	DryRun    bool  `json:"dry_run"`
}

type ImportMonitoringTemplatesResponse struct {
	ClusterID        uint     `json:"cluster_id"`
	CreatedTemplates int      `json:"created_templates"`
	CreatedBindings  int      `json:"created_bindings"`
	SkippedTemplates int      `json:"skipped_templates"`
	TemplateIDs      []uint   `json:"template_ids"`
	Messages         []string `json:"messages"`
}

type MigrateMetricProfilesResponse struct {
	ScannedProfiles  int      `json:"scanned_profiles"`
	CreatedTemplates int      `json:"created_templates"`
	UpdatedTemplates int      `json:"updated_templates"`
	CreatedBindings  int      `json:"created_bindings"`
	UpdatedBindings  int      `json:"updated_bindings"`
	SkippedConfigs   int      `json:"skipped_configs"`
	TemplateIDs      []uint   `json:"template_ids"`
	Messages         []string `json:"messages"`
	DryRun           bool     `json:"dry_run"`
}

type MonitoringPanelGroup struct {
	Type        string                    `json:"type"`
	Title       string                    `json:"title"`
	Description string                    `json:"description"`
	Panels      []MonitoringTemplatePanel `json:"panels"`
}

type MonitoringTemplatePanel struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	Unit      string `json:"unit"`
	Query     string `json:"query"`
	NodeQuery string `json:"node_query"`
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

	groups := defaultMonitoringPanelGroups()
	templateGroups := monitoringPanelGroupsFromBindings(cluster, nodes)
	for _, group := range templateGroups {
		groups = mergeMonitoringPanelGroup(groups, group)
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
	for _, item := range monitoringTemplateImportItems(cluster) {
		var template models.MetricTemplate
		err := database.DB.Where("name = ? AND type = ?", item.Name, item.Type).First(&template).Error
		if err != nil {
			template = models.MetricTemplate{
				Name:        item.Name,
				Type:        item.Type,
				Enabled:     true,
				Config:      item.Config,
				Description: item.Description,
			}
			if err := database.DB.Create(&template).Error; err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "create monitoring template failed"})
				return
			}
			response.CreatedTemplates += 1
		} else {
			template.Enabled = true
			template.Config = item.Config
			template.Description = item.Description
			if err := database.DB.Save(&template).Error; err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "update monitoring template failed"})
				return
			}
			response.SkippedTemplates += 1
		}
		response.TemplateIDs = append(response.TemplateIDs, template.ID)

		var count int64
		if err := database.DB.Model(&models.MetricTemplateBinding{}).
			Where("template_id = ? AND target_type = ? AND cluster_id = ?", template.ID, "cluster", cluster.ID).
			Count(&count).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "count monitoring template bindings failed"})
			return
		}
		if count > 0 {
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
		if err := database.DB.Create(&binding).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "create monitoring template binding failed"})
			return
		}
		response.CreatedBindings += 1
	}

	c.JSON(http.StatusOK, response)
}

func MigrateMetricProfilesToTemplates(c *gin.Context) {
	var req MigrateMetricProfilesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	query := database.DB.Model(&models.MetricProfile{}).Preload("Cluster").Preload("Node").Order("priority ASC, id ASC")
	if req.ProfileID != nil && *req.ProfileID > 0 {
		query = query.Where("id = ?", *req.ProfileID)
	}

	var profiles []models.MetricProfile
	if err := query.Find(&profiles).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list metric profiles failed"})
		return
	}

	response := MigrateMetricProfilesResponse{
		TemplateIDs: []uint{},
		Messages:    []string{},
		DryRun:      req.DryRun,
	}
	for _, profile := range profiles {
		response.ScannedProfiles += 1
		items := metricTemplateMigrationItems(profile)
		if len(items) == 0 {
			response.Messages = append(response.Messages, "兼容配置 "+profile.Name+" 没有可迁移的面板或节点健康列")
			continue
		}
		for _, item := range items {
			if req.DryRun {
				response.SkippedConfigs += 1
				response.Messages = append(response.Messages, "预览迁移："+item.Name)
				continue
			}

			template, created, err := upsertMigratedMetricTemplate(item)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "migrate metric template failed"})
				return
			}
			if created {
				response.CreatedTemplates += 1
			} else {
				response.UpdatedTemplates += 1
			}
			response.TemplateIDs = append(response.TemplateIDs, template.ID)

			binding, bindingCreated, err := upsertMigratedMetricTemplateBinding(profile, template.ID)
			if err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "migrate metric template binding failed"})
				return
			}
			if bindingCreated {
				response.CreatedBindings += 1
			} else if binding.ID > 0 {
				response.UpdatedBindings += 1
			}
		}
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

func metricTemplateMigrationItems(profile models.MetricProfile) []monitoringTemplateImportItem {
	config := ensureJSONB(profile.Config)
	items := []monitoringTemplateImportItem{}
	for _, spec := range []struct {
		ConfigKey string
		Type      string
		Suffix    string
		Title     string
		Field     string
	}{
		{ConfigKey: "cluster_panels", Type: "cluster_panel", Suffix: "集群面板", Title: "集群监控", Field: "panels"},
		{ConfigKey: "node_panels", Type: "node_panel", Suffix: "节点面板", Title: "节点监控", Field: "panels"},
		{ConfigKey: "panels", Type: "node_panel", Suffix: "通用面板", Title: "节点监控", Field: "panels"},
		{ConfigKey: "node_table_columns", Type: "node_health_table", Suffix: "节点健康配置", Title: "节点健康列表", Field: "columns"},
	} {
		rawItems := metricTemplateRawItems(config, spec.ConfigKey)
		if len(rawItems) == 0 {
			continue
		}
		templateConfig := models.JSONB{
			"title":                    spec.Title,
			spec.Field:                 rawItems,
			"migrated_from":            "metric_profile",
			"migrated_from_profile_id": profile.ID,
			"source_config_key":        spec.ConfigKey,
		}
		items = append(items, monitoringTemplateImportItem{
			Name:        migratedMetricTemplateName(profile, spec.Suffix),
			Type:        spec.Type,
			Description: migratedMetricTemplateDescription(profile, spec.ConfigKey),
			Priority:    profile.Priority,
			Config:      templateConfig,
		})
	}
	return items
}

func metricTemplateRawItems(config models.JSONB, key string) []any {
	raw, ok := config[key]
	if !ok || raw == nil {
		return []any{}
	}
	values, ok := raw.([]any)
	if !ok {
		return []any{}
	}
	result := make([]any, 0, len(values))
	for _, value := range values {
		item, ok := value.(map[string]any)
		if !ok {
			continue
		}
		query, _ := item["query"].(string)
		if strings.TrimSpace(query) == "" {
			continue
		}
		key, _ := item["key"].(string)
		if strings.TrimSpace(key) == "" {
			continue
		}
		result = append(result, models.JSONB(item))
	}
	return result
}

func migratedMetricTemplateName(profile models.MetricProfile, suffix string) string {
	name := strings.TrimSpace(profile.Name)
	if name == "" {
		name = "兼容配置"
	}
	return name + " " + suffix
}

func migratedMetricTemplateDescription(profile models.MetricProfile, configKey string) string {
	description := strings.TrimSpace(profile.Description)
	if description == "" {
		description = "由兼容配置迁移"
	} else {
		description = "由兼容配置迁移：" + description
	}
	return description + "；来源字段：" + configKey
}

func upsertMigratedMetricTemplate(item monitoringTemplateImportItem) (models.MetricTemplate, bool, error) {
	var template models.MetricTemplate
	err := database.DB.Where("name = ? AND type = ?", item.Name, item.Type).First(&template).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return models.MetricTemplate{}, false, err
		}
		template = models.MetricTemplate{
			Name:        item.Name,
			Type:        item.Type,
			Enabled:     true,
			Config:      item.Config,
			Description: item.Description,
		}
		return template, true, database.DB.Create(&template).Error
	}
	template.Enabled = true
	template.Config = item.Config
	template.Description = item.Description
	return template, false, database.DB.Save(&template).Error
}

func upsertMigratedMetricTemplateBinding(profile models.MetricProfile, templateID uint) (models.MetricTemplateBinding, bool, error) {
	targetType := defaultString(profile.ScopeType, "global")
	if targetType != "global" && targetType != "cluster" && targetType != "node" {
		targetType = "global"
	}
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Where("template_id = ? AND target_type = ?", templateID, targetType).Find(&bindings).Error; err != nil {
		return models.MetricTemplateBinding{}, false, err
	}
	for _, binding := range bindings {
		if migratedBindingMatchesProfile(binding, profile, targetType) {
			binding.ClusterID = nil
			binding.NodeID = nil
			if targetType == "cluster" {
				binding.ClusterID = profile.ClusterID
			}
			if targetType == "node" {
				binding.NodeID = profile.NodeID
			}
			binding.Priority = migratedMetricTemplateBindingPriority(profile.Priority)
			binding.Enabled = profile.Enabled
			binding.Selector = models.JSONB{}
			binding.Role = ""
			return binding, false, database.DB.Save(&binding).Error
		}
	}

	binding := models.MetricTemplateBinding{
		TemplateID: templateID,
		TargetType: targetType,
		Selector:   models.JSONB{},
		Priority:   migratedMetricTemplateBindingPriority(profile.Priority),
		Enabled:    profile.Enabled,
	}
	if targetType == "cluster" {
		binding.ClusterID = profile.ClusterID
	}
	if targetType == "node" {
		binding.NodeID = profile.NodeID
	}
	return binding, true, database.DB.Create(&binding).Error
}

func migratedMetricTemplateBindingPriority(priority int) int {
	if priority <= 0 {
		priority = 100
	}
	return priority + 1000
}

func migratedBindingMatchesProfile(binding models.MetricTemplateBinding, profile models.MetricProfile, targetType string) bool {
	switch targetType {
	case "global":
		return binding.ClusterID == nil && binding.NodeID == nil
	case "cluster":
		return binding.ClusterID != nil && profile.ClusterID != nil && *binding.ClusterID == *profile.ClusterID
	case "node":
		return binding.NodeID != nil && profile.NodeID != nil && *binding.NodeID == *profile.NodeID
	default:
		return false
	}
}

func monitoringTemplateImportItems(cluster models.Cluster) []monitoringTemplateImportItem {
	prefix := cluster.Code
	if prefix == "" {
		prefix = cluster.Name
	}
	return []monitoringTemplateImportItem{
		{
			Name:        prefix + " 性能监控",
			Type:        "cluster_panel",
			Description: "当前集群 CPU、内存和负载趋势，用于容量规划和性能分析",
			Priority:    100,
			Config: models.JSONB{
				"title": "性能监控",
				"panels": []any{
					monitoringImportPanel("cpu_usage", "CPU 使用率", "line", "%", `(1 - avg by (cluster) (rate(node_cpu_seconds_total{cluster="$cluster",mode="idle"}[5m]))) * 100`, `(1 - avg (rate(node_cpu_seconds_total{cluster="$cluster",instance="$instance",mode="idle"}[5m]))) * 100`),
					monitoringImportPanel("memory_usage", "内存使用率", "line", "%", `(1 - sum by (cluster) (node_memory_MemAvailable_bytes{cluster="$cluster"}) / sum by (cluster) (node_memory_MemTotal_bytes{cluster="$cluster"})) * 100`, `(1 - node_memory_MemAvailable_bytes{cluster="$cluster",instance="$instance"} / node_memory_MemTotal_bytes{cluster="$cluster",instance="$instance"}) * 100`),
					monitoringImportPanel("load1", "平均 Load1", "line", "", `avg by (cluster) (ce_node_load1{cluster="$cluster"}) or avg by (cluster) (node_load1{cluster="$cluster"})`, `ce_node_load1{cluster="$cluster",instance=~"$hostname:.*"} or node_load1{cluster="$cluster",instance="$instance"}`),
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
				"panels": []any{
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
			Description: "当前集群电压、温度、风扇转速等硬件传感器趋势",
			Priority:    130,
			Config: models.JSONB{
				"title": "硬件监控",
				"panels": []any{
					monitoringImportPanel("inlet_temperature", "进风温度", "line", "C", `avg by (cluster) (ipmi_inlet_temp_celsius{cluster="$cluster"})`, `avg (ipmi_inlet_temp_celsius{cluster="$cluster",node="$hostname"}) or avg (ipmi_inlet_temp_celsius{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("outlet_temperature", "出风温度", "line", "C", `avg by (cluster) (ipmi_outlet_temp_celsius{cluster="$cluster"})`, `avg (ipmi_outlet_temp_celsius{cluster="$cluster",node="$hostname"}) or avg (ipmi_outlet_temp_celsius{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("fan_speed", "风扇转速", "line", "RPM", `avg by (cluster) (ipmi_fan_speed_rpm{cluster="$cluster"})`, `avg (ipmi_fan_speed_rpm{cluster="$cluster",node="$hostname"}) or avg (ipmi_fan_speed_rpm{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("node_power", "整机功耗", "line", "W", `avg by (cluster) (ipmi_power_watts{cluster="$cluster",sensor="Power"}) or avg by (cluster) (ipmi_total_power_watts{cluster="$cluster"})`, `avg (ipmi_power_watts{cluster="$cluster",node="$hostname",sensor="Power"}) or avg (ipmi_power_watts{cluster="$cluster",instance=~"$hostname:.*",sensor="Power"}) or avg (ipmi_total_power_watts{cluster="$cluster",node="$hostname"}) or avg (ipmi_total_power_watts{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("psu1_power", "PSU1 功耗", "line", "W", `avg by (cluster) (ipmi_power_watts{cluster="$cluster",sensor="Power1"})`, `avg (ipmi_power_watts{cluster="$cluster",node="$hostname",sensor="Power1"}) or avg (ipmi_power_watts{cluster="$cluster",instance=~"$hostname:.*",sensor="Power1"})`),
					monitoringImportPanel("psu2_power", "PSU2 功耗", "line", "W", `avg by (cluster) (ipmi_power_watts{cluster="$cluster",sensor="Power2"})`, `avg (ipmi_power_watts{cluster="$cluster",node="$hostname",sensor="Power2"}) or avg (ipmi_power_watts{cluster="$cluster",instance=~"$hostname:.*",sensor="Power2"})`),
					monitoringImportPanel("gpu_ipmi_temperature", "IPMI GPU 温度", "line", "C", `avg by (cluster) (ipmi_gpu_temp_celsius{cluster="$cluster"})`, `avg (ipmi_gpu_temp_celsius{cluster="$cluster",node="$hostname"}) or avg (ipmi_gpu_temp_celsius{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpu_ipmi_power", "IPMI GPU 功率", "line", "W", `avg by (cluster) (ipmi_gpu_power_watts{cluster="$cluster"})`, `avg (ipmi_gpu_power_watts{cluster="$cluster",node="$hostname"}) or avg (ipmi_gpu_power_watts{cluster="$cluster",instance=~"$hostname:.*"})`),
				},
			},
		},
		{
			Name:        prefix + " 存储监控",
			Type:        "storage_panel",
			Description: "当前集群文件系统容量、inode、磁盘吞吐和 IO wait 趋势；不包含 Lustre 专用指标",
			Priority:    140,
			Config: models.JSONB{
				"title": "存储和文件系统监控",
				"panels": []any{
					monitoringImportPanel("gpfs_usage", "GPFS 容量使用率", "line", "%", `avg by (cluster) (gpfs:fs:usage_ratio{cluster="$cluster"} * 100) or avg by (cluster) (gpfs_fs_used_inodes{cluster="$cluster"} / gpfs_fs_inodes{cluster="$cluster"} * 100)`, ``),
					monitoringImportPanel("gpfs_read_bps", "GPFS 读取", "line", "B/s", `sum by (cluster) (gpfs_api_cluster_read_bps{cluster="$cluster"}) or sum by (cluster) (gpfs_api_cluster_read_bytes_per_second{cluster="$cluster"})`, `sum (gpfs_api_node_read_bps{cluster="$cluster",node="$hostname"}) or sum (gpfs_api_node_read_bps{cluster="$cluster",instance=~"$hostname:.*"}) or sum (gpfs_api_node_read_bytes_per_second{cluster="$cluster",node="$hostname"}) or sum (gpfs_api_node_read_bytes_per_second{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpfs_write_bps", "GPFS 写入", "line", "B/s", `sum by (cluster) (gpfs_api_cluster_write_bps{cluster="$cluster"}) or sum by (cluster) (gpfs_api_cluster_write_bytes_per_second{cluster="$cluster"})`, `sum (gpfs_api_node_write_bps{cluster="$cluster",node="$hostname"}) or sum (gpfs_api_node_write_bps{cluster="$cluster",instance=~"$hostname:.*"}) or sum (gpfs_api_node_write_bytes_per_second{cluster="$cluster",node="$hostname"}) or sum (gpfs_api_node_write_bytes_per_second{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpfs_read_iops", "GPFS 读 IOPS", "line", "", `sum by (cluster) (gpfs_api_cluster_read_iops{cluster="$cluster"})`, `sum (gpfs_api_node_read_iops{cluster="$cluster",node="$hostname"}) or sum (gpfs_api_node_read_iops{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpfs_write_iops", "GPFS 写 IOPS", "line", "", `sum by (cluster) (gpfs_api_cluster_write_iops{cluster="$cluster"})`, `sum (gpfs_api_node_write_iops{cluster="$cluster",node="$hostname"}) or sum (gpfs_api_node_write_iops{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("gpfs_waiters", "GPFS Waiters", "line", "", `sum by (cluster) (gpfs_waiter_info_count{cluster="$cluster"})`, `sum (gpfs_waiter_info_count{cluster="$cluster",node="$hostname"}) or sum (gpfs_waiter_info_count{cluster="$cluster",instance=~"$hostname:.*"})`),
				},
			},
		},
		{
			Name:        prefix + " 作业调度监控",
			Type:        "job_panel",
			Description: "当前集群 Slurm 作业数量、排队时间、核数分配和核心小时趋势",
			Priority:    150,
			Config: models.JSONB{
				"title": "作业调度监控",
				"panels": []any{
					monitoringImportPanel("running_jobs", "运行作业数", "line", "", `sum by (cluster) (slurm_queue_running{cluster="$cluster"}) or sum by (cluster) (slurm_account_jobs_running{cluster="$cluster"})`, `sum (slurm_real_program_local_job_present{cluster="$cluster",instance=~"$hostname:.*"})`),
					monitoringImportPanel("pending_jobs", "排队作业数", "line", "", `sum by (cluster) (slurm_queue_pending{cluster="$cluster"}) or sum by (cluster) (slurm_account_jobs_pending{cluster="$cluster"})`, ``),
					monitoringImportPanel("allocated_cores", "已分配核数", "line", "", `sum by (cluster) (slurm_cpus_alloc{cluster="$cluster"}) or sum by (cluster) (slurm_cores_running{cluster="$cluster"})`, `sum (slurm_node_cpu_alloc{cluster="$cluster",node="$hostname"})`),
					monitoringImportPanel("allocated_gpus", "已分配 GPU", "line", "", `sum by (cluster) (slurm_gpus_alloc{cluster="$cluster"}) or sum by (cluster) (slurm:gpu:alloc{cluster="$cluster"})`, ``),
					monitoringImportPanel("gpu_utilization_slurm", "Slurm GPU 利用率", "line", "%", `avg by (cluster) (slurm_gpus_utilization{cluster="$cluster"}) or avg by (cluster) (slurm:gpu:util_ratio{cluster="$cluster"} * 100)`, ``),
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
	}
}

func monitoringImportPanel(key string, title string, panelType string, unit string, query string, nodeQuery string) models.JSONB {
	return models.JSONB{
		"key":        key,
		"title":      title,
		"type":       panelType,
		"unit":       unit,
		"query":      query,
		"node_query": nodeQuery,
	}
}

func monitoringImportPanelWithTTL(key string, title string, panelType string, unit string, query string, nodeQuery string, ttlSeconds int) models.JSONB {
	panel := monitoringImportPanel(key, title, panelType, unit, query, nodeQuery)
	panel["ttl_seconds"] = ttlSeconds
	return panel
}

func defaultMonitoringPanelGroups() []MonitoringPanelGroup {
	return []MonitoringPanelGroup{
		{
			Type:        "system_resource",
			Title:       "系统资源监控",
			Description: "操作系统资源总览、整体负载和网络传输趋势",
			Panels: []MonitoringTemplatePanel{
				{Key: "cpu_usage", Title: "CPU 使用率", Type: "line", Unit: "%", Query: `(1 - avg by (cluster) (rate(node_cpu_seconds_total{cluster="$cluster",mode="idle"}[5m]))) * 100`, NodeQuery: `(1 - avg (rate(node_cpu_seconds_total{cluster="$cluster",instance="$instance",mode="idle"}[5m]))) * 100`},
				{Key: "memory_usage", Title: "内存使用率", Type: "line", Unit: "%", Query: `(1 - sum by (cluster) (node_memory_MemAvailable_bytes{cluster="$cluster"}) / sum by (cluster) (node_memory_MemTotal_bytes{cluster="$cluster"})) * 100`, NodeQuery: `(1 - node_memory_MemAvailable_bytes{cluster="$cluster",instance="$instance"} / node_memory_MemTotal_bytes{cluster="$cluster",instance="$instance"}) * 100`},
				{Key: "load1", Title: "平均 Load1", Type: "line", Unit: "", Query: `avg by (cluster) (ce_node_load1{cluster="$cluster"})`, NodeQuery: `ce_node_load1{cluster="$cluster",instance=~"$hostname:.*"} or node_load1{cluster="$cluster",instance="$instance"}`},
				{Key: "network_rx", Title: "网络接收", Type: "line", Unit: "B/s", Query: `sum by (cluster) (rate(node_network_receive_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))`, NodeQuery: `sum (rate(node_network_receive_bytes_total{cluster="$cluster",instance="$instance",device!~"lo|docker.*|veth.*|br.*"}[5m]))`},
				{Key: "network_tx", Title: "网络发送", Type: "line", Unit: "B/s", Query: `sum by (cluster) (rate(node_network_transmit_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))`, NodeQuery: `sum (rate(node_network_transmit_bytes_total{cluster="$cluster",instance="$instance",device!~"lo|docker.*|veth.*|br.*"}[5m]))`},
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
			Panels:      monitoringTemplatePanels(binding.Template.Config),
		}
		if title, ok := selectorString(binding.Template.Config, "title"); ok && title != "" {
			group.Title = title
		}
		if len(group.Panels) == 0 {
			continue
		}
		groups = append(groups, group)
	}
	return groups
}

func monitoringPanelTemplateTypes() []string {
	return []string{"cluster_panel", "gpu_panel", "hardware_panel", "storage_panel", "job_panel", "user_panel", "custom"}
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

func monitoringTemplatePanels(config models.JSONB) []MonitoringTemplatePanel {
	panels := metricPanelsFrom(config, "panels")
	nodeQueries := monitoringPanelNodeQueries(config, "panels")
	if len(panels) == 0 {
		panels = metricPanelsFrom(config, "trends")
		nodeQueries = monitoringPanelNodeQueries(config, "trends")
	}

	result := make([]MonitoringTemplatePanel, 0, len(panels))
	seen := map[string]struct{}{}
	for _, panel := range panels {
		if panel.Key == "" || panel.Query == "" {
			continue
		}
		if _, ok := seen[panel.Key]; ok {
			continue
		}
		seen[panel.Key] = struct{}{}
		result = append(result, MonitoringTemplatePanel{
			Key:       panel.Key,
			Title:     panel.Title,
			Type:      panel.Type,
			Unit:      panel.Unit,
			Query:     panel.Query,
			NodeQuery: nodeQueries[panel.Key],
		})
	}
	return result
}

func monitoringPanelNodeQueries(config models.JSONB, key string) map[string]string {
	result := map[string]string{}
	raw, ok := config[key]
	if !ok || raw == nil {
		return result
	}
	values, ok := raw.([]any)
	if !ok {
		return result
	}
	for index, value := range values {
		panelMap, ok := value.(map[string]any)
		if !ok {
			continue
		}
		nodeQuery, _ := panelMap["node_query"].(string)
		if strings.TrimSpace(nodeQuery) == "" {
			continue
		}
		panelKey, _ := panelMap["key"].(string)
		if strings.TrimSpace(panelKey) == "" {
			panelKey = "panel_" + strconv.Itoa(index+1)
		}
		result[strings.TrimSpace(panelKey)] = strings.TrimSpace(nodeQuery)
	}
	return result
}

func mergeMonitoringPanelGroup(groups []MonitoringPanelGroup, next MonitoringPanelGroup) []MonitoringPanelGroup {
	for index := range groups {
		if groups[index].Type != next.Type {
			continue
		}
		seen := map[string]struct{}{}
		for _, panel := range groups[index].Panels {
			seen[panel.Key] = struct{}{}
		}
		for _, panel := range next.Panels {
			if _, ok := seen[panel.Key]; ok {
				continue
			}
			groups[index].Panels = append(groups[index].Panels, panel)
		}
		return groups
	}
	return append(groups, next)
}

func metricTemplateFromRequest(req MetricTemplateRequest) models.MetricTemplate {
	return models.MetricTemplate{
		Name:        strings.TrimSpace(req.Name),
		Type:        strings.TrimSpace(req.Type),
		Enabled:     req.Enabled,
		Config:      ensureJSONB(req.Config),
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
