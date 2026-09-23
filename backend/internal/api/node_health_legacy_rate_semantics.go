package api

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type nodeHealthRateSemanticPair struct {
	LegacyKey       string
	CurrentKey      string
	Kind            string
	LegacyAgeQuery  string
	CurrentAgeQuery string
	RawQuery        func(windowSeconds int) string
}

type nodeHealthRateComparisonSummary struct {
	Matched              int     `json:"matched"`
	Mismatched           int     `json:"mismatched"`
	MissingInCandidate   int     `json:"missing_in_candidate"`
	MissingInBaseline    int     `json:"missing_in_baseline"`
	AverageAbsoluteDelta float64 `json:"average_absolute_delta"`
	MaximumAbsoluteDelta float64 `json:"maximum_absolute_delta"`
	MaximumRelativeDelta float64 `json:"maximum_relative_delta_percent"`
}

type nodeHealthRateWindow struct {
	WindowSeconds    int                             `json:"window_seconds"`
	RawQuery         string                          `json:"raw_query"`
	RawSeries        int                             `json:"raw_series"`
	RawNodes         int                             `json:"raw_nodes"`
	RawUnmatched     int                             `json:"raw_unmatched_series"`
	RawToPrecomputed nodeHealthRateComparisonSummary `json:"raw_to_precomputed"`
	LegacyToRaw      nodeHealthRateComparisonSummary `json:"legacy_to_raw"`
}

type nodeHealthSampleAgeRange struct {
	Query          string  `json:"query"`
	RawSeries      int     `json:"raw_series"`
	MatchedNodes   int     `json:"matched_nodes"`
	Unmatched      int     `json:"unmatched_series"`
	MinimumSeconds float64 `json:"minimum_seconds"`
	MaximumSeconds float64 `json:"maximum_seconds"`
}

type nodeHealthRateSemanticItem struct {
	LegacyVariable  string                   `json:"legacy_variable"`
	CurrentVariable string                   `json:"current_variable"`
	Kind            string                   `json:"kind"`
	LegacyQuery     string                   `json:"legacy_query"`
	CurrentQuery    string                   `json:"current_query"`
	LegacyTiming    nodeHealthSampleAgeRange `json:"legacy_timing"`
	CurrentTiming   nodeHealthSampleAgeRange `json:"current_timing"`
	Windows         []nodeHealthRateWindow   `json:"windows"`
	Error           string                   `json:"error,omitempty"`
}

type nodeHealthRateSemanticResponse struct {
	Mode           string                       `json:"mode"`
	RuntimeEffect  string                       `json:"runtime_effect"`
	ClusterID      uint                         `json:"cluster_id"`
	ClusterCode    string                       `json:"cluster_code"`
	EvaluationTime time.Time                    `json:"evaluation_time"`
	Items          []nodeHealthRateSemanticItem `json:"items"`
	Total          int                          `json:"total"`
	Errors         int                          `json:"errors"`
}

var nodeHealthRateSemanticPairs = []nodeHealthRateSemanticPair{
	{
		LegacyKey: "node.cpu_usage_percent", CurrentKey: "node_ext.cpu_usage_percent", Kind: "cpu_aggregate_counter_vs_precomputed_ratio",
		LegacyAgeQuery:  `time() - timestamp(node_cpu_seconds_total{cluster="$cluster",mode="idle"})`,
		CurrentAgeQuery: `time() - timestamp(node_ext_node_cpu_usage_ratio{site="$cluster"})`,
		RawQuery: func(windowSeconds int) string {
			return fmt.Sprintf(`(1 - (max by(instance) (rate(node_ext_node_cpu_seconds_total{site="$cluster",mode="idle"}[%ds])) / max by(instance) (node_ext_node_cpu_online_cores{site="$cluster"}))) * 100`, windowSeconds)
		},
	},
	{
		LegacyKey: "node.network_receive_bps", CurrentKey: "node_ext.network_receive_bps", Kind: "network_counter_rate_vs_precomputed_rate",
		LegacyAgeQuery:  `time() - timestamp(node_network_receive_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"})`,
		CurrentAgeQuery: `time() - timestamp(node_ext_node_network_receive_bytes_per_second{site="$cluster",device!~"lo|docker.*|veth.*|br.*"})`,
		RawQuery: func(windowSeconds int) string {
			return fmt.Sprintf(`sum by(instance) (rate(node_ext_node_network_receive_bytes_total{site="$cluster",device!~"lo|docker.*|veth.*|br.*"}[%ds]))`, windowSeconds)
		},
	},
	{
		LegacyKey: "node.network_transmit_bps", CurrentKey: "node_ext.network_transmit_bps", Kind: "network_counter_rate_vs_precomputed_rate",
		LegacyAgeQuery:  `time() - timestamp(node_network_transmit_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"})`,
		CurrentAgeQuery: `time() - timestamp(node_ext_node_network_transmit_bytes_per_second{site="$cluster",device!~"lo|docker.*|veth.*|br.*"})`,
		RawQuery: func(windowSeconds int) string {
			return fmt.Sprintf(`sum by(instance) (rate(node_ext_node_network_transmit_bytes_total{site="$cluster",device!~"lo|docker.*|veth.*|br.*"}[%ds]))`, windowSeconds)
		},
	},
}

// AuditLegacyNodeHealthRateSemantics explains the window and scrape-age
// differences behind the three raw-rate versus precomputed node variables.
// It performs only time-aligned Prometheus reads.
func AuditLegacyNodeHealthRateSemantics(c *gin.Context) {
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
	response := auditNodeHealthRateSemantics(c.Request.Context(), cluster, nodes, dataSource, dataSourceConfig, byKey, evaluationTime)
	c.JSON(http.StatusOK, response)
}

func auditNodeHealthRateSemantics(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSource models.DataSource, dataSourceConfig models.JSONB, byKey map[string]models.PlatformVariable, evaluationTime time.Time) nodeHealthRateSemanticResponse {
	response := nodeHealthRateSemanticResponse{
		Mode: "time_aligned_rate_semantics", RuntimeEffect: "read_only", ClusterID: cluster.ID,
		ClusterCode: cluster.Code, EvaluationTime: evaluationTime, Items: []nodeHealthRateSemanticItem{}, Total: len(nodeHealthRateSemanticPairs),
	}
	allowedHosts := map[string]struct{}{}
	for _, node := range nodes {
		allowedHosts[node.Hostname] = struct{}{}
	}
	instanceLabel := metricLabelName(dataSourceConfig, "instance", "instance")
	nodeLabel := metricLabelName(dataSourceConfig, "node", "node")
	for _, pair := range nodeHealthRateSemanticPairs {
		item := nodeHealthRateSemanticItem{LegacyVariable: pair.LegacyKey, CurrentVariable: pair.CurrentKey, Kind: pair.Kind, Windows: []nodeHealthRateWindow{}}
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
		item.LegacyTiming, err = queryNodeHealthSampleAgeRange(ctx, dataSource, renderMetricQueryForCluster(pair.LegacyAgeQuery, cluster, "", ""), &evaluationTime, instanceLabel, nodeLabel, allowedHosts)
		if err != nil {
			item.Error = err.Error()
			response.Errors++
			response.Items = append(response.Items, item)
			continue
		}
		item.CurrentTiming, err = queryNodeHealthSampleAgeRange(ctx, dataSource, renderMetricQueryForCluster(pair.CurrentAgeQuery, cluster, "", ""), &evaluationTime, instanceLabel, nodeLabel, allowedHosts)
		if err != nil {
			item.Error = err.Error()
			response.Errors++
			response.Items = append(response.Items, item)
			continue
		}
		for _, windowSeconds := range []int{120, 300, 900} {
			rawQuery := renderMetricQueryForCluster(pair.RawQuery(windowSeconds), cluster, "", "")
			rawValues, queryErr := queryNodeHealthSemanticValues(ctx, dataSource, rawQuery, &evaluationTime, current.Unit, instanceLabel, nodeLabel, allowedHosts, "")
			window := nodeHealthRateWindow{WindowSeconds: windowSeconds, RawQuery: rawQuery, RawSeries: rawValues.RawSeries, RawNodes: len(rawValues.Values), RawUnmatched: rawValues.UnmatchedSeries}
			if queryErr != nil {
				item.Error = queryErr.Error()
				response.Errors++
				break
			}
			window.RawToPrecomputed = summarizeNodeHealthRateComparison(rawValues.Values, currentValues.Values)
			window.LegacyToRaw = summarizeNodeHealthRateComparison(legacyValues.Values, rawValues.Values)
			item.Windows = append(item.Windows, window)
		}
		response.Items = append(response.Items, item)
	}
	return response
}

func summarizeNodeHealthRateComparison(baseline map[string]nodeHealthComparisonValue, candidate map[string]nodeHealthComparisonValue) nodeHealthRateComparisonSummary {
	matched, mismatched, missingCandidate, missingBaseline, _ := compareNodeHealthValues(baseline, candidate, 0)
	average, maximum, relative := nodeHealthComparisonDeltas(baseline, candidate)
	return nodeHealthRateComparisonSummary{
		Matched: matched, Mismatched: mismatched, MissingInCandidate: missingCandidate, MissingInBaseline: missingBaseline,
		AverageAbsoluteDelta: average, MaximumAbsoluteDelta: maximum, MaximumRelativeDelta: relative,
	}
}

func queryNodeHealthSampleAgeRange(ctx context.Context, dataSource models.DataSource, query string, at *time.Time, instanceLabel string, nodeLabel string, allowedHosts map[string]struct{}) (nodeHealthSampleAgeRange, error) {
	result := nodeHealthSampleAgeRange{Query: query}
	response, err := queryPrometheusAt(ctx, dataSource, query, at)
	if err != nil {
		return result, err
	}
	result.RawSeries = len(response.Data.Result)
	seen := map[string]struct{}{}
	minimum := math.Inf(1)
	for _, sample := range response.Data.Result {
		hostname := strings.TrimSpace(sample.Metric[nodeLabel])
		if hostname == "" {
			hostname = strings.TrimSpace(sample.Metric["hostname"])
		}
		if hostname == "" {
			hostname = hostnameFromInstance(sample.Metric[instanceLabel])
		}
		if _, exists := allowedHosts[hostname]; !exists {
			result.Unmatched++
			continue
		}
		seen[hostname] = struct{}{}
		age := prometheusSampleValue(sample)
		if age < minimum {
			minimum = age
		}
		if age > result.MaximumSeconds {
			result.MaximumSeconds = age
		}
	}
	result.MatchedNodes = len(seen)
	if !math.IsInf(minimum, 1) {
		result.MinimumSeconds = minimum
	}
	return result, nil
}
