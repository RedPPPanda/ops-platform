package api

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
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
	timestamp      time.Time
	values         map[string]float64
	metricStatus   map[string]string
	missingMetrics map[string]struct{}
	failedMetrics  map[string]struct{}
	nodes          map[string]*jobBackfillNodePoint
}

type jobBackfillNodePoint struct {
	node         string
	values       map[string]float64
	metricStatus map[string]string
	text         map[string]string
}

const (
	backfillMetricObserved         = "observed"
	backfillMetricObservedZero     = "observed_zero"
	backfillMetricMissing          = "missing"
	backfillMetricQueryFailure     = "query_failure"
	backfillMetricIdentityMismatch = "identity_mismatch"
)

type missingRunningJobCandidate = jobmonitoring.MissingRunningCandidate

func backfillJobHistorySamples(repository *jobmonitoring.Repository, prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, cluster models.Cluster, config models.JSONB) (jobHistoryBackfillResult, error) {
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

	cutoff := time.Now().Add(-time.Duration(lookbackSeconds) * time.Second)
	histories, err := repository.FindHistoryBackfillCandidates(cluster.ID, cutoff, maxWindowSeconds, limit)
	if err != nil || len(histories) == 0 {
		return jobHistoryBackfillResult{}, err
	}

	jobMetrics, err := jobBackfillMetrics(config, "job_metrics")
	if err != nil {
		return jobHistoryBackfillResult{}, err
	}
	nodeMetrics, err := jobBackfillMetrics(config, "node_metrics")
	if err != nil {
		return jobHistoryBackfillResult{}, err
	}
	result := jobHistoryBackfillResult{}
	for _, history := range histories {
		jobResult, err := backfillSingleJobHistory(repository, prometheus, ctx, dataSource, cluster, history, jobMetrics, nodeMetrics, stepSeconds, rateWindow)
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
	activeResult, err := backfillActiveJobSampleGaps(repository, prometheus, ctx, dataSource, cluster, config, jobMetrics, nodeMetrics, stepSeconds, rateWindow)
	if err != nil {
		result.Errors++
	} else {
		result.Jobs += activeResult.Jobs
		result.Samples += activeResult.Samples
		result.NodeSamples += activeResult.NodeSamples
		result.Errors += activeResult.Errors
	}
	internalGapResult, err := backfillActiveJobInternalSampleGaps(repository, prometheus, ctx, dataSource, cluster, config, jobMetrics, nodeMetrics, stepSeconds, rateWindow)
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

func backfillMissingRunningJobCurrents(repository *jobmonitoring.Repository, prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, cluster models.Cluster, config models.JSONB) (jobHistoryBackfillResult, error) {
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

	candidates, err := repository.FindMissingRunningCandidates(cluster.ID, cutoff, notAfter, limit)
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
		current, ok, err := missingRunningJobCurrentFromPrometheus(prometheus, ctx, dataSource, cluster, candidate, section)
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
	if err := repository.UpsertCurrents(currents); err != nil {
		return jobHistoryBackfillResult{}, err
	}
	result.Jobs = len(currents)
	return result, nil
}

func missingRunningJobCurrentFromPrometheus(prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, cluster models.Cluster, candidate missingRunningJobCandidate, config models.JSONB) (models.JobCurrent, bool, error) {
	jobID := strings.TrimSpace(candidate.JobID)
	queries := configObjectFromJSONB(config, "queries")
	infoQuery, err := requiredMissingCurrentQuery(queries, "info_query", cluster.Code, jobID)
	if err != nil {
		return models.JobCurrent{}, false, err
	}
	infoResult, err := prometheus.Query(ctx, dataSource, infoQuery)
	if err != nil {
		return models.JobCurrent{}, false, err
	}
	if len(infoResult.Data.Result) == 0 {
		return models.JobCurrent{}, false, nil
	}
	info := infoResult.Data.Result[0]
	labels := info.Metric
	labelValues := models.JSONB{}
	for key, value := range labels {
		labelValues[key] = value
	}
	identity := jobmonitoring.CanonicalJobIdentity(jobID, labelValues)
	displayJobID := identity.DisplayJobID
	if strings.TrimSpace(displayJobID) == "" {
		displayJobID = jobID
	}
	observedAt := prometheusSampleTimestamp(info)
	if observedAt == nil || observedAt.IsZero() {
		observedAt = &candidate.ObservedAt
	}
	now := time.Now()
	startTime := missingCurrentTimestampQueryForIdentity(prometheus, ctx, dataSource, queries, "start_time_query", cluster.Code, identity)
	submitTime := missingCurrentTimestampQueryForIdentity(prometheus, ctx, dataSource, queries, "submit_time_query", cluster.Code, identity)
	elapsed := missingCurrentNumberQueryForIdentity(prometheus, ctx, dataSource, queries, "elapsed_query", cluster.Code, identity)
	queueSeconds := missingCurrentNumberQueryForIdentity(prometheus, ctx, dataSource, queries, "queue_seconds_query", cluster.Code, identity)
	allocatedCPU := missingCurrentNumberQueryForIdentity(prometheus, ctx, dataSource, queries, "allocated_cpu_query", cluster.Code, identity)
	allocatedMemorySource := missingCurrentNumberQueryForIdentity(prometheus, ctx, dataSource, queries, "allocated_memory_query", cluster.Code, identity)
	allocatedGPU := missingCurrentNumberQueryForIdentity(prometheus, ctx, dataSource, queries, "allocated_gpu_query", cluster.Code, identity)
	allocatedMemory := optionalScaledFloat(allocatedMemorySource, configFloat(queries, "allocated_memory_scale", 1))
	nodeList := missingCurrentNodeListForIdentity(prometheus, ctx, dataSource, queries, cluster.Code, identity)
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
	values["internal_job_id"] = identity.InternalJobID
	values["job.internal_id"] = identity.InternalJobID
	if identity.ArrayDisplayID != "" {
		values["array_display_id"] = identity.ArrayDisplayID
		values["job.array_display_id"] = identity.ArrayDisplayID
	}
	if identity.ArrayJobID != "" {
		values["job.array_job_id"] = identity.ArrayJobID
	}
	if identity.ArrayTaskID != "" {
		values["job.array_task_id"] = identity.ArrayTaskID
	}
	if len(nodeList) > 0 {
		values["nodes"] = nodeList
	}
	currentLabels := models.JSONB{
		"job_id": displayJobID, "internal_job_id": identity.InternalJobID,
		"user": user, "state": state, "partition": partition,
		"job_name": jobName, "source": "prometheus_missing_current",
	}
	if identity.ArrayDisplayID != "" {
		currentLabels["array_display_id"] = identity.ArrayDisplayID
	}
	if identity.ArrayJobID != "" {
		currentLabels["array_job_id"] = identity.ArrayJobID
	}
	if identity.ArrayTaskID != "" {
		currentLabels["array_task_id"] = identity.ArrayTaskID
	}
	current := models.JobCurrent{
		ClusterID:       cluster.ID,
		JobID:           displayJobID,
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
		Labels:          currentLabels,
		Values:          values,
		FirstObservedAt: *observedAt,
		LastObservedAt:  *observedAt,
		LastSeenAt:      now,
		Active:          true,
		Terminal:        false,
	}
	return current, true, nil
}

func missingCurrentNumberQuery(prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, queries models.JSONB, key string, clusterCode string, jobID string) *float64 {
	return missingCurrentNumberQueryForIdentity(prometheus, ctx, dataSource, queries, key, clusterCode, jobmonitoring.CanonicalJobIdentity(jobID, nil))
}

func missingCurrentNumberQueryForIdentity(prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, queries models.JSONB, key string, clusterCode string, identity jobmonitoring.JobIdentity) *float64 {
	query := renderJobBackfillQueryForIdentity(configText(queries, key), clusterCode, identity, "5m")
	if strings.TrimSpace(query) == "" {
		return nil
	}
	response, err := prometheus.Query(ctx, dataSource, query)
	if err != nil || len(response.Data.Result) == 0 {
		return nil
	}
	value := prometheusSampleValue(response.Data.Result[0])
	return &value
}

func missingCurrentTimestampQuery(prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, queries models.JSONB, key string, clusterCode string, jobID string) *time.Time {
	return missingCurrentTimestampQueryForIdentity(prometheus, ctx, dataSource, queries, key, clusterCode, jobmonitoring.CanonicalJobIdentity(jobID, nil))
}

func missingCurrentTimestampQueryForIdentity(prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, queries models.JSONB, key string, clusterCode string, identity jobmonitoring.JobIdentity) *time.Time {
	value := missingCurrentNumberQueryForIdentity(prometheus, ctx, dataSource, queries, key, clusterCode, identity)
	if value == nil || *value <= 0 {
		return nil
	}
	timestamp := time.Unix(int64(*value), int64((*value-float64(int64(*value)))*1e9))
	return &timestamp
}

func missingCurrentNodeList(prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, queries models.JSONB, clusterCode string, jobID string) []string {
	return missingCurrentNodeListForIdentity(prometheus, ctx, dataSource, queries, clusterCode, jobmonitoring.CanonicalJobIdentity(jobID, nil))
}

func missingCurrentNodeListForIdentity(prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, queries models.JSONB, clusterCode string, identity jobmonitoring.JobIdentity) []string {
	query := renderJobBackfillQueryForIdentity(configText(queries, "node_list_query"), clusterCode, identity, "5m")
	if strings.TrimSpace(query) == "" {
		return nil
	}
	response, err := prometheus.Query(ctx, dataSource, query)
	if err != nil || len(response.Data.Result) == 0 {
		return nil
	}
	nodes := make([]string, 0, len(response.Data.Result))
	seen := map[string]struct{}{}
	for _, item := range response.Data.Result {
		node := strings.TrimSpace(item.Metric[defaultString(configText(queries, "node_label"), "node")])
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

func requiredMissingCurrentQuery(queries models.JSONB, key string, clusterCode string, jobID string) (string, error) {
	query := renderJobBackfillQuery(configText(queries, key), clusterCode, jobID, "5m")
	if strings.TrimSpace(query) == "" {
		return "", fmt.Errorf("job history backfill config missing_current.queries.%s is required", key)
	}
	return query, nil
}

func backfillSingleJobHistory(repository *jobmonitoring.Repository, prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, cluster models.Cluster, history models.JobHistory, jobMetrics []jobBackfillMetric, nodeMetrics []jobBackfillMetric, stepSeconds int, rateWindow string) (jobHistoryBackfillResult, error) {
	if history.StartTime == nil || history.StartTime.IsZero() || history.EndObservedAt.IsZero() || !history.EndObservedAt.After(*history.StartTime) {
		return jobHistoryBackfillResult{}, nil
	}
	return backfillSingleJobWindow(repository, prometheus, ctx, dataSource, cluster, history, *history.StartTime, history.EndObservedAt, jobMetrics, nodeMetrics, stepSeconds, rateWindow)
}

func backfillSingleJobWindow(repository *jobmonitoring.Repository, prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, cluster models.Cluster, history models.JobHistory, startAt time.Time, endAt time.Time, jobMetrics []jobBackfillMetric, nodeMetrics []jobBackfillMetric, stepSeconds int, rateWindow string) (jobHistoryBackfillResult, error) {
	if startAt.IsZero() || endAt.IsZero() || !endAt.After(startAt) {
		return jobHistoryBackfillResult{}, nil
	}
	points := map[int64]*jobBackfillPoint{}
	start := startAt.Format(time.RFC3339)
	end := endAt.Format(time.RFC3339)
	step := fmt.Sprintf("%ds", stepSeconds)
	var firstErr error
	jobQueryMissing := map[string]struct{}{}
	jobQueryFailures := map[string]struct{}{}
	nodeQueryMissing := map[string]struct{}{}
	nodeQueryFailures := map[string]struct{}{}

	identity := jobmonitoring.CanonicalJobIdentity(history.JobID, mergeJSONB(history.Labels, history.Values))
	for _, metric := range jobMetrics {
		rendered := renderJobBackfillQueryForIdentity(metric.Query, cluster.Code, identity, rateWindow)
		if strings.TrimSpace(rendered) == "" {
			continue
		}
		response, err := prometheus.QueryRange(ctx, dataSource, rendered, start, end, step)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			jobQueryFailures[metric.Key] = struct{}{}
			markBackfillMetricFailure(points, metric.Key, backfillMetricQueryFailure)
			continue
		}
		if len(response.Data.Result) == 0 {
			jobQueryMissing[metric.Key] = struct{}{}
			markBackfillMetricMissing(points, metric.Key)
		}
		for _, series := range response.Data.Result {
			if !backfillJobSeriesMatchesIdentity(series.Metric, identity) {
				markBackfillMetricFailure(points, metric.Key, backfillMetricIdentityMismatch)
				continue
			}
			for _, point := range prometheusBackfillPoints(series) {
				target := backfillPoint(points, point.timestamp)
				target.values[metric.Key] = normalizeMetricValue(metric.Unit, point.value)
				target.metricStatus[metric.Key] = backfillMetricStatus(point.value)
			}
		}
	}

	for _, metric := range nodeMetrics {
		rendered := renderJobBackfillQueryForIdentity(metric.Query, cluster.Code, identity, rateWindow)
		if strings.TrimSpace(rendered) == "" {
			continue
		}
		response, err := prometheus.QueryRange(ctx, dataSource, rendered, start, end, step)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			nodeQueryFailures[metric.Key] = struct{}{}
			markBackfillMetricFailure(points, "node."+metric.Key, backfillMetricQueryFailure)
			continue
		}
		if len(response.Data.Result) == 0 {
			nodeQueryMissing[metric.Key] = struct{}{}
			markBackfillMetricMissing(points, "node."+metric.Key)
		}
		for _, series := range response.Data.Result {
			if !backfillNodeSeriesMatchesIdentity(series.Metric, identity) {
				markBackfillMetricFailure(points, "node."+metric.Key, backfillMetricIdentityMismatch)
				continue
			}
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
				target.metricStatus[metric.Key] = backfillMetricStatus(point.value)
			}
		}
	}
	for _, point := range points {
		for metric := range jobQueryMissing {
			point.missingMetrics[metric] = struct{}{}
		}
		for metric := range jobQueryFailures {
			point.failedMetrics[metric] = struct{}{}
		}
		for metric := range nodeQueryMissing {
			point.missingMetrics["node."+metric] = struct{}{}
		}
		for metric := range nodeQueryFailures {
			point.failedMetrics["node."+metric] = struct{}{}
		}
	}
	ensureBackfillWindowCoverage(points, startAt, endAt, stepSeconds, jobMetrics)
	finalizeBackfillPointQuality(points, jobMetrics)

	samples, nodeSamples := buildBackfillSamplesForIdentity(history, identity, points)
	if len(samples) == 0 && len(nodeSamples) == 0 {
		return jobHistoryBackfillResult{}, firstErr
	}
	if err := repository.SaveBackfillSamples(samples, nodeSamples); err != nil {
		return jobHistoryBackfillResult{}, err
	}
	return jobHistoryBackfillResult{Samples: len(samples), NodeSamples: len(nodeSamples)}, nil
}

// ensureBackfillWindowCoverage makes gaps in an otherwise successful range
// query explicit. Prometheus may return a partial matrix (for example CPU is
// present for a timestamp while RSS is absent); without this pass the missing
// metric would look like an ordinary Go zero in the archive row.
func ensureBackfillWindowCoverage(points map[int64]*jobBackfillPoint, startAt, endAt time.Time, stepSeconds int, metrics []jobBackfillMetric) {
	if stepSeconds <= 0 || startAt.IsZero() || endAt.Before(startAt) {
		return
	}
	for timestamp := startAt; !timestamp.After(endAt); timestamp = timestamp.Add(time.Duration(stepSeconds) * time.Second) {
		backfillPoint(points, timestamp)
	}
	for _, point := range points {
		for _, metric := range metrics {
			if _, present := point.metricStatus[metric.Key]; present {
				continue
			}
			if _, failed := point.failedMetrics[metric.Key]; failed {
				continue
			}
			if _, missing := point.missingMetrics[metric.Key]; missing {
				continue
			}
			point.missingMetrics[metric.Key] = struct{}{}
		}
	}
}

func backfillActiveJobSampleGaps(repository *jobmonitoring.Repository, prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, cluster models.Cluster, config models.JSONB, jobMetrics []jobBackfillMetric, nodeMetrics []jobBackfillMetric, stepSeconds int, rateWindow string) (jobHistoryBackfillResult, error) {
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

	candidates, err := repository.FindActiveGapCandidates(cluster.ID, cutoff, minGapSeconds, limit)
	if err != nil {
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
		jobResult, err := backfillSingleJobWindow(repository, prometheus, ctx, dataSource, cluster, history, startAt, endAt, jobMetrics, nodeMetrics, stepSeconds, rateWindow)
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

func backfillActiveJobInternalSampleGaps(repository *jobmonitoring.Repository, prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, cluster models.Cluster, config models.JSONB, jobMetrics []jobBackfillMetric, nodeMetrics []jobBackfillMetric, stepSeconds int, rateWindow string) (jobHistoryBackfillResult, error) {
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

	candidates, err := repository.FindInternalGapCandidates(cluster.ID, cutoff, minGapSeconds, limit)
	if err != nil {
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
		jobResult, err := backfillSingleJobWindow(repository, prometheus, ctx, dataSource, cluster, history, startAt, endAt, jobMetrics, nodeMetrics, stepSeconds, rateWindow)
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
		point = &jobBackfillPoint{
			timestamp: timestamp, values: map[string]float64{}, metricStatus: map[string]string{},
			missingMetrics: map[string]struct{}{}, failedMetrics: map[string]struct{}{}, nodes: map[string]*jobBackfillNodePoint{},
		}
		points[key] = point
	}
	return point
}

func backfillNodePoint(point *jobBackfillPoint, node string) *jobBackfillNodePoint {
	target := point.nodes[node]
	if target == nil {
		target = &jobBackfillNodePoint{node: node, values: map[string]float64{}, metricStatus: map[string]string{}, text: map[string]string{}}
		point.nodes[node] = target
	}
	return target
}

func buildBackfillSamples(history models.JobHistory, points map[int64]*jobBackfillPoint) ([]models.JobHistorySample, []models.JobNodeHistorySample) {
	identity := jobmonitoring.CanonicalJobIdentity(history.JobID, mergeJSONB(history.Labels, history.Values))
	return buildBackfillSamplesForIdentity(history, identity, points)
}

func buildBackfillSamplesForIdentity(history models.JobHistory, identity jobmonitoring.JobIdentity, points map[int64]*jobBackfillPoint) ([]models.JobHistorySample, []models.JobNodeHistorySample) {
	samples := make([]models.JobHistorySample, 0, len(points))
	nodeSamples := []models.JobNodeHistorySample{}
	sampleState := backfillSampleState(history.FinalState)
	identityValues := models.JSONB{
		"job_id":          identity.DisplayJobID,
		"display_job_id":  identity.DisplayJobID,
		"internal_job_id": identity.InternalJobID,
	}
	if finalState := strings.TrimSpace(history.FinalState); finalState != "" {
		identityValues["backfill.final_state"] = finalState
	}
	if identity.ArrayDisplayID != "" {
		identityValues["array_display_id"] = identity.ArrayDisplayID
	}
	if identity.ArrayJobID != "" {
		identityValues["array_job_id"] = identity.ArrayJobID
	}
	if identity.ArrayTaskID != "" {
		identityValues["array_task_id"] = identity.ArrayTaskID
	}
	labels := mergeJSONB(history.Labels, identityValues)
	for _, point := range points {
		if len(point.values) > 0 {
			values := mergeJSONB(history.Values, identityValues)
			values["backfill.source"] = "prometheus_query_range"
			applyBackfillResourceValues(values, point.values)
			applyBackfillQuality(values, point.metricStatus, point.missingMetrics, point.failedMetrics, []string{"cpu", "memory", "processes"})
			values["data_quality.identity"] = "resolved"
			coverage := backfillNodeCoverageStatus(history, point)
			values["data_quality.node_coverage"] = coverage
			if coverage != "complete" && coverage != "not_applicable" {
				values["data_quality"] = "partial"
			}
			sample := models.JobHistorySample{
				ClusterID:      history.ClusterID,
				JobID:          identity.DisplayJobID,
				User:           history.User,
				JobName:        history.JobName,
				State:          sampleState,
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
				Labels:         labels,
				Values:         values,
				ObservedAt:     point.timestamp,
			}
			sample.AllocatedCPU = optionalBackfillValue(point.values, "allocated_cpu")
			sample.AllocatedMemory = optionalBackfillValue(point.values, "allocated_memory")
			sample.AllocatedGPU = optionalBackfillValue(point.values, "allocated_gpu")
			sample.GPUUsagePercent = optionalBackfillValue(point.values, "gpu_usage_percent")
			samples = append(samples, sample)
		}
		for _, nodePoint := range point.nodes {
			values := models.JSONB{"source": "prometheus_backfill"}
			for key, value := range identityValues {
				values[key] = value
			}
			applyNodeBackfillQuality(values, point, nodePoint, []string{"cpu", "memory"})
			nodeSample := models.JobNodeHistorySample{
				ClusterID:    history.ClusterID,
				JobID:        identity.DisplayJobID,
				Node:         nodePoint.node,
				User:         history.User,
				Partition:    history.Partition,
				State:        sampleState,
				CPU:          nodePoint.values["cpu"],
				Memory:       nodePoint.values["memory"],
				GPUMemory:    nodePoint.values["gpu_memory"],
				GPUProcesses: nodePoint.values["gpu_processes"],
				GRES:         nodePoint.text["gres"],
				Estimated:    false,
				MatchedAsset: false,
				Labels:       mergeJSONB(models.JSONB{"node": nodePoint.node}, labels),
				Values:       values,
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

func backfillNodeCoverageStatus(history models.JobHistory, point *jobBackfillPoint) string {
	if point == nil {
		return "not_applicable"
	}
	expected := uniqueJobNodeStringsByRelation(
		append(splitNodeNamesFromAny(history.Values["job.nodes"]), expandSlurmNodeList(history.Reason)...),
		defaultJobMonitoringNodeRelationConfig(),
	)
	if len(expected) == 0 {
		return "not_applicable"
	}
	matched := make([]string, 0, len(point.nodes))
	for node := range point.nodes {
		matched = append(matched, node)
	}
	if sameJobNodeSet(expected, matched, defaultJobMonitoringNodeRelationConfig()) {
		return "complete"
	}
	return "partial"
}

// applyBackfillResourceValues replaces any resource values inherited from the
// accounting/current snapshot with the values returned by the historical
// Prometheus query. Accounting snapshots can contain zero-valued resource
// fields even when the historical series is real; retaining those fields in
// the evidence JSON would make a valid backfill look like synthetic zero
// usage. Missing metrics are removed rather than carried forward from an
// unrelated snapshot.
func applyBackfillResourceValues(values models.JSONB, pointValues map[string]float64) {
	for metric, key := range map[string]string{
		"cpu":       "job.cpu_usage_cores",
		"memory":    "job.memory_bytes",
		"processes": "job.processes",
	} {
		delete(values, key)
		if value, ok := pointValues[metric]; ok {
			values[key] = value
		}
	}
}

// Historical resource samples represent the interval in which the job was
// running, not the terminal state observed later by Slurm accounting. Keeping
// FinalState in the evidence while using a running sample state prevents a
// completed job's valid historical resource series from being excluded by the
// idle-window evaluator's RUNNING/COMPLETING scope.
func backfillSampleState(finalState string) string {
	switch state := strings.ToUpper(strings.TrimSpace(finalState)); state {
	case "RUNNING", "COMPLETING":
		return state
	default:
		return "RUNNING"
	}
}

func backfillMetricStatus(value float64) string {
	if value == 0 {
		return backfillMetricObservedZero
	}
	return backfillMetricObserved
}

// Query-range aggregations must retain the canonical job label. If a provider
// returns a different job (or drops the identity label while aggregating), the
// sample is unsafe for a job-specific history window and is recorded as an
// identity mismatch instead of being attributed to the requested job.
func backfillJobSeriesMatchesIdentity(labels map[string]string, identity jobmonitoring.JobIdentity) bool {
	jobID := strings.TrimSpace(labels["job_id"])
	arrayDisplayID := strings.TrimSpace(labels["array_display_id"])
	if jobID == "" && arrayDisplayID == "" {
		return false
	}
	if jobID != "" && jobID != strings.TrimSpace(identity.InternalJobID) && jobID != strings.TrimSpace(identity.DisplayJobID) {
		return false
	}
	if arrayDisplayID != "" && arrayDisplayID != strings.TrimSpace(identity.ArrayDisplayID) && arrayDisplayID != strings.TrimSpace(identity.DisplayJobID) {
		return false
	}
	return true
}

func backfillNodeSeriesMatchesIdentity(labels map[string]string, identity jobmonitoring.JobIdentity) bool {
	jobID := strings.TrimSpace(labels["job_id"])
	arrayDisplayID := strings.TrimSpace(labels["array_display_id"])
	if jobID == "" && arrayDisplayID == "" {
		// Node queries are constrained by the exact selector and normally retain
		// only the derived node label after aggregation. In that shape there is
		// no second job identity to contradict the selector.
		return true
	}
	return backfillJobSeriesMatchesIdentity(labels, identity)
}

func markBackfillMetricMissing(points map[int64]*jobBackfillPoint, metric string) {
	for _, point := range points {
		point.missingMetrics[metric] = struct{}{}
	}
}

func markBackfillMetricFailure(points map[int64]*jobBackfillPoint, metric, status string) {
	for _, point := range points {
		point.failedMetrics[metric] = struct{}{}
		point.metricStatus[metric] = status
	}
}

func finalizeBackfillPointQuality(points map[int64]*jobBackfillPoint, metrics []jobBackfillMetric) {
	for _, point := range points {
		for _, metric := range metrics {
			if _, present := point.metricStatus[metric.Key]; present {
				continue
			}
			if _, failed := point.failedMetrics[metric.Key]; failed {
				point.metricStatus[metric.Key] = backfillMetricQueryFailure
				continue
			}
			if _, missing := point.missingMetrics[metric.Key]; missing {
				point.metricStatus[metric.Key] = backfillMetricMissing
			}
		}
	}
}

func applyBackfillQuality(values models.JSONB, statuses map[string]string, missing, failed map[string]struct{}, required []string) {
	if values == nil {
		return
	}
	quality := "ok"
	for _, key := range required {
		status := statuses[key]
		if status == "" {
			if _, exists := failed[key]; exists {
				status = backfillMetricQueryFailure
			} else if _, exists := missing[key]; exists {
				status = backfillMetricMissing
			} else {
				status = backfillMetricMissing
			}
		}
		values["data_quality."+key] = status
		if status == backfillMetricQueryFailure {
			quality = backfillMetricQueryFailure
		} else if status != backfillMetricObserved && status != backfillMetricObservedZero && quality == "ok" {
			quality = "partial"
		}
	}
	values["data_quality"] = quality
}

// applyNodeBackfillQuality keeps node telemetry quality scoped to the node
// sample. A failed or missing node query must not be silently downgraded to a
// generic missing value, nor should a job-level query result contaminate node
// telemetry.
func applyNodeBackfillQuality(values models.JSONB, point *jobBackfillPoint, nodePoint *jobBackfillNodePoint, required []string) {
	statuses := map[string]string{}
	missing := map[string]struct{}{}
	failed := map[string]struct{}{}
	for _, key := range required {
		statuses[key] = nodePoint.metricStatus[key]
		scopedKey := "node." + key
		if _, ok := point.missingMetrics[scopedKey]; ok {
			missing[key] = struct{}{}
		}
		if _, ok := point.failedMetrics[scopedKey]; ok {
			failed[key] = struct{}{}
		}
	}
	applyBackfillQuality(values, statuses, missing, failed, required)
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
	return renderJobBackfillQueryForIdentity(query, clusterCode, jobmonitoring.CanonicalJobIdentity(jobID, nil), rateWindow)
}

var promJobIDLabelPattern = regexp.MustCompile(`\bjob_id\b`)

func renderJobBackfillQueryForIdentity(query string, clusterCode string, identity jobmonitoring.JobIdentity, rateWindow string) string {
	if strings.TrimSpace(rateWindow) == "" {
		rateWindow = "5m"
	}
	internalID := strings.TrimSpace(identity.InternalJobID)
	displayID := strings.TrimSpace(identity.DisplayJobID)
	if internalID == "" {
		internalID = displayID
	}
	if displayID == "" {
		displayID = internalID
	}
	if internalID == "" && displayID == "" {
		return ""
	}
	values := map[string]string{
		"cluster":          clusterCode,
		"job_id":           internalID,
		"internal_job_id":  internalID,
		"array_display_id": displayID,
		"array_job_id":     identity.ArrayJobID,
		"array_task_id":    identity.ArrayTaskID,
		"rate_window":      rateWindow,
	}
	internalQuery := renderMetricQueryWithVariables(query, values)
	// Exporters expose ordinary jobs through job_id and array tasks through
	// array_display_id. Keep both selectors exact and union the two rendered
	// expressions; this avoids fuzzy matching sibling array tasks. The array
	// branch also normalizes grouping/join labels so expressions that aggregate
	// or join on job_id continue to work for the alternate identity.
	arrayQuery := strings.ReplaceAll(query, "$job_id", "$array_display_id")
	arrayQuery = promJobIDLabelPattern.ReplaceAllString(arrayQuery, "array_display_id")
	arrayQuery = renderMetricQueryWithVariables(arrayQuery, values)
	if strings.TrimSpace(arrayQuery) == strings.TrimSpace(internalQuery) {
		return internalQuery
	}
	return "(" + internalQuery + ") or (" + arrayQuery + ")"
}

func jobBackfillMetrics(config models.JSONB, key string) ([]jobBackfillMetric, error) {
	items, ok := config[key].([]any)
	if !ok || len(items) == 0 {
		return nil, fmt.Errorf("job history backfill config %s is required", key)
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
		return nil, fmt.Errorf("job history backfill config %s has no valid queries", key)
	}
	return result, nil
}
