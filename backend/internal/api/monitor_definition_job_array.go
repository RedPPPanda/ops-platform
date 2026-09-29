package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

// RunMonitorDefinitionCurrentJobDualRead is the scheduler-facing, in-process
// entry point.  It deliberately reuses the same read-only comparison path as
// the API, without issuing an HTTP request or requiring a user credential.
func RunMonitorDefinitionCurrentJobDualRead(ctx context.Context, definitionID uint, actor string) (gin.H, error) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/internal/monitor-definitions/dual-read", nil).WithContext(ctx)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(definitionID)}}
	CompareMonitorDefinitionCurrentJobs(c)
	result := gin.H{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		return nil, fmt.Errorf("decode dual-read result: %w", err)
	}
	if recorder.Code < http.StatusOK || recorder.Code >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("dual-read failed: %v", result["error"])
	}
	status := monitorDefinitionDualReadGateStatus(result)
	result["gate_status"] = status
	_ = database.DB.Create(&models.MonitorPublishRun{MonitorDefinitionID: definitionID, Action: "dual_read", Status: status, Diagnostics: models.JSONB(result), Actor: actor}).Error
	return result, nil
}

func monitorDefinitionDualReadGateStatus(result gin.H) string {
	for _, key := range []string{"mismatched", "missing_in_definition", "ambiguous_platform_job_ids", "raw_job_ids_with_conflicts", "raw_samples_unknown_cluster"} {
		if monitorDefinitionDiagnosticCount(result[key]) > 0 {
			return "failed"
		}
	}
	if monitorDefinitionDiagnosticCount(result["missing_in_platform"]) > 0 {
		return "degraded"
	}
	return "success"
}

func monitorDefinitionDiagnosticCount(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case float32:
		return int(typed)
	case int:
		return typed
	case int64:
		return int(typed)
	case uint:
		return int(typed)
	case uint64:
		return int(typed)
	case json.Number:
		parsed, _ := typed.Int64()
		return int(parsed)
	case string:
		parsed, _ := strconv.Atoi(strings.TrimSpace(typed))
		return parsed
	default:
		return 0
	}
}

// CompareMonitorDefinitionCurrentJobs performs a read-only comparison between
// a definition's mapped job fields and the current job projection. It never
// updates job_currents or changes the active monitoring pipeline.
func CompareMonitorDefinitionCurrentJobs(c *gin.Context) {
	definition, mappings, ok := loadMonitorDefinitionForAction(c)
	if !ok {
		return
	}

	requiredFields := []string{"job.id"}
	mappingByField := map[string]models.MonitorFieldMapping{}
	for _, mapping := range mappings {
		mappingByField[mapping.FieldKey] = mapping
	}
	missingMappings := make([]string, 0)
	for _, field := range requiredFields {
		if _, exists := mappingByField[field]; !exists {
			missingMappings = append(missingMappings, field)
		}
	}
	if len(missingMappings) > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "current-job comparison requires mappings for " + strings.Join(missingMappings, ", ")})
		return
	}
	comparedFields, unsupportedFields := monitorDefinitionComparableMappedFields(mappings)
	if len(comparedFields) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "definition has no fields that can be compared with current jobs"})
		return
	}

	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var source models.DataSource
	if err := database.DB.First(&source, definition.DataSourceID).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "data source not found"})
		return
	}
	if source.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "data source must be prometheus"})
		return
	}
	query, err := monitorDefinitionQuery(definition)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	baseline := strings.TrimSpace(c.Query("baseline"))
	var evaluationTime *time.Time
	if baseline == "legacy_query" {
		if !monitorDefinitionRuntimeFieldsOnly(comparedFields) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "legacy_query baseline only supports runtime numeric fields"})
			return
		}
		// Stay behind the newest scrape boundary. Prometheus can still ingest a
		// late sample for an evaluation timestamp near "now" between the
		// definition request and the legacy pipeline requests, which would make
		// an otherwise exact dual read appear inconsistent.
		at := time.Now().UTC().Add(-30 * time.Second)
		if raw := strings.TrimSpace(c.Query("evaluation_time")); raw != "" {
			parsed, parseErr := time.Parse(time.RFC3339Nano, raw)
			if parseErr != nil {
				c.JSON(http.StatusBadRequest, gin.H{"error": "evaluation_time must be RFC3339"})
				return
			}
			at = parsed.UTC()
		}
		evaluationTime = &at
	} else if baseline != "" && baseline != "platform_archive" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "baseline must be platform_archive or legacy_query"})
		return
	} else {
		at, snapshotErr := monitorDefinitionLastCompletedJobArchiveStart()
		if snapshotErr != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": fmt.Sprintf("load completed job archive snapshot failed: %v", snapshotErr)})
			return
		}
		evaluationTime = &at
	}
	result, err := queryPrometheusAt(c.Request.Context(), source, query, evaluationTime)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("comparison query failed: %v", err)})
		return
	}
	identityAliases := map[string]string{}
	if definition.IdentityStrategy == "array_display_id" {
		identityAliases, err = loadMonitorDefinitionIdentityAliases(c.Request.Context(), definition)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("comparison identity reference failed: %v", err)})
			return
		}
	}

	clusterMapping, hasClusterMapping := mappingByField["cluster.code"]
	clusterIDsByCode := map[string]uint{}
	clusterCodesByID := map[uint]string{}
	if hasClusterMapping {
		var clusters []models.Cluster
		if err := database.DB.Find(&clusters).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform clusters failed"})
			return
		}
		for _, cluster := range clusters {
			clusterIDsByCode[strings.TrimSpace(cluster.Code)] = cluster.ID
			clusterCodesByID[cluster.ID] = strings.TrimSpace(cluster.Code)
		}
	}

	rawByJobID := map[string][]monitorDefinitionJobSample{}
	missingJobID := 0
	rejectedRawSamples := 0
	ignoredArraySummaries := 0
	ignoredRawFields := 0
	for _, sample := range result.Data.Result {
		mappedResult := mapMonitorDefinitionSampleWithRules(sample, mappings)
		ignoredRawFields += mappedResult.IgnoredFields
		if mappedResult.Rejected {
			rejectedRawSamples++
			continue
		}
		mapped := mappedResult.Text
		if definition.IdentityStrategy == "array_source_id" {
			normalizeMonitorDefinitionArraySource(mapped)
		} else if definition.IdentityStrategy == "array_display_id" {
			rawJobID := strings.TrimSpace(mapped["job.id"])
			clusterCode := strings.TrimSpace(mapped["cluster.code"])
			if stableJobID, exists := identityAliases[monitorDefinitionIdentityKey(clusterCode, rawJobID)]; exists {
				mapped["job.id"] = stableJobID
			} else if monitorDefinitionAggregateArrayJobID(rawJobID) {
				ignoredArraySummaries++
				continue
			} else if strings.Contains(rawJobID, "_") {
				rejectedRawSamples++
				continue
			}
		}
		jobID := mapped["job.id"]
		if jobID == "" {
			missingJobID++
			continue
		}
		jobID = monitorDefinitionComparisonJobID(mapped)
		groupKey := jobID
		if hasClusterMapping {
			groupKey = strings.TrimSpace(mapped["cluster.code"]) + "\x00" + jobID
		}
		rawByJobID[groupKey] = append(rawByJobID[groupKey], monitorDefinitionJobSample{JobID: jobID, ClusterCode: mapped["cluster.code"], Fields: mapped, Labels: sample.Metric})
	}

	// The legacy current table is keyed by cluster + job ID.  Query all active
	// rows in the bounded diagnostic window, then compare only unambiguous IDs.
	// This deliberately exposes cross-cluster ambiguity rather than guessing a
	// cluster label convention for a new exporter.
	var currents []models.JobCurrent
	if baseline == "legacy_query" {
		currents, err = monitorDefinitionLegacyRuntimeCurrents(c.Request.Context(), *evaluationTime)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("load time-aligned legacy jobs failed: %v", err)})
			return
		}
	} else if err := database.DB.
		Where("(first_observed_at IS NULL OR first_observed_at <= ?)", *evaluationTime).
		Where("COALESCE(last_seen_at, last_observed_at, updated_at, created_at) >= ?", *evaluationTime).
		Order("updated_at DESC").Limit(20000).Find(&currents).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load platform current jobs failed"})
		return
	}
	currentByJobID := map[string][]monitorDefinitionCurrentJobMatch{}
	currentByClusterAndJobID := map[string][]monitorDefinitionCurrentJobMatch{}
	for _, current := range currents {
		appendMonitorDefinitionCurrentJobMatch(currentByJobID, strings.TrimSpace(current.JobID), current, "platform_job_id")
		appendMonitorDefinitionCurrentJobMatch(currentByClusterAndJobID, monitorDefinitionClusterJobKey(current.ClusterID, current.JobID), current, "platform_job_id")
		// Array aliases can present a display ID such as 211068_2 while the
		// exporter emits the scheduler's internal child ID.  Both values are
		// already retained by the legacy archive path, so dual read uses them
		// explicitly instead of treating an alias as a false negative.
		for _, key := range []string{"job.internal_id", "internal_job_id"} {
			appendMonitorDefinitionCurrentJobMatch(currentByJobID, jobArrayCurrentValue(current, key), current, key)
			appendMonitorDefinitionCurrentJobMatch(currentByClusterAndJobID, monitorDefinitionClusterJobKey(current.ClusterID, jobArrayCurrentValue(current, key)), current, key)
		}
	}

	matched, mismatched, missingInPlatform, ambiguous := 0, 0, 0, 0
	duplicateRaw, conflictingRaw := 0, 0
	unknownCluster := 0
	samples := make([]gin.H, 0, 50)
	fieldStats := map[string]*monitorDefinitionFieldStats{}
	comparesNodeMembership := false
	for _, field := range comparedFields {
		fieldStats[field] = &monitorDefinitionFieldStats{}
		if field == "job.nodes" {
			comparesNodeMembership = true
		}
	}
	matchedCurrentIDs := map[uint]struct{}{}
	comparedCurrentIDs := map[uint]struct{}{}
	for _, rawSamples := range rawByJobID {
		jobID := rawSamples[0].JobID
		if len(rawSamples) > 1 {
			duplicateRaw++
			if monitorDefinitionRawSamplesConflict(rawSamples, comparedFields) {
				conflictingRaw++
				appendJobArrayDiagnosticSample(&samples, gin.H{"status": "conflicting_raw_samples", "job_id": jobID, "raw_samples": rawSamples})
				continue
			}
		}
		rows := currentByJobID[jobID]
		if hasClusterMapping {
			clusterCode := strings.TrimSpace(rawSamples[0].ClusterCode)
			clusterID, exists := clusterIDsByCode[clusterCode]
			if !exists {
				unknownCluster++
				appendJobArrayDiagnosticSample(&samples, gin.H{"status": "unknown_platform_cluster", "job_id": jobID, "cluster_code": clusterCode, "raw": rawSamples[0]})
				continue
			}
			if displayID := monitorDefinitionArrayTaskDisplayID(rawSamples[0].Fields); displayID != "" {
				rows = currentByClusterAndJobID[monitorDefinitionClusterJobKey(clusterID, displayID)]
			}
			if len(rows) == 0 {
				rows = currentByClusterAndJobID[monitorDefinitionClusterJobKey(clusterID, jobID)]
			}
		} else if displayID := monitorDefinitionArrayTaskDisplayID(rawSamples[0].Fields); displayID != "" {
			if displayRows := currentByJobID[displayID]; len(displayRows) > 0 {
				rows = displayRows
			}
		}
		if len(rows) == 0 {
			missingInPlatform++
			appendJobArrayDiagnosticSample(&samples, gin.H{"status": "missing_in_platform", "job_id": jobID, "raw": rawSamples[0]})
			continue
		}
		if len(rows) > 1 {
			ambiguous++
			appendJobArrayDiagnosticSample(&samples, gin.H{"status": "ambiguous_platform_job_id", "job_id": jobID, "raw": rawSamples[0], "platform_cluster_ids": jobArrayClusterIDs(rows)})
			continue
		}
		current := rows[0]
		matchedCurrentIDs[current.ID] = struct{}{}
		// Runtime projection lookup deliberately reads both the platform display
		// ID and the scheduler's internal ID. Array-task exporters may split
		// complementary collection fields across those two identities, so dual
		// read must compare their union once against the same current job.
		if _, exists := comparedCurrentIDs[current.ID]; exists {
			continue
		}
		comparedCurrentIDs[current.ID] = struct{}{}
		comparisonSamples := monitorDefinitionRawSamplesForCurrent(rawByJobID, rawSamples, current.JobCurrent, hasClusterMapping)
		raw := comparisonSamples[0]
		differences := gin.H{}
		platformFields := gin.H{}
		for _, field := range comparedFields {
			rawValue := monitorDefinitionRawComparableValue(comparisonSamples, field)
			platformValue := monitorDefinitionNormalizeComparableValue(field, monitorDefinitionCurrentComparableValue(current.JobCurrent, field))
			platformFields[field] = platformValue
			monitorDefinitionUpdateFieldStats(fieldStats, field, rawValue, platformValue)
			if rawValue != platformValue {
				differences[field] = gin.H{"raw": rawValue, "platform": platformValue}
			}
		}
		if len(differences) == 0 {
			matched++
			continue
		}
		mismatched++
		appendJobArrayDiagnosticSample(&samples, gin.H{"status": "field_mismatch", "job_id": jobID, "raw": raw, "platform": gin.H{"cluster_id": current.ClusterID, "job_id": current.JobID, "matched_by": current.MatchedBy, "fields": platformFields}, "differences": differences})
	}
	platformJobsWithComparedNodes, missingInRawDefinition, missingInDefinition := 0, 0, 0
	legacyStickyNodeValues := 0
	legacyNodeWriterCount := -1
	legacyNodeWriterError := ""
	if comparesNodeMembership {
		legacyNodeWriterCount, err = monitorDefinitionActiveLegacyNodeWriterCount()
		if err != nil {
			legacyNodeWriterError = err.Error()
			legacyNodeWriterCount = -1
		}
		materializedNodeKeys := map[string]struct{}{}
		if hasClusterMapping {
			var materialized []models.MonitorDefinitionCurrent
			if err := database.DB.Where("monitor_definition_id = ? AND expires_at > ?", definition.ID, time.Now()).Find(&materialized).Error; err != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "load materialized definition nodes failed"})
				return
			}
			for _, row := range materialized {
				if strings.TrimSpace(valueToString(row.Fields["job.node"])) == "" {
					continue
				}
				clusterCode := strings.TrimSpace(valueToString(row.Fields["cluster.code"]))
				for _, jobID := range monitorDefinitionProjectionJobIDs(row.Fields) {
					materializedNodeKeys[monitorDefinitionIdentityKey(clusterCode, jobID)] = struct{}{}
				}
			}
		}
		for _, current := range currents {
			platformNodes := monitorDefinitionCurrentComparableValue(current, "job.nodes")
			if platformNodes == "" {
				continue
			}
			platformJobsWithComparedNodes++
			if _, exists := matchedCurrentIDs[current.ID]; !exists {
				missingInRawDefinition++
				appendJobArrayDiagnosticSample(&samples, gin.H{"status": "missing_in_raw_definition", "job_id": current.JobID, "platform": gin.H{"cluster_id": current.ClusterID, "job_id": current.JobID, "fields": gin.H{"job.nodes": platformNodes}}})
			}
			if !hasClusterMapping {
				continue
			}
			covered := false
			for _, jobID := range []string{current.JobID, jobArrayCurrentValue(current, "job.internal_id", "internal_job_id")} {
				if _, exists := materializedNodeKeys[monitorDefinitionIdentityKey(clusterCodesByID[current.ClusterID], jobID)]; exists {
					covered = true
					break
				}
			}
			if !covered {
				reverseGapStatus := monitorDefinitionNodeReverseGapStatus(
					matchedCurrentIDsContains(matchedCurrentIDs, current.ID),
					legacyNodeWriterCount,
				)
				if reverseGapStatus == "legacy_sticky_node_value" {
					legacyStickyNodeValues++
					appendJobArrayDiagnosticSample(&samples, gin.H{"status": reverseGapStatus, "job_id": current.JobID, "platform": gin.H{"cluster_id": current.ClusterID, "job_id": current.JobID, "fields": gin.H{"job.nodes": platformNodes}, "last_observed_at": current.LastObservedAt, "last_seen_at": current.LastSeenAt}})
					continue
				}
				missingInDefinition++
				appendJobArrayDiagnosticSample(&samples, gin.H{"status": "missing_in_definition", "job_id": current.JobID, "platform": gin.H{"cluster_id": current.ClusterID, "job_id": current.JobID, "fields": gin.H{"job.nodes": platformNodes}}})
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"mode":                              "read_only_dual_read",
		"baseline":                          monitorDefinitionComparisonBaseline(baseline),
		"evaluation_time":                   evaluationTime,
		"runtime_effect":                    "read_only",
		"query":                             query,
		"mapping":                           jobArrayMappingSummary(mappingByField, append([]string{"job.id"}, comparedFields...)),
		"compared_fields":                   comparedFields,
		"unsupported_mapped_fields":         unsupportedFields,
		"field_stats":                       fieldStats,
		"raw_sample_count":                  len(result.Data.Result),
		"raw_jobs_with_id":                  len(rawByJobID),
		"raw_samples_missing_job_id":        missingJobID,
		"raw_samples_rejected":              rejectedRawSamples,
		"ignored_array_summaries":           ignoredArraySummaries,
		"raw_fields_ignored":                ignoredRawFields,
		"raw_job_ids_with_duplicates":       duplicateRaw,
		"raw_job_ids_with_conflicts":        conflictingRaw,
		"raw_samples_unknown_cluster":       unknownCluster,
		"platform_active_jobs_scanned":      len(currents),
		"platform_jobs_with_compared_nodes": platformJobsWithComparedNodes,
		"matched":                           matched,
		"mismatched":                        mismatched,
		"missing_in_platform":               missingInPlatform,
		"missing_in_raw_definition":         missingInRawDefinition,
		"missing_in_definition":             missingInDefinition,
		"legacy_sticky_node_values":         legacyStickyNodeValues,
		"node_reverse_gaps_total":           missingInDefinition + legacyStickyNodeValues,
		"active_legacy_node_writers":        legacyNodeWriterCount,
		"legacy_node_writer_error":          legacyNodeWriterError,
		"ambiguous_platform_job_ids":        ambiguous,
		"samples":                           samples,
		"notes": []string{
			"只读比对：不会写入作业表、历史表或告警记录。比对字段由当前定义的映射自动确定。",
			jobArrayComparisonClusterNote(hasClusterMapping, clusterMapping),
		},
	})
}

func monitorDefinitionLastCompletedJobArchiveStart() (time.Time, error) {
	var state models.ScheduledTaskState
	if err := database.DB.Where("key = ?", "job_monitoring_archive").First(&state).Error; err != nil {
		return time.Time{}, err
	}
	return monitorDefinitionCompletedTaskStart(state)
}

func monitorDefinitionCompletedTaskStart(state models.ScheduledTaskState) (time.Time, error) {
	if state.LastFinishedAt == nil {
		return time.Time{}, fmt.Errorf("job monitoring archive has no completed run")
	}
	if state.LastDurationMS < 0 {
		return time.Time{}, fmt.Errorf("job monitoring archive has invalid duration %dms", state.LastDurationMS)
	}
	return state.LastFinishedAt.UTC().Add(-time.Duration(state.LastDurationMS) * time.Millisecond), nil
}

func matchedCurrentIDsContains(values map[uint]struct{}, id uint) bool {
	_, exists := values[id]
	return exists
}

func monitorDefinitionNodeReverseGapStatus(rawCovered bool, legacyWriterCount int) string {
	if !rawCovered && legacyWriterCount == 0 {
		return "legacy_sticky_node_value"
	}
	return "missing_in_definition"
}

func monitorDefinitionActiveLegacyNodeWriterCount() (int, error) {
	repository := jobmonitoring.NewRepository(database.DB)
	clusters, err := repository.FindClusters(nil)
	if err != nil {
		return -1, err
	}
	writers := map[string]struct{}{}
	configuredTemplates := 0
	for _, cluster := range clusters {
		templateConfig, status := jobMonitoringTemplateConfigWithRepository(repository, cluster)
		if !status.Configured {
			continue
		}
		configuredTemplates++
		config := parseJobMetricConfig(models.JSONB{}, templateConfig)
		for _, rule := range config.View.AggregationRules {
			for index, action := range rule.Actions {
				if strings.TrimSpace(action.TargetVariable) != "job.nodes" && strings.TrimSpace(action.Target) != "nodes" {
					continue
				}
				key := fmt.Sprintf("%s\x00%s\x00%d\x00%s", rule.InputVariable, rule.Kind, index, action.Op)
				writers[key] = struct{}{}
			}
		}
	}
	if configuredTemplates == 0 {
		return -1, fmt.Errorf("no active job monitoring template found")
	}
	return len(writers), nil
}

func monitorDefinitionRuntimeFieldsOnly(fields []string) bool {
	if len(fields) == 0 {
		return false
	}
	for _, field := range fields {
		if !monitorDefinitionRuntimeNumericFieldSet[field] {
			return false
		}
	}
	return true
}

var monitorDefinitionRuntimeNumericFieldSet = map[string]bool{
	"job.cpu_usage_cores": true, "job.memory_bytes": true,
	"job.read_bps": true, "job.write_bps": true, "job.processes": true,
	"job.gpu_memory_bytes": true, "job.gpu_processes": true,
}

func monitorDefinitionComparisonBaseline(value string) string {
	if value == "legacy_query" {
		return value
	}
	return "platform_archive"
}

type monitorDefinitionPrometheusAtClient struct {
	at time.Time
}

func (client monitorDefinitionPrometheusAtClient) Query(ctx context.Context, source models.DataSource, query string) (jobmonitoring.PrometheusResponse, error) {
	return queryPrometheusAt(ctx, source, query, &client.at)
}

func (client monitorDefinitionPrometheusAtClient) QueryRange(ctx context.Context, source models.DataSource, query, start, end, step string) (jobmonitoring.PrometheusResponse, error) {
	return queryPrometheusRange(ctx, source, query, start, end, step)
}

// monitorDefinitionLegacyRuntimeCurrents evaluates the existing configurable
// job pipeline at one fixed Prometheus timestamp. The returned rows are an
// in-memory comparison baseline only and are never archived.
func monitorDefinitionLegacyRuntimeCurrents(ctx context.Context, at time.Time) ([]models.JobCurrent, error) {
	repository := jobmonitoring.NewRepository(database.DB)
	clusters, err := repository.FindClusters(nil)
	if err != nil {
		return nil, err
	}
	client := monitorDefinitionPrometheusAtClient{at: at}
	currents := make([]models.JobCurrent, 0)
	for _, cluster := range clusters {
		source, findErr := repository.FindPrometheusDataSource(cluster.ID)
		if findErr != nil {
			return nil, findErr
		}
		if source == nil {
			continue
		}
		templateConfig, _ := jobMonitoringTemplateConfigWithRepository(repository, cluster)
		config := parseJobMetricConfig(ensureJSONB(source.Config), templateConfig)
		config.JobSuffix = clusterJobSuffix(cluster)
		groups, _, queryErr := executeJobMonitoringQueryPlan(ctx, client, *source, cluster.Code, "", "", config)
		if queryErr != nil {
			return nil, fmt.Errorf("cluster %s: %w", cluster.Code, queryErr)
		}
		mergeJobArrayAliasGroups(groups)
		nodeRoles, rolesErr := repository.FindNodeRoles(cluster.ID)
		if rolesErr != nil {
			nodeRoles = map[string]string{}
		}
		items := normalizeJobMonitoringGroups(groups, nodeRoles, config, "")
		for _, item := range items {
			record := jobMonitoringRecord(item, config)
			current := jobCurrentFromItem(cluster.ID, item, record, at, at)
			current.ID = uint(len(currents) + 1)
			currents = append(currents, current)
		}
	}
	return currents, nil
}

func monitorDefinitionRawSamplesForCurrent(rawByJobID map[string][]monitorDefinitionJobSample, base []monitorDefinitionJobSample, current models.JobCurrent, hasClusterMapping bool) []monitorDefinitionJobSample {
	result := append([]monitorDefinitionJobSample(nil), base...)
	if len(base) == 0 {
		return result
	}
	clusterCode := strings.TrimSpace(base[0].ClusterCode)
	seenKeys := map[string]struct{}{}
	baseKey := strings.TrimSpace(base[0].JobID)
	if hasClusterMapping {
		baseKey = monitorDefinitionIdentityKey(clusterCode, baseKey)
	}
	seenKeys[baseKey] = struct{}{}
	for _, candidate := range []string{current.JobID, jobArrayCurrentValue(current, "job.internal_id", "internal_job_id")} {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		key := candidate
		if hasClusterMapping {
			key = monitorDefinitionIdentityKey(clusterCode, candidate)
		}
		if _, exists := seenKeys[key]; exists {
			continue
		}
		seenKeys[key] = struct{}{}
		result = append(result, rawByJobID[key]...)
	}
	return result
}

func monitorDefinitionComparisonJobID(fields map[string]string) string {
	// Strategy-specific normalization above has already placed the stable
	// identity in job.id. Rebuilding an ID from array labels here corrupts
	// direct identities such as pending summaries (1137162_[86]) and also
	// bypasses the current-table internal-ID alias for running array children.
	return strings.TrimSpace(fields["job.id"])
}

func monitorDefinitionArrayTaskDisplayID(fields map[string]string) string {
	jobID := strings.TrimSpace(fields["job.id"])
	arrayJobID := strings.TrimSpace(fields["job.array_job_id"])
	arrayTaskID := strings.TrimSpace(fields["job.array_task_id"])
	if jobID == "" || jobID != arrayJobID || arrayTaskID == "" {
		return ""
	}
	return arrayJobID + "_" + arrayTaskID
}

func monitorDefinitionRawSamplesConflict(samples []monitorDefinitionJobSample, fields []string) bool {
	if len(samples) < 2 {
		return false
	}
	first := samples[0].Fields
	for _, sample := range samples[1:] {
		for _, field := range fields {
			if monitorDefinitionComparableCollectionField(field) {
				continue
			}
			// A node membership definition intentionally emits one row per node.
			// Differences in job.node are aggregated as a set, not conflicts.
			if field == "job.nodes" {
				continue
			}
			if monitorDefinitionNormalizeComparableValue(field, sample.Fields[field]) != monitorDefinitionNormalizeComparableValue(field, first[field]) {
				return true
			}
		}
	}
	return false
}

type monitorDefinitionJobSample struct {
	JobID       string            `json:"job_id"`
	ClusterCode string            `json:"cluster_code,omitempty"`
	Fields      map[string]string `json:"fields,omitempty"`
	Labels      map[string]string `json:"labels"`
}

var monitorDefinitionCurrentComparableFieldSet = map[string]bool{
	"job.internal_id": true, "job.array_job_id": true, "job.array_task_id": true, "job.user": true,
	"job.name": true, "job.partition": true, "job.state": true, "job.reason": true,
	"job.allocated_cpu_cores": true, "job.allocated_memory_bytes": true,
	"job.allocated_gpu_count": true, "job.submit_time": true,
	"job.start_time": true, "job.elapsed_seconds": true, "job.queue_seconds": true,
	"job.time_limit_seconds": true, "job.time_left_seconds": true,
	"job.allocation_source": true, "job.allocation_accuracy": true,
	"job.memory_limit_set": true,
	"job.account":          true, "job.command": true, "job.workdir": true,
	"job.stdout": true, "job.stderr": true,
	"job.cpu_usage_cores": true, "job.memory_bytes": true,
	"job.read_bps": true, "job.write_bps": true, "job.processes": true,
	"job.gpu_memory_bytes": true, "job.gpu_processes": true,
	"job.users": true, "job.roles": true, "job.programs": true,
	"job.gpu_process_names": true, "job.gpu_indexes": true, "job.gpu_uuids": true,
}

var monitorDefinitionNumericComparableFieldSet = map[string]bool{
	"job.allocated_cpu_cores": true, "job.allocated_memory_bytes": true,
	"job.allocated_gpu_count": true, "job.submit_time": true,
	"job.start_time": true, "job.elapsed_seconds": true, "job.queue_seconds": true,
	"job.time_limit_seconds": true, "job.time_left_seconds": true,
	"job.cpu_usage_cores": true, "job.memory_bytes": true,
	"job.read_bps": true, "job.write_bps": true, "job.processes": true,
	"job.gpu_memory_bytes": true, "job.gpu_processes": true,
}

func monitorDefinitionComparableMappedFields(mappings []models.MonitorFieldMapping) ([]string, []string) {
	compared, unsupported := []string{}, []string{}
	for _, mapping := range mappings {
		if mapping.FieldKey == "job.id" || mapping.FieldKey == "cluster.code" {
			continue
		}
		if mapping.FieldKey == "job.node" {
			compared = append(compared, "job.nodes")
		} else if monitorDefinitionCurrentComparableFieldSet[mapping.FieldKey] {
			compared = append(compared, mapping.FieldKey)
		} else {
			unsupported = append(unsupported, mapping.FieldKey)
		}
	}
	return compared, unsupported
}

func monitorDefinitionCurrentComparableValue(current models.JobCurrent, field string) string {
	switch field {
	case "job.nodes":
		for _, key := range []string{"job.nodes", "nodes"} {
			if nodes := splitNodeNamesFromAny(current.Values[key]); len(nodes) > 0 {
				return monitorDefinitionCanonicalNodeSet(nodes)
			}
		}
		return ""
	case "job.users":
		for _, key := range []string{"job.users", "users"} {
			if values := mergeMonitorDefinitionStringLists(current.Values[key]); len(values) > 0 {
				return monitorDefinitionCanonicalNodeSet(values)
			}
		}
		return ""
	case "job.roles":
		for _, key := range []string{"job.roles", "roles"} {
			if values := mergeMonitorDefinitionStringLists(current.Values[key]); len(values) > 0 {
				return monitorDefinitionCanonicalNodeSet(values)
			}
		}
		return ""
	case "job.programs":
		for _, key := range []string{"job.programs", "programs"} {
			if values := mergeMonitorDefinitionStringLists(current.Values[key]); len(values) > 0 {
				return monitorDefinitionCanonicalNodeSet(values)
			}
		}
		return ""
	case "job.gpu_process_names":
		for _, key := range []string{"job.gpu_process_names", "gpu_process_names"} {
			if values := mergeMonitorDefinitionStringLists(current.Values[key]); len(values) > 0 {
				return monitorDefinitionCanonicalNodeSet(values)
			}
		}
		return ""
	case "job.gpu_indexes":
		for _, key := range []string{"job.gpu_indexes", "gpu_indexes"} {
			if values := mergeMonitorDefinitionStringLists(current.Values[key]); len(values) > 0 {
				return monitorDefinitionCanonicalNodeSet(values)
			}
		}
		return ""
	case "job.gpu_uuids":
		for _, key := range []string{"job.gpu_uuids", "gpu_uuids", "job.gpu_identity", "gpu_identity"} {
			if values := mergeMonitorDefinitionStringLists(current.Values[key]); len(values) > 0 {
				return monitorDefinitionCanonicalNodeSet(values)
			}
		}
		return ""
	case "job.array_job_id":
		return jobArrayCurrentValue(current, field, "array_job_id", "ArrayJobId")
	case "job.array_task_id":
		return jobArrayCurrentValue(current, field, "array_task_id", "ArrayTaskId")
	case "job.user":
		return current.User
	case "job.name":
		return current.JobName
	case "job.partition":
		return current.Partition
	case "job.state":
		return current.State
	case "job.reason":
		return current.Reason
	case "job.cpu_usage_cores":
		return strconv.FormatFloat(current.CPU, 'f', -1, 64)
	case "job.memory_bytes":
		return strconv.FormatFloat(current.Memory, 'f', -1, 64)
	case "job.read_bps":
		return strconv.FormatFloat(current.ReadBPS, 'f', -1, 64)
	case "job.write_bps":
		return strconv.FormatFloat(current.WriteBPS, 'f', -1, 64)
	case "job.processes":
		return strconv.FormatFloat(current.Processes, 'f', -1, 64)
	case "job.gpu_memory_bytes":
		return strconv.FormatFloat(current.GPUMemory, 'f', -1, 64)
	case "job.gpu_processes":
		return strconv.FormatFloat(current.GPUProcesses, 'f', -1, 64)
	case "job.account":
		return jobArrayCurrentValue(current, field, "account")
	case "job.command":
		return jobArrayCurrentValue(current, field, "command")
	case "job.workdir":
		return jobArrayCurrentValue(current, field, "workdir")
	case "job.stdout":
		return jobArrayCurrentValue(current, field, "stdout")
	case "job.stderr":
		return jobArrayCurrentValue(current, field, "stderr")
	case "job.allocated_cpu_cores":
		return monitorDefinitionOptionalFloat(current.AllocatedCPU)
	case "job.allocated_memory_bytes":
		return monitorDefinitionOptionalFloat(current.AllocatedMemory)
	case "job.allocated_gpu_count":
		return monitorDefinitionOptionalFloat(current.AllocatedGPU)
	case "job.submit_time":
		return monitorDefinitionOptionalUnixTime(current.SubmitTime)
	case "job.start_time":
		return monitorDefinitionOptionalUnixTime(current.StartTime)
	case "job.elapsed_seconds":
		return monitorDefinitionOptionalFloat(current.ElapsedSeconds)
	case "job.queue_seconds":
		return monitorDefinitionOptionalFloat(current.QueueSeconds)
	case "job.allocation_source":
		return jobArrayCurrentValue(current, field, "allocation_source")
	case "job.allocation_accuracy":
		return jobArrayCurrentValue(current, field, "allocation_accuracy")
	case "job.memory_limit_set":
		if current.AllocatedMemory == nil {
			return ""
		}
		return strconv.FormatBool(*current.AllocatedMemory > 0)
	default:
		return jobArrayCurrentValue(current, field)
	}
}

func monitorDefinitionRawComparableValue(samples []monitorDefinitionJobSample, field string) string {
	if !monitorDefinitionComparableCollectionField(field) {
		if len(samples) == 0 {
			return ""
		}
		return monitorDefinitionNormalizeComparableValue(field, samples[0].Fields[field])
	}
	values := make([]string, 0, len(samples))
	for _, sample := range samples {
		if field == "job.nodes" {
			values = append(values, splitNodeNamesFromAny(sample.Fields["job.node"])...)
		} else {
			values = append(values, mergeMonitorDefinitionStringLists(sample.Fields[field])...)
		}
	}
	return monitorDefinitionCanonicalNodeSet(values)
}

func monitorDefinitionComparableCollectionField(field string) bool {
	return field == "job.nodes" || field == "job.users" || field == "job.roles" || field == "job.programs" || field == "job.gpu_process_names" || field == "job.gpu_indexes" || field == "job.gpu_uuids"
}

func monitorDefinitionCanonicalNodeSet(nodes []string) string {
	unique := map[string]struct{}{}
	for _, node := range nodes {
		if node = strings.TrimSpace(node); node != "" {
			unique[node] = struct{}{}
		}
	}
	ordered := make([]string, 0, len(unique))
	for node := range unique {
		ordered = append(ordered, node)
	}
	sort.Strings(ordered)
	return strings.Join(ordered, ",")
}

func monitorDefinitionOptionalUnixTime(value *time.Time) string {
	if value == nil {
		return ""
	}
	return strconv.FormatFloat(float64(value.UnixNano())/float64(time.Second), 'f', -1, 64)
}

func monitorDefinitionOptionalFloat(value *float64) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(*value)
}

func monitorDefinitionNormalizeComparableValue(field, value string) string {
	value = strings.TrimSpace(value)
	if field == "job.state" || field == "job.memory_limit_set" {
		return strings.ToLower(value)
	}
	if monitorDefinitionNumericComparableFieldSet[field] && value != "" {
		if number, err := strconv.ParseFloat(value, 64); err == nil {
			return strconv.FormatFloat(number, 'f', -1, 64)
		}
	}
	return value
}

type monitorDefinitionFieldStats struct {
	RawPresent      int `json:"raw_present"`
	PlatformPresent int `json:"platform_present"`
	Matched         int `json:"matched"`
	Mismatched      int `json:"mismatched"`
	RawMissing      int `json:"raw_missing"`
	PlatformMissing int `json:"platform_missing"`
}

func monitorDefinitionUpdateFieldStats(stats map[string]*monitorDefinitionFieldStats, field, raw, platform string) {
	item := stats[field]
	if raw == "" {
		item.RawMissing++
	} else {
		item.RawPresent++
	}
	if platform == "" {
		item.PlatformMissing++
	} else {
		item.PlatformPresent++
	}
	if raw == platform {
		item.Matched++
	} else {
		item.Mismatched++
	}
}

type monitorDefinitionCurrentJobMatch struct {
	models.JobCurrent
	MatchedBy string
}

func appendMonitorDefinitionCurrentJobMatch(index map[string][]monitorDefinitionCurrentJobMatch, key string, current models.JobCurrent, matchedBy string) {
	key = strings.TrimSpace(key)
	if key == "" {
		return
	}
	for _, existing := range index[key] {
		if existing.ID == current.ID {
			return
		}
	}
	index[key] = append(index[key], monitorDefinitionCurrentJobMatch{JobCurrent: current, MatchedBy: matchedBy})
}

func monitorDefinitionClusterJobKey(clusterID uint, jobID string) string {
	jobID = strings.TrimSpace(jobID)
	if clusterID == 0 || jobID == "" {
		return ""
	}
	return fmt.Sprintf("%d\x00%s", clusterID, jobID)
}

func jobArrayComparisonClusterNote(hasMapping bool, mapping models.MonitorFieldMapping) string {
	if hasMapping {
		return fmt.Sprintf("已按 cluster.code（来源标签 %s）与作业 ID 精确比对；未映射到平台集群的样本会单独报告。", mapping.SourceKey)
	}
	return "当前作业表以“集群 + 作业 ID”作为主键；候选指标未配置 cluster.code 映射时，同名跨集群作业会明确标为歧义，不会猜测归属。"
}

func jobArrayCurrentValue(current models.JobCurrent, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(fmt.Sprint(current.Values[key])); value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}

func jobArrayClusterIDs(rows []monitorDefinitionCurrentJobMatch) []uint {
	result := make([]uint, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.ClusterID)
	}
	return result
}

func jobArrayMappingSummary(mappings map[string]models.MonitorFieldMapping, fields []string) gin.H {
	result := gin.H{}
	for _, field := range fields {
		mapping := mappings[field]
		if field == "job.nodes" {
			mapping = mappings["job.node"]
		}
		result[field] = gin.H{"source_kind": mapping.SourceKind, "source_key": mapping.SourceKey}
	}
	return result
}

func appendJobArrayDiagnosticSample(samples *[]gin.H, sample gin.H) {
	if len(*samples) < 50 {
		*samples = append(*samples, sample)
	}
}
