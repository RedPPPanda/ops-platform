package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func prometheusClusterQuery(config models.JSONB, clusterCode string) string {
	statusQuery := statusQuery(config)
	clusterLabel := metricLabelName(config, "cluster", "cluster")

	if statusQuery == "" || statusQuery == "up" {
		return prometheusDiscoveryQueryFromVariables(config, clusterCode, clusterLabel)
	}
	if strings.Contains(statusQuery, "$cluster") || strings.Contains(statusQuery, "$cluster_label") {
		return renderMetricQueryWithVariables(statusQuery, map[string]string{
			"cluster":       clusterCode,
			"cluster_label": clusterLabel,
		})
	}
	if strings.Contains(statusQuery, "{") {
		return statusQuery
	}

	return fmt.Sprintf(`%s{%s="%s"}`, statusQuery, clusterLabel, clusterCode)
}

func prometheusDiscoveryQueryFromVariables(config models.JSONB, clusterCode string, clusterLabel string) string {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return ""
	}
	var variables []models.PlatformVariable
	err := database.DB.
		Where("definition_source = ? AND enabled = ?", platformVariableDefinitionSource, true).
		Where("config->>'parameter_kind' = ?", "discovery_rule").
		Where("config->>'runtime_type' = ?", "datasource").
		Where("config->>'source_kind' = ?", "prometheus").
		Order("(config->>'display_order')::int ASC, priority ASC, id ASC").
		Find(&variables).Error
	if err != nil || len(variables) == 0 {
		return ""
	}
	parts := make([]string, 0, len(variables))
	for _, variable := range variables {
		query := configString(variable.Config, "query", "")
		if query == "" || !configBool(variable.Config, "display_enabled", true) {
			continue
		}
		rendered := renderMetricQueryWithVariables(query, map[string]string{
			"cluster":       clusterCode,
			"cluster_label": clusterLabel,
			"selector":      fmt.Sprintf(`%s="%s"`, clusterLabel, escapePrometheusLabelValue(clusterCode)),
		})
		if strings.TrimSpace(rendered) != "" {
			parts = append(parts, "("+rendered+")")
		}
	}
	return strings.Join(parts, " or ")
}
