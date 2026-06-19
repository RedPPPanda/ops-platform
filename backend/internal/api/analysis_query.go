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

func runAnalysisPanelQuery(panel AnalysisPanelConfig, clusterID uint, analysisRange string, from time.Time, to time.Time) AnalysisPanelResult {
	result := AnalysisPanelResult{
		AnalysisPanelConfig: panel,
		Status:              "normal",
		Rows:                []AnalysisDataRow{},
	}
	if panel.Dataset == "job_sample_window" {
		return runJobSampleWindowAnalysis(panel, clusterID, analysisRange, from, to)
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

func runJobSampleWindowAnalysis(panel AnalysisPanelConfig, clusterID uint, analysisRange string, from time.Time, to time.Time) AnalysisPanelResult {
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

func analysisSampleStepSeconds(panel AnalysisPanelConfig, analysisRange string) int {
	if panel.RangeStepSeconds != nil && panel.RangeStepSeconds[analysisRange] > 0 {
		return panel.RangeStepSeconds[analysisRange]
	}
	if panel.SampleStepSeconds > 0 {
		return panel.SampleStepSeconds
	}
	switch analysisRange {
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
		return fmt.Sprintf("COUNT(%s)", metricField), true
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
