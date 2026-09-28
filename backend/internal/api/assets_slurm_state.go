package api

import (
	"context"
	"strings"

	"ops-platform/backend/internal/models"
)

func clusterNodeSlurmStates(ctx context.Context, cluster models.Cluster, nodes []models.Node) map[string]string {
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil || !ok || len(nodes) == 0 {
		return map[string]string{}
	}
	columns, _ := nodeHealthTableColumns(cluster, nodes, config)
	var slurmColumn metricPanelConfig
	for _, column := range columns {
		if column.Key == "slurm_state" {
			slurmColumn = column
			break
		}
	}
	if strings.TrimSpace(slurmColumn.Query) == "" {
		return map[string]string{}
	}

	query := renderMetricQueryForCluster(slurmColumn.Query, cluster, "", "")
	result, err := queryPrometheus(ctx, dataSource, query)
	if err != nil {
		return map[string]string{}
	}

	instanceLabel := metricLabelName(config, "instance", "instance")
	nodeLabel := metricLabelName(config, "node", "node")
	valueLabel := strings.TrimSpace(slurmColumn.ValueLabel)
	if valueLabel == "" {
		valueLabel = "state"
	}
	states := map[string]string{}
	for _, item := range result.Data.Result {
		hostname := strings.TrimSpace(item.Metric[nodeLabel])
		if hostname == "" {
			hostname = hostnameFromInstance(item.Metric[instanceLabel])
		}
		if hostname == "" {
			continue
		}
		state := strings.TrimSpace(item.Metric[valueLabel])
		if state == "" {
			continue
		}
		states[hostname] = appendUniqueText(states[hostname], state)
	}
	return states
}

func filterClusterNodesBySlurmState(nodes []models.Node, states map[string]string, filter string) []models.Node {
	filter = normalizeSlurmState(filter)
	if filter == "" {
		return nodes
	}
	filtered := make([]models.Node, 0, len(nodes))
	for _, node := range nodes {
		if slurmStateMatchesFilter(states[node.Hostname], filter) {
			filtered = append(filtered, node)
		}
	}
	return filtered
}

func slurmStateMatchesFilter(value string, filter string) bool {
	states := normalizedSlurmStates(value)
	if filter == "normal" {
		return len(states) > 0 && slurmStateHealth(value) == "success"
	}
	if filter == "issue" {
		health := slurmStateHealth(value)
		return health == "warning" || health == "danger"
	}
	if filter == "none" {
		return len(states) == 0
	}
	for _, state := range states {
		if state == filter {
			return true
		}
	}
	return false
}

func slurmStateHealth(value string) string {
	states := normalizedSlurmStates(value)
	if len(states) == 0 {
		return ""
	}
	for _, state := range states {
		if slurmDangerStates[state] {
			return "danger"
		}
	}
	for _, state := range states {
		if slurmWarningStates[state] || !slurmNormalStates[state] {
			return "warning"
		}
	}
	return "success"
}

func slurmStateSortRank(value string) int {
	switch slurmStateHealth(value) {
	case "danger":
		return 0
	case "warning":
		return 1
	case "success":
		return 2
	default:
		return 3
	}
}

func normalizedSlurmStates(value string) []string {
	parts := strings.Split(value, ",")
	states := make([]string, 0, len(parts))
	seen := map[string]struct{}{}
	for _, part := range parts {
		state := normalizeSlurmState(part)
		if state == "" {
			continue
		}
		if _, ok := seen[state]; ok {
			continue
		}
		seen[state] = struct{}{}
		states = append(states, state)
	}
	return states
}

func normalizeSlurmState(value string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(value)), "-", "_")
}

var slurmNormalStates = map[string]bool{
	"alloc":      true,
	"allocated":  true,
	"comp":       true,
	"completing": true,
	"idle":       true,
	"mix":        true,
	"mixed":      true,
	"planned":    true,
}

var slurmWarningStates = map[string]bool{
	"drain":         true,
	"draining":      true,
	"maint":         true,
	"maintenance":   true,
	"planned_down":  true,
	"power_down":    true,
	"powering_down": true,
	"power_up":      true,
	"powering_up":   true,
	"reboot":        true,
	"reserved":      true,
	"resv":          true,
	"unk":           true,
	"unknown":       true,
}

var slurmDangerStates = map[string]bool{
	"down":           true,
	"fail":           true,
	"failing":        true,
	"no_respond":     true,
	"not_responding": true,
}
