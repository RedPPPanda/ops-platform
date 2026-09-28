package api

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

const (
	nodeTableRunningJobsColumnKey    = "running_jobs"
	nodeTableRunningJobsColumnType   = "job_relation"
	nodeTableRunningJobsColumnSource = "job_current"
)

func appendNodeRunningJobsColumn(columns []metricPanelConfig) []metricPanelConfig {
	for _, column := range columns {
		if column.Key == nodeTableRunningJobsColumnKey {
			return columns
		}
	}
	return append(columns, metricPanelConfig{
		Key:          nodeTableRunningJobsColumnKey,
		Title:        "运行作业",
		Type:         nodeTableRunningJobsColumnType,
		Category:     "作业",
		DisplayOrder: 10,
		Source:       nodeTableRunningJobsColumnSource,
	})
}

func fillNodeTableRunningJobs(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSourceConfig models.JSONB, rows []NodeTableMetricRow, key string, observedAt time.Time) {
	jobsByNodeID := runningJobsByNodeID(ctx, cluster, nodes, dataSourceConfig)
	for index, row := range rows {
		jobs := jobsByNodeID[row.NodeID]
		count := float64(len(jobs))
		item := NodeTableMetricValue{
			Value:      &count,
			Text:       formatNodeTableRunningJobs(jobs, 3),
			Status:     "normal",
			Message:    strings.Join(jobs, ", "),
			ObservedAt: &observedAt,
		}
		if len(jobs) == 0 {
			item.Text = "-"
		}
		rows[index].Values[key] = item
	}
}

func runningJobsByNodeID(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSourceConfig models.JSONB) map[uint][]string {
	relation := nodeTableJobRelation(cluster, dataSourceConfig)
	index := jobNodeAssetIndex(nodes, relation)
	result := map[uint][]string{}

	var currents []models.JobCurrent
	query := database.DB.WithContext(ctx).
		Where("cluster_id = ? AND active = ? AND upper(state) = ?", cluster.ID, true, "RUNNING").
		Order("job_id ASC").
		Find(&currents)
	if query.Error != nil || len(currents) == 0 {
		return result
	}

	seen := map[uint]map[string]struct{}{}
	for _, current := range currents {
		nodeNames := jobCurrentNodeNames(current, relation)
		if len(nodeNames) == 0 {
			continue
		}
		label := nodeTableJobLabel(current)
		for _, nodeName := range nodeNames {
			item, ok := findNodeMatch(nodeName, relation.Normalizers, index)
			if !ok {
				continue
			}
			if seen[item.Node.ID] == nil {
				seen[item.Node.ID] = map[string]struct{}{}
			}
			if _, exists := seen[item.Node.ID][label]; exists {
				continue
			}
			seen[item.Node.ID][label] = struct{}{}
			result[item.Node.ID] = append(result[item.Node.ID], label)
		}
	}
	for nodeID := range result {
		sort.Strings(result[nodeID])
	}
	return result
}

func nodeTableJobRelation(cluster models.Cluster, dataSourceConfig models.JSONB) JobMonitoringNodeRelationConfig {
	templateConfig, _ := jobMonitoringTemplateConfig(cluster)
	config := parseJobMetricConfigForCluster(cluster, dataSourceConfig, templateConfig)
	relation := config.View.NodeRelation
	if relation.SourceField == "" && relation.SourceVariable == "" {
		return defaultJobMonitoringNodeRelationConfig()
	}
	return relation
}

func jobNodeAssetIndex(nodes []models.Node, relation JobMonitoringNodeRelationConfig) map[string]JobNodeResolveItem {
	index := map[string]JobNodeResolveItem{}
	for _, node := range nodes {
		for _, field := range relation.MatchFields {
			for _, value := range nodeMatchFieldValues(node, field) {
				for _, normalized := range normalizeJobNodeCandidates(value, relation.Normalizers) {
					if normalized == "" {
						continue
					}
					if _, exists := index[normalized]; !exists {
						index[normalized] = JobNodeResolveItem{MatchedBy: field, Node: node}
					}
				}
			}
		}
	}
	return index
}

func jobCurrentNodeNames(current models.JobCurrent, relation JobMonitoringNodeRelationConfig) []string {
	for _, key := range []string{relation.SourceField, relation.SourceVariable, "nodes", "job.nodes"} {
		if values := splitNodeNamesFromAny(current.Values[key]); len(values) > 0 {
			return uniqueJobNodeStringsByRelation(values, relation)
		}
		if values := splitNodeNamesFromAny(current.Labels[key]); len(values) > 0 {
			return uniqueJobNodeStringsByRelation(values, relation)
		}
	}
	for _, key := range relation.FallbackFields {
		if values := expandSlurmNodeListValues(current.Values[key]); len(values) > 0 {
			return uniqueJobNodeStringsByRelation(values, relation)
		}
		if values := expandSlurmNodeListValues(current.Labels[key]); len(values) > 0 {
			return uniqueJobNodeStringsByRelation(values, relation)
		}
	}
	if values := expandSlurmNodeListValues(current.Reason); len(values) > 0 {
		return uniqueJobNodeStringsByRelation(values, relation)
	}
	return nil
}

func nodeTableJobLabel(current models.JobCurrent) string {
	jobID := strings.TrimSpace(current.JobID)
	if user := strings.TrimSpace(current.User); user != "" {
		return fmt.Sprintf("%s/%s", jobID, user)
	}
	return jobID
}

func formatNodeTableRunningJobs(jobs []string, limit int) string {
	if len(jobs) == 0 {
		return "-"
	}
	if limit <= 0 || len(jobs) <= limit {
		return strings.Join(jobs, ", ")
	}
	return fmt.Sprintf("%s 等 %d 个", strings.Join(jobs[:limit], ", "), len(jobs))
}
