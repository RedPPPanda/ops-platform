package api

import (
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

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
