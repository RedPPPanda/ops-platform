package api

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func clusterMetricAlerts(ctx context.Context, cluster models.Cluster, config models.JSONB) []ClusterMetricAlert {
	dataSource, _, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil || !ok {
		return []ClusterMetricAlert{}
	}
	rules := monitoringRulesForCluster(cluster, config)
	if len(rules) == 0 {
		return []ClusterMetricAlert{}
	}

	instanceLabel := metricLabelName(config, "instance", "instance")
	alerts := make([]ClusterMetricAlert, 0)
	for _, rule := range rules {
		query := renderMetricQueryForCluster(rule.Query, cluster, "", "")
		if strings.TrimSpace(query) == "" {
			continue
		}
		queryResult, err := queryPrometheus(ctx, dataSource, query)
		if err != nil {
			alerts = append(alerts, ClusterMetricAlert{
				Key:      rule.Key,
				Title:    rule.Title,
				Severity: defaultString(rule.Severity, "warning"),
				Message:  err.Error(),
			})
			continue
		}
		matches := make([]ClusterMetricAlert, 0)
		for _, result := range queryResult.Data.Result {
			value := normalizeMetricValue(rule.Unit, prometheusSampleValue(result))
			if !monitoringRuleMatched(value, rule.Operator, rule.Threshold) {
				continue
			}
			hostname := hostnameFromInstance(result.Metric[instanceLabel])
			if hostname == "" {
				hostname = result.Metric["hostname"]
			}
			if len(rule.Hostnames) > 0 {
				if _, ok := rule.Hostnames[hostname]; !ok {
					continue
				}
			}
			valueCopy := value
			matches = append(matches, ClusterMetricAlert{
				Key:        rule.Key,
				Title:      rule.Title,
				Hostname:   hostname,
				Value:      &valueCopy,
				Unit:       rule.Unit,
				Severity:   defaultString(rule.Severity, "warning"),
				ObservedAt: prometheusSampleTimestamp(result),
			})
		}
		sortMetricAlerts(matches, rule.Operator)
		limit := rule.Limit
		if limit <= 0 {
			limit = 10
		}
		if len(matches) > limit {
			matches = matches[:limit]
		}
		alerts = append(alerts, matches...)
	}
	return alerts
}

func monitoringRulesFrom(config models.JSONB) []monitoringRuleConfig {
	raw, ok := config["monitoring_rules"]
	if !ok || raw == nil {
		return []monitoringRuleConfig{}
	}
	values, ok := raw.([]any)
	if !ok {
		return []monitoringRuleConfig{}
	}
	rules := make([]monitoringRuleConfig, 0, len(values))
	for index, value := range values {
		item, ok := value.(map[string]any)
		if !ok {
			continue
		}
		query, _ := item["query"].(string)
		if strings.TrimSpace(query) == "" {
			continue
		}
		key, _ := item["key"].(string)
		if strings.TrimSpace(key) == "" {
			key = fmt.Sprintf("rule_%d", index+1)
		}
		title, _ := item["title"].(string)
		if strings.TrimSpace(title) == "" {
			title = key
		}
		operator, _ := item["operator"].(string)
		unit, _ := item["unit"].(string)
		severity, _ := item["severity"].(string)
		rules = append(rules, monitoringRuleConfig{
			Key:       strings.TrimSpace(key),
			Title:     strings.TrimSpace(title),
			Query:     strings.TrimSpace(query),
			Unit:      strings.TrimSpace(unit),
			Operator:  defaultString(operator, ">"),
			Threshold: configFloat(models.JSONB(item), "threshold", 0),
			Severity:  defaultString(severity, "warning"),
			Limit:     configInt(models.JSONB(item), "limit", 10),
		})
	}
	return rules
}

func monitoringRulesForCluster(cluster models.Cluster, config models.JSONB) []monitoringRuleConfig {
	rules := monitoringRulesFrom(config)

	var dbRules []models.AlertRule
	if err := syncAlertRuleConfigProjection(); err != nil {
		return rules
	}
	if err := database.DB.Where("definition_source = ? AND enabled = ? AND rule_type = ? AND data_source_id IN (?)", alertRuleDefinitionSource, true, "promql", clusterAlertDataSourceIDs(cluster.ID)).
		Order("priority ASC, id ASC").
		Find(&dbRules).Error; err != nil {
		return rules
	}

	var nodes []models.Node
	_ = database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error

	for _, item := range dbRules {
		rule, ok := alertRuleForCluster(item, cluster, nodes)
		if ok {
			rules = append(rules, rule)
		}
	}
	return rules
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

func sortMetricAlerts(alerts []ClusterMetricAlert, operator string) {
	desc := operator == ">" || operator == ">="
	sort.SliceStable(alerts, func(i, j int) bool {
		left, right := 0.0, 0.0
		if alerts[i].Value != nil {
			left = *alerts[i].Value
		}
		if alerts[j].Value != nil {
			right = *alerts[j].Value
		}
		if desc {
			return left > right
		}
		return left < right
	})
}
