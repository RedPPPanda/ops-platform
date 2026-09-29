package jobs

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm/clause"
)

const (
	shadowSupplementIncidentCycle = "incident_cycle"
	shadowSupplementNodeTelemetry = "node_telemetry"
	shadowSupplementExecution     = "execution_cycle"
	shadowSupplementOOMValidation = "oom_validation"
	nodeRiskSupplementKey         = "slurm-node-risk"
)

// persistExtensionShadowSupplementObservations is deliberately outside the
// StateStore. It records an immutable diagnostic history for the Shadow page;
// it never observes, updates, cleans, or claims the active extension state.
// The helper is called by the existing extension_evaluation task, so it follows
// the real execution cadence without adding another scheduler.
func persistExtensionShadowSupplementObservations(
	ctx context.Context,
	extensionKey string,
	supplements []extensions.ShadowSupplementResult,
	now time.Time,
	taskErr error,
) error {
	if database.DB == nil || len(supplements) == 0 {
		return nil
	}
	taskResult := "success"
	if taskErr != nil {
		taskResult = "failed"
	}
	for _, supplement := range supplements {
		if err := persistOneShadowSupplement(ctx, extensionKey, supplement, now, taskResult, taskErr); err != nil {
			return err
		}
	}
	return nil
}

func persistOneShadowSupplement(
	ctx context.Context,
	extensionKey string,
	supplement extensions.ShadowSupplementResult,
	now time.Time,
	taskResult string,
	taskErr error,
) error {
	clusters := map[uint]struct{}{}
	for _, record := range supplement.Records {
		clusters[record.ClusterID] = struct{}{}
	}
	for _, record := range supplement.Diagnostics {
		clusters[record.ClusterID] = struct{}{}
	}
	for _, clusterID := range shadowSupplementClusterIDs(supplement.Stats) {
		clusters[clusterID] = struct{}{}
	}
	if len(clusters) == 0 {
		clusters[0] = struct{}{}
	}

	clusterList := make([]uint, 0, len(clusters))
	for clusterID := range clusters {
		clusterList = append(clusterList, clusterID)
	}
	sort.Slice(clusterList, func(i, j int) bool { return clusterList[i] < clusterList[j] })
	for _, clusterID := range clusterList {
		executionData := models.JSONB{
			"supplement_key":    supplement.Key,
			"comparison_phase":  supplement.ComparisonPhase,
			"compared_at":       supplement.ComparedAt.UTC(),
			"task_result":       taskResult,
			"task_error":        errorText(taskErr),
			"partial_data":      supplementHasPartialData(supplement),
			"query_failure":     supplementHasQueryFailure(supplement),
			"stats":             supplement.Stats,
			"incident_records":  countSupplementRecordsForCluster(supplement.Records, clusterID),
			"telemetry_records": countSupplementRecordsForCluster(supplement.Diagnostics, clusterID),
		}
		if err := upsertShadowSupplementObservation(ctx, models.ExtensionShadowSupplementObservation{
			UniqueKey:       shadowDiagnosticKey(extensionKey, supplement, shadowSupplementExecution, clusterID, "", supplement.ComparedAt),
			ExtensionKey:    extensionKey,
			SupplementKey:   supplement.Key,
			ComparisonPhase: normalizedDiagnosticPhase(supplement.ComparisonPhase),
			RecordType:      shadowSupplementExecution,
			ClusterID:       clusterID,
			ObservedAt:      supplement.ComparedAt.UTC(),
			Data:            executionData,
		}); err != nil {
			return err
		}
	}

	for _, record := range supplement.Records {
		data := diagnosticRecordData(record, supplement, taskResult, taskErr)
		incidentID := diagnosticIncidentID(data)
		if err := upsertShadowSupplementObservation(ctx, models.ExtensionShadowSupplementObservation{
			UniqueKey:       shadowDiagnosticKey(extensionKey, supplement, shadowSupplementIncidentCycle, record.ClusterID, record.ObjectIdentity.Key, supplement.ComparedAt),
			ExtensionKey:    extensionKey,
			SupplementKey:   supplement.Key,
			ComparisonPhase: normalizedDiagnosticPhase(supplement.ComparisonPhase),
			RecordType:      shadowSupplementIncidentCycle,
			ClusterID:       record.ClusterID,
			ObjectType:      record.ObjectType,
			ObjectKey:       record.ObjectIdentity.Key,
			IncidentID:      incidentID,
			ObservedAt:      supplement.ComparedAt.UTC(),
			Data:            data,
		}); err != nil {
			return err
		}
	}

	for _, record := range supplement.Diagnostics {
		data := diagnosticRecordData(record, supplement, taskResult, taskErr)
		if err := upsertShadowSupplementObservation(ctx, models.ExtensionShadowSupplementObservation{
			UniqueKey:       shadowDiagnosticKey(extensionKey, supplement, shadowSupplementNodeTelemetry, record.ClusterID, record.ObjectIdentity.Key, supplement.ComparedAt),
			ExtensionKey:    extensionKey,
			SupplementKey:   supplement.Key,
			ComparisonPhase: normalizedDiagnosticPhase(supplement.ComparisonPhase),
			RecordType:      shadowSupplementNodeTelemetry,
			ClusterID:       record.ClusterID,
			ObjectType:      record.ObjectType,
			ObjectKey:       record.ObjectIdentity.Key,
			ObservedAt:      supplement.ComparedAt.UTC(),
			Data:            data,
		}); err != nil {
			return err
		}
	}

	if supplement.Key == nodeRiskSupplementKey {
		if err := persistNewProbableNodeOOMValidations(ctx, extensionKey, supplement, now, taskResult, taskErr); err != nil {
			return err
		}
		if err := persistNewSlurmOOMValidations(ctx, extensionKey, now); err != nil {
			return err
		}
	}
	return nil
}

func upsertShadowSupplementObservation(ctx context.Context, row models.ExtensionShadowSupplementObservation) error {
	return database.DB.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "unique_key"}},
		DoNothing: true,
	}).Create(&row).Error
}

func diagnosticRecordData(record extensions.ShadowSupplementRecord, supplement extensions.ShadowSupplementResult, taskResult string, taskErr error) models.JSONB {
	data := cloneDiagnosticJSONB(record.Data)
	data["object_identity"] = record.ObjectIdentity
	data["supplement_key"] = supplement.Key
	data["comparison_phase"] = normalizedDiagnosticPhase(supplement.ComparisonPhase)
	data["compared_at"] = supplement.ComparedAt.UTC()
	data["task_result"] = taskResult
	data["task_error"] = errorText(taskErr)
	if nodeRisk := jsonObject(data["node_risk"]); nodeRisk != nil {
		if _, layered := nodeRisk["node_quality_usable"]; layered {
			// Node Risk records carry their own quality scope. A partial
			// audience/contributor view must not mark complete node telemetry
			// as partial, and must not block the node Incident state path.
			data["partial_data"] = !boolFromDiagnostic(nodeRisk["node_quality_usable"])
			data["query_failure"] = boolFromDiagnostic(nodeRisk["query_failure"])
			data["node_quality_usable"] = boolFromDiagnostic(nodeRisk["node_quality_usable"])
			data["audience_quality_usable"] = boolFromDiagnostic(nodeRisk["audience_quality_usable"])
			data["contributor_quality_usable"] = boolFromDiagnostic(nodeRisk["contributor_quality_usable"])
			data["audience_incomplete"] = boolFromDiagnostic(nodeRisk["audience_incomplete"])
			data["contributor_incomplete"] = boolFromDiagnostic(nodeRisk["contributor_incomplete"])
		} else {
			data["partial_data"] = supplementHasPartialData(supplement)
			data["query_failure"] = supplementHasQueryFailure(supplement)
		}
	} else {
		data["partial_data"] = supplementHasPartialData(supplement)
		data["query_failure"] = supplementHasQueryFailure(supplement)
	}
	return data
}

func shadowDiagnosticKey(extensionKey string, supplement extensions.ShadowSupplementResult, recordType string, clusterID uint, objectKey string, observedAt time.Time) string {
	return extensions.StableObjectKey(
		extensionKey, supplement.Key, normalizedDiagnosticPhase(supplement.ComparisonPhase),
		recordType, fmt.Sprint(clusterID), objectKey, observedAt.UTC().Format(time.RFC3339Nano),
	)
}

func normalizedDiagnosticPhase(value string) string {
	if strings.TrimSpace(value) == "" {
		return extensions.ShadowComparisonPhasePreSend
	}
	return strings.TrimSpace(value)
}

func cloneDiagnosticJSONB(input models.JSONB) models.JSONB {
	output := models.JSONB{}
	for key, value := range input {
		output[key] = value
	}
	return output
}

func diagnosticIncidentID(data models.JSONB) string {
	return strings.TrimSpace(fmt.Sprint(jsonObject(data["incident_state"])["incident_id"]))
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func countSupplementRecordsForCluster(records []extensions.ShadowSupplementRecord, clusterID uint) int {
	count := 0
	for _, record := range records {
		if record.ClusterID == clusterID {
			count++
		}
	}
	return count
}

func shadowSupplementClusterIDs(stats models.JSONB) []uint {
	result := map[uint]struct{}{}
	raw := stats["cluster_ids"]
	switch values := raw.(type) {
	case []uint:
		for _, value := range values {
			result[value] = struct{}{}
		}
	case []int:
		for _, value := range values {
			if value > 0 {
				result[uint(value)] = struct{}{}
			}
		}
	case []any:
		for _, value := range values {
			if number, ok := diagnosticNumber(value); ok && number > 0 {
				result[uint(number)] = struct{}{}
			}
		}
	}
	ids := make([]uint, 0, len(result))
	for value := range result {
		ids = append(ids, value)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func supplementHasPartialData(supplement extensions.ShadowSupplementResult) bool {
	if diagnosticStatsPositive(supplement.Stats, "partial_data", "data_quality_blocked", "partial") {
		return true
	}
	for _, quality := range supplementQualityItems(supplement) {
		if !strings.EqualFold(strings.TrimSpace(fmt.Sprint(quality["status"])), "ok") {
			return true
		}
	}
	return false
}

func supplementHasQueryFailure(supplement extensions.ShadowSupplementResult) bool {
	if diagnosticStatsPositive(supplement.Stats, "query_failed", "query_failure", "oom_evidence_query_failed") {
		return true
	}
	for _, quality := range supplementQualityItems(supplement) {
		code := strings.ToLower(fmt.Sprint(quality["code"]))
		if strings.Contains(code, "query") || strings.Contains(code, "prometheus") {
			return true
		}
	}
	return false
}

func diagnosticStatsPositive(stats models.JSONB, keys ...string) bool {
	for _, key := range keys {
		if diagnosticPositive(stats[key]) || diagnosticPositive(stats["query_"+key]) {
			return true
		}
	}
	return false
}

func supplementQualityItems(supplement extensions.ShadowSupplementResult) []models.JSONB {
	result := []models.JSONB{}
	raw, ok := supplement.Stats["query_quality"]
	if !ok {
		return result
	}
	values, ok := raw.([]any)
	if !ok {
		return result
	}
	for _, value := range values {
		result = append(result, jsonObject(value))
	}
	return result
}

func diagnosticPositive(value any) bool {
	number, ok := diagnosticNumber(value)
	return ok && number > 0
}

func diagnosticNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, !math.IsNaN(typed) && !math.IsInf(typed, 0)
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case string:
		var parsed float64
		_, err := fmt.Sscan(strings.TrimSpace(typed), &parsed)
		return parsed, err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0)
	default:
		return 0, false
	}
}

// persistNewSlurmOOMValidations correlates newly observed Slurm accounting
// OUT_OF_MEMORY rows with the already persisted Critical Incident history. It
// never changes JobHistory, State, or Notification and is intentionally
// bounded to a recent window so an old database history is not reclassified as
// a new live event after every task run.
func persistNewSlurmOOMValidations(ctx context.Context, extensionKey string, now time.Time) error {
	cutoff := now.UTC().Add(-24 * time.Hour)
	var histories []models.JobHistory
	if err := database.DB.WithContext(ctx).
		Where("LOWER(final_state) = ? AND end_observed_at >= ? AND end_observed_at <= ?", "out_of_memory", cutoff, now.UTC().Add(5*time.Minute)).
		Order("end_observed_at ASC, id ASC").Limit(2000).Find(&histories).Error; err != nil {
		return err
	}
	for _, history := range histories {
		fingerprint := extensions.StableObjectKey("slurm_out_of_memory", fmt.Sprint(history.ClusterID), history.JobID, history.EndObservedAt.UTC().Format(time.RFC3339Nano))
		var existing int64
		if err := database.DB.WithContext(ctx).Model(&models.ExtensionShadowSupplementObservation{}).Where("unique_key = ?", fingerprint).Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			continue
		}
		nodes, err := jobHistoryNodes(ctx, history)
		if err != nil {
			return err
		}
		correlation, err := correlateNodeRiskForEvent(ctx, extensionKey, history.ClusterID, nodes, history.EndObservedAt, strings.TrimSpace(history.User))
		if err != nil {
			return err
		}
		data := models.JSONB{
			"event_kind":                           "slurm_out_of_memory",
			"event_time":                           history.EndObservedAt.UTC(),
			"detected_at":                          now.UTC(),
			"cluster_id":                           history.ClusterID,
			"job_id":                               history.JobID,
			"user":                                 history.User,
			"final_state":                          history.FinalState,
			"nodes":                                nodes,
			"critical_before_oom":                  correlation.CriticalBefore,
			"critical_first_at":                    correlation.CriticalFirstAt,
			"lead_time_seconds":                    correlation.LeadTimeSeconds(history.EndObservedAt),
			"affected_users_contains_oom_job_user": correlation.AffectedUser,
			"theoretical_notification":             correlation.TheoreticalNotification,
			"incident_id":                          correlation.IncidentID,
			"miss_reason":                          correlation.MissReason,
			"evidence":                             correlation.Evidence,
		}
		if err := upsertShadowSupplementObservation(ctx, models.ExtensionShadowSupplementObservation{
			UniqueKey:       fingerprint,
			ExtensionKey:    extensionKey,
			SupplementKey:   nodeRiskSupplementKey,
			ComparisonPhase: extensions.ShadowComparisonPhasePreSend,
			RecordType:      shadowSupplementOOMValidation,
			ClusterID:       history.ClusterID,
			ObjectType:      "slurm_job",
			ObjectKey:       history.JobID,
			ObservedAt:      history.EndObservedAt.UTC(),
			Data:            data,
		}); err != nil {
			return err
		}
	}
	return nil
}

func jobHistoryNodes(ctx context.Context, history models.JobHistory) ([]string, error) {
	var samples []models.JobNodeHistorySample
	query := database.DB.WithContext(ctx).Where("cluster_id = ? AND job_id = ?", history.ClusterID, history.JobID)
	if !history.EndObservedAt.IsZero() {
		query = query.Where("observed_at <= ?", history.EndObservedAt.Add(5*time.Minute))
	}
	if err := query.Order("observed_at DESC, id DESC").Limit(500).Find(&samples).Error; err != nil {
		return nil, err
	}
	set := map[string]struct{}{}
	for _, sample := range samples {
		if node := strings.TrimSpace(sample.Node); node != "" {
			set[node] = struct{}{}
		}
	}
	for _, value := range []any{history.Values["nodes"], history.Values["job.nodes"], history.Labels["nodes"], history.Labels["job.nodes"]} {
		switch typed := value.(type) {
		case []any:
			for _, item := range typed {
				if node := strings.TrimSpace(fmt.Sprint(item)); node != "" && node != "<nil>" {
					set[node] = struct{}{}
				}
			}
		case []string:
			for _, item := range typed {
				if node := strings.TrimSpace(item); node != "" {
					set[node] = struct{}{}
				}
			}
		case string:
			for _, item := range strings.FieldsFunc(typed, func(r rune) bool { return r == ',' || r == ' ' }) {
				if node := strings.TrimSpace(item); node != "" {
					set[node] = struct{}{}
				}
			}
		}
	}
	result := make([]string, 0, len(set))
	for node := range set {
		result = append(result, node)
	}
	sort.Strings(result)
	return result, nil
}

type nodeRiskEventCorrelation struct {
	CriticalBefore          bool
	CriticalFirstAt         *time.Time
	IncidentID              string
	AffectedUser            bool
	TheoreticalNotification bool
	MissReason              string
	Evidence                models.JSONB
}

func (correlation nodeRiskEventCorrelation) LeadTimeSeconds(eventAt time.Time) *float64 {
	if correlation.CriticalFirstAt == nil || correlation.CriticalFirstAt.After(eventAt) {
		return nil
	}
	value := eventAt.Sub(*correlation.CriticalFirstAt).Seconds()
	return &value
}

func correlateNodeRiskForEvent(ctx context.Context, extensionKey string, clusterID uint, nodes []string, eventAt time.Time, user string) (nodeRiskEventCorrelation, error) {
	result := nodeRiskEventCorrelation{Evidence: models.JSONB{"node_mapping": nodes}}
	if len(nodes) == 0 {
		result.MissReason = "node_mapping_unavailable"
		return result, nil
	}
	var rows []models.ExtensionShadowSupplementObservation
	if err := database.DB.WithContext(ctx).
		Where("extension_key = ? AND supplement_key = ? AND record_type = ? AND cluster_id = ? AND observed_at <= ? AND observed_at >= ?", extensionKey, nodeRiskSupplementKey, shadowSupplementIncidentCycle, clusterID, eventAt.UTC(), eventAt.UTC().Add(-14*24*time.Hour)).
		Order("observed_at ASC, id ASC").Limit(20000).Find(&rows).Error; err != nil {
		return result, err
	}
	allowed := map[string]struct{}{}
	for _, node := range nodes {
		allowed[node] = struct{}{}
	}
	firstByIncident := map[string]time.Time{}
	var candidate models.ExtensionShadowSupplementObservation
	for _, row := range rows {
		data := row.Data
		identity := jsonObject(data["object_identity"])
		fields := jsonObject(identity["fields"])
		node := strings.TrimSpace(fmt.Sprint(fields["node"]))
		if _, ok := allowed[node]; !ok {
			continue
		}
		nodeRisk := jsonObject(data["node_risk"])
		if !boolFromDiagnostic(nodeRisk["critical"]) {
			continue
		}
		incident := jsonObject(data["incident_state"])
		incidentID := strings.TrimSpace(fmt.Sprint(incident["incident_id"]))
		if incidentID == "" {
			continue
		}
		if _, exists := firstByIncident[incidentID]; !exists {
			firstByIncident[incidentID] = row.ObservedAt
		}
		if candidate.ID == 0 || row.ObservedAt.After(candidate.ObservedAt) {
			candidate = row
		}
	}
	if candidate.ID == 0 {
		result.MissReason = "no_critical_before_event"
		return result, nil
	}
	result.CriticalBefore = true
	result.IncidentID = candidate.IncidentID
	first := firstByIncident[candidate.IncidentID]
	result.CriticalFirstAt = &first
	nodeRisk := jsonObject(candidate.Data["node_risk"])
	users := diagnosticStringList(nodeRisk["affected_users"])
	for _, candidateUser := range users {
		if candidateUser == user {
			result.AffectedUser = true
			break
		}
	}
	for _, candidateUser := range diagnosticStringList(nodeRisk["new_notification_users"]) {
		if candidateUser == user {
			result.TheoreticalNotification = true
			break
		}
	}
	result.Evidence = models.JSONB{
		"incident_id":    candidate.IncidentID,
		"node":           jsonObject(candidate.Data["object_identity"])["fields"],
		"affected_users": users,
	}
	switch {
	case !result.AffectedUser:
		result.MissReason = "oom_user_not_in_affected_users"
	case !result.TheoreticalNotification:
		result.MissReason = "no_theoretical_notification_for_user"
	default:
		result.MissReason = "none"
	}
	return result, nil
}

func persistNewProbableNodeOOMValidations(ctx context.Context, extensionKey string, supplement extensions.ShadowSupplementResult, now time.Time, taskResult string, taskErr error) error {
	for _, record := range supplement.Diagnostics {
		data := diagnosticRecordData(record, supplement, taskResult, taskErr)
		nodeRisk := jsonObject(data["node_risk"])
		current, ok := diagnosticNumber(nodeRisk["node_oom_kill_count"])
		if !ok {
			continue
		}
		var previous models.ExtensionShadowSupplementObservation
		query := database.DB.WithContext(ctx).Where("extension_key = ? AND supplement_key = ? AND record_type = ? AND cluster_id = ? AND object_key = ? AND observed_at < ?", extensionKey, supplement.Key, shadowSupplementNodeTelemetry, record.ClusterID, record.ObjectIdentity.Key, supplement.ComparedAt.UTC()).Order("observed_at DESC, id DESC").Limit(1).Find(&previous)
		if query.Error != nil || previous.ID == 0 {
			continue
		}
		previousRisk := jsonObject(previous.Data["node_risk"])
		previousCount, ok := diagnosticNumber(previousRisk["node_oom_kill_count"])
		if !ok || current <= previousCount {
			continue
		}
		delta := current - previousCount
		fingerprint := extensions.StableObjectKey("probable_node_oom", fmt.Sprint(record.ClusterID), record.ObjectIdentity.Key, fmt.Sprintf("%.0f", current))
		var existing int64
		if err := database.DB.WithContext(ctx).Model(&models.ExtensionShadowSupplementObservation{}).Where("unique_key = ?", fingerprint).Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			continue
		}
		correlation, err := correlateNodeRiskForEvent(ctx, extensionKey, record.ClusterID, []string{strings.TrimSpace(fmt.Sprint(jsonObject(record.ObjectIdentity.Fields)["node"]))}, supplement.ComparedAt, "")
		if err != nil {
			return err
		}
		validation := models.JSONB{
			"event_kind":                 "probable_node_oom",
			"event_time":                 supplement.ComparedAt.UTC(),
			"detected_at":                now.UTC(),
			"cluster_id":                 record.ClusterID,
			"node":                       jsonObject(record.ObjectIdentity.Fields)["node"],
			"oom_kill_counter":           current,
			"oom_kill_delta":             delta,
			"current_usage_ratio":        nodeRisk["current_usage_ratio"],
			"critical_before_oom":        correlation.CriticalBefore,
			"critical_first_at":          correlation.CriticalFirstAt,
			"lead_time_seconds":          correlation.LeadTimeSeconds(supplement.ComparedAt),
			"affected_users":             nodeRisk["affected_users"],
			"affected_jobs":              nodeRisk["affected_jobs"],
			"theoretical_notified_users": nodeRisk["new_notification_users"],
			"theoretical_notification":   len(diagnosticStringList(nodeRisk["new_notification_users"])) > 0,
			"incident_id":                correlation.IncidentID,
			"miss_reason":                correlation.MissReason,
			"evidence":                   models.JSONB{"basis": "node_ext_node_vmstat_oom_kill increment", "jobs": nodeRisk["jobs"]},
		}
		if err := upsertShadowSupplementObservation(ctx, models.ExtensionShadowSupplementObservation{
			UniqueKey:       fingerprint,
			ExtensionKey:    extensionKey,
			SupplementKey:   supplement.Key,
			ComparisonPhase: extensions.ShadowComparisonPhasePreSend,
			RecordType:      shadowSupplementOOMValidation,
			ClusterID:       record.ClusterID,
			ObjectType:      "slurm_node",
			ObjectKey:       record.ObjectIdentity.Key,
			IncidentID:      correlation.IncidentID,
			ObservedAt:      supplement.ComparedAt.UTC(),
			Data:            validation,
		}); err != nil {
			return err
		}
	}
	return nil
}

func boolFromDiagnostic(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		return strings.EqualFold(strings.TrimSpace(typed), "true")
	default:
		return false
	}
}

func diagnosticStringList(value any) []string {
	set := map[string]struct{}{}
	switch typed := value.(type) {
	case []string:
		for _, item := range typed {
			if item = strings.TrimSpace(item); item != "" {
				set[item] = struct{}{}
			}
		}
	case []any:
		for _, item := range typed {
			if item := strings.TrimSpace(fmt.Sprint(item)); item != "" && item != "<nil>" {
				set[item] = struct{}{}
			}
		}
	}
	result := make([]string, 0, len(set))
	for item := range set {
		result = append(result, item)
	}
	sort.Strings(result)
	return result
}
