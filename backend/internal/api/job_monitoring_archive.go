package api

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

type jobArchiveClusterResult struct {
	Jobs               int
	Events             int
	Histories          int
	Samples            int
	NodeSamples        int
	SkippedSamples     int
	SkippedNodeSamples int
}

func archiveJobMonitoringItems(repository *jobmonitoring.Repository, cluster models.Cluster, config jobMetricConfig, items []JobMonitoringItem, policyConfig models.JSONB) (jobArchiveClusterResult, error) {
	result := jobArchiveClusterResult{}
	now := time.Now()
	canonicalItems := make([]JobMonitoringItem, 0, len(items))
	for _, item := range items {
		canonicalItems = append(canonicalItems, canonicalizeJobMonitoringArchiveItem(item))
	}
	// Deduplicate after canonicalization so array task identities remain distinct,
	// while duplicate observations for one canonical job cannot produce duplicate
	// rows in the same PostgreSQL upsert batch.
	items = deduplicateJobMonitoringItems(canonicalItems)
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
		latestSampleTimes, err = repository.LatestHistorySampleTimes(cluster.ID, seen)
		if err != nil {
			return result, err
		}
	}
	if archiveNodeSamples && nodeHistorySampleInterval > 0 && len(seen) > 0 {
		var err error
		latestNodeSampleTimes, err = repository.LatestNodeHistorySampleTimes(cluster.ID, seen)
		if err != nil {
			return result, err
		}
	}

	existingByJobID := map[string]models.JobCurrent{}
	historyByJobID := map[string]models.JobHistory{}
	if len(seen) > 0 {
		existingRows, err := repository.FindCurrents(cluster.ID, seen)
		if err != nil {
			return result, err
		}
		for _, row := range existingRows {
			existingByJobID[row.JobID] = row
		}
		if archiveCurrent {
			historyCandidates := make([]string, 0)
			for _, jobID := range seen {
				current, exists := existingByJobID[jobID]
				if exists && current.Terminal && strings.EqualFold(strings.TrimSpace(current.State), "ENDED") {
					historyCandidates = append(historyCandidates, jobID)
				}
			}
			if len(historyCandidates) > 0 {
				histories, err := repository.FindHistories(cluster.ID, historyCandidates)
				if err != nil {
					return result, err
				}
				historyByJobID = histories
			}
		}
	}

	currents := make([]models.JobCurrent, 0, len(items))
	reopenedHistoryStates := map[string]string{}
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
		existingHistory, historyExists := historyByJobID[item.JobID]
		if shouldSkipPostTerminalJobArchive(existing, isNew, item, archiveCurrent, existingHistory, historyExists) {
			continue
		}
		sourceReappeared := exists && archiveCurrent && shouldReopenMissingTerminalJob(existing, item, existingHistory, historyExists)
		if sourceReappeared {
			reopenedHistoryStates[item.JobID] = item.State
			record.Values = ensureJSONB(record.Values)
			record.Values["archive.source_reappeared"] = true
			current.Values = ensureJSONB(current.Values)
			current.Values["archive.source_reappeared"] = true
		}
		if exists {
			preserveActiveJobDetails(&current, existing)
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
			nextEvents := jobEventsForChange(cluster.ID, item, record, existing, isNew, observedAt, sourceReappeared)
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
				sampleKey := jobmonitoring.NodeSampleKey(sample.JobID, sample.Node)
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

	for index := range histories {
		prepared, err := prepareJobHistory(histories[index])
		if err != nil {
			return result, err
		}
		histories[index] = prepared
	}
	err := repository.SaveArchiveBatch(jobmonitoring.ArchiveBatch{
		ClusterID:      cluster.ID,
		SeenJobIDs:     seen,
		ObservedAt:     now,
		ArchiveCurrent: archiveCurrent,
		Currents:       currents,
		Events:         events,
		Histories:      histories,
		Samples:        samples,
		NodeSamples:    nodeSamples,
	}, func(transaction *jobmonitoring.Repository) error {
		for jobID, state := range reopenedHistoryStates {
			if err := transaction.MarkHistoryReopenedAfterSourceRecovery(cluster.ID, jobID, state, now); err != nil {
				return err
			}
		}
		if archiveHistory {
			missingHistories, err := archiveMissingJobHistoriesWithRepository(transaction, cluster.ID, seen, policyConfig, now)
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

// deduplicateJobMonitoringItems keeps the newest observation for each
// canonical job identity. Prometheus can return duplicate rows for a job, and
// passing both rows to one PostgreSQL upsert batch violates the unique key
// contract. Array task identities are already canonicalized by the caller, so
// sibling tasks remain separate entries.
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

// canonicalizeJobMonitoringArchiveItem is the last identity boundary before a
// live monitoring item is persisted. Query aggregation normally already
// exposes array_display_id, but keeping this boundary here prevents a future
// source/template from writing an internal Slurm job number into the business
// identity and then making history impossible to join back to the displayed
// array task.
func canonicalizeJobMonitoringArchiveItem(item JobMonitoringItem) JobMonitoringItem {
	identity := jobmonitoring.CanonicalJobIdentity(item.JobID, item.Values)
	if identity.DisplayJobID == "" {
		return item
	}
	item.JobID = identity.DisplayJobID
	item.Values = ensureJSONB(item.Values)
	item.Values["job_id"] = identity.DisplayJobID
	item.Values["display_job_id"] = identity.DisplayJobID
	item.Values["internal_job_id"] = identity.InternalJobID
	item.Values["job.internal_id"] = identity.InternalJobID
	if identity.ArrayDisplayID != "" {
		item.Values["array_display_id"] = identity.ArrayDisplayID
		item.Values["job.array_display_id"] = identity.ArrayDisplayID
	}
	if identity.ArrayJobID != "" {
		item.Values["array_job_id"] = identity.ArrayJobID
		item.Values["job.array_job_id"] = identity.ArrayJobID
	}
	if identity.ArrayTaskID != "" {
		item.Values["array_task_id"] = identity.ArrayTaskID
		item.Values["job.array_task_id"] = identity.ArrayTaskID
	}
	return item
}

func shouldSkipPostTerminalJobArchive(existing models.JobCurrent, isNew bool, item JobMonitoringItem, archiveCurrent bool, history models.JobHistory, historyExists bool) bool {
	if isNew || !existing.Terminal {
		return false
	}
	if archiveCurrent && shouldReopenMissingTerminalJob(existing, item, history, historyExists) {
		return false
	}
	return !terminalJobState(item.State)
}

func shouldReopenMissingTerminalJob(existing models.JobCurrent, item JobMonitoringItem, history models.JobHistory, historyExists bool) bool {
	if !existing.Terminal || !jobmonitoring.IsSyntheticMissingTerminal(existing.State, existing.Values) || terminalJobState(item.State) {
		return false
	}
	state := strings.ToUpper(strings.TrimSpace(item.State))
	if item.JobID != existing.JobID || !jobMonitoringIdentityResolved(item) || !jobMonitoringSourceStatesAgree(item, state) {
		return false
	}
	if historyExists && !jobmonitoring.IsSyntheticMissingTerminal(history.FinalState, history.Values) {
		return false
	}
	if existing.SubmitTime == nil || item.SubmitTime == nil || !jobTimestampMatches(*existing.SubmitTime, *item.SubmitTime) {
		return false
	}
	if existing.StartTime != nil || item.StartTime != nil {
		if existing.StartTime == nil || item.StartTime == nil || !jobTimestampMatches(*existing.StartTime, *item.StartTime) {
			return false
		}
	}
	switch state {
	case "PENDING":
		return existing.StartTime == nil && item.StartTime == nil
	case "RUNNING", "COMPLETING":
		processObservedAt, processesObserved := item.ResourceSampleObservedAt["processes"]
		return existing.StartTime != nil && item.StartTime != nil && item.AllocatedCPU != nil && *item.AllocatedCPU > 0 && len(item.Nodes) > 0 && item.Processes > 0 && processesObserved && jobMonitoringEvidenceFresh(*item.ObservedAt, processObservedAt)
	default:
		return false
	}
}

func jobMonitoringIdentityResolved(item JobMonitoringItem) bool {
	value, ok := item.Values["data_quality.identity"]
	return ok && strings.EqualFold(strings.TrimSpace(fmt.Sprint(value)), "resolved")
}

func jobMonitoringSourceStatesAgree(item JobMonitoringItem, expected string) bool {
	if expected == "" || item.ObservedAt == nil || item.ObservedAt.IsZero() {
		return false
	}
	for _, kind := range []string{"cluster_info", "cluster_state"} {
		states := item.SourceStateEvidence[kind]
		if len(states) != 1 || !strings.EqualFold(strings.TrimSpace(states[0].State), expected) || !jobMonitoringEvidenceFresh(*item.ObservedAt, states[0].ObservedAt) {
			return false
		}
	}
	return true
}

func jobMonitoringEvidenceFresh(reference, observedAt time.Time) bool {
	if observedAt.IsZero() {
		return false
	}
	age := reference.Sub(observedAt)
	return age >= -15*time.Second && age <= 3*time.Minute
}

func jobTimestampMatches(left, right time.Time) bool {
	delta := left.Sub(right)
	if delta < 0 {
		delta = -delta
	}
	return delta <= time.Second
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

func jobCurrentFromItem(clusterID uint, item JobMonitoringItem, record JobMonitoringRecord, observedAt time.Time, seenAt time.Time) models.JobCurrent {
	current := models.JobCurrent{
		ClusterID:       clusterID,
		JobID:           item.JobID,
		User:            item.User,
		JobName:         item.JobName,
		State:           strings.ToUpper(strings.TrimSpace(item.State)),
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
		Terminal:        terminalJobState(item.State),
	}
	return normalizeJobCurrentTimes(current)
}

// normalizeJobCurrentTimes keeps Slurm's predicted start timestamp for queued
// jobs out of the actual lifecycle fields. For every state, a start or submit
// timestamp after the observation cannot be an observed lifecycle event.
func normalizeJobCurrentTimes(current models.JobCurrent) models.JobCurrent {
	current.Values = ensureJSONB(current.Values)
	state := strings.ToUpper(strings.TrimSpace(current.State))
	invalidStart := state == "PENDING" || (current.StartTime != nil && !current.LastObservedAt.IsZero() && current.StartTime.After(current.LastObservedAt))
	if invalidStart {
		current.StartTime = nil
		delete(current.Values, "job.start_time")
	}
	if current.SubmitTime != nil && !current.LastObservedAt.IsZero() && current.SubmitTime.After(current.LastObservedAt) {
		current.SubmitTime = nil
		delete(current.Values, "job.submit_time")
	}
	return current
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
		"job.gpu_indexes",
		"job.gpu_uuids",
		"job.gpu_identity",
		"gpu_process_names",
		"account",
		"job.account",
		"command",
		"job.command",
		"workdir",
		"job.workdir",
		"stdout",
		"job.stdout",
		"stderr",
		"job.stderr",
		"allocation_source",
		"allocation_accuracy",
		"memory_limit_set",
		"allocation_help",
		"record_type",
		"record_type_label",
		"record_note",
		"record_alias",
		"array_display_id",
		"internal_job_id",
		"job.internal_id",
		"job.user",
		"job.name",
		"job.partition",
		"job.state",
		"job.reason",
		"job.allocation_source",
		"job.allocation_accuracy",
		"job.memory_limit_set",
		"job.nodes",
		"job.array_job_id",
		"job.array_task_id",
		"job.allocated_cpu_cores",
		"job.allocated_memory_bytes",
		"job.allocated_gpu_count",
		"job.cpu_usage_cores",
		"data_quality",
		"data_quality.identity",
		"data_quality.node_coverage",
		"data_quality.allocation",
		"data_quality.cpu",
		"data_quality.memory",
		"data_quality.processes",
		"data_quality.memory_rss",
		"data_quality.memory_cgroup",
		"job.memory_bytes",
		"job.read_bps",
		"job.write_bps",
		"job.processes",
		"job.gpu_memory_bytes",
		"job.gpu_processes",
		"job.submit_time",
		"job.start_time",
		"job.elapsed_seconds",
		"job.queue_seconds",
		"job.time_limit_seconds",
		"job.time_left_seconds",
		"time_limit_seconds",
	} {
		if value, ok := source[key]; ok {
			if value == nil {
				continue
			}
			if key == "job.reason" && jobArchiveDetailValueEmpty(value) {
				continue
			}
			next[key] = value
		}
	}
	return next
}

func preserveActiveJobDetails(current *models.JobCurrent, existing models.JobCurrent) {
	if current == nil || !existing.Active || existing.Terminal {
		return
	}
	current.Values = ensureJSONB(current.Values)
	existing.Values = ensureJSONB(existing.Values)
	for _, key := range []string{
		"command", "job.command", "workdir", "job.workdir",
		"stdout", "job.stdout", "stderr", "job.stderr",
	} {
		if jobArchiveDetailValueEmpty(current.Values[key]) && !jobArchiveDetailValueEmpty(existing.Values[key]) {
			current.Values[key] = existing.Values[key]
		}
	}
	currentSources := configStringListValue(current.Values["sources"])
	existingSources := configStringListValue(existing.Values["sources"])
	if merged := uniqueNonEmptyStrings(append(currentSources, existingSources...)); len(merged) > 0 {
		current.Values["sources"] = merged
	}
}

func jobArchiveDetailValueEmpty(value any) bool {
	text := strings.TrimSpace(fmt.Sprint(value))
	return text == "" || text == "<nil>" || strings.EqualFold(text, "null")
}

func jobEventsForChange(clusterID uint, item JobMonitoringItem, record JobMonitoringRecord, existing models.JobCurrent, isNew bool, observedAt time.Time, sourceReappeared bool) []models.JobEvent {
	state := strings.ToUpper(strings.TrimSpace(item.State))
	events := []models.JobEvent{}
	if isNew {
		events = append(events, jobEvent(clusterID, item.JobID, "observed", "", state, item.Reason, item.Health, "作业首次进入平台归档", record, observedAt))
		return events
	}
	if strings.TrimSpace(existing.State) != state {
		message := "作业状态变化"
		if sourceReappeared {
			message = "作业实时数据恢复，已按一致身份重新激活"
		}
		events = append(events, jobEvent(clusterID, item.JobID, "state_change", existing.State, state, item.Reason, item.Health, message, record, observedAt))
	}
	if normalizedJobArchiveReason(existing.Reason) != normalizedJobArchiveReason(item.Reason) {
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

func normalizedJobArchiveReason(reason string) string {
	reason = strings.TrimSpace(reason)
	if reason == "<nil>" || strings.EqualFold(reason, "null") {
		return ""
	}
	return reason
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
		"data_quality.identity",
		"data_quality.node_coverage",
		"data_quality.allocation",
	} {
		if value, ok := source[key]; ok {
			next[key] = value
		}
	}
	quality, metricQuality := jobHistoryResourceQuality(source)
	next["data_quality"] = quality
	for key, value := range metricQuality {
		next["data_quality."+key] = value
	}
	return next
}

// jobHistoryResourceQuality records provenance for the three metrics required
// by idle-window evaluation. A typed zero in the source map is an observed
// zero; an absent source key is unknown and must never be turned into a zero
// sample merely because the typed archive column has its Go zero value.
func jobHistoryResourceQuality(values models.JSONB) (string, map[string]string) {
	statuses := map[string]string{}
	quality := "ok"
	for _, key := range []string{"cpu", "memory", "processes"} {
		if explicit, ok := values["data_quality."+key]; ok {
			status := strings.TrimSpace(fmt.Sprint(explicit))
			if status == "" || status == "<nil>" || strings.EqualFold(status, "null") {
				status = "missing"
			}
			statuses[key] = status
			if status != "observed" && status != "observed_zero" {
				quality = "partial"
			}
			continue
		}
		sourceKey := map[string]string{
			"cpu": "job.cpu_usage_cores", "memory": "job.memory_bytes", "processes": "job.processes",
		}[key]
		raw, exists := values[sourceKey]
		if !exists || raw == nil || strings.TrimSpace(fmt.Sprint(raw)) == "" || strings.EqualFold(strings.TrimSpace(fmt.Sprint(raw)), "null") {
			statuses[key] = "missing"
			quality = "partial"
			continue
		}
		parsed, ok := archiveResourceFloat(raw)
		if !ok {
			statuses[key] = "invalid"
			quality = "partial"
			continue
		}
		if parsed == 0 {
			statuses[key] = "observed_zero"
		} else {
			statuses[key] = "observed"
		}
	}
	if quality == "ok" {
		if existing, ok := values["data_quality"].(string); ok && strings.TrimSpace(existing) != "" {
			quality = strings.TrimSpace(existing)
		}
	}
	for _, key := range []string{"identity", "node_coverage", "allocation"} {
		if status := strings.TrimSpace(fmt.Sprint(values["data_quality."+key])); status != "" && status != "<nil>" && !strings.EqualFold(status, "null") {
			if key == "identity" && status != "resolved" && status != "observed" {
				quality = "partial"
			}
			if key == "node_coverage" && status != "complete" && status != "not_applicable" {
				quality = "partial"
			}
			if key == "allocation" && status != "valid" && status != "observed" {
				quality = "partial"
			}
		}
	}
	return quality, statuses
}

func archiveResourceFloat(raw any) (float64, bool) {
	switch value := raw.(type) {
	case float64:
		return value, !math.IsNaN(value) && !math.IsInf(value, 0)
	case float32:
		parsed := float64(value)
		return parsed, !math.IsNaN(parsed) && !math.IsInf(parsed, 0)
	case int:
		return float64(value), true
	case int64:
		return float64(value), true
	case jsonNumberLike:
		parsed, err := value.Float64()
		return parsed, err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		return parsed, err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0)
	default:
		return 0, false
	}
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
	prepared, err := prepareJobHistory(history)
	if err != nil {
		return err
	}
	return jobmonitoring.NewRepository(database.DB).UpsertHistory(prepared)
}

func prepareJobHistory(history models.JobHistory) (models.JobHistory, error) {
	if !terminalJobState(history.FinalState) {
		return models.JobHistory{}, fmt.Errorf("refuse to archive non-terminal job %s with state %q", history.JobID, history.FinalState)
	}
	history = normalizeJobHistoryTimes(history)
	return history, nil
}

func normalizeJobHistoryTimes(history models.JobHistory) models.JobHistory {
	history.Health = normalizeTerminalJobHealth(history.FinalState, history.Health)
	history.Values = syncJobHistoryHealthValues(history.Values, history.Health)
	if history.StartTime != nil && !history.EndObservedAt.IsZero() && history.StartTime.After(history.EndObservedAt) {
		history.StartTime = nil
		delete(history.Values, "job.start_time")
	}
	if history.SubmitTime != nil && history.StartTime != nil && history.SubmitTime.After(*history.StartTime) {
		history.SubmitTime = nil
		delete(history.Values, "job.submit_time")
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
	return archiveMissingJobHistoriesWithRepository(jobmonitoring.NewRepository(database.DB), clusterID, seen, policyConfig, now)
}

func archiveMissingJobHistoriesWithRepository(repository *jobmonitoring.Repository, clusterID uint, seen []string, policyConfig models.JSONB, now time.Time) (int, error) {
	if !configBool(policyConfig, "archive_missing_as_history", true) {
		return 0, nil
	}
	graceSeconds := configInt(policyConfig, "missing_history_grace_seconds", 120)
	if graceSeconds < 0 {
		graceSeconds = 0
	}
	cutoff := now.Add(-time.Duration(graceSeconds) * time.Second)
	rows, err := repository.FindMissingCurrents(clusterID, seen, cutoff)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, row := range rows {
		history := jobHistoryFromCurrent(row)
		history.FinalState = missingJobFinalState(row, policyConfig)
		history.Reason = missingJobReason(row)
		history.Values = ensureJSONB(history.Values)
		history.Values["archive.synthetic_terminal_source"] = "missing_current_snapshot"
		history.Values["archive.synthetic_terminal_previous_state"] = row.State
		history.Values["archive.synthetic_terminal_marked_at"] = now.UTC().Format(time.RFC3339Nano)
		prepared, err := prepareJobHistory(history)
		if err != nil {
			return count, err
		}
		if err := repository.UpsertHistory(prepared); err != nil {
			return count, err
		}
		if err := repository.MarkCurrentTerminal(row, history.FinalState, history.Reason, now); err != nil {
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

func terminalJobState(value string) bool {
	state := strings.ToUpper(strings.TrimSpace(value))
	for _, terminalState := range terminalJobStates() {
		if state == terminalState {
			return true
		}
	}
	return false
}

func terminalJobStates() []string {
	return []string{
		"BOOT_FAIL",
		"CANCELLED",
		"COMPLETED",
		"DEADLINE",
		"FAILED",
		"NODE_FAIL",
		"OUT_OF_MEMORY",
		"PREEMPTED",
		"REVOKED",
		"SPECIAL_EXIT",
		"TIMEOUT",
		"ENDED",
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
