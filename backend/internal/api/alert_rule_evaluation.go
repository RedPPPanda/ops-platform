package api

import (
	"context"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func evaluateClusterAlertRules(ctx context.Context, cluster models.Cluster, now time.Time, activeFingerprints map[string]struct{}, matchedFingerprints map[string]struct{}, evaluatedRuleIDs map[uint]struct{}, options AlertEvaluationOptions) AlertEvaluationResult {
	result := AlertEvaluationResult{}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil || !ok {
		result.Errors++
		return result
	}
	if !alertDataSourceAllowed(dataSource, options.DataSourceKeys) {
		return result
	}

	var dbRules []models.AlertRule
	if err := database.DB.Where("definition_source = ? AND enabled = ? AND rule_type = ? AND data_source_id IN (?)", alertRuleDefinitionSource, true, "promql", clusterAlertDataSourceIDs(cluster.ID)).
		Order("priority ASC, id ASC").
		Find(&dbRules).Error; err != nil {
		result.Errors++
		return result
	}

	var nodes []models.Node
	_ = database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error
	nodeByHostname := map[string]models.Node{}
	for _, node := range nodes {
		nodeByHostname[node.Hostname] = node
	}

	instanceLabel := metricLabelName(config, "instance", "instance")
	for _, dbRule := range dbRules {
		if !alertRuleAllowed(dbRule, options.RuleKeys) {
			continue
		}
		rule, applies := alertRuleForCluster(dbRule, cluster, nodes)
		if !applies {
			continue
		}
		result.Evaluated++

		query := renderMetricQuery(rule.Query, cluster.Code, "", "")
		queryResult, err := queryPrometheus(ctx, dataSource, query)
		if err != nil {
			result.Errors++
			continue
		}
		evaluatedRuleIDs[dbRule.ID] = struct{}{}

		for _, item := range queryResult.Data.Result {
			value := normalizeMetricValue(rule.Unit, prometheusSampleValue(item))
			if !monitoringRuleMatched(value, rule.Operator, rule.Threshold) {
				continue
			}
			hostname := hostnameFromInstance(item.Metric[instanceLabel])
			if hostname == "" {
				hostname = item.Metric["hostname"]
			}
			if len(rule.Hostnames) > 0 {
				if _, ok := rule.Hostnames[hostname]; !ok {
					continue
				}
			}

			var nodeID *uint
			if node, ok := nodeByHostname[hostname]; ok {
				id := node.ID
				nodeID = &id
			}
			fingerprint := alertFingerprint(dbRule.ID, cluster.ID, hostname, rule.Key)
			matchedFingerprints[fingerprint] = struct{}{}
			state, firing, err := updateMetricAlertRuleState(dbRule, cluster.ID, nodeID, hostname, item.Metric, fingerprint, now)
			if err != nil {
				result.Errors++
				continue
			}
			if !firing {
				continue
			}
			activeFingerprints[fingerprint] = struct{}{}
			if state.FiredAt == nil {
				firedAt := now
				state.FiredAt = &firedAt
				_ = database.DB.Save(&state).Error
			}
			if err := upsertAlertEvent(dbRule, cluster.ID, nodeID, hostname, fingerprint, value, now); err == nil {
				result.Firing++
			} else {
				result.Errors++
			}
		}
	}
	return result
}

func evaluateVariableAlertRules(now time.Time, activeFingerprints map[string]struct{}, matchedFingerprints map[string]struct{}, evaluatedRuleIDs map[uint]struct{}, options AlertEvaluationOptions) AlertEvaluationResult {
	result := AlertEvaluationResult{}
	var rules []models.AlertRule
	if err := database.DB.Preload("Variable").
		Where("definition_source = ? AND enabled = ? AND rule_type = ? AND variable_id IS NOT NULL", alertRuleDefinitionSource, true, "variable").
		Order("priority ASC, id ASC").
		Find(&rules).Error; err != nil {
		result.Errors++
		return result
	}

	for _, rule := range rules {
		if !alertRuleAllowed(rule, options.RuleKeys) {
			continue
		}
		if rule.Variable == nil {
			result.Errors++
			continue
		}
		if !alertVariableAllowed(*rule.Variable, options.VariableKeys) {
			continue
		}
		evaluatedRuleIDs[rule.ID] = struct{}{}
		result.Evaluated++
		samples, err := latestSamplesForVariableRule(rule)
		if err != nil {
			result.Errors++
			continue
		}
		for _, sample := range samples {
			if !sampleMatchesAlertRuleScope(sample, rule) {
				continue
			}
			matched, numericValue, textValue := variableAlertRuleMatched(rule, *rule.Variable, sample)
			fingerprint := variableAlertFingerprint(rule, sample)
			if matched {
				matchedFingerprints[fingerprint] = struct{}{}
			}
			state, firing, err := updateAlertRuleState(rule, sample, fingerprint, matched, now)
			if err != nil {
				result.Errors++
				continue
			}
			if !firing {
				continue
			}
			if sample.ClusterID == nil {
				continue
			}
			hostname := variableAlertHostname(sample)
			activeFingerprints[fingerprint] = struct{}{}
			if state.FiredAt == nil {
				firedAt := now
				state.FiredAt = &firedAt
				_ = database.DB.Save(&state).Error
			}
			message := variableAlertEventMessage(rule, *rule.Variable, sample, textValue)
			if err := upsertAlertEventWithMessage(rule, *sample.ClusterID, sample.NodeID, hostname, fingerprint, numericValue, textValue, message, ensureJSONB(sample.Labels), now); err == nil {
				result.Firing++
			} else {
				result.Errors++
			}
		}
	}
	return result
}

func alertRuleAllowed(rule models.AlertRule, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	if _, ok := allowed[rule.DefinitionKey]; ok {
		return true
	}
	_, ok := allowed[rule.Key]
	return ok
}

func alertDataSourceAllowed(dataSource models.DataSource, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	if _, ok := allowed[dataSource.DefinitionKey]; ok {
		return true
	}
	_, ok := allowed[dataSource.Name]
	return ok
}

func alertVariableAllowed(variable models.PlatformVariable, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	_, ok := allowed[variable.Key]
	return ok
}
