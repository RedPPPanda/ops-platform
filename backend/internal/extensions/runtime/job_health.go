package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/automation"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

// PostgresJobHealthDataSource is the platform adapter for the existing alert
// event and current-job read models. It performs all freshness and identity
// checks before a Provider sees a record.
type PostgresJobHealthDataSource struct {
	db *gorm.DB
}

func NewPostgresJobHealthDataSource(db *gorm.DB) *PostgresJobHealthDataSource {
	return &PostgresJobHealthDataSource{db: db}
}

// ObserveJobs is the common Observation-side read model for Job Health. It
// deliberately returns window evidence and source facts; threshold decisions
// remain in the public Rule Engine. Legacy AlertEvent reads remain in Query
// until the shadow comparison proves equivalence.
func (source *PostgresJobHealthDataSource) ObserveJobs(ctx context.Context, query extensions.JobHealthObservationQuery) (extensions.JobHealthObservationResult, error) {
	if source == nil || source.db == nil {
		return extensions.JobHealthObservationResult{}, fmt.Errorf("job health observation database is required")
	}
	now := query.SnapshotCutoff.UTC()
	if now.IsZero() {
		now = query.Now.UTC()
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	currentStateCutoff := query.CurrentStateCutoff.UTC()
	if currentStateCutoff.IsZero() {
		currentStateCutoff = now
	}
	maxAge := query.MaxAge
	if maxAge <= 0 {
		maxAge = 5 * time.Minute
	}
	idleWindow := query.IdleWindow
	if idleWindow <= 0 {
		idleWindow = 6 * time.Hour
	}
	minSamples := query.IdleMinSamples
	if minSamples <= 0 {
		minSamples = 60
	}
	coverageRatio := query.IdleCoverageRatio
	if coverageRatio <= 0 {
		coverageRatio = 0.8
	}
	if coverageRatio > 1 {
		coverageRatio /= 100
	}
	overloadedDuration := query.OverloadedDuration
	if overloadedDuration <= 0 {
		overloadedDuration = 30 * time.Minute
	}

	jobQuery := source.db.WithContext(ctx).Preload("Cluster").
		Where("active = ? AND terminal = ? AND upper(state) IN ?", true, false, []string{"RUNNING", "COMPLETING"})
	// JobCurrent is the mutable current-state read model. The legacy evaluator
	// can refresh it while it runs, so its safe visibility boundary is the
	// completed legacy run, not the historical sample cutoff. Historical rows
	// remain bounded by `now` below.
	jobQuery = jobQuery.Where("last_seen_at <= ?", currentStateCutoff)
	clusterCodes := trimStrings(query.ClusterCodes)
	if len(clusterCodes) > 0 {
		var clusters []models.Cluster
		if err := source.db.WithContext(ctx).Where("code IN ?", clusterCodes).Find(&clusters).Error; err != nil {
			return extensions.JobHealthObservationResult{}, err
		}
		ids := make([]uint, 0, len(clusters))
		for _, cluster := range clusters {
			ids = append(ids, cluster.ID)
		}
		if len(ids) == 0 {
			return extensions.JobHealthObservationResult{Stats: models.JSONB{"jobs": 0}, Quality: []extensions.DataQuality{{Status: extensions.DataQualityOK, Code: "no_clusters_matched"}}}, nil
		}
		jobQuery = jobQuery.Where("cluster_id IN ?", ids)
	}
	var jobs []models.JobCurrent
	if err := jobQuery.Order("cluster_id ASC, job_id ASC").Find(&jobs).Error; err != nil {
		return extensions.JobHealthObservationResult{}, err
	}

	result := extensions.JobHealthObservationResult{
		Stats: models.JSONB{"jobs": len(jobs), "candidate_objects": len(jobs), "records": 0, "evaluable_objects": 0, "partial": 0, "query_failure": 0, "stale_objects": 0},
	}
	for _, job := range jobs {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		identity := jobmonitoring.CanonicalJobIdentity(job.JobID, mergeJobIdentityValues(job.Labels, job.Values))
		if identity.DisplayJobID == "" || job.ClusterID == 0 {
			result.Stats["partial"] = extensionInt(result.Stats["partial"]) + 1
			continue
		}
		rows, queryErr := source.loadJobHealthSamples(ctx, job, identity, now.Add(-idleWindow), now)
		if queryErr != nil {
			result.Stats["query_failure"] = extensionInt(result.Stats["query_failure"]) + 1
			result.Quality = append(result.Quality, extensions.DataQuality{Status: extensions.DataQualityPartial, Code: "job_history_query_failed", Scope: jobQualityScope(job, identity), Message: queryErr.Error()})
			continue
		}
		record := buildJobHealthObservationRecord(job, identity, rows, now, idleWindow, minSamples, coverageRatio, overloadedDuration)
		if jobCurrentIsStale(job, now, maxAge) {
			record.StateQuality = extensions.DataQuality{Status: extensions.DataQualityStale, Code: "job_current_stale", Scope: jobQualityScope(job, identity)}
			record.Quality = combineJobHealthQuality(record.ResourceQuality, record.StateQuality, record.IdleQuality, record.HealthQuality)
			result.Stats["stale_objects"] = extensionInt(result.Stats["stale_objects"]) + 1
		}
		if record.Quality.Status != extensions.DataQualityOK || record.IdleQuality.Status != extensions.DataQualityOK || record.HealthQuality.Status != extensions.DataQualityOK {
			result.Stats["partial"] = extensionInt(result.Stats["partial"]) + 1
			result.Quality = append(result.Quality, extensions.DataQuality{Status: extensions.DataQualityPartial, Code: "job_health_observation_partial", Scope: jobQualityScope(job, identity)})
		}
		if record.Quality.Status == extensions.DataQualityOK || record.IdleQuality.Status == extensions.DataQualityOK || record.HealthQuality.Status == extensions.DataQualityOK {
			result.Stats["evaluable_objects"] = extensionInt(result.Stats["evaluable_objects"]) + 1
		}
		result.Records = append(result.Records, record)
	}
	result.Stats["records"] = len(result.Records)
	if len(result.Quality) == 0 {
		result.Quality = []extensions.DataQuality{{Status: extensions.DataQualityOK, Scope: models.JSONB{"max_data_age_seconds": int(maxAge / time.Second)}}}
	}
	return result, nil
}

func (source *PostgresJobHealthDataSource) loadJobHealthSamples(ctx context.Context, job models.JobCurrent, identity jobmonitoring.JobIdentity, cutoff, upperBound time.Time) ([]models.JobHistorySample, error) {
	ids := uniqueStrings(identity.DisplayJobID, job.JobID, identity.InternalJobID)
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []models.JobHistorySample
	err := source.db.WithContext(ctx).
		Where(`cluster_id = ? AND (job_id IN ? OR labels->>'array_display_id' IN ? OR values->>'array_display_id' IN ? OR labels->>'internal_job_id' IN ? OR values->>'internal_job_id' IN ?) AND upper(state) IN ? AND observed_at >= ? AND observed_at <= ? AND created_at <= ?`, job.ClusterID, ids, ids, ids, ids, ids, []string{"RUNNING", "COMPLETING"}, cutoff, upperBound, upperBound).
		Where("values->>'data_quality' = ? AND values->>'data_quality.cpu' IN ? AND values->>'data_quality.memory' IN ? AND values->>'data_quality.processes' IN ?", "ok", []string{"observed", "observed_zero"}, []string{"observed", "observed_zero"}, []string{"observed", "observed_zero"}).
		Order("observed_at ASC, id ASC").Find(&rows).Error
	if err != nil {
		return nil, err
	}
	filtered := rows[:0]
	for _, row := range rows {
		rowIdentity := jobmonitoring.CanonicalJobIdentity(row.JobID, mergeJobIdentityValues(row.Labels, row.Values))
		if rowIdentity.DisplayJobID == identity.DisplayJobID || row.JobID == job.JobID {
			filtered = append(filtered, row)
		}
	}
	return filtered, nil
}

func buildJobHealthObservationRecord(job models.JobCurrent, identity jobmonitoring.JobIdentity, rows []models.JobHistorySample, now time.Time, idleWindow time.Duration, minSamples int, coverageRatio float64, overloadedDuration time.Duration) extensions.JobHealthObservationRecord {
	resourceQuality := currentJobResourceQuality(job)
	stateQuality := currentJobStateQuality(job)
	record := extensions.JobHealthObservationRecord{
		Job: job, ClusterCode: job.Cluster.Code, DisplayJobID: identity.DisplayJobID, InternalJobID: identity.InternalJobID,
		ArrayDisplayID: identity.ArrayDisplayID, ArrayJobID: identity.ArrayJobID, ArrayTaskID: identity.ArrayTaskID,
		JobState: strings.ToUpper(strings.TrimSpace(job.State)), CPUUsageCores: job.CPU, MemoryBytes: job.Memory,
		ProcessCount: job.Processes, HealthStatus: strings.ToLower(strings.TrimSpace(job.Health)), SourceTimestamp: job.LastObservedAt,
		ResourceQuality: resourceQuality, StateQuality: stateQuality,
		Quality: combineJobHealthQuality(resourceQuality, stateQuality), IdleQuality: extensions.DataQuality{Status: extensions.DataQualityPartial, Code: "idle_window_missing"},
		HealthQuality: extensions.DataQuality{Status: extensions.DataQualityOK},
	}
	if record.SourceTimestamp.IsZero() {
		record.SourceTimestamp = now
	}
	if record.HealthStatus == "" {
		record.HealthStatus = "unknown"
	}
	if len(rows) > 0 {
		last := rows[len(rows)-1].ObservedAt
		if last.After(record.SourceTimestamp) {
			record.SourceTimestamp = last
		}
	}

	if len(rows) >= minSamples {
		idleCount := 0
		first, last := rows[0].ObservedAt, rows[len(rows)-1].ObservedAt
		for _, row := range rows {
			if strings.EqualFold(strings.TrimSpace(row.Health), "idle") {
				idleCount++
			}
		}
		coverageSeconds := last.Sub(first).Seconds()
		record.IdleSampleCount = len(rows)
		record.IdleCoverageSeconds = coverageSeconds
		record.IdleFirstObservedAt = first
		record.IdleLastObservedAt = last
		ratio := float64(idleCount) / float64(len(rows))
		record.IdleRatio = &ratio
		if coverageSeconds >= idleWindow.Seconds()*coverageRatio {
			record.IdleQuality = extensions.DataQuality{Status: extensions.DataQualityOK}
		}
	}
	if record.IdleRatio == nil {
		record.IdleQuality = extensions.DataQuality{Status: extensions.DataQualityPartial, Code: "idle_window_insufficient_history"}
	}

	if strings.EqualFold(record.HealthStatus, "overloaded") {
		start := time.Time{}
		end := time.Time{}
		previous := time.Time{}
		for index := len(rows) - 1; index >= 0; index-- {
			row := rows[index]
			if !strings.EqualFold(strings.TrimSpace(row.Health), "overloaded") {
				break
			}
			if !previous.IsZero() && previous.Sub(row.ObservedAt) > 5*time.Minute {
				break
			}
			// Walk backwards from the window end. Keep the newest sample as
			// the duration end; only the start moves as older contiguous
			// samples are accepted. The separate previous timestamp is used
			// for the gap check; comparing every older row with the end would
			// incorrectly truncate a valid long continuous window.
			if end.IsZero() {
				end = row.ObservedAt
			}
			previous = row.ObservedAt
			start = row.ObservedAt
		}
		if !start.IsZero() && !end.IsZero() {
			duration := end.Sub(start).Seconds()
			record.OverloadedDurationSec = &duration
			if duration >= overloadedDuration.Seconds() {
				record.HealthQuality = extensions.DataQuality{Status: extensions.DataQualityOK}
			} else {
				record.HealthQuality = extensions.DataQuality{Status: extensions.DataQualityPartial, Code: "overloaded_duration_incomplete"}
			}
		} else {
			record.HealthQuality = extensions.DataQuality{Status: extensions.DataQualityPartial, Code: "overloaded_history_missing"}
		}
	} else {
		zero := 0.0
		record.OverloadedDurationSec = &zero
	}
	jobScope := jobQualityScope(job, identity)
	record.ResourceQuality = withJobHealthQualityScope(record.ResourceQuality, jobScope)
	record.StateQuality = withJobHealthQualityScope(record.StateQuality, jobScope)
	record.IdleQuality = withJobHealthQualityScope(record.IdleQuality, jobScope)
	record.HealthQuality = withJobHealthQualityScope(record.HealthQuality, jobScope)
	record.Quality = combineJobHealthQuality(record.ResourceQuality, record.StateQuality, record.IdleQuality, record.HealthQuality)
	return record
}

func currentJobResourceQuality(job models.JobCurrent) extensions.DataQuality {
	// The archive/current pipeline records the source values in JSONB. Typed
	// zero fields alone are not sufficient evidence that a zero was observed;
	// absent source keys therefore remain non-evaluable.
	keys := []struct {
		name    string
		aliases []string
	}{
		{name: "cpu", aliases: []string{"job.cpu_usage_cores", "cpu_usage_cores", "cpu"}},
		{name: "memory", aliases: []string{"job.memory_bytes", "memory_bytes", "memory"}},
		{name: "processes", aliases: []string{"job.processes", "processes"}},
	}
	missing := make([]string, 0, len(keys))
	for _, item := range keys {
		if explicit, ok := job.Values["data_quality."+item.name]; ok {
			status := strings.TrimSpace(fmt.Sprint(explicit))
			if status != "observed" && status != "observed_zero" {
				missing = append(missing, item.name)
			}
			continue
		}
		if !jobValuePresent(job.Values, item.aliases...) {
			missing = append(missing, item.name)
		}
	}
	for _, item := range []struct {
		name  string
		valid map[string]struct{}
	}{
		{name: "identity", valid: map[string]struct{}{"resolved": {}, "observed": {}}},
		{name: "node_coverage", valid: map[string]struct{}{"complete": {}, "not_applicable": {}}},
		{name: "allocation", valid: map[string]struct{}{"valid": {}, "observed": {}}},
	} {
		if raw, ok := job.Values["data_quality."+item.name]; ok {
			status := strings.TrimSpace(fmt.Sprint(raw))
			if _, valid := item.valid[status]; !valid {
				missing = append(missing, item.name)
			}
		}
	}
	if len(missing) > 0 {
		return extensions.DataQuality{Status: extensions.DataQualityPartial, Code: "current_resource_missing", Scope: models.JSONB{"missing": missing}}
	}
	return extensions.DataQuality{Status: extensions.DataQualityOK}
}

func currentJobStateQuality(job models.JobCurrent) extensions.DataQuality {
	if job.ClusterID == 0 || strings.TrimSpace(job.State) == "" || job.LastSeenAt.IsZero() {
		return extensions.DataQuality{Status: extensions.DataQualityPartial, Code: "current_state_incomplete", Scope: jobHealthQualityScope(job)}
	}
	return extensions.DataQuality{Status: extensions.DataQualityOK}
}

func combineJobHealthQuality(values ...extensions.DataQuality) extensions.DataQuality {
	for _, value := range values {
		if value.Status != "" && value.Status != extensions.DataQualityOK {
			return value
		}
	}
	return extensions.DataQuality{Status: extensions.DataQualityOK}
}

func jobValuePresent(values models.JSONB, keys ...string) bool {
	for _, key := range keys {
		value, ok := values[key]
		if !ok || value == nil {
			continue
		}
		if text := strings.TrimSpace(fmt.Sprint(value)); text != "" && text != "<nil>" && text != "null" {
			return true
		}
	}
	return false
}

func jobQualityScope(job models.JobCurrent, identity jobmonitoring.JobIdentity) models.JSONB {
	return models.JSONB{"cluster_id": job.ClusterID, "cluster_code": job.Cluster.Code, "job_id": identity.DisplayJobID}
}

func jobHealthQualityScope(job models.JobCurrent) models.JSONB {
	identity := jobmonitoring.CanonicalJobIdentity(job.JobID, mergeJobIdentityValues(job.Labels, job.Values))
	return jobQualityScope(job, identity)
}

func withJobHealthQualityScope(quality extensions.DataQuality, scope models.JSONB) extensions.DataQuality {
	if strings.TrimSpace(quality.Status) == "" || strings.EqualFold(strings.TrimSpace(quality.Status), extensions.DataQualityOK) {
		return quality
	}
	merged := models.JSONB{}
	for key, value := range scope {
		merged[key] = value
	}
	for key, value := range quality.Scope {
		merged[key] = value
	}
	quality.Scope = merged
	return quality
}

func extensionInt(raw any) int {
	switch value := raw.(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	default:
		return 0
	}
}

func uniqueStrings(values ...string) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func (source *PostgresJobHealthDataSource) Query(ctx context.Context, query extensions.JobHealthQuery) (extensions.JobHealthQueryResult, error) {
	if source == nil || source.db == nil {
		return extensions.JobHealthQueryResult{}, fmt.Errorf("job health data source database is required")
	}
	now := query.SnapshotCutoff.UTC()
	if now.IsZero() {
		now = query.Now.UTC()
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	maxAge := query.MaxAge
	if maxAge <= 0 {
		maxAge = 5 * time.Minute
	}
	ruleKeys := trimStrings(query.RuleKeys)
	var rules []models.AlertRule
	ruleQuery := source.db.WithContext(ctx).Where("enabled = ?", true)
	if len(ruleKeys) > 0 {
		ruleQuery = ruleQuery.Where("key IN ? OR definition_key IN ?", ruleKeys, ruleKeys)
	}
	if err := ruleQuery.Find(&rules).Error; err != nil {
		return extensions.JobHealthQueryResult{}, err
	}
	if len(rules) == 0 {
		return extensions.JobHealthQueryResult{
			Quality: []extensions.DataQuality{{Status: "partial", Code: "rules_not_found", Message: "no enabled job-health rules matched the extension configuration"}},
		}, nil
	}
	ruleIDs := make([]uint, 0, len(rules))
	ruleByID := make(map[uint]models.AlertRule, len(rules))
	for _, rule := range rules {
		ruleIDs = append(ruleIDs, rule.ID)
		ruleByID[rule.ID] = rule
	}
	eventQuery := source.db.WithContext(ctx).Where("alert_rule_id IN ? AND status = ?", ruleIDs, "firing")
	clusterCodes := trimStrings(query.ClusterCodes)
	if len(clusterCodes) > 0 {
		var clusters []models.Cluster
		if err := source.db.WithContext(ctx).Where("code IN ?", clusterCodes).Find(&clusters).Error; err != nil {
			return extensions.JobHealthQueryResult{}, err
		}
		clusterIDs := make([]uint, 0, len(clusters))
		for _, cluster := range clusters {
			clusterIDs = append(clusterIDs, cluster.ID)
		}
		if len(clusterIDs) == 0 {
			return extensions.JobHealthQueryResult{Stats: models.JSONB{"events": 0, "records": 0, "skipped": 0}, Quality: []extensions.DataQuality{{Status: "ok", Code: "no_clusters_matched"}}}, nil
		}
		eventQuery = eventQuery.Where("cluster_id IN ?", clusterIDs)
	}
	var events []models.AlertEvent
	if err := eventQuery.Order("cluster_id ASC, id ASC").Find(&events).Error; err != nil {
		return extensions.JobHealthQueryResult{}, err
	}
	// AlertEvent is a mutable current-state row. Restrict the legacy side to
	// the same evaluation snapshot as the Observation side: an event fired
	// after the cutoff must not enter this comparison merely because it is
	// already visible as status=firing when the query runs. LastFiredAt is the
	// event/rule timestamp; UpdatedAt is only the fallback for old rows that do
	// not have it. This is deliberately not compared with a metric
	// source_timestamp later in the shadow engine.
	visibleEvents := events[:0]
	for _, event := range events {
		if alertEventVisibleAt(event, now) {
			visibleEvents = append(visibleEvents, event)
		}
	}
	events = visibleEvents
	jobsByKey, err := source.loadCurrentJobs(ctx, events, query.CurrentStateCutoff)
	if err != nil {
		return extensions.JobHealthQueryResult{}, err
	}
	result := extensions.JobHealthQueryResult{
		Stats: models.JSONB{"events": len(events), "records": 0, "skipped": 0},
	}
	skipped := 0
	for _, event := range events {
		jobID := stableJobID(event)
		job, found := jobsByKey[jobHealthIdentity(event.ClusterID, jobID)]
		if jobID == "" || !found || !eligibleRunningJobState(job) {
			skipped++
			// Keep a skipped legacy event local to the object that caused it.
			// The old aggregate `job_context_unavailable` record had no scope,
			// so one stale/missing event was incorrectly promoted to a
			// cluster-wide quality blocker. A missing identity is the only case
			// that remains intentionally cluster-scoped: without an object key
			// there is no safe object to isolate.
			scope := models.JSONB{"cluster_id": event.ClusterID}
			code := "legacy_job_identity_missing"
			if jobID != "" {
				scope["job_id"] = jobID
				code = "legacy_job_context_unavailable"
				if found {
					code = "legacy_job_not_evaluable"
				}
			}
			result.Quality = append(result.Quality, extensions.DataQuality{
				Status:  "partial",
				Code:    code,
				Scope:   scope,
				Message: "legacy firing event has no evaluable current Job context",
			})
			continue
		}
		quality := currentJobEvaluationQuality(job, now, maxAge)
		observedAt := event.LastFiredAt
		if observedAt.IsZero() {
			observedAt = event.UpdatedAt
		}
		if observedAt.IsZero() {
			observedAt = now
		}
		result.Records = append(result.Records, extensions.JobHealthAlertRecord{Rule: ruleByID[event.AlertRuleID], Event: event, Job: job, JobID: jobID, ObservedAt: observedAt, Quality: quality})
	}
	result.Stats["skipped"] = skipped
	result.Stats["records"] = len(result.Records)
	if skipped == 0 {
		result.Quality = append(result.Quality, extensions.DataQuality{Status: "ok", Scope: models.JSONB{"max_data_age_seconds": int(maxAge / time.Second)}})
	}
	return result, nil
}

func (source *PostgresJobHealthDataSource) loadCurrentJobs(ctx context.Context, events []models.AlertEvent, currentStateCutoff time.Time) (map[string]models.JobCurrent, error) {
	if len(events) == 0 {
		return map[string]models.JobCurrent{}, nil
	}
	clusterIDs := make([]uint, 0)
	jobIDs := make([]string, 0)
	seen := map[uint]struct{}{}
	seenJobIDs := map[string]struct{}{}
	for _, event := range events {
		if _, exists := seen[event.ClusterID]; exists {
			// Keep collecting stable job IDs even when another event already
			// established this cluster in the query scope.
		} else {
			seen[event.ClusterID] = struct{}{}
			clusterIDs = append(clusterIDs, event.ClusterID)
		}
		identity := canonicalEventJobIdentity(event)
		for _, jobID := range []string{identity.DisplayJobID, identity.InternalJobID} {
			jobID = strings.TrimSpace(jobID)
			if jobID == "" {
				continue
			}
			if _, exists := seenJobIDs[jobID]; exists {
				continue
			}
			seenJobIDs[jobID] = struct{}{}
			jobIDs = append(jobIDs, jobID)
		}
	}
	if len(jobIDs) == 0 {
		return map[string]models.JobCurrent{}, nil
	}
	var jobs []models.JobCurrent
	query := source.db.WithContext(ctx).Preload("Cluster").Where(`cluster_id IN ? AND (job_id IN ? OR labels->>'array_display_id' IN ? OR values->>'array_display_id' IN ? OR labels->>'internal_job_id' IN ? OR values->>'internal_job_id' IN ?)`, clusterIDs, jobIDs, jobIDs, jobIDs, jobIDs, jobIDs)
	if !currentStateCutoff.IsZero() {
		// JobCurrent is mutable. A row refreshed after the legacy evaluation
		// completed cannot be known to have been available to the legacy query;
		// the completed-run boundary is the smallest safe common read boundary.
		query = query.Where("last_seen_at <= ?", currentStateCutoff.UTC())
	}
	if err := query.Find(&jobs).Error; err != nil {
		return nil, err
	}
	result := make(map[string]models.JobCurrent, len(jobs))
	for _, job := range jobs {
		identity := jobmonitoring.CanonicalJobIdentity(job.JobID, mergeJobIdentityValues(job.Labels, job.Values))
		result[jobHealthIdentity(job.ClusterID, identity.DisplayJobID)] = job
		result[jobHealthIdentity(job.ClusterID, job.JobID)] = job
		if identity.InternalJobID != "" {
			result[jobHealthIdentity(job.ClusterID, identity.InternalJobID)] = job
		}
	}
	return result, nil
}

func alertEventVisibleAt(event models.AlertEvent, cutoff time.Time) bool {
	if cutoff.IsZero() {
		return true
	}
	anchor := event.LastFiredAt
	if anchor.IsZero() {
		anchor = event.UpdatedAt
	}
	return anchor.IsZero() || !anchor.After(cutoff.UTC())
}

// PostgresJobHealthNotificationFormatter contains the platform-owned content
// and grouping adapter for the former automation workflow.
type PostgresJobHealthNotificationFormatter struct {
	db *gorm.DB
}

func NewPostgresJobHealthNotificationFormatter(db *gorm.DB) *PostgresJobHealthNotificationFormatter {
	return &PostgresJobHealthNotificationFormatter{db: db}
}

func (formatter *PostgresJobHealthNotificationFormatter) Format(ctx context.Context, request extensions.EvaluationRequest, findings []extensions.Finding) ([]extensions.NotificationRequest, error) {
	if formatter == nil || formatter.db == nil {
		return nil, fmt.Errorf("job health notification formatter database is required")
	}
	if len(findings) == 0 {
		return nil, nil
	}
	notification := jsonObject(request.Config["notification"])
	channelKey := firstNonEmpty(strings.TrimSpace(fmt.Sprint(notification["channel_key"])))
	if channelKey == "" || channelKey == "<nil>" {
		return nil, fmt.Errorf("job health notification channel_key is required")
	}
	contentType := firstNonEmpty(strings.TrimSpace(fmt.Sprint(notification["content_type"])), "text/plain; charset=UTF-8")
	subject := firstNonEmpty(strings.TrimSpace(fmt.Sprint(notification["subject"])), "作业资源使用提醒")
	// Use the same snapshot boundary as the evaluation. The formatter is part
	// of the shadow comparison, so it must not perform a second, later
	// "current job" read and accidentally lose the object that was visible to
	// the evaluation.
	jobByKey, err := formatter.loadCurrentJobsForFindings(ctx, request.Snapshot, findings)
	if err != nil {
		return nil, err
	}
	groups := map[string][]automation.JobHealthNotificationItem{}
	findingByGroup := map[string][]string{}
	for _, finding := range findings {
		job, ok := jobByKey[jobHealthIdentity(finding.Identity.ClusterID, finding.Identity.ObjectKey)]
		if !ok || strings.TrimSpace(job.User) == "" {
			return nil, fmt.Errorf("job health job context disappeared for %s", finding.DedupKey)
		}
		observedAt := finding.ObservedAt
		if raw := jsonObject(finding.Evidence)["observed_at"]; raw != nil {
			if parsed, parseErr := parseTimeValue(raw); parseErr == nil {
				observedAt = parsed
			}
		}
		item, buildErr := automation.BuildJobHealthNotificationItem(formatter.db, job, finding.RuleKey, observedAt, request.Now, finding.DedupKey)
		if buildErr != nil {
			return nil, buildErr
		}
		groupKey := fmt.Sprintf("%d:%s", finding.Identity.ClusterID, strings.ToLower(strings.TrimSpace(job.User)))
		groups[groupKey] = append(groups[groupKey], item)
		findingByGroup[groupKey] = append(findingByGroup[groupKey], finding.DedupKey)
	}
	groupKeys := make([]string, 0, len(groups))
	for key := range groups {
		groupKeys = append(groupKeys, key)
	}
	sort.Strings(groupKeys)
	policy := extensions.NotificationPolicyFromConfig(request.Config)
	result := make([]extensions.NotificationRequest, 0, len(groupKeys))
	for _, groupKey := range groupKeys {
		items := groups[groupKey]
		sort.SliceStable(items, func(i, j int) bool { return items[i].JobID < items[j].JobID })
		keys := append([]string(nil), findingByGroup[groupKey]...)
		sort.Strings(keys)
		groupDigest := sha256.Sum256([]byte(strings.Join(keys, "\x00")))
		formattedSubject, content, images := automation.BuildJobHealthNotification(items, subject, contentType)
		inlineImages := make([]extensions.NotificationInlineImage, 0, len(images))
		for _, image := range images {
			inlineImages = append(inlineImages, extensions.NotificationInlineImage{ContentID: image.ContentID, Filename: image.Filename, MimeType: image.MimeType, Data: image.Data})
		}
		parts := strings.SplitN(groupKey, ":", 2)
		clusterID, user := parts[0], parts[1]
		result = append(result, extensions.NotificationRequest{
			ExtensionKey:          request.ExtensionKey,
			RuleKey:               "job-health",
			GroupKey:              groupKey,
			IdempotencyKey:        fmt.Sprintf("job-health-alert:v1:group:%s:%s", clusterID, hex.EncodeToString(groupDigest[:])),
			FindingKeys:           keys,
			Recipients:            []extensions.RecipientRef{{Type: "user", Key: user}},
			Subject:               formattedSubject,
			Content:               content,
			ContentType:           contentType,
			RepeatIntervalSeconds: int(policy.Cooldown / time.Second),
			InlineImages:          inlineImages,
			Metadata: models.JSONB{
				"channel_key": channelKey, "email_connector_key": strings.TrimSpace(fmt.Sprint(notification["email_connector_key"])),
				"cluster_id": clusterID, "user": user,
			},
		})
	}
	return result, nil
}

func (formatter *PostgresJobHealthNotificationFormatter) loadCurrentJobsForFindings(ctx context.Context, snapshot extensions.EvaluationSnapshot, findings []extensions.Finding) (map[string]models.JobCurrent, error) {
	clusterIDs := map[uint]struct{}{}
	jobIDs := map[string]struct{}{}
	result := map[string]models.JobCurrent{}
	for _, finding := range findings {
		clusterIDs[finding.Identity.ClusterID] = struct{}{}
		jobIDs[finding.Identity.ObjectKey] = struct{}{}
		if job, ok := jobContextFromFinding(finding); ok {
			addJobCurrentAliases(result, job)
			// Shadow notifications join by the descriptor-derived object key;
			// retain that alias for the formatter lookup as well.
			result[jobHealthIdentity(finding.Identity.ClusterID, finding.Identity.ObjectKey)] = job
		}
		// A shadow Finding uses the descriptor-derived object identity as its
		// join key. That is intentionally not the legacy JobCurrent key. Keep
		// the canonical display/internal identifiers in evidence so the
		// formatter can resolve the same snapshot without treating the digest as
		// a Slurm job id.
		for _, key := range []string{"job_id", "display_job_id", "internal_job_id", "array_display_id"} {
			if value := strings.TrimSpace(fmt.Sprint(jsonObject(finding.Evidence)[key])); value != "" && value != "<nil>" && value != "null" {
				jobIDs[value] = struct{}{}
			}
		}
	}
	clusters := make([]uint, 0, len(clusterIDs))
	for clusterID := range clusterIDs {
		clusters = append(clusters, clusterID)
	}
	ids := make([]string, 0, len(jobIDs))
	for jobID := range jobIDs {
		ids = append(ids, jobID)
	}
	query := formatter.db.WithContext(ctx).Preload("Cluster").Where(`cluster_id IN ? AND (job_id IN ? OR labels->>'array_display_id' IN ? OR values->>'array_display_id' IN ? OR labels->>'internal_job_id' IN ? OR values->>'internal_job_id' IN ?)`, clusters, ids, ids, ids, ids, ids)
	currentStateCutoff := snapshot.CurrentStateCutoff
	if currentStateCutoff.IsZero() {
		currentStateCutoff = snapshot.SnapshotCutoff
	}
	if !currentStateCutoff.IsZero() {
		query = query.Where("last_seen_at <= ?", currentStateCutoff.UTC())
	}
	var jobs []models.JobCurrent
	if err := query.Find(&jobs).Error; err != nil {
		return nil, err
	}
	for _, job := range jobs {
		// Prefer the immutable context captured by the evaluation. A later
		// current-row refresh must not replace the snapshot used for planning.
		for _, key := range jobCurrentAliases(job) {
			if _, exists := result[key]; !exists {
				result[key] = job
			}
		}
	}
	// A public Shadow Finding uses the stable descriptor object key, while the
	// database row is indexed by the canonical/display or internal Slurm job
	// id. Once the same snapshot row has been resolved through the evidence
	// aliases, bind it to the descriptor key too. Without this bridge the
	// formatter would find the JobCurrent row but still report that the shadow
	// object context disappeared.
	for _, finding := range findings {
		objectKey := jobHealthIdentity(finding.Identity.ClusterID, finding.Identity.ObjectKey)
		if _, exists := result[objectKey]; exists {
			continue
		}
		for _, key := range []string{"job_id", "display_job_id", "internal_job_id", "array_display_id"} {
			value := strings.TrimSpace(fmt.Sprint(jsonObject(finding.Evidence)[key]))
			if value == "" || value == "<nil>" || value == "null" {
				continue
			}
			if job, ok := result[jobHealthIdentity(finding.Identity.ClusterID, value)]; ok {
				result[objectKey] = job
				break
			}
		}
		if _, exists := result[objectKey]; !exists {
			if job, ok := pureLegacyJobCurrentFromFinding(finding); ok {
				// A pure legacy shadow finding is projected from the same
				// observation snapshot as the extension side. If the mutable
				// job_current row was refreshed after that snapshot, use only
				// the immutable identity/context carried by the finding for
				// notification-plan formatting. This is read-only shadow data;
				// it must not be used to dispatch a notification.
				result[objectKey] = job
			}
		}
	}
	return result, nil
}

func pureLegacyJobCurrentFromFinding(finding extensions.Finding) (models.JobCurrent, bool) {
	evidence := jsonObject(finding.Evidence)
	if strings.TrimSpace(fmt.Sprint(evidence["legacy_reference_source"])) != "current_observations" {
		return models.JobCurrent{}, false
	}
	jobID := firstNonEmpty(
		strings.TrimSpace(fmt.Sprint(evidence["display_job_id"])),
		strings.TrimSpace(fmt.Sprint(evidence["job_id"])),
		finding.Identity.ObjectKey,
	)
	user := firstNonEmpty(
		strings.TrimSpace(fmt.Sprint(evidence["user"])),
		finding.Identity.SubjectKey,
	)
	if finding.Identity.ClusterID == 0 || jobID == "" || user == "" || user == "<nil>" {
		return models.JobCurrent{}, false
	}
	job := models.JobCurrent{
		ClusterID: finding.Identity.ClusterID,
		JobID:     jobID,
		User:      user,
		JobName:   strings.TrimSpace(fmt.Sprint(evidence["job_name"])),
		Partition: strings.TrimSpace(fmt.Sprint(evidence["partition"])),
		State:     firstNonEmpty(strings.TrimSpace(fmt.Sprint(evidence["state"])), "RUNNING"),
		Active:    true,
		Terminal:  false,
		Cluster: models.Cluster{
			ID:   finding.Identity.ClusterID,
			Code: strings.TrimSpace(fmt.Sprint(evidence["cluster_code"])),
		},
	}
	if !finding.ObservedAt.IsZero() {
		job.LastSeenAt = finding.ObservedAt
		job.LastObservedAt = finding.ObservedAt
	}
	return job, true
}

func jobContextFromFinding(finding extensions.Finding) (models.JobCurrent, bool) {
	raw := jsonObject(finding.Evidence)["job_context"]
	if raw == nil {
		return models.JobCurrent{}, false
	}
	if job, ok := raw.(models.JobCurrent); ok && job.JobID != "" {
		return job, true
	}
	payload, err := json.Marshal(raw)
	if err != nil {
		return models.JobCurrent{}, false
	}
	var job models.JobCurrent
	if err := json.Unmarshal(payload, &job); err != nil || strings.TrimSpace(job.JobID) == "" {
		return models.JobCurrent{}, false
	}
	return job, true
}

func jobCurrentAliases(job models.JobCurrent) []string {
	identity := jobmonitoring.CanonicalJobIdentity(job.JobID, mergeJobIdentityValues(job.Labels, job.Values))
	keys := []string{jobHealthIdentity(job.ClusterID, identity.DisplayJobID), jobHealthIdentity(job.ClusterID, job.JobID)}
	if identity.InternalJobID != "" {
		keys = append(keys, jobHealthIdentity(job.ClusterID, identity.InternalJobID))
	}
	return uniqueStrings(keys...)
}

func addJobCurrentAliases(target map[string]models.JobCurrent, job models.JobCurrent) {
	for _, key := range jobCurrentAliases(job) {
		target[key] = job
	}
}

func stableJobID(event models.AlertEvent) string {
	return canonicalEventJobIdentity(event).DisplayJobID
}

func canonicalEventJobIdentity(event models.AlertEvent) jobmonitoring.JobIdentity {
	return jobmonitoring.CanonicalJobIdentity("", event.Labels)
}

func mergeJobIdentityValues(left, right models.JSONB) models.JSONB {
	result := models.JSONB{}
	for key, value := range left {
		result[key] = value
	}
	for key, value := range right {
		result[key] = value
	}
	return result
}

func eligibleRunningJobState(job models.JobCurrent) bool {
	return job.Active && !job.Terminal && strings.EqualFold(strings.TrimSpace(job.State), "RUNNING") && strings.TrimSpace(job.User) != ""
}

// eligibleRunningJob is retained for callers/tests that need the old
// freshness-aware predicate. The read path now keeps stale objects in the
// snapshot and marks them stale instead of dropping them.
func eligibleRunningJob(job models.JobCurrent, now time.Time, maxAge time.Duration) bool {
	return eligibleRunningJobState(job) && !jobCurrentIsStale(job, now, maxAge)
}

func currentJobEvaluationQuality(job models.JobCurrent, now time.Time, maxAge time.Duration) extensions.DataQuality {
	quality := withJobHealthQualityScope(currentJobResourceQuality(job), jobHealthQualityScope(job))
	if quality.Status != extensions.DataQualityOK {
		return quality
	}
	if job.LastSeenAt.IsZero() {
		return extensions.DataQuality{Status: extensions.DataQualityStale, Code: "job_current_stale", Scope: jobHealthQualityScope(job)}
	}
	if jobCurrentIsStale(job, now, maxAge) {
		return extensions.DataQuality{Status: extensions.DataQualityStale, Code: "job_current_stale", Scope: models.JSONB{"last_seen_at": job.LastSeenAt.UTC(), "cluster_id": job.ClusterID, "job_id": jobHealthQualityScope(job)["job_id"]}}
	}
	return extensions.DataQuality{Status: extensions.DataQualityOK}
}

// jobCurrentIsStale keeps the evaluation snapshot fail-closed. A current row
// written after snapshot cutoff is not visible to this evaluation, just like a
// row older than maxAge; it remains an object for diagnostics but cannot drive
// a finding. This prevents legacy and public reads from using different time
// slices when the current-job updater runs during an evaluation.
func jobCurrentIsStale(job models.JobCurrent, now time.Time, maxAge time.Duration) bool {
	if job.LastSeenAt.IsZero() {
		return true
	}
	lastSeen := job.LastSeenAt.UTC()
	if lastSeen.After(now.UTC()) {
		return true
	}
	return maxAge > 0 && now.UTC().Sub(lastSeen) > maxAge
}

func jobHealthIdentity(clusterID uint, jobID string) string {
	return jobmonitoring.JobIdentityKey(clusterID, jobID)
}

func jsonObject(raw any) models.JSONB {
	switch typed := raw.(type) {
	case models.JSONB:
		return typed
	case map[string]any:
		return models.JSONB(typed)
	default:
		return models.JSONB{}
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" && value != "<nil>" {
			return value
		}
	}
	return ""
}

func parseTimeValue(raw any) (time.Time, error) {
	switch typed := raw.(type) {
	case time.Time:
		return typed, nil
	case string:
		return time.Parse(time.RFC3339Nano, strings.TrimSpace(typed))
	default:
		return time.Time{}, fmt.Errorf("unsupported time value %T", raw)
	}
}

func trimStrings(values []string) []string {
	result := make([]string, 0, len(values))
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
