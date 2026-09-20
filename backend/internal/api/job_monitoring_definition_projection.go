package api

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

// enrichJobMonitoringItemsFromDefinitions is the first read-side consumer of
// materialized definitions. It exposes stable fields in Values and only fills
// typed legacy fields when the archive did not already provide them, so the
// development rollout remains non-disruptive while comparisons are observable.
func enrichJobMonitoringItemsFromDefinitions(clusterCode string, currents []models.JobCurrent, items []JobMonitoringItem) error {
	if len(items) == 0 {
		return nil
	}
	projection, err := loadJobMonitoringDefinitionProjection()
	if err != nil {
		return err
	}
	currentByJobID := map[string]models.JobCurrent{}
	for _, current := range currents {
		currentByJobID[current.JobID] = current
	}
	for index := range items {
		item := &items[index]
		candidateIDs := jobMonitoringDefinitionCandidateIDs(*item, currentByJobID[item.JobID])
		mergeJobMonitoringCandidateProjections(item, clusterCode, candidateIDs, projection)
		syncJobGPUIdentityValues(item)
	}
	return nil
}

func loadJobMonitoringDefinitionProjection() (map[string]models.JSONB, error) {
	var stored []models.MonitorDefinitionCurrent
	if err := database.DB.Table("monitor_definition_currents AS results").
		Select("results.*").
		Joins("JOIN monitor_definitions AS definitions ON definitions.id = results.monitor_definition_id").
		Joins("JOIN monitor_definition_active_consumer_bindings AS bindings ON bindings.monitor_definition_id = definitions.id").
		Where("bindings.consumer_key = ? AND bindings.enabled = ? AND definitions.published_version_id IS NOT NULL AND definitions.enabled = ? AND results.expires_at > ?", "job_monitoring.current", true, true, time.Now()).
		Find(&stored).Error; err != nil {
		return nil, err
	}
	projection := map[string]models.JSONB{}
	nodesByJob := map[string]map[string]struct{}{}
	for _, row := range stored {
		storedCluster := strings.TrimSpace(valueToString(row.Fields["cluster.code"]))
		storedJobIDs := monitorDefinitionProjectionJobIDs(row.Fields)
		if storedCluster == "" || len(storedJobIDs) == 0 {
			continue
		}
		for _, storedJobID := range storedJobIDs {
			key := monitorDefinitionIdentityKey(storedCluster, storedJobID)
			if projection[key] == nil {
				projection[key] = models.JSONB{}
			}
			for field, value := range row.Fields {
				if field == "job.node" {
					node := strings.TrimSpace(valueToString(value))
					if node != "" {
						if nodesByJob[key] == nil {
							nodesByJob[key] = map[string]struct{}{}
						}
						nodesByJob[key][node] = struct{}{}
					}
					continue
				}
				if monitorDefinitionCollectionField(field) {
					projection[key][field] = mergeMonitorDefinitionStringLists(projection[key][field], value)
					continue
				}
				projection[key][field] = value
			}
		}
	}
	for key, nodeSet := range nodesByJob {
		nodes := make([]string, 0, len(nodeSet))
		for node := range nodeSet {
			nodes = append(nodes, node)
		}
		sort.Strings(nodes)
		projection[key]["job.nodes"] = nodes
	}
	return projection, nil
}

func monitorDefinitionProjectionJobIDs(fields models.JSONB) []string {
	result := make([]string, 0, 2)
	seen := map[string]struct{}{}
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		if _, exists := seen[value]; exists {
			return
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	add(valueToString(fields["job.id"]))
	arrayJobID := strings.TrimSpace(valueToString(fields["job.array_job_id"]))
	arrayTaskID := strings.TrimSpace(valueToString(fields["job.array_task_id"]))
	if arrayJobID != "" && arrayTaskID != "" {
		add(arrayJobID + "_" + arrayTaskID)
	}
	return result
}

func enrichJobMonitoringGroupsFromDefinitions(clusterCode string, groups map[string]*jobAggregation) error {
	if len(groups) == 0 {
		return nil
	}
	projection, err := loadJobMonitoringDefinitionProjection()
	if err != nil {
		return err
	}
	for _, group := range groups {
		mergeJobMonitoringGroupCandidateProjections(group, clusterCode, jobMonitoringGroupDefinitionCandidateIDs(group), projection)
	}
	return nil
}

func jobMonitoringGroupDefinitionCandidateIDs(group *jobAggregation) []string {
	if group == nil {
		return nil
	}
	item := group.item
	item.Values = mergeJobMonitoringValues(item.Values, group.variableValues)
	return jobMonitoringDefinitionCandidateIDs(item, models.JobCurrent{})
}

func mergeJobMonitoringGroupCandidateProjections(group *jobAggregation, clusterCode string, candidateIDs []string, projection map[string]models.JSONB) {
	if group == nil {
		return
	}
	if group.variableValues == nil {
		group.variableValues = models.JSONB{}
	}
	if group.nodes == nil {
		group.nodes = map[string]struct{}{}
	}
	for _, candidateID := range candidateIDs {
		fields := projection[monitorDefinitionIdentityKey(clusterCode, candidateID)]
		if len(fields) == 0 {
			continue
		}
		missingFields := models.JSONB{}
		for field, value := range fields {
			if value == nil || field == "job.node" {
				continue
			}
			if field == "job.nodes" || field == "nodes" {
				for _, node := range splitNodeNamesFromAny(value) {
					group.nodes[node] = struct{}{}
				}
				continue
			}
			if monitorDefinitionCollectionField(field) {
				mergeJobMonitoringGroupDefinitionCollection(group, field, value)
				continue
			}
			if _, exists := group.variableValues[field]; exists {
				continue
			}
			group.variableValues[field] = value
			missingFields[field] = value
		}
		fillJobMonitoringTypedDefinitionFields(&group.item, missingFields)
	}
}

func mergeJobMonitoringCandidateProjections(item *JobMonitoringItem, clusterCode string, candidateIDs []string, projection map[string]models.JSONB) {
	if item == nil {
		return
	}
	for _, candidateID := range candidateIDs {
		fields := projection[monitorDefinitionIdentityKey(clusterCode, candidateID)]
		if len(fields) == 0 {
			continue
		}
		if item.Values == nil {
			item.Values = models.JSONB{}
		}
		mergeJobMonitoringDefinitionFields(item, fields)
	}
	if item.Values == nil {
		item.Values = models.JSONB{}
	}
	item.Values["job.id"] = item.JobID
	item.Values["job_id"] = item.JobID
}

func jobMonitoringDefinitionCandidateIDs(item JobMonitoringItem, current models.JobCurrent) []string {
	result := make([]string, 0, 4)
	seen := map[string]struct{}{}
	add := func(value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		if _, exists := seen[value]; exists {
			return
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	add(item.JobID)
	if value, exists := item.Values["job.internal_id"]; exists && value != nil {
		add(valueToString(value))
	}
	if value, exists := item.Values["internal_job_id"]; exists && value != nil {
		add(valueToString(value))
	}
	if current.JobID != "" {
		add(jobArrayCurrentValue(current, "job.internal_id", "internal_job_id"))
	}
	return result
}

func mergeJobMonitoringDefinitionFields(item *JobMonitoringItem, fields models.JSONB) {
	if item.Values == nil {
		item.Values = models.JSONB{}
	}
	missingFields := models.JSONB{}
	for field, value := range fields {
		if value == nil || field == "job.id" || field == "job_id" || field == "job.nodes" || field == "nodes" || field == "job.node" {
			continue
		}
		if monitorDefinitionCollectionField(field) {
			item.Values[field] = mergeMonitorDefinitionStringLists(item.Values[field], value)
			mergeJobMonitoringItemDefinitionCollection(item, field, value)
			continue
		}
		if _, exists := item.Values[field]; exists {
			continue
		}
		item.Values[field] = value
		missingFields[field] = value
	}
	if len(item.Nodes) == 0 {
		item.Nodes = splitNodeNamesFromAny(fields["job.nodes"])
	}
	syncJobItemNodeValues(item)
	fillJobMonitoringTypedDefinitionFields(item, missingFields)
}

func monitorDefinitionCollectionField(field string) bool {
	switch strings.TrimSpace(field) {
	case "job.users", "job.roles", "job.programs", "job.sources", "job.gpu_process_names", "job.gpu_identity", "job.gpu_indexes", "job.gpu_uuids":
		return true
	default:
		return false
	}
}

func mergeJobMonitoringGroupDefinitionCollection(group *jobAggregation, field string, value any) {
	if group == nil {
		return
	}
	target := strings.TrimPrefix(strings.TrimSpace(field), "job.")
	for _, item := range mergeMonitorDefinitionStringLists(value) {
		collectJobSet(group, target, item)
		collectJobVariableSet(group, field, item)
	}
}

func mergeJobMonitoringItemDefinitionCollection(item *JobMonitoringItem, field string, value any) {
	if item == nil {
		return
	}
	switch strings.TrimSpace(field) {
	case "job.users":
		item.Users = mergeMonitorDefinitionStringLists(item.Users, value)
	case "job.roles":
		item.Roles = mergeMonitorDefinitionStringLists(item.Roles, value)
	case "job.programs":
		item.Programs = mergeMonitorDefinitionStringLists(item.Programs, value)
	case "job.sources":
		item.Sources = mergeMonitorDefinitionStringLists(item.Sources, value)
	case "job.gpu_process_names":
		item.GPUProcessNames = mergeMonitorDefinitionStringLists(item.GPUProcessNames, value)
	case "job.gpu_identity":
		item.GPUUUIDs = mergeMonitorDefinitionStringLists(item.GPUUUIDs, value)
	case "job.gpu_indexes":
		item.GPUIndexes = mergeMonitorDefinitionStringLists(item.GPUIndexes, value)
	case "job.gpu_uuids":
		item.GPUUUIDs = mergeMonitorDefinitionStringLists(item.GPUUUIDs, value)
	}
}

func fillJobMonitoringTypedDefinitionFields(item *JobMonitoringItem, fields models.JSONB) {
	if strings.TrimSpace(item.User) == "" {
		item.User = monitorDefinitionText(fields, "job.user")
	}
	if strings.TrimSpace(item.JobName) == "" {
		item.JobName = monitorDefinitionText(fields, "job.name")
	}
	if strings.TrimSpace(item.Partition) == "" {
		item.Partition = monitorDefinitionText(fields, "job.partition")
	}
	if strings.TrimSpace(item.State) == "" {
		item.State = strings.ToLower(monitorDefinitionText(fields, "job.state"))
	}
	if strings.TrimSpace(item.Reason) == "" {
		item.Reason = monitorDefinitionText(fields, "job.reason")
	}
	if strings.TrimSpace(item.AllocationSource) == "" {
		item.AllocationSource = monitorDefinitionText(fields, "job.allocation_source")
	}
	if strings.TrimSpace(item.AllocationAccuracy) == "" {
		item.AllocationAccuracy = monitorDefinitionText(fields, "job.allocation_accuracy")
	}
	if !item.MemoryLimitSet {
		item.MemoryLimitSet = monitorDefinitionBool(fields["job.memory_limit_set"])
	}
	if item.AllocatedCPU == nil {
		item.AllocatedCPU = monitorDefinitionFloat(fields["job.allocated_cpu_cores"])
	}
	if item.AllocatedMemory == nil {
		item.AllocatedMemory = monitorDefinitionFloat(fields["job.allocated_memory_bytes"])
	}
	if item.AllocatedGPU == nil {
		item.AllocatedGPU = monitorDefinitionFloat(fields["job.allocated_gpu_count"])
	}
	fillMonitorDefinitionRuntimeNumber(&item.CPU, fields["job.cpu_usage_cores"])
	fillMonitorDefinitionRuntimeNumber(&item.Memory, fields["job.memory_bytes"])
	fillMonitorDefinitionRuntimeNumber(&item.ReadBPS, fields["job.read_bps"])
	fillMonitorDefinitionRuntimeNumber(&item.WriteBPS, fields["job.write_bps"])
	fillMonitorDefinitionRuntimeNumber(&item.Processes, fields["job.processes"])
	fillMonitorDefinitionRuntimeNumber(&item.GPUMemory, fields["job.gpu_memory_bytes"])
	fillMonitorDefinitionRuntimeNumber(&item.GPUProcesses, fields["job.gpu_processes"])
	if item.SubmitTime == nil {
		item.SubmitTime = monitorDefinitionUnixTime(fields["job.submit_time"])
	}
	if item.StartTime == nil {
		item.StartTime = monitorDefinitionUnixTime(fields["job.start_time"])
	}
	if item.ElapsedSeconds == nil {
		item.ElapsedSeconds = monitorDefinitionFloat(fields["job.elapsed_seconds"])
	}
	if item.QueueSeconds == nil {
		item.QueueSeconds = monitorDefinitionFloat(fields["job.queue_seconds"])
	}
	if item.TimeLimitSeconds == nil {
		item.TimeLimitSeconds = monitorDefinitionFloat(fields["job.time_limit_seconds"])
	}
	if item.TimeLeftSeconds == nil {
		item.TimeLeftSeconds = monitorDefinitionFloat(fields["job.time_left_seconds"])
	}
}

func fillMonitorDefinitionRuntimeNumber(target *float64, value any) {
	if target == nil || *target != 0 {
		return
	}
	if number := monitorDefinitionFloat(value); number != nil {
		*target = *number
	}
}

func monitorDefinitionText(fields models.JSONB, key string) string {
	value, exists := fields[key]
	if !exists || value == nil {
		return ""
	}
	text := strings.TrimSpace(valueToString(value))
	if text == "<nil>" || strings.EqualFold(text, "null") {
		return ""
	}
	return text
}

func monitorDefinitionBool(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(typed))
		return err == nil && parsed
	default:
		return false
	}
}

func monitorDefinitionFloat(value any) *float64 {
	number, err := strconv.ParseFloat(strings.TrimSpace(valueToString(value)), 64)
	if err != nil {
		return nil
	}
	return &number
}

func monitorDefinitionUnixTime(value any) *time.Time {
	seconds, err := strconv.ParseFloat(strings.TrimSpace(valueToString(value)), 64)
	if err != nil || seconds <= 0 {
		return nil
	}
	whole, fraction := math.Modf(seconds)
	parsed := time.Unix(int64(whole), int64(fraction*float64(time.Second)))
	return &parsed
}
