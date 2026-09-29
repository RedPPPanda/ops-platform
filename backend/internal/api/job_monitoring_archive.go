package api

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type JobMonitoringArchiveResult struct {
	Clusters              int
	Jobs                  int
	Events                int
	Histories             int
	Samples               int
	NodeSamples           int
	SkippedSamples        int
	SkippedNodeSamples    int
	BackfilledJobs        int
	BackfilledSamples     int
	BackfilledNodeSamples int
	BackfillErrors        int
	MissingCurrentJobs    int
	MissingCurrentSkipped int
	MissingCurrentErrors  int
	Cleaned               int64
	Skipped               int
	QueryDurationMS       int64
	ArchiveDurationMS     int64
	AccountingDurationMS  int64
	CleanupDurationMS     int64
}

// deduplicateJobMonitoringItems keeps the archive input unique on the same
// cluster/job key used by job_currents and job_histories. Prometheus query
// results can contain duplicate rows for a job; allowing them through would
// make one batch contain multiple upserts for the same unique key.
func deduplicateJobMonitoringItems(items []JobMonitoringItem) []JobMonitoringItem {
	result := make([]JobMonitoringItem, 0, len(items))
	indexes := make(map[string]int, len(items))
	observedAt := make([]time.Time, 0, len(items))
	for _, item := range items {
		jobID := strings.TrimSpace(item.JobID)
		if jobID == "" {
			continue
		}
		item.JobID = jobID
		itemObservedAt := time.Time{}
		if item.ObservedAt != nil && !item.ObservedAt.IsZero() {
			itemObservedAt = *item.ObservedAt
		}
		index, exists := indexes[jobID]
		if !exists {
			indexes[jobID] = len(result)
			result = append(result, item)
			observedAt = append(observedAt, itemObservedAt)
			continue
		}
		if itemObservedAt.After(observedAt[index]) {
			result[index] = item
			observedAt[index] = itemObservedAt
		}
	}
	return result
}

func ArchiveJobMonitoring(ctx context.Context, taskConfig models.JSONB) (JobMonitoringArchiveResult, error) {
	sourceConfig := configObjectFromJSONB(taskConfig, "source")
	policyConfig := configObjectFromJSONB(taskConfig, "policy")
	if err := SyncDataSourceConfigProjection(); err != nil {
		return JobMonitoringArchiveResult{}, err
	}
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		return JobMonitoringArchiveResult{}, err
	}
	clusters, err := jobArchiveClusters(sourceConfig)
	if err != nil {
		return JobMonitoringArchiveResult{}, err
	}
	if len(clusters) == 0 {
		return JobMonitoringArchiveResult{}, fmt.Errorf("no clusters matched for job monitoring archive")
	}
	result := JobMonitoringArchiveResult{}
	maxJobs := configInt(policyConfig, "max_jobs_per_cluster", 5000)
	if maxJobs <= 0 {
		maxJobs = 5000
	}
	if maxJobs > 20000 {
		maxJobs = 20000
	}
	dataSourceKeys := stringSet(configStringList(sourceConfig, "data_source_keys"))
	for _, cluster := range clusters {
		dataSource, dsConfig, ok, err := clusterMonitoringDataSource(cluster)
		if err != nil {
			return result, err
		}
		if !ok || (len(dataSourceKeys) > 0 && !dataSourceKeys[dataSource.DefinitionKey]) {
			result.Skipped++
			continue
		}
		templateConfig, status := jobMonitoringTemplateConfig(cluster)
		if !status.Configured {
			result.Skipped++
			continue
		}
		jobConfig := parseJobMetricConfigForCluster(cluster, dsConfig, templateConfig)
		response := JobMonitoringResponse{Records: []JobMonitoringRecord{}, TopResults: map[string][]JobMonitoringRecord{}, SummaryValues: models.JSONB{}}
		request := (&http.Request{}).WithContext(ctx)
		ginCtx := &gin.Context{Request: request}
		queryStartedAt := time.Now()
		if err := fillJobMonitoringResponse(ginCtx, dataSource, cluster, jobConfig, "", "", "", "", configuredJobMonitoringDefaultSort(jobConfig), "desc", 1, maxJobs, &response); err != nil {
			return result, err
		}
		result.QueryDurationMS += time.Since(queryStartedAt).Milliseconds()
		archiveStartedAt := time.Now()
		archiveResult, err := archiveJobMonitoringItems(cluster, jobConfig, response.Items, policyConfig)
		if err != nil {
			return result, err
		}
		result.ArchiveDurationMS += time.Since(archiveStartedAt).Milliseconds()
		if configBool(policyConfig, "archive_history", true) && configBool(policyConfig, "archive_accounting", true) {
			accountingStartedAt := time.Now()
			accountingHistories, err := archiveAccountingJobHistories(ctx, dataSource, cluster, configObjectFromJSONB(taskConfig, "accounting"))
			if err != nil {
				return result, err
			}
			result.AccountingDurationMS += time.Since(accountingStartedAt).Milliseconds()
			archiveResult.Histories += accountingHistories
		}
		result.Clusters++
		result.Jobs += archiveResult.Jobs
		result.Events += archiveResult.Events
		result.Histories += archiveResult.Histories
		result.Samples += archiveResult.Samples
		result.NodeSamples += archiveResult.NodeSamples
		result.SkippedSamples += archiveResult.SkippedSamples
		result.SkippedNodeSamples += archiveResult.SkippedNodeSamples
		if configBool(policyConfig, "run_backfill_inline", false) {
			backfillResult, err := backfillJobHistorySamples(ctx, dataSource, cluster, configObjectFromJSONB(taskConfig, "backfill"))
			if err != nil {
				return result, err
			}
			result.BackfilledJobs += backfillResult.Jobs
			result.BackfilledSamples += backfillResult.Samples
			result.BackfilledNodeSamples += backfillResult.NodeSamples
			result.BackfillErrors += backfillResult.Errors
		}
	}
	cleanupStartedAt := time.Now()
	cleaned, err := cleanupJobArchive(policyConfig)
	if err != nil {
		return result, err
	}
	result.CleanupDurationMS += time.Since(cleanupStartedAt).Milliseconds()
	result.Cleaned = cleaned
	return result, nil
}

func BackfillJobHistory(ctx context.Context, taskConfig models.JSONB) (JobMonitoringArchiveResult, error) {
	sourceConfig := configObjectFromJSONB(taskConfig, "source")
	backfillConfig := configObjectFromJSONB(taskConfig, "backfill")
	if err := SyncDataSourceConfigProjection(); err != nil {
		return JobMonitoringArchiveResult{}, err
	}
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		return JobMonitoringArchiveResult{}, err
	}
	clusters, err := jobArchiveClusters(sourceConfig)
	if err != nil {
		return JobMonitoringArchiveResult{}, err
	}
	if len(clusters) == 0 {
		return JobMonitoringArchiveResult{}, fmt.Errorf("no clusters matched for job history backfill")
	}
	result := JobMonitoringArchiveResult{}
	dataSourceKeys := stringSet(configStringList(sourceConfig, "data_source_keys"))
	for _, cluster := range clusters {
		dataSource, _, ok, err := clusterMonitoringDataSource(cluster)
		if err != nil {
			return result, err
		}
		if !ok || (len(dataSourceKeys) > 0 && !dataSourceKeys[dataSource.DefinitionKey]) {
			result.Skipped++
			continue
		}
		backfillResult, err := backfillJobHistorySamples(ctx, dataSource, cluster, backfillConfig)
		if err != nil {
			return result, err
		}
		missingCurrentResult, err := backfillMissingRunningJobCurrents(ctx, dataSource, cluster, backfillConfig)
		if err != nil {
			return result, err
		}
		result.Clusters++
		result.BackfilledJobs += backfillResult.Jobs
		result.BackfilledSamples += backfillResult.Samples
		result.BackfilledNodeSamples += backfillResult.NodeSamples
		result.BackfillErrors += backfillResult.Errors
		result.MissingCurrentJobs += missingCurrentResult.Jobs
		result.MissingCurrentSkipped += missingCurrentResult.Skipped
		result.MissingCurrentErrors += missingCurrentResult.Errors
	}
	return result, nil
}

func ArchiveJobAccounting(ctx context.Context, taskConfig models.JSONB) (JobMonitoringArchiveResult, error) {
	sourceConfig := configObjectFromJSONB(taskConfig, "source")
	accountingConfig := configObjectFromJSONB(taskConfig, "accounting")
	if err := SyncDataSourceConfigProjection(); err != nil {
		return JobMonitoringArchiveResult{}, err
	}
	clusters, err := jobArchiveClusters(sourceConfig)
	if err != nil {
		return JobMonitoringArchiveResult{}, err
	}
	if len(clusters) == 0 {
		return JobMonitoringArchiveResult{}, fmt.Errorf("no clusters matched for job accounting archive")
	}
	result := JobMonitoringArchiveResult{}
	dataSourceKeys := stringSet(configStringList(sourceConfig, "data_source_keys"))
	for _, cluster := range clusters {
		dataSource, _, ok, err := clusterMonitoringDataSource(cluster)
		if err != nil {
			return result, err
		}
		if !ok || (len(dataSourceKeys) > 0 && !dataSourceKeys[dataSource.DefinitionKey]) {
			result.Skipped++
			continue
		}
		startedAt := time.Now()
		histories, err := archiveAccountingJobHistories(ctx, dataSource, cluster, accountingConfig)
		if err != nil {
			return result, err
		}
		result.Clusters++
		result.Histories += histories
		result.AccountingDurationMS += time.Since(startedAt).Milliseconds()
	}
	return result, nil
}

func CleanupJobArchive(ctx context.Context, taskConfig models.JSONB) (JobMonitoringArchiveResult, error) {
	if err := ctx.Err(); err != nil {
		return JobMonitoringArchiveResult{}, err
	}
	policyConfig := configObjectFromJSONB(taskConfig, "policy")
	cleaned, err := cleanupJobArchive(policyConfig)
	if err != nil {
		return JobMonitoringArchiveResult{}, err
	}
	return JobMonitoringArchiveResult{Cleaned: cleaned}, nil
}

func jobArchiveClusters(sourceConfig models.JSONB) ([]models.Cluster, error) {
	query := database.DB.Order("id ASC")
	if codes := configStringList(sourceConfig, "cluster_codes"); len(codes) > 0 {
		query = query.Where("code IN ?", codes)
	}
	var clusters []models.Cluster
	if err := query.Find(&clusters).Error; err != nil {
		return nil, err
	}
	return clusters, nil
}

type jobArchiveClusterResult struct {
	Jobs               int
	Events             int
	Histories          int
	Samples            int
	NodeSamples        int
	SkippedSamples     int
	SkippedNodeSamples int
}

func archiveJobMonitoringItems(cluster models.Cluster, config jobMetricConfig, items []JobMonitoringItem, policyConfig models.JSONB) (jobArchiveClusterResult, error) {
	result := jobArchiveClusterResult{}
	now := time.Now()
	items = deduplicateJobMonitoringItems(items)
	seen := make([]string, 0, len(items))
	seenSet := map[string]bool{}
	archiveCurrent := configBool(policyConfig, "archive_current", true)
	archiveEvents := configBool(policyConfig, "archive_events", true)
	archiveHistory := configBool(policyConfig, "archive_history", true)
	archiveSamples := configBool(policyConfig, "archive_samples", true)
	archiveNodeSamples := configBool(policyConfig, "archive_node_samples", true)
	historySampleInterval := configInt(policyConfig, "history_sample_interval_seconds", 0)
	nodeHistorySampleInterval := configInt(policyConfig, "node_history_sample_interval_seconds", historySampleInterval)
	for _, item := range items {
		jobID := strings.TrimSpace(item.JobID)
		if jobID == "" || seenSet[jobID] {
			continue
		}
		seenSet[jobID] = true
		seen = append(seen, jobID)
	}
	latestSampleTimes := map[string]time.Time{}
	latestNodeSampleTimes := map[string]time.Time{}
	if archiveSamples && historySampleInterval > 0 && len(seen) > 0 {
		var err error
		latestSampleTimes, err = latestJobHistorySampleTimes(cluster.ID, seen)
		if err != nil {
			return result, err
		}
	}
	if archiveNodeSamples && nodeHistorySampleInterval > 0 && len(seen) > 0 {
		var err error
		latestNodeSampleTimes, err = latestJobNodeHistorySampleTimes(cluster.ID, seen)
		if err != nil {
			return result, err
		}
	}

	existingByJobID := map[string]models.JobCurrent{}
	if len(seen) > 0 {
		var existingRows []models.JobCurrent
		if err := database.DB.Where("cluster_id = ? AND job_id IN ?", cluster.ID, seen).Find(&existingRows).Error; err != nil {
			return result, err
		}
		for _, row := range existingRows {
			existingByJobID[row.JobID] = row
		}
	}

	currents := make([]models.JobCurrent, 0, len(items))
	events := []models.JobEvent{}
	histories := []models.JobHistory{}
	samples := []models.JobHistorySample{}
	nodeSamples := []models.JobNodeHistorySample{}
	for _, item := range items {
		if strings.TrimSpace(item.JobID) == "" {
			continue
		}
		observedAt := now
		if item.ObservedAt != nil && !item.ObservedAt.IsZero() {
			observedAt = *item.ObservedAt
		}
		record := jobMonitoringRecord(item, config)
		current := jobCurrentFromItem(cluster.ID, item, record, observedAt, now)
		existing, exists := existingByJobID[item.JobID]
		isNew := !exists
		if shouldSkipPostTerminalJobArchive(existing, isNew, item) {
			continue
		}
		if archiveCurrent {
			if isNew {
				current.FirstObservedAt = observedAt
			} else {
				current.FirstObservedAt = existing.FirstObservedAt
				if current.FirstObservedAt.IsZero() || observedAt.Before(current.FirstObservedAt) {
					current.FirstObservedAt = observedAt
				}
			}
			currents = append(currents, current)
			result.Jobs++
		}
		if archiveEvents {
			nextEvents := jobEventsForChange(cluster.ID, item, record, existing, isNew, observedAt)
			events = append(events, nextEvents...)
			result.Events += len(nextEvents)
		}
		if archiveHistory && terminalJobState(item.State) {
			history := jobHistoryFromCurrent(current)
			histories = append(histories, history)
			result.Histories++
		}
		if archiveSamples {
			sample := jobHistorySampleFromCurrent(current, observedAt)
			if shouldArchiveJobHistorySample(latestSampleTimes, sample.JobID, sample.ObservedAt, historySampleInterval) {
				samples = append(samples, sample)
				result.Samples++
				latestSampleTimes[sample.JobID] = sample.ObservedAt
			} else {
				result.SkippedSamples++
			}
		}
		if archiveNodeSamples {
			nextNodeSamples := jobNodeHistorySamplesFromCurrent(current, observedAt)
			for _, sample := range nextNodeSamples {
				sampleKey := jobNodeSampleKey(sample.JobID, sample.Node)
				if shouldArchiveJobNodeHistorySample(latestNodeSampleTimes, sampleKey, sample.ObservedAt, nodeHistorySampleInterval) {
					nodeSamples = append(nodeSamples, sample)
					result.NodeSamples++
					latestNodeSampleTimes[sampleKey] = sample.ObservedAt
				} else {
					result.SkippedNodeSamples++
				}
			}
		}
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if archiveCurrent && len(currents) > 0 {
			if err := upsertJobCurrents(tx, currents); err != nil {
				return err
			}
		}
		if len(events) > 0 {
			if err := tx.CreateInBatches(&events, 500).Error; err != nil {
				return err
			}
		}
		if len(histories) > 0 {
			for _, history := range histories {
				if err := upsertJobHistoryWithDB(tx, history); err != nil {
					return err
				}
			}
		}
		if len(samples) > 0 {
			if err := tx.CreateInBatches(&samples, 1000).Error; err != nil {
				return err
			}
		}
		if len(nodeSamples) > 0 {
			if err := tx.CreateInBatches(&nodeSamples, 1000).Error; err != nil {
				return err
			}
		}
		if archiveCurrent {
			query := tx.Model(&models.JobCurrent{}).Where("cluster_id = ? AND active = ?", cluster.ID, true)
			if len(seen) > 0 {
				query = query.Where("job_id NOT IN ?", seen)
			}
			query = query.Where("NOT (values->>'backfill.source' = ? AND last_seen_at >= ?)", "prometheus_missing_current", now.Add(-10*time.Minute))
			if err := query.Updates(map[string]any{"active": false, "updated_at": now}).Error; err != nil {
				return err
			}
		}
		if archiveHistory {
			missingHistories, err := archiveMissingJobHistoriesWithDB(tx, cluster.ID, seen, policyConfig, now)
			if err != nil {
				return err
			}
			result.Histories += missingHistories
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

func upsertJobCurrents(db *gorm.DB, items []models.JobCurrent) error {
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "cluster_id"},
			{Name: "job_id"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"user",
			"job_name",
			"state",
			"reason",
			"partition",
			"health",
			"health_message",
			"cpu",
			"allocated_cpu",
			"memory",
			"allocated_memory",
			"read_bps",
			"write_bps",
			"processes",
			"allocated_gpu",
			"gpu_memory",
			"gpu_processes",
			"gpu_usage_percent",
			"submit_time",
			"start_time",
			"elapsed_seconds",
			"queue_seconds",
			"labels",
			"values",
			"first_observed_at",
			"last_observed_at",
			"last_seen_at",
			"active",
			"terminal",
			"updated_at",
		}),
	}).CreateInBatches(&items, 500).Error
}

func shouldSkipPostTerminalJobArchive(existing models.JobCurrent, isNew bool, item JobMonitoringItem) bool {
	if isNew || !existing.Terminal {
		return false
	}
	return !terminalJobState(item.State)
}

type jobLatestSampleTimeRow struct {
	JobID      string
	Node       string
	ObservedAt time.Time
}

func latestJobHistorySampleTimes(clusterID uint, jobIDs []string) (map[string]time.Time, error) {
	result := map[string]time.Time{}
	if len(jobIDs) == 0 {
		return result, nil
	}
	var rows []jobLatestSampleTimeRow
	err := database.DB.Model(&models.JobHistorySample{}).
		Select("job_id, MAX(observed_at) AS observed_at").
		Where("cluster_id = ? AND job_id IN ?", clusterID, jobIDs).
		Group("job_id").
		Scan(&rows).Error
	if err != nil {
		return result, err
	}
	for _, row := range rows {
		if row.JobID != "" && !row.ObservedAt.IsZero() {
			result[row.JobID] = row.ObservedAt
		}
	}
	return result, nil
}

func latestJobNodeHistorySampleTimes(clusterID uint, jobIDs []string) (map[string]time.Time, error) {
	result := map[string]time.Time{}
	if len(jobIDs) == 0 {
		return result, nil
	}
	var rows []jobLatestSampleTimeRow
	err := database.DB.Model(&models.JobNodeHistorySample{}).
		Select("job_id, node, MAX(observed_at) AS observed_at").
		Where("cluster_id = ? AND job_id IN ?", clusterID, jobIDs).
		Group("job_id, node").
		Scan(&rows).Error
	if err != nil {
		return result, err
	}
	for _, row := range rows {
		if row.JobID != "" && row.Node != "" && !row.ObservedAt.IsZero() {
			result[jobNodeSampleKey(row.JobID, row.Node)] = row.ObservedAt
		}
	}
	return result, nil
}

func shouldArchiveJobHistorySample(latest map[string]time.Time, jobID string, observedAt time.Time, intervalSeconds int) bool {
	if intervalSeconds <= 0 {
		return true
	}
	previous, ok := latest[jobID]
	if !ok || previous.IsZero() {
		return true
	}
	return observedAt.Sub(previous) >= time.Duration(intervalSeconds)*time.Second
}

func shouldArchiveJobNodeHistorySample(latest map[string]time.Time, key string, observedAt time.Time, intervalSeconds int) bool {
	if intervalSeconds <= 0 {
		return true
	}
	previous, ok := latest[key]
	if !ok || previous.IsZero() {
		return true
	}
	return observedAt.Sub(previous) >= time.Duration(intervalSeconds)*time.Second
}

func jobNodeSampleKey(jobID string, node string) string {
	return jobID + "\x00" + node
}

func jobCurrentFromItem(clusterID uint, item JobMonitoringItem, record JobMonitoringRecord, observedAt time.Time, seenAt time.Time) models.JobCurrent {
	state := strings.ToUpper(strings.TrimSpace(item.State))
	if state == "" {
		for _, key := range []string{"state", "job.state"} {
			if value := strings.TrimSpace(fmt.Sprint(record.Labels[key])); value != "" && value != "<nil>" {
				state = strings.ToUpper(value)
				break
			}
		}
	}
	return models.JobCurrent{
		ClusterID:       clusterID,
		JobID:           item.JobID,
		User:            item.User,
		JobName:         item.JobName,
		State:           state,
		Reason:          item.Reason,
		Partition:       item.Partition,
		Health:          item.Health,
		HealthMessage:   item.HealthMessage,
		CPU:             item.CPU,
		AllocatedCPU:    item.AllocatedCPU,
		Memory:          item.Memory,
		AllocatedMemory: item.AllocatedMemory,
		ReadBPS:         item.ReadBPS,
		WriteBPS:        item.WriteBPS,
		Processes:       item.Processes,
		AllocatedGPU:    item.AllocatedGPU,
		GPUMemory:       item.GPUMemory,
		GPUProcesses:    item.GPUProcesses,
		GPUUsagePercent: item.GPUUsagePercent,
		SubmitTime:      item.SubmitTime,
		StartTime:       item.StartTime,
		ElapsedSeconds:  item.ElapsedSeconds,
		QueueSeconds:    item.QueueSeconds,
		Labels:          ensureJSONB(record.Labels),
		Values:          jobCurrentArchiveValues(record.Values),
		FirstObservedAt: observedAt,
		LastObservedAt:  observedAt,
		LastSeenAt:      seenAt,
		Active:          true,
		Terminal:        terminalJobState(state),
	}
}

func jobCurrentArchiveValues(values models.JSONB) models.JSONB {
	source := ensureJSONB(values)
	next := models.JSONB{}
	for _, key := range []string{
		"users",
		"nodes",
		"roles",
		"programs",
		"sources",
		"gpu_indexes",
		"gpu_uuids",
		"gpu_process_names",
		"account",
		"command",
		"workdir",
		"stdout",
		"stderr",
		"allocation_source",
		"allocation_accuracy",
		"allocation_help",
		"record_type",
		"record_type_label",
		"record_note",
		"record_alias",
		"array_display_id",
		"internal_job_id",
		"job.internal_id",
		"job.array_job_id",
		"job.array_task_id",
		"time_limit_seconds",
	} {
		if value, ok := source[key]; ok {
			next[key] = value
		}
	}
	return next
}

func jobEventsForChange(clusterID uint, item JobMonitoringItem, record JobMonitoringRecord, existing models.JobCurrent, isNew bool, observedAt time.Time) []models.JobEvent {
	state := strings.ToUpper(strings.TrimSpace(item.State))
	events := []models.JobEvent{}
	if isNew {
		events = append(events, jobEvent(clusterID, item.JobID, "observed", "", state, item.Reason, item.Health, "作业首次进入平台归档", record, observedAt))
		return events
	}
	if strings.TrimSpace(existing.State) != state {
		events = append(events, jobEvent(clusterID, item.JobID, "state_change", existing.State, state, item.Reason, item.Health, "作业状态变化", record, observedAt))
	}
	if strings.TrimSpace(existing.Reason) != strings.TrimSpace(item.Reason) {
		events = append(events, jobEvent(clusterID, item.JobID, "reason_change", existing.State, state, item.Reason, item.Health, "作业原因变化", record, observedAt))
	}
	if strings.TrimSpace(existing.Health) != strings.TrimSpace(item.Health) {
		event := jobEvent(clusterID, item.JobID, "health_change", existing.State, state, item.Reason, item.Health, "作业健康状态变化", record, observedAt)
		event.FromHealth = strings.TrimSpace(existing.Health)
		event.ToHealth = strings.TrimSpace(item.Health)
		events = append(events, event)
	}
	return events
}

func jobEvent(clusterID uint, jobID string, eventType string, fromState string, toState string, reason string, health string, message string, record JobMonitoringRecord, observedAt time.Time) models.JobEvent {
	return models.JobEvent{
		ClusterID:  clusterID,
		JobID:      jobID,
		EventType:  eventType,
		FromState:  fromState,
		ToState:    toState,
		Reason:     reason,
		Health:     health,
		ToHealth:   health,
		Message:    message,
		Labels:     ensureJSONB(record.Labels),
		Values:     ensureJSONB(record.Values),
		ObservedAt: observedAt,
	}
}

func jobHistoryFromCurrent(current models.JobCurrent) models.JobHistory {
	return models.JobHistory{
		ClusterID:       current.ClusterID,
		JobID:           current.JobID,
		User:            current.User,
		JobName:         current.JobName,
		FinalState:      current.State,
		Reason:          current.Reason,
		Partition:       current.Partition,
		Health:          current.Health,
		SubmitTime:      current.SubmitTime,
		StartTime:       current.StartTime,
		EndObservedAt:   current.LastObservedAt,
		FirstObservedAt: current.FirstObservedAt,
		LastSeenAt:      current.LastSeenAt,
		Labels:          ensureJSONB(current.Labels),
		Values:          ensureJSONB(current.Values),
	}
}

func jobHistorySampleFromCurrent(current models.JobCurrent, observedAt time.Time) models.JobHistorySample {
	return models.JobHistorySample{
		ClusterID:       current.ClusterID,
		JobID:           current.JobID,
		User:            current.User,
		JobName:         current.JobName,
		State:           current.State,
		Reason:          current.Reason,
		Partition:       current.Partition,
		Health:          current.Health,
		HealthMessage:   current.HealthMessage,
		CPU:             current.CPU,
		AllocatedCPU:    current.AllocatedCPU,
		Memory:          current.Memory,
		AllocatedMemory: current.AllocatedMemory,
		ReadBPS:         current.ReadBPS,
		WriteBPS:        current.WriteBPS,
		Processes:       current.Processes,
		AllocatedGPU:    current.AllocatedGPU,
		GPUMemory:       current.GPUMemory,
		GPUProcesses:    current.GPUProcesses,
		GPUUsagePercent: current.GPUUsagePercent,
		ElapsedSeconds:  current.ElapsedSeconds,
		QueueSeconds:    current.QueueSeconds,
		Labels:          ensureJSONB(current.Labels),
		Values:          jobHistorySampleValues(current.Values),
		ObservedAt:      observedAt,
	}
}

func jobHistorySampleValues(values models.JSONB) models.JSONB {
	source := ensureJSONB(values)
	next := models.JSONB{}
	for _, key := range []string{
		"sources",
		"allocation_accuracy",
		"allocation_source",
		"record_type",
		"record_type_label",
	} {
		if value, ok := source[key]; ok {
			next[key] = value
		}
	}
	return next
}

func jobNodeHistorySamplesFromCurrent(current models.JobCurrent, observedAt time.Time) []models.JobNodeHistorySample {
	nodes := jobArchiveNodeNames(current)
	if len(nodes) == 0 {
		return nil
	}
	count := float64(len(nodes))
	samples := make([]models.JobNodeHistorySample, 0, len(nodes))
	for _, node := range nodes {
		sampleValues := models.JSONB{
			"source":              "job_archive_estimated_from_job_total",
			"allocation_accuracy": jsonString(current.Values, "job.allocation_accuracy", "allocation_accuracy"),
		}
		samples = append(samples, models.JobNodeHistorySample{
			ClusterID:       current.ClusterID,
			JobID:           current.JobID,
			Node:            node,
			User:            current.User,
			Partition:       current.Partition,
			State:           current.State,
			AllocatedCPU:    divideFloatPointer(current.AllocatedCPU, count),
			AllocatedMemory: divideFloatPointer(current.AllocatedMemory, count),
			AllocatedGPU:    divideFloatPointer(current.AllocatedGPU, count),
			CPU:             current.CPU / count,
			Memory:          current.Memory / count,
			GPUMemory:       current.GPUMemory / count,
			GPUProcesses:    current.GPUProcesses / count,
			Estimated:       true,
			MatchedAsset:    false,
			Labels:          models.JSONB{"node": node},
			Values:          sampleValues,
			ObservedAt:      observedAt,
		})
	}
	return samples
}

func jobArchiveNodeNames(current models.JobCurrent) []string {
	values := ensureJSONB(current.Values)
	for _, key := range []string{"job.nodes", "nodes"} {
		nodes := uniqueJobNodeStrings(splitNodeNames(valueToString(values[key])))
		if len(nodes) > 0 {
			return nodes
		}
	}
	return nil
}

func divideFloatPointer(value *float64, divisor float64) *float64 {
	if value == nil || divisor <= 0 {
		return nil
	}
	result := *value / divisor
	return &result
}

func jsonString(values models.JSONB, keys ...string) string {
	for _, key := range keys {
		text := strings.TrimSpace(valueToString(values[key]))
		if text != "" {
			return text
		}
	}
	return ""
}

func upsertJobHistory(history models.JobHistory) error {
	return upsertJobHistoryWithDB(database.DB, history)
}

func upsertJobHistoryWithDB(db *gorm.DB, history models.JobHistory) error {
	history = normalizeJobHistoryTimes(history)
	var existing models.JobHistory
	existingQuery := db.Where("cluster_id = ? AND job_id = ?", history.ClusterID, history.JobID).Limit(1).Find(&existing)
	if existingQuery.Error != nil {
		return existingQuery.Error
	}
	if existingQuery.RowsAffected == 0 {
		return db.Create(&history).Error
	}
	history.ID = existing.ID
	history.CreatedAt = existing.CreatedAt
	if existing.FirstObservedAt.Before(history.FirstObservedAt) {
		history.FirstObservedAt = existing.FirstObservedAt
	}
	if jobHistoryEquivalent(existing, history) {
		return nil
	}
	return db.Save(&history).Error
}

func jobHistoryEquivalent(left models.JobHistory, right models.JobHistory) bool {
	return left.ClusterID == right.ClusterID &&
		left.JobID == right.JobID &&
		left.User == right.User &&
		left.JobName == right.JobName &&
		left.FinalState == right.FinalState &&
		left.Reason == right.Reason &&
		left.Partition == right.Partition &&
		left.Health == right.Health &&
		sameOptionalTime(left.SubmitTime, right.SubmitTime) &&
		sameOptionalTime(left.StartTime, right.StartTime) &&
		left.EndObservedAt.Equal(right.EndObservedAt) &&
		left.FirstObservedAt.Equal(right.FirstObservedAt) &&
		left.LastSeenAt.Equal(right.LastSeenAt) &&
		reflect.DeepEqual(left.Labels, right.Labels) &&
		reflect.DeepEqual(left.Values, right.Values)
}

func sameOptionalTime(left *time.Time, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.Equal(*right)
}

func normalizeJobHistoryTimes(history models.JobHistory) models.JobHistory {
	history.Health = normalizeTerminalJobHealth(history.FinalState, history.Health)
	history.Values = syncJobHistoryHealthValues(history.Values, history.Health)
	if history.StartTime != nil && !history.EndObservedAt.IsZero() && history.StartTime.After(history.EndObservedAt) {
		history.StartTime = nil
	}
	if history.SubmitTime != nil && history.StartTime != nil && history.SubmitTime.After(*history.StartTime) {
		history.SubmitTime = nil
	}
	history.FirstObservedAt = earliestArchiveTime(history.FirstObservedAt, history.SubmitTime, history.StartTime, &history.EndObservedAt)
	return history
}

func syncJobHistoryHealthValues(values models.JSONB, health string) models.JSONB {
	next := ensureJSONB(values)
	next["health"] = health
	next["job.health"] = health
	return next
}

func normalizeTerminalJobHealth(finalState string, health string) string {
	state := strings.ToUpper(strings.TrimSpace(finalState))
	current := strings.ToLower(strings.TrimSpace(health))
	switch state {
	case "PENDING", "CONFIGURING", "RUNNING", "COMPLETING", "SUSPENDED":
		return defaultString(current, "normal")
	case "COMPLETED", "ENDED":
		return "normal"
	case "CANCELLED", "CANCELLED+", "CANCELLED_BY_USER":
		return "cancelled"
	case "FAILED", "NODE_FAIL", "BOOT_FAIL", "DEADLINE", "OUT_OF_MEMORY", "PREEMPTED", "REVOKED", "SPECIAL_EXIT", "TIMEOUT":
		return "failed"
	default:
		if current == "" || current == "waiting" {
			return "normal"
		}
		return current
	}
}

func earliestArchiveTime(current time.Time, values ...*time.Time) time.Time {
	earliest := current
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

func archiveMissingJobHistories(clusterID uint, seen []string, policyConfig models.JSONB, now time.Time) (int, error) {
	return archiveMissingJobHistoriesWithDB(database.DB, clusterID, seen, policyConfig, now)
}

func archiveMissingJobHistoriesWithDB(db *gorm.DB, clusterID uint, seen []string, policyConfig models.JSONB, now time.Time) (int, error) {
	if !configBool(policyConfig, "archive_missing_as_history", true) {
		return 0, nil
	}
	graceSeconds := configInt(policyConfig, "missing_history_grace_seconds", 120)
	if graceSeconds < 0 {
		graceSeconds = 0
	}
	cutoff := now.Add(-time.Duration(graceSeconds) * time.Second)
	query := db.
		Where("cluster_id = ? AND terminal = ? AND last_seen_at <= ?", clusterID, false, cutoff).
		Where("(active = ? OR active = ?)", false, true)
	if len(seen) > 0 {
		query = query.Where("job_id NOT IN ?", seen)
	}
	var rows []models.JobCurrent
	if err := query.Find(&rows).Error; err != nil {
		return 0, err
	}
	count := 0
	for _, row := range rows {
		history := jobHistoryFromCurrent(row)
		history.FinalState = missingJobFinalState(row, policyConfig)
		history.Reason = missingJobReason(row)
		if err := upsertJobHistoryWithDB(db, history); err != nil {
			return count, err
		}
		if err := db.Model(&models.JobCurrent{}).
			Where("id = ?", row.ID).
			Updates(map[string]any{
				"active":     false,
				"terminal":   true,
				"state":      history.FinalState,
				"reason":     history.Reason,
				"updated_at": now,
			}).Error; err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func missingJobFinalState(row models.JobCurrent, policyConfig models.JSONB) string {
	if terminalJobState(row.State) {
		return strings.ToUpper(strings.TrimSpace(row.State))
	}
	state := strings.ToUpper(strings.TrimSpace(configString(policyConfig, "missing_final_state", "ENDED")))
	if state == "" {
		return "ENDED"
	}
	return state
}

func missingJobReason(row models.JobCurrent) string {
	reason := strings.TrimSpace(row.Reason)
	if reason == "" || jobReasonLooksLikeNodeList(reason) {
		return "作业已从实时监控数据消失，具体 Slurm 终态未采集到"
	}
	return reason
}

func cleanupJobArchive(policyConfig models.JSONB) (int64, error) {
	if !configBool(policyConfig, "cleanup_expired", true) {
		return 0, nil
	}
	retention := configInt(policyConfig, "retention_seconds", 604800)
	if retention <= 0 {
		retention = 604800
	}
	cutoff := time.Now().Add(-time.Duration(retention) * time.Second)
	sampleRetention := configInt(policyConfig, "sample_retention_seconds", retention)
	if sampleRetention <= 0 {
		sampleRetention = retention
	}
	sampleCutoff := time.Now().Add(-time.Duration(sampleRetention) * time.Second)
	nodeSampleRetention := configInt(policyConfig, "node_sample_retention_seconds", sampleRetention)
	if nodeSampleRetention <= 0 {
		nodeSampleRetention = sampleRetention
	}
	nodeSampleCutoff := time.Now().Add(-time.Duration(nodeSampleRetention) * time.Second)
	var cleaned int64
	for _, item := range []struct {
		name  string
		query *gorm.DB
	}{
		{"job_events", database.DB.Where("observed_at < ?", cutoff).Delete(&models.JobEvent{})},
		{"job_history", database.DB.Where("last_seen_at < ?", cutoff).Delete(&models.JobHistory{})},
		{"job_current", database.DB.Where("active = ? AND last_seen_at < ?", false, cutoff).Delete(&models.JobCurrent{})},
		{"job_history_samples", database.DB.Where("observed_at < ?", sampleCutoff).Delete(&models.JobHistorySample{})},
		{"job_node_history_samples", database.DB.Where("observed_at < ?", nodeSampleCutoff).Delete(&models.JobNodeHistorySample{})},
	} {
		if item.query.Error != nil {
			return cleaned, fmt.Errorf("cleanup %s: %w", item.name, item.query.Error)
		}
		cleaned += item.query.RowsAffected
	}
	return cleaned, nil
}

func terminalJobState(value string) bool {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "BOOT_FAIL", "CANCELLED", "COMPLETED", "DEADLINE", "FAILED", "NODE_FAIL", "OUT_OF_MEMORY", "PREEMPTED", "REVOKED", "SPECIAL_EXIT", "TIMEOUT", "ENDED":
		return true
	default:
		return false
	}
}

func stringSet(values []string) map[string]bool {
	result := map[string]bool{}
	for _, value := range values {
		if value := strings.TrimSpace(value); value != "" {
			result[value] = true
		}
	}
	return result
}
