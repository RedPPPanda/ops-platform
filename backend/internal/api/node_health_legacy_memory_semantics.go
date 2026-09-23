package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type nodeHealthMemoryFormula struct {
	Name       string                          `json:"name"`
	Query      string                          `json:"query"`
	RawSeries  int                             `json:"raw_series"`
	Nodes      int                             `json:"nodes"`
	Unmatched  int                             `json:"unmatched_series"`
	Exact      bool                            `json:"exact"`
	Comparison nodeHealthRateComparisonSummary `json:"comparison"`
}

type nodeHealthMemorySemanticResponse struct {
	Mode                 string                          `json:"mode"`
	RuntimeEffect        string                          `json:"runtime_effect"`
	ClusterID            uint                            `json:"cluster_id"`
	ClusterCode          string                          `json:"cluster_code"`
	EvaluationTime       time.Time                       `json:"evaluation_time"`
	LegacyQuery          string                          `json:"legacy_query"`
	CurrentQuery         string                          `json:"current_query"`
	LegacyTiming         nodeHealthSampleAgeRange        `json:"legacy_timing"`
	CurrentTiming        nodeHealthSampleAgeRange        `json:"current_timing"`
	LegacyToCurrent      nodeHealthRateComparisonSummary `json:"legacy_to_current"`
	Formulas             []nodeHealthMemoryFormula       `json:"formulas"`
	UsedBytesConsistency nodeHealthMemoryFormula         `json:"used_bytes_consistency"`
	Errors               int                             `json:"errors"`
	Error                string                          `json:"error,omitempty"`
}

var nodeHealthMemoryFormulaQueries = []struct {
	Name  string
	Query string
}{
	{Name: "used_bytes_over_total", Query: `node_ext_node_memory_used_bytes{site="$cluster"} / node_ext_node_memory_total_bytes{site="$cluster"} * 100`},
	{Name: "one_minus_available_over_total", Query: `(1 - node_ext_node_memory_available_bytes{site="$cluster"} / node_ext_node_memory_total_bytes{site="$cluster"}) * 100`},
	{Name: "total_minus_free_buffers_cached", Query: `(node_ext_node_memory_total_bytes{site="$cluster"} - node_ext_node_memory_free_bytes{site="$cluster"} - node_ext_node_memory_buffers_bytes{site="$cluster"} - node_ext_node_memory_cached_bytes{site="$cluster"}) / node_ext_node_memory_total_bytes{site="$cluster"} * 100`},
}

// AuditLegacyNodeHealthMemorySemantics proves the field-level formula behind
// the current precomputed memory ratio and contrasts source scrape ages. It is
// read-only and never changes variables, samples, or caches.
func AuditLegacyNodeHealthMemorySemantics(c *gin.Context) {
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
	response := auditNodeHealthMemorySemantics(c.Request.Context(), cluster, nodes, dataSource, dataSourceConfig, byKey, evaluationTime)
	c.JSON(http.StatusOK, response)
}

func auditNodeHealthMemorySemantics(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSource models.DataSource, dataSourceConfig models.JSONB, byKey map[string]models.PlatformVariable, evaluationTime time.Time) nodeHealthMemorySemanticResponse {
	response := nodeHealthMemorySemanticResponse{
		Mode: "time_aligned_memory_semantics", RuntimeEffect: "read_only", ClusterID: cluster.ID,
		ClusterCode: cluster.Code, EvaluationTime: evaluationTime, Formulas: []nodeHealthMemoryFormula{},
	}
	legacy, legacyOK := byKey["node.memory_usage_percent"]
	current, currentOK := byKey["node_ext.memory_usage_percent"]
	if !legacyOK || !currentOK {
		response.Errors = 1
		response.Error = "variable mapping is incomplete"
		return response
	}
	allowedHosts := map[string]struct{}{}
	for _, node := range nodes {
		allowedHosts[node.Hostname] = struct{}{}
	}
	instanceLabel := metricLabelName(dataSourceConfig, "instance", "instance")
	nodeLabel := metricLabelName(dataSourceConfig, "node", "node")
	response.LegacyQuery = renderMetricQueryForCluster(configString(legacy.Config, "query", ""), cluster, "", "")
	response.CurrentQuery = renderMetricQueryForCluster(configString(current.Config, "query", ""), cluster, "", "")
	legacyValues, err := queryNodeHealthSemanticValues(ctx, dataSource, response.LegacyQuery, &evaluationTime, legacy.Unit, instanceLabel, nodeLabel, allowedHosts, "")
	if err != nil {
		return memorySemanticError(response, err)
	}
	currentValues, err := queryNodeHealthSemanticValues(ctx, dataSource, response.CurrentQuery, &evaluationTime, current.Unit, instanceLabel, nodeLabel, allowedHosts, "")
	if err != nil {
		return memorySemanticError(response, err)
	}
	response.LegacyToCurrent = summarizeNodeHealthRateComparison(legacyValues.Values, currentValues.Values)
	response.LegacyTiming, err = queryNodeHealthSampleAgeRange(ctx, dataSource, renderMetricQueryForCluster(`time() - timestamp(node_memory_MemAvailable_bytes{cluster="$cluster"})`, cluster, "", ""), &evaluationTime, instanceLabel, nodeLabel, allowedHosts)
	if err != nil {
		return memorySemanticError(response, err)
	}
	response.CurrentTiming, err = queryNodeHealthSampleAgeRange(ctx, dataSource, renderMetricQueryForCluster(`time() - timestamp(node_ext_node_memory_usage_ratio{site="$cluster"})`, cluster, "", ""), &evaluationTime, instanceLabel, nodeLabel, allowedHosts)
	if err != nil {
		return memorySemanticError(response, err)
	}
	for _, definition := range nodeHealthMemoryFormulaQueries {
		query := renderMetricQueryForCluster(definition.Query, cluster, "", "")
		values, queryErr := queryNodeHealthSemanticValues(ctx, dataSource, query, &evaluationTime, current.Unit, instanceLabel, nodeLabel, allowedHosts, "")
		if queryErr != nil {
			return memorySemanticError(response, queryErr)
		}
		comparison := summarizeNodeHealthRateComparison(values.Values, currentValues.Values)
		response.Formulas = append(response.Formulas, nodeHealthMemoryFormula{
			Name: definition.Name, Query: query, RawSeries: values.RawSeries, Nodes: len(values.Values), Unmatched: values.UnmatchedSeries,
			Exact: rateComparisonExact(comparison, len(values.Values)), Comparison: comparison,
		})
	}
	usedQuery := renderMetricQueryForCluster(`node_ext_node_memory_used_bytes{site="$cluster"}`, cluster, "", "")
	reconstructedUsedQuery := renderMetricQueryForCluster(`node_ext_node_memory_total_bytes{site="$cluster"} - node_ext_node_memory_available_bytes{site="$cluster"}`, cluster, "", "")
	usedValues, err := queryNodeHealthSemanticValues(ctx, dataSource, usedQuery, &evaluationTime, "B", instanceLabel, nodeLabel, allowedHosts, "")
	if err != nil {
		return memorySemanticError(response, err)
	}
	reconstructedUsed, err := queryNodeHealthSemanticValues(ctx, dataSource, reconstructedUsedQuery, &evaluationTime, "B", instanceLabel, nodeLabel, allowedHosts, "")
	if err != nil {
		return memorySemanticError(response, err)
	}
	consistency := summarizeNodeHealthRateComparison(usedValues.Values, reconstructedUsed.Values)
	response.UsedBytesConsistency = nodeHealthMemoryFormula{
		Name: "used_equals_total_minus_available", Query: reconstructedUsedQuery, RawSeries: reconstructedUsed.RawSeries,
		Nodes: len(reconstructedUsed.Values), Unmatched: reconstructedUsed.UnmatchedSeries,
		Exact: rateComparisonExact(consistency, len(reconstructedUsed.Values)), Comparison: consistency,
	}
	return response
}

func rateComparisonExact(comparison nodeHealthRateComparisonSummary, nodes int) bool {
	return nodes > 0 && comparison.Mismatched == 0 && comparison.MissingInCandidate == 0 && comparison.MissingInBaseline == 0
}

func memorySemanticError(response nodeHealthMemorySemanticResponse, err error) nodeHealthMemorySemanticResponse {
	response.Errors++
	response.Error = err.Error()
	return response
}
