package api

import (
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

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

func runAnalysisPanelQuery(panel AnalysisPanelConfig, clusterID uint, analysisRange string, from time.Time, to time.Time) AnalysisPanelResult {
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
	case "alert_job_abnormal_type":
		return runAlertJobAbnormalTypeAnalysis(panel, clusterID, from, to)
	case "alert_node_abnormal_rate":
		return runAlertNodeAbnormalRateAnalysis(panel, clusterID, from, to)
	case "alert_notification_delivery_count":
		return runAlertNotificationDeliveryCountAnalysis(panel, clusterID, from, to)
	case "alert_notification_recovery_rate":
		return runAlertNotificationRecoveryRateAnalysis(panel, clusterID, from, to)
	case "alert_notification_recovery_duration":
		return runAlertNotificationRecoveryDurationAnalysis(panel, clusterID, from, to)
	case "alert_user_job_abnormal_rate":
		return runAlertUserJobAbnormalRateAnalysis(panel, clusterID, from, to)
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
		result.Rows = append(result.Rows, AnalysisDataRow{Label: item.Label, Value: item.Value})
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
	type row struct{ TotalJobs, AbnormalJobs, Rate float64 }
	item := row{}
	query := `
WITH jobs AS (
	SELECT job_id FROM job_currents WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) <= ? AND last_seen_at >= ?
	UNION
	SELECT job_id FROM job_histories WHERE cluster_id = ? AND COALESCE(first_observed_at, created_at) <= ? AND end_observed_at >= ?
), abnormal AS (
	SELECT DISTINCT COALESCE(NULLIF(labels->>'job_id', ''), hostname) AS job_id
	FROM alert_events
	WHERE cluster_id = ? AND COALESCE(first_fired_at, created_at) <= ?
		AND COALESCE(resolved_at, last_fired_at, updated_at) >= ?
		AND (labels->>'job_id' IS NOT NULL OR metric_key ILIKE '%job%' OR title ILIKE '%作业%')
)
SELECT COUNT(DISTINCT j.job_id)::float AS total_jobs,
	COUNT(DISTINCT j.job_id) FILTER (WHERE a.job_id IS NOT NULL)::float AS abnormal_jobs,
	CASE WHEN COUNT(DISTINCT j.job_id) > 0 THEN COUNT(DISTINCT j.job_id) FILTER (WHERE a.job_id IS NOT NULL)::float / COUNT(DISTINCT j.job_id)::float * 100 ELSE 0 END AS rate
FROM jobs j LEFT JOIN abnormal a ON a.job_id = j.job_id`
	if err := database.DB.Raw(query, clusterID, to, from, clusterID, to, from, clusterID, to, from).Scan(&item).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	result.Rows = append(result.Rows, AnalysisDataRow{Label: "异常作业率", Value: item.Rate, Fields: map[string]any{"total_jobs": item.TotalJobs, "abnormal_jobs": item.AbnormalJobs}})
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
	FROM alert_events e LEFT JOIN alert_rules ar ON ar.id = e.alert_rule_id
	WHERE e.cluster_id = ? AND COALESCE(e.first_fired_at, e.created_at) <= ?
		AND COALESCE(e.resolved_at, e.last_fired_at, e.updated_at) >= ?
		AND (e.labels->>'job_id' IS NOT NULL OR e.metric_key ILIKE '%job%' OR e.title ILIKE '%作业%')
	GROUP BY label ORDER BY value DESC LIMIT ?`
	if err := database.DB.Raw(query, clusterID, to, from, analysisLimit(panel, 20)).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{Label: item.Label, Value: item.Value})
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
WITH jobs AS (
	SELECT
		job_id,
		COALESCE(start_time, first_observed_at) AS run_start,
		last_seen_at AS run_end,
		values
	FROM job_currents
	WHERE cluster_id = ?
		AND active = true
		AND state = 'RUNNING'
		AND COALESCE(start_time, first_observed_at) <= ?
		AND last_seen_at >= ?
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
			AND p.subject_key = j.job_id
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
	args := []any{clusterID, to, from, programVariableID, clusterID, from, to, limit}
	if err := database.DB.Raw(query, args...).Scan(&rows).Error; err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{Label: item.Label, Value: item.Value})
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
		AND s.observed_at >= ? AND s.observed_at <= ?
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
raw_samples AS (
	SELECT
		s.label,
		s.value_number,
		s.observed_at,
		COALESCE(NULLIF(s.sample_user, ''), NULLIF(j.values->>'job.user', ''), NULLIF(j.labels->>'user', ''), NULLIF(j.user, ''), '-') AS "user",
		COALESCE(NULLIF(s.sample_partition, ''), NULLIF(j.partition, ''), '-') AS partition,
		j.state,
		COALESCE(j.elapsed_seconds, 0) AS elapsed,
		CASE WHEN s.value_number %s ? THEN 1 ELSE 0 END AS matched,
		SUM(CASE WHEN s.value_number %s ? THEN 0 ELSE 1 END) OVER (PARTITION BY s.label ORDER BY s.observed_at) AS streak_group
	FROM sample_points AS s
	JOIN job_currents j ON j.cluster_id = ? AND j.job_id = s.label AND j.active = ? AND j.state = ?
	WHERE 1 = 1
		%s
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
LIMIT ?`, conditionSQL, conditionSQL, elapsedFilter, valueOrderSQL, valueOrderSQL)
	if err := database.DB.Raw(query, args...).Scan(&rows).Error; err != nil {
		result.Status = "error"
		result.Message = err.Error()
		return result
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Label,
			Value: item.Value,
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
		AND s.observed_at >= ? AND s.observed_at <= ?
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
raw_samples AS (
	SELECT
		s.label,
		s.value_number,
		s.observed_at,
		COALESCE(NULLIF(s.sample_user, ''), NULLIF(j.values->>'job.user', ''), NULLIF(j.labels->>'user', ''), NULLIF(j.user, ''), '-') AS "user",
		COALESCE(NULLIF(s.sample_partition, ''), NULLIF(j.partition, ''), '-') AS partition,
		j.state,
		COALESCE(j.elapsed_seconds, 0) AS elapsed,
		CASE WHEN s.value_number %s ? THEN 1 ELSE 0 END AS matched,
		SUM(CASE WHEN s.value_number %s ? THEN 0 ELSE 1 END) OVER (PARTITION BY s.label ORDER BY s.observed_at) AS streak_group
	FROM sample_points AS s
	JOIN job_currents j ON j.cluster_id = ? AND j.job_id = s.label AND j.active = ? AND j.state = ?
	WHERE 1 = 1
		%s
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
LIMIT ?`, conditionSQL, conditionSQL, elapsedFilter, valueOrderSQL, valueOrderSQL)
	if err := database.DB.Raw(query, args...).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Label,
			Value: item.Value,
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
		AbnormalNodes float64
		TotalNodes    float64
		Rate          float64
	}
	item := row{}
	query := `
WITH node_total AS (
	SELECT COUNT(*)::float AS total_nodes
	FROM nodes
	WHERE cluster_id = ?
),
abnormal AS (
	SELECT COUNT(DISTINCT COALESCE(NULLIF(hostname, ''), node_id::text))::float AS abnormal_nodes
	FROM alert_events
	WHERE cluster_id = ?
		AND (
			node_id IS NOT NULL
			OR metric_key ILIKE '%node%'
			OR title ILIKE '%节点%'
			OR title ILIKE '%Slurm%'
		)
		AND COALESCE(first_fired_at, created_at) <= ?
		AND COALESCE(resolved_at, last_fired_at, updated_at) >= ?
)
SELECT
	COALESCE(a.abnormal_nodes, 0) AS abnormal_nodes,
	COALESCE(t.total_nodes, 0) AS total_nodes,
	CASE WHEN COALESCE(t.total_nodes, 0) > 0 THEN COALESCE(a.abnormal_nodes, 0) / t.total_nodes * 100 ELSE 0 END AS rate
FROM node_total t CROSS JOIN abnormal a`
	if err := database.DB.Raw(query, clusterID, clusterID, to, from).Scan(&item).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	result.Rows = append(result.Rows, AnalysisDataRow{
		Label: "异常节点率",
		Value: item.Rate,
		Fields: map[string]any{
			"abnormal_nodes": item.AbnormalNodes,
			"total_nodes":    item.TotalNodes,
		},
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
SELECT
	COALESCE(NULLIF(d.channel_type, ''), NULLIF(c.type, ''), d.channel_key, '-') AS label,
	COUNT(*)::float AS value,
	COALESCE(SUM(GREATEST(d.alert_count, 1)), 0)::float AS alert_count,
	COUNT(*) FILTER (WHERE d.status = 'success')::float AS success,
	COUNT(*) FILTER (WHERE d.status = 'failed')::float AS failed
FROM alert_notification_deliveries d
LEFT JOIN alert_notification_channels c ON c.id = d.channel_id
LEFT JOIN alert_events e ON e.id = d.alert_event_id
WHERE d.created_at >= ? AND d.created_at <= ?
	AND (e.cluster_id = ? OR e.cluster_id IS NULL)
GROUP BY label
ORDER BY value DESC
LIMIT ?`
	if err := database.DB.Raw(query, from, to, clusterID, analysisLimit(panel, 20)).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: channelTypeDisplayName(item.Label),
			Value: item.Value,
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
WITH first_notice AS (
	SELECT
		d.alert_event_id,
		MIN(d.sent_at) AS first_notified_at
	FROM alert_notification_deliveries d
	JOIN alert_events e ON e.id = d.alert_event_id
	WHERE e.cluster_id = ?
		AND d.status = 'success'
		AND d.sent_at IS NOT NULL
		AND d.sent_at >= ? AND d.sent_at <= ?
		AND d.notify_action IN ('firing', 'digest', 'digest_member')
	GROUP BY d.alert_event_id
),
windows(label, hours) AS (
	VALUES ('24h', 24::float), ('72h', 72::float), ('7d', 168::float)
)
SELECT
	w.label,
	w.hours,
	COUNT(fn.alert_event_id)::float AS notified,
	COUNT(fn.alert_event_id) FILTER (
		WHERE e.resolved_at IS NOT NULL
			AND e.resolved_at >= fn.first_notified_at
			AND e.resolved_at <= fn.first_notified_at + (w.hours || ' hours')::interval
	)::float AS recovered,
	CASE WHEN COUNT(fn.alert_event_id) > 0
		THEN COUNT(fn.alert_event_id) FILTER (
			WHERE e.resolved_at IS NOT NULL
				AND e.resolved_at >= fn.first_notified_at
				AND e.resolved_at <= fn.first_notified_at + (w.hours || ' hours')::interval
		)::float / COUNT(fn.alert_event_id)::float * 100
		ELSE 0
	END AS rate
FROM windows w
CROSS JOIN first_notice fn
JOIN alert_events e ON e.id = fn.alert_event_id
GROUP BY w.label, w.hours
ORDER BY w.hours`
	if err := database.DB.Raw(query, clusterID, from, to).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Label,
			Value: item.Rate,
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

func runAlertNotificationRecoveryDurationAnalysis(panel AnalysisPanelConfig, clusterID uint, from time.Time, to time.Time) AnalysisPanelResult {
	result := newAnalysisPanelResult(panel)
	type row struct {
		Label string
		Value float64
		Count float64
	}
	rows := []row{}
	query := `
WITH first_notice AS (
	SELECT
		d.alert_event_id,
		MIN(d.sent_at) AS first_notified_at
	FROM alert_notification_deliveries d
	JOIN alert_events e ON e.id = d.alert_event_id
	WHERE e.cluster_id = ?
		AND d.status = 'success'
		AND d.sent_at IS NOT NULL
		AND d.sent_at >= ? AND d.sent_at <= ?
		AND d.notify_action IN ('firing', 'digest', 'digest_member')
	GROUP BY d.alert_event_id
)
SELECT
	COALESCE(NULLIF(ar.name, ''), NULLIF(ar.key, ''), e.metric_key, '-') AS label,
	AVG(EXTRACT(EPOCH FROM (e.resolved_at - fn.first_notified_at))) AS value,
	COUNT(*)::float AS count
FROM first_notice fn
JOIN alert_events e ON e.id = fn.alert_event_id
LEFT JOIN alert_rules ar ON ar.id = e.alert_rule_id
WHERE e.resolved_at IS NOT NULL
	AND e.resolved_at >= fn.first_notified_at
GROUP BY label
ORDER BY value DESC
LIMIT ?`
	if err := database.DB.Raw(query, clusterID, from, to, analysisLimit(panel, 10)).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Label,
			Value: item.Value,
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
		AND COALESCE(first_observed_at, created_at) <= ?
		AND last_seen_at >= ?
	UNION
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id
	FROM job_histories
	WHERE cluster_id = ?
		AND COALESCE(first_observed_at, created_at) <= ?
		AND end_observed_at >= ?
),
abnormal AS (
	SELECT DISTINCT
		COALESCE(NULLIF(labels->>'user', ''), NULLIF(labels->>'job_user', ''), NULLIF(labels->>'owner', ''), '-') AS username,
		COALESCE(NULLIF(labels->>'job_id', ''), hostname) AS job_id
	FROM alert_events
	WHERE cluster_id = ?
		AND COALESCE(first_fired_at, created_at) <= ?
		AND COALESCE(resolved_at, last_fired_at, updated_at) >= ?
		AND COALESCE(NULLIF(labels->>'job_id', ''), hostname, '') <> ''
		AND (
			labels->>'job_id' IS NOT NULL
			OR metric_key ILIKE '%job%'
			OR title ILIKE '%作业%'
		)
),
totals AS (
	SELECT username, COUNT(DISTINCT job_id)::float AS total_jobs
	FROM jobs
	GROUP BY username
),
abnormal_totals AS (
	SELECT j.username, COUNT(DISTINCT j.job_id)::float AS abnormal_jobs
	FROM jobs j
	JOIN abnormal a ON a.username = j.username AND a.job_id = j.job_id
	GROUP BY j.username
)
SELECT
	t.username AS label,
	CASE WHEN t.total_jobs > 0 THEN COALESCE(a.abnormal_jobs, 0) / t.total_jobs * 100 ELSE 0 END AS value,
	COALESCE(a.abnormal_jobs, 0) AS abnormal_jobs,
	t.total_jobs
FROM totals t
LEFT JOIN abnormal_totals a ON a.username = t.username
WHERE COALESCE(a.abnormal_jobs, 0) > 0
ORDER BY value DESC, abnormal_jobs DESC
LIMIT ?`
	if err := database.DB.Raw(query, clusterID, to, from, clusterID, to, from, clusterID, to, from, analysisLimit(panel, 15)).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Label,
			Value: item.Value,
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
WITH jobs AS (
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id,
		GREATEST(COALESCE(start_time, first_observed_at, created_at), ?::timestamptz) AS run_start,
		LEAST(last_seen_at, ?::timestamptz) AS run_end
	FROM job_currents
	WHERE cluster_id = ?
		AND COALESCE(first_observed_at, created_at) <= ?
		AND last_seen_at >= ?
	UNION
	SELECT DISTINCT
		COALESCE(NULLIF("user", ''), NULLIF(labels->>'user', ''), NULLIF(values->>'job.user', ''), '-') AS username,
		job_id,
		GREATEST(COALESCE(start_time, first_observed_at, created_at), ?::timestamptz) AS run_start,
		LEAST(end_observed_at, ?::timestamptz) AS run_end
	FROM job_histories
	WHERE cluster_id = ?
		AND COALESCE(first_observed_at, created_at) <= ?
		AND end_observed_at >= ?
),
alerts AS (
	SELECT
		COALESCE(NULLIF(labels->>'user', ''), NULLIF(labels->>'job_user', ''), NULLIF(labels->>'owner', ''), '-') AS username,
		COALESCE(NULLIF(labels->>'job_id', ''), hostname) AS job_id,
		GREATEST(COALESCE(first_fired_at, created_at), ?::timestamptz) AS alert_start,
		LEAST(COALESCE(resolved_at, last_fired_at, updated_at), ?::timestamptz) AS alert_end
	FROM alert_events
	WHERE cluster_id = ?
		AND COALESCE(first_fired_at, created_at) <= ?
		AND COALESCE(resolved_at, last_fired_at, updated_at) >= ?
		AND COALESCE(NULLIF(labels->>'job_id', ''), hostname, '') <> ''
		AND (
			labels->>'job_id' IS NOT NULL
			OR metric_key ILIKE '%job%'
			OR title ILIKE '%作业%'
		)
),
runtime AS (
	SELECT
		username,
		COUNT(DISTINCT job_id)::float AS total_jobs,
		SUM(GREATEST(EXTRACT(EPOCH FROM (run_end - run_start)), 0)) AS runtime_seconds
	FROM jobs
	GROUP BY username
),
job_runtime AS (
	SELECT
		username,
		job_id,
		SUM(GREATEST(EXTRACT(EPOCH FROM (run_end - run_start)), 0)) AS runtime_seconds
	FROM jobs
	GROUP BY username, job_id
),
abnormal AS (
	SELECT
		a.username,
		COUNT(DISTINCT a.job_id) FILTER (WHERE COALESCE(jr.runtime_seconds, 0) > 0)::float AS abnormal_jobs,
		SUM(GREATEST(EXTRACT(EPOCH FROM (a.alert_end - a.alert_start)), 0)) FILTER (WHERE COALESCE(jr.runtime_seconds, 0) > 0) AS abnormal_seconds
	FROM alerts a
	LEFT JOIN job_runtime jr ON jr.username = a.username AND jr.job_id = a.job_id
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
WHERE COALESCE(a.abnormal_seconds, 0) > 0
ORDER BY value DESC, abnormal_seconds DESC
LIMIT ?`
	args := []any{from, to, clusterID, to, from, from, to, clusterID, to, from, from, to, clusterID, to, from, analysisLimit(panel, 15)}
	if err := database.DB.Raw(query, args...).Scan(&rows).Error; err != nil {
		return analysisPanelError(panel, err.Error())
	}
	for _, item := range rows {
		result.Rows = append(result.Rows, AnalysisDataRow{
			Label: item.Label,
			Value: item.Value,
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
