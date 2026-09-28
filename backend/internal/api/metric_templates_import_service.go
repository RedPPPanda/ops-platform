package api

import (
	"fmt"
	"log"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

type monitoringTemplateImportOptions struct {
	Source        string
	Replace       bool
	RequireSource bool
}

// importMonitoringTemplatesForCluster is the shared implementation used by
// both the manual import endpoint and datasource-triggered initialization.
func importMonitoringTemplatesForCluster(cluster models.Cluster, options monitoringTemplateImportOptions) (ImportMonitoringTemplatesResponse, error) {
	response := ImportMonitoringTemplatesResponse{
		ClusterID:   cluster.ID,
		TemplateIDs: []uint{},
		Messages:    []string{},
	}

	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		return response, fmt.Errorf("projection before monitoring import failed: %w", err)
	}

	items := []monitoringTemplateImportItem{}
	source := strings.TrimSpace(options.Source)
	if source != "" {
		fileItems, messages, ok := loadMonitoringTemplateImportItems(source, cluster)
		if ok {
			items = fileItems
			response.Messages = append(response.Messages, messages...)
		} else {
			response.Messages = append(response.Messages, "未找到监控模板配置文件，未导入任何模板："+source)
			if options.RequireSource {
				return response, fmt.Errorf("monitoring template source not found: %s", source)
			}
		}
		if len(items) > 0 {
			response.Messages = append(response.Messages, "已从配置文件导入监控模板")
		}
	} else {
		response.Messages = append(response.Messages, "未指定监控模板配置源，未导入任何模板")
		if options.RequireSource {
			return response, fmt.Errorf("monitoring template source is required")
		}
	}

	if len(items) == 0 {
		return response, nil
	}

	tx := database.DB.Begin()
	if tx.Error != nil {
		return response, fmt.Errorf("begin monitoring template import failed: %w", tx.Error)
	}
	if options.Replace {
		result := tx.Model(&models.MetricTemplateBinding{}).
			Where("definition_source = ? AND target_type = ? AND cluster_id = ?", metricTemplateBindingDefinitionSource, "cluster", cluster.ID).
			Where("template_id IN (?)", tx.Model(&models.MetricTemplate{}).Select("id").Where("definition_source = ? AND type IN ?", metricTemplateDefinitionSource, monitoringAllTemplateTypes())).
			Update("enabled", false)
		if result.Error != nil {
			tx.Rollback()
			return response, fmt.Errorf("disable old monitoring template bindings failed: %w", result.Error)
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
				return response, fmt.Errorf("create monitoring template %q failed: %w", item.Name, err)
			}
			response.CreatedTemplates++
		} else {
			template.DefinitionSource = metricTemplateDefinitionSource
			template.DefinitionKey = defaultString(template.DefinitionKey, metricTemplateConfigKey(item.Name, template.ID))
			template.Enabled = true
			template.Config = item.Config
			template.Description = item.Description
			if err := tx.Save(&template).Error; err != nil {
				tx.Rollback()
				return response, fmt.Errorf("update monitoring template %q failed: %w", item.Name, err)
			}
			response.SkippedTemplates++
		}
		if template.DefinitionKey == "" || template.DefinitionKey == "metric-template-0" {
			template.DefinitionKey = metricTemplateConfigKey(template.Name, template.ID)
			if err := tx.Model(&template).Updates(map[string]any{"definition_source": metricTemplateDefinitionSource, "definition_key": template.DefinitionKey}).Error; err != nil {
				tx.Rollback()
				return response, fmt.Errorf("set monitoring template key %q failed: %w", item.Name, err)
			}
		}
		if err := writeMetricTemplateConfigFile(template); err != nil {
			tx.Rollback()
			return response, fmt.Errorf("write monitoring template config %q failed: %w", item.Name, err)
		}
		response.TemplateIDs = append(response.TemplateIDs, template.ID)

		var count int64
		if err := tx.Model(&models.MetricTemplateBinding{}).
			Where("definition_source = ? AND template_id = ? AND target_type = ? AND cluster_id = ?", metricTemplateBindingDefinitionSource, template.ID, "cluster", cluster.ID).
			Count(&count).Error; err != nil {
			tx.Rollback()
			return response, fmt.Errorf("count monitoring template bindings for %q failed: %w", item.Name, err)
		}
		if count > 0 {
			var binding models.MetricTemplateBinding
			if err := tx.Where("definition_source = ? AND template_id = ? AND target_type = ? AND cluster_id = ?", metricTemplateBindingDefinitionSource, template.ID, "cluster", cluster.ID).First(&binding).Error; err != nil {
				tx.Rollback()
				return response, fmt.Errorf("load monitoring template binding for %q failed: %w", item.Name, err)
			}
			binding.Enabled = true
			binding.Priority = item.Priority
			if binding.DefinitionKey == "" {
				binding.DefinitionKey = metricTemplateBindingConfigKey(binding)
			}
			if err := tx.Model(&binding).Updates(map[string]any{"enabled": true, "priority": item.Priority}).Error; err != nil {
				tx.Rollback()
				return response, fmt.Errorf("update monitoring template binding for %q failed: %w", item.Name, err)
			}
			if err := writeMetricTemplateBindingConfigFileWithTemplateKey(binding, template.DefinitionKey); err != nil {
				tx.Rollback()
				return response, fmt.Errorf("write monitoring template binding for %q failed: %w", item.Name, err)
			}
			response.UpdatedBindings++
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
			return response, fmt.Errorf("create monitoring template binding for %q failed: %w", item.Name, err)
		}
		if err := writeMetricTemplateBindingConfigFileWithTemplateKey(binding, template.DefinitionKey); err != nil {
			tx.Rollback()
			return response, fmt.Errorf("write monitoring template binding for %q failed: %w", item.Name, err)
		}
		response.CreatedBindings++
	}

	if err := tx.Commit().Error; err != nil {
		return response, fmt.Errorf("commit monitoring template import failed: %w", err)
	}
	if err := forceSyncMetricTemplateAndBindingProjections(); err != nil {
		return response, fmt.Errorf("projection after monitoring import failed: %w", err)
	}
	return response, nil
}

func forceSyncMetricTemplateAndBindingProjections() error {
	if err := forceSyncMetricTemplateConfigProjection(); err != nil {
		return fmt.Errorf("metric_templates: %w", err)
	}
	if err := forceSyncMetricTemplateBindingConfigProjection(); err != nil {
		return fmt.Errorf("metric_template_bindings: %w", err)
	}
	return nil
}

func initializeUnifiedExporterForNewClusters(dataSource models.DataSource, clusterIDs []uint) error {
	if !strings.EqualFold(strings.TrimSpace(dataSource.Type), "prometheus") {
		return nil
	}
	for _, clusterID := range uniqueUint(clusterIDs) {
		var cluster models.Cluster
		if err := database.DB.Where("id = ?", clusterID).First(&cluster).Error; err != nil {
			log.Printf("automatic unified_exporter initialization failed datasource=%s cluster_id=%d stage=cluster_lookup error=%v", dataSource.DefinitionKey, clusterID, err)
			return fmt.Errorf("cluster %d lookup failed: %w", clusterID, err)
		}
		log.Printf("automatic unified_exporter initialization started datasource=%s cluster=%s stage=import", dataSource.DefinitionKey, cluster.Code)
		if _, err := importMonitoringTemplatesForCluster(cluster, monitoringTemplateImportOptions{Source: "unified_exporter", RequireSource: true}); err != nil {
			stage := "import"
			if strings.Contains(err.Error(), "projection") {
				stage = "projection"
			}
			log.Printf("automatic unified_exporter initialization failed datasource=%s cluster=%s stage=%s error=%v", dataSource.DefinitionKey, cluster.Code, stage, err)
			return fmt.Errorf("cluster %s monitoring initialization failed: %w", cluster.Code, err)
		}
		log.Printf("automatic unified_exporter initialization completed datasource=%s cluster=%s stage=projection", dataSource.DefinitionKey, cluster.Code)
	}
	return nil
}
