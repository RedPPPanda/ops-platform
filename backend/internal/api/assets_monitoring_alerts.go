package api

import (
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func clusterMetricAlertsFromDatabase(clusterID uint) []ClusterMetricAlert {
	var events []models.AlertEvent
	if err := database.DB.Where("cluster_id = ? AND status IN ?", clusterID, []string{"firing", "pending"}).Order("severity DESC, last_fired_at DESC").Limit(100).Find(&events).Error; err != nil {
		return []ClusterMetricAlert{}
	}
	result := make([]ClusterMetricAlert, 0, len(events))
	for _, event := range events {
		value := event.Value
		observedAt := event.LastFiredAt
		result = append(result, ClusterMetricAlert{Key: event.MetricKey, Title: event.Title, Hostname: event.Hostname, Value: &value, Unit: event.Unit, Severity: event.Severity, ObservedAt: &observedAt, Message: event.Message})
	}
	return result
}

func clusterAlertDataSourceIDs(clusterID uint) []uint {
	if err := syncDataSourceConfigProjection(); err != nil {
		return []uint{}
	}
	var ids []uint
	_ = database.DB.Table("data_sources").
		Select("data_sources.id").
		Joins("JOIN data_source_clusters ON data_source_clusters.data_source_id = data_sources.id").
		Where("data_sources.definition_source = ? AND data_source_clusters.cluster_id = ?", dataSourceDefinitionSource, clusterID).
		Pluck("data_sources.id", &ids).Error
	return ids
}

func alertRuleForCluster(rule models.AlertRule, cluster models.Cluster, nodes []models.Node) (monitoringRuleConfig, bool) {
	hostnames := map[string]struct{}{}
	switch rule.ScopeType {
	case "global":
	case "cluster":
		if rule.ClusterID == nil || *rule.ClusterID != cluster.ID {
			return monitoringRuleConfig{}, false
		}
	case "node":
		if rule.NodeID == nil {
			return monitoringRuleConfig{}, false
		}
		found := false
		for _, node := range nodes {
			if node.ID == *rule.NodeID {
				hostnames[node.Hostname] = struct{}{}
				found = true
				break
			}
		}
		if !found {
			return monitoringRuleConfig{}, false
		}
	case "label":
		if selectorMatchesCluster(rule.Selector, cluster) {
			break
		}
		for _, node := range nodes {
			if selectorMatchesNode(rule.Selector, node) {
				hostnames[node.Hostname] = struct{}{}
			}
		}
		if len(hostnames) == 0 {
			return monitoringRuleConfig{}, false
		}
	default:
		return monitoringRuleConfig{}, false
	}

	limit := rule.Limit
	if limit <= 0 {
		limit = 10
	}
	return monitoringRuleConfig{
		Key:       rule.Key,
		Title:     rule.Name,
		Query:     rule.Query,
		Unit:      rule.Unit,
		Operator:  defaultString(rule.Operator, ">"),
		Threshold: rule.Threshold,
		Severity:  defaultString(rule.Severity, "warning"),
		Limit:     limit,
		Hostnames: hostnames,
	}, true
}

func monitoringRuleMatched(value float64, operator string, threshold float64) bool {
	switch strings.TrimSpace(operator) {
	case ">":
		return value > threshold
	case ">=":
		return value >= threshold
	case "<":
		return value < threshold
	case "<=":
		return value <= threshold
	case "==", "=":
		return value == threshold
	case "!=":
		return value != threshold
	default:
		return value > threshold
	}
}
