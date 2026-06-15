package api

import (
	"fmt"
	"sort"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func platformVariableReferences(variable models.PlatformVariable) ([]PlatformVariableReference, error) {
	index := platformVariableReferenceIndex{seen: map[string]struct{}{}}

	var templates []models.MetricTemplate
	if err := syncMetricTemplateConfigProjection(); err != nil {
		return nil, err
	}
	if err := database.DB.Where("definition_source = ?", metricTemplateDefinitionSource).Find(&templates).Error; err != nil {
		return nil, err
	}
	for _, item := range templates {
		index.addJSON(item.Config, variable.Key, PlatformVariableReference{
			SourceType:   "metric_template",
			SourceID:     item.ID,
			SourceName:   item.Name,
			RelationType: "template_config",
			Description:  "监控模板配置引用该变量。",
		})
	}

	var variables []models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND id <> ?", platformVariableDefinitionSource, variable.ID).Find(&variables).Error; err != nil {
		return nil, err
	}
	for _, item := range variables {
		index.addJSON(item.Config, variable.Key, PlatformVariableReference{
			SourceType:   "platform_variable",
			SourceID:     item.ID,
			SourceName:   item.Name,
			RelationType: "variable_dependency",
			Description:  "其他平台变量的来源、转换或展示配置引用该变量。",
		})
		index.addJSON(item.Dimensions, variable.Key, PlatformVariableReference{
			SourceType:   "platform_variable",
			SourceID:     item.ID,
			SourceName:   item.Name,
			RelationType: "variable_dimension",
			Description:  "其他平台变量的维度配置引用该变量。",
		})
	}

	var alertRules []models.AlertRule
	if err := syncAlertRuleConfigProjection(); err != nil {
		return nil, err
	}
	if err := database.DB.Where("definition_source = ?", alertRuleDefinitionSource).Find(&alertRules).Error; err != nil {
		return nil, err
	}
	for _, item := range alertRules {
		if item.VariableID != nil && *item.VariableID == variable.ID {
			index.add(PlatformVariableReference{
				SourceType:   "alert_rule",
				SourceID:     item.ID,
				SourceName:   item.Name,
				RelationType: "rule_variable",
				Path:         "variable_id",
				Description:  "告警规则直接绑定该变量。",
			})
		}
		index.addJSON(item.Selector, variable.Key, PlatformVariableReference{
			SourceType:   "alert_rule",
			SourceID:     item.ID,
			SourceName:   item.Name,
			RelationType: "rule_selector",
			Description:  "告警规则选择器引用该变量。",
		})
		index.addJSON(item.GroupBy, variable.Key, PlatformVariableReference{
			SourceType:   "alert_rule",
			SourceID:     item.ID,
			SourceName:   item.Name,
			RelationType: "rule_group_by",
			Description:  "告警规则分组配置引用该变量。",
		})
	}

	if err := addScheduledTaskConfigReferences(&index, variable); err != nil {
		return nil, err
	}

	var dataSources []models.DataSource
	if err := syncDataSourceConfigProjection(); err != nil {
		return nil, err
	}
	if err := database.DB.Where("definition_source = ?", dataSourceDefinitionSource).Find(&dataSources).Error; err != nil {
		return nil, err
	}
	for _, item := range dataSources {
		index.addJSON(item.Config, variable.Key, PlatformVariableReference{
			SourceType:   "data_source",
			SourceID:     item.ID,
			SourceName:   item.Name,
			RelationType: "data_source_config",
			Description:  "数据源配置引用该变量。",
		})
	}

	sort.SliceStable(index.items, func(i, j int) bool {
		if index.items[i].SourceType != index.items[j].SourceType {
			return index.items[i].SourceType < index.items[j].SourceType
		}
		if index.items[i].SourceID != index.items[j].SourceID {
			return index.items[i].SourceID < index.items[j].SourceID
		}
		return index.items[i].Path < index.items[j].Path
	})
	return index.items, nil
}

type platformVariableReferenceIndex struct {
	items []PlatformVariableReference
	seen  map[string]struct{}
}

func (index *platformVariableReferenceIndex) add(item PlatformVariableReference) {
	key := fmt.Sprintf("%s:%d:%s:%s:%s", item.SourceType, item.SourceID, item.SourceName, item.RelationType, item.Path)
	if _, exists := index.seen[key]; exists {
		return
	}
	index.seen[key] = struct{}{}
	index.items = append(index.items, item)
}

func (index *platformVariableReferenceIndex) addJSON(value any, variableKey string, base PlatformVariableReference) {
	walkPlatformVariableReferences(value, variableKey, "", "", func(path string, relationType string) {
		item := base
		if relationType != "" {
			item.RelationType = relationType
		}
		item.Path = path
		index.add(item)
	})
}
