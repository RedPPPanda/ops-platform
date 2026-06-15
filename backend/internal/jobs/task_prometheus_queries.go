package jobs

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func prometheusClusterQuery(config models.JSONB, clusterCode string) string {
	if status, ok := configMap(config, "status"); ok {
		if value, ok := status["query"].(string); ok && strings.TrimSpace(value) != "" {
			return strings.ReplaceAll(strings.TrimSpace(value), "$cluster", clusterCode)
		}
	}
	clusterLabel := configString(config, "cluster_label", "cluster")
	return prometheusDiscoveryQueryFromVariables(clusterCode, clusterLabel)
}

func prometheusDiscoveryQueryFromVariables(clusterCode string, clusterLabel string) string {
	if err := api.SyncPlatformVariableConfigProjection(); err != nil {
		return ""
	}
	var variables []models.PlatformVariable
	err := database.DB.
		Where("definition_source = ? AND enabled = ?", "config_file", true).
		Where("config->>'parameter_kind' = ?", "discovery_rule").
		Where("config->>'runtime_type' = ?", "datasource").
		Where("config->>'source_kind' = ?", "prometheus").
		Order("(config->>'display_order')::int ASC, priority ASC, id ASC").
		Find(&variables).Error
	if err != nil || len(variables) == 0 {
		return ""
	}
	selector := fmt.Sprintf(`%s="%s"`, clusterLabel, escapePrometheusLabelValue(clusterCode))
	parts := make([]string, 0, len(variables))
	for _, variable := range variables {
		query := configString(variable.Config, "query", "")
		if query == "" || !configBool(variable.Config, "display_enabled", true) {
			continue
		}
		rendered := renderMetricQueryWithVariables(query, map[string]string{
			"cluster":       clusterCode,
			"cluster_label": clusterLabel,
			"selector":      selector,
		})
		if strings.TrimSpace(rendered) != "" {
			parts = append(parts, "("+rendered+")")
		}
	}
	return strings.Join(parts, " or ")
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

func escapePrometheusLabelValue(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	return value
}
