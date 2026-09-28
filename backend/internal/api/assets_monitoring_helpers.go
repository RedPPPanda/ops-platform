package api

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

func clusterMonitoringDataSource(cluster models.Cluster) (models.DataSource, models.JSONB, bool, error) {
	if err := syncDataSourceConfigProjection(); err != nil {
		return models.DataSource{}, nil, false, err
	}
	var dataSource models.DataSource
	err := database.DB.Joins("JOIN data_source_clusters ON data_source_clusters.data_source_id = data_sources.id").
		Where("data_sources.definition_source = ? AND data_sources.type = ? AND data_source_clusters.cluster_id = ?", dataSourceDefinitionSource, "prometheus", cluster.ID).
		Order("data_sources.id ASC").
		First(&dataSource).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.DataSource{}, nil, false, nil
		}
		return models.DataSource{}, nil, false, err
	}

	return dataSource, ensureJSONB(dataSource.Config), true, nil
}

func nodeMonitoringDataSource(node models.Node) (models.DataSource, models.JSONB, bool, error) {
	if err := syncDataSourceConfigProjection(); err != nil {
		return models.DataSource{}, nil, false, err
	}
	var dataSource models.DataSource
	err := database.DB.Joins("JOIN data_source_clusters ON data_source_clusters.data_source_id = data_sources.id").
		Where("data_sources.definition_source = ? AND data_sources.type = ? AND data_source_clusters.cluster_id = ?", dataSourceDefinitionSource, "prometheus", node.ClusterID).
		Order("data_sources.id ASC").
		First(&dataSource).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return models.DataSource{}, nil, false, nil
		}
		return models.DataSource{}, nil, false, err
	}

	return dataSource, ensureJSONB(dataSource.Config), true, nil
}

func jsonMap(value any) (map[string]any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		return typed, true
	case models.JSONB:
		return map[string]any(typed), true
	default:
		return nil, false
	}
}

func queryMetricPanel(ctx context.Context, dataSource models.DataSource, panel metricPanelConfig, renderedQuery string) NodeMetricPanel {
	item := NodeMetricPanel{
		Key:    panel.Key,
		Title:  panel.Title,
		Type:   defaultString(panel.Type, "stat"),
		Unit:   panel.Unit,
		Status: "normal",
	}
	if strings.TrimSpace(renderedQuery) == "" {
		item.Status = "error"
		item.Message = "指标查询为空"
		return item
	}

	queryResult, err := queryPrometheus(ctx, dataSource, renderedQuery)
	if err != nil {
		item.Status = "error"
		item.Message = safeMetricErrorMessage(err.Error())
		return item
	}
	if len(queryResult.Data.Result) == 0 {
		item.Status = "no_data"
		item.Message = "no data"
		return item
	}

	value := normalizeMetricValue(panel.Unit, prometheusSampleValue(queryResult.Data.Result[0]))
	item.Value = &value
	item.ObservedAt = prometheusSampleTimestamp(queryResult.Data.Result[0])
	return item
}

func normalizeMetricValue(unit string, value float64) float64 {
	if strings.TrimSpace(unit) == "%" && value < 0 {
		return 0
	}
	return value
}

func normalizeMetricResponsePanels(panels []NodeMetricPanel) {
	for index := range panels {
		panels[index].Type = normalizeMetricPanelType(panels[index].Type, panels[index].Key, panels[index].Title, "", panels[index].Unit)
	}
}

func firstNodeInstance(node models.Node) string {
	raw, ok := node.Metadata["instances"]
	if !ok {
		return node.Hostname
	}
	candidates := make([]string, 0)
	switch values := raw.(type) {
	case []any:
		for _, value := range values {
			if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
				candidates = append(candidates, strings.TrimSpace(text))
			}
		}
	case []string:
		for _, value := range values {
			if strings.TrimSpace(value) != "" {
				candidates = append(candidates, strings.TrimSpace(value))
			}
		}
	}
	for _, candidate := range candidates {
		if strings.HasSuffix(candidate, ":9100") {
			return candidate
		}
	}
	if len(candidates) > 0 {
		return candidates[0]
	}
	return node.Hostname
}

var metricVariablePattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)

func renderMetricQuery(query string, clusterCode string, hostname string, instance string) string {
	return renderMetricQueryWithVariables(query, map[string]string{
		"cluster":    clusterCode,
		"job_suffix": clusterCode,
		"hostname":   hostname,
		"node":       hostname,
		"instance":   instance,
	})
}

func renderMetricQueryForCluster(query string, cluster models.Cluster, hostname string, instance string) string {
	return renderMetricQueryWithVariables(query, map[string]string{
		"cluster":    cluster.Code,
		"job_suffix": clusterJobSuffix(cluster),
		"hostname":   hostname,
		"node":       hostname,
		"instance":   instance,
	})
}

func renderMetricQueryWithVariables(query string, variables map[string]string) string {
	return metricVariablePattern.ReplaceAllStringFunc(query, func(match string) string {
		name := strings.TrimPrefix(match, "$")
		name = strings.TrimPrefix(strings.TrimSuffix(name, "}"), "{")
		if value, ok := variables[name]; ok {
			return value
		}
		return match
	})
}

func configFloat(config models.JSONB, key string, fallback float64) float64 {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case float64:
		return typed
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case string:
		parsed, err := strconv.ParseFloat(typed, 64)
		if err != nil {
			return fallback
		}
		return parsed
	default:
		return fallback
	}
}
