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
	mergeJobArrayAliasGroups(groups)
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
	normalizeJobItemNodes(&group.item, config.View.NodeRelation)
	clearJobReasonIfItIsNodeList(&group.item, config)
	return group.item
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

func projectJobMonitoringResponse(response *JobMonitoringResponse, items []JobMonitoringItem, sortBy, sortOrder string, page, pageSize int, config jobMetricConfig) {
	applyJobSummaryConfigs(&response.Summary, items, config)
	response.Total = len(items)
	response.SummaryValues = jobMonitoringSummaryValues(items, config)
	response.TopResults = jobMonitoringTopResults(items, config)
	response.Items = pageJobs(sortJobs(items, sortBy, sortOrder, config), page, pageSize)
	response.Records = jobMonitoringRecords(response.Items, config)
}
