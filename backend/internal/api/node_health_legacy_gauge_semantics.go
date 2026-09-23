package api

import (
	"context"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type nodeHealthGaugeComparison struct {
	LegacySeries         int     `json:"legacy_series"`
	CurrentSeries        int     `json:"current_series"`
	LegacyIdentities     int     `json:"legacy_identities"`
	CurrentIdentities    int     `json:"current_identities"`
	LegacyUnmatched      int     `json:"legacy_unmatched_series"`
	CurrentUnmatched     int     `json:"current_unmatched_series"`
	LegacyDuplicates     int     `json:"legacy_duplicate_identities"`
	CurrentDuplicates    int     `json:"current_duplicate_identities"`
	Matched              int     `json:"matched"`
	Mismatched           int     `json:"mismatched"`
	MissingInCurrent     int     `json:"missing_in_current"`
	MissingInLegacy      int     `json:"missing_in_legacy"`
	AverageAbsoluteDelta float64 `json:"average_absolute_delta"`
	MaximumAbsoluteDelta float64 `json:"maximum_absolute_delta"`
}

type nodeHealthGaugeSemanticItem struct {
	Kind                  string                    `json:"kind"`
	LegacyVariable        string                    `json:"legacy_variable"`
	CurrentVariable       string                    `json:"current_variable"`
	IdentityNormalization string                    `json:"identity_normalization"`
	LegacyQuery           string                    `json:"legacy_query"`
	CurrentQuery          string                    `json:"current_query"`
	LegacyTiming          nodeHealthSampleAgeRange  `json:"legacy_timing"`
	CurrentTiming         nodeHealthSampleAgeRange  `json:"current_timing"`
	Comparison            nodeHealthGaugeComparison `json:"comparison"`
	Error                 string                    `json:"error,omitempty"`
}

type nodeHealthGaugeSemanticResponse struct {
	Mode           string                        `json:"mode"`
	RuntimeEffect  string                        `json:"runtime_effect"`
	ClusterID      uint                          `json:"cluster_id"`
	ClusterCode    string                        `json:"cluster_code"`
	EvaluationTime time.Time                     `json:"evaluation_time"`
	Items          []nodeHealthGaugeSemanticItem `json:"items"`
	Total          int                           `json:"total"`
	Errors         int                           `json:"errors"`
}

type nodeHealthDeviceValues struct {
	Values     map[string]float64
	RawSeries  int
	Unmatched  int
	Duplicates int
}

var nodeHealthGPUVariablePairs = []struct {
	LegacyKey       string
	CurrentKey      string
	LegacyRawQuery  string
	CurrentRawQuery string
}{
	{LegacyKey: "node.gpu_usage_percent", CurrentKey: "node_ext.gpu_usage_percent", LegacyRawQuery: `nvidia_smi_utilization_gpu_ratio{cluster="$cluster"} * 100`, CurrentRawQuery: `node_ext_gpu_utilization_ratio{site="$cluster"} * 100`},
	{LegacyKey: "node.gpu_temperature_celsius", CurrentKey: "node_ext.gpu_temperature_celsius", LegacyRawQuery: `nvidia_smi_temperature_gpu{cluster="$cluster"}`, CurrentRawQuery: `node_ext_gpu_temperature_celsius{site="$cluster"}`},
}

// AuditLegacyNodeHealthGaugeSemantics compares Load1 by hostname and GPU
// gauges by normalized hostname+UUID at one evaluation time. It is read-only.
func AuditLegacyNodeHealthGaugeSemantics(c *gin.Context) {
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
	c.JSON(http.StatusOK, auditNodeHealthGaugeSemantics(c.Request.Context(), cluster, nodes, dataSource, dataSourceConfig, byKey, evaluationTime))
}

func auditNodeHealthGaugeSemantics(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSource models.DataSource, dataSourceConfig models.JSONB, byKey map[string]models.PlatformVariable, evaluationTime time.Time) nodeHealthGaugeSemanticResponse {
	response := nodeHealthGaugeSemanticResponse{
		Mode: "time_aligned_gauge_semantics", RuntimeEffect: "read_only", ClusterID: cluster.ID,
		ClusterCode: cluster.Code, EvaluationTime: evaluationTime, Items: []nodeHealthGaugeSemanticItem{}, Total: 1 + len(nodeHealthGPUVariablePairs),
	}
	allowedHosts := map[string]struct{}{}
	for _, node := range nodes {
		allowedHosts[node.Hostname] = struct{}{}
	}
	instanceLabel := metricLabelName(dataSourceConfig, "instance", "instance")
	nodeLabel := metricLabelName(dataSourceConfig, "node", "node")
	loadItem := auditNodeHealthLoadGauge(ctx, cluster, dataSource, byKey, &evaluationTime, instanceLabel, nodeLabel, allowedHosts)
	if loadItem.Error != "" {
		response.Errors++
	}
	response.Items = append(response.Items, loadItem)
	for _, pair := range nodeHealthGPUVariablePairs {
		item := auditNodeHealthGPUGauge(ctx, cluster, dataSource, pair.LegacyKey, pair.CurrentKey, pair.LegacyRawQuery, pair.CurrentRawQuery, byKey, &evaluationTime, instanceLabel, nodeLabel, allowedHosts)
		if item.Error != "" {
			response.Errors++
		}
		response.Items = append(response.Items, item)
	}
	return response
}

func auditNodeHealthLoadGauge(ctx context.Context, cluster models.Cluster, dataSource models.DataSource, byKey map[string]models.PlatformVariable, at *time.Time, instanceLabel string, nodeLabel string, allowedHosts map[string]struct{}) nodeHealthGaugeSemanticItem {
	item := nodeHealthGaugeSemanticItem{Kind: "load1_by_hostname", LegacyVariable: "node.load1", CurrentVariable: "node_ext.load1", IdentityNormalization: "hostname_from_node_or_instance"}
	legacy, legacyOK := byKey[item.LegacyVariable]
	current, currentOK := byKey[item.CurrentVariable]
	if !legacyOK || !currentOK {
		item.Error = "variable mapping is incomplete"
		return item
	}
	item.LegacyQuery = renderMetricQueryForCluster(configString(legacy.Config, "query", ""), cluster, "", "")
	item.CurrentQuery = renderMetricQueryForCluster(configString(current.Config, "query", ""), cluster, "", "")
	legacyValues, err := queryNodeHealthSemanticValues(ctx, dataSource, item.LegacyQuery, at, legacy.Unit, instanceLabel, nodeLabel, allowedHosts, "")
	if err != nil {
		item.Error = err.Error()
		return item
	}
	currentValues, err := queryNodeHealthSemanticValues(ctx, dataSource, item.CurrentQuery, at, current.Unit, instanceLabel, nodeLabel, allowedHosts, "")
	if err != nil {
		item.Error = err.Error()
		return item
	}
	item.Comparison = gaugeComparisonFromNodeValues(legacyValues, currentValues)
	item.LegacyTiming, err = queryNodeHealthSampleAgeRange(ctx, dataSource, renderMetricQueryForCluster(`time() - timestamp(ce_node_load1{cluster="$cluster"})`, cluster, "", ""), at, instanceLabel, nodeLabel, allowedHosts)
	if err != nil {
		item.Error = err.Error()
		return item
	}
	item.CurrentTiming, err = queryNodeHealthSampleAgeRange(ctx, dataSource, renderMetricQueryForCluster(`time() - timestamp(node_ext_node_load1{site="$cluster"})`, cluster, "", ""), at, instanceLabel, nodeLabel, allowedHosts)
	if err != nil {
		item.Error = err.Error()
	}
	return item
}

func auditNodeHealthGPUGauge(ctx context.Context, cluster models.Cluster, dataSource models.DataSource, legacyKey string, currentKey string, legacyRaw string, currentRaw string, byKey map[string]models.PlatformVariable, at *time.Time, instanceLabel string, nodeLabel string, allowedHosts map[string]struct{}) nodeHealthGaugeSemanticItem {
	item := nodeHealthGaugeSemanticItem{Kind: "gpu_by_normalized_uuid", LegacyVariable: legacyKey, CurrentVariable: currentKey, IdentityNormalization: "hostname + lowercase(uuid_without_GPU_prefix)"}
	legacy, legacyOK := byKey[legacyKey]
	current, currentOK := byKey[currentKey]
	if !legacyOK || !currentOK {
		item.Error = "variable mapping is incomplete"
		return item
	}
	item.LegacyQuery = renderMetricQueryForCluster(legacyRaw, cluster, "", "")
	item.CurrentQuery = renderMetricQueryForCluster(currentRaw, cluster, "", "")
	legacyValues, err := queryNodeHealthDeviceGaugeValues(ctx, dataSource, item.LegacyQuery, at, legacy.Unit, instanceLabel, nodeLabel, allowedHosts)
	if err != nil {
		item.Error = err.Error()
		return item
	}
	currentValues, err := queryNodeHealthDeviceGaugeValues(ctx, dataSource, item.CurrentQuery, at, current.Unit, instanceLabel, nodeLabel, allowedHosts)
	if err != nil {
		item.Error = err.Error()
		return item
	}
	item.Comparison = compareNodeHealthDeviceGauges(legacyValues, currentValues)
	legacyAge := `time() - timestamp(` + strings.TrimSuffix(strings.TrimSpace(legacyRaw), " * 100") + `)`
	currentAge := `time() - timestamp(` + strings.TrimSuffix(strings.TrimSpace(currentRaw), " * 100") + `)`
	item.LegacyTiming, err = queryNodeHealthSampleAgeRange(ctx, dataSource, renderMetricQueryForCluster(legacyAge, cluster, "", ""), at, instanceLabel, nodeLabel, allowedHosts)
	if err != nil {
		item.Error = err.Error()
		return item
	}
	item.CurrentTiming, err = queryNodeHealthSampleAgeRange(ctx, dataSource, renderMetricQueryForCluster(currentAge, cluster, "", ""), at, instanceLabel, nodeLabel, allowedHosts)
	if err != nil {
		item.Error = err.Error()
	}
	return item
}

func queryNodeHealthDeviceGaugeValues(ctx context.Context, dataSource models.DataSource, query string, at *time.Time, unit string, instanceLabel string, nodeLabel string, allowedHosts map[string]struct{}) (nodeHealthDeviceValues, error) {
	result := nodeHealthDeviceValues{Values: map[string]float64{}}
	response, err := queryPrometheusAt(ctx, dataSource, query, at)
	if err != nil {
		return result, err
	}
	result.RawSeries = len(response.Data.Result)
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
		uuid := normalizeNodeHealthGPUUUID(sample.Metric["uuid"])
		if uuid == "" {
			result.Unmatched++
			continue
		}
		identity := hostname + "\x00" + uuid
		if _, exists := result.Values[identity]; exists {
			result.Duplicates++
		}
		result.Values[identity] = normalizeMetricValue(unit, prometheusSampleValue(sample))
	}
	return result, nil
}

func normalizeNodeHealthGPUUUID(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return strings.TrimPrefix(value, "gpu-")
}

func gaugeComparisonFromNodeValues(legacy nodeHealthSemanticValues, current nodeHealthSemanticValues) nodeHealthGaugeComparison {
	matched, mismatched, missingCurrent, missingLegacy, _ := compareNodeHealthValues(legacy.Values, current.Values, 0)
	average, maximum, _ := nodeHealthComparisonDeltas(legacy.Values, current.Values)
	return nodeHealthGaugeComparison{
		LegacySeries: legacy.RawSeries, CurrentSeries: current.RawSeries, LegacyIdentities: len(legacy.Values), CurrentIdentities: len(current.Values),
		LegacyUnmatched: legacy.UnmatchedSeries, CurrentUnmatched: current.UnmatchedSeries, Matched: matched, Mismatched: mismatched,
		MissingInCurrent: missingCurrent, MissingInLegacy: missingLegacy, AverageAbsoluteDelta: average, MaximumAbsoluteDelta: maximum,
	}
}

func compareNodeHealthDeviceGauges(legacy nodeHealthDeviceValues, current nodeHealthDeviceValues) nodeHealthGaugeComparison {
	result := nodeHealthGaugeComparison{
		LegacySeries: legacy.RawSeries, CurrentSeries: current.RawSeries, LegacyIdentities: len(legacy.Values), CurrentIdentities: len(current.Values),
		LegacyUnmatched: legacy.Unmatched, CurrentUnmatched: current.Unmatched, LegacyDuplicates: legacy.Duplicates, CurrentDuplicates: current.Duplicates,
	}
	keys := make([]string, 0, len(legacy.Values)+len(current.Values))
	seen := map[string]struct{}{}
	for key := range legacy.Values {
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	for key := range current.Values {
		if _, exists := seen[key]; !exists {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	totalDelta := 0.0
	for _, key := range keys {
		legacyValue, legacyOK := legacy.Values[key]
		currentValue, currentOK := current.Values[key]
		switch {
		case !legacyOK:
			result.MissingInLegacy++
		case !currentOK:
			result.MissingInCurrent++
		default:
			delta := math.Abs(legacyValue - currentValue)
			totalDelta += delta
			if delta > result.MaximumAbsoluteDelta {
				result.MaximumAbsoluteDelta = delta
			}
			if delta == 0 {
				result.Matched++
			} else {
				result.Mismatched++
			}
		}
	}
	compared := result.Matched + result.Mismatched
	if compared > 0 {
		result.AverageAbsoluteDelta = totalDelta / float64(compared)
	}
	return result
}
