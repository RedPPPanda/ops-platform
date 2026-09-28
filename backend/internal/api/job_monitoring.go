package api

import (
	"net/http"
	"strings"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func GetJobMonitoring(c *gin.Context) {
	cluster, dataSource, config, ok, err := jobMonitoringDataSource(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster monitoring data source not found"})
		return
	}
	if dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported data source type"})
		return
	}

	templateConfig, templateStatus := jobMonitoringTemplateConfig(cluster)
	jobConfig := parseJobMetricConfigForCluster(cluster, config, templateConfig)
	req, err := parseJobMonitoringRequest(c, jobConfig)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	scope, ok := resolveJobAccessScope(c, "job_read_metrics")
	if !ok {
		return
	}
	if scope.SelfOnly {
		req.User = scope.Username
	}

	cacheKey := jobMonitoringCacheKey(cluster.ID, req.User, req.Node+"|state="+req.State+"|job_id="+req.JobID, req.SortBy, req.SortOrder, req.Page, req.PageSize, jobConfig.RateWindow, jobMonitoringConfigSignature(jobConfig))
	var cached JobMonitoringResponse
	if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load job monitoring cache failed"})
		return
	} else if ok {
		cached.CacheKey = cacheKey
		cached.CacheHit = true
		c.JSON(http.StatusOK, cached)
		return
	}

	response := JobMonitoringResponse{
		ClusterID:     cluster.ID,
		Source:        dataSource.Name,
		CacheKey:      cacheKey,
		RateWindow:    jobConfig.RateWindow,
		Config:        jobConfig.View,
		ConfigStatus:  templateStatus,
		Page:          req.Page,
		PageSize:      req.PageSize,
		SummaryValues: models.JSONB{},
		Records:       []JobMonitoringRecord{},
		TopResults:    map[string][]JobMonitoringRecord{},
		Items:         []JobMonitoringItem{},
	}
	if !templateStatus.Configured {
		response.Message = defaultString(templateStatus.Message, "job monitoring template is not configured")
		c.JSON(http.StatusOK, response)
		return
	}

	if ok, err := fillJobMonitoringResponseFromArchive(cluster, jobConfig, req.JobID, req.User, scope.SelfOnly, req.Node, req.State, req.SortBy, req.SortOrder, req.Page, req.PageSize, &response); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load job monitoring archive failed"})
		return
	} else if ok {
		response.Source = defaultString(response.Source, dataSource.Name) + " / archive"
		if err := cache.SetJSON(c.Request.Context(), cacheKey, response, jobConfig.CacheTTL); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "cache job monitoring failed"})
			return
		}
		response.CacheHit = false
		c.JSON(http.StatusOK, response)
		return
	}

	if err := fillJobMonitoringResponse(c, dataSource, cluster, jobConfig, req.JobID, req.User, req.Node, req.State, req.SortBy, req.SortOrder, req.Page, req.PageSize, &response); err != nil {
		response.Message = err.Error()
		c.JSON(http.StatusOK, response)
		return
	}
	if len(response.Items) == 0 && req.User == "" && req.Node == "" && req.State == "" {
		response.Message = "no job monitoring metrics found for current filters"
	}

	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, jobConfig.CacheTTL); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache job monitoring failed"})
		return
	}
	response.CacheHit = false
	c.JSON(http.StatusOK, response)
}

func fillJobMonitoringResponseFromArchive(cluster models.Cluster, config jobMetricConfig, jobID string, user string, exactUser bool, node string, state string, sortBy string, sortOrder string, page int, pageSize int, response *JobMonitoringResponse) (bool, error) {
	var rows []models.JobCurrent
	if err := database.DB.
		Where("cluster_id = ? AND active = ?", cluster.ID, true).
		Order("last_seen_at DESC").
		Find(&rows).Error; err != nil {
		return false, err
	}
	if len(rows) == 0 {
		return false, nil
	}

	items := make([]JobMonitoringItem, 0, len(rows))
	for _, row := range rows {
		item := jobMonitoringItemFromArchive(row, config)
		if jobMonitoringResidualNodeProgramItem(item) {
			continue
		}
		if !jobArchiveTextFilterMatches(item.JobID, jobID) {
			continue
		}
		if exactUser && item.User != user {
			continue
		}
		if !exactUser && !jobArchiveTextFilterMatches(item.User, user) {
			continue
		}
		if !jobMonitoringItemFilterMatches(item, state, config) {
			continue
		}
		if !jobArchiveNodeFilterMatches(item.Nodes, node) {
			continue
		}
		items = append(items, item)
	}
	applyJobIdleWindowHealth(cluster.ID, items)
	filtered := make([]JobMonitoringItem, 0, len(items))
	for _, item := range items {
		if !jobMonitoringItemFilterMatches(item, state, config) {
			continue
		}
		filtered = append(filtered, item)
		if item.ObservedAt != nil && (response.ObservedAt == nil || item.ObservedAt.After(*response.ObservedAt)) {
			response.ObservedAt = item.ObservedAt
		}
	}
	items = filtered

	applyJobSummaryConfigs(&response.Summary, items, config)
	response.Total = len(items)
	response.SummaryValues = jobMonitoringSummaryValues(items, config)
	response.TopResults = jobMonitoringTopResults(items, config)
	response.Items = pageJobs(sortJobs(items, sortBy, sortOrder, config), page, pageSize)
	response.Records = jobMonitoringRecords(response.Items, config)
	if response.ObservedAt == nil && len(rows) > 0 {
		response.ObservedAt = &rows[0].LastSeenAt
	}
	if len(response.Items) == 0 && user == "" && node == "" && state == "" {
		response.Message = "no job monitoring archive found for current filters"
	}
	return true, nil
}

func jobMonitoringItemFromArchive(row models.JobCurrent, config jobMetricConfig) JobMonitoringItem {
	item := JobMonitoringItem{
		JobID:            row.JobID,
		User:             row.User,
		JobName:          row.JobName,
		State:            strings.ToLower(row.State),
		Reason:           row.Reason,
		Partition:        row.Partition,
		CPU:              row.CPU,
		AllocatedCPU:     row.AllocatedCPU,
		Memory:           row.Memory,
		AllocatedMemory:  row.AllocatedMemory,
		ReadBPS:          row.ReadBPS,
		WriteBPS:         row.WriteBPS,
		Processes:        row.Processes,
		AllocatedGPU:     row.AllocatedGPU,
		GPUMemory:        row.GPUMemory,
		GPUProcesses:     row.GPUProcesses,
		GPUUsagePercent:  row.GPUUsagePercent,
		SubmitTime:       row.SubmitTime,
		StartTime:        row.StartTime,
		ElapsedSeconds:   row.ElapsedSeconds,
		QueueSeconds:     row.QueueSeconds,
		Health:           row.Health,
		HealthMessage:    row.HealthMessage,
		ObservedAt:       &row.LastObservedAt,
		Values:           ensureJSONB(row.Values),
		Users:            splitNodeNamesFromAny(row.Values["users"]),
		Nodes:            splitNodeNamesFromAny(row.Values["nodes"]),
		Roles:            splitNodeNamesFromAny(row.Values["roles"]),
		Programs:         splitNodeNamesFromAny(row.Values["programs"]),
		Sources:          splitNodeNamesFromAny(row.Values["sources"]),
		GPUIndexes:       splitNodeNamesFromAny(row.Values["gpu_indexes"]),
		GPUUUIDs:         splitNodeNamesFromAny(row.Values["gpu_uuids"]),
		GPUProcessNames:  splitNodeNamesFromAny(row.Values["gpu_process_names"]),
		AllocationSource: stringFromJSONB(row.Values, "allocation_source"),
	}
	if len(item.Nodes) == 0 && strings.EqualFold(item.State, "running") {
		for _, key := range config.View.NodeRelation.FallbackFields {
			if values := expandSlurmNodeListValues(row.Values[key]); len(values) > 0 {
				item.Nodes = values
				break
			}
		}
		if len(item.Nodes) == 0 {
			item.Nodes = expandSlurmNodeList(row.Reason)
		}
	}
	normalizeJobItemNodes(&item, config.View.NodeRelation)
	clearJobReasonIfItIsNodeList(&item, config)
	if len(item.Users) == 0 && item.User != "" {
		item.Users = []string{item.User}
	}
	item.Values = mergeJobMonitoringValues(jobMonitoringItemValues(item, config), item.Values)
	return item
}

func stringFromJSONB(values models.JSONB, key string) string {
	if value, ok := values[key].(string); ok {
		return value
	}
	return ""
}

func jobArchiveTextFilterMatches(value string, filter string) bool {
	filter = strings.TrimSpace(filter)
	if filter == "" {
		return true
	}
	return strings.Contains(strings.ToLower(value), strings.ToLower(filter))
}

func jobArchiveNodeFilterMatches(nodes []string, filter string) bool {
	filter = strings.TrimSpace(filter)
	if filter == "" {
		return true
	}
	for _, node := range nodes {
		if strings.Contains(strings.ToLower(node), strings.ToLower(filter)) {
			return true
		}
	}
	return false
}

func fillJobMonitoringResponse(c *gin.Context, dataSource models.DataSource, cluster models.Cluster, config jobMetricConfig, jobID string, user string, node string, state string, sortBy string, sortOrder string, page int, pageSize int, response *JobMonitoringResponse) error {
	groups := map[string]*jobAggregation{}
	deviceSnapshots := queryDeviceSnapshots(c, dataSource, cluster.Code, node, config)

	for _, item := range config.Queries {
		if !item.Enabled || strings.TrimSpace(item.Kind) == "" || strings.TrimSpace(item.Query) == "" {
			continue
		}
		query := renderJobMonitoringQuery(item.Query, cluster.Code, config, user, node)
		result, err := queryPrometheus(c.Request.Context(), dataSource, query)
		if err != nil {
			return err
		}
		rule := config.AggregationRules[item.VariableKey]
		if len(rule.Actions) == 0 {
			rule = config.AggregationRules[item.Kind]
		}
		for _, sample := range result.Data.Result {
			applyJobMetricSample(groups, config, item.Kind, sample, deviceSnapshots, rule)
			if observedAt := prometheusSampleTimestamp(sample); observedAt != nil {
				if response.ObservedAt == nil || observedAt.After(*response.ObservedAt) {
					response.ObservedAt = observedAt
				}
			}
		}
	}
	mergeJobArrayAliasGroups(groups)

	hasSchedulerJobInfo := false
	for _, group := range groups {
		if group.item.State != "" {
			hasSchedulerJobInfo = true
			break
		}
	}

	items := make([]JobMonitoringItem, 0, len(groups))
	nodeRoles := jobNodeRoles(cluster.ID)
	for _, group := range groups {
		if group.item.JobID == "" || !group.touched {
			continue
		}
		if hasSchedulerJobInfo && group.item.State == "" {
			continue
		}
		if group.item.Processes <= 0 && len(group.nodes) == 0 && strings.TrimSpace(group.item.State) == "" {
			continue
		}
		group.item.Users = sortedSet(group.users)
		group.item.Nodes = sortedSet(group.nodes)
		group.item.Roles = jobRolesForNodes(group.nodes, nodeRoles, group.roles)
		group.item.Programs = sortedSet(group.programs)
		group.item.Sources = sortedSet(group.sources)
		group.item.GPUIndexes = sortedSet(group.gpuIdx)
		group.item.GPUUUIDs = sortedSet(group.gpus)
		group.item.GPUProcessNames = sortedSet(group.gpuProcs)
		group.item.GPUUsagePercent = averageGPUUtilization(group.gpuUtil)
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
		if jobMonitoringResidualNodeProgramItem(group.item) {
			continue
		}
		if !jobArchiveTextFilterMatches(group.item.JobID, jobID) {
			continue
		}
		items = append(items, group.item)
	}
	applyJobIdleWindowHealth(cluster.ID, items)
	filtered := make([]JobMonitoringItem, 0, len(items))
	for _, item := range items {
		if !jobMonitoringItemFilterMatches(item, state, config) {
			continue
		}
		filtered = append(filtered, item)
	}
	items = filtered
	applyJobSummaryConfigs(&response.Summary, items, config)
	response.Total = len(items)
	response.SummaryValues = jobMonitoringSummaryValues(items, config)
	response.TopResults = jobMonitoringTopResults(items, config)
	response.Items = pageJobs(sortJobs(items, sortBy, sortOrder, config), page, pageSize)
	response.Records = jobMonitoringRecords(response.Items, config)
	return nil
}

func jobMonitoringResidualNodeProgramItem(item JobMonitoringItem) bool {
	if !strings.EqualFold(strings.TrimSpace(item.State), "running") {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(item.Health), "unknown") {
		return false
	}
	if strings.TrimSpace(item.User) != "" || len(item.Users) > 0 || strings.TrimSpace(item.JobName) != "" {
		return false
	}
	if strings.TrimSpace(item.AllocationSource) != "" && !strings.EqualFold(strings.TrimSpace(item.AllocationSource), "none") {
		return false
	}
	if item.AllocatedCPU != nil || item.AllocatedMemory != nil || item.AllocatedGPU != nil {
		return false
	}
	sources := jobMonitoringSourceSet(item)
	if !sources["node_ext_slurm_program"] {
		return false
	}
	for source := range sources {
		if strings.HasPrefix(source, "cluster_ext_slurm") {
			return false
		}
	}
	return true
}

func jobMonitoringSourceSet(item JobMonitoringItem) map[string]bool {
	values := map[string]bool{}
	add := func(source string) {
		source = strings.TrimSpace(source)
		if source != "" {
			values[source] = true
		}
	}
	for _, source := range item.Sources {
		add(source)
	}
	for _, key := range []string{"sources", "job.sources"} {
		switch typed := item.Values[key].(type) {
		case string:
			for _, source := range strings.Split(typed, ",") {
				add(source)
			}
		case []string:
			for _, source := range typed {
				add(source)
			}
		case []any:
			for _, source := range typed {
				add(valueToString(source))
			}
		}
	}
	return values
}
