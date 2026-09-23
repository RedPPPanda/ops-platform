package api

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type nodeHealthIPMISensorCount struct {
	Name   string `json:"name"`
	Series int    `json:"series"`
	Nodes  int    `json:"nodes"`
}

type nodeHealthIPMISemanticItem struct {
	Kind             string                      `json:"kind"`
	LegacyVariable   string                      `json:"legacy_variable"`
	CurrentVariable  string                      `json:"current_variable"`
	LegacyQuery      string                      `json:"legacy_query"`
	CurrentQuery     string                      `json:"current_query"`
	LegacyTiming     nodeHealthSampleAgeRange    `json:"legacy_timing"`
	CurrentTiming    nodeHealthSampleAgeRange    `json:"current_timing"`
	LegacySensors    []nodeHealthIPMISensorCount `json:"legacy_sensors"`
	CurrentSensors   []nodeHealthIPMISensorCount `json:"current_sensors"`
	Comparison       nodeHealthGaugeComparison   `json:"comparison"`
	OnlyLegacyNodes  []string                    `json:"only_legacy_nodes"`
	OnlyCurrentNodes []string                    `json:"only_current_nodes"`
	CoverageStatus   string                      `json:"coverage_status"`
	ValueStatus      string                      `json:"value_status"`
	Error            string                      `json:"error,omitempty"`
}

type nodeHealthIPMISemanticResponse struct {
	Mode           string                       `json:"mode"`
	RuntimeEffect  string                       `json:"runtime_effect"`
	ClusterID      uint                         `json:"cluster_id"`
	ClusterCode    string                       `json:"cluster_code"`
	EvaluationTime time.Time                    `json:"evaluation_time"`
	Items          []nodeHealthIPMISemanticItem `json:"items"`
	Total          int                          `json:"total"`
	Errors         int                          `json:"errors"`
}

type nodeHealthIPMISemanticPair struct {
	Kind            string
	LegacyKey       string
	CurrentKey      string
	LegacyRawQuery  string
	CurrentRawQuery string
	LegacyAgeQuery  string
	CurrentAgeQuery string
	AllowedCurrent  map[string]struct{}
}

var nodeHealthIPMISemanticPairs = []nodeHealthIPMISemanticPair{
	{
		Kind: "total_power", LegacyKey: "node.ipmi_power_watts", CurrentKey: "node_ext.ipmi_power_watts",
		LegacyRawQuery:  `(ipmi_power_watts{cluster="$cluster",sensor=~"Power|Total_Power"}) or (ipmi_total_power_watts{cluster="$cluster"})`,
		CurrentRawQuery: `node_ext_ipmi_power_watts{site="$cluster",name=~".*Total.*Power.*|.*total.*power.*|Sys_Total_Power"}`,
		LegacyAgeQuery:  `(time() - timestamp(ipmi_power_watts{cluster="$cluster",sensor=~"Power|Total_Power"})) or (time() - timestamp(ipmi_total_power_watts{cluster="$cluster"}))`,
		CurrentAgeQuery: `time() - timestamp(node_ext_ipmi_power_watts{site="$cluster",name=~".*Total.*Power.*|.*total.*power.*|Sys_Total_Power"})`,
		AllowedCurrent:  map[string]struct{}{"Sys_Total_Power": {}, "Total_Power": {}},
	},
	{
		Kind: "outlet_temperature", LegacyKey: "node.ipmi_outlet_temperature_celsius", CurrentKey: "node_ext.ipmi_outlet_temperature_celsius",
		LegacyRawQuery:  `(ipmi_outlet_temp_celsius{cluster="$cluster"}) or (ipmi_temperature_celsius{cluster="$cluster",sensor=~".*Outlet.*Temp|Outlet_Temp"})`,
		CurrentRawQuery: `node_ext_ipmi_temperature_celsius{site="$cluster",name=~".*Outlet.*Temp.*|.*outlet.*temp.*"}`,
		LegacyAgeQuery:  `(time() - timestamp(ipmi_outlet_temp_celsius{cluster="$cluster"})) or (time() - timestamp(ipmi_temperature_celsius{cluster="$cluster",sensor=~".*Outlet.*Temp|Outlet_Temp"}))`,
		CurrentAgeQuery: `time() - timestamp(node_ext_ipmi_temperature_celsius{site="$cluster",name=~".*Outlet.*Temp.*|.*outlet.*temp.*"})`,
		AllowedCurrent:  map[string]struct{}{"Outlet_Temp": {}, "Sys_Outlet_Temp": {}},
	},
}

// AuditLegacyNodeHealthIPMISemantics compares selected sensors, hostname
// coverage, values, and scrape ages for total power and outlet temperature.
// It never writes variables, samples, cache entries, or node status.
func AuditLegacyNodeHealthIPMISemantics(c *gin.Context) {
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
	c.JSON(http.StatusOK, auditNodeHealthIPMISemantics(c.Request.Context(), cluster, nodes, dataSource, dataSourceConfig, byKey, evaluationTime))
}

func auditNodeHealthIPMISemantics(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSource models.DataSource, dataSourceConfig models.JSONB, byKey map[string]models.PlatformVariable, evaluationTime time.Time) nodeHealthIPMISemanticResponse {
	response := nodeHealthIPMISemanticResponse{
		Mode: "time_aligned_ipmi_semantics", RuntimeEffect: "read_only", ClusterID: cluster.ID,
		ClusterCode: cluster.Code, EvaluationTime: evaluationTime, Items: []nodeHealthIPMISemanticItem{}, Total: len(nodeHealthIPMISemanticPairs),
	}
	allowedHosts := map[string]struct{}{}
	for _, node := range nodes {
		allowedHosts[node.Hostname] = struct{}{}
	}
	instanceLabel := metricLabelName(dataSourceConfig, "instance", "instance")
	nodeLabel := metricLabelName(dataSourceConfig, "node", "node")
	for _, pair := range nodeHealthIPMISemanticPairs {
		item := nodeHealthIPMISemanticItem{
			Kind: pair.Kind, LegacyVariable: pair.LegacyKey, CurrentVariable: pair.CurrentKey,
			LegacySensors: []nodeHealthIPMISensorCount{}, CurrentSensors: []nodeHealthIPMISensorCount{},
			OnlyLegacyNodes: []string{}, OnlyCurrentNodes: []string{},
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
		item.Comparison = gaugeComparisonFromNodeValues(legacyValues, currentValues)
		item.OnlyLegacyNodes, item.OnlyCurrentNodes = nodeHealthCoverageSamples(legacyValues.Values, currentValues.Values, 20)
		item.CoverageStatus = nodeHealthIPMICoverageStatus(legacyValues.Values, currentValues.Values, pair.AllowedCurrent)
		item.ValueStatus = nodeHealthIPMIValueStatus(item.Comparison)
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
		item.LegacySensors, err = queryNodeHealthIPMISensorInventory(ctx, dataSource, renderMetricQueryForCluster(pair.LegacyRawQuery, cluster, "", ""), &evaluationTime, instanceLabel, nodeLabel, allowedHosts)
		if err != nil {
			item.Error = err.Error()
			response.Errors++
			response.Items = append(response.Items, item)
			continue
		}
		item.CurrentSensors, err = queryNodeHealthIPMISensorInventory(ctx, dataSource, renderMetricQueryForCluster(pair.CurrentRawQuery, cluster, "", ""), &evaluationTime, instanceLabel, nodeLabel, allowedHosts)
		if err != nil {
			item.Error = err.Error()
			response.Errors++
		}
		if !ipmiSensorNamesAllowed(item.CurrentSensors, pair.AllowedCurrent) {
			item.CoverageStatus = "unexpected_current_sensor"
		}
		response.Items = append(response.Items, item)
	}
	return response
}

func queryNodeHealthIPMISensorInventory(ctx context.Context, dataSource models.DataSource, query string, at *time.Time, instanceLabel string, nodeLabel string, allowedHosts map[string]struct{}) ([]nodeHealthIPMISensorCount, error) {
	response, err := queryPrometheusAt(ctx, dataSource, query, at)
	if err != nil {
		return nil, err
	}
	type inventory struct {
		series int
		nodes  map[string]struct{}
	}
	byName := map[string]*inventory{}
	for _, sample := range response.Data.Result {
		hostname := strings.TrimSpace(sample.Metric[nodeLabel])
		if hostname == "" {
			hostname = strings.TrimSpace(sample.Metric["hostname"])
		}
		if hostname == "" {
			hostname = hostnameFromInstance(sample.Metric[instanceLabel])
		}
		if _, exists := allowedHosts[hostname]; !exists {
			continue
		}
		name := strings.TrimSpace(sample.Metric["name"])
		if name == "" {
			name = strings.TrimSpace(sample.Metric["sensor"])
		}
		if name == "" {
			name = strings.TrimSpace(sample.Metric["__name__"])
		}
		if byName[name] == nil {
			byName[name] = &inventory{nodes: map[string]struct{}{}}
		}
		byName[name].series++
		byName[name].nodes[hostname] = struct{}{}
	}
	names := make([]string, 0, len(byName))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)
	result := make([]nodeHealthIPMISensorCount, 0, len(names))
	for _, name := range names {
		result = append(result, nodeHealthIPMISensorCount{Name: name, Series: byName[name].series, Nodes: len(byName[name].nodes)})
	}
	return result, nil
}

func nodeHealthCoverageSamples(legacy map[string]nodeHealthComparisonValue, current map[string]nodeHealthComparisonValue, limit int) ([]string, []string) {
	onlyLegacy, onlyCurrent := []string{}, []string{}
	for hostname := range legacy {
		if _, exists := current[hostname]; !exists {
			onlyLegacy = append(onlyLegacy, hostname)
		}
	}
	for hostname := range current {
		if _, exists := legacy[hostname]; !exists {
			onlyCurrent = append(onlyCurrent, hostname)
		}
	}
	sort.Strings(onlyLegacy)
	sort.Strings(onlyCurrent)
	if len(onlyLegacy) > limit {
		onlyLegacy = onlyLegacy[:limit]
	}
	if len(onlyCurrent) > limit {
		onlyCurrent = onlyCurrent[:limit]
	}
	return onlyLegacy, onlyCurrent
}

func nodeHealthIPMICoverageStatus(legacy map[string]nodeHealthComparisonValue, current map[string]nodeHealthComparisonValue, _ map[string]struct{}) string {
	if len(legacy) == 0 && len(current) == 0 {
		return "no_data"
	}
	if len(legacy) == 0 {
		return "legacy_source_absent"
	}
	for hostname := range legacy {
		if _, exists := current[hostname]; !exists {
			return "current_coverage_regression"
		}
	}
	if len(current) > len(legacy) {
		return "current_coverage_expansion"
	}
	return "same_coverage"
}

func nodeHealthIPMIValueStatus(comparison nodeHealthGaugeComparison) string {
	if comparison.LegacyIdentities == 0 || comparison.CurrentIdentities == 0 {
		return "not_comparable"
	}
	if comparison.Mismatched == 0 {
		return "exact_on_overlap"
	}
	return "mismatch_on_overlap"
}

func ipmiSensorNamesAllowed(sensors []nodeHealthIPMISensorCount, allowed map[string]struct{}) bool {
	for _, sensor := range sensors {
		if _, exists := allowed[sensor.Name]; !exists {
			return false
		}
	}
	return true
}
