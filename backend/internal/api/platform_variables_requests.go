package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/models"
)

func platformVariableFromRequest(req PlatformVariableRequest, existing *models.PlatformVariable) (models.PlatformVariable, error) {
	key := strings.TrimSpace(req.Key)
	if key == "" {
		return models.PlatformVariable{}, fmt.Errorf("key is required")
	}
	config := normalizePlatformVariableConfig(req)
	if err := validatePlatformParameterSchema(config); err != nil {
		return models.PlatformVariable{}, err
	}
	sourceType, err := normalizePlatformVariableSourceType(req.SourceType, config)
	if err != nil {
		return models.PlatformVariable{}, err
	}
	valueType := strings.TrimSpace(req.ValueType)
	if !validPlatformVariableValueType(valueType) {
		return models.PlatformVariable{}, fmt.Errorf("unsupported value_type")
	}
	dataSourceID, err := dataSourceIDByKey(req.DataSourceKey)
	if err != nil {
		return models.PlatformVariable{}, err
	}
	metricTemplateID, err := metricTemplateIDByKey(req.MetricTemplateKey)
	if err != nil {
		return models.PlatformVariable{}, err
	}
	if dataSourceID != nil && !dataSourceExists(*dataSourceID) {
		return models.PlatformVariable{}, fmt.Errorf("data source not found")
	}
	if metricTemplateID != nil && !metricTemplateExists(*metricTemplateID) {
		return models.PlatformVariable{}, fmt.Errorf("metric template not found")
	}

	item := models.PlatformVariable{}
	if existing != nil {
		item = *existing
	}
	item.Key = key
	item.Name = strings.TrimSpace(req.Name)
	item.SourceType = sourceType
	item.ValueType = valueType
	item.ScopeType = defaultString(strings.TrimSpace(req.ScopeType), "global")
	item.DataSourceID = dataSourceID
	item.MetricTemplateID = metricTemplateID
	item.Unit = strings.TrimSpace(req.Unit)
	item.ManagedBy = defaultString(strings.TrimSpace(req.ManagedBy), "user")
	item.Category = defaultString(strings.TrimSpace(req.Category), defaultPlatformVariableCategory(sourceType, config))
	item.Visibility = defaultString(strings.TrimSpace(req.Visibility), "normal")
	item.Editable = true
	item.LockFields = ensureJSONB(req.LockFields)
	item.Dimensions = ensureJSONB(req.Dimensions)
	item.Config = config
	item.RefreshSeconds = req.RefreshSeconds
	if item.RefreshSeconds <= 0 {
		item.RefreshSeconds = 60
	}
	item.RetentionSeconds = req.RetentionSeconds
	if item.RetentionSeconds <= 0 {
		item.RetentionSeconds = 7 * 24 * 3600
	}
	item.Priority = req.Priority
	if item.Priority <= 0 {
		item.Priority = 100
	}
	if req.Enabled != nil {
		item.Enabled = *req.Enabled
	} else if existing == nil {
		item.Enabled = true
	}
	item.Description = strings.TrimSpace(req.Description)
	return item, nil
}

func defaultPlatformVariableCategory(sourceType string, config models.JSONB) string {
	switch strings.TrimSpace(configString(config, "subject_type", "")) {
	case "job":
		return "job"
	case "node":
		return "node"
	case "cluster":
		return "cluster"
	}
	switch strings.TrimSpace(configString(config, "runtime_type", "")) {
	case "datasource":
		return "datasource"
	case "scheduler":
		return "scheduler"
	}
	if configString(config, "source_kind", "") == "prometheus" || sourceType == "prometheus" {
		return "monitoring"
	}
	if configString(config, "source_kind", "") == "variable" || sourceType == "variable" {
		return "derived"
	}
	return "custom"
}
