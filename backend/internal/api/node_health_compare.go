package api

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

const nodeHealthSchedulerMigrationGroup = "node_health_scheduler"

type nodeHealthComparisonSample struct {
	Hostname  string `json:"hostname"`
	Baseline  string `json:"baseline,omitempty"`
	Candidate string `json:"candidate,omitempty"`
	Status    string `json:"status"`
}

type nodeHealthComparisonItem struct {
	FieldKey           string                       `json:"field_key"`
	VariableKey        string                       `json:"variable_key"`
	ValueLabel         string                       `json:"value_label,omitempty"`
	BaselineQuery      string                       `json:"baseline_query,omitempty"`
	CandidateQuery     string                       `json:"candidate_query"`
	BaselineCount      int                          `json:"baseline_count"`
	CandidateCount     int                          `json:"candidate_count"`
	Matched            int                          `json:"matched"`
	Mismatched         int                          `json:"mismatched"`
	MissingInCandidate int                          `json:"missing_in_candidate"`
	MissingInBaseline  int                          `json:"missing_in_baseline"`
	Status             string                       `json:"status"`
	Error              string                       `json:"error,omitempty"`
	Samples            []nodeHealthComparisonSample `json:"samples,omitempty"`
}

type nodeHealthComparisonResponse struct {
	Mode                  string                     `json:"mode"`
	RuntimeEffect         string                     `json:"runtime_effect"`
	ClusterID             uint                       `json:"cluster_id"`
	ClusterCode           string                     `json:"cluster_code"`
	EvaluationTime        time.Time                  `json:"evaluation_time"`
	Items                 []nodeHealthComparisonItem `json:"items"`
	TotalCandidates       int                        `json:"total_candidates"`
	ComparedFields        int                        `json:"compared_fields"`
	ExactFields           int                        `json:"exact_fields"`
	MismatchFields        int                        `json:"mismatch_fields"`
	NoDataFields          int                        `json:"no_data_fields"`
	CandidateOnlyFields   int                        `json:"candidate_only_fields"`
	AlreadySwitchedFields int                        `json:"already_switched_fields"`
	ErrorFields           int                        `json:"error_fields"`
}

type nodeHealthComparisonValue struct {
	Number *float64
	Texts  []string
}

// CompareNodeHealthCandidates executes candidate and current direct queries at
// one evaluation time. It never writes samples, caches, templates, or status.
func CompareNodeHealthCandidates(c *gin.Context) {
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
	columns, _ := nodeHealthTableColumns(cluster, nodes, dataSourceConfig)
	var variables []models.PlatformVariable
	if err := database.DB.Where("definition_source = ?", platformVariableDefinitionSource).Order("priority, id").Find(&variables).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variables failed"})
		return
	}
	candidates := nodeHealthSchedulerCandidates(variables)
	response := compareNodeHealthCandidateQueries(c.Request.Context(), cluster, nodes, dataSource, dataSourceConfig, columns, candidates, evaluationTime)
	c.JSON(http.StatusOK, response)
}

func parseRequiredUintQuery(c *gin.Context, key string) (uint, bool) {
	value := parseOptionalUint(c.Query(key))
	if value == nil || *value == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": key + " is required"})
		return 0, false
	}
	return *value, true
}

func nodeHealthSchedulerCandidates(variables []models.PlatformVariable) []models.PlatformVariable {
	result := []models.PlatformVariable{}
	for _, variable := range variables {
		if configString(variable.Config, "migration_group", "") == nodeHealthSchedulerMigrationGroup {
			result = append(result, variable)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Priority < result[j].Priority })
	return result
}

func compareNodeHealthCandidateQueries(ctx context.Context, cluster models.Cluster, nodes []models.Node, dataSource models.DataSource, dataSourceConfig models.JSONB, columns []metricPanelConfig, candidates []models.PlatformVariable, evaluationTime time.Time) nodeHealthComparisonResponse {
	response := nodeHealthComparisonResponse{
		Mode: "time_aligned_dual_read", RuntimeEffect: "read_only", ClusterID: cluster.ID,
		ClusterCode: cluster.Code, EvaluationTime: evaluationTime, Items: []nodeHealthComparisonItem{}, TotalCandidates: len(candidates),
	}
	columnByKey := map[string]metricPanelConfig{}
	for _, column := range columns {
		columnByKey[column.Key] = column
	}
	allowedHosts := map[string]struct{}{}
	for _, node := range nodes {
		allowedHosts[node.Hostname] = struct{}{}
	}
	instanceLabel := metricLabelName(dataSourceConfig, "instance", "instance")
	nodeLabel := metricLabelName(dataSourceConfig, "node", "node")
	for _, candidate := range candidates {
		field := strings.TrimSpace(configString(candidate.Config, "field", ""))
		item := nodeHealthComparisonItem{
			FieldKey: field, VariableKey: candidate.Key,
			ValueLabel:     strings.TrimSpace(configString(candidate.Config, "value_label", "")),
			CandidateQuery: renderMetricQueryForCluster(configString(candidate.Config, "query", ""), cluster, "", ""),
			Samples:        []nodeHealthComparisonSample{},
		}
		baseline, hasBaseline := columnByKey[field]
		if hasBaseline && baseline.VariableKey == candidate.Key {
			item.Status = "already_switched"
			response.AlreadySwitchedFields++
			response.Items = append(response.Items, item)
			continue
		}
		if item.CandidateQuery == "" {
			item.Status = "error"
			item.Error = "candidate query is empty"
			response.ErrorFields++
			response.Items = append(response.Items, item)
			continue
		}
		candidateValues, err := nodeHealthQueryComparisonValues(ctx, dataSource, item.CandidateQuery, &evaluationTime, item.ValueLabel, candidate.Unit, instanceLabel, nodeLabel, allowedHosts)
		if err != nil {
			item.Status = "error"
			item.Error = err.Error()
			response.ErrorFields++
			response.Items = append(response.Items, item)
			continue
		}
		item.CandidateCount = len(candidateValues)
		if !hasBaseline || strings.TrimSpace(baseline.Query) == "" {
			item.Status = "candidate_only"
			item.MissingInBaseline = len(candidateValues)
			item.Samples = nodeHealthCandidateOnlySamples(candidateValues, 20)
			response.CandidateOnlyFields++
			response.Items = append(response.Items, item)
			continue
		}

		item.BaselineQuery = renderMetricQueryForCluster(baseline.Query, cluster, "", "")
		baselineValues, err := nodeHealthQueryComparisonValues(ctx, dataSource, item.BaselineQuery, &evaluationTime, item.ValueLabel, baseline.Unit, instanceLabel, nodeLabel, allowedHosts)
		if err != nil {
			item.Status = "error"
			item.Error = err.Error()
			response.ErrorFields++
			response.Items = append(response.Items, item)
			continue
		}
		item.BaselineCount = len(baselineValues)
		item.Matched, item.Mismatched, item.MissingInCandidate, item.MissingInBaseline, item.Samples = compareNodeHealthValues(baselineValues, candidateValues, 20)
		response.ComparedFields++
		if item.BaselineCount > 0 && item.CandidateCount > 0 && item.Mismatched == 0 && item.MissingInCandidate == 0 && item.MissingInBaseline == 0 {
			item.Status = "exact"
			response.ExactFields++
		} else if item.BaselineCount == 0 && item.CandidateCount == 0 {
			item.Status = "no_data"
			response.NoDataFields++
		} else {
			item.Status = "mismatch"
			response.MismatchFields++
		}
		response.Items = append(response.Items, item)
	}
	return response
}

func nodeHealthQueryComparisonValues(ctx context.Context, dataSource models.DataSource, query string, at *time.Time, valueLabel string, unit string, instanceLabel string, nodeLabel string, allowedHosts map[string]struct{}) (map[string]nodeHealthComparisonValue, error) {
	result, err := queryPrometheusAt(ctx, dataSource, query, at)
	if err != nil {
		return nil, err
	}
	values := map[string]nodeHealthComparisonValue{}
	for _, sample := range result.Data.Result {
		hostname := strings.TrimSpace(sample.Metric[nodeLabel])
		if hostname == "" {
			hostname = strings.TrimSpace(sample.Metric["hostname"])
		}
		if hostname == "" {
			hostname = hostnameFromInstance(sample.Metric[instanceLabel])
		}
		if hostname == "" {
			continue
		}
		if len(allowedHosts) > 0 {
			if _, exists := allowedHosts[hostname]; !exists {
				continue
			}
		}
		current := values[hostname]
		if valueLabel != "" {
			text := strings.TrimSpace(sample.Metric[valueLabel])
			if text == "" {
				continue
			}
			current.Texts = appendUniqueSortedString(current.Texts, text)
		} else {
			number := normalizeMetricValue(unit, prometheusSampleValue(sample))
			current.Number = &number
		}
		values[hostname] = current
	}
	return values, nil
}

func appendUniqueSortedString(values []string, value string) []string {
	for _, current := range values {
		if current == value {
			return values
		}
	}
	values = append(values, value)
	sort.Strings(values)
	return values
}

func compareNodeHealthValues(baseline map[string]nodeHealthComparisonValue, candidate map[string]nodeHealthComparisonValue, sampleLimit int) (int, int, int, int, []nodeHealthComparisonSample) {
	keys := map[string]struct{}{}
	for key := range baseline {
		keys[key] = struct{}{}
	}
	for key := range candidate {
		keys[key] = struct{}{}
	}
	hostnames := make([]string, 0, len(keys))
	for key := range keys {
		hostnames = append(hostnames, key)
	}
	sort.Strings(hostnames)
	matched, mismatched, missingInCandidate, missingInBaseline := 0, 0, 0, 0
	samples := []nodeHealthComparisonSample{}
	for _, hostname := range hostnames {
		baselineValue, baselineExists := baseline[hostname]
		candidateValue, candidateExists := candidate[hostname]
		status := "exact"
		switch {
		case !baselineExists:
			missingInBaseline++
			status = "missing_in_baseline"
		case !candidateExists:
			missingInCandidate++
			status = "missing_in_candidate"
		case nodeHealthComparisonValueText(baselineValue) != nodeHealthComparisonValueText(candidateValue):
			mismatched++
			status = "mismatch"
		default:
			matched++
		}
		if status != "exact" && (sampleLimit <= 0 || len(samples) < sampleLimit) {
			samples = append(samples, nodeHealthComparisonSample{
				Hostname: hostname, Baseline: nodeHealthComparisonValueText(baselineValue), Candidate: nodeHealthComparisonValueText(candidateValue), Status: status,
			})
		}
	}
	return matched, mismatched, missingInCandidate, missingInBaseline, samples
}

func nodeHealthCandidateOnlySamples(values map[string]nodeHealthComparisonValue, limit int) []nodeHealthComparisonSample {
	hostnames := make([]string, 0, len(values))
	for hostname := range values {
		hostnames = append(hostnames, hostname)
	}
	sort.Strings(hostnames)
	if limit > 0 && len(hostnames) > limit {
		hostnames = hostnames[:limit]
	}
	result := make([]nodeHealthComparisonSample, 0, len(hostnames))
	for _, hostname := range hostnames {
		result = append(result, nodeHealthComparisonSample{Hostname: hostname, Candidate: nodeHealthComparisonValueText(values[hostname]), Status: "missing_in_baseline"})
	}
	return result
}

func nodeHealthComparisonValueText(value nodeHealthComparisonValue) string {
	if len(value.Texts) > 0 {
		return strings.Join(value.Texts, ", ")
	}
	if value.Number != nil {
		return strconv.FormatFloat(*value.Number, 'g', -1, 64)
	}
	return ""
}
