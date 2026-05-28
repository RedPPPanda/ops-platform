package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func clusterIDByCode(code string) (*uint, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, nil
	}
	var cluster models.Cluster
	if err := database.DB.Where("code = ?", code).First(&cluster).Error; err != nil {
		return nil, fmt.Errorf("cluster not found: %s", code)
	}
	return &cluster.ID, nil
}

func clusterCodeByID(id *uint) string {
	if id == nil || *id == 0 {
		return ""
	}
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", *id).First(&cluster).Error; err != nil {
		return ""
	}
	return cluster.Code
}

func nodeIDByHostname(hostname string) (*uint, error) {
	hostname = strings.TrimSpace(hostname)
	if hostname == "" {
		return nil, nil
	}
	var node models.Node
	if err := database.DB.Where("hostname = ?", hostname).First(&node).Error; err != nil {
		return nil, fmt.Errorf("node not found: %s", hostname)
	}
	return &node.ID, nil
}

func nodeHostnameByID(id *uint) string {
	if id == nil || *id == 0 {
		return ""
	}
	var node models.Node
	if err := database.DB.Where("id = ?", *id).First(&node).Error; err != nil {
		return ""
	}
	return node.Hostname
}

func dataSourceIDByKey(key string) (*uint, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, nil
	}
	if err := syncDataSourceConfigProjection(); err != nil {
		return nil, err
	}
	var dataSource models.DataSource
	if err := database.DB.Where("definition_source = ? AND definition_key = ?", dataSourceDefinitionSource, key).First(&dataSource).Error; err != nil {
		return nil, fmt.Errorf("data source not found: %s", key)
	}
	return &dataSource.ID, nil
}

func dataSourceKeyByID(id *uint) string {
	if id == nil || *id == 0 {
		return ""
	}
	var dataSource models.DataSource
	if err := database.DB.Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, *id).First(&dataSource).Error; err != nil {
		return ""
	}
	return dataSource.DefinitionKey
}

func metricTemplateIDByKey(key string) (*uint, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, nil
	}
	if err := syncMetricTemplateConfigProjection(); err != nil {
		return nil, err
	}
	var template models.MetricTemplate
	if err := database.DB.Where("definition_source = ? AND definition_key = ?", metricTemplateDefinitionSource, key).First(&template).Error; err != nil {
		return nil, fmt.Errorf("metric template not found: %s", key)
	}
	return &template.ID, nil
}

func metricTemplateKeyByID(id uint) string {
	if id == 0 {
		return ""
	}
	var template models.MetricTemplate
	if err := database.DB.Where("definition_source = ? AND id = ?", metricTemplateDefinitionSource, id).First(&template).Error; err != nil {
		return ""
	}
	return template.DefinitionKey
}

func metricTemplateKeyByPointer(id *uint) string {
	if id == nil {
		return ""
	}
	return metricTemplateKeyByID(*id)
}

func platformVariableIDByKey(key string) (*uint, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, nil
	}
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return nil, err
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND key = ?", platformVariableDefinitionSource, key).First(&variable).Error; err != nil {
		return nil, fmt.Errorf("platform variable not found: %s", key)
	}
	return &variable.ID, nil
}

func platformVariableKeyByID(id *uint) string {
	if id == nil || *id == 0 {
		return ""
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND id = ?", platformVariableDefinitionSource, *id).First(&variable).Error; err != nil {
		return ""
	}
	return variable.Key
}
