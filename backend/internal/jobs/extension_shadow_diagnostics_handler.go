package jobs

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/extensions/builtin"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

// ListExtensionShadowDiagnostics is a read-only diagnostic projection over
// append-only supplement observations. It is intentionally separate from the
// existing State/Notification APIs and never changes an active runtime row.
func ListExtensionShadowDiagnostics(c *gin.Context) {
	key := strings.TrimSpace(c.Param("key"))
	if _, ok := builtin.NewManagementRegistry().Get(key); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "extension not found"})
		return
	}
	supplementKey := strings.TrimSpace(c.Query("supplement_key"))
	if supplementKey == "" {
		supplementKey = nodeRiskSupplementKey
	}
	phase := strings.TrimSpace(c.Query("comparison_phase"))
	if phase == "" {
		phase = extensions.ShadowComparisonPhasePreSend
	}
	now := time.Now().UTC()
	from := now.Add(-14 * 24 * time.Hour)
	var rows []models.ExtensionShadowSupplementObservation
	query := database.DB.WithContext(c.Request.Context()).Where("extension_key = ? AND supplement_key = ? AND comparison_phase = ? AND observed_at >= ?", key, supplementKey, phase, from)
	query = query.Where("record_type IN ?", []string{shadowSupplementExecution, shadowSupplementIncidentCycle, shadowSupplementOOMValidation})
	if err := query.Order("observed_at DESC, id DESC").Limit(50000).Find(&rows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load extension shadow diagnostics failed"})
		return
	}

	latestIncidents := map[string]models.JSONB{}
	history := make([]models.JSONB, 0)
	validations := make([]models.JSONB, 0)
	executionRows := make([]models.ExtensionShadowSupplementObservation, 0)
	incidentRows := make([]models.ExtensionShadowSupplementObservation, 0)
	for _, row := range rows {
		switch row.RecordType {
		case shadowSupplementExecution:
			executionRows = append(executionRows, row)
		case shadowSupplementIncidentCycle:
			incidentRows = append(incidentRows, row)
			view := nodeRiskIncidentView(row)
			if row.IncidentID != "" {
				if _, exists := latestIncidents[row.IncidentID]; !exists {
					latestIncidents[row.IncidentID] = view
				}
			}
			transition := strings.TrimSpace(fmtString(jsonObject(jsonObject(row.Data["node_risk"])["transition"])))
			if transition != "" && transition != "continued" && transition != "no_incident" {
				history = append(history, view)
			}
		case shadowSupplementOOMValidation:
			validations = append(validations, shadowValidationEventView(row))
		}
	}

	incidents := make([]models.JSONB, 0, len(latestIncidents))
	for _, item := range latestIncidents {
		incidents = append(incidents, item)
	}
	sort.SliceStable(incidents, func(i, j int) bool {
		return fmtString(incidents[i]["last_risk_at"]) > fmtString(incidents[j]["last_risk_at"])
	})
	sort.SliceStable(history, func(i, j int) bool {
		return fmtString(history[i]["observed_at"]) > fmtString(history[j]["observed_at"])
	})
	sort.SliceStable(validations, func(i, j int) bool {
		return fmtString(validations[i]["event_time"]) > fmtString(validations[j]["event_time"])
	})

	summaries := models.JSONB{}
	for name, duration := range map[string]time.Duration{"24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "14d": 14 * 24 * time.Hour} {
		summaries[name] = buildNodeRiskDiagnosticSummary(now.Add(-duration), now, incidentRows, executionRows, validations)
	}
	coverage := models.JSONB{
		"event_kinds":                      []string{"slurm_out_of_memory", "probable_node_oom"},
		"probable_node_oom_source":         "node_ext_node_vmstat_oom_kill",
		"probable_node_oom_is_node_level":  true,
		"probable_node_oom_observed_count": countValidationKind(validations, "probable_node_oom"),
		"slurm_out_of_memory_count":        countValidationKind(validations, "slurm_out_of_memory"),
		"note":                             "Slurm OUT_OF_MEMORY 使用 accounting 事件；probable_node_oom 仅在 vmstat_oom_kill 计数跨周期增加时记录，不能直接归因到单个 Job。",
	}
	c.JSON(http.StatusOK, gin.H{
		"extension_key":      key,
		"supplement_key":     supplementKey,
		"comparison_phase":   phase,
		"from":               from,
		"to":                 now,
		"retention_days":     14,
		"incidents":          incidents,
		"incident_history":   history,
		"validation_records": validations,
		"summaries":          summaries,
		"coverage":           coverage,
	})
}

func nodeRiskIncidentView(row models.ExtensionShadowSupplementObservation) models.JSONB {
	data := row.Data
	nodeRisk := jsonObject(data["node_risk"])
	incident := jsonObject(data["incident_state"])
	identity := jsonObject(data["object_identity"])
	fields := jsonObject(identity["fields"])
	plan := jsonObject(nodeRisk["notification_plan"])
	return models.JSONB{
		"id":                           row.ID,
		"observed_at":                  row.ObservedAt,
		"task_result":                  data["task_result"],
		"cluster_id":                   row.ClusterID,
		"cluster":                      fields["cluster_code"],
		"node":                         fields["node"],
		"instance":                     fields["instance"],
		"incident_id":                  incident["incident_id"],
		"incident_state":               incident["state"],
		"incident_started_at":          incident["incident_started_at"],
		"last_risk_at":                 incident["last_risk_at"],
		"closed_at":                    incident["closed_at"],
		"no_risk_cycles":               incident["no_risk_cycles"],
		"recovered_below_80":           incident["recovered_below_80"],
		"predictive":                   nodeRisk["predictive"],
		"critical":                     nodeRisk["critical"],
		"current_memory_usage":         nodeRisk["current_usage_ratio"],
		"memory_usage_10m_ago":         nodeRisk["usage_ratio_10m_ago"],
		"memory_increase_10m":          nodeRisk["usage_delta_10m_percentage_points"],
		"current_usage_observed_at":    nodeRisk["current_usage_observed_at"],
		"affected_jobs":                nodeRisk["affected_jobs"],
		"affected_users":               nodeRisk["affected_users"],
		"contributor_jobs":             nodeRisk["contributor_jobs"],
		"theoretical_notified_users":   nodeRisk["new_notification_users"],
		"suppression_reason":           nodeRisk["notification_suppression"],
		"dedup_reason":                 plan["dedup_identity_format"],
		"notification_plan":            plan,
		"transition":                   nodeRisk["transition"],
		"partial_data":                 data["partial_data"],
		"query_failure":                data["query_failure"],
		"node_quality_usable":          nodeRisk["node_quality_usable"],
		"audience_quality_usable":      nodeRisk["audience_quality_usable"],
		"contributor_quality_usable":   nodeRisk["contributor_quality_usable"],
		"node_mapping_missing":         nodeRisk["node_mapping_missing"],
		"running_job_missing_cgroup":   nodeRisk["running_job_missing_cgroup"],
		"cgroup_missing_running_state": nodeRisk["cgroup_missing_running_state"],
		"audience_incomplete":          nodeRisk["audience_incomplete"],
		"contributor_incomplete":       nodeRisk["contributor_incomplete"],
		"quality":                      nodeRisk["quality"],
		"data_quality":                 nodeRisk["data_quality"],
	}
}

func shadowValidationEventView(row models.ExtensionShadowSupplementObservation) models.JSONB {
	view := cloneDiagnosticJSONB(row.Data)
	view["id"] = row.ID
	view["recorded_at"] = row.CreatedAt
	view["observed_at"] = row.ObservedAt
	view["cluster_id"] = row.ClusterID
	view["object_type"] = row.ObjectType
	view["object_key"] = row.ObjectKey
	view["incident_id"] = row.IncidentID
	return view
}

func buildNodeRiskDiagnosticSummary(from, to time.Time, incidents, executions []models.ExtensionShadowSupplementObservation, validations []models.JSONB) models.JSONB {
	incidentIDs := map[string]struct{}{}
	affectedUsers := map[string]struct{}{}
	userBatches := map[string]map[string]struct{}{}
	latestByIncident := map[string]models.ExtensionShadowSupplementObservation{}
	batchKeys := map[string]struct{}{}
	closed := 0
	reopened := 0
	for _, row := range incidents {
		if row.ObservedAt.Before(from) || row.ObservedAt.After(to) {
			continue
		}
		data := row.Data
		nodeRisk := jsonObject(data["node_risk"])
		if !boolFromDiagnostic(nodeRisk["critical"]) {
			continue
		}
		if row.IncidentID != "" {
			incidentIDs[row.IncidentID] = struct{}{}
			previous, exists := latestByIncident[row.IncidentID]
			if !exists || row.ObservedAt.After(previous.ObservedAt) {
				latestByIncident[row.IncidentID] = row
			}
		}
		for _, user := range diagnosticStringList(nodeRisk["affected_users"]) {
			affectedUsers[user] = struct{}{}
		}
		transition := fmtString(nodeRisk["transition"])
		if transition == "closed_d2_recovered" {
			closed++
		}
		if transition == "reopened" {
			reopened++
		}
	}
	partial := 0
	queryFailure := 0
	telemetryNodes := 0
	blockedNodes := 0
	audienceIncomplete := 0
	contributorIncomplete := 0
	theoreticalBatches := 0
	for _, row := range executions {
		if row.ObservedAt.Before(from) || row.ObservedAt.After(to) {
			continue
		}
		stats := jsonObject(row.Data["stats"])
		if diagnosticStatsPositive(stats, "partial_data", "data_quality_blocked", "partial") {
			partial++
		}
		if diagnosticStatsPositive(stats, "query_failed", "query_failure", "oom_evidence_query_failed") {
			queryFailure++
		}
		if value, ok := diagnosticNumber(stats["query_nodes"]); ok {
			telemetryNodes += int(value)
		}
		if value, ok := diagnosticNumber(stats["blocked_nodes"]); ok {
			blockedNodes += int(value)
		}
		if value, ok := diagnosticNumber(stats["audience_incomplete"]); ok {
			audienceIncomplete += int(value)
		}
		if value, ok := diagnosticNumber(stats["contributor_incomplete"]); ok {
			contributorIncomplete += int(value)
		}
	}
	for _, row := range incidents {
		if row.ObservedAt.Before(from) || row.ObservedAt.After(to) {
			continue
		}
		rawBatches, ok := row.Data["notification_batches"]
		if !ok {
			continue
		}
		for _, batch := range diagnosticObjectList(rawBatches) {
			groupKey := strings.TrimSpace(fmtString(batch["group_key"]))
			if groupKey == "" {
				continue
			}
			batchKey := fmt.Sprintf("%d:%s:%s", row.ClusterID, row.ObservedAt.UTC().Format(time.RFC3339Nano), groupKey)
			if _, exists := batchKeys[batchKey]; exists {
				continue
			}
			batchKeys[batchKey] = struct{}{}
			for _, user := range diagnosticStringList(batch["users"]) {
				if userBatches[user] == nil {
					userBatches[user] = map[string]struct{}{}
				}
				userBatches[user][batchKey] = struct{}{}
			}
		}
	}
	theoreticalBatches = len(batchKeys)
	active := 0
	for _, row := range latestByIncident {
		incident := jsonObject(row.Data["incident_state"])
		if strings.EqualFold(fmtString(incident["state"]), "active") {
			active++
		}
	}
	avg := 0.0
	max := 0
	if len(userBatches) > 0 {
		for _, batches := range userBatches {
			count := len(batches)
			avg += float64(count)
			if count > max {
				max = count
			}
		}
		avg /= float64(len(userBatches))
	}
	return models.JSONB{
		"from":                               from,
		"to":                                 to,
		"critical_incident_count":            len(incidentIDs),
		"theoretical_notification_batches":   theoreticalBatches,
		"unique_affected_users":              len(affectedUsers),
		"average_notifications_per_user":     avg,
		"max_notifications_per_user":         max,
		"partial_data_count":                 partial,
		"query_failure_count":                queryFailure,
		"telemetry_node_count":               telemetryNodes,
		"blocked_node_count":                 blockedNodes,
		"audience_incomplete_count":          audienceIncomplete,
		"contributor_incomplete_count":       contributorIncomplete,
		"d2_closed_count":                    closed,
		"d2_reopened_count":                  reopened,
		"active_incident_count":              active,
		"slurm_oom_validation_count":         countValidationKindInWindow(validations, "slurm_out_of_memory", from, to),
		"probable_node_oom_validation_count": countValidationKindInWindow(validations, "probable_node_oom", from, to),
	}
}

func diagnosticObjectList(value any) []models.JSONB {
	result := []models.JSONB{}
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			result = append(result, jsonObject(item))
		}
	case []models.JSONB:
		result = append(result, typed...)
	}
	return result
}

func countValidationKind(items []models.JSONB, kind string) int {
	count := 0
	for _, item := range items {
		if fmtString(item["event_kind"]) == kind {
			count++
		}
	}
	return count
}

func countValidationKindInWindow(items []models.JSONB, kind string, from, to time.Time) int {
	count := 0
	for _, item := range items {
		if fmtString(item["event_kind"]) != kind {
			continue
		}
		at, ok := diagnosticTime(item["event_time"])
		if ok && !at.Before(from) && !at.After(to) {
			count++
		}
	}
	return count
}

func diagnosticTime(value any) (time.Time, bool) {
	switch typed := value.(type) {
	case time.Time:
		return typed.UTC(), true
	case string:
		parsed, err := time.Parse(time.RFC3339Nano, typed)
		return parsed.UTC(), err == nil
	default:
		return time.Time{}, false
	}
}

func fmtString(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(toString(value)), `"`), `"`))
}

func toString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case time.Time:
		return typed.UTC().Format(time.RFC3339Nano)
	default:
		return strings.TrimSpace(strings.ReplaceAll(strings.TrimSpace(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSpace(fmt.Sprint(value)), "}"), "{")), "\n", ""))
	}
}
