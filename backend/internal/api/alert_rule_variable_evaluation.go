package api

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func latestSamplesForVariableRule(rule models.AlertRule) ([]models.PlatformVariableSample, error) {
	if rule.VariableID == nil {
		return []models.PlatformVariableSample{}, nil
	}
	query := database.DB.Model(&models.PlatformVariableLatestSample{}).Preload("Cluster").Preload("Node").Where("variable_id = ?", *rule.VariableID)
	switch rule.ScopeType {
	case "cluster":
		if rule.ClusterID != nil {
			query = query.Where("cluster_id = ?", *rule.ClusterID)
		}
	case "node":
		if rule.NodeID != nil {
			query = query.Where("node_id = ?", *rule.NodeID)
		}
	}
	limit := rule.Limit
	if limit <= 0 {
		limit = 5000
	}
	if limit > 5000 {
		limit = 5000
	}
	var latestRows []models.PlatformVariableLatestSample
	if err := query.Order("observed_at DESC, id DESC").Limit(limit).Find(&latestRows).Error; err != nil {
		return nil, err
	}
	result := platformVariableLatestSamplesToSamples(latestRows)
	sort.Slice(result, func(i, j int) bool {
		return result[i].ObservedAt.After(result[j].ObservedAt)
	})
	return result, nil
}

func sampleMatchesAlertRuleScope(sample models.PlatformVariableSample, rule models.AlertRule) bool {
	switch rule.ScopeType {
	case "global":
		return true
	case "cluster":
		return rule.ClusterID != nil && sample.ClusterID != nil && *rule.ClusterID == *sample.ClusterID
	case "node":
		return rule.NodeID != nil && sample.NodeID != nil && *rule.NodeID == *sample.NodeID
	case "label":
		for key, expected := range rule.Selector {
			if fmt.Sprint(sample.Labels[key]) != fmt.Sprint(expected) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func variableAlertRuleMatched(rule models.AlertRule, variable models.PlatformVariable, sample models.PlatformVariableSample) (bool, float64, string) {
	switch variable.ValueType {
	case "number":
		if sample.ValueNumber == nil {
			return false, 0, ""
		}
		value := normalizeMetricValue(rule.Unit, *sample.ValueNumber)
		return monitoringRuleMatched(value, rule.Operator, rule.Threshold), value, fmt.Sprintf("%.4f", value)
	case "bool":
		value := ""
		if sample.ValueBool != nil {
			value = fmt.Sprint(*sample.ValueBool)
		}
		return stringRuleMatched(value, rule.Operator, rule.ValueString), 0, value
	default:
		value := sample.ValueString
		if value == "" {
			value = sample.Status
		}
		return stringRuleMatched(value, rule.Operator, rule.ValueString), 0, value
	}
}

func stringRuleMatched(value string, operator string, expected string) bool {
	switch defaultString(operator, "==") {
	case "==", "=":
		return value == expected
	case "!=":
		return value != expected
	case "contains":
		return strings.Contains(value, expected)
	case "!contains":
		return !strings.Contains(value, expected)
	case "regex":
		matched, err := regexp.MatchString(expected, value)
		return err == nil && matched
	case "!regex":
		matched, err := regexp.MatchString(expected, value)
		return err == nil && !matched
	default:
		return value == expected
	}
}

func variableAlertFingerprint(rule models.AlertRule, sample models.PlatformVariableSample) string {
	clusterID := uint(0)
	if sample.ClusterID != nil {
		clusterID = *sample.ClusterID
	} else if rule.ClusterID != nil {
		clusterID = *rule.ClusterID
	}
	return fmt.Sprintf("%d:%d:%s:%s:%s", rule.ID, clusterID, sample.SubjectType, sample.SubjectKey, rule.Key)
}

func platformVariableSampleIdentity(sample models.PlatformVariableSample) string {
	clusterID := ""
	nodeID := ""
	if sample.ClusterID != nil {
		clusterID = fmt.Sprint(*sample.ClusterID)
	}
	if sample.NodeID != nil {
		nodeID = fmt.Sprint(*sample.NodeID)
	}
	return fmt.Sprintf("%d:%s:%s:%s:%s", sample.VariableID, clusterID, nodeID, sample.SubjectType, sample.SubjectKey)
}

func variableAlertHostname(sample models.PlatformVariableSample) string {
	if sample.Node != nil && sample.Node.Hostname != "" {
		return sample.Node.Hostname
	}
	if value, ok := sample.Labels["hostname"]; ok {
		return fmt.Sprint(value)
	}
	if value, ok := sample.Labels["node"]; ok {
		return fmt.Sprint(value)
	}
	return sample.SubjectKey
}

func variableAlertEventMessage(rule models.AlertRule, variable models.PlatformVariable, sample models.PlatformVariableSample, textValue string) string {
	target := sample.SubjectKey
	if target == "" {
		target = variableAlertHostname(sample)
	}
	if variable.ValueType == "number" {
		return fmt.Sprintf("%s %s %.2f%s，%s 当前 %s%s", rule.Name, rule.Operator, rule.Threshold, rule.Unit, target, textValue, rule.Unit)
	}
	return fmt.Sprintf("%s %s %s，%s 当前 %s", rule.Name, rule.Operator, rule.ValueString, target, textValue)
}
