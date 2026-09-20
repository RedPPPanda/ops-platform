package api

import (
	"crypto/sha1"
	"fmt"
	"sort"
	"strings"

	"ops-platform/backend/internal/models"
)

func nodeTableEmptyResponse(clusterID uint, nodes []models.Node, source string) NodeTableMetricsResponse {
	return NodeTableMetricsResponse{
		ClusterID: clusterID,
		Source:    source,
		Columns:   []NodeTableMetricColumn{},
		Rows:      nodeTableRows(nodes),
	}
}

func nodeTableRows(nodes []models.Node) []NodeTableMetricRow {
	rows := make([]NodeTableMetricRow, 0, len(nodes))
	for _, node := range nodes {
		rows = append(rows, NodeTableMetricRow{
			NodeID:   node.ID,
			Hostname: node.Hostname,
			Values:   map[string]NodeTableMetricValue{},
		})
	}
	return rows
}

func fillTableColumnError(rows []NodeTableMetricRow, key string, message string) {
	message = safeMetricErrorMessage(message)
	for index := range rows {
		rows[index].Values[key] = NodeTableMetricValue{
			Status:  "error",
			Message: message,
		}
	}
}

func nodeTableMetricsSignature(nodes []models.Node, columns []metricPanelConfig) string {
	parts := make([]string, 0, len(nodes)+len(columns))
	for _, node := range nodes {
		parts = append(parts, fmt.Sprintf("node:%d:%s", node.ID, node.Hostname))
	}
	for _, column := range columns {
		parts = append(parts, fmt.Sprintf("column:%s:%s:%s:%s:%s:%s:%s:%s:%d", column.Key, column.Title, column.Type, column.Unit, column.Source, column.VariableKey, column.ValueLabel, column.Query, column.TTLSeconds))
	}
	sort.Strings(parts)
	sum := sha1.Sum([]byte(strings.Join(parts, "|")))
	return fmt.Sprintf("%x", sum)
}
