package api

import (
	"fmt"
	"time"

	"ops-platform/backend/internal/models"
)

func monitoringStatusCounts(nodes []models.Node) []ClusterStatusCount {
	counts := map[string]int64{"online": 0, "stale": 0, "offline": 0, "unknown": 0, "maintenance": 0}
	for _, node := range nodes {
		status := defaultString(node.Status, "unknown")
		if _, ok := counts[status]; !ok {
			counts[status] = 0
		}
		counts[status]++
	}
	return monitoringStatusCountsFromMap(counts)
}

func monitoringStatusCountsFromMap(counts map[string]int64) []ClusterStatusCount {
	statuses := []string{"online", "stale", "offline", "unknown", "maintenance"}
	result := make([]ClusterStatusCount, 0, len(statuses))
	for _, status := range statuses {
		result = append(result, ClusterStatusCount{Status: status, Count: counts[status]})
	}
	return result
}

func monitoringNode(node models.Node, status string, observedAt *time.Time, now time.Time, observedAfter time.Duration) ClusterMonitoringNode {
	message := ""
	if observedAt == nil {
		message = "无观测时间"
	} else {
		age := now.Sub(*observedAt)
		if age > observedAfter {
			message = fmt.Sprintf("超过 %.0f 分钟未观测", age.Minutes())
		}
	}
	return ClusterMonitoringNode{
		ID:             node.ID,
		Hostname:       node.Hostname,
		ManagementIP:   node.ManagementIP,
		Role:           node.Role,
		Status:         defaultString(status, "unknown"),
		LastObservedAt: observedAt,
		Message:        message,
	}
}

func limitMonitoringNodes(nodes []ClusterMonitoringNode, limit int) []ClusterMonitoringNode {
	if len(nodes) <= limit {
		return nodes
	}
	return nodes[:limit]
}
