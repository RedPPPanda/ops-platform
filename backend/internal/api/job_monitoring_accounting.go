package api

import (
	"context"
	"fmt"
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
	if !configBool(accountingConfig, "enabled", true) {
		return 0, nil
	}
	selectorLabels := configStringList(accountingConfig, "selector_labels")
	if len(selectorLabels) == 0 {
		selectorLabels = []string{"site", "cluster"}
	}
	infoMetric := configString(accountingConfig, "info_metric", "cluster_ext_slurm_acct_job_info")
	infoResult, selectorLabel, err := queryAccountingInfo(prometheus, ctx, dataSource, cluster.Code, infoMetric, selectorLabels)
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
		"end":           configString(accountingConfig, "end_metric", "cluster_ext_slurm_acct_job_end_timestamp_seconds"),
		"elapsed":       configString(accountingConfig, "elapsed_metric", "cluster_ext_slurm_acct_job_elapsed_seconds"),
		"allocated_cpu": configString(accountingConfig, "alloc_cpus_metric", "cluster_ext_slurm_acct_job_alloc_cpus"),
	}
	for key, metric := range metricNames {
		if strings.TrimSpace(metric) == "" {
			continue
		}
		result, err := prometheus.Query(ctx, dataSource, accountingQuery(metric, selectorLabel, cluster.Code))
		if err != nil {
			return 0, err
		}
		applyAccountingNumericMetric(records, key, result.Data.Result)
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
		history, current, hasCurrent, err := accountingHistory(repository, cluster.ID, record, state)
		if err != nil {
			return count, err
		}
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
		if err := repository.SaveAccounting(preparedHistory, currentID, currentUpdates, event); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func queryAccountingInfo(prometheus jobmonitoring.PrometheusClient, ctx context.Context, dataSource models.DataSource, clusterCode string, metric string, selectorLabels []string) (PrometheusQueryResponse, string, error) {
	var last PrometheusQueryResponse
	for _, label := range selectorLabels {
		label = strings.TrimSpace(label)
		if label == "" {
			continue
		}
		result, err := prometheus.Query(ctx, dataSource, accountingQuery(metric, label, clusterCode))
		if err != nil {
			return result, label, err
		}
		if len(result.Data.Result) > 0 {
			return result, label, nil
		}
		last = result
	}
	if len(selectorLabels) == 0 {
		result, err := prometheus.Query(ctx, dataSource, strings.TrimSpace(metric))
		return result, "", err
	}
	return last, strings.TrimSpace(selectorLabels[0]), nil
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
	return history, current, hasCurrent, nil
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
