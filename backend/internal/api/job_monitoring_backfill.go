package api

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

type jobHistoryBackfillResult struct {
	Jobs        int
	Samples     int
	NodeSamples int
	Errors      int
	Skipped     int
}

type jobBackfillMetric struct {
	Key   string
	Query string
	Unit  string
}

type jobBackfillPoint struct {
	timestamp time.Time
	values    map[string]float64
	nodes     map[string]*jobBackfillNodePoint
}

type jobBackfillNodePoint struct {
	node   string
	values map[string]float64
	text   map[string]string
}

type activeJobBackfillCandidate struct {
	models.JobCurrent
	LastSampleAt *time.Time
}

type activeJobInternalGapCandidate struct {
	models.JobCurrent
	PreviousSampleAt time.Time
	NextSampleAt     time.Time
}

type missingRunningJobCandidate struct {
	JobID      string
	User       string
	State      string
	Program    string
	Source     string
	Instance   string
	ObservedAt time.Time
}

func backfillJobHistorySamples(ctx context.Context, dataSource models.DataSource, cluster models.Cluster, config models.JSONB) (jobHistoryBackfillResult, error) {
	if !configBool(config, "enabled", false) {
		return jobHistoryBackfillResult{}, nil
	}
	limit := configInt(config, "max_jobs_per_run", 20)
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	lookbackSeconds := configInt(config, "lookback_seconds", 7*24*3600)
	if lookbackSeconds <= 0 {
		lookbackSeconds = 7 * 24 * 3600
	}
	maxWindowSeconds := configInt(config, "max_window_seconds", 24*3600)
	if maxWindowSeconds <= 0 {
		maxWindowSeconds = 24 * 3600
	}
	stepSeconds := configInt(config, "step_seconds", 300)
	if stepSeconds < 60 {
		stepSeconds = 60
	}
	rateWindow := strings.TrimSpace(configText(config, "rate_window"))
	if rateWindow == "" {
		rateWindow = "5m"
	}

	var histories []models.JobHistory
	cutoff := time.Now().Add(-time.Duration(lookbackSeconds) * time.Second)
	err := database.DB.
		Where("cluster_id = ? AND start_time IS NOT NULL AND end_observed_at IS NOT NULL AND end_observed_at >= ?", cluster.ID, cutoff).
		Where("end_observed_at > start_time").
		Where("EXTRACT(EPOCH FROM (end_observed_at - start_time)) <= ?", maxWindowSeconds).
		Where(`NOT EXISTS (
			SELECT 1 FROM job_history_samples
			WHERE job_history_samples.cluster_id = job_histories.cluster_id
			  AND job_history_samples.job_id = job_histories.job_id
		)`).
		Order("(end_observed_at - start_time) DESC").
		Order("end_observed_at DESC").
		Limit(limit).
		Find(&histories).Error
	if err != nil || len(histories) == 0 {
		return jobHistoryBackfillResult{}, err
	}

	jobMetrics := jobBackfillMetrics(config, "job_metrics", defaultJobBackfillMetrics())
	nodeMetrics := jobBackfillMetrics(config, "node_metrics", defaultJobNodeBackfillMetrics())
	result := jobHistoryBackfillResult{}
	for _, history := range histories {
		jobResult, err := backfillSingleJobHistory(ctx, dataSource, cluster, history, jobMetrics, nodeMetrics, stepSeconds, rateWindow)
		if err != nil {
			result.Errors++
			continue
		}
		if jobResult.Samples > 0 || jobResult.NodeSamples > 0 {
			result.Jobs++
		}
		result.Samples += jobResult.Samples
		result.NodeSamples += jobResult.NodeSamples
	}
	activeResult, err := backfillActiveJobSampleGaps(ctx, dataSource, cluster, config, jobMetrics, nodeMetrics, stepSeconds, rateWindow)
	if err != nil {
		result.Errors++
	} else {
		result.Jobs += activeResult.Jobs
		result.Samples += activeResult.Samples
		result.NodeSamples += activeResult.NodeSamples
		result.Errors += activeResult.Errors
	}
	internalGapResult, err := backfillActiveJobInternalSampleGaps(ctx, dataSource, cluster, config, jobMetrics, nodeMetrics, stepSeconds, rateWindow)
	if err != nil {
		result.Errors++
	} else {
		result.Jobs += internalGapResult.Jobs
		result.Samples += internalGapResult.Samples
		result.NodeSamples += internalGapResult.NodeSamples
		result.Errors += internalGapResult.Errors
	}
	return result, nil
}

func backfillMissingRunningJobCurrents(ctx context.Context, dataSource models.DataSource, cluster models.Cluster, config models.JSONB) (jobHistoryBackfillResult, error) {
	section := configObjectFromJSONB(config, "missing_current")
	if !configBool(section, "enabled", false) {
		return jobHistoryBackfillResult{}, nil
	}
	limit := configInt(section, "max_jobs_per_run", 20)
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	lookbackSeconds := configInt(section, "lookback_seconds", 3600)
	if lookbackSeconds <= 0 {
		lookbackSeconds = 3600
	}
	minAgeSeconds := configInt(section, "min_age_seconds", 60)
	if minAgeSeconds < 0 {
		minAgeSeconds = 0
	}
	cutoff := time.Now().Add(-time.Duration(lookbackSeconds) * time.Second)
	notAfter := time.Now().Add(-time.Duration(minAgeSeconds) * time.Second)

	var candidates []missingRunningJobCandidate
	err := database.DB.Raw(`
WITH program_variable AS (
	SELECT id
	FROM platform_variables
	WHERE key = 'job.query.program_info'
	LIMIT 1
),
latest_program AS (
	SELECT DISTINCT ON (p.subject_key)
		p.subject_key AS job_id,
		COALESCE(NULLIF(p.labels->>'user', ''), '-') AS "user",
		COALESCE(NULLIF(p.labels->>'state', ''), '') AS state,
		COALESCE(NULLIF(p.labels->>'program', ''), '') AS program,
		COALESCE(NULLIF(p.labels->>'source', ''), '') AS source,
		COALESCE(NULLIF(p.labels->>'instance', ''), '') AS instance,
		p.observed_at
	FROM platform_variable_samples p
	JOIN program_variable v ON v.id = p.variable_id
	WHERE p.cluster_id = ?
		AND p.subject_type = 'job'
		AND p.subject_key <> ''
		AND p.observed_at >= ?
		AND p.observed_at <= ?
		AND lower(COALESCE(p.labels->>'state', '')) = 'running'
	ORDER BY p.subject_key, p.observed_at DESC
)
SELECT latest_program.*
FROM latest_program
LEFT JOIN job_currents jc ON jc.cluster_id = ? AND jc.job_id = latest_program.job_id
LEFT JOIN job_histories jh ON jh.cluster_id = ? AND jh.job_id = latest_program.job_id
WHERE jc.id IS NULL
	AND jh.id IS NULL
ORDER BY latest_program.observed_at DESC
LIMIT ?`, cluster.ID, cutoff, notAfter, cluster.ID, cluster.ID, limit).Scan(&candidates).Error
	if err != nil {
		return jobHistoryBackfillResult{}, err
	}
	if len(candidates) == 0 {
		return jobHistoryBackfillResult{}, nil
	}

	result := jobHistoryBackfillResult{}
	currents := make([]models.JobCurrent, 0, len(candidates))
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate.JobID) == "" {
			result.Skipped++
			continue
		}
		current, ok, err := missingRunningJobCurrentFromPrometheus(ctx, dataSource, cluster, candidate)
		if err != nil {
			result.Errors++
			continue
		}
		if !ok {
			result.Skipped++
			continue
		}
		currents = append(currents, current)
	}
	if len(currents) == 0 {
		return result, nil
	}
	if err := upsertJobCurrents(database.DB, currents); err != nil {
		return jobHistoryBackfillResult{}, err
	}
	result.Jobs = len(currents)
	return result, nil
}

func missingRunningJobCurrentFromPrometheus(ctx context.Context, dataSource models.DataSource, cluster models.Cluster, candidate missingRunningJobCandidate) (models.JobCurrent, bool, error) {
	jobID := strings.TrimSpace(candidate.JobID)
	infoResult, err := queryPrometheus(ctx, dataSource, fmt.Sprintf(`cluster_ext_slurm_job_info{site=%q,job_id=%q,state="running"}`, cluster.Code, jobID))
	if err != nil {
		return models.JobCurrent{}, false, err
	}
	if len(infoResult.Data.Result) == 0 {
		return models.JobCurrent{}, false, nil
	}
	info := infoResult.Data.Result[0]
	labels := info.Metric
	observedAt := prometheusSampleTimestamp(info)
	if observedAt == nil || observedAt.IsZero() {
		observedAt = &candidate.ObservedAt
	}
	now := time.Now()
	startTime := missingCurrentTimestampMetric(ctx, dataSource, cluster.Code, jobID, "cluster_ext_slurm_job_start_timestamp_seconds")
	submitTime := missingCurrentTimestampMetric(ctx, dataSource, cluster.Code, jobID, "cluster_ext_slurm_job_submit_timestamp_seconds")
	elapsed := missingCurrentNumberMetric(ctx, dataSource, cluster.Code, jobID, `cluster_ext_slurm_job_elapsed_seconds`)
	queueSeconds := missingCurrentNumberMetric(ctx, dataSource, cluster.Code, jobID, `cluster_ext_slurm_job_queue_duration_seconds`)
	allocatedCPU := missingCurrentNumberMetric(ctx, dataSource, cluster.Code, jobID, `cluster_ext_slurm_job_cpus_requested`)
	allocatedMemoryMiB := missingCurrentNumberMetric(ctx, dataSource, cluster.Code, jobID, `cluster_ext_slurm_job_memory_requested_megabytes`)
	allocatedGPU := missingCurrentNumberMetric(ctx, dataSource, cluster.Code, jobID, `cluster_ext_slurm_job_gpus_requested`)
	allocatedMemory := optionalScaledFloat(allocatedMemoryMiB, 1024*1024)
	nodeList := missingCurrentNodeList(ctx, dataSource, cluster.Code, jobID)
	user := defaultString(labels["user"], candidate.User)
	state := strings.ToUpper(defaultString(labels["state"], "RUNNING"))
	partition := labels["partition"]
	jobName := labels["job_name"]
	reason := labels["reason"]
	values := models.JSONB{
		"backfill.source":            "prometheus_missing_current",
		"backfill.reason":            "node_program_without_current",
		"backfill.node_program":      candidate.Program,
		"backfill.node_source":       candidate.Source,
		"backfill.node_instance":     candidate.Instance,
		"backfill.candidate_seen_at": candidate.ObservedAt.Format(time.RFC3339),
		"record_type":                "backfilled_current",
		"record_note":                "由运行中节点侧程序样本发现，并由 Prometheus Slurm 主指标确认后补入。",
	}
	if len(nodeList) > 0 {
		values["nodes"] = nodeList
	}
	current := models.JobCurrent{
		ClusterID:       cluster.ID,
		JobID:           jobID,
		User:            user,
		JobName:         jobName,
		State:           state,
		Reason:          reason,
		Partition:       partition,
		Health:          "unknown",
		HealthMessage:   "missing current backfilled from Prometheus Slurm metrics",
		AllocatedCPU:    allocatedCPU,
		AllocatedMemory: allocatedMemory,
		AllocatedGPU:    allocatedGPU,
		SubmitTime:      submitTime,
		StartTime:       startTime,
		ElapsedSeconds:  elapsed,
		QueueSeconds:    queueSeconds,
		Labels: models.JSONB{
			"job_id":    jobID,
			"user":      user,
			"state":     state,
			"partition": partition,
			"job_name":  jobName,
			"source":    "prometheus_missing_current",
		},
		Values:          values,
		FirstObservedAt: *observedAt,
		LastObservedAt:  *observedAt,
		LastSeenAt:      now,
		Active:          true,
		Terminal:        false,
	}
	return current, true, nil
}

func missingCurrentNumberMetric(ctx context.Context, dataSource models.DataSource, clusterCode string, jobID string, metric string) *float64 {
	query := fmt.Sprintf(`max by (job_id) (%s{site=%q,job_id=%q})`, metric, clusterCode, jobID)
	response, err := queryPrometheus(ctx, dataSource, query)
	if err != nil || len(response.Data.Result) == 0 {
		return nil
	}
	value := prometheusSampleValue(response.Data.Result[0])
	return &value
}

func missingCurrentTimestampMetric(ctx context.Context, dataSource models.DataSource, clusterCode string, jobID string, metric string) *time.Time {
	value := missingCurrentNumberMetric(ctx, dataSource, clusterCode, jobID, metric)
	if value == nil || *value <= 0 {
		return nil
	}
	timestamp := time.Unix(int64(*value), int64((*value-float64(int64(*value)))*1e9))
	return &timestamp
}

func missingCurrentNodeList(ctx context.Context, dataSource models.DataSource, clusterCode string, jobID string) []string {
	query := fmt.Sprintf(`max by (node) (cluster_ext_slurm_job_node_info{site=%q,job_id=%q})`, clusterCode, jobID)
	response, err := queryPrometheus(ctx, dataSource, query)
	if err != nil || len(response.Data.Result) == 0 {
		return nil
	}
	nodes := make([]string, 0, len(response.Data.Result))
	seen := map[string]struct{}{}
	for _, item := range response.Data.Result {
		node := strings.TrimSpace(item.Metric["node"])
		if node == "" {
			continue
		}
		if _, ok := seen[node]; ok {
			continue
		}
		seen[node] = struct{}{}
		nodes = append(nodes, node)
	}
	return nodes
}

func optionalScaledFloat(value *float64, scale float64) *float64 {
	if value == nil {
		return nil
	}
	scaled := *value * scale
	return &scaled
}

func backfillSingleJobHistory(ctx context.Context, dataSource models.DataSource, cluster models.Cluster, history models.JobHistory, jobMetrics []jobBackfillMetric, nodeMetrics []jobBackfillMetric, stepSeconds int, rateWindow string) (jobHistoryBackfillResult, error) {
	if history.StartTime == nil || history.StartTime.IsZero() || history.EndObservedAt.IsZero() || !history.EndObservedAt.After(*history.StartTime) {
		return jobHistoryBackfillResult{}, nil
	}
	return backfillSingleJobWindow(ctx, dataSource, cluster, history, *history.StartTime, history.EndObservedAt, jobMetrics, nodeMetrics, stepSeconds, rateWindow)
}

func backfillSingleJobWindow(ctx context.Context, dataSource models.DataSource, cluster models.Cluster, history models.JobHistory, startAt time.Time, endAt time.Time, jobMetrics []jobBackfillMetric, nodeMetrics []jobBackfillMetric, stepSeconds int, rateWindow string) (jobHistoryBackfillResult, error) {
	if startAt.IsZero() || endAt.IsZero() || !endAt.After(startAt) {
		return jobHistoryBackfillResult{}, nil
	}
	points := map[int64]*jobBackfillPoint{}
	start := startAt.Format(time.RFC3339)
	end := endAt.Format(time.RFC3339)
	step := fmt.Sprintf("%ds", stepSeconds)
	var firstErr error

	for _, metric := range jobMetrics {
		rendered := renderJobBackfillQuery(metric.Query, cluster.Code, history.JobID, rateWindow)
		if strings.TrimSpace(rendered) == "" {
			continue
		}
		response, err := queryPrometheusRange(ctx, dataSource, rendered, start, end, step)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, series := range response.Data.Result {
			for _, point := range prometheusBackfillPoints(series) {
				target := backfillPoint(points, point.timestamp)
				target.values[metric.Key] = normalizeMetricValue(metric.Unit, point.value)
			}
		}
	}

	for _, metric := range nodeMetrics {
		rendered := renderJobBackfillQuery(metric.Query, cluster.Code, history.JobID, rateWindow)
		if strings.TrimSpace(rendered) == "" {
			continue
		}
		response, err := queryPrometheusRange(ctx, dataSource, rendered, start, end, step)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, series := range response.Data.Result {
			node := jobBackfillNodeName(series.Metric)
			if node == "" {
				continue
			}
			for _, point := range prometheusBackfillPoints(series) {
				target := backfillNodePoint(backfillPoint(points, point.timestamp), node)
				if metric.Key == "gres" {
					if value := strings.TrimSpace(series.Metric["gres"]); value != "" {
						target.text[metric.Key] = value
					}
					continue
				}
				target.values[metric.Key] = normalizeMetricValue(metric.Unit, point.value)
			}
		}
	}

	samples, nodeSamples := buildBackfillSamples(history, points)
	if len(samples) == 0 && len(nodeSamples) == 0 {
		return jobHistoryBackfillResult{}, firstErr
	}
	if len(samples) > 0 {
		if err := database.DB.CreateInBatches(&samples, 1000).Error; err != nil {
			return jobHistoryBackfillResult{}, err
		}
	}
	if len(nodeSamples) > 0 {
		if err := database.DB.CreateInBatches(&nodeSamples, 1000).Error; err != nil {
			return jobHistoryBackfillResult{}, err
		}
	}
	return jobHistoryBackfillResult{Samples: len(samples), NodeSamples: len(nodeSamples)}, nil
}

func backfillActiveJobSampleGaps(ctx context.Context, dataSource models.DataSource, cluster models.Cluster, config models.JSONB, jobMetrics []jobBackfillMetric, nodeMetrics []jobBackfillMetric, stepSeconds int, rateWindow string) (jobHistoryBackfillResult, error) {
	if !configBool(config, "active_gap_enabled", true) {
		return jobHistoryBackfillResult{}, nil
	}
	limit := configInt(config, "max_active_gap_jobs_per_run", 10)
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}
	minGapSeconds := configInt(config, "active_gap_min_seconds", stepSeconds*3)
	if minGapSeconds < stepSeconds {
		minGapSeconds = stepSeconds
	}
	lookbackSeconds := configInt(config, "active_gap_lookback_seconds", 6*3600)
	if lookbackSeconds <= 0 {
		lookbackSeconds = 6 * 3600
	}
	cutoff := time.Now().Add(-time.Duration(lookbackSeconds) * time.Second)

	var candidates []activeJobBackfillCandidate
	if err := database.DB.
		Model(&models.JobCurrent{}).
		Select(`job_currents.*, latest.last_sample_at`).
		Joins(`LEFT JOIN (
			SELECT cluster_id, job_id, MAX(observed_at) AS last_sample_at
			FROM job_history_samples
			WHERE cluster_id = ?
			GROUP BY cluster_id, job_id
		) latest ON latest.cluster_id = job_currents.cluster_id AND latest.job_id = job_currents.job_id`, cluster.ID).
		Where("job_currents.cluster_id = ? AND job_currents.active = ? AND job_currents.terminal = ?", cluster.ID, true, false).
		Where("job_currents.last_observed_at >= ?", cutoff).
		Where(`latest.last_sample_at IS NOT NULL`).
		Where("job_currents.last_observed_at > latest.last_sample_at + (? * interval '1 second')", minGapSeconds).
		Order("job_currents.last_observed_at - latest.last_sample_at DESC").
		Limit(limit).
		Find(&candidates).Error; err != nil {
		return jobHistoryBackfillResult{}, err
	}

	result := jobHistoryBackfillResult{}
	for _, candidate := range candidates {
		if candidate.LastSampleAt == nil || candidate.LastSampleAt.IsZero() {
			continue
		}
		startAt := candidate.LastSampleAt.Add(time.Duration(stepSeconds) * time.Second)
		endAt := candidate.LastObservedAt
		if endAt.Sub(startAt) > time.Duration(lookbackSeconds)*time.Second {
			startAt = endAt.Add(-time.Duration(lookbackSeconds) * time.Second)
		}
		history := jobHistoryFromCurrent(candidate.JobCurrent)
		history.FinalState = candidate.State
		jobResult, err := backfillSingleJobWindow(ctx, dataSource, cluster, history, startAt, endAt, jobMetrics, nodeMetrics, stepSeconds, rateWindow)
		if err != nil {
			result.Errors++
			continue
		}
		if jobResult.Samples > 0 || jobResult.NodeSamples > 0 {
			result.Jobs++
		}
		result.Samples += jobResult.Samples
		result.NodeSamples += jobResult.NodeSamples
	}
	return result, nil
}

func backfillActiveJobInternalSampleGaps(ctx context.Context, dataSource models.DataSource, cluster models.Cluster, config models.JSONB, jobMetrics []jobBackfillMetric, nodeMetrics []jobBackfillMetric, stepSeconds int, rateWindow string) (jobHistoryBackfillResult, error) {
	if !configBool(config, "active_gap_enabled", true) {
		return jobHistoryBackfillResult{}, nil
	}
	limit := configInt(config, "max_active_gap_jobs_per_run", 10)
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}
	minGapSeconds := configInt(config, "active_gap_min_seconds", stepSeconds*3)
	if minGapSeconds < stepSeconds {
		minGapSeconds = stepSeconds
	}
	lookbackSeconds := configInt(config, "active_gap_lookback_seconds", 6*3600)
	if lookbackSeconds <= 0 {
		lookbackSeconds = 6 * 3600
	}
	cutoff := time.Now().Add(-time.Duration(lookbackSeconds) * time.Second)

	var candidates []activeJobInternalGapCandidate
	if err := database.DB.Raw(
		`WITH samples AS (
			SELECT
				job_currents.id AS current_id,
				job_history_samples.observed_at AS previous_sample_at,
				LEAD(job_history_samples.observed_at) OVER (
					PARTITION BY job_history_samples.cluster_id, job_history_samples.job_id
					ORDER BY job_history_samples.observed_at ASC
				) AS next_sample_at
			FROM job_currents
			JOIN job_history_samples
			  ON job_history_samples.cluster_id = job_currents.cluster_id
			 AND job_history_samples.job_id = job_currents.job_id
			WHERE job_currents.cluster_id = ?
			  AND job_currents.active = true
			  AND job_currents.terminal = false
			  AND job_history_samples.observed_at >= ?
		)
		SELECT job_currents.*, samples.previous_sample_at, samples.next_sample_at
		FROM samples
		JOIN job_currents ON job_currents.id = samples.current_id
		WHERE samples.next_sample_at IS NOT NULL
		  AND samples.next_sample_at > samples.previous_sample_at + (? * interval '1 second')
		ORDER BY samples.next_sample_at - samples.previous_sample_at DESC
		LIMIT ?`,
		cluster.ID,
		cutoff,
		minGapSeconds,
		limit,
	).Scan(&candidates).Error; err != nil {
		return jobHistoryBackfillResult{}, err
	}

	result := jobHistoryBackfillResult{}
	for _, candidate := range candidates {
		startAt := candidate.PreviousSampleAt.Add(time.Duration(stepSeconds) * time.Second)
		endAt := candidate.NextSampleAt.Add(-time.Duration(stepSeconds) * time.Second)
		if !endAt.After(startAt) {
			continue
		}
		history := jobHistoryFromCurrent(candidate.JobCurrent)
		history.FinalState = candidate.State
		jobResult, err := backfillSingleJobWindow(ctx, dataSource, cluster, history, startAt, endAt, jobMetrics, nodeMetrics, stepSeconds, rateWindow)
		if err != nil {
			result.Errors++
			continue
		}
		if jobResult.Samples > 0 || jobResult.NodeSamples > 0 {
			result.Jobs++
		}
		result.Samples += jobResult.Samples
		result.NodeSamples += jobResult.NodeSamples
	}
	return result, nil
}

type backfillRangePoint struct {
	timestamp time.Time
	value     float64
}

func prometheusBackfillPoints(series PrometheusQueryResult) []backfillRangePoint {
	points := make([]backfillRangePoint, 0, len(series.Values))
	for _, raw := range series.Values {
		if len(raw) < 2 {
			continue
		}
		timestamp, ok := prometheusRangeTimestamp(raw[0])
		if !ok {
			continue
		}
		value, ok := prometheusRangeValue(raw[1])
		if !ok || math.IsNaN(value) || math.IsInf(value, 0) {
			continue
		}
		points = append(points, backfillRangePoint{timestamp: timestamp, value: value})
	}
	return points
}

func backfillPoint(points map[int64]*jobBackfillPoint, timestamp time.Time) *jobBackfillPoint {
	key := timestamp.Unix()
	point := points[key]
	if point == nil {
		point = &jobBackfillPoint{timestamp: timestamp, values: map[string]float64{}, nodes: map[string]*jobBackfillNodePoint{}}
		points[key] = point
	}
	return point
}

func backfillNodePoint(point *jobBackfillPoint, node string) *jobBackfillNodePoint {
	target := point.nodes[node]
	if target == nil {
		target = &jobBackfillNodePoint{node: node, values: map[string]float64{}, text: map[string]string{}}
		point.nodes[node] = target
	}
	return target
}

func buildBackfillSamples(history models.JobHistory, points map[int64]*jobBackfillPoint) ([]models.JobHistorySample, []models.JobNodeHistorySample) {
	samples := make([]models.JobHistorySample, 0, len(points))
	nodeSamples := []models.JobNodeHistorySample{}
	for _, point := range points {
		if len(point.values) > 0 {
			sample := models.JobHistorySample{
				ClusterID:      history.ClusterID,
				JobID:          history.JobID,
				User:           history.User,
				JobName:        history.JobName,
				State:          history.FinalState,
				Reason:         history.Reason,
				Partition:      history.Partition,
				Health:         history.Health,
				CPU:            point.values["cpu"],
				Memory:         point.values["memory"],
				ReadBPS:        point.values["read_bps"],
				WriteBPS:       point.values["write_bps"],
				Processes:      point.values["processes"],
				GPUMemory:      point.values["gpu_memory"],
				GPUProcesses:   point.values["gpu_processes"],
				ElapsedSeconds: elapsedSecondsAt(history.StartTime, point.timestamp),
				Labels:         ensureJSONB(history.Labels),
				Values:         mergeJSONB(history.Values, models.JSONB{"backfill.source": "prometheus_query_range"}),
				ObservedAt:     point.timestamp,
			}
			sample.AllocatedCPU = optionalBackfillValue(point.values, "allocated_cpu")
			sample.AllocatedMemory = optionalBackfillValue(point.values, "allocated_memory")
			sample.AllocatedGPU = optionalBackfillValue(point.values, "allocated_gpu")
			sample.GPUUsagePercent = optionalBackfillValue(point.values, "gpu_usage_percent")
			samples = append(samples, sample)
		}
		for _, nodePoint := range point.nodes {
			nodeSample := models.JobNodeHistorySample{
				ClusterID:    history.ClusterID,
				JobID:        history.JobID,
				Node:         nodePoint.node,
				User:         history.User,
				Partition:    history.Partition,
				State:        history.FinalState,
				CPU:          nodePoint.values["cpu"],
				Memory:       nodePoint.values["memory"],
				GPUMemory:    nodePoint.values["gpu_memory"],
				GPUProcesses: nodePoint.values["gpu_processes"],
				GRES:         nodePoint.text["gres"],
				Estimated:    false,
				MatchedAsset: false,
				Labels:       models.JSONB{"node": nodePoint.node},
				Values:       models.JSONB{"source": "prometheus_backfill"},
				ObservedAt:   point.timestamp,
			}
			nodeSample.AllocatedCPU = optionalBackfillValue(nodePoint.values, "allocated_cpu")
			nodeSample.AllocatedMemory = optionalBackfillValue(nodePoint.values, "allocated_memory")
			nodeSample.AllocatedGPU = optionalBackfillValue(nodePoint.values, "allocated_gpu")
			nodeSamples = append(nodeSamples, nodeSample)
		}
	}
	return samples, nodeSamples
}

func optionalBackfillValue(values map[string]float64, key string) *float64 {
	value, ok := values[key]
	if !ok {
		return nil
	}
	return &value
}

func elapsedSecondsAt(start *time.Time, timestamp time.Time) *float64 {
	if start == nil || start.IsZero() || timestamp.Before(*start) {
		return nil
	}
	value := timestamp.Sub(*start).Seconds()
	return &value
}

func jobBackfillNodeName(labels map[string]string) string {
	if value := strings.TrimSpace(labels["node"]); value != "" {
		return value
	}
	return hostnameFromInstance(labels["instance"])
}

func renderJobBackfillQuery(query string, clusterCode string, jobID string, rateWindow string) string {
	if strings.TrimSpace(rateWindow) == "" {
		rateWindow = "5m"
	}
	values := map[string]string{
		"cluster":     clusterCode,
		"job_id":      jobID,
		"rate_window": rateWindow,
	}
	return renderMetricQueryWithVariables(query, values)
}

func jobBackfillMetrics(config models.JSONB, key string, defaults []jobBackfillMetric) []jobBackfillMetric {
	items, ok := config[key].([]any)
	if !ok || len(items) == 0 {
		return defaults
	}
	result := make([]jobBackfillMetric, 0, len(items))
	for _, raw := range items {
		item, ok := jsonMap(raw)
		if !ok {
			continue
		}
		metric := jobBackfillMetric{
			Key:   configText(item, "key"),
			Query: configText(item, "query"),
			Unit:  configText(item, "unit"),
		}
		if metric.Key != "" && metric.Query != "" {
			result = append(result, metric)
		}
	}
	if len(result) == 0 {
		return defaults
	}
	return result
}

func defaultJobBackfillMetrics() []jobBackfillMetric {
	return []jobBackfillMetric{
		{Key: "cpu", Query: `sum by (job_id,array_display_id,array_job_id,array_task_id) (rate(node_ext_slurm_job_process_cpu_seconds_total{site="$cluster",job_id="$job_id"}[$rate_window]) or rate(node_ext_slurm_job_process_cpu_seconds_total{site="$cluster",array_display_id="$job_id"}[$rate_window]))`},
		{Key: "memory", Query: `sum by (job_id,array_display_id,array_job_id,array_task_id) (node_ext_slurm_job_memory_rss_bytes{site="$cluster",job_id="$job_id"} or node_ext_slurm_job_memory_rss_bytes{site="$cluster",array_display_id="$job_id"})`},
		{Key: "read_bps", Query: `sum by (job_id,array_display_id,array_job_id,array_task_id) (rate(node_ext_slurm_job_read_bytes_total{site="$cluster",job_id="$job_id"}[$rate_window]) or rate(node_ext_slurm_job_read_bytes_total{site="$cluster",array_display_id="$job_id"}[$rate_window]))`},
		{Key: "write_bps", Query: `sum by (job_id,array_display_id,array_job_id,array_task_id) (rate(node_ext_slurm_job_write_bytes_total{site="$cluster",job_id="$job_id"}[$rate_window]) or rate(node_ext_slurm_job_write_bytes_total{site="$cluster",array_display_id="$job_id"}[$rate_window]))`},
		{Key: "processes", Query: `sum by (job_id,array_display_id,array_job_id,array_task_id) (node_ext_slurm_job_processes{site="$cluster",job_id="$job_id"} or node_ext_slurm_job_processes{site="$cluster",array_display_id="$job_id"})`},
		{Key: "allocated_cpu", Query: `sum by (job_id) (cluster_ext_slurm_job_node_cpus_allocated{site="$cluster",job_id="$job_id"})`},
		{Key: "allocated_memory", Query: `((max by (job_id,array_job_id,array_task_id) (cluster_ext_slurm_job_memory_requested_megabytes{site="$cluster",job_id="$job_id"} or cluster_ext_slurm_job_memory_requested_megabytes{site="$cluster",array_display_id="$job_id"}) * 1024 * 1024) > 0) or (sum by (job_id,array_job_id,array_task_id) (cluster_ext_slurm_job_node_memory_allocated_bytes{site="$cluster",job_id="$job_id"} or cluster_ext_slurm_job_node_memory_allocated_bytes{site="$cluster",array_display_id="$job_id"}) > 0)`},
		{Key: "allocated_gpu", Query: `sum by (job_id) (cluster_ext_slurm_job_node_gres_info{site="$cluster",job_id="$job_id",gres=~"gpu.*"})`},
		{Key: "gpu_memory", Query: `sum by (job_id,array_display_id,array_job_id,array_task_id) (node_ext_slurm_job_gpu_memory_used_bytes{site="$cluster",job_id="$job_id"} or node_ext_slurm_job_gpu_memory_used_bytes{site="$cluster",array_display_id="$job_id"})`},
		{Key: "gpu_processes", Query: `sum by (job_id,array_display_id,array_job_id,array_task_id) (node_ext_slurm_job_gpu_processes{site="$cluster",job_id="$job_id"} or node_ext_slurm_job_gpu_processes{site="$cluster",array_display_id="$job_id"})`},
		{Key: "gpu_usage_percent", Query: `avg by (job_id,array_display_id,array_job_id,array_task_id) ((node_ext_slurm_job_gpu_utilization_ratio{site="$cluster",job_id="$job_id"} or node_ext_slurm_job_gpu_utilization_ratio{site="$cluster",array_display_id="$job_id"}) * 100)`},
	}
}

func defaultJobNodeBackfillMetrics() []jobBackfillMetric {
	return []jobBackfillMetric{
		{Key: "cpu", Query: `sum by (node) (label_replace(rate(node_ext_slurm_job_process_cpu_seconds_total{site="$cluster",job_id="$job_id"}[$rate_window]) or rate(node_ext_slurm_job_process_cpu_seconds_total{site="$cluster",array_display_id="$job_id"}[$rate_window]), "node", "$1", "instance", "([^:]+).*"))`},
		{Key: "memory", Query: `sum by (node) (label_replace(node_ext_slurm_job_memory_rss_bytes{site="$cluster",job_id="$job_id"} or node_ext_slurm_job_memory_rss_bytes{site="$cluster",array_display_id="$job_id"}, "node", "$1", "instance", "([^:]+).*"))`},
		{Key: "gpu_memory", Query: `sum by (node) (label_replace(node_ext_slurm_job_gpu_memory_used_bytes{site="$cluster",job_id="$job_id"} or node_ext_slurm_job_gpu_memory_used_bytes{site="$cluster",array_display_id="$job_id"}, "node", "$1", "instance", "([^:]+).*"))`},
		{Key: "gpu_processes", Query: `sum by (node) (label_replace(node_ext_slurm_job_gpu_processes{site="$cluster",job_id="$job_id"} or node_ext_slurm_job_gpu_processes{site="$cluster",array_display_id="$job_id"}, "node", "$1", "instance", "([^:]+).*"))`},
		{Key: "allocated_cpu", Query: `max by (node) (cluster_ext_slurm_job_node_cpus_allocated{site="$cluster",job_id="$job_id"})`},
		{Key: "allocated_memory", Query: `(max by (node) ((cluster_ext_slurm_job_node_memory_allocated_bytes{site="$cluster",job_id="$job_id"} or cluster_ext_slurm_job_node_memory_allocated_bytes{site="$cluster",array_display_id="$job_id"}) > 0)) or max by (node) ((0 * (cluster_ext_slurm_job_node_memory_allocated_bytes{site="$cluster",job_id="$job_id"} or cluster_ext_slurm_job_node_memory_allocated_bytes{site="$cluster",array_display_id="$job_id"})) + on(job_id) group_left() (max by (job_id) (cluster_ext_slurm_job_memory_requested_megabytes{site="$cluster",job_id="$job_id"} or cluster_ext_slurm_job_memory_requested_megabytes{site="$cluster",array_display_id="$job_id"}) * 1024 * 1024))`},
		{Key: "allocated_gpu", Query: `sum by (node) (cluster_ext_slurm_job_node_gres_info{site="$cluster",job_id="$job_id",gres=~"gpu.*"})`},
		{Key: "gres", Query: `max by (node,gres) (cluster_ext_slurm_job_node_gres_info{site="$cluster",job_id="$job_id"})`},
	}
}
