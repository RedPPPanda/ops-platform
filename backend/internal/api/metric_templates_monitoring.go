package api

import (
	"net/http"
	"strconv"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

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
			if err := writeMetricTemplateBindingConfigFileWithTemplateKey(binding, template.DefinitionKey); err != nil {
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
		if err := writeMetricTemplateBindingConfigFileWithTemplateKey(binding, template.DefinitionKey); err != nil {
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
