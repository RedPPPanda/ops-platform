package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type nodeHealthDiskWindow struct {
	WindowSeconds       int                             `json:"window_seconds"`
	RestrictedQuery     string                          `json:"restricted_query"`
	RestrictedSeries    int                             `json:"restricted_series"`
	RestrictedNodes     int                             `json:"restricted_nodes"`
	RestrictedUnmatched int                             `json:"restricted_unmatched_series"`
	RestrictedToCurrent nodeHealthRateComparisonSummary `json:"restricted_to_current"`
	LegacyToRestricted  nodeHealthRateComparisonSummary `json:"legacy_to_restricted"`
}

type nodeHealthDiskSemanticItem struct {
	Direction             string                          `json:"direction"`
	LegacyVariable        string                          `json:"legacy_variable"`
	CurrentVariable       string                          `json:"current_variable"`
	LegacyQuery           string                          `json:"legacy_query"`
	CurrentQuery          string                          `json:"current_query"`
	ExcludedCurrentDevice string                          `json:"excluded_current_device_regex"`
	LegacyTiming          nodeHealthSampleAgeRange        `json:"legacy_timing"`
	CurrentTiming         nodeHealthSampleAgeRange        `json:"current_timing"`
	LegacyToCurrent       nodeHealthRateComparisonSummary `json:"legacy_to_current"`
	Windows               []nodeHealthDiskWindow          `json:"windows"`
	Error                 string                          `json:"error,omitempty"`
}

type nodeHealthDiskSemanticResponse struct {
	Mode           string                       `json:"mode"`
	RuntimeEffect  string                       `json:"runtime_effect"`
	ClusterID      uint                         `json:"cluster_id"`
	ClusterCode    string                       `json:"cluster_code"`
	EvaluationTime time.Time                    `json:"evaluation_time"`
	Items          []nodeHealthDiskSemanticItem `json:"items"`
	Total          int                          `json:"total"`
	Errors         int                          `json:"errors"`
}

var nodeHealthDiskSemanticPairs = []struct {
	Direction   string
	LegacyKey   string
	CurrentKey  string
	LegacyBase  string
	CurrentBase string
}{
	{Direction: "read", LegacyKey: "node.local_disk_read_iops", CurrentKey: "node_ext.local_disk_read_iops", LegacyBase: "node_disk_reads_completed_total", CurrentBase: "node_ext_node_disk_reads_completed_total"},
	{Direction: "write", LegacyKey: "node.local_disk_write_iops", CurrentKey: "node_ext.local_disk_write_iops", LegacyBase: "node_disk_writes_completed_total", CurrentBase: "node_ext_node_disk_writes_completed_total"},
}

const nodeHealthExtraNVMePartitionRegex = `nvme.*p[0-9]+$`

// AuditLegacyNodeHealthDiskSemantics quantifies the effect of new-only NVMe
// partition counters and compares fixed rate windows. It is read-only.
func AuditLegacyNodeHealthDiskSemantics(c *gin.Context) {
	clusterID, ok := parseRequiredUintQuery(c, "cluster_id")
	if !ok {
		return
	}
	evaluationTime := time.Now().Add(-30 * time.Second)
	if raw := strings.TrimSpace(c.Query("evaluation_time")); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "evaluation_time must be RFC3339"})
			return
		}
		evaluationTime = parsed
	}
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variable config failed"})
		return
	}
	cluster, dataSource, dataSourceConfig, err := variableClusterMonitoringContext(&clusterID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	var nodes []models.Node
	if err := database.DB.Where("cluster_id = ?", cluster.ID).Order("hostname").Find(&nodes).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster nodes failed"})
		return
	}
	var variables []models.PlatformVariable
	if err := database.DB.Where("definition_source = ?", platformVariableDefinitionSource).Find(&variables).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variables failed"})
		return
	}
	byKey := map[string]models.PlatformVariable{}
	for _, variable := range variables {
		byKey[variable.Key] = variable
	}
	c.JSON(http.StatusOK, auditNodeHealthDiskSemantics(c.Request.Context(), cluster, nodes, dataSource, dataSourceConfig, byKey, evaluationTime))
}

func auditNodeHealthDiskSemantics(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSource models.DataSource, dataSourceConfig models.JSONB, byKey map[string]models.PlatformVariable, evaluationTime time.Time) nodeHealthDiskSemanticResponse {
	response := nodeHealthDiskSemanticResponse{
		Mode: "time_aligned_disk_counter_semantics", RuntimeEffect: "read_only", ClusterID: cluster.ID,
		ClusterCode: cluster.Code, EvaluationTime: evaluationTime, Items: []nodeHealthDiskSemanticItem{}, Total: len(nodeHealthDiskSemanticPairs),
	}
	allowedHosts := map[string]struct{}{}
	for _, node := range nodes {
		allowedHosts[node.Hostname] = struct{}{}
	}
	instanceLabel := metricLabelName(dataSourceConfig, "instance", "instance")
	nodeLabel := metricLabelName(dataSourceConfig, "node", "node")
	for _, pair := range nodeHealthDiskSemanticPairs {
		item := nodeHealthDiskSemanticItem{
			Direction: pair.Direction, LegacyVariable: pair.LegacyKey, CurrentVariable: pair.CurrentKey,
			ExcludedCurrentDevice: nodeHealthExtraNVMePartitionRegex, Windows: []nodeHealthDiskWindow{},
		}
		legacy, legacyOK := byKey[pair.LegacyKey]
		current, currentOK := byKey[pair.CurrentKey]
		if !legacyOK || !currentOK {
			item.Error = "variable mapping is incomplete"
			response.Errors++
			response.Items = append(response.Items, item)
			continue
		}
		item.LegacyQuery = renderMetricQueryForCluster(configString(legacy.Config, "query", ""), cluster, "", "")
		item.CurrentQuery = renderMetricQueryForCluster(configString(current.Config, "query", ""), cluster, "", "")
		legacyValues, err := queryNodeHealthSemanticValues(ctx, dataSource, item.LegacyQuery, &evaluationTime, legacy.Unit, instanceLabel, nodeLabel, allowedHosts, "")
		if err != nil {
			item.Error = err.Error()
			response.Errors++
			response.Items = append(response.Items, item)
			continue
		}
		currentValues, err := queryNodeHealthSemanticValues(ctx, dataSource, item.CurrentQuery, &evaluationTime, current.Unit, instanceLabel, nodeLabel, allowedHosts, "")
		if err != nil {
			item.Error = err.Error()
			response.Errors++
			response.Items = append(response.Items, item)
			continue
		}
		item.LegacyToCurrent = summarizeNodeHealthRateComparison(legacyValues.Values, currentValues.Values)
		legacyAgeQuery := fmt.Sprintf(`time() - timestamp(%s{cluster="$cluster",device!~"loop.*|dm-.*|ram.*"})`, pair.LegacyBase)
		currentAgeQuery := fmt.Sprintf(`time() - timestamp(%s{site="$cluster",device!~"loop.*|dm-.*|ram.*"})`, pair.CurrentBase)
		item.LegacyTiming, err = queryNodeHealthSampleAgeRange(ctx, dataSource, renderMetricQueryForCluster(legacyAgeQuery, cluster, "", ""), &evaluationTime, instanceLabel, nodeLabel, allowedHosts)
		if err != nil {
			item.Error = err.Error()
			response.Errors++
			response.Items = append(response.Items, item)
			continue
		}
		item.CurrentTiming, err = queryNodeHealthSampleAgeRange(ctx, dataSource, renderMetricQueryForCluster(currentAgeQuery, cluster, "", ""), &evaluationTime, instanceLabel, nodeLabel, allowedHosts)
		if err != nil {
			item.Error = err.Error()
			response.Errors++
			response.Items = append(response.Items, item)
			continue
		}
		for _, windowSeconds := range []int{120, 300, 900} {
			query := fmt.Sprintf(`sum by(instance) (rate(%s{site="$cluster",device!~"loop.*|dm-.*|ram.*|%s"}[%ds]))`, pair.CurrentBase, nodeHealthExtraNVMePartitionRegex, windowSeconds)
			query = renderMetricQueryForCluster(query, cluster, "", "")
			restricted, queryErr := queryNodeHealthSemanticValues(ctx, dataSource, query, &evaluationTime, current.Unit, instanceLabel, nodeLabel, allowedHosts, "")
			if queryErr != nil {
				item.Error = queryErr.Error()
				response.Errors++
				break
			}
			item.Windows = append(item.Windows, nodeHealthDiskWindow{
				WindowSeconds: windowSeconds, RestrictedQuery: query, RestrictedSeries: restricted.RawSeries,
				RestrictedNodes: len(restricted.Values), RestrictedUnmatched: restricted.UnmatchedSeries,
				RestrictedToCurrent: summarizeNodeHealthRateComparison(restricted.Values, currentValues.Values),
				LegacyToRestricted:  summarizeNodeHealthRateComparison(legacyValues.Values, restricted.Values),
			})
		}
		response.Items = append(response.Items, item)
	}
	return response
}
