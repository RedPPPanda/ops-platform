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

type nodeHealthLegacySourceStatus struct {
	ClusterID        uint       `json:"cluster_id"`
	ClusterCode      string     `json:"cluster_code"`
	RenderedQuery    string     `json:"rendered_query"`
	Status           string     `json:"status"`
	SampleCount      int        `json:"sample_count"`
	MatchedNodes     int        `json:"matched_nodes"`
	UnmatchedSeries  int        `json:"unmatched_series"`
	LatestObservedAt *time.Time `json:"latest_observed_at,omitempty"`
	Error            string     `json:"error,omitempty"`
}

type nodeHealthLegacyStoredStatus struct {
	LatestIdentities int64      `json:"latest_identities"`
	HistorySamples   int64      `json:"history_samples"`
	LatestObservedAt *time.Time `json:"latest_observed_at,omitempty"`
	Provenance       string     `json:"provenance"`
}

type nodeHealthLegacyVariableAudit struct {
	VariableID         uint                           `json:"variable_id"`
	VariableKey        string                         `json:"variable_key"`
	VariableName       string                         `json:"variable_name"`
	Enabled            bool                           `json:"enabled"`
	FieldKey           string                         `json:"field_key"`
	Query              string                         `json:"query"`
	References         []PlatformVariableReference    `json:"references"`
	ReferenceCount     int                            `json:"reference_count"`
	ReferenceScanError string                         `json:"reference_scan_error,omitempty"`
	Sources            []nodeHealthLegacySourceStatus `json:"sources"`
	Stored             nodeHealthLegacyStoredStatus   `json:"stored"`
	Classification     string                         `json:"classification"`
}

type nodeHealthLegacyAuditResponse struct {
	Mode                       string                          `json:"mode"`
	RuntimeEffect              string                          `json:"runtime_effect"`
	EvaluationTime             time.Time                       `json:"evaluation_time"`
	Items                      []nodeHealthLegacyVariableAudit `json:"items"`
	Total                      int                             `json:"total"`
	ReferencedKeep             int                             `json:"referenced_keep"`
	UnreferencedSourceHasData  int                             `json:"unreferenced_source_has_data"`
	RetirementCandidatesNoData int                             `json:"retirement_candidates_no_data"`
	AuditErrors                int                             `json:"audit_errors"`
}

type nodeHealthLegacyStoredRow struct {
	VariableID uint
	Count      int64
	LatestAt   *time.Time
}

// AuditLegacyNodeHealthVariables independently queries each unused legacy
// variable. Stored samples are reported but never used as source evidence,
// because node-health bulk sampling is a shared table projection.
func AuditLegacyNodeHealthVariables(c *gin.Context) {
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

	var variables []models.PlatformVariable
	if err := database.DB.Where("definition_source = ?", platformVariableDefinitionSource).Order("priority, id").Find(&variables).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform variables failed"})
		return
	}
	legacyVariables := legacyNodeHealthVariables(variables)
	var clusters []models.Cluster
	if err := database.DB.Order("code").Find(&clusters).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load clusters failed"})
		return
	}
	latestStats, historyStats := nodeHealthLegacyStoredStats(legacyVariables)

	response := nodeHealthLegacyAuditResponse{
		Mode: "legacy_source_audit", RuntimeEffect: "read_only", EvaluationTime: evaluationTime,
		Items: []nodeHealthLegacyVariableAudit{}, Total: len(legacyVariables),
	}
	for _, variable := range legacyVariables {
		references, referenceErr := platformVariableReferences(variable)
		if references == nil {
			references = []PlatformVariableReference{}
		}
		item := nodeHealthLegacyVariableAudit{
			VariableID: variable.ID, VariableKey: variable.Key, VariableName: variable.Name, Enabled: variable.Enabled,
			FieldKey: configString(variable.Config, "field", ""), Query: configString(variable.Config, "query", ""),
			References: references, ReferenceCount: len(references), Sources: []nodeHealthLegacySourceStatus{},
			Stored: mergeNodeHealthLegacyStoredStatus(latestStats[variable.ID], historyStats[variable.ID]),
		}
		for _, cluster := range clusters {
			item.Sources = append(item.Sources, auditLegacyNodeHealthSource(c.Request.Context(), variable, cluster, evaluationTime))
		}
		if referenceErr != nil {
			item.ReferenceScanError = referenceErr.Error()
			item.Classification = "audit_error"
		} else {
			item.Classification = classifyLegacyNodeHealthVariable(item.ReferenceCount, item.Sources)
		}
		switch item.Classification {
		case "referenced_keep":
			response.ReferencedKeep++
		case "unreferenced_source_has_data":
			response.UnreferencedSourceHasData++
		case "retirement_candidate_no_source_data":
			response.RetirementCandidatesNoData++
		default:
			response.AuditErrors++
		}
		response.Items = append(response.Items, item)
	}
	c.JSON(http.StatusOK, response)
}

func legacyNodeHealthVariables(variables []models.PlatformVariable) []models.PlatformVariable {
	result := []models.PlatformVariable{}
	for _, variable := range variables {
		if configString(variable.Config, "runtime_type", "") != "node_health" || !strings.HasPrefix(variable.Key, "node.") {
			continue
		}
		if configString(variable.Config, "migration_group", "") == nodeHealthSchedulerMigrationGroup {
			continue
		}
		result = append(result, variable)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Key < result[j].Key })
	return result
}

func auditLegacyNodeHealthSource(ctx context.Context, variable models.PlatformVariable, cluster models.Cluster, evaluationTime time.Time) nodeHealthLegacySourceStatus {
	item := nodeHealthLegacySourceStatus{ClusterID: cluster.ID, ClusterCode: cluster.Code, Status: "error"}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil {
		item.Error = err.Error()
		return item
	}
	if !ok {
		item.Error = "cluster monitoring data source not found"
		return item
	}
	item.RenderedQuery = renderMetricQueryForCluster(configString(variable.Config, "query", ""), cluster, "", "")
	if item.RenderedQuery == "" {
		item.Error = "variable query is empty"
		return item
	}
	result, err := queryPrometheusAt(ctx, dataSource, item.RenderedQuery, &evaluationTime)
	if err != nil {
		item.Error = err.Error()
		return item
	}
	item.SampleCount = len(result.Data.Result)
	allowedHosts := map[string]struct{}{}
	var nodes []models.Node
	if err := database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error; err == nil {
		for _, node := range nodes {
			allowedHosts[node.Hostname] = struct{}{}
		}
	}
	instanceLabel := metricLabelName(config, "instance", "instance")
	nodeLabel := metricLabelName(config, "node", "node")
	matched := map[string]struct{}{}
	for _, sample := range result.Data.Result {
		hostname := strings.TrimSpace(sample.Metric[nodeLabel])
		if hostname == "" {
			hostname = strings.TrimSpace(sample.Metric["hostname"])
		}
		if hostname == "" {
			hostname = hostnameFromInstance(sample.Metric[instanceLabel])
		}
		if _, exists := allowedHosts[hostname]; exists {
			matched[hostname] = struct{}{}
		} else {
			item.UnmatchedSeries++
		}
		observedAt := prometheusSampleTimestamp(sample)
		if observedAt != nil && (item.LatestObservedAt == nil || observedAt.After(*item.LatestObservedAt)) {
			item.LatestObservedAt = observedAt
		}
	}
	item.MatchedNodes = len(matched)
	if item.SampleCount == 0 {
		item.Status = "no_data"
	} else {
		item.Status = "data"
	}
	return item
}

func classifyLegacyNodeHealthVariable(referenceCount int, sources []nodeHealthLegacySourceStatus) string {
	if referenceCount > 0 {
		return "referenced_keep"
	}
	for _, source := range sources {
		if source.Status == "error" {
			return "audit_error"
		}
	}
	for _, source := range sources {
		if source.SampleCount > 0 {
			return "unreferenced_source_has_data"
		}
	}
	return "retirement_candidate_no_source_data"
}

func nodeHealthLegacyStoredStats(variables []models.PlatformVariable) (map[uint]nodeHealthLegacyStoredRow, map[uint]nodeHealthLegacyStoredRow) {
	ids := make([]uint, 0, len(variables))
	for _, variable := range variables {
		ids = append(ids, variable.ID)
	}
	return queryNodeHealthLegacyStoredRows(&models.PlatformVariableLatestSample{}, ids), queryNodeHealthLegacyStoredRows(&models.PlatformVariableSample{}, ids)
}

func queryNodeHealthLegacyStoredRows(model any, ids []uint) map[uint]nodeHealthLegacyStoredRow {
	result := map[uint]nodeHealthLegacyStoredRow{}
	if len(ids) == 0 {
		return result
	}
	var rows []nodeHealthLegacyStoredRow
	if err := database.DB.Model(model).Select("variable_id, COUNT(*) AS count, MAX(observed_at) AS latest_at").Where("variable_id IN ?", ids).Group("variable_id").Scan(&rows).Error; err != nil {
		return result
	}
	for _, row := range rows {
		result[row.VariableID] = row
	}
	return result
}

func mergeNodeHealthLegacyStoredStatus(latest nodeHealthLegacyStoredRow, history nodeHealthLegacyStoredRow) nodeHealthLegacyStoredStatus {
	observedAt := latest.LatestAt
	if observedAt == nil {
		observedAt = history.LatestAt
	}
	return nodeHealthLegacyStoredStatus{
		LatestIdentities: latest.Count, HistorySamples: history.Count, LatestObservedAt: observedAt,
		Provenance: "shared_node_table_projection_not_source_evidence",
	}
}
