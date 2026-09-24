package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/models"
)

func alertRuleFromRequest(req AlertRuleRequest) (models.AlertRule, error) {
	severity, err := normalizeAlertRuleSeverity(req.Severity)
	if err != nil {
		return models.AlertRule{}, err
	}
	ruleType := defaultString(strings.TrimSpace(req.RuleType), "promql")
	if ruleType != "promql" && ruleType != "variable" && ruleType != "job_idle_window" {
		return models.AlertRule{}, fmt.Errorf("invalid rule type")
	}
	scopeType := defaultString(req.ScopeType, "global")
	if scopeType != "global" && scopeType != "cluster" && scopeType != "node" && scopeType != "label" {
		return models.AlertRule{}, fmt.Errorf("invalid scope type")
	}
	query := strings.TrimSpace(req.Query)
	dataSourceID, err := dataSourceIDByKey(req.DataSourceKey)
	if err != nil {
		return models.AlertRule{}, err
	}
	variableID, err := platformVariableIDByKey(req.VariableKey)
	if err != nil {
		return models.AlertRule{}, err
	}
	clusterID, err := clusterIDByCode(req.ClusterCode)
	if err != nil {
		return models.AlertRule{}, err
	}
	nodeID, err := nodeIDByHostname(req.NodeHostname)
	if err != nil {
		return models.AlertRule{}, err
	}
	if ruleType == "promql" {
		if dataSourceID == nil {
			return models.AlertRule{}, fmt.Errorf("data_source_key is required")
		}
		if query == "" {
			return models.AlertRule{}, fmt.Errorf("query is required")
		}
	}
	if ruleType == "variable" {
		if variableID == nil {
			return models.AlertRule{}, fmt.Errorf("variable_key is required")
		}
	}
	if scopeType == "cluster" && clusterID == nil {
		return models.AlertRule{}, fmt.Errorf("cluster_code is required")
	}
	if scopeType == "node" && nodeID == nil {
		return models.AlertRule{}, fmt.Errorf("node_hostname is required")
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}
	priority := req.Priority
	if priority <= 0 {
		priority = 100
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	return models.AlertRule{
		Name:         strings.TrimSpace(req.Name),
		Key:          strings.TrimSpace(req.Key),
		RuleType:     ruleType,
		DataSourceID: dataSourceID,
		VariableID:   variableID,
		ScopeType:    scopeType,
		ClusterID:    clusterID,
		NodeID:       nodeID,
		Selector:     ensureJSONB(req.Selector),
		Query:        query,
		Operator:     defaultString(req.Operator, ">"),
		Threshold:    req.Threshold,
		ValueString:  strings.TrimSpace(req.ValueString),
		ForSeconds:   req.ForSeconds,
		GroupBy:      ensureJSONB(req.GroupBy),
		Severity:     severity,
		Unit:         strings.TrimSpace(req.Unit),
		Limit:        limit,
		Priority:     priority,
		Enabled:      enabled,
		Description:  strings.TrimSpace(req.Description),
	}, nil
}

func normalizeAlertRuleSeverity(value string) (string, error) {
	severity := defaultString(strings.ToLower(strings.TrimSpace(value)), "warning")
	if severity != "info" && severity != "warning" && severity != "critical" {
		return "", fmt.Errorf("invalid severity: must be info, warning, or critical")
	}
	return severity, nil
}
