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

type nodeHealthLegacyPair struct {
	LegacyKey              string
	CurrentKey             string
	Reducer                string
	DifferenceClass        string
	RequiresQueryNarrowing bool
}

type nodeHealthSemanticValues struct {
	Values          map[string]nodeHealthComparisonValue
	RawSeries       int
	UnmatchedSeries int
}

type nodeHealthLegacyComparisonItem struct {
	LegacyVariable         string                       `json:"legacy_variable"`
	CurrentVariable        string                       `json:"current_variable"`
	LegacyQuery            string                       `json:"legacy_query"`
	CurrentQuery           string                       `json:"current_query"`
	LegacySeries           int                          `json:"legacy_series"`
	CurrentSeries          int                          `json:"current_series"`
	LegacyNodes            int                          `json:"legacy_nodes"`
	CurrentNodes           int                          `json:"current_nodes"`
	LegacyUnmatchedSeries  int                          `json:"legacy_unmatched_series"`
	CurrentUnmatchedSeries int                          `json:"current_unmatched_series"`
	Matched                int                          `json:"matched"`
	Mismatched             int                          `json:"mismatched"`
	MissingInCurrent       int                          `json:"missing_in_current"`
	MissingInLegacy        int                          `json:"missing_in_legacy"`
	AverageAbsoluteDelta   float64                      `json:"average_absolute_delta"`
	MaximumAbsoluteDelta   float64                      `json:"maximum_absolute_delta"`
	MaximumRelativeDelta   float64                      `json:"maximum_relative_delta_percent"`
	DifferenceClass        string                       `json:"difference_class"`
	RequiresQueryNarrowing bool                         `json:"requires_query_narrowing"`
	Status                 string                       `json:"status"`
	Error                  string                       `json:"error,omitempty"`
	Samples                []nodeHealthComparisonSample `json:"samples,omitempty"`
}

type nodeHealthLegacyComparisonResponse struct {
	Mode                    string                           `json:"mode"`
	RuntimeEffect           string                           `json:"runtime_effect"`
	ClusterID               uint                             `json:"cluster_id"`
	ClusterCode             string                           `json:"cluster_code"`
	EvaluationTime          time.Time                        `json:"evaluation_time"`
	Items                   []nodeHealthLegacyComparisonItem `json:"items"`
	Total                   int                              `json:"total"`
	Exact                   int                              `json:"exact"`
	Mismatch                int                              `json:"mismatch"`
	LegacyNoDataCurrentData int                              `json:"legacy_no_data_current_data"`
	CurrentMissing          int                              `json:"current_missing"`
	NoData                  int                              `json:"no_data"`
	QueryNarrowingRequired  int                              `json:"query_narrowing_required"`
	Errors                  int                              `json:"errors"`
}

var nodeHealthLegacyPairs = []nodeHealthLegacyPair{
	{LegacyKey: "node.health.status", CurrentKey: "node_ext.health.status", Reducer: "max", DifferenceClass: "narrowed_availability_scope"},
	{LegacyKey: "node.cpu_usage_percent", CurrentKey: "node_ext.cpu_usage_percent", DifferenceClass: "raw_rate_vs_precomputed"},
	{LegacyKey: "node.memory_usage_percent", CurrentKey: "node_ext.memory_usage_percent", DifferenceClass: "raw_formula_vs_precomputed"},
	{LegacyKey: "node.load1", CurrentKey: "node_ext.load1", DifferenceClass: "parallel_gauge_and_coverage"},
	{LegacyKey: "node.network_receive_bps", CurrentKey: "node_ext.network_receive_bps", DifferenceClass: "raw_rate_vs_precomputed"},
	{LegacyKey: "node.network_transmit_bps", CurrentKey: "node_ext.network_transmit_bps", DifferenceClass: "raw_rate_vs_precomputed"},
	{LegacyKey: "node.gpu_usage_percent", CurrentKey: "node_ext.gpu_usage_percent", DifferenceClass: "parallel_gauge_source"},
	{LegacyKey: "node.gpu_temperature_celsius", CurrentKey: "node_ext.gpu_temperature_celsius", DifferenceClass: "parallel_gauge_source"},
	{LegacyKey: "node.ipmi_power_watts", CurrentKey: "node_ext.ipmi_power_watts", DifferenceClass: "sensor_selector_and_coverage"},
	{LegacyKey: "node.ipmi_outlet_temperature_celsius", CurrentKey: "node_ext.ipmi_outlet_temperature_celsius", DifferenceClass: "sensor_selector_and_coverage"},
	{LegacyKey: "node.local_disk_read_iops", CurrentKey: "node_ext.local_disk_read_iops", DifferenceClass: "parallel_counter_rate"},
	{LegacyKey: "node.local_disk_write_iops", CurrentKey: "node_ext.local_disk_write_iops", DifferenceClass: "parallel_counter_rate"},
}

// CompareLegacyNodeHealthVariables compares the old exporter queries with the
// active node_ext variables at one Prometheus evaluation time. It is read-only.
func CompareLegacyNodeHealthVariables(c *gin.Context) {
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
	response := compareLegacyNodeHealthPairs(c.Request.Context(), cluster, nodes, dataSource, dataSourceConfig, byKey, evaluationTime)
	c.JSON(http.StatusOK, response)
}

func compareLegacyNodeHealthPairs(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSource models.DataSource, dataSourceConfig models.JSONB, byKey map[string]models.PlatformVariable, evaluationTime time.Time) nodeHealthLegacyComparisonResponse {
	response := nodeHealthLegacyComparisonResponse{
		Mode: "time_aligned_semantic_dual_read", RuntimeEffect: "read_only", ClusterID: cluster.ID,
		ClusterCode: cluster.Code, EvaluationTime: evaluationTime, Items: []nodeHealthLegacyComparisonItem{}, Total: len(nodeHealthLegacyPairs),
	}
	allowedHosts := map[string]struct{}{}
	for _, node := range nodes {
		allowedHosts[node.Hostname] = struct{}{}
	}
	instanceLabel := metricLabelName(dataSourceConfig, "instance", "instance")
	nodeLabel := metricLabelName(dataSourceConfig, "node", "node")
	for _, pair := range nodeHealthLegacyPairs {
		item := nodeHealthLegacyComparisonItem{
			LegacyVariable: pair.LegacyKey, CurrentVariable: pair.CurrentKey,
			DifferenceClass: pair.DifferenceClass, RequiresQueryNarrowing: pair.RequiresQueryNarrowing,
			Samples: []nodeHealthComparisonSample{},
		}
		if pair.RequiresQueryNarrowing {
			response.QueryNarrowingRequired++
		}
		legacy, legacyExists := byKey[pair.LegacyKey]
		current, currentExists := byKey[pair.CurrentKey]
		if !legacyExists || !currentExists {
			item.Status = "error"
			item.Error = "variable mapping is incomplete"
			response.Errors++
			response.Items = append(response.Items, item)
			continue
		}
		item.LegacyQuery = renderMetricQueryForCluster(configString(legacy.Config, "query", ""), cluster, "", "")
		item.CurrentQuery = renderMetricQueryForCluster(configString(current.Config, "query", ""), cluster, "", "")
		legacyValues, err := queryNodeHealthSemanticValues(ctx, dataSource, item.LegacyQuery, &evaluationTime, legacy.Unit, instanceLabel, nodeLabel, allowedHosts, pair.Reducer)
		if err != nil {
			item.Status = "error"
			item.Error = err.Error()
			response.Errors++
			response.Items = append(response.Items, item)
			continue
		}
		currentValues, err := queryNodeHealthSemanticValues(ctx, dataSource, item.CurrentQuery, &evaluationTime, current.Unit, instanceLabel, nodeLabel, allowedHosts, pair.Reducer)
		if err != nil {
			item.Status = "error"
			item.Error = err.Error()
			response.Errors++
			response.Items = append(response.Items, item)
			continue
		}
		item.LegacySeries, item.CurrentSeries = legacyValues.RawSeries, currentValues.RawSeries
		item.LegacyNodes, item.CurrentNodes = len(legacyValues.Values), len(currentValues.Values)
		item.LegacyUnmatchedSeries, item.CurrentUnmatchedSeries = legacyValues.UnmatchedSeries, currentValues.UnmatchedSeries
		item.Matched, item.Mismatched, item.MissingInCurrent, item.MissingInLegacy, item.Samples = compareNodeHealthValues(legacyValues.Values, currentValues.Values, 20)
		item.AverageAbsoluteDelta, item.MaximumAbsoluteDelta, item.MaximumRelativeDelta = nodeHealthComparisonDeltas(legacyValues.Values, currentValues.Values)
		switch {
		case item.LegacyNodes == 0 && item.CurrentNodes == 0:
			item.Status = "no_data"
			response.NoData++
		case item.LegacyNodes == 0 && item.CurrentNodes > 0:
			item.Status = "legacy_no_data_current_data"
			response.LegacyNoDataCurrentData++
		case item.CurrentNodes == 0:
			item.Status = "current_missing"
			response.CurrentMissing++
		case item.Mismatched == 0 && item.MissingInCurrent == 0 && item.MissingInLegacy == 0:
			if item.RequiresQueryNarrowing {
				item.Status = "exact_requires_query_narrowing"
			} else {
				item.Status = "exact"
			}
			response.Exact++
		default:
			item.Status = "mismatch"
			response.Mismatch++
		}
		response.Items = append(response.Items, item)
	}
	return response
}

func queryNodeHealthSemanticValues(ctx context.Context, dataSource models.DataSource, query string, at *time.Time, unit string, instanceLabel string, nodeLabel string, allowedHosts map[string]struct{}, reducer string) (nodeHealthSemanticValues, error) {
	result := nodeHealthSemanticValues{Values: map[string]nodeHealthComparisonValue{}}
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
			result.UnmatchedSeries++
			continue
		}
		number := normalizeMetricValue(unit, prometheusSampleValue(sample))
		current, exists := result.Values[hostname]
		if !exists || current.Number == nil {
			current.Number = &number
		} else {
			switch reducer {
			case "max":
				if number > *current.Number {
					current.Number = &number
				}
			case "min":
				if number < *current.Number {
					current.Number = &number
				}
			default:
				current.Number = &number
			}
		}
		result.Values[hostname] = current
	}
	return result, nil
}

func nodeHealthComparisonDeltas(legacy map[string]nodeHealthComparisonValue, current map[string]nodeHealthComparisonValue) (float64, float64, float64) {
	total, count, maximum, maximumRelative := 0.0, 0, 0.0, 0.0
	for hostname, legacyValue := range legacy {
		currentValue, exists := current[hostname]
		if !exists || legacyValue.Number == nil || currentValue.Number == nil {
			continue
		}
		delta := math.Abs(*legacyValue.Number - *currentValue.Number)
		total += delta
		count++
		if delta > maximum {
			maximum = delta
		}
		if math.Abs(*legacyValue.Number) > 0 {
			relative := delta / math.Abs(*legacyValue.Number) * 100
			if relative > maximumRelative {
				maximumRelative = relative
			}
		}
	}
	if count == 0 {
		return 0, 0, 0
	}
	return total / float64(count), maximum, maximumRelative
}

func sortedNodeHealthLegacyPairKeys() []string {
	keys := make([]string, 0, len(nodeHealthLegacyPairs))
	for _, pair := range nodeHealthLegacyPairs {
		keys = append(keys, pair.LegacyKey)
	}
	sort.Strings(keys)
	return keys
}
