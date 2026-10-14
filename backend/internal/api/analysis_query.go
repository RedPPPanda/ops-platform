package api

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

const analysisUserCoverageReasonsQueryTimeout = 10 * time.Second

type analysisDataset struct {
	Model      any
	TimeField  string
	GroupBy    map[string]string
	Metrics    map[string]string
	Filters    map[string]string
	ClusterCol string
	ActiveOnly bool
}

func analysisDatasets() map[string]analysisDataset {
	return map[string]analysisDataset{
		"job_current": {
			Model:      &models.JobCurrent{},
			TimeField:  "last_seen_at",
			ClusterCol: "cluster_id",
			GroupBy: map[string]string{
				"job_id":    "job_id",
				"user":      "COALESCE(NULLIF(values->>'job.user', ''), NULLIF(labels->>'user', ''), NULLIF(\"user\", ''), '-')",
				"state":     "state",
				"partition": "partition",
				"health":    "health",
				"reason":    "reason",
				"program":   analysisProgramGroupExpression("job_currents", false),
			},
			Metrics: map[string]string{
				"job_id":        "job_id",
				"cpu":           "cpu",
				"allocated_cpu": "allocated_cpu",
				"memory":        "memory",
				"read_bps":      "read_bps",
				"write_bps":     "write_bps",
				"processes":     "processes",
				"allocated_gpu": "allocated_gpu",
				"gpu_memory":    "gpu_memory",
				"gpu_processes": "gpu_processes",
				"queue_seconds": "queue_seconds",
			},
			Filters: map[string]string{
				"state":     "state",
				"partition": "partition",
				"health":    "health",
				"reason":    "reason",
			},
			ActiveOnly: true,
		},
		"job_history": {
			Model:      &models.JobHistory{},
			TimeField:  "end_observed_at",
			ClusterCol: "cluster_id",
			GroupBy: map[string]string{
				"job_id":      "job_id",
				"user":        "user",
				"final_state": "final_state",
				"partition":   "partition",
				"health":      "health",
				"program":     analysisProgramGroupExpression("job_histories", true),
			},
			Metrics: map[string]string{
				"job_id": "job_id",
			},
		},
		"job_event": {
			Model:      &models.JobEvent{},
			TimeField:  "observed_at",
			ClusterCol: "cluster_id",
			GroupBy: map[string]string{
				"job_id":     "job_id",
				"event_type": "event_type",
				"from_state": "from_state",
				"to_state":   "to_state",
				"health":     "health",
			},
			Metrics: map[string]string{
				"job_id": "job_id",
			},
		},
	}
}

func analysisProgramGroupExpression(tableName string, includeSampleFallback bool) string {
	rowRef := strings.TrimSpace(tableName)
	valuesRef := "values"
	if rowRef != "" {
		valuesRef = rowRef + ".values"
	}
	programsExpr := fmt.Sprintf("COALESCE(%s->'programs', %s->'job.programs', '[]'::jsonb)", valuesRef, valuesRef)
	knownProgramExpr := analysisKnownProgramArrayExpression(programsExpr)
	firstProgramExpr := analysisFirstProgramArrayExpression(programsExpr)
	commandExpr := fmt.Sprintf("COALESCE(NULLIF(%s->>'job.command', ''), NULLIF(%s->>'command', ''))", valuesRef, valuesRef)
	rawProgramExpr := fmt.Sprintf("regexp_replace(split_part(trim(%s), ' ', 1), '^.*/', '')", commandExpr)
	programExpr := fmt.Sprintf("regexp_replace(%s, '^[\"'']|[\"'']$', '', 'g')", rawProgramExpr)
	nodeProgramExpr := analysisNodeProgramSampleExpression(rowRef, includeSampleFallback)
	if !includeSampleFallback || rowRef == "" {
		return fmt.Sprintf("COALESCE(%s, NULLIF(%s, ''), NULLIF(%s, ''), NULLIF(%s, ''), '未知程序')", nodeProgramExpr, knownProgramExpr, firstProgramExpr, programExpr)
	}
	sampleProgramsExpr := "COALESCE(s.values->'programs', s.values->'job.programs', '[]'::jsonb)"
	sampleKnownProgramExpr := analysisKnownProgramArrayExpression(sampleProgramsExpr)
	sampleFirstProgramExpr := analysisFirstProgramArrayExpression(sampleProgramsExpr)
	sampleProgramExpr := fmt.Sprintf(`
		(
			SELECT COALESCE(NULLIF(%s, ''), NULLIF(%s, ''))
			FROM job_history_samples s
			WHERE s.cluster_id = %s.cluster_id
				AND s.job_id = %s.job_id
				AND (
					jsonb_array_length(COALESCE(s.values->'programs', s.values->'job.programs', '[]'::jsonb)) > 0
				)
			ORDER BY s.observed_at DESC
			LIMIT 1
		)`, sampleKnownProgramExpr, sampleFirstProgramExpr, tableName, tableName)
	return fmt.Sprintf("COALESCE(%s, NULLIF(%s, ''), NULLIF(%s, ''), NULLIF(%s, ''), %s, '未知程序')", nodeProgramExpr, knownProgramExpr, firstProgramExpr, programExpr, sampleProgramExpr)
}

func analysisKnownProgramArrayExpression(programsExpr string) string {
	return fmt.Sprintf(`(
		SELECT elem
		FROM jsonb_array_elements_text(%s) AS elem
		WHERE elem <> '' AND lower(elem) NOT IN ('unknown', 'other')
		LIMIT 1
	)`, programsExpr)
}

func analysisFirstProgramArrayExpression(programsExpr string) string {
	return fmt.Sprintf(`(
		SELECT elem
		FROM jsonb_array_elements_text(%s) AS elem
		WHERE elem <> ''
		LIMIT 1
	)`, programsExpr)
}

func analysisNodeProgramSampleExpression(tableName string, boundedByJobWindow bool) string {
	if strings.TrimSpace(tableName) == "" {
		return "NULL"
	}
	windowFilter := ""
	if boundedByJobWindow {
		windowFilter = fmt.Sprintf(`
				AND p.observed_at >= %s.first_observed_at - interval '10 minutes'
				AND p.observed_at <= %s.end_observed_at + interval '10 minutes'`, tableName, tableName)
	}
	return fmt.Sprintf(`
		(
			SELECT NULLIF(p.labels->>'program', '')
			FROM platform_variable_samples p
			JOIN platform_variables v ON v.id = p.variable_id
			WHERE v.key = 'job.query.program_info'
				AND p.cluster_id = %s.cluster_id
				AND p.subject_type = 'job'
				AND (
					p.subject_key = %s.job_id
					OR p.labels->>'job_id' = %s.job_id
					OR p.labels->>'array_display_id' = %s.job_id
				)
				AND NULLIF(p.labels->>'program', '') IS NOT NULL
				AND lower(p.labels->>'program') NOT IN ('unknown', 'other')%s
			ORDER BY p.observed_at DESC
			LIMIT 1
		)`, tableName, tableName, tableName, tableName, windowFilter)
}

func runAnalysisPanelQuery(ctx context.Context, panel AnalysisPanelConfig, clusterID uint, analysisRange string, from time.Time, to time.Time) AnalysisPanelResult {
	result := AnalysisPanelResult{
		AnalysisPanelConfig: panel,
		Status:              "normal",
		Rows:                []AnalysisDataRow{},
	}
	if panel.Dataset == "job_sample_window" {
		return runJobSampleWindowAnalysis(panel, clusterID, analysisRange, from, to)
	}
	if panel.Dataset == "job_running_program_window" {
		return runJobRunningProgramWindowAnalysis(panel, clusterID, from, to)
	}
	switch panel.Dataset {
	case "alert_job_abnormal_rate":
		return runAlertJobAbnormalRateAnalysis(panel, clusterID, from, to)
	case "alert_job_abnormal_rate_trend":
		return runAlertJobAbnormalRateTrendAnalysis(panel, clusterID, from, to)
	case "alert_affected_user_rate":
		return runAlertAffectedUserRateAnalysis(panel, clusterID, from, to)
	case "alert_job_abnormal_type":
		return runAlertJobAbnormalTypeAnalysis(panel, clusterID, from, to)
	case "alert_node_abnormal_rate":
		return runAlertNodeAbnormalRateAnalysis(panel, clusterID, from, to)
	case "alert_notification_success_rate":
		return runAlertNotificationSuccessRateAnalysis(panel, clusterID, from, to)
	case "alert_average_recovery_duration":
		return runAlertAverageRecoveryDurationAnalysis(panel, clusterID, from, to)
	case "alert_unresolved_count":
		return runAlertUnresolvedCountAnalysis(panel, clusterID, from, to)
	case "alert_notification_delivery_count":
		return runAlertNotificationDeliveryCountAnalysis(panel, clusterID, from, to)
	case "alert_notification_recovery_rate":
		return runAlertNotificationRecoveryRateAnalysis(panel, clusterID, from, to)
	case "alert_notification_recovery_rate_trend":
		return runAlertNotificationRecoveryRateTrendAnalysis(panel, clusterID, from, to)
	case "alert_notification_recovery_duration":
		return runAlertNotificationRecoveryDurationAnalysis(panel, clusterID, from, to)
	case "alert_user_job_abnormal_rate":
		return runAlertUserJobAbnormalRateAnalysis(panel, clusterID, from, to)
	case "alert_user_change":
		return runAlertUserChangeAnalysis(panel, clusterID, from, to)
	case "alert_user_coverage_reasons":
		return runAlertUserCoverageReasonsAnalysis(ctx, panel, clusterID, from, to)
	case "alert_user_job_abnormal_time_ratio":
		return runAlertUserJobAbnormalTimeRatioAnalysis(panel, clusterID, from, to)
	}
	dataset, ok := analysisDatasets()[panel.Dataset]
	if !ok {
		result.Status = "error"
		result.Message = "unknown dataset"
		return result
	}
	groupField, ok := dataset.GroupBy[panel.GroupBy]
	if !ok {
		result.Status = "error"
		result.Message = "unsupported group field"
		return result
	}
	metricField, ok := dataset.Metrics[panel.Metric]
	if !ok {
		result.Status = "error"
		result.Message = "unsupported metric field"
		return result
	}
	expr, ok := analysisAggregateExpression(panel.Op, metricField)
	if !ok {
		result.Status = "error"
		result.Message = "unsupported aggregate operation"
		return result
	}

	type row struct {
		Label string
		Value float64
	}
	rows := []row{}
	labelExpr := fmt.Sprintf("COALESCE(NULLIF(%s, ''), '-') AS label", groupField)
	query := database.DB.Model(dataset.Model).
		Select(labelExpr+", "+expr+" AS value").
		Where(dataset.ClusterCol+" = ?", clusterID).
		Where(dataset.TimeField+" >= ? AND "+dataset.TimeField+" <= ?", from, to).
		Group(groupField).
		Order("value DESC").
		Limit(panel.Limit)
	if dataset.ActiveOnly {
		query = query.Where("active = ?", true)
	}
	for key, value := range panel.Filters {
		field, ok := dataset.Filters[key]
		if !ok {
			result.Status = "error"
			result.Message = "unsupported filter field"
			return result
		}
		query = query.Where(field+" = ?", value)
	}
	if err := query.Scan(&rows).Error; err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{Label: item.Label, Value: analysisValue(item.Value)})
		result.Summary.Total += item.Value
	}
	result.Summary.Count = len(result.Rows)
	if len(result.Rows) == 0 {
		result.Status = "no_data"
		result.Message = "no analysis data found"
	}
	return result
}

func runAlertJobAbnormalRateAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		TotalJobs, AbnormalJobs, Rate float64
		CoverageComplete              bool
	}
	load := func(periodFrom time.Time, periodTo time.Time) (row, error) {
		item := row{}
		query := `
WITH jobs AS (
	SELECT job_id FROM job_currents WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) < ? AND last_seen_at >= ?
	UNION
	SELECT job_id FROM job_histories WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) < ? AND end_observed_at >= ?
), abnormal AS (
	SELECT DISTINCT NULLIF(labels->>'job_id', '') AS job_id
	FROM alert_event_histories
	WHERE cluster_id = ? AND action IN ('firing', 'refiring')
		AND occurred_at >= ? AND occurred_at < ?
		AND NULLIF(labels->>'job_id', '') IS NOT NULL
), known_jobs AS (
	SELECT job_id FROM jobs
	UNION
	SELECT job_id FROM abnormal WHERE COALESCE(job_id, '') <> ''
)
SELECT COUNT(DISTINCT k.job_id)::float AS total_jobs,
	COUNT(DISTINCT a.job_id)::float AS abnormal_jobs,
	NOT EXISTS (
		SELECT 1 FROM abnormal missing
		LEFT JOIN jobs archived ON archived.job_id = missing.job_id
		WHERE archived.job_id IS NULL
	) AS coverage_complete,
	CASE WHEN COUNT(DISTINCT k.job_id) > 0 THEN COUNT(DISTINCT a.job_id)::float / COUNT(DISTINCT k.job_id)::float * 100 ELSE 0 END AS rate
FROM known_jobs k LEFT JOIN abnormal a ON a.job_id = k.job_id`
		err := database.DB.Raw(query, clusterID, periodTo, periodFrom, clusterID, periodTo, periodFrom, clusterID, periodFrom, periodTo).Scan(&item).Error
		return item, err
	}
	item, err := load(from, to)
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	previous, err := load(previousAnalysisPeriod(from, to))
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	coverageComplete := analysisRateAvailable(item.AbnormalJobs, item.TotalJobs, item.CoverageComplete)
	previousCoverageComplete := analysisRateAvailable(previous.AbnormalJobs, previous.TotalJobs, previous.CoverageComplete)
	result.Rows = append(result.Rows, AnalysisDataRow{Label: "异常作业率", Value: analysisOptionalValue(item.Rate, coverageComplete), Fields: rateComparisonFields(item.Rate, previous.Rate, coverageComplete, previousCoverageComplete, map[string]any{
		"total_jobs": item.TotalJobs, "abnormal_jobs": item.AbnormalJobs, "coverage_complete": coverageComplete,
		"previous_total_jobs": previous.TotalJobs, "previous_abnormal_jobs": previous.AbnormalJobs, "previous_coverage_complete": previousCoverageComplete,
	})})
	result.Summary.Total, result.Summary.Count = item.Rate, 1
	return result
}

func runAlertJobAbnormalRateTrendAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		Label        string
		TotalJobs    float64
		AbnormalJobs float64
		Value        float64
	}
	rows := []row{}
	truncUnit, step, labelFormat := alertTrendBucket(from, to)
	query := fmt.Sprintf(`
WITH buckets AS (
	SELECT bucket_start,
		GREATEST(bucket_start, ?::timestamptz) AS bucket_window_start,
		LEAST(bucket_start + interval '%s', ?::timestamptz) AS bucket_end
	FROM generate_series(date_trunc('%s', ?::timestamptz), ?::timestamptz - interval '1 microsecond', interval '%s') AS bucket_start
), jobs AS (
	SELECT job_id, COALESCE(first_observed_at, created_at) AS job_start, last_seen_at AS job_end
	FROM job_currents WHERE cluster_id = ?
	UNION ALL
	SELECT job_id, COALESCE(first_observed_at, created_at) AS job_start, end_observed_at AS job_end
	FROM job_histories WHERE cluster_id = ?
), ordered_alerts AS (
	SELECT alert_event_id,
		NULLIF(labels->>'job_id', '') AS job_id,
		action, occurred_at AS alert_start,
		LAG(action) OVER (PARTITION BY fingerprint ORDER BY occurred_at, id) AS previous_action,
		MIN(occurred_at) FILTER (WHERE action = 'resolved') OVER (
			PARTITION BY fingerprint ORDER BY occurred_at, id ROWS BETWEEN CURRENT ROW AND UNBOUNDED FOLLOWING
		) AS next_resolved_at
	FROM alert_event_histories
	WHERE cluster_id = ?
		AND NULLIF(labels->>'job_id', '') IS NOT NULL
), abnormal AS (
	SELECT job_id, alert_start,
		COALESCE(next_resolved_at, ?::timestamptz) AS alert_end
	FROM ordered_alerts
	WHERE action IN ('firing', 'refiring')
		AND COALESCE(previous_action, 'resolved') NOT IN ('firing', 'refiring')
		AND (
			next_resolved_at IS NOT NULL
			OR EXISTS (
				SELECT 1 FROM alert_events current_event
				WHERE current_event.id = ordered_alerts.alert_event_id
					AND (current_event.status IN ('firing', 'pending') OR current_event.resolved_at > ?::timestamptz)
			)
		)
), bucket_jobs AS (
	SELECT b.bucket_start, j.job_id
	FROM buckets b JOIN jobs j ON j.job_start < b.bucket_end AND j.job_end >= b.bucket_window_start
), bucket_abnormal AS (
	SELECT b.bucket_start, a.job_id
	FROM buckets b JOIN abnormal a ON a.alert_start < b.bucket_end AND a.alert_end >= b.bucket_window_start
	WHERE COALESCE(a.job_id, '') <> ''
), bucket_known AS (
	SELECT bucket_start, job_id FROM bucket_jobs
	UNION
	SELECT bucket_start, job_id FROM bucket_abnormal
)
SELECT to_char(k.bucket_start, '%s') AS label,
	COUNT(DISTINCT k.job_id)::float AS total_jobs,
	COUNT(DISTINCT a.job_id)::float AS abnormal_jobs,
	CASE WHEN COUNT(DISTINCT k.job_id) > 0
		THEN COUNT(DISTINCT a.job_id)::float / COUNT(DISTINCT k.job_id)::float * 100
		ELSE 0 END AS value
FROM bucket_known k
LEFT JOIN bucket_abnormal a ON a.bucket_start = k.bucket_start AND a.job_id = k.job_id
LEFT JOIN bucket_jobs j ON j.bucket_start = k.bucket_start AND j.job_id = k.job_id
GROUP BY k.bucket_start
HAVING COUNT(DISTINCT j.job_id) > 0
	AND COUNT(DISTINCT a.job_id) FILTER (WHERE j.job_id IS NULL) = 0
ORDER BY k.bucket_start`, step, truncUnit, step, labelFormat)
	if err := database.DB.Raw(query, from, to, from, to, clusterID, clusterID, clusterID, to, to).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label:  item.Label,
			Value:  analysisValue(item.Value),
			Fields: map[string]any{"total_jobs": item.TotalJobs, "abnormal_jobs": item.AbnormalJobs},
		})
		result.Summary.Total += item.Value
	}
	result.Summary.Count = len(result.Rows)
	return finishAnalysisPanelNoData(result, "no job trend data found")
}

func alertTrendBucket(from time.Time, to time.Time) (truncUnit string, step string, labelFormat string) {
	duration := to.Sub(from)
	if duration <= 45*24*time.Hour {
		return "day", "1 day", "MM-DD"
	}
	if duration <= 240*24*time.Hour {
		return "week", "1 week", "YYYY-MM-DD"
	}
	return "month", "1 month", "YYYY-MM"
}

func previousAnalysisPeriod(from time.Time, to time.Time) (time.Time, time.Time) {
	duration := to.Sub(from)
	return from.Add(-duration), from
}

func comparisonFields(current float64, previous float64, fields map[string]any) map[string]any {
	if fields == nil {
		fields = map[string]any{}
	}
	fields["previous_value"] = previous
	fields["delta"] = current - previous
	return fields
}

func rateComparisonFields(current float64, previous float64, currentAvailable bool, previousAvailable bool, fields map[string]any) map[string]any {
	if fields == nil {
		fields = map[string]any{}
	}
	fields["previous_value"] = analysisOptionalValue(previous, previousAvailable)
	if currentAvailable && previousAvailable {
		fields["delta"] = current - previous
	}
	return fields
}

func runAlertAffectedUserRateAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		TotalUsers, AffectedUsers, Rate float64
		CoverageComplete                bool
	}
	load := func(periodFrom time.Time, periodTo time.Time) (row, error) {
		item := row{}
		query := `
WITH jobs AS (
	SELECT COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id
	FROM job_currents
	WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) < ? AND last_seen_at >= ?
	UNION
	SELECT COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id
	FROM job_histories
	WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) < ? AND end_observed_at >= ?
), abnormal AS (
	SELECT DISTINCT
		COALESCE(NULLIF(labels->>'user', ''), NULLIF(labels->>'job_user', ''), NULLIF(labels->>'owner', ''), '-') AS username,
		NULLIF(labels->>'job_id', '') AS job_id
	FROM alert_event_histories
	WHERE cluster_id = ?
		AND action IN ('firing', 'refiring')
		AND occurred_at >= ? AND occurred_at < ?
		AND NULLIF(labels->>'job_id', '') IS NOT NULL
), known_jobs AS (
	SELECT username, job_id FROM jobs
	UNION
	SELECT username, job_id FROM abnormal WHERE username <> '-' AND COALESCE(job_id, '') <> ''
), totals AS (
	SELECT COUNT(DISTINCT username)::float AS total_users FROM known_jobs WHERE username <> '-'
), affected AS (
	SELECT COUNT(DISTINCT username)::float AS affected_users
	FROM abnormal WHERE username <> '-'
)
SELECT t.total_users, a.affected_users,
	NOT EXISTS (
		SELECT 1 FROM abnormal missing
		LEFT JOIN jobs archived ON archived.username = missing.username AND archived.job_id = missing.job_id
		WHERE archived.job_id IS NULL
	) AS coverage_complete,
	CASE WHEN t.total_users > 0 THEN a.affected_users / t.total_users * 100 ELSE 0 END AS rate
FROM totals t CROSS JOIN affected a`
		err := database.DB.Raw(query, clusterID, periodTo, periodFrom, clusterID, periodTo, periodFrom, clusterID, periodFrom, periodTo).Scan(&item).Error
		return item, err
	}
	item, err := load(from, to)
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	previous, err := load(previousAnalysisPeriod(from, to))
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	coverageComplete := analysisRateAvailable(item.AffectedUsers, item.TotalUsers, item.CoverageComplete)
	previousCoverageComplete := analysisRateAvailable(previous.AffectedUsers, previous.TotalUsers, previous.CoverageComplete)
	result.Rows = append(result.Rows, AnalysisDataRow{
		Label: "受影响用户率",
		Value: analysisOptionalValue(item.Rate, coverageComplete),
		Fields: rateComparisonFields(item.Rate, previous.Rate, coverageComplete, previousCoverageComplete, map[string]any{
			"total_users": item.TotalUsers, "affected_users": item.AffectedUsers, "coverage_complete": coverageComplete,
			"previous_total_users": previous.TotalUsers, "previous_affected_users": previous.AffectedUsers, "previous_coverage_complete": previousCoverageComplete,
		}),
	})
	result.Summary.Total, result.Summary.Count = item.Rate, 1
	return result
}

func runAlertJobAbnormalTypeAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		Label string
		Value float64
	}
	rows := []row{}
	query := `SELECT COALESCE(NULLIF(ar.name, ''), NULLIF(ar.key, ''), e.title, e.metric_key, '-') AS label,
		COUNT(DISTINCT COALESCE(NULLIF(e.labels->>'job_id', ''), e.hostname))::float AS value
	FROM alert_event_histories e LEFT JOIN alert_rules ar ON ar.id = e.alert_rule_id
	WHERE e.cluster_id = ? AND e.action IN ('firing', 'refiring')
		AND e.occurred_at >= ? AND e.occurred_at < ?
		AND NULLIF(e.labels->>'job_id', '') IS NOT NULL
	GROUP BY label ORDER BY value DESC LIMIT ?`
	if err := database.DB.Raw(query, clusterID, from, to, analysisLimit(panel, 20)).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{Label: item.Label, Value: analysisValue(item.Value)})
		result.Summary.Total += item.Value
	}
	result.Summary.Count = len(rows)
	return finishAnalysisPanelNoData(result, "no abnormal jobs found")
}

func runJobRunningProgramWindowAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := AnalysisPanelResult{
		AnalysisPanelConfig: panel,
		Status:              "normal",
		Rows:                []AnalysisDataRow{},
	}
	limit := panel.Limit
	if limit <= 0 {
		limit = 15
	}
	type row struct {
		Label string
		Value float64
	}
	rows := []row{}
	programVariableID, ok := analysisVariableID("job.query.program_info")
	if !ok {
		result.Status = "no_data"
		result.Message = "program metric variable not found"
		return result
	}
	query := `
WITH job_rows AS (
	SELECT
		job_id,
		COALESCE(start_time, first_observed_at) AS run_start,
		last_seen_at AS run_end,
		values,
		1 AS source_priority
	FROM job_currents
	WHERE cluster_id = ?
		AND active = true
		AND state = 'RUNNING'
		AND COALESCE(start_time, first_observed_at) <= ?
		AND last_seen_at >= ?
	UNION ALL
	SELECT
		job_id,
		start_time AS run_start,
		end_observed_at AS run_end,
		values,
		2 AS source_priority
	FROM job_histories
	WHERE cluster_id = ?
		AND start_time IS NOT NULL
		AND start_time <= ?
		AND end_observed_at >= ?
), jobs AS (
	SELECT DISTINCT ON (job_id) job_id, run_start, run_end, values
	FROM job_rows
	WHERE run_end > run_start
	ORDER BY job_id, source_priority
),
classified AS (
	SELECT
		j.job_id,
		COALESCE(
			np.program,
			NULLIF((
				SELECT elem
				FROM jsonb_array_elements_text(COALESCE(j.values->'programs', j.values->'job.programs', '[]'::jsonb)) AS elem
				WHERE elem <> '' AND lower(elem) NOT IN ('unknown', 'other')
				LIMIT 1
			), ''),
			'未知程序'
		) AS program
	FROM jobs j
	LEFT JOIN LATERAL (
		SELECT NULLIF(p.labels->>'program', '') AS program
		FROM platform_variable_samples p
		WHERE p.variable_id = ?
			AND p.cluster_id = ?
			AND p.subject_type = 'job'
			AND (
				p.subject_key = j.job_id
				OR p.labels->>'job_id' = j.job_id
				OR p.labels->>'array_display_id' = j.job_id
			)
			AND p.observed_at >= GREATEST(?::timestamptz, j.run_start - interval '10 minutes')
			AND p.observed_at <= LEAST(?::timestamptz, j.run_end + interval '10 minutes')
			AND NULLIF(p.labels->>'program', '') IS NOT NULL
			AND lower(p.labels->>'program') NOT IN ('unknown', 'other')
		ORDER BY p.observed_at DESC
		LIMIT 1
	) np ON true
)
SELECT program AS label, COUNT(DISTINCT job_id) AS value
FROM classified
GROUP BY program
ORDER BY value DESC
LIMIT ?`
	args := []any{clusterID, to, from, clusterID, to, from, programVariableID, clusterID, from, to, limit}
	if err := database.DB.Raw(query, args...).Scan(&rows).Error; err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{Label: item.Label, Value: analysisValue(item.Value)})
		result.Summary.Total += item.Value
	}
	result.Summary.Count = len(result.Rows)
	if len(result.Rows) == 0 {
		result.Status = "no_data"
		result.Message = "no running jobs found in selected range"
	}
	return result
}

func runJobSampleWindowAnalysis(panel AnalysisPanelConfig, clusterID uint, analysisRange string, from time.Time, to time.Time) AnalysisPanelResult {
	if strings.TrimSpace(panel.MetricVariable) == "job.cpu_usage_percent" {
		return runJobCPUUsageWindowAnalysis(panel, clusterID, analysisRange, from, to)
	}
	result := AnalysisPanelResult{
		AnalysisPanelConfig: panel,
		Status:              "normal",
		Rows:                []AnalysisDataRow{},
	}
	variableID, ok := analysisVariableID(panel.MetricVariable)
	if !ok {
		result.Status = "no_data"
		result.Message = "metric variable not found"
		return result
	}
	conditionSQL, valueOrderSQL, ok := analysisWindowCondition(panel.Condition)
	if !ok {
		result.Status = "error"
		result.Message = "unsupported window condition"
		return result
	}
	threshold := panel.Threshold
	minSamples := panel.MinSamples
	if minSamples <= 0 {
		minSamples = 5
	}
	minSustainedSeconds := panel.MinSustainedSeconds
	if minSustainedSeconds <= 0 {
		minSustainedSeconds = 1800
	}
	sampleStepSeconds := analysisSampleStepSeconds(panel, analysisRange)
	if sampleStepSeconds > 0 {
		result.SampleStepSeconds = sampleStepSeconds
	}
	type row struct {
		Label            string
		Value            float64
		MinValue         float64
		MaxValue         float64
		LatestValue      float64
		Samples          int
		User             string
		Partition        string
		State            string
		Elapsed          float64
		FirstSeen        time.Time
		LastSeen         time.Time
		SustainedSeconds float64
	}
	rows := []row{}
	elapsedFilter := ""
	args := []any{
		sampleStepSeconds,
		sampleStepSeconds,
		variableID,
		clusterID,
		"job",
		from,
		to,
		threshold,
		clusterID,
		true,
		"RUNNING",
	}
	if panel.MinElapsedSeconds > 0 {
		elapsedFilter = "AND COALESCE(j.elapsed_seconds, 0) >= ?"
		args = append(args, panel.MinElapsedSeconds)
	}
	args = append(args, minSamples, minSustainedSeconds)
	args = append(args, panel.Limit)
	query := fmt.Sprintf(`
WITH raw_points AS (
	SELECT
		s.subject_key AS label,
		FLOOR(EXTRACT(EPOCH FROM s.observed_at) / NULLIF(?, 0)) * NULLIF(?, 0) AS bucket_epoch,
		s.value_number,
		s.labels
	FROM platform_variable_samples AS s
	WHERE s.variable_id = ?
		AND s.cluster_id = ?
		AND s.subject_type = ?
		AND s.value_number IS NOT NULL
		AND s.observed_at >= ? AND s.observed_at < ?
),
sample_points AS (
	SELECT
		label,
		to_timestamp(bucket_epoch) AS observed_at,
		AVG(value_number) AS value_number,
		MAX(labels->>'user') AS sample_user,
		MAX(labels->>'partition') AS sample_partition
	FROM raw_points
	GROUP BY label, bucket_epoch
),
classified_samples AS (
	SELECT
		s.label,
		s.value_number,
		s.observed_at,
		COALESCE(NULLIF(s.sample_user, ''), NULLIF(j.values->>'job.user', ''), NULLIF(j.labels->>'user', ''), NULLIF(j.user, ''), '-') AS "user",
		COALESCE(NULLIF(s.sample_partition, ''), NULLIF(j.partition, ''), '-') AS partition,
		j.state,
		COALESCE(j.elapsed_seconds, 0) AS elapsed,
		CASE WHEN s.value_number %s ? THEN 1 ELSE 0 END AS matched,
		CASE
			WHEN LAG(s.observed_at) OVER (PARTITION BY s.label ORDER BY s.observed_at) IS NULL THEN 1
			WHEN EXTRACT(EPOCH FROM (s.observed_at - LAG(s.observed_at) OVER (PARTITION BY s.label ORDER BY s.observed_at))) > %d THEN 1
			ELSE 0
		END AS gap_break
	FROM sample_points AS s
	JOIN job_currents j ON j.cluster_id = ? AND j.job_id = s.label AND j.active = ? AND j.state = ?
	WHERE 1 = 1
		%s
), raw_samples AS (
	SELECT *,
		SUM(CASE WHEN matched = 0 OR gap_break = 1 THEN 1 ELSE 0 END) OVER (PARTITION BY label ORDER BY observed_at) AS streak_group
	FROM classified_samples
),
streaks AS (
	SELECT
		label,
		AVG(value_number) AS value,
		MIN(value_number) AS min_value,
		MAX(value_number) AS max_value,
		COUNT(*) AS samples,
		MAX("user") AS "user",
		MAX(partition) AS partition,
		MAX(state) AS state,
		MAX(elapsed) AS elapsed,
		MIN(observed_at) AS first_seen,
		MAX(observed_at) AS last_seen,
		EXTRACT(EPOCH FROM MAX(observed_at) - MIN(observed_at)) AS sustained_seconds,
		(ARRAY_AGG(value_number ORDER BY observed_at DESC))[1] AS latest_value
	FROM raw_samples
	WHERE matched = 1
	GROUP BY label, streak_group
	HAVING COUNT(*) >= ? AND EXTRACT(EPOCH FROM MAX(observed_at) - MIN(observed_at)) >= ?
),
ranked AS (
	SELECT *, ROW_NUMBER() OVER (PARTITION BY label ORDER BY sustained_seconds DESC, %s) AS rank
	FROM streaks
)
SELECT label, value, min_value, max_value, latest_value, samples, "user", partition, state, elapsed, first_seen, last_seen, sustained_seconds
FROM ranked
WHERE rank = 1
ORDER BY sustained_seconds DESC, %s
LIMIT ?`, conditionSQL, sampleStepSeconds*2, elapsedFilter, valueOrderSQL, valueOrderSQL)
	if err := database.DB.Raw(query, args...).Scan(&rows).Error; err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Label,
			Value: analysisValue(item.Value),
			Fields: map[string]any{
				"user":              item.User,
				"partition":         item.Partition,
				"state":             item.State,
				"samples":           item.Samples,
				"min":               item.MinValue,
				"max":               item.MaxValue,
				"latest":            item.LatestValue,
				"elapsed":           item.Elapsed,
				"first_seen":        item.FirstSeen,
				"last_seen":         item.LastSeen,
				"sustained_seconds": item.SustainedSeconds,
				"threshold":         threshold,
				"metric":            panel.MetricVariable,
			},
		})
		result.Summary.Total += item.Value
	}
	result.Summary.Count = len(result.Rows)
	if len(result.Rows) == 0 {
		result.Status = "no_data"
		result.Message = "no matching jobs in selected window"
	}
	return result
}

func runJobCPUUsageWindowAnalysis(panel AnalysisPanelConfig, clusterID uint, analysisRange string, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	conditionSQL, valueOrderSQL, ok := analysisWindowCondition(panel.Condition)
	if !ok {
		result.Status = "error"
		result.Message = "unsupported window condition"
		return result
	}
	threshold := panel.Threshold
	minSamples := panel.MinSamples
	if minSamples <= 0 {
		minSamples = 5
	}
	minSustainedSeconds := panel.MinSustainedSeconds
	if minSustainedSeconds <= 0 {
		minSustainedSeconds = 1800
	}
	sampleStepSeconds := analysisSampleStepSeconds(panel, analysisRange)
	if sampleStepSeconds > 0 {
		result.SampleStepSeconds = sampleStepSeconds
	}
	type row struct {
		Label            string
		Value            float64
		MinValue         float64
		MaxValue         float64
		LatestValue      float64
		Samples          int
		User             string
		Partition        string
		State            string
		Elapsed          float64
		FirstSeen        time.Time
		LastSeen         time.Time
		SustainedSeconds float64
	}
	rows := []row{}
	elapsedFilter := ""
	args := []any{
		sampleStepSeconds,
		sampleStepSeconds,
		clusterID,
		from,
		to,
		threshold,
		clusterID,
		true,
		"RUNNING",
	}
	if panel.MinElapsedSeconds > 0 {
		elapsedFilter = "AND COALESCE(j.elapsed_seconds, 0) >= ?"
		args = append(args, panel.MinElapsedSeconds)
	}
	args = append(args, minSamples, minSustainedSeconds, analysisLimit(panel, 20))
	query := fmt.Sprintf(`
WITH raw_points AS (
	SELECT
		s.job_id AS label,
		FLOOR(EXTRACT(EPOCH FROM s.observed_at) / NULLIF(?, 0)) * NULLIF(?, 0) AS bucket_epoch,
		AVG(s.cpu / NULLIF(s.allocated_cpu, 0) * 100) AS value_number,
		MAX(NULLIF(s."user", '')) AS sample_user,
		MAX(NULLIF(s.partition, '')) AS sample_partition
	FROM job_history_samples AS s
	WHERE s.cluster_id = ?
		AND s.observed_at >= ? AND s.observed_at < ?
		AND s.cpu IS NOT NULL
		AND s.allocated_cpu IS NOT NULL
		AND s.allocated_cpu > 0
		AND s.state = 'RUNNING'
	GROUP BY s.job_id, bucket_epoch
),
sample_points AS (
	SELECT
		label,
		to_timestamp(bucket_epoch) AS observed_at,
		AVG(value_number) AS value_number,
		MAX(sample_user) AS sample_user,
		MAX(sample_partition) AS sample_partition
	FROM raw_points
	GROUP BY label, bucket_epoch
),
classified_samples AS (
	SELECT
		s.label,
		s.value_number,
		s.observed_at,
		COALESCE(NULLIF(s.sample_user, ''), NULLIF(j.values->>'job.user', ''), NULLIF(j.labels->>'user', ''), NULLIF(j.user, ''), '-') AS "user",
		COALESCE(NULLIF(s.sample_partition, ''), NULLIF(j.partition, ''), '-') AS partition,
		j.state,
		COALESCE(j.elapsed_seconds, 0) AS elapsed,
		CASE WHEN s.value_number %s ? THEN 1 ELSE 0 END AS matched,
		CASE
			WHEN LAG(s.observed_at) OVER (PARTITION BY s.label ORDER BY s.observed_at) IS NULL THEN 1
			WHEN EXTRACT(EPOCH FROM (s.observed_at - LAG(s.observed_at) OVER (PARTITION BY s.label ORDER BY s.observed_at))) > %d THEN 1
			ELSE 0
		END AS gap_break
	FROM sample_points AS s
	JOIN job_currents j ON j.cluster_id = ? AND j.job_id = s.label AND j.active = ? AND j.state = ?
	WHERE 1 = 1
		%s
), raw_samples AS (
	SELECT *,
		SUM(CASE WHEN matched = 0 OR gap_break = 1 THEN 1 ELSE 0 END) OVER (PARTITION BY label ORDER BY observed_at) AS streak_group
	FROM classified_samples
),
streaks AS (
	SELECT
		label,
		AVG(value_number) AS value,
		MIN(value_number) AS min_value,
		MAX(value_number) AS max_value,
		COUNT(*) AS samples,
		MAX("user") AS "user",
		MAX(partition) AS partition,
		MAX(state) AS state,
		MAX(elapsed) AS elapsed,
		MIN(observed_at) AS first_seen,
		MAX(observed_at) AS last_seen,
		EXTRACT(EPOCH FROM MAX(observed_at) - MIN(observed_at)) AS sustained_seconds,
		(ARRAY_AGG(value_number ORDER BY observed_at DESC))[1] AS latest_value
	FROM raw_samples
	WHERE matched = 1
	GROUP BY label, streak_group
	HAVING COUNT(*) >= ? AND EXTRACT(EPOCH FROM MAX(observed_at) - MIN(observed_at)) >= ?
),
ranked AS (
	SELECT *, ROW_NUMBER() OVER (PARTITION BY label ORDER BY sustained_seconds DESC, %s) AS rank
	FROM streaks
)
SELECT label, value, min_value, max_value, latest_value, samples, "user", partition, state, elapsed, first_seen, last_seen, sustained_seconds
FROM ranked
WHERE rank = 1
ORDER BY sustained_seconds DESC, %s
LIMIT ?`, conditionSQL, sampleStepSeconds*2, elapsedFilter, valueOrderSQL, valueOrderSQL)
	if err := database.DB.Raw(query, args...).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Label,
			Value: analysisValue(item.Value),
			Fields: map[string]any{
				"user":              item.User,
				"partition":         item.Partition,
				"state":             item.State,
				"samples":           item.Samples,
				"min":               item.MinValue,
				"max":               item.MaxValue,
				"latest":            item.LatestValue,
				"elapsed":           item.Elapsed,
				"first_seen":        item.FirstSeen,
				"last_seen":         item.LastSeen,
				"sustained_seconds": item.SustainedSeconds,
				"threshold":         threshold,
				"metric":            panel.MetricVariable,
			},
		})
		result.Summary.Total += item.Value
	}
	result.Summary.Count = len(result.Rows)
	return finishAnalysisPanelNoData(result, "no matching jobs in selected window")
}

func runAlertNodeAbnormalRateAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		AbnormalNodes    float64
		TotalNodes       float64
		Rate             float64
		CoverageComplete bool
	}
	load := func(periodFrom time.Time, periodTo time.Time) (row, error) {
		item := row{}
		query := `
WITH inventory AS (
	SELECT hostname AS node
	FROM nodes
	WHERE cluster_id = ?
),
abnormal AS (
	SELECT DISTINCT COALESCE(NULLIF(hostname, ''), node_id::text) AS node
	FROM alert_event_histories
	WHERE cluster_id = ?
		AND action IN ('firing', 'refiring')
		AND (
			node_id IS NOT NULL
			OR metric_key ILIKE '%node%'
			OR title ILIKE '%节点%'
			OR title ILIKE '%Slurm%'
		)
		AND occurred_at >= ? AND occurred_at < ?
), known_nodes AS (
	SELECT node FROM inventory WHERE COALESCE(node, '') <> ''
	UNION
	SELECT node FROM abnormal WHERE COALESCE(node, '') <> ''
)
SELECT
	(SELECT COUNT(DISTINCT node)::float FROM abnormal) AS abnormal_nodes,
	(SELECT COUNT(DISTINCT node)::float FROM known_nodes) AS total_nodes,
	NOT EXISTS (
		SELECT 1 FROM abnormal missing
		LEFT JOIN inventory known ON known.node = missing.node
		WHERE known.node IS NULL
	) AS coverage_complete,
	CASE WHEN (SELECT COUNT(DISTINCT node) FROM known_nodes) > 0
		THEN (SELECT COUNT(DISTINCT node)::float FROM abnormal) / (SELECT COUNT(DISTINCT node)::float FROM known_nodes) * 100
		ELSE 0 END AS rate`
		err := database.DB.Raw(query, clusterID, clusterID, periodFrom, periodTo).Scan(&item).Error
		return item, err
	}
	item, err := load(from, to)
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	previous, err := load(previousAnalysisPeriod(from, to))
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	coverageComplete := analysisRateAvailable(item.AbnormalNodes, item.TotalNodes, item.CoverageComplete)
	previousCoverageComplete := analysisRateAvailable(previous.AbnormalNodes, previous.TotalNodes, previous.CoverageComplete)
	result.Rows = append(result.Rows, AnalysisDataRow{
		Label: "异常节点率",
		Value: analysisOptionalValue(item.Rate, coverageComplete),
		Fields: rateComparisonFields(item.Rate, previous.Rate, coverageComplete, previousCoverageComplete, map[string]any{
			"abnormal_nodes":             item.AbnormalNodes,
			"total_nodes":                item.TotalNodes,
			"coverage_complete":          coverageComplete,
			"previous_abnormal_nodes":    previous.AbnormalNodes,
			"previous_total_nodes":       previous.TotalNodes,
			"previous_coverage_complete": previousCoverageComplete,
		}),
	})
	result.Summary.Total = item.Rate
	result.Summary.Count = 1
	return result
}

func runAlertNotificationDeliveryCountAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		Label      string
		Value      float64
		AlertCount float64
		Success    float64
		Failed     float64
	}
	rows := []row{}
	query := `
WITH selected_cluster AS (
	SELECT code, name FROM clusters WHERE id = ?
)
SELECT
	COALESCE(NULLIF(d.channel_type, ''), NULLIF(c.type, ''), d.channel_key, '-') AS label,
	COUNT(*)::float AS value,
	COALESCE(SUM(GREATEST(d.alert_count, 1)), 0)::float AS alert_count,
	COUNT(*) FILTER (WHERE d.status = 'success')::float AS success,
	COUNT(*) FILTER (WHERE d.status = 'failed')::float AS failed
FROM alert_notification_deliveries d
LEFT JOIN alert_notification_channels c ON c.id = d.channel_id
LEFT JOIN alert_events e ON e.id = d.alert_event_id
CROSS JOIN selected_cluster sc
WHERE d.created_at >= ? AND d.created_at <= ?
	AND d.notify_action <> 'digest_member'
	AND (
		e.cluster_id = ?
		OR (e.id IS NULL AND (
			COALESCE(d.request_payload, '') ILIKE '%' || sc.code || '%'
			OR COALESCE(d.request_payload, '') ILIKE '%' || sc.name || '%'
		))
	)
GROUP BY label
ORDER BY value DESC
LIMIT ?`
	if err := database.DB.Raw(query, clusterID, from, to, clusterID, analysisLimit(panel, 20)).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: channelTypeDisplayName(item.Label),
			Value: analysisValue(item.Value),
			Fields: map[string]any{
				"alert_count": item.AlertCount,
				"success":     item.Success,
				"failed":      item.Failed,
			},
		})
		result.Summary.Total += item.Value
	}
	result.Summary.Count = len(result.Rows)
	return finishAnalysisPanelNoData(result, "no notification deliveries found")
}

func runAlertNotificationSuccessRateAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct{ Deliveries, Successful, Failed, Rate float64 }
	load := func(periodFrom time.Time, periodTo time.Time) (row, error) {
		item := row{}
		query := `
WITH selected_cluster AS (
	SELECT code, name FROM clusters WHERE id = ?
)
SELECT
	COUNT(*)::float AS deliveries,
	COUNT(*) FILTER (WHERE d.status = 'success')::float AS successful,
	COUNT(*) FILTER (WHERE d.status = 'failed')::float AS failed,
	CASE WHEN COUNT(*) > 0 THEN COUNT(*) FILTER (WHERE d.status = 'success')::float / COUNT(*)::float * 100 ELSE 0 END AS rate
FROM alert_notification_deliveries d
LEFT JOIN alert_events e ON e.id = d.alert_event_id
CROSS JOIN selected_cluster sc
WHERE d.created_at >= ? AND d.created_at <= ?
	AND d.notify_action <> 'digest_member'
	AND (
		e.cluster_id = ?
		OR (e.id IS NULL AND (
			COALESCE(d.request_payload, '') ILIKE '%' || sc.code || '%'
			OR COALESCE(d.request_payload, '') ILIKE '%' || sc.name || '%'
		))
	)`
		err := database.DB.Raw(query, clusterID, periodFrom, periodTo, clusterID).Scan(&item).Error
		return item, err
	}
	item, err := load(from, to)
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	previous, err := load(previousAnalysisPeriod(from, to))
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	result.Rows = append(result.Rows, AnalysisDataRow{
		Label:  "通知成功率",
		Value:  analysisOptionalValue(item.Rate, item.Deliveries > 0),
		Fields: comparisonFields(item.Rate, previous.Rate, map[string]any{"deliveries": item.Deliveries, "successful": item.Successful, "failed": item.Failed, "previous_deliveries": previous.Deliveries, "previous_successful": previous.Successful, "previous_failed": previous.Failed}),
	})
	result.Summary.Total, result.Summary.Count = item.Rate, 1
	return result
}

func runAlertAverageRecoveryDurationAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct{ RecoveredEvents, Value, Median, P90 float64 }
	load := func(periodFrom time.Time, periodTo time.Time) (row, error) {
		item := row{}
		query := `
WITH ordered AS (
	SELECT h.*,
		LAG(action) OVER (PARTITION BY fingerprint ORDER BY occurred_at, id) AS previous_action,
		MIN(occurred_at) FILTER (WHERE action = 'resolved') OVER (
			PARTITION BY fingerprint ORDER BY occurred_at, id ROWS BETWEEN CURRENT ROW AND UNBOUNDED FOLLOWING
		) AS next_resolved_at
	FROM alert_event_histories h
	WHERE cluster_id = ?
), cycles AS (
	SELECT o.alert_event_id, o.fingerprint, o.occurred_at AS fired_at, o.next_resolved_at AS resolved_at
	FROM ordered o
	WHERE o.action IN ('firing', 'refiring')
		AND COALESCE(o.previous_action, 'resolved') NOT IN ('firing', 'refiring')
		AND o.occurred_at >= ? AND o.occurred_at < ?
), notified AS (
	SELECT c.fingerprint, c.fired_at, c.resolved_at, MIN(d.sent_at) AS first_notified_at
	FROM cycles c
	JOIN alert_notification_deliveries d ON d.alert_event_id = c.alert_event_id
		AND d.status = 'success' AND d.sent_at >= c.fired_at AND d.sent_at <= c.resolved_at
		AND d.notify_action IN ('firing', 'digest', 'digest_member', 'workflow')
	WHERE c.resolved_at IS NOT NULL AND c.resolved_at <= ?
	GROUP BY c.fingerprint, c.fired_at, c.resolved_at
)
SELECT COUNT(*)::float AS recovered_events,
	COALESCE(AVG(EXTRACT(EPOCH FROM (resolved_at - first_notified_at))), 0)::float AS value,
	COALESCE(PERCENTILE_CONT(0.5) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM (resolved_at - first_notified_at))), 0)::float AS median,
	COALESCE(PERCENTILE_CONT(0.9) WITHIN GROUP (ORDER BY EXTRACT(EPOCH FROM (resolved_at - first_notified_at))), 0)::float AS p90
FROM notified`
		err := database.DB.Raw(query, clusterID, periodFrom, periodTo, periodTo).Scan(&item).Error
		return item, err
	}
	item, err := load(from, to)
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	previous, err := load(previousAnalysisPeriod(from, to))
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	result.Rows = append(result.Rows, AnalysisDataRow{
		Label:  "通知后平均恢复耗时",
		Value:  analysisOptionalValue(item.Value, item.RecoveredEvents > 0),
		Fields: comparisonFields(item.Value, previous.Value, map[string]any{"recovered_events": item.RecoveredEvents, "median": item.Median, "p90": item.P90, "previous_recovered_events": previous.RecoveredEvents, "previous_median": previous.Median, "previous_p90": previous.P90}),
	})
	result.Summary.Total, result.Summary.Count = item.Value, 1
	return result
}

func runAlertUnresolvedCountAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct{ Value float64 }
	load := func(periodFrom time.Time, periodTo time.Time) (row, error) {
		item := row{}
		query := `
WITH ranked AS (
	SELECT alert_event_id, fingerprint, action, occurred_at,
		ROW_NUMBER() OVER (PARTITION BY fingerprint ORDER BY occurred_at DESC, id DESC) AS rn
	FROM alert_event_histories
	WHERE cluster_id = ? AND occurred_at <= ?
), active AS (
	SELECT r.fingerprint
	FROM ranked r
	JOIN alert_events current_event ON current_event.id = r.alert_event_id
	WHERE r.rn = 1 AND r.action IN ('firing', 'refiring')
		AND (current_event.status IN ('firing', 'pending') OR current_event.resolved_at > ?::timestamptz)
), period_starts AS (
	SELECT DISTINCT fingerprint FROM alert_event_histories
	WHERE cluster_id = ? AND action IN ('firing', 'refiring') AND occurred_at >= ? AND occurred_at < ?
)
SELECT COUNT(*)::float AS value FROM active a JOIN period_starts p USING (fingerprint)`
		err := database.DB.Raw(query, clusterID, periodTo, periodTo, clusterID, periodFrom, periodTo).Scan(&item).Error
		return item, err
	}
	item, err := load(from, to)
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	previous, err := load(previousAnalysisPeriod(from, to))
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	result.Rows = append(result.Rows, AnalysisDataRow{Label: "期末未恢复告警", Value: analysisValue(item.Value), Fields: comparisonFields(item.Value, previous.Value, nil)})
	result.Summary.Total, result.Summary.Count = item.Value, 1
	return result
}

func runAlertNotificationRecoveryRateAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		Label     string
		Hours     float64
		Notified  float64
		Recovered float64
		Rate      float64
	}
	rows := []row{}
	query := `
WITH analysis_window AS (
	SELECT ?::timestamptz AS analysis_end
), ordered AS (
	SELECT h.*,
		LAG(action) OVER (PARTITION BY fingerprint ORDER BY occurred_at, id) AS previous_action,
		MIN(occurred_at) FILTER (WHERE action = 'resolved') OVER (
			PARTITION BY fingerprint ORDER BY occurred_at, id ROWS BETWEEN CURRENT ROW AND UNBOUNDED FOLLOWING
		) AS next_resolved_at
	FROM alert_event_histories h
	WHERE cluster_id = ?
), cycle_starts AS (
	SELECT alert_event_id, fingerprint, occurred_at AS fired_at, next_resolved_at
	FROM ordered
	WHERE action IN ('firing', 'refiring')
		AND COALESCE(previous_action, 'resolved') NOT IN ('firing', 'refiring')
		AND occurred_at >= ? AND occurred_at < ?
), cycles AS (
	SELECT s.*, s.next_resolved_at AS resolved_at
	FROM cycle_starts s
), first_notice AS (
	SELECT c.fingerprint, c.fired_at, c.resolved_at, MIN(d.sent_at) AS first_notified_at
	FROM cycles c
	JOIN alert_notification_deliveries d ON d.alert_event_id = c.alert_event_id
		AND d.status = 'success' AND d.sent_at IS NOT NULL
		AND d.sent_at >= c.fired_at
		AND (c.resolved_at IS NULL OR d.sent_at <= c.resolved_at)
		AND d.notify_action IN ('firing', 'digest', 'digest_member', 'workflow')
	GROUP BY c.fingerprint, c.fired_at, c.resolved_at
),
windows(label, hours) AS (
	VALUES ('24h', 24::float), ('72h', 72::float), ('7d', 168::float)
)
SELECT
	w.label,
	w.hours,
	COUNT(*) FILTER (
		WHERE fn.first_notified_at <= aw.analysis_end - (w.hours || ' hours')::interval
	)::float AS notified,
	COUNT(*) FILTER (
		WHERE fn.first_notified_at <= aw.analysis_end - (w.hours || ' hours')::interval
			AND fn.resolved_at IS NOT NULL
			AND fn.resolved_at >= fn.first_notified_at
			AND fn.resolved_at <= fn.first_notified_at + (w.hours || ' hours')::interval
	)::float AS recovered,
	CASE WHEN COUNT(*) FILTER (
		WHERE fn.first_notified_at <= aw.analysis_end - (w.hours || ' hours')::interval
	) > 0
		THEN COUNT(*) FILTER (
			WHERE fn.first_notified_at <= aw.analysis_end - (w.hours || ' hours')::interval
				AND fn.resolved_at IS NOT NULL
				AND fn.resolved_at >= fn.first_notified_at
				AND fn.resolved_at <= fn.first_notified_at + (w.hours || ' hours')::interval
		)::float / COUNT(*) FILTER (
			WHERE fn.first_notified_at <= aw.analysis_end - (w.hours || ' hours')::interval
		)::float * 100
		ELSE 0
	END AS rate
FROM windows w
CROSS JOIN first_notice fn
CROSS JOIN analysis_window aw
GROUP BY w.label, w.hours
HAVING COUNT(*) FILTER (
	WHERE fn.first_notified_at <= aw.analysis_end - (w.hours || ' hours')::interval
) > 0
ORDER BY w.hours`
	if err := database.DB.Raw(query, to, clusterID, from, to).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Label,
			Value: analysisValue(item.Rate),
			Fields: map[string]any{
				"notified":  item.Notified,
				"recovered": item.Recovered,
				"hours":     item.Hours,
			},
		})
		result.Summary.Total += item.Rate
	}
	result.Summary.Count = len(result.Rows)
	return finishAnalysisPanelNoData(result, "no successful alert notifications found")
}

func runAlertNotificationRecoveryRateTrendAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		Label     string
		Notified  float64
		Recovered float64
		Value     float64
	}
	rows := []row{}
	truncUnit, step, labelFormat := alertTrendBucket(from, to)
	query := fmt.Sprintf(`
WITH buckets AS (
	SELECT bucket_start,
		LEAST(bucket_start + interval '%s', ?::timestamptz - interval '72 hours' + interval '1 microsecond') AS bucket_end
	FROM generate_series(date_trunc('%s', ?::timestamptz), ?::timestamptz - interval '72 hours', interval '%s') AS bucket_start
), ordered AS (
	SELECT h.*,
		LAG(action) OVER (PARTITION BY fingerprint ORDER BY occurred_at, id) AS previous_action,
		MIN(occurred_at) FILTER (WHERE action = 'resolved') OVER (
			PARTITION BY fingerprint ORDER BY occurred_at, id ROWS BETWEEN CURRENT ROW AND UNBOUNDED FOLLOWING
		) AS next_resolved_at
	FROM alert_event_histories h
	WHERE cluster_id = ?
), cycle_starts AS (
	SELECT alert_event_id, fingerprint, occurred_at AS fired_at, next_resolved_at
	FROM ordered
	WHERE action IN ('firing', 'refiring')
		AND COALESCE(previous_action, 'resolved') NOT IN ('firing', 'refiring')
), cycles AS (
	SELECT s.*, s.next_resolved_at AS resolved_at
	FROM cycle_starts s
), first_notice AS (
	SELECT c.fingerprint, c.fired_at, c.resolved_at, MIN(d.sent_at) AS first_notified_at
	FROM cycles c
	JOIN alert_notification_deliveries d ON d.alert_event_id = c.alert_event_id
		AND d.status = 'success' AND d.sent_at IS NOT NULL
		AND d.sent_at >= c.fired_at
		AND (c.resolved_at IS NULL OR d.sent_at <= c.resolved_at)
		AND d.notify_action IN ('firing', 'digest', 'digest_member', 'workflow')
	WHERE d.sent_at >= ? AND d.sent_at <= ?::timestamptz - interval '72 hours'
	GROUP BY c.fingerprint, c.fired_at, c.resolved_at
)
SELECT to_char(b.bucket_start, '%s') AS label,
	COUNT(fn.fingerprint)::float AS notified,
	COUNT(fn.fingerprint) FILTER (
		WHERE fn.resolved_at >= fn.first_notified_at
			AND fn.resolved_at <= fn.first_notified_at + interval '72 hours'
	)::float AS recovered,
	CASE WHEN COUNT(fn.fingerprint) > 0 THEN
		COUNT(fn.fingerprint) FILTER (
			WHERE fn.resolved_at >= fn.first_notified_at
				AND fn.resolved_at <= fn.first_notified_at + interval '72 hours'
		)::float / COUNT(fn.fingerprint)::float * 100
	ELSE 0 END AS value
FROM buckets b
LEFT JOIN first_notice fn ON fn.first_notified_at >= b.bucket_start AND fn.first_notified_at < b.bucket_end
GROUP BY b.bucket_start
HAVING COUNT(fn.fingerprint) > 0
ORDER BY b.bucket_start`, step, truncUnit, step, labelFormat)
	if err := database.DB.Raw(query, to, from, to, clusterID, from, to).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label:  item.Label,
			Value:  analysisValue(item.Value),
			Fields: map[string]any{"notified": item.Notified, "recovered": item.Recovered},
		})
		result.Summary.Total += item.Value
	}
	result.Summary.Count = len(result.Rows)
	return finishAnalysisPanelNoData(result, "no notification recovery trend data found")
}

func runAlertNotificationRecoveryDurationAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		Label string
		Value float64
		Count float64
	}
	rows := []row{}
	query := `
WITH ordered AS (
	SELECT h.*,
		LAG(action) OVER (PARTITION BY fingerprint ORDER BY occurred_at, id) AS previous_action,
		MIN(occurred_at) FILTER (WHERE action = 'resolved') OVER (
			PARTITION BY fingerprint ORDER BY occurred_at, id ROWS BETWEEN CURRENT ROW AND UNBOUNDED FOLLOWING
		) AS next_resolved_at
	FROM alert_event_histories h
	WHERE cluster_id = ?
), cycle_starts AS (
	SELECT alert_event_id, alert_rule_id, fingerprint, metric_key, occurred_at AS fired_at, next_resolved_at
	FROM ordered
	WHERE action IN ('firing', 'refiring')
		AND COALESCE(previous_action, 'resolved') NOT IN ('firing', 'refiring')
		AND occurred_at >= ? AND occurred_at < ?
), cycles AS (
	SELECT s.*, s.next_resolved_at AS resolved_at
	FROM cycle_starts s
), first_notice AS (
	SELECT c.alert_rule_id, c.metric_key, c.fingerprint, c.fired_at, c.resolved_at,
		MIN(d.sent_at) AS first_notified_at
	FROM cycles c
	JOIN alert_notification_deliveries d ON d.alert_event_id = c.alert_event_id
		AND d.status = 'success' AND d.sent_at IS NOT NULL
		AND d.sent_at >= c.fired_at AND d.sent_at <= c.resolved_at
		AND d.notify_action IN ('firing', 'digest', 'digest_member', 'workflow')
	WHERE c.resolved_at IS NOT NULL
	GROUP BY c.alert_rule_id, c.metric_key, c.fingerprint, c.fired_at, c.resolved_at
)
SELECT
	COALESCE(NULLIF(ar.name, ''), NULLIF(ar.key, ''), fn.metric_key, '-') AS label,
	AVG(EXTRACT(EPOCH FROM (fn.resolved_at - fn.first_notified_at))) AS value,
	COUNT(*)::float AS count
FROM first_notice fn
LEFT JOIN alert_rules ar ON ar.id = fn.alert_rule_id
GROUP BY label
ORDER BY value DESC
LIMIT ?`
	if err := database.DB.Raw(query, clusterID, from, to, analysisLimit(panel, 10)).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Label,
			Value: analysisValue(item.Value),
			Fields: map[string]any{
				"resolved_events": item.Count,
			},
		})
		result.Summary.Total += item.Value
	}
	result.Summary.Count = len(result.Rows)
	return finishAnalysisPanelNoData(result, "no recovered notified alerts found")
}

func runAlertUserJobAbnormalRateAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		Label        string
		Value        float64
		AbnormalJobs float64
		TotalJobs    float64
	}
	rows := []row{}
	query := `
WITH jobs AS (
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id
	FROM job_currents
	WHERE cluster_id = ?
		AND COALESCE(first_observed_at, created_at) < ?
		AND last_seen_at >= ?
	UNION
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id
	FROM job_histories
	WHERE cluster_id = ?
		AND COALESCE(first_observed_at, created_at) < ?
		AND end_observed_at >= ?
),
abnormal AS (
	SELECT DISTINCT
		COALESCE(NULLIF(labels->>'user', ''), NULLIF(labels->>'job_user', ''), NULLIF(labels->>'owner', ''), '-') AS username,
		NULLIF(labels->>'job_id', '') AS job_id
	FROM alert_event_histories
	WHERE cluster_id = ?
		AND action IN ('firing', 'refiring')
		AND occurred_at >= ? AND occurred_at < ?
		AND NULLIF(labels->>'job_id', '') IS NOT NULL
),
totals AS (
	SELECT username, COUNT(DISTINCT job_id)::float AS total_jobs
	FROM (
		SELECT username, job_id FROM jobs
		UNION
		SELECT username, job_id FROM abnormal WHERE username <> '-' AND COALESCE(job_id, '') <> ''
	) known_jobs
	GROUP BY username
),
abnormal_totals AS (
	SELECT username, COUNT(DISTINCT job_id)::float AS abnormal_jobs
	FROM abnormal WHERE username <> '-'
	GROUP BY username
), coverage AS (
	SELECT a.username,
		COUNT(*) FILTER (WHERE j.job_id IS NULL) = 0 AS coverage_complete
	FROM abnormal a
	LEFT JOIN jobs j ON j.username = a.username AND j.job_id = a.job_id
	WHERE a.username <> '-'
	GROUP BY a.username
)
SELECT
	t.username AS label,
	CASE WHEN t.total_jobs > 0 THEN COALESCE(a.abnormal_jobs, 0) / t.total_jobs * 100 ELSE 0 END AS value,
	COALESCE(a.abnormal_jobs, 0) AS abnormal_jobs,
	t.total_jobs
FROM totals t
LEFT JOIN abnormal_totals a ON a.username = t.username
LEFT JOIN coverage c ON c.username = t.username
WHERE COALESCE(a.abnormal_jobs, 0) > 0 AND COALESCE(c.coverage_complete, false)
ORDER BY value DESC, abnormal_jobs DESC
LIMIT ?`
	if err := database.DB.Raw(query, clusterID, to, from, clusterID, to, from, clusterID, from, to, analysisLimit(panel, 15)).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Label,
			Value: analysisValue(item.Value),
			Fields: map[string]any{
				"abnormal_jobs": item.AbnormalJobs,
				"total_jobs":    item.TotalJobs,
			},
		})
		result.Summary.Total += item.Value
	}
	result.Summary.Count = len(result.Rows)
	return finishAnalysisPanelNoData(result, "no user job alert data found")
}

func runAlertUserChangeAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		Label                    string
		CurrentTotalJobs         float64
		CurrentAbnormalJobs      float64
		CurrentRate              float64
		CurrentMissingJobs       float64
		PreviousTotalJobs        float64
		PreviousAbnormalJobs     float64
		PreviousRate             float64
		PreviousMissingJobs      float64
		CurrentCoverageComplete  bool
		PreviousCoverageComplete bool
		Category                 string
	}
	rows := []row{}
	previousFrom, _ := previousAnalysisPeriod(from, to)
	query := `
WITH jobs AS (
	SELECT COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id, COALESCE(first_observed_at, created_at) AS job_start, last_seen_at AS job_end
	FROM job_currents WHERE cluster_id = ? AND last_seen_at >= ? AND COALESCE(first_observed_at, created_at) < ?
	UNION ALL
	SELECT COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id, COALESCE(first_observed_at, created_at) AS job_start, end_observed_at AS job_end
	FROM job_histories WHERE cluster_id = ? AND end_observed_at >= ? AND COALESCE(first_observed_at, created_at) < ?
), job_agg AS (
	SELECT username,
		COUNT(DISTINCT job_id) FILTER (WHERE job_start < ? AND job_end >= ?)::float AS current_total_jobs,
		COUNT(DISTINCT job_id) FILTER (WHERE job_start < ? AND job_end >= ?)::float AS previous_total_jobs
	FROM jobs WHERE username <> '-' GROUP BY username
), alerts AS (
	SELECT COALESCE(NULLIF(labels->>'user', ''), NULLIF(labels->>'job_user', ''), NULLIF(labels->>'owner', ''), '-') AS username,
		NULLIF(labels->>'job_id', '') AS job_id, occurred_at
	FROM alert_event_histories
	WHERE cluster_id = ? AND action IN ('firing', 'refiring') AND occurred_at >= ? AND occurred_at < ?
		AND NULLIF(labels->>'job_id', '') IS NOT NULL
), known_jobs AS (
	SELECT username, job_id, 'current' AS period FROM jobs
	WHERE job_start < ? AND job_end >= ?
	UNION
	SELECT username, job_id, 'previous' AS period FROM jobs
	WHERE job_start < ? AND job_end >= ?
	UNION
	SELECT username, job_id, 'current' AS period FROM alerts
	WHERE occurred_at >= ? AND occurred_at < ?
	UNION
	SELECT username, job_id, 'previous' AS period FROM alerts
	WHERE occurred_at >= ? AND occurred_at < ?
), known_job_agg AS (
	SELECT username,
		COUNT(DISTINCT job_id) FILTER (WHERE period = 'current')::float AS current_total_jobs,
		COUNT(DISTINCT job_id) FILTER (WHERE period = 'previous')::float AS previous_total_jobs
	FROM known_jobs WHERE username <> '-' GROUP BY username
), alert_agg AS (
	SELECT username,
		COUNT(DISTINCT job_id) FILTER (WHERE occurred_at >= ? AND occurred_at < ?)::float AS current_abnormal_jobs,
		COUNT(DISTINCT job_id) FILTER (WHERE occurred_at >= ? AND occurred_at < ?)::float AS previous_abnormal_jobs
	FROM alerts WHERE username <> '-' GROUP BY username
), users AS (
	SELECT username FROM known_job_agg UNION SELECT username FROM alert_agg
), values AS (
	SELECT u.username AS label,
		COALESCE(j.current_total_jobs, 0) AS current_total_jobs,
		COALESCE(a.current_abnormal_jobs, 0) AS current_abnormal_jobs,
		CASE WHEN COALESCE(j.current_total_jobs, 0) > 0 THEN COALESCE(a.current_abnormal_jobs, 0) / j.current_total_jobs * 100 ELSE 0 END AS current_rate,
		GREATEST(COALESCE(j.current_total_jobs, 0) - COALESCE(archived.current_total_jobs, 0), 0) AS current_missing_jobs,
		COALESCE(j.current_total_jobs, 0) = COALESCE(archived.current_total_jobs, 0) AS current_coverage_complete,
		COALESCE(j.previous_total_jobs, 0) AS previous_total_jobs,
		COALESCE(a.previous_abnormal_jobs, 0) AS previous_abnormal_jobs,
		CASE WHEN COALESCE(j.previous_total_jobs, 0) > 0 THEN COALESCE(a.previous_abnormal_jobs, 0) / j.previous_total_jobs * 100 ELSE 0 END AS previous_rate,
		GREATEST(COALESCE(j.previous_total_jobs, 0) - COALESCE(archived.previous_total_jobs, 0), 0) AS previous_missing_jobs,
		COALESCE(j.previous_total_jobs, 0) = COALESCE(archived.previous_total_jobs, 0) AS previous_coverage_complete
	FROM users u
	LEFT JOIN known_job_agg j USING (username)
	LEFT JOIN job_agg archived USING (username)
	LEFT JOIN alert_agg a USING (username)
), categorized AS (
	SELECT *, CASE
	WHEN current_abnormal_jobs > 0 AND NOT current_coverage_complete THEN 'coverage_incomplete'
	WHEN current_abnormal_jobs > 0 AND previous_abnormal_jobs > 0 AND NOT previous_coverage_complete THEN 'baseline_unavailable'
	WHEN current_total_jobs = 0 AND previous_abnormal_jobs > 0 THEN 'no_activity'
	WHEN current_total_jobs > 0 AND current_abnormal_jobs = 0 AND previous_abnormal_jobs > 0 THEN 'recovered'
	WHEN current_abnormal_jobs > 0 AND previous_total_jobs = 0 AND previous_abnormal_jobs = 0 THEN 'baseline_unavailable'
	WHEN current_abnormal_jobs > 0 AND previous_abnormal_jobs = 0 THEN 'new'
	WHEN current_abnormal_jobs < previous_abnormal_jobs OR current_rate < previous_rate THEN 'improved'
	WHEN current_abnormal_jobs > 0 AND previous_abnormal_jobs > 0 THEN 'persistent'
	ELSE 'unchanged' END AS category FROM values
)
SELECT * FROM categorized
WHERE current_abnormal_jobs > 0 OR previous_abnormal_jobs > 0
ORDER BY CASE category WHEN 'coverage_incomplete' THEN 1 WHEN 'new' THEN 2 WHEN 'persistent' THEN 3 WHEN 'improved' THEN 4 WHEN 'recovered' THEN 5 WHEN 'baseline_unavailable' THEN 6 WHEN 'no_activity' THEN 7 ELSE 8 END,
	current_abnormal_jobs DESC, current_rate DESC, label
LIMIT ?`
	args := []any{
		clusterID, previousFrom, to, clusterID, previousFrom, to,
		to, from, from, previousFrom,
		clusterID, previousFrom, to,
		to, from, from, previousFrom, from, to, previousFrom, from,
		from, to, previousFrom, from,
		analysisLimit(panel, 500),
	}
	if err := database.DB.Raw(query, args...).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		currentRateAvailable := analysisRateAvailable(item.CurrentAbnormalJobs, item.CurrentTotalJobs, item.CurrentCoverageComplete)
		previousRateAvailable := analysisRateAvailable(item.PreviousAbnormalJobs, item.PreviousTotalJobs, item.PreviousCoverageComplete)
		fields := map[string]any{
			"current_total_jobs": item.CurrentTotalJobs, "current_abnormal_jobs": item.CurrentAbnormalJobs, "current_rate": analysisOptionalValue(item.CurrentRate, currentRateAvailable),
			"current_missing_jobs":      item.CurrentMissingJobs,
			"current_coverage_complete": item.CurrentCoverageComplete,
			"previous_total_jobs":       item.PreviousTotalJobs, "previous_abnormal_jobs": item.PreviousAbnormalJobs, "previous_rate": analysisOptionalValue(item.PreviousRate, previousRateAvailable),
			"previous_missing_jobs":      item.PreviousMissingJobs,
			"previous_coverage_complete": item.PreviousCoverageComplete,
			"abnormal_job_delta":         item.CurrentAbnormalJobs - item.PreviousAbnormalJobs,
			"category":                   item.Category, "baseline_comparable": currentRateAvailable && previousRateAvailable,
		}
		if currentRateAvailable && previousRateAvailable {
			fields["rate_delta"] = item.CurrentRate - item.PreviousRate
		}
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label:  item.Label,
			Value:  analysisOptionalValue(item.CurrentRate, currentRateAvailable),
			Fields: fields,
		})
	}
	result.Summary.Count = len(result.Rows)
	return finishAnalysisPanelNoData(result, "no affected users found in current or previous period")
}

func runAlertUserCoverageReasonsAnalysis(ctx context.Context, panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	rows := []alertUserCoverageEvidence{}
	previousFrom, _ := previousAnalysisPeriod(from, to)
	query := `
WITH params AS (
	SELECT ?::bigint AS cluster_id
), periods AS (
	SELECT 'current'::text AS period, ?::timestamptz AS window_start, ?::timestamptz AS window_end
	UNION ALL
	SELECT 'previous'::text, ?::timestamptz, ?::timestamptz
), alerts AS (
	SELECT p.period, p.window_start, p.window_end,
		COALESCE(NULLIF(e.labels->>'user', ''), NULLIF(e.labels->>'job_user', ''), NULLIF(e.labels->>'owner', ''), '-') AS username,
		NULLIF(e.labels->>'job_id', '') AS job_id,
		MIN(e.occurred_at) AS first_alert_at,
		MAX(e.occurred_at) AS last_alert_at
	FROM periods p CROSS JOIN params cfg JOIN alert_event_histories e ON e.cluster_id = cfg.cluster_id
	WHERE e.action IN ('firing', 'refiring') AND e.occurred_at >= p.window_start AND e.occurred_at < p.window_end
		AND NULLIF(e.labels->>'job_id', '') IS NOT NULL
	GROUP BY p.period, p.window_start, p.window_end, 4, 5
), missing AS (
	SELECT a.* FROM alerts a CROSS JOIN params cfg
	WHERE NOT EXISTS (
		SELECT 1 FROM job_currents j
		WHERE j.cluster_id = cfg.cluster_id AND j.job_id = a.job_id
			AND COALESCE(NULLIF(j."user", ''), NULLIF(j.labels->>'user', ''), NULLIF(j.values->>'job.user', ''), '-') = a.username
			AND COALESCE(j.first_observed_at, j.created_at) < a.window_end AND j.last_seen_at >= a.window_start
	) AND NOT EXISTS (
		SELECT 1 FROM job_histories h
		WHERE h.cluster_id = cfg.cluster_id AND h.job_id = a.job_id
			AND COALESCE(NULLIF(h."user", ''), NULLIF(h.labels->>'user', ''), NULLIF(h.values->>'job.user', ''), '-') = a.username
			AND COALESCE(h.first_observed_at, h.created_at) < a.window_end AND h.end_observed_at >= a.window_start
	)
), candidate_ids AS (
	SELECT DISTINCT job_id FROM missing
), array_parents AS (
	SELECT job_id AS child_job_id, split_part(job_id, '_', 1) AS parent_job_id
	FROM candidate_ids WHERE job_id ~ '^[0-9]+_[0-9]+$'
), current_evidence AS (
	SELECT j.job_id, COALESCE(NULLIF(j."user", ''), NULLIF(j.labels->>'user', ''), NULLIF(j.values->>'job.user', ''), '-') AS username
	FROM job_currents j CROSS JOIN params cfg JOIN candidate_ids ids ON ids.job_id = j.job_id
	WHERE j.cluster_id = cfg.cluster_id
), history_evidence AS (
	SELECT j.job_id, COALESCE(NULLIF(j."user", ''), NULLIF(j.labels->>'user', ''), NULLIF(j.values->>'job.user', ''), '-') AS username
	FROM job_histories j CROSS JOIN params cfg JOIN candidate_ids ids ON ids.job_id = j.job_id
	WHERE j.cluster_id = cfg.cluster_id
), sample_evidence AS (
	SELECT DISTINCT s.job_id
	FROM job_history_samples s CROSS JOIN params cfg JOIN candidate_ids ids ON ids.job_id = s.job_id
	WHERE s.cluster_id = cfg.cluster_id
), node_sample_evidence AS (
	SELECT DISTINCT s.job_id
	FROM job_node_history_samples s CROSS JOIN params cfg JOIN candidate_ids ids ON ids.job_id = s.job_id
	WHERE s.cluster_id = cfg.cluster_id
), event_evidence AS (
	SELECT DISTINCT e.job_id
	FROM job_events e CROSS JOIN params cfg JOIN candidate_ids ids ON ids.job_id = e.job_id
	WHERE e.cluster_id = cfg.cluster_id
), parent_source_ids AS (
	SELECT job_id FROM current_evidence
	UNION SELECT job_id FROM history_evidence
	UNION SELECT job_id FROM sample_evidence
), array_parent_evidence AS (
	SELECT DISTINCT p.child_job_id
	FROM array_parents p JOIN parent_source_ids source ON source.job_id = p.parent_job_id
)
SELECT m.period, m.username, m.job_id,
	EXISTS (SELECT 1 FROM current_evidence j WHERE j.job_id = m.job_id AND j.username = m.username) AS current_user_match,
	EXISTS (SELECT 1 FROM history_evidence j WHERE j.job_id = m.job_id AND j.username = m.username) AS history_user_match,
	EXISTS (SELECT 1 FROM current_evidence j WHERE j.job_id = m.job_id) AS current_record,
	EXISTS (SELECT 1 FROM history_evidence j WHERE j.job_id = m.job_id) AS history_record,
	EXISTS (SELECT 1 FROM sample_evidence j WHERE j.job_id = m.job_id) AS job_sample,
	EXISTS (SELECT 1 FROM node_sample_evidence j WHERE j.job_id = m.job_id) AS node_sample,
	EXISTS (SELECT 1 FROM event_evidence j WHERE j.job_id = m.job_id) AS job_event,
	EXISTS (SELECT 1 FROM array_parent_evidence j WHERE j.child_job_id = m.job_id) AS array_parent,
	EXISTS (SELECT 1 FROM job_accounting_alert_recovery_attempts r
		CROSS JOIN params cfg WHERE r.cluster_id = cfg.cluster_id AND r.job_id = m.job_id) AS accounting_recovery_attempted,
	m.first_alert_at, m.last_alert_at
FROM missing m
ORDER BY m.period, m.last_alert_at DESC, m.job_id`
	args := []any{
		clusterID, from, to, previousFrom, from,
	}
	queryCtx, cancel := context.WithTimeout(ctx, analysisUserCoverageReasonsQueryTimeout)
	defer cancel()
	err := database.DB.WithContext(queryCtx).Transaction(func(tx *gorm.DB) error {
		// This diagnostic query uses several small, candidate-scoped CTEs. On
		// production-sized estimates PostgreSQL may JIT-compile the expression
		// tree, which costs more than executing the bounded indexed lookups.
		if err := tx.Exec("SET TRANSACTION READ ONLY").Error; err != nil {
			return err
		}
		if err := tx.Exec("SET LOCAL jit = off").Error; err != nil {
			return err
		}
		return tx.Raw(query, args...).Scan(&rows).Error
	})
	if err != nil {
		return analysisPanelError(panel, err.Error())
	}
	counts := aggregateAlertUserCoverageReasons(rows)
	for _, item := range counts {
		periodLabel := "当前周期"
		windowStart, windowEnd := from, to
		if item.Period == "previous" {
			periodLabel = "上一周期"
			windowStart, windowEnd = previousAnalysisPeriod(from, to)
		}
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Reason,
			Value: analysisValue(item.Pairs),
			Fields: map[string]any{
				"reason": item.Reason, "alert_job_user_pairs": item.Pairs, "distinct_job_ids": item.Jobs,
				"affected_users": item.Users, "percentage": item.Percentage,
				"first_alert_at": item.FirstAlertAt, "last_alert_at": item.LastAlertAt,
				"period": item.Period, "period_label": periodLabel,
				"cluster_id": clusterID, "range_start": windowStart, "range_end": windowEnd,
			},
		})
		result.Summary.Total += item.Pairs
	}
	result.Summary.Count = len(result.Rows)
	return finishAnalysisPanelNoData(result, "当前及上一周期内告警作业均能匹配作业记录，或暂无带用户身份的告警作业")
}

type alertUserCoverageEvidence struct {
	Period                      string
	Username                    string
	JobID                       string
	CurrentUserMatch            bool
	HistoryUserMatch            bool
	CurrentRecord               bool
	HistoryRecord               bool
	JobSample                   bool
	NodeSample                  bool
	JobEvent                    bool
	ArrayParent                 bool
	AccountingRecoveryAttempted bool
	FirstAlertAt                *time.Time
	LastAlertAt                 *time.Time
}

type alertUserCoverageCount struct {
	Period       string
	Reason       string
	Pairs        float64
	Jobs         float64
	Users        float64
	Percentage   float64
	FirstAlertAt *time.Time
	LastAlertAt  *time.Time
}

func classifyAlertUserCoverageReason(item alertUserCoverageEvidence) string {
	switch {
	case item.Username == "-":
		return "user_identity_missing"
	case item.CurrentUserMatch || item.HistoryUserMatch:
		return "record_outside_selected_window"
	case item.CurrentRecord || item.HistoryRecord:
		return "job_id_present_user_mismatch"
	case item.JobSample:
		return "job_sample_without_summary"
	case item.NodeSample:
		return "node_sample_without_job_summary"
	case item.JobEvent:
		return "job_event_without_summary"
	case item.ArrayParent:
		return "array_parent_identity_candidate"
	case item.AccountingRecoveryAttempted:
		return "accounting_recovery_no_persistable_record"
	default:
		return "no_retained_record_unknown"
	}
}

func aggregateAlertUserCoverageReasons(rows []alertUserCoverageEvidence) []alertUserCoverageCount {
	type accumulator struct {
		item  alertUserCoverageCount
		jobs  map[string]struct{}
		users map[string]struct{}
	}
	byKey := make(map[string]*accumulator)
	periodTotals := make(map[string]float64)
	for _, row := range rows {
		reason := classifyAlertUserCoverageReason(row)
		key := row.Period + "\x00" + reason
		current := byKey[key]
		if current == nil {
			current = &accumulator{
				item: alertUserCoverageCount{Period: row.Period, Reason: reason, FirstAlertAt: row.FirstAlertAt, LastAlertAt: row.LastAlertAt},
				jobs: make(map[string]struct{}), users: make(map[string]struct{}),
			}
			byKey[key] = current
		}
		current.item.Pairs++
		current.jobs[row.JobID] = struct{}{}
		if row.Username != "-" {
			current.users[row.Username] = struct{}{}
		}
		if row.FirstAlertAt != nil && (current.item.FirstAlertAt == nil || row.FirstAlertAt.Before(*current.item.FirstAlertAt)) {
			current.item.FirstAlertAt = row.FirstAlertAt
		}
		if row.LastAlertAt != nil && (current.item.LastAlertAt == nil || row.LastAlertAt.After(*current.item.LastAlertAt)) {
			current.item.LastAlertAt = row.LastAlertAt
		}
		periodTotals[row.Period]++
	}

	result := make([]alertUserCoverageCount, 0, len(byKey))
	for _, current := range byKey {
		current.item.Jobs = float64(len(current.jobs))
		current.item.Users = float64(len(current.users))
		if total := periodTotals[current.item.Period]; total > 0 {
			current.item.Percentage = math.Round(current.item.Pairs/total*10000) / 100
		}
		result = append(result, current.item)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Period != result[j].Period {
			return result[i].Period < result[j].Period
		}
		if result[i].Pairs != result[j].Pairs {
			return result[i].Pairs > result[j].Pairs
		}
		return result[i].Reason < result[j].Reason
	})
	return result
}

func runAlertUserJobAbnormalTimeRatioAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		Label           string
		Value           float64
		AbnormalSeconds float64
		RuntimeSeconds  float64
		AbnormalJobs    float64
		TotalJobs       float64
	}
	rows := []row{}
	query := `
WITH job_rows AS (
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id,
		GREATEST(COALESCE(start_time, first_observed_at, created_at), ?::timestamptz) AS run_start,
		LEAST(last_seen_at, ?::timestamptz) AS run_end
	FROM job_currents
	WHERE cluster_id = ?
		AND COALESCE(first_observed_at, created_at) < ?
		AND last_seen_at >= ?
	UNION
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id,
		GREATEST(COALESCE(start_time, first_observed_at, created_at), ?::timestamptz) AS run_start,
		LEAST(end_observed_at, ?::timestamptz) AS run_end
	FROM job_histories
	WHERE cluster_id = ?
		AND COALESCE(first_observed_at, created_at) < ?
		AND end_observed_at >= ?
), job_multiranges AS (
	SELECT username, job_id, range_agg(tstzrange(run_start, run_end, '[)')) AS ranges
	FROM job_rows WHERE run_end > run_start
	GROUP BY username, job_id
), jobs AS (
	SELECT username, job_id, unnest(ranges) AS run_range
	FROM job_multiranges
), ordered_alerts AS (
	SELECT
		COALESCE(NULLIF(labels->>'user', ''), NULLIF(labels->>'job_user', ''), NULLIF(labels->>'owner', ''), '-') AS username,
		NULLIF(labels->>'job_id', '') AS job_id,
		alert_event_id, action, occurred_at,
		fingerprint,
		LAG(action) OVER (PARTITION BY fingerprint ORDER BY occurred_at, id) AS previous_action,
		MIN(occurred_at) FILTER (WHERE action = 'resolved') OVER (
			PARTITION BY fingerprint ORDER BY occurred_at, id ROWS BETWEEN CURRENT ROW AND UNBOUNDED FOLLOWING
		) AS next_resolved_at
	FROM alert_event_histories
	WHERE cluster_id = ?
		AND NULLIF(labels->>'job_id', '') IS NOT NULL
), alerts AS (
	SELECT username, job_id,
		GREATEST(occurred_at, ?::timestamptz) AS alert_start,
		LEAST(COALESCE(next_resolved_at, ?::timestamptz), ?::timestamptz) AS alert_end
	FROM ordered_alerts
	WHERE action IN ('firing', 'refiring')
		AND COALESCE(previous_action, 'resolved') NOT IN ('firing', 'refiring')
		AND (
			next_resolved_at IS NOT NULL
			OR EXISTS (
				SELECT 1 FROM alert_events current_event
				WHERE current_event.id = ordered_alerts.alert_event_id
					AND (current_event.status IN ('firing', 'pending') OR current_event.resolved_at > ?::timestamptz)
			)
		)
		AND occurred_at < ?
		AND COALESCE(next_resolved_at, ?::timestamptz) >= ?
),
runtime AS (
	SELECT
		username,
		COUNT(DISTINCT job_id)::float AS total_jobs,
		SUM(EXTRACT(EPOCH FROM (upper(run_range) - lower(run_range)))) AS runtime_seconds
	FROM jobs
	GROUP BY username
),
alert_job_overlaps AS (
	SELECT a.username, a.job_id,
		tstzrange(GREATEST(a.alert_start, lower(j.run_range)), LEAST(a.alert_end, upper(j.run_range)), '[)') AS overlap_range
	FROM alerts a
	JOIN jobs j ON j.username = a.username AND j.job_id = a.job_id
		AND a.alert_start < upper(j.run_range) AND a.alert_end > lower(j.run_range)
), abnormal_multiranges AS (
	SELECT username, job_id, range_agg(overlap_range) AS ranges
	FROM alert_job_overlaps WHERE NOT isempty(overlap_range)
	GROUP BY username, job_id
), abnormal_ranges AS (
	SELECT username, job_id, unnest(ranges) AS abnormal_range
	FROM abnormal_multiranges
),
abnormal AS (
	SELECT
		username,
		COUNT(DISTINCT job_id)::float AS abnormal_jobs,
		SUM(EXTRACT(EPOCH FROM (upper(abnormal_range) - lower(abnormal_range)))) AS abnormal_seconds
	FROM abnormal_ranges
	GROUP BY username
), coverage AS (
	SELECT a.username,
		COUNT(*) FILTER (WHERE j.job_id IS NULL) = 0 AS runtime_covered
	FROM (SELECT DISTINCT username, job_id FROM alerts WHERE username <> '-') a
	LEFT JOIN (SELECT DISTINCT username, job_id FROM jobs) j
		ON j.username = a.username AND j.job_id = a.job_id
	GROUP BY a.username
)
SELECT
	r.username AS label,
	CASE WHEN COALESCE(r.runtime_seconds, 0) > 0 THEN COALESCE(a.abnormal_seconds, 0) / r.runtime_seconds * 100 ELSE 0 END AS value,
	COALESCE(a.abnormal_seconds, 0) AS abnormal_seconds,
	COALESCE(r.runtime_seconds, 0) AS runtime_seconds,
	COALESCE(a.abnormal_jobs, 0) AS abnormal_jobs,
	r.total_jobs
FROM runtime r
LEFT JOIN abnormal a ON a.username = r.username
JOIN coverage c ON c.username = r.username AND c.runtime_covered
WHERE COALESCE(a.abnormal_seconds, 0) > 0
ORDER BY value DESC, abnormal_seconds DESC
LIMIT ?`
	args := []any{from, to, clusterID, to, from, from, to, clusterID, to, from, clusterID, from, to, to, to, to, from, to, analysisLimit(panel, 15)}
	if err := database.DB.Raw(query, args...).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Label,
			Value: analysisValue(item.Value),
			Fields: map[string]any{
				"abnormal_seconds": item.AbnormalSeconds,
				"runtime_seconds":  item.RuntimeSeconds,
				"abnormal_jobs":    item.AbnormalJobs,
				"total_jobs":       item.TotalJobs,
			},
		})
		result.Summary.Total += item.Value
	}
	result.Summary.Count = len(result.Rows)
	return finishAnalysisPanelNoData(result, "no user job alert duration data found")
}

func newAnalysisPanelResult(panel AnalysisPanelConfig) AnalysisPanelResult {
	return AnalysisPanelResult{
		AnalysisPanelConfig: panel,
		Status:              "normal",
		Rows:                []AnalysisDataRow{},
	}
}

func analysisValue(value float64) *float64 {
	return &value
}

func analysisOptionalValue(value float64, available bool) *float64 {
	if !available {
		return nil
	}
	return analysisValue(value)
}

func analysisRateAvailable(numerator float64, denominator float64, sourceComplete bool) bool {
	return sourceComplete && !math.IsNaN(numerator) && !math.IsInf(numerator, 0) &&
		!math.IsNaN(denominator) && !math.IsInf(denominator, 0) &&
		denominator > 0 && numerator >= 0 && numerator <= denominator
}

func analysisPanelError(panel AnalysisPanelConfig, message string) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	result.Status = "error"
	result.Message = message
	return result
}

func finishAnalysisPanelNoData(result AnalysisPanelResult, message string) AnalysisPanelResult {
	if len(result.Rows) == 0 {
		result.Status = "no_data"
		result.Message = message
	}
	return result
}

func analysisLimit(panel AnalysisPanelConfig, fallback int) int {
	if panel.Limit > 0 {
		return panel.Limit
	}
	return fallback
}

func channelTypeDisplayName(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "platform":
		return "平台消息"
	case "email":
		return "邮件"
	case "user_email":
		return "用户邮件"
	case "webhook":
		return "Webhook"
	default:
		if strings.TrimSpace(value) == "" {
			return "-"
		}
		return value
	}
}

func analysisSampleStepSeconds(panel AnalysisPanelConfig, analysisRange string) int {
	if panel.RangeStepSeconds != nil && panel.RangeStepSeconds[analysisRange] > 0 {
		return panel.RangeStepSeconds[analysisRange]
	}
	if panel.SampleStepSeconds > 0 {
		return panel.SampleStepSeconds
	}
	switch analysisRange {
	case "365d":
		return 43200
	case "180d":
		return 21600
	case "30d":
		return 3600
	case "7d":
		return 900
	case "24h":
		return 300
	case "6h":
		return 120
	default:
		return 60
	}
}

func analysisVariableID(key string) (uint, bool) {
	if strings.TrimSpace(key) == "" {
		return 0, false
	}
	var variable models.PlatformVariable
	err := database.DB.
		Select("id").
		Where("key = ? AND enabled = ?", key, true).
		First(&variable).Error
	return variable.ID, err == nil && variable.ID > 0
}

func analysisWindowCondition(condition string) (string, string, bool) {
	switch strings.ToLower(strings.TrimSpace(condition)) {
	case "lte", "lt", "low":
		return "<=", "value ASC", true
	case "gte", "gt", "high":
		return ">=", "value DESC", true
	default:
		return "", "", false
	}
}

func analysisAggregateExpression(op string, metricField string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(op)) {
	case "count":
		return fmt.Sprintf("COUNT(DISTINCT %s)", metricField), true
	case "sum":
		return fmt.Sprintf("COALESCE(SUM(%s), 0)", metricField), true
	case "avg":
		return fmt.Sprintf("COALESCE(AVG(%s), 0)", metricField), true
	case "max":
		return fmt.Sprintf("COALESCE(MAX(%s), 0)", metricField), true
	default:
		return "", false
	}
}
