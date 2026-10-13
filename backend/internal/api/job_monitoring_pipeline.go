package api

import (
	"context"
	"strings"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

func executeJobMonitoringQueryPlan(ctx context.Context, prometheus jobmonitoring.PrometheusClient, dataSource models.DataSource, clusterCode, user, node string, config jobMetricConfig) (map[string]*jobAggregation, *time.Time, error) {
	groups := map[string]*jobAggregation{}
	deviceSnapshots := queryDeviceSnapshots(ctx, prometheus, dataSource, clusterCode, node, config)
	var latest *time.Time
	for _, item := range buildJobMonitoringQueryPlan(config, clusterCode, user, node) {
		result, err := prometheus.Query(ctx, dataSource, item.Query)
		if err != nil {
			return nil, latest, err
		}
		for _, sample := range result.Data.Result {
			applyJobMetricSample(groups, config, item.Kind, sample, deviceSnapshots, item.Rule)
			if observedAt := prometheusSampleTimestamp(sample); observedAt != nil && (latest == nil || observedAt.After(*latest)) {
				latest = observedAt
			}
		}
	}
	return groups, latest, nil
}

func normalizeJobMonitoringGroups(groups map[string]*jobAggregation, nodeRoles map[string]string, config jobMetricConfig, jobIDFilter string) []JobMonitoringItem {
	hasSchedulerJobInfo := jobMonitoringGroupsHaveSchedulerState(groups)
	items := make([]JobMonitoringItem, 0, len(groups))
	for _, group := range groups {
		if !jobMonitoringGroupEligible(group, hasSchedulerJobInfo) {
			continue
		}
		item := normalizeJobMonitoringGroup(group, nodeRoles, config)
		if jobMonitoringResidualNodeProgramItem(item) || !jobArchiveTextFilterMatches(item.JobID, jobIDFilter) {
			continue
		}
		items = append(items, item)
	}
	return items
}

func jobMonitoringGroupsHaveSchedulerState(groups map[string]*jobAggregation) bool {
	for _, group := range groups {
		if group != nil && strings.TrimSpace(group.item.State) != "" {
			return true
		}
	}
	return false
}

func jobMonitoringGroupEligible(group *jobAggregation, hasSchedulerJobInfo bool) bool {
	if group == nil || strings.TrimSpace(group.item.JobID) == "" || !group.touched {
		return false
	}
	if hasSchedulerJobInfo && strings.TrimSpace(group.item.State) == "" {
		return false
	}
	return group.item.Processes > 0 || len(group.nodes) > 0 || strings.TrimSpace(group.item.State) != ""
}

func normalizeJobMonitoringGroup(group *jobAggregation, nodeRoles map[string]string, config jobMetricConfig) JobMonitoringItem {
	normalizeJobMonitoringNodeSet(group, config.View.NodeRelation)
	finalizeJobMonitoringResourceQuality(group, config)
	populateJobMonitoringGroupCollections(group, nodeRoles)
	setJobAggregationFinalVariableValues(group, config)
	clearJobAggregationRuntimeUsageIfNotRunning(group)
	normalizeJobItemNodes(&group.item, config.View.NodeRelation)
	clearJobAggregationReasonIfItIsNodeList(group, config)
	if group.item.User == "" && len(group.item.Users) > 0 {
		group.item.User = group.item.Users[0]
	}

	group.item.Values = mergeJobMonitoringValues(group.item.Values, group.variableValues)
	normalizeJobItemNodes(&group.item, config.View.NodeRelation)
	clearJobReasonIfItIsNodeList(&group.item, config)
	clearJobAggregationRuntimeUsageIfNotRunning(group)

	applyJobDerivedFields(&group.item, config)
	group.item.Values = mergeJobMonitoringValues(jobMonitoringItemValues(group.item, config), group.variableValues)
	group.item.SourceStateEvidence = jobMonitoringSourceStateEvidence(group)
	group.item.ResourceSampleObservedAt = copyJobMonitoringSampleTimes(group.resourceSampleTimes)
	syncJobGPUIdentityValues(&group.item)
	normalizeJobItemNodes(&group.item, config.View.NodeRelation)
	clearJobReasonIfItIsNodeList(&group.item, config)
	return group.item
}

// finalizeJobMonitoringResourceQuality converts per-query observations into
// the three resource quality fields consumed by archive and Job Health.  A
// query that returned no series remains missing; it is never represented by
// the typed zero value on JobMonitoringItem.
func finalizeJobMonitoringResourceQuality(group *jobAggregation, config jobMetricConfig) {
	if group == nil {
		return
	}
	if group.metricStatus == nil {
		group.metricStatus = map[string]string{}
	}
	if group.variableValues == nil {
		group.variableValues = models.JSONB{}
	}
	statusFor := func(key string) string {
		if value := strings.TrimSpace(group.metricStatus[key]); value != "" {
			return value
		}
		return "missing"
	}
	// Cgroup is authoritative when it produced a series. RSS is only the
	// configured fallback when cgroup did not produce one.
	memoryStatus := statusFor("memory_cgroup")
	if memoryStatus == "missing" {
		memoryStatus = statusFor("memory_rss")
	}
	statuses := map[string]string{
		"cpu":       statusFor("cpu"),
		"memory":    memoryStatus,
		"processes": statusFor("processes"),
	}
	quality := "ok"
	for key, status := range statuses {
		group.variableValues["data_quality."+key] = status
		if status != "observed" && status != "observed_zero" {
			quality = "partial"
		}
	}
	identityQuality := strings.TrimSpace(group.identityQuality)
	if identityQuality == "" {
		identityQuality = "resolved"
	}
	group.variableValues["data_quality.identity"] = identityQuality
	if identityQuality != "resolved" {
		quality = "partial"
	}
	allocationQuality := "not_applicable"
	if jobStateHasRuntimeUsage(group.item.State) {
		allocationQuality = "valid"
		if group.item.AllocatedCPU == nil || *group.item.AllocatedCPU <= 0 || !isFiniteFloat(*group.item.AllocatedCPU) {
			allocationQuality = "unknown"
			quality = "partial"
		}
	}
	group.variableValues["data_quality.allocation"] = allocationQuality
	if nodeCoverage := strings.TrimSpace(valueToString(group.variableValues["data_quality.node_coverage"])); nodeCoverage != "" && nodeCoverage != "<nil>" && !strings.EqualFold(nodeCoverage, "null") && nodeCoverage != "complete" && nodeCoverage != "not_applicable" {
		quality = "partial"
	}
	group.variableValues["data_quality"] = quality
	// Retain query-level provenance for diagnosis without making it part of
	// the public business identity.
	for _, key := range []string{"memory_rss", "memory_cgroup"} {
		if status := strings.TrimSpace(group.metricStatus[key]); status != "" {
			group.variableValues["data_quality."+key] = status
		}
	}
	_ = config
}

// normalizeJobMonitoringNodeSet makes the scheduler allocation node list the
// canonical set.  Prometheus process/GPU queries may only return nodes that
// currently expose a local sample; those observed nodes are useful evidence,
// but they must not replace the allocation set or make an incomplete
// aggregation look like a complete zero-valued observation.
func normalizeJobMonitoringNodeSet(group *jobAggregation, relation JobMonitoringNodeRelationConfig) {
	if group == nil {
		return
	}
	observed := uniqueJobNodeStringsByRelation(sortedSet(group.nodes), relation)
	expected := uniqueJobNodeStringsByRelation(expandSlurmNodeList(group.item.Reason), relation)
	if len(expected) == 0 {
		// A scheduler exporter may already have materialized the allocation set
		// as job.nodes. Use it only when there is no explicit Slurm node-list
		// reason; explicit scheduler data always wins.
		expected = uniqueJobNodeStringsByRelation(splitNodeNamesFromAny(group.variableValues["job.nodes"]), relation)
	}
	if len(expected) == 0 {
		return
	}
	coverage := "complete"
	if len(observed) == 0 || !sameJobNodeSet(expected, observed, relation) {
		coverage = "partial"
	}
	if group.variableValues == nil {
		group.variableValues = models.JSONB{}
	}
	group.variableValues["data_quality.node_coverage"] = coverage
	group.nodes = make(map[string]struct{}, len(expected))
	for _, node := range expected {
		group.nodes[node] = struct{}{}
	}
	group.variableValues["job.nodes"] = expected
}

func sameJobNodeSet(left, right []string, relation JobMonitoringNodeRelationConfig) bool {
	normalized := func(values []string) map[string]struct{} {
		set := map[string]struct{}{}
		for _, value := range values {
			for _, candidate := range normalizeJobNodeCandidates(value, relation.Normalizers) {
				if candidate != "" {
					set[strings.ToLower(candidate)] = struct{}{}
				}
			}
		}
		return set
	}
	leftSet := normalized(left)
	rightSet := normalized(right)
	if len(leftSet) != len(rightSet) {
		return false
	}
	for value := range leftSet {
		if _, ok := rightSet[value]; !ok {
			return false
		}
	}
	return true
}

func syncJobGPUIdentityValues(item *JobMonitoringItem) {
	if item == nil {
		return
	}
	item.Values = ensureJSONB(item.Values)
	indexes := mergeMonitorDefinitionStringLists(item.Values["job.gpu_indexes"])
	if len(indexes) == 0 {
		indexes = mergeMonitorDefinitionStringLists(item.GPUIndexes, item.Values["gpu_indexes"])
	}
	uuids := mergeMonitorDefinitionStringLists(item.Values["job.gpu_uuids"])
	if len(uuids) == 0 {
		uuids = mergeMonitorDefinitionStringLists(item.GPUUUIDs, item.Values["gpu_uuids"])
	}
	item.GPUIndexes = indexes
	item.GPUUUIDs = uuids
	if len(indexes) > 0 {
		item.Values["gpu_indexes"] = indexes
		item.Values["job.gpu_indexes"] = indexes
		item.Values["job.gpu_identity"] = indexes
	} else if len(uuids) > 0 {
		item.Values["job.gpu_identity"] = uuids
	}
	if len(uuids) > 0 {
		item.Values["gpu_uuids"] = uuids
		item.Values["job.gpu_uuids"] = uuids
	}
}

func populateJobMonitoringGroupCollections(group *jobAggregation, nodeRoles map[string]string) {
	group.item.Users = sortedSet(group.users)
	group.item.Nodes = sortedSet(group.nodes)
	group.item.Roles = jobRolesForNodes(group.nodes, nodeRoles, group.roles)
	group.item.Programs = sortedSet(group.programs)
	group.item.Sources = sortedSet(group.sources)
	group.item.GPUIndexes = sortedSet(group.gpuIdx)
	group.item.GPUUUIDs = sortedSet(group.gpus)
	group.item.GPUProcessNames = sortedSet(group.gpuProcs)
	group.item.GPUUsagePercent = averageGPUUtilization(group.gpuUtil)
}

func filterJobMonitoringItems(items []JobMonitoringItem, state string, config jobMetricConfig) []JobMonitoringItem {
	filtered := make([]JobMonitoringItem, 0, len(items))
	for _, item := range items {
		if jobMonitoringItemFilterMatches(item, state, config) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func recomputeJobMonitoringDerivedFields(items []JobMonitoringItem, config jobMetricConfig) {
	for index := range items {
		applyJobDerivedFields(&items[index], config)
	}
}

func projectJobMonitoringResponse(response *JobMonitoringResponse, items []JobMonitoringItem, sortBy, sortOrder string, page, pageSize int, config jobMetricConfig) {
	applyJobSummaryConfigs(&response.Summary, items, config)
	response.Total = len(items)
	response.SummaryValues = jobMonitoringSummaryValues(items, config)
	response.TopResults = jobMonitoringTopResults(items, config)
	response.Items = pageJobs(sortJobs(items, sortBy, sortOrder, config), page, pageSize)
	response.Records = jobMonitoringRecords(response.Items, config)
}
