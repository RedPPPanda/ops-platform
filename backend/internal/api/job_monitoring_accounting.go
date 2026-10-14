package api

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

type jobAccountingRecord struct {
	JobID         string
	Labels        map[string]string
	Values        models.JSONB
	SubmitSeconds *float64
	StartSeconds  *float64
	EndSeconds    *float64
	Elapsed       *float64
	AllocatedCPU  *float64
	ObservedAt    time.Time
}

func archiveAccountingJobHistories(repository *jobmonitoring.Repository, prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, cluster models.Cluster, accountingConfig models.JSONB) (int, error) {
	count, err := archiveAccountingJobHistoriesWindow(repository, prometheus, ctx, dataSource, cluster, accountingConfig, nil)
	if err != nil {
		return count, err
	}
	if !configBool(accountingConfig, "reconciliation_enabled", false) {
		return count, nil
	}
	alertRecovered, err := reconcileMissingAlertAccountingJobHistories(repository, prometheus, ctx, dataSource, cluster, accountingConfig)
	if err != nil {
		return count + alertRecovered, err
	}
	reconciled, err := reconcileHistoricalAccountingJobHistories(repository, prometheus, ctx, dataSource, cluster, accountingConfig)
	return count + alertRecovered + reconciled, err
}

func archiveAccountingJobHistoriesWindow(repository *jobmonitoring.Repository, prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, cluster models.Cluster, accountingConfig models.JSONB, evaluationAt *time.Time) (int, error) {
	if !configBool(accountingConfig, "enabled", true) {
		return 0, nil
	}
	selectorLabels := configStringList(accountingConfig, "selector_labels")
	if len(selectorLabels) == 0 {
		selectorLabels = []string{"site", "cluster"}
	}
	infoMetric := configString(accountingConfig, "info_metric", "cluster_ext_slurm_acct_job_info")
	endMetric := configString(accountingConfig, "end_metric", "cluster_ext_slurm_acct_job_end_timestamp_seconds")
	lookbackSeconds := configInt(accountingConfig, "lookback_seconds", 0)
	if lookbackSeconds < 0 {
		lookbackSeconds = 0
	}
	if lookbackSeconds > 31*24*60*60 {
		lookbackSeconds = 31 * 24 * 60 * 60
	}
	queryDataSource := dataSource
	if evaluationAt != nil && queryDataSource.TimeoutSeconds < 30 {
		queryDataSource.TimeoutSeconds = 30
	}
	infoResult, selectorLabel, err := queryAccountingInfo(prometheus, ctx, queryDataSource, cluster.Code, infoMetric, endMetric, selectorLabels, lookbackSeconds, evaluationAt)
	if err != nil {
		return 0, err
	}
	if len(infoResult.Data.Result) == 0 {
		return 0, nil
	}
	records := accountingRecordsFromInfo(infoResult.Data.Result)
	if len(records) == 0 {
		return 0, nil
	}
	metricNames := map[string]string{
		"submit":        configString(accountingConfig, "submit_metric", "cluster_ext_slurm_acct_job_submit_timestamp_seconds"),
		"start":         configString(accountingConfig, "start_metric", "cluster_ext_slurm_acct_job_start_timestamp_seconds"),
		"end":           endMetric,
		"elapsed":       configString(accountingConfig, "elapsed_metric", "cluster_ext_slurm_acct_job_elapsed_seconds"),
		"allocated_cpu": configString(accountingConfig, "alloc_cpus_metric", "cluster_ext_slurm_acct_job_alloc_cpus"),
	}
	for key, metric := range metricNames {
		if strings.TrimSpace(metric) == "" {
			continue
		}
		result, err := prometheus.Query(ctx, queryDataSource, accountingLookbackQuery(metric, endMetric, selectorLabel, cluster.Code, lookbackSeconds, evaluationAt))
		if err != nil {
			return 0, err
		}
		applyAccountingNumericMetric(records, key, result.Data.Result)
	}
	return persistAccountingRecords(repository, ctx, cluster.ID, records)
}

func persistAccountingRecords(repository *jobmonitoring.Repository, ctx context.Context, clusterID uint, records map[string]*jobAccountingRecord) (int, error) {
	if len(records) == 0 {
		return 0, nil
	}
	jobIDs := make([]string, 0, len(records))
	for jobID := range records {
		if strings.TrimSpace(jobID) != "" {
			jobIDs = append(jobIDs, jobID)
		}
	}
	accountingStates, err := repository.FindAccountingStates(clusterID, jobIDs)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			return count, err
		}
		if strings.TrimSpace(record.JobID) == "" {
			continue
		}
		state := normalizeAccountingState(firstAccountingLabel(record.Labels, "state", "job_state"))
		if !terminalJobState(state) || state == "ENDED" {
			continue
		}
		accountingState := accountingStates[record.JobID]
		history, current, hasCurrent := accountingHistoryFromState(accountingState, clusterID, record, state)
		preparedHistory, err := prepareJobHistory(history)
		if err != nil {
			return count, err
		}
		var currentID *uint
		var currentUpdates map[string]any
		var event *models.JobEvent
		if hasCurrent {
			currentID = &current.ID
			currentUpdates = accountingCurrentUpdates(current, history)
			if current.State != history.FinalState {
				nextEvent := accountingTerminalEvent(current, history)
				event = &nextEvent
			}
		}
		if !hasCurrent && accountingState.History != nil && jobmonitoring.AccountingHistoriesEqual(*accountingState.History, preparedHistory) {
			continue
		}
		if err := repository.SaveAccounting(preparedHistory, currentID, currentUpdates, event); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func reconcileMissingAlertAccountingJobHistories(repository *jobmonitoring.Repository, prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, cluster models.Cluster, accountingConfig models.JSONB) (int, error) {
	lookbackSeconds := boundedIntConfig(accountingConfig, "alert_recovery_lookback_seconds", 62*24*60*60, 24*60*60, 90*24*60*60)
	batchSize := boundedIntConfig(accountingConfig, "alert_recovery_batch_size", 100, 10, 300)
	retryAfterSeconds := boundedIntConfig(accountingConfig, "alert_recovery_retry_seconds", 6*60*60, 15*60, 7*24*60*60)
	now := time.Now()
	jobIDs, err := repository.FindMissingAccountingAlertJobIDs(cluster.ID, now.Add(-time.Duration(lookbackSeconds)*time.Second), now.Add(-time.Duration(retryAfterSeconds)*time.Second))
	if err != nil || len(jobIDs) == 0 {
		return 0, err
	}
	metrics := accountingMetricNames(accountingConfig)
	queryDataSource := dataSource
	if queryDataSource.TimeoutSeconds < 30 {
		queryDataSource.TimeoutSeconds = 30
	}
	total := 0
	for start := 0; start < len(jobIDs); start += batchSize {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		end := start + batchSize
		if end > len(jobIDs) {
			end = len(jobIDs)
		}
		result, _, err := queryAccountingMetricsForJobIDs(prometheus, ctx, queryDataSource, cluster.Code, configStringList(accountingConfig, "selector_labels"), metrics, jobIDs[start:end], lookbackSeconds)
		if err != nil {
			return total, err
		}
		records := accountingRecordsFromMetricSet(result.Data.Result, metrics)
		saved, err := persistAccountingRecords(repository, ctx, cluster.ID, records)
		total += saved
		if err != nil {
			return total, err
		}
		if err := repository.RecordAccountingAlertRecoveryAttempt(cluster.ID, jobIDs[start:end], time.Now()); err != nil {
			return total, err
		}
	}
	return total, nil
}

func accountingRecordsFromMetricSet(samples []PrometheusQueryResult, metrics map[string]string) map[string]*jobAccountingRecord {
	byMetric := make(map[string][]PrometheusQueryResult)
	for _, sample := range samples {
		name := strings.TrimSpace(sample.Metric["__name__"])
		if name != "" {
			byMetric[name] = append(byMetric[name], sample)
		}
	}
	records := accountingRecordsFromInfo(byMetric[metrics["info"]])
	for key, metric := range metrics {
		if key == "info" || metric == "" {
			continue
		}
		applyAccountingNumericMetric(records, key, byMetric[metric])
	}
	for jobID, record := range records {
		if accountingTime(record.EndSeconds) == nil {
			delete(records, jobID)
		}
	}
	return records
}

func accountingMetricNames(config models.JSONB) map[string]string {
	return map[string]string{
		"info":          configString(config, "info_metric", "cluster_ext_slurm_acct_job_info"),
		"submit":        configString(config, "submit_metric", "cluster_ext_slurm_acct_job_submit_timestamp_seconds"),
		"start":         configString(config, "start_metric", "cluster_ext_slurm_acct_job_start_timestamp_seconds"),
		"end":           configString(config, "end_metric", "cluster_ext_slurm_acct_job_end_timestamp_seconds"),
		"elapsed":       configString(config, "elapsed_metric", "cluster_ext_slurm_acct_job_elapsed_seconds"),
		"allocated_cpu": configString(config, "alloc_cpus_metric", "cluster_ext_slurm_acct_job_alloc_cpus"),
	}
}

func queryAccountingMetricsForJobIDs(prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, clusterCode string, selectorLabels []string, metrics map[string]string, jobIDs []string, lookbackSeconds int) (jobmonitoring.PrometheusResponse, string, error) {
	if len(selectorLabels) == 0 {
		selectorLabels = []string{"site", "cluster"}
	}
	metricSet := make(map[string]struct{}, len(metrics))
	for _, metric := range metrics {
		if metric = strings.TrimSpace(metric); metric != "" {
			metricSet[metric] = struct{}{}
		}
	}
	metricNames := make([]string, 0, len(metricSet))
	for metric := range metricSet {
		metricNames = append(metricNames, regexp.QuoteMeta(metric))
	}
	sort.Strings(metricNames)
	if len(metricNames) == 0 || len(jobIDs) == 0 {
		return jobmonitoring.PrometheusResponse{}, "", nil
	}
	jobPatterns := make([]string, 0, len(jobIDs))
	for _, jobID := range jobIDs {
		jobID = strings.TrimSpace(jobID)
		if jobID != "" {
			jobPatterns = append(jobPatterns, regexp.QuoteMeta(jobID))
		}
	}
	sort.Strings(jobPatterns)
	if len(jobPatterns) == 0 {
		return jobmonitoring.PrometheusResponse{}, "", nil
	}
	selector := "^(" + strings.Join(metricNames, "|") + ")$"
	jobSelector := "^(" + strings.Join(jobPatterns, "|") + ")$"
	last := jobmonitoring.PrometheusResponse{}
	for _, label := range selectorLabels {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		query := fmt.Sprintf(`last_over_time({__name__=~"%s",%s="%s",job_id=~"%s"}[%ds])`, selector, label, escapePrometheusLabelValue(clusterCode), jobSelector, lookbackSeconds)
		result, err := prometheus.Query(ctx, dataSource, query)
		if err != nil {
			return result, label, err
		}
		if len(result.Data.Result) > 0 {
			return result, label, nil
		}
		last = result
	}
	return last, strings.TrimSpace(selectorLabels[0]), nil
}

func boundedIntConfig(config models.JSONB, key string, fallback int, minimum int, maximum int) int {
	value := configInt(config, key, fallback)
	if value < minimum {
		return minimum
	}
	if value > maximum {
		return maximum
	}
	return value
}

func reconcileHistoricalAccountingJobHistories(repository *jobmonitoring.Repository, prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, cluster models.Cluster, accountingConfig models.JSONB) (int, error) {
	now := time.Now().UTC().Truncate(time.Minute)
	infoMetric := configString(accountingConfig, "info_metric", "cluster_ext_slurm_acct_job_info")
	selectorLabels := configStringList(accountingConfig, "selector_labels")
	if len(selectorLabels) == 0 {
		selectorLabels = []string{"site", "cluster"}
	}
	sourceAvailable, err := accountingSourceHasSeries(prometheus, ctx, dataSource, cluster.Code, infoMetric, selectorLabels)
	if err != nil {
		return 0, err
	}
	if !sourceAvailable {
		return 0, nil
	}
	lookbackSeconds := configInt(accountingConfig, "reconciliation_lookback_seconds", 14*24*60*60)
	windowSeconds := configInt(accountingConfig, "reconciliation_window_seconds", 60*60)
	minimumWindowSeconds := configInt(accountingConfig, "reconciliation_min_window_seconds", 15*60)
	windowsPerRun := configInt(accountingConfig, "reconciliation_windows_per_run", 1)
	if lookbackSeconds < windowSeconds {
		lookbackSeconds = windowSeconds
	}
	if lookbackSeconds > 31*24*60*60 {
		lookbackSeconds = 31 * 24 * 60 * 60
	}
	if windowSeconds < 15*60 {
		windowSeconds = 15 * 60
	}
	if windowSeconds > 6*60*60 {
		windowSeconds = 6 * 60 * 60
	}
	if minimumWindowSeconds < 5*60 {
		minimumWindowSeconds = 5 * 60
	}
	if minimumWindowSeconds > windowSeconds {
		minimumWindowSeconds = windowSeconds
	}
	if windowsPerRun < 1 {
		windowsPerRun = 1
	}
	if windowsPerRun > 4 {
		windowsPerRun = 4
	}
	recentLookback := configInt(accountingConfig, "lookback_seconds", 2*60*60)
	upperBound := now.Add(-time.Duration(recentLookback) * time.Second)
	initial := now.Add(-time.Duration(lookbackSeconds) * time.Second)
	cursor, err := repository.LoadAccountingReconciliationCursor(dataSource.ID, cluster.ID, initial)
	if err != nil {
		return 0, err
	}
	total := 0
	for index := 0; index < windowsPerRun; index++ {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		start := cursor.CursorAt
		if start.IsZero() || !start.Before(upperBound) {
			start = initial
		}
		attemptWindowSeconds := windowSeconds
		end := start.Add(time.Duration(attemptWindowSeconds) * time.Second)
		if end.After(upperBound) {
			end = upperBound
		}
		if !end.After(start) {
			break
		}
		var count int
		for {
			windowConfig := cloneJSONB(accountingConfig)
			windowConfig["lookback_seconds"] = int(end.Sub(start) / time.Second)
			windowConfig["reconciliation_enabled"] = false
			count, err = archiveAccountingJobHistoriesWindow(repository, prometheus, ctx, dataSource, cluster, windowConfig, &end)
			if err == nil {
				break
			}
			currentWindowSeconds := int(end.Sub(start) / time.Second)
			if !retryableAccountingWindowError(err) || currentWindowSeconds <= minimumWindowSeconds {
				return total, err
			}
			attemptWindowSeconds = currentWindowSeconds / 2
			if attemptWindowSeconds < minimumWindowSeconds {
				attemptWindowSeconds = minimumWindowSeconds
			}
			end = start.Add(time.Duration(attemptWindowSeconds) * time.Second)
		}
		total += count
		if err := repository.AdvanceAccountingReconciliationCursor(cursor.ID, end, time.Now()); err != nil {
			return total, err
		}
		cursor.CursorAt = end
	}
	return total, nil
}

func accountingSourceHasSeries(prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, clusterCode string, metric string, selectorLabels []string) (bool, error) {
	for _, label := range selectorLabels {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		query := fmt.Sprintf("count(%s)", accountingQuery(metric, label, clusterCode))
		result, err := prometheus.Query(ctx, dataSource, query)
		if err != nil {
			return false, err
		}
		if len(result.Data.Result) > 0 {
			return true, nil
		}
	}
	return false, nil
}

func retryableAccountingWindowError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "deadline exceeded") || strings.Contains(message, "timeout") || strings.Contains(message, "timed out")
}

func cloneJSONB(source models.JSONB) models.JSONB {
	result := make(models.JSONB, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func queryAccountingInfo(prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, clusterCode string, metric string, endMetric string, selectorLabels []string, lookbackSeconds int, evaluationAt *time.Time) (PrometheusQueryResponse, string, error) {
	var last PrometheusQueryResponse
	for _, label := range selectorLabels {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		result, err := prometheus.Query(ctx, dataSource, accountingLookbackQuery(metric, endMetric, label, clusterCode, lookbackSeconds, evaluationAt))
		if err != nil {
			return result, label, err
		}
		if len(result.Data.Result) > 0 {
			return result, label, nil
		}
		last = result
	}
	if len(selectorLabels) == 0 {
		result, err := prometheus.Query(ctx, dataSource, accountingLookbackQuery(metric, endMetric, "", "", lookbackSeconds, evaluationAt))
		return result, "", err
	}
	return last, strings.TrimSpace(selectorLabels[0]), nil
}

func accountingLookbackQuery(metric string, endMetric string, selectorLabel string, clusterCode string, lookbackSeconds int, evaluationAt *time.Time) string {
	query := accountingQuery(metric, selectorLabel, clusterCode)
	if lookbackSeconds <= 0 || strings.TrimSpace(query) == "" {
		return query
	}
	endQuery := accountingQuery(endMetric, selectorLabel, clusterCode)
	if strings.TrimSpace(endQuery) == "" {
		return fmt.Sprintf("last_over_time(%s[%ds])", query, lookbackSeconds)
	}
	if evaluationAt != nil && !evaluationAt.IsZero() {
		evaluationUnix := evaluationAt.Unix()
		windowStartUnix := evaluationUnix - int64(lookbackSeconds)
		return fmt.Sprintf("last_over_time(%s[%ds] @ %d) and on(job_id) (last_over_time(%s[%ds] @ %d) >= %d)", query, lookbackSeconds, evaluationUnix, endQuery, lookbackSeconds, evaluationUnix, windowStartUnix)
	}
	return fmt.Sprintf("last_over_time(%s[%ds]) and on(job_id) (last_over_time(%s[%ds]) >= time()-%d)", query, lookbackSeconds, endQuery, lookbackSeconds, lookbackSeconds)
}

func accountingQuery(metric string, selectorLabel string, clusterCode string) string {
	metric = strings.TrimSpace(metric)
	selectorLabel = strings.TrimSpace(selectorLabel)
	if metric == "" || selectorLabel == "" || strings.TrimSpace(clusterCode) == "" {
		return metric
	}
	return fmt.Sprintf(`%s{%s="%s"}`, metric, selectorLabel, escapePrometheusLabelValue(clusterCode))
}

func accountingRecordsFromInfo(samples []PrometheusQueryResult) map[string]*jobAccountingRecord {
	records := map[string]*jobAccountingRecord{}
	for _, sample := range samples {
		jobID := firstAccountingLabel(sample.Metric, "job_id", "jobid", "job_id_raw", "JobIDRaw")
		if jobID == "" {
			continue
		}
		record := records[jobID]
		if record == nil {
			record = &jobAccountingRecord{JobID: jobID, Labels: map[string]string{}, Values: models.JSONB{}}
			records[jobID] = record
		}
		for key, value := range sample.Metric {
			record.Labels[key] = value
		}
		record.Values["accounting.info"] = prometheusSampleValue(sample)
		if observedAt := prometheusSampleTimestamp(sample); observedAt != nil {
			record.ObservedAt = *observedAt
		}
	}
	return records
}

func applyAccountingNumericMetric(records map[string]*jobAccountingRecord, key string, samples []PrometheusQueryResult) {
	for _, sample := range samples {
		jobID := firstAccountingLabel(sample.Metric, "job_id", "jobid", "job_id_raw", "JobIDRaw")
		if jobID == "" {
			continue
		}
		record := records[jobID]
		if record == nil {
			continue
		}
		value := prometheusSampleValue(sample)
		record.Values["accounting."+key] = value
		switch key {
		case "submit":
			record.SubmitSeconds = &value
		case "start":
			record.StartSeconds = &value
		case "end":
			record.EndSeconds = &value
		case "elapsed":
			record.Elapsed = &value
		case "allocated_cpu":
			record.AllocatedCPU = &value
		}
		if observedAt := prometheusSampleTimestamp(sample); observedAt != nil && (record.ObservedAt.IsZero() || observedAt.After(record.ObservedAt)) {
			record.ObservedAt = *observedAt
		}
	}
}

func accountingHistory(repository *jobmonitoring.Repository, clusterID uint, record *jobAccountingRecord, state string) (models.JobHistory, models.JobCurrent, bool, error) {
	accountingState, err := repository.FindAccountingState(clusterID, record.JobID)
	if err != nil {
		return models.JobHistory{}, models.JobCurrent{}, false, err
	}
	history, current, hasCurrent := accountingHistoryFromState(accountingState, clusterID, record, state)
	return history, current, hasCurrent, nil
}

func accountingHistoryFromState(accountingState jobmonitoring.AccountingState, clusterID uint, record *jobAccountingRecord, state string) (models.JobHistory, models.JobCurrent, bool) {
	var current models.JobCurrent
	hasCurrent := accountingState.Current != nil
	history := models.JobHistory{ClusterID: clusterID, JobID: record.JobID}
	if hasCurrent {
		current = *accountingState.Current
		history = jobHistoryFromCurrent(current)
	} else if accountingState.History != nil {
		history = *accountingState.History
	}
	history.FinalState = state
	history.User = preferNonEmpty(firstAccountingLabel(record.Labels, "user", "User"), history.User)
	history.JobName = preferNonEmpty(firstAccountingLabel(record.Labels, "job_name", "jobname", "JobName"), history.JobName)
	history.Partition = preferNonEmpty(firstAccountingLabel(record.Labels, "partition", "Partition"), history.Partition)
	accountingReason := firstAccountingLabel(record.Labels, "reason", "Reason")
	if accountingReason == "" {
		accountingReason = firstAccountingLabel(record.Labels, "exit_code", "ExitCode")
	}
	history.Reason = preferNonEmpty(accountingReason, history.Reason)
	history.SubmitTime = preferTime(accountingTime(record.SubmitSeconds), history.SubmitTime)
	history.StartTime = preferTime(accountingTime(record.StartSeconds), history.StartTime)
	endTime := accountingTime(record.EndSeconds)
	if endTime != nil {
		history.EndObservedAt = *endTime
		history.LastSeenAt = *endTime
	} else if !record.ObservedAt.IsZero() {
		history.EndObservedAt = record.ObservedAt
		history.LastSeenAt = record.ObservedAt
	}
	history.FirstObservedAt = earliestNonZeroTime(&history.FirstObservedAt, history.SubmitTime, history.StartTime, &history.EndObservedAt)
	if history.LastSeenAt.IsZero() {
		history.LastSeenAt = history.EndObservedAt
	}
	history.Labels = mergeJSONB(history.Labels, labelsToJSONB(record.Labels))
	values := mergeJSONB(history.Values, record.Values)
	values["accounting.source"] = "cluster_ext_slurm_acct"
	values["accounting.final_state"] = state
	values["accounting.exit_code"] = firstAccountingLabel(record.Labels, "exit_code", "ExitCode")
	values["accounting.reason"] = history.Reason
	if record.AllocatedCPU != nil {
		values["allocated_cpu"] = *record.AllocatedCPU
		values["job.allocated_cpu_cores"] = *record.AllocatedCPU
	}
	if record.Elapsed != nil {
		values["elapsed_seconds"] = *record.Elapsed
		values["job.elapsed_seconds"] = *record.Elapsed
	}
	history.Values = values
	if history.Health == "" {
		history.Health = "normal"
	}
	return history, current, hasCurrent
}

func accountingCurrentUpdates(current models.JobCurrent, history models.JobHistory) map[string]any {
	values := mergeJSONB(current.Values, history.Values)
	updates := map[string]any{
		"active":           false,
		"terminal":         true,
		"state":            history.FinalState,
		"reason":           history.Reason,
		"health":           history.Health,
		"user":             history.User,
		"job_name":         history.JobName,
		"partition":        history.Partition,
		"submit_time":      history.SubmitTime,
		"start_time":       history.StartTime,
		"last_observed_at": history.EndObservedAt,
		"last_seen_at":     history.LastSeenAt,
		"labels":           mergeJSONB(current.Labels, history.Labels),
		"values":           values,
	}
	if allocatedCPU, ok := values["allocated_cpu"].(float64); ok {
		updates["allocated_cpu"] = &allocatedCPU
	}
	if elapsed, ok := values["elapsed_seconds"].(float64); ok {
		updates["elapsed_seconds"] = &elapsed
	}
	return updates
}

func accountingTerminalEvent(current models.JobCurrent, history models.JobHistory) models.JobEvent {
	return models.JobEvent{
		ClusterID:  history.ClusterID,
		JobID:      history.JobID,
		EventType:  "state_change",
		FromState:  current.State,
		ToState:    history.FinalState,
		Reason:     history.Reason,
		Health:     history.Health,
		ToHealth:   history.Health,
		Message:    "作业 accounting 终态确认",
		Labels:     ensureJSONB(history.Labels),
		Values:     ensureJSONB(history.Values),
		ObservedAt: history.EndObservedAt,
	}
}

func normalizeAccountingState(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if before, _, ok := strings.Cut(value, " "); ok {
		value = before
	}
	if before, _, ok := strings.Cut(value, "+"); ok {
		value = before
	}
	return value
}

func firstAccountingLabel(labels map[string]string, keys ...string) string {
	for _, key := range keys {
		if value := strings.TrimSpace(labels[key]); value != "" {
			return value
		}
	}
	return ""
}

func labelsToJSONB(labels map[string]string) models.JSONB {
	result := models.JSONB{}
	for key, value := range labels {
		result[key] = value
	}
	return result
}

func accountingTime(value *float64) *time.Time {
	if value == nil || *value <= 0 {
		return nil
	}
	seconds := int64(*value)
	t := time.Unix(seconds, 0)
	return &t
}

func preferNonEmpty(next string, current string) string {
	if strings.TrimSpace(next) != "" {
		return strings.TrimSpace(next)
	}
	return current
}

func preferTime(next *time.Time, current *time.Time) *time.Time {
	if next != nil && !next.IsZero() {
		return next
	}
	return current
}

func firstNonZeroTime(values ...*time.Time) time.Time {
	for _, value := range values {
		if value != nil && !value.IsZero() {
			return *value
		}
	}
	return time.Now()
}

func earliestNonZeroTime(values ...*time.Time) time.Time {
	var earliest time.Time
	for _, value := range values {
		if value == nil || value.IsZero() {
			continue
		}
		if earliest.IsZero() || value.Before(earliest) {
			earliest = *value
		}
	}
	if earliest.IsZero() {
		return time.Now()
	}
	return earliest
}
