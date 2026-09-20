package api

import (
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func clusterNodeSlurmStatesFromDatabase(clusterID uint, nodes []models.Node) map[string]string {
	if len(nodes) == 0 {
		return map[string]string{}
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND key = ? AND enabled = ?", platformVariableDefinitionSource, "node.scheduler.state", true).First(&variable).Error; err != nil {
		return map[string]string{}
	}
	nodeIDs := make([]uint, 0, len(nodes))
	hostnames := make(map[uint]string, len(nodes))
	for _, node := range nodes {
		nodeIDs = append(nodeIDs, node.ID)
		hostnames[node.ID] = node.Hostname
	}
	var rows []models.PlatformVariableLatestSample
	if err := database.DB.Where("variable_id = ? AND cluster_id = ? AND node_id IN ? AND (expires_at IS NULL OR expires_at > ?)", variable.ID, clusterID, nodeIDs, time.Now()).Order("observed_at ASC, id ASC").Find(&rows).Error; err != nil {
		return map[string]string{}
	}
	states := map[string]string{}
	for _, row := range rows {
		if row.NodeID == nil {
			continue
		}
		state := strings.TrimSpace(fmt.Sprint(row.Labels["state"]))
		if state == "" || state == "<nil>" {
			state = strings.TrimSpace(row.ValueString)
		}
		if state != "" {
			hostname := hostnames[*row.NodeID]
			states[hostname] = appendUniqueText(states[hostname], state)
		}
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
