package api

import (
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

func mergeJobArrayAliasGroups(groups map[string]*jobAggregation) {
	if len(groups) == 0 {
		return
	}
	for jobID, group := range groups {
		if group == nil || !numericJobIDPattern.MatchString(jobID) {
			continue
		}
		aliasID, ok := jobArrayDisplayIDFromValues(group.variableValues)
		if !ok {
			continue
		}
		if aliasID == "" || aliasID == jobID {
			continue
		}
		target := groups[aliasID]
		if target == nil {
			group.item.JobID = aliasID
			group.variableValues = mergeJobAliasVariableValues(group.variableValues, nil, jobID, aliasID)
			groups[aliasID] = group
			delete(groups, jobID)
			continue
		}
		mergeJobAggregationGroup(target, group, jobID, aliasID)
		delete(groups, jobID)
	}
}

func mergeJobAggregationGroup(target *jobAggregation, source *jobAggregation, internalID string, aliasID string) {
	if target == nil || source == nil {
		return
	}
	target.touched = target.touched || source.touched
	target.item = mergeJobMonitoringItems(target.item, source.item)
	target.item.JobID = aliasID
	mergeStringSets(target.users, source.users)
	mergeStringSets(target.nodes, source.nodes)
	mergeStringSets(target.roles, source.roles)
	mergeStringSets(target.programs, source.programs)
	mergeStringSets(target.sources, source.sources)
	mergeStringSets(target.gpuIdx, source.gpuIdx)
	mergeStringSets(target.gpus, source.gpus)
	mergeStringSets(target.gpuProcs, source.gpuProcs)
	mergeFloatMap(target.gpuUtil, source.gpuUtil)
	mergeNestedStringSets(target.sets, source.sets)
	mergeNestedStringSets(target.variableSets, source.variableSets)
	target.variableValues = mergeJobAliasVariableValues(target.variableValues, source.variableValues, internalID, aliasID)
	if target.identityInternalIDs == nil {
		target.identityInternalIDs = map[string]struct{}{}
	}
	for internal := range source.identityInternalIDs {
		target.identityInternalIDs[internal] = struct{}{}
	}
	if target.sourceStateEvidence == nil {
		target.sourceStateEvidence = map[string]map[string]time.Time{}
	}
	for kind, states := range source.sourceStateEvidence {
		if target.sourceStateEvidence[kind] == nil {
			target.sourceStateEvidence[kind] = map[string]time.Time{}
		}
		for state, observedAt := range states {
			if existingAt, exists := target.sourceStateEvidence[kind][state]; !exists || observedAt.After(existingAt) {
				target.sourceStateEvidence[kind][state] = observedAt
			}
		}
	}
	if target.resourceSampleTimes == nil {
		target.resourceSampleTimes = map[string]time.Time{}
	}
	for metric, observedAt := range source.resourceSampleTimes {
		if existingAt, exists := target.resourceSampleTimes[metric]; !exists || observedAt.After(existingAt) {
			target.resourceSampleTimes[metric] = observedAt
		}
	}
	if source.identityQuality != "" && target.identityQuality == "" {
		target.identityQuality = source.identityQuality
	}
	if target.arrayDisplayID == "" {
		target.arrayDisplayID = source.arrayDisplayID
	} else if source.arrayDisplayID != "" && target.arrayDisplayID != source.arrayDisplayID {
		target.identityQuality = "identity_mismatch"
	}
	if target.metricStatus == nil {
		target.metricStatus = map[string]string{}
	}
	for key, value := range source.metricStatus {
		if _, exists := target.metricStatus[key]; !exists || target.metricStatus[key] == "missing" || (target.metricStatus[key] == "observed_zero" && value == "observed") {
			target.metricStatus[key] = value
		}
	}
	preferObservedResourceValues(&target.item, &source.item, source.metricStatus)
}

func preferObservedResourceValues(target, source *JobMonitoringItem, sourceStatus map[string]string) {
	if target == nil || source == nil {
		return
	}
	prefer := func(key string, targetValue, sourceValue func() float64, set func(float64)) {
		if sourceStatus[key] != "observed" || targetValue() != 0 {
			return
		}
		set(sourceValue())
	}
	prefer("cpu", func() float64 { return target.CPU }, func() float64 { return source.CPU }, func(value float64) { target.CPU = value })
	prefer("memory", func() float64 { return target.Memory }, func() float64 { return source.Memory }, func(value float64) { target.Memory = value })
	prefer("processes", func() float64 { return target.Processes }, func() float64 { return source.Processes }, func(value float64) { target.Processes = value })
}

func mergeJobMonitoringItems(target JobMonitoringItem, source JobMonitoringItem) JobMonitoringItem {
	if target.User == "" {
		target.User = source.User
	}
	if len(target.Users) == 0 {
		target.Users = source.Users
	}
	if target.JobName == "" {
		target.JobName = source.JobName
	}
	if target.State == "" {
		target.State = source.State
	}
	if target.Reason == "" {
		target.Reason = source.Reason
	}
	if target.Partition == "" {
		target.Partition = source.Partition
	}
	if len(target.Programs) == 0 {
		target.Programs = source.Programs
	}
	if len(target.Sources) == 0 {
		target.Sources = source.Sources
	}
	if len(target.Nodes) == 0 {
		target.Nodes = source.Nodes
	}
	if len(target.Roles) == 0 {
		target.Roles = source.Roles
	}
	if target.CPU == 0 {
		target.CPU = source.CPU
	}
	if target.AllocatedCPU == nil {
		target.AllocatedCPU = source.AllocatedCPU
	}
	if target.CPUUsagePercent == nil {
		target.CPUUsagePercent = source.CPUUsagePercent
	}
	if target.AllocationSource == "" {
		target.AllocationSource = source.AllocationSource
	}
	if target.AllocationAccuracy == "" {
		target.AllocationAccuracy = source.AllocationAccuracy
	}
	if target.AllocationHelp == "" {
		target.AllocationHelp = source.AllocationHelp
	}
	if target.Memory == 0 {
		target.Memory = source.Memory
	}
	if target.AllocatedMemory == nil {
		target.AllocatedMemory = source.AllocatedMemory
	}
	if !target.MemoryLimitSet {
		target.MemoryLimitSet = source.MemoryLimitSet
	}
	if target.ReadBPS == 0 {
		target.ReadBPS = source.ReadBPS
	}
	if target.WriteBPS == 0 {
		target.WriteBPS = source.WriteBPS
	}
	if target.Processes == 0 {
		target.Processes = source.Processes
	}
	if target.AllocatedGPU == nil {
		target.AllocatedGPU = source.AllocatedGPU
	}
	if target.GPUMemory == 0 {
		target.GPUMemory = source.GPUMemory
	}
	if target.GPUProcesses == 0 {
		target.GPUProcesses = source.GPUProcesses
	}
	if target.GPUUsagePercent == nil {
		target.GPUUsagePercent = source.GPUUsagePercent
	}
	if len(target.GPUIndexes) == 0 {
		target.GPUIndexes = source.GPUIndexes
	}
	if len(target.GPUUUIDs) == 0 {
		target.GPUUUIDs = source.GPUUUIDs
	}
	if len(target.GPUProcessNames) == 0 {
		target.GPUProcessNames = source.GPUProcessNames
	}
	if target.SubmitTime == nil {
		target.SubmitTime = source.SubmitTime
	}
	if target.StartTime == nil {
		target.StartTime = source.StartTime
	}
	if target.ElapsedSeconds == nil {
		target.ElapsedSeconds = source.ElapsedSeconds
	}
	if target.QueueSeconds == nil {
		target.QueueSeconds = source.QueueSeconds
	}
	if target.TimeLimitSeconds == nil {
		target.TimeLimitSeconds = source.TimeLimitSeconds
	}
	if target.TimeLeftSeconds == nil {
		target.TimeLeftSeconds = source.TimeLeftSeconds
	}
	if target.Health == "" {
		target.Health = source.Health
	}
	if target.HealthMessage == "" {
		target.HealthMessage = source.HealthMessage
	}
	if target.ObservedAt == nil || (source.ObservedAt != nil && source.ObservedAt.After(*target.ObservedAt)) {
		target.ObservedAt = source.ObservedAt
	}
	if len(target.Values) == 0 {
		target.Values = source.Values
	}
	return target
}

func mergeJobAliasVariableValues(target models.JSONB, source models.JSONB, internalID string, aliasID string) models.JSONB {
	target = mergeJobMonitoringValues(target, source)
	if target == nil {
		target = models.JSONB{}
	}
	target["job.id"] = aliasID
	target["job_id"] = aliasID
	target["job.internal_id"] = internalID
	target["internal_job_id"] = internalID
	target["job.array_display_id"] = aliasID
	target["array_display_id"] = aliasID
	target["job.record_alias"] = aliasID
	target["record_alias"] = aliasID
	target["job.record_type"] = "array_task_alias"
	target["record_type"] = "array_task_alias"
	target["job.record_type_label"] = "数组子任务"
	target["record_type_label"] = "数组子任务"
	note := fmt.Sprintf("Slurm 内部 JobId 为 %s，数组显示 ID 为 %s；已按数组显示 ID 合并展示", internalID, aliasID)
	target["job.record_note"] = note
	target["record_note"] = note
	return target
}

func mergeStringSets(target map[string]struct{}, source map[string]struct{}) {
	for value := range source {
		value = strings.TrimSpace(value)
		if value != "" {
			target[value] = struct{}{}
		}
	}
}

func mergeFloatMap(target map[string]float64, source map[string]float64) {
	for key, value := range source {
		target[key] = value
	}
}

func mergeNestedStringSets(target map[string]map[string]struct{}, source map[string]map[string]struct{}) {
	for key, values := range source {
		if strings.TrimSpace(key) == "" {
			continue
		}
		if target[key] == nil {
			target[key] = map[string]struct{}{}
		}
		mergeStringSets(target[key], values)
	}
}
