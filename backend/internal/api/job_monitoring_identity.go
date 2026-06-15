package api

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func resolveJobAggregationLabel(label string, config jobMetricConfig) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return ""
	}
	if value := strings.TrimSpace(config.LabelAliases[label]); value != "" {
		return value
	}
	return label
}

func jobMonitoringQueryIdentityMap(queries []JobMonitoringQuery) map[string]JobMonitoringIdentityConfig {
	result := map[string]JobMonitoringIdentityConfig{}
	for _, query := range queries {
		kind := strings.TrimSpace(query.Kind)
		if kind == "" || len(query.Identity.Labels) == 0 {
			continue
		}
		result[kind] = query.Identity
	}
	return result
}

func jobMonitoringSampleIdentity(config jobMetricConfig, kind string, sample PrometheusQueryResult) string {
	identity, ok := config.QueryIdentities[strings.TrimSpace(kind)]
	if !ok || len(identity.Labels) == 0 {
		return ""
	}
	switch strings.TrimSpace(identity.ValueFrom) {
	case "", "labels":
		for _, label := range identity.Labels {
			value := strings.TrimSpace(sample.Metric[resolveJobAggregationLabel(label, config)])
			if value != "" {
				return value
			}
		}
	}
	return ""
}

func averageGPUUtilization(values map[string]float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	var sum float64
	var count float64
	for _, value := range values {
		sum += value
		count++
	}
	if count <= 0 {
		return nil
	}
	average := sum / count
	return &average
}

func validJobState(config jobMetricConfig, value string) bool {
	state := strings.ToUpper(strings.TrimSpace(value))
	if state == "" {
		return false
	}
	if len(config.ValidJobStates) == 0 {
		return true
	}
	_, ok := config.ValidJobStates[state]
	return ok
}

func jobMonitoringValidStateSet(states []string) map[string]struct{} {
	if len(states) == 0 {
		return nil
	}
	result := map[string]struct{}{}
	for _, state := range states {
		if normalized := strings.ToUpper(strings.TrimSpace(state)); normalized != "" {
			result[normalized] = struct{}{}
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func jobNodeRoles(clusterID uint) map[string]string {
	var nodes []models.Node
	if err := database.DB.Select("hostname", "role").Where("cluster_id = ?", clusterID).Find(&nodes).Error; err != nil {
		return map[string]string{}
	}
	roles := make(map[string]string, len(nodes))
	for _, node := range nodes {
		hostname := strings.TrimSpace(node.Hostname)
		role := strings.TrimSpace(node.Role)
		if hostname != "" && role != "" {
			roles[hostname] = role
		}
	}
	return roles
}

func jobRolesForNodes(nodes map[string]struct{}, nodeRoles map[string]string, fallback map[string]struct{}) []string {
	roles := map[string]struct{}{}
	for node := range nodes {
		if role := strings.TrimSpace(nodeRoles[node]); role != "" {
			roles[role] = struct{}{}
		}
	}
	if len(roles) == 0 {
		for role := range fallback {
			if isLikelyNodeRole(role) {
				roles[role] = struct{}{}
			}
		}
	}
	return sortedSet(roles)
}

func isLikelyNodeRole(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	switch {
	case strings.HasSuffix(value, "node"):
		return true
	case strings.Contains(value, "CPU-"), strings.Contains(value, "GPU-"):
		return true
	default:
		return false
	}
}

func jobMonitoringCacheKey(clusterID uint, user string, node string, sortBy string, sortOrder string, page int, pageSize int, rateWindow string, querySignature string) string {
	parts := []string{
		fmt.Sprintf("ops:jobs:monitoring:v7:%d", clusterID),
		strings.ReplaceAll(user, ":", "_"),
		strings.ReplaceAll(node, ":", "_"),
		strings.ReplaceAll(sortBy, ":", "_"),
		strings.ReplaceAll(sortOrder, ":", "_"),
		strconv.Itoa(page),
		strconv.Itoa(pageSize),
		strings.ReplaceAll(rateWindow, ":", "_"),
		querySignature,
	}
	return strings.Join(parts, ":")
}

func jobMonitoringConfigSignature(config jobMetricConfig) string {
	parts := make([]string, 0, len(config.Queries)+len(config.DerivedFields)+len(config.AggregationRules)+len(config.SupportQueries)+len(config.TopConfigs))
	for _, item := range config.Queries {
		parts = append(parts, fmt.Sprintf("%s:%t:%s", item.Kind, item.Enabled, item.Query))
	}
	for _, item := range config.DerivedFields {
		parts = append(parts, fmt.Sprintf("derived:%s:%s:%s:%s:%s:%v", item.Key, item.Type, item.Expression, item.Template, item.DefaultValue, item.Rules))
	}
	aggregationKinds := make([]string, 0, len(config.AggregationRules))
	for kind := range config.AggregationRules {
		aggregationKinds = append(aggregationKinds, kind)
	}
	sort.Strings(aggregationKinds)
	for _, kind := range aggregationKinds {
		item := config.AggregationRules[kind]
		parts = append(parts, fmt.Sprintf("aggregation:%s:%s:%v", kind, item.VariableKey, item.Actions))
	}
	supportKinds := make([]string, 0, len(config.SupportQueries))
	for kind := range config.SupportQueries {
		supportKinds = append(supportKinds, kind)
	}
	sort.Strings(supportKinds)
	for _, kind := range supportKinds {
		item := config.SupportQueries[kind]
		parts = append(parts, fmt.Sprintf("support:%s:%s:%s:%v", kind, item.VariableKey, item.Query, item.Labels))
	}
	for _, item := range config.TopConfigs {
		parts = append(parts, fmt.Sprintf("top:%s:%s:%d:%t:%t", item.Key, item.SortBy, item.Limit, item.PositiveOnly, item.Enabled))
	}
	for _, item := range config.SummaryConfigs {
		parts = append(parts, fmt.Sprintf("summary:%s:%s:%s:%s:%s:%t", item.Key, item.Target, item.Op, item.Field, item.Value, item.Enabled))
	}
	parts = append(parts, fmt.Sprintf("node_relation:%s:%s:%v:%v:%v", config.View.NodeRelation.SourceVariable, config.View.NodeRelation.SourceField, config.View.NodeRelation.FallbackFields, config.View.NodeRelation.MatchFields, config.View.NodeRelation.Normalizers))
	parts = append(parts, fmt.Sprintf("node_detail:%t:%s:%s:%v:%v:%v", config.View.NodeDetail.Enabled, config.View.NodeDetail.NodeLabel, config.View.NodeDetail.InstanceLabel, config.View.NodeDetail.Queries, config.View.NodeDetail.DerivedFields, config.View.NodeDetail.Columns))
	parts = append(parts, fmt.Sprintf("gpu_detail:%t:%s:%s:%v:%v:%v", config.View.GPUDetail.Enabled, config.View.GPUDetail.NodeLabel, config.View.GPUDetail.InstanceLabel, config.View.GPUDetail.Queries, config.View.GPUDetail.DerivedFields, config.View.GPUDetail.Columns))
	return monitoringRangeQueryHash(strings.Join(parts, "|"))
}
