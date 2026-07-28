package api

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type JobNodeDetailResponse struct {
	ClusterID      uint                            `json:"cluster_id"`
	JobID          string                          `json:"job_id"`
	Source         string                          `json:"source"`
	CacheKey       string                          `json:"cache_key,omitempty"`
	CacheHit       bool                            `json:"cache_hit"`
	CachedAt       *time.Time                      `json:"cached_at,omitempty"`
	SourceVariable string                          `json:"source_variable"`
	SourceField    string                          `json:"source_field"`
	RequestedNodes []string                        `json:"requested_nodes"`
	MatchedNodes   []JobNodeResolveItem            `json:"matched_nodes"`
	UnmatchedNodes []string                        `json:"unmatched_nodes"`
	Columns        []JobMonitoringNodeDetailColumn `json:"columns"`
	Rows           []JobNodeDetailRow              `json:"rows"`
	Relation       JobMonitoringNodeRelationConfig `json:"relation"`
	Message        string                          `json:"message"`
}

type JobNodeDetailRow struct {
	Name      string                        `json:"name"`
	MatchedBy string                        `json:"matched_by"`
	Node      models.Node                   `json:"node"`
	Values    map[string]JobNodeDetailValue `json:"values"`
}

type JobNodeDetailValue struct {
	Value      *float64   `json:"value,omitempty"`
	Text       string     `json:"text,omitempty"`
	Status     string     `json:"status"`
	Message    string     `json:"message,omitempty"`
	ObservedAt *time.Time `json:"observed_at,omitempty"`
}

func GetJobNodeDetails(c *gin.Context) {
	monitoringContext, err := jobMonitoringContextFromRequest(c, true)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !monitoringContext.DataSourceFound {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster monitoring data source not found"})
		return
	}

	cluster := monitoringContext.Cluster
	dataSource := monitoringContext.DataSource
	config := parseJobMetricConfig(monitoringContext.DataSourceConfig, monitoringContext.TemplateConfig)
	relation := config.View.NodeRelation
	if relation.SourceField == "" && relation.SourceVariable == "" {
		relation = defaultJobMonitoringNodeRelationConfig()
	}

	jobID := strings.TrimSpace(c.Query("job_id"))
	if jobID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "job_id is required"})
		return
	}
	scope, ok := resolveJobAccessScope(c, "job_read_node_detail")
	if !ok {
		return
	}
	if !requireJobOwnershipForScope(c, scope, cluster.ID, jobID) {
		return
	}
	nodeNames := uniqueJobNodeStrings(splitNodeNames(c.Query("nodes")))
	if scope.SelfOnly {
		nodeNames = nil
	}
	if len(nodeNames) == 0 {
		nodeNames = uniqueJobNodeStrings(jobNodeNamesFromCurrent(cluster.ID, jobID, relation))
	}
	nodeNames = uniqueJobNodeStringsByRelation(nodeNames, relation)
	observedAt := parseJobNodeDetailObservedAt(c.Query("observed_at"))

	assetNodes, err := jobmonitoring.NewRepository(database.DB).FindClusterNodes(cluster.ID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load cluster nodes failed"})
		return
	}
	matched, unmatched := resolveJobNodeAssets(nodeNames, assetNodes, relation)
	rows := jobNodeDetailRows(matched)
	cacheKey := jobNodeDetailCacheKey(cluster.ID, jobID, nodeNames, observedAt, jobMonitoringConfigSignature(config))
	response := JobNodeDetailResponse{
		ClusterID:      cluster.ID,
		JobID:          jobID,
		Source:         "metric_template",
		CacheKey:       cacheKey,
		SourceVariable: defaultString(relation.SourceVariable, "job.nodes"),
		SourceField:    defaultString(relation.SourceField, "nodes"),
		RequestedNodes: nodeNames,
		MatchedNodes:   matched,
		UnmatchedNodes: unmatched,
		Columns:        config.View.NodeDetail.Columns,
		Rows:           rows,
		Relation:       relation,
	}
	if !config.View.NodeDetail.Enabled {
		response.Source = "disabled"
		response.Message = "job node detail is disabled"
		c.JSON(http.StatusOK, response)
		return
	}
	cacheTTL := jobNodeDetailCacheTTL(config)
	if config.View.NodeDetail.CacheEnabled && cacheTTL > 0 {
		var cached JobNodeDetailResponse
		if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "load job node detail cache failed"})
			return
		} else if ok {
			cached.CacheKey = cacheKey
			cached.CacheHit = true
			c.JSON(http.StatusOK, cached)
			return
		}
	}
	fillJobNodeDetailValues(c, dataSource, cluster, config, jobID, rows, observedAt)
	fillJobNodeDetailArchiveFallback(cluster.ID, jobID, rows, config.View.NodeRelation)
	applyJobNodeDetailDerivedFields(config, rows)
	response.Rows = rows
	cachedAt := time.Now()
	response.CachedAt = &cachedAt
	if config.View.NodeDetail.CacheEnabled && cacheTTL > 0 {
		_ = cache.SetJSON(c.Request.Context(), cacheKey, response, cacheTTL)
	}
	c.JSON(http.StatusOK, response)
}

func jobNodeDetailCacheKey(clusterID uint, jobID string, nodeNames []string, observedAt *time.Time, signature string) string {
	timePart := "latest"
	if observedAt != nil && !observedAt.IsZero() {
		timePart = observedAt.UTC().Format(time.RFC3339Nano)
	}
	parts := []string{
		fmt.Sprintf("cluster=%d", clusterID),
		"job=" + strings.ReplaceAll(jobID, ":", "_"),
		"nodes=" + strings.ReplaceAll(strings.Join(nodeNames, ","), ":", "_"),
		"observed_at=" + timePart,
		"signature=" + signature,
	}
	return "ops:jobs:node-detail:v1:" + monitoringRangeQueryHash(strings.Join(parts, "|"))
}

func parseJobNodeDetailObservedAt(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, raw); err == nil && !parsed.IsZero() {
			return &parsed
		}
	}
	return nil
}

func jobNodeDetailCacheTTL(config jobMetricConfig) time.Duration {
	seconds := config.View.NodeDetail.CacheTTLSeconds
	if seconds <= 0 {
		return config.CacheTTL
	}
	if seconds < 5 {
		seconds = 5
	}
	return time.Duration(seconds) * time.Second
}

func jobNodeDetailRows(items []JobNodeResolveItem) []JobNodeDetailRow {
	rows := make([]JobNodeDetailRow, 0, len(items))
	for _, item := range items {
		rows = append(rows, JobNodeDetailRow{
			Name:      item.Name,
			MatchedBy: item.MatchedBy,
			Node:      item.Node,
			Values:    map[string]JobNodeDetailValue{},
		})
	}
	return rows
}

func fillJobNodeDetailValues(c *gin.Context, dataSource models.DataSource, cluster models.Cluster, config jobMetricConfig, jobID string, rows []JobNodeDetailRow, observedAt *time.Time) {
	rowIndex := jobNodeDetailRowIndex(rows, config.View.NodeRelation)
	type queryResult struct {
		query    JobMonitoringNodeDetailQuery
		rendered string
		result   PrometheusQueryResponse
		err      error
	}
	results := make([]queryResult, len(config.View.NodeDetail.Queries))
	var wait sync.WaitGroup
	for index, query := range config.View.NodeDetail.Queries {
		if observedAt == nil && fillJobNodeDetailCachedValues(cluster.ID, query, rows, config.View.NodeRelation) && jobNodeDetailQueryCacheMode(query) == "prefer_cache" {
			results[index] = queryResult{query: query}
			continue
		}
		rendered := renderJobNodeDetailQuery(query.Query, cluster.Code, config, jobID, rows)
		results[index] = queryResult{query: query, rendered: rendered}
		if strings.TrimSpace(rendered) == "" {
			continue
		}
		wait.Add(1)
		go func(index int, rendered string) {
			defer wait.Done()
			result, err := queryPrometheusAt(c.Request.Context(), dataSource, rendered, observedAt)
			results[index].result = result
			results[index].err = err
		}(index, rendered)
	}
	wait.Wait()

	for _, item := range results {
		query := item.query
		if strings.TrimSpace(item.rendered) == "" && rowsHaveJobNodeDetailValue(rows, query.Key) && jobNodeDetailQueryCacheMode(query) == "prefer_cache" {
			continue
		}
		if strings.TrimSpace(item.rendered) == "" {
			continue
		}
		if item.err != nil {
			continue
		}
		for _, sample := range item.result.Data.Result {
			nodeName := jobNodeDetailSampleNodeName(sample.Metric, query, config)
			row, ok := findJobNodeDetailRow(nodeName, config.View.NodeRelation, rowIndex)
			if !ok {
				continue
			}
			value := JobNodeDetailValue{Status: "normal", ObservedAt: prometheusSampleTimestamp(sample)}
			if label := strings.TrimSpace(query.ValueLabel); label != "" {
				value.Text = strings.TrimSpace(sample.Metric[label])
				if existing, ok := rows[row].Values[query.Key]; ok && existing.Text != "" && value.Text != "" {
					value.Text = existing.Text + ", " + value.Text
				}
			} else {
				number := normalizeMetricValue(query.Unit, prometheusSampleValue(sample))
				value.Value = &number
			}
			rows[row].Values[query.Key] = value
		}
	}
}

func fillJobNodeDetailCachedValues(clusterID uint, query JobMonitoringNodeDetailQuery, rows []JobNodeDetailRow, relation JobMonitoringNodeRelationConfig) bool {
	variableKey := strings.TrimSpace(query.CacheVariableKey)
	if variableKey == "" || jobNodeDetailQueryCacheMode(query) == "disabled" {
		return false
	}

	var variable models.PlatformVariable
	if err := database.DB.Where("key = ? AND enabled = ?", variableKey, true).First(&variable).Error; err != nil {
		return false
	}

	nodeIDs := make([]uint, 0, len(rows))
	subjectKeys := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.Node.ID > 0 {
			nodeIDs = append(nodeIDs, row.Node.ID)
		}
		if row.Node.Hostname != "" {
			subjectKeys = append(subjectKeys, row.Node.Hostname)
		}
		if row.Name != "" {
			subjectKeys = append(subjectKeys, row.Name)
		}
	}
	subjectKeys = uniqueJobNodeStrings(subjectKeys)

	dbQuery := database.DB.
		Where("variable_id = ? AND cluster_id = ? AND subject_type = ?", variable.ID, clusterID, "node").
		Order("observed_at DESC, id DESC").
		Limit(len(rows) * 8)
	if query.CacheMaxAgeSeconds > 0 {
		dbQuery = dbQuery.Where("observed_at >= ?", time.Now().Add(-time.Duration(query.CacheMaxAgeSeconds)*time.Second))
	}
	if len(nodeIDs) > 0 && len(subjectKeys) > 0 {
		dbQuery = dbQuery.Where("(node_id IN ? OR subject_key IN ?)", nodeIDs, subjectKeys)
	} else if len(nodeIDs) > 0 {
		dbQuery = dbQuery.Where("node_id IN ?", nodeIDs)
	} else if len(subjectKeys) > 0 {
		dbQuery = dbQuery.Where("subject_key IN ?", subjectKeys)
	} else {
		return false
	}

	var samples []models.PlatformVariableSample
	if err := dbQuery.Find(&samples).Error; err != nil {
		return false
	}
	if len(samples) == 0 {
		return false
	}

	rowIndex := jobNodeDetailRowIndex(rows, relation)
	filled := false
	for _, sample := range samples {
		if platformVariableSampleLooksLikeMetricError(sample) {
			continue
		}
		row, ok := findJobNodeDetailSampleRow(sample, rows, relation, rowIndex)
		if !ok {
			continue
		}
		if _, exists := rows[row].Values[query.Key]; exists {
			continue
		}
		value := JobNodeDetailValue{
			Status:     defaultString(sample.Status, "normal"),
			Text:       sample.ValueString,
			ObservedAt: &sample.ObservedAt,
		}
		if sample.ValueNumber != nil {
			number := normalizeMetricValue(query.Unit, *sample.ValueNumber)
			value.Value = &number
		}
		if sample.ValueBool != nil {
			if *sample.ValueBool {
				value.Text = "true"
			} else {
				value.Text = "false"
			}
		}
		rows[row].Values[query.Key] = value
		filled = true
	}
	return filled && rowsHaveJobNodeDetailValue(rows, query.Key)
}

func platformVariableSampleLooksLikeMetricError(sample models.PlatformVariableSample) bool {
	if strings.EqualFold(strings.TrimSpace(sample.Status), "error") {
		return true
	}
	message := strings.TrimSpace(fmt.Sprint(sample.Labels["message"]))
	if message == "" {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(sample.ValueString), "error") {
		return true
	}
	return safeMetricErrorMessage(message) == "数据源连接失败"
}

func findJobNodeDetailSampleRow(sample models.PlatformVariableSample, rows []JobNodeDetailRow, relation JobMonitoringNodeRelationConfig, index map[string]int) (int, bool) {
	if sample.NodeID != nil {
		for rowIndex, row := range rows {
			if row.Node.ID == *sample.NodeID {
				return rowIndex, true
			}
		}
	}
	if strings.TrimSpace(sample.SubjectKey) != "" {
		return findJobNodeDetailRow(sample.SubjectKey, relation, index)
	}
	return 0, false
}

func rowsHaveJobNodeDetailValue(rows []JobNodeDetailRow, key string) bool {
	if len(rows) == 0 {
		return false
	}
	for _, row := range rows {
		if _, ok := row.Values[key]; !ok {
			return false
		}
	}
	return true
}

func fillJobNodeDetailArchiveFallback(clusterID uint, jobID string, rows []JobNodeDetailRow, relation JobMonitoringNodeRelationConfig) {
	if clusterID == 0 || strings.TrimSpace(jobID) == "" || len(rows) == 0 {
		return
	}
	var samples []models.JobNodeHistorySample
	limit := len(rows) * 20
	if limit < 20 {
		limit = 20
	}
	if err := database.DB.
		Where("cluster_id = ? AND job_id = ?", clusterID, jobID).
		Order("observed_at DESC, id DESC").
		Limit(limit).
		Find(&samples).Error; err != nil || len(samples) == 0 {
		return
	}

	rowIndex := jobNodeDetailRowIndex(rows, relation)
	seen := map[int]bool{}
	for _, sample := range samples {
		row, ok := findJobNodeDetailRow(sample.Node, relation, rowIndex)
		if !ok || seen[row] {
			continue
		}
		observedAt := sample.ObservedAt
		fillJobNodeDetailNumberFallback(rows[row].Values, "job_node_cpu_cores", sample.CPU, &observedAt)
		fillJobNodeDetailNumberPtrFallback(rows[row].Values, "job_node_cpus_allocated", sample.AllocatedCPU, &observedAt)
		fillJobNodeDetailNumberPtrFallback(rows[row].Values, "job_node_memory_allocated", sample.AllocatedMemory, &observedAt)
		if strings.TrimSpace(sample.GRES) != "" && jobNodeDetailValueNeedsFallback(rows[row].Values["job_node_gres"]) {
			rows[row].Values["job_node_gres"] = JobNodeDetailValue{Text: sample.GRES, Status: "normal", ObservedAt: &observedAt}
		}
		seen[row] = true
	}
}

func fillJobNodeDetailNumberPtrFallback(values map[string]JobNodeDetailValue, key string, value *float64, observedAt *time.Time) {
	if value == nil {
		return
	}
	fillJobNodeDetailNumberFallback(values, key, *value, observedAt)
}

func fillJobNodeDetailNumberFallback(values map[string]JobNodeDetailValue, key string, value float64, observedAt *time.Time) {
	if !jobNodeDetailValueNeedsFallback(values[key]) {
		return
	}
	number := value
	values[key] = JobNodeDetailValue{Value: &number, Status: "normal", ObservedAt: observedAt}
}

func jobNodeDetailValueNeedsFallback(value JobNodeDetailValue) bool {
	if value.Value != nil || strings.TrimSpace(value.Text) != "" {
		return false
	}
	return true
}

func jobNodeDetailQueryCacheMode(query JobMonitoringNodeDetailQuery) string {
	mode := strings.TrimSpace(query.CacheMode)
	if mode == "" && strings.TrimSpace(query.CacheVariableKey) != "" {
		return "prefer_cache"
	}
	if mode == "" {
		return "disabled"
	}
	return mode
}

func renderJobNodeDetailQuery(query string, clusterCode string, config jobMetricConfig, jobID string, rows []JobNodeDetailRow) string {
	variables := map[string]string{
		"cluster":               clusterCode,
		"rate_window":           config.RateWindow,
		"job_id":                escapePrometheusLabelValue(jobID),
		"job_id_label":          resolveJobAggregationLabel("$job_id_label", config),
		"node_label":            resolveJobAggregationLabel("$node_label", config),
		"instance_label":        resolveJobAggregationLabel("$instance_label", config),
		"unified_selector":      unifiedExporterJobMetricSelector(clusterCode, ""),
		"unified_node_selector": unifiedExporterNodeJobMetricSelector(clusterCode, "", ""),
		"node_regex":            jobNodeDetailRegex(rows),
		"single_node":           escapePrometheusLabelValue(jobNodeDetailSingleNode(rows)),
	}
	variables["job_id_matcher"] = variables["job_id_label"] + `="` + escapePrometheusLabelValue(jobID) + `"`
	return renderMetricQueryWithVariables(query, variables)
}

func jobNodeDetailSingleNode(rows []JobNodeDetailRow) string {
	if len(rows) != 1 {
		return ""
	}
	if strings.TrimSpace(rows[0].Node.Hostname) != "" {
		return strings.TrimSpace(rows[0].Node.Hostname)
	}
	return strings.TrimSpace(rows[0].Name)
}

func jobNodeDetailRegex(rows []JobNodeDetailRow) string {
	items := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.Node.Hostname != "" {
			items = append(items, escapePrometheusRegexValue(row.Node.Hostname))
		}
	}
	if len(items) == 0 {
		return ".*"
	}
	return strings.Join(items, "|")
}

func jobNodeDetailRowIndex(rows []JobNodeDetailRow, relation JobMonitoringNodeRelationConfig) map[string]int {
	index := map[string]int{}
	for rowIndex, row := range rows {
		for _, candidate := range normalizeJobNodeCandidates(row.Node.Hostname, relation.Normalizers) {
			index[candidate] = rowIndex
		}
		for _, candidate := range normalizeJobNodeCandidates(row.Name, relation.Normalizers) {
			index[candidate] = rowIndex
		}
	}
	return index
}

func jobNodeDetailSampleNodeName(labels map[string]string, query JobMonitoringNodeDetailQuery, config jobMetricConfig) string {
	nodeLabel := defaultString(query.NodeLabel, config.View.NodeDetail.NodeLabel)
	if nodeLabel == "" {
		nodeLabel = "node"
	}
	if value := strings.TrimSpace(labels[nodeLabel]); value != "" {
		return value
	}
	instanceLabel := defaultString(query.InstanceLabel, config.View.NodeDetail.InstanceLabel)
	if instanceLabel == "" {
		instanceLabel = "instance"
	}
	return hostnameFromInstance(labels[instanceLabel])
}

func findJobNodeDetailRow(nodeName string, relation JobMonitoringNodeRelationConfig, index map[string]int) (int, bool) {
	for _, candidate := range normalizeJobNodeCandidates(nodeName, relation.Normalizers) {
		if row, ok := index[candidate]; ok {
			return row, true
		}
	}
	return 0, false
}

func fillJobNodeDetailError(rows []JobNodeDetailRow, key string, message string) {
	message = safeMetricErrorMessage(message)
	for index := range rows {
		rows[index].Values[key] = JobNodeDetailValue{Status: "error", Message: message}
	}
}

func applyJobNodeDetailDerivedFields(config jobMetricConfig, rows []JobNodeDetailRow) {
	for rowIndex := range rows {
		values := map[string]float64{"node_count": float64(len(rows))}
		for key, item := range rows[rowIndex].Values {
			if item.Value != nil {
				values[key] = *item.Value
			}
		}
		for _, field := range config.View.NodeDetail.DerivedFields {
			if strings.TrimSpace(field.Expression) == "" {
				continue
			}
			value, err := evalNumericExpression(field.Expression, values)
			if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
				continue
			}
			rows[rowIndex].Values[field.Key] = JobNodeDetailValue{Value: &value, Status: "normal"}
			values[field.Key] = value
		}
	}
}
