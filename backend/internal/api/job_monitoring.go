package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

// jobMonitoringCurrentFreshness is shared by current-job pages and job alert
// evaluation. The archive task runs every minute; three minutes allows one
// slow/overlapping run without treating ten to fifteen minutes of old data as
// current. Keep the task interval and this contract covered together when the
// configured cadence changes.
const jobMonitoringCurrentFreshness = 3 * time.Minute

func GetJobMonitoring(c *gin.Context) {
	monitoringContext, err := jobMonitoringContextFromRequest(c, true)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !monitoringContext.DataSourceFound {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster monitoring data source not found"})
		return
	}
	cluster := monitoringContext.Cluster
	dataSource := monitoringContext.DataSource
	if dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported data source type"})
		return
	}

	templateStatus := monitoringContext.TemplateStatus
	jobConfig := parseJobMetricConfig(monitoringContext.DataSourceConfig, monitoringContext.TemplateConfig)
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
		req.ExactUser = true
	}

	cacheKey := jobMonitoringCacheKey(cluster.ID, req.User, req.Node+"|state="+req.State+"|job_id="+req.JobID+"|source=archive-v2", req.SortBy, req.SortOrder, req.Page, req.PageSize, jobConfig.RateWindow, jobMonitoringConfigSignature(jobConfig))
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
		DataStatus:    "unavailable",
	}
	if !templateStatus.Configured {
		response.Message = defaultString(templateStatus.Message, "job monitoring template is not configured")
		c.JSON(http.StatusOK, response)
		return
	}
	repository := jobmonitoring.NewRepository(database.DB)

	if _, err := fillJobMonitoringResponseFromArchive(repository, cluster, jobConfig, req, &response); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load job monitoring archive failed"})
		return
	}
	response.Source = "database / job archive"
	applyJobMonitoringArchiveFreshness(&response, time.Now(), loadJobMonitoringArchiveState())
	if response.Total == 0 && response.Message == "" && req.User == "" && req.Node == "" && req.State == "" && req.JobID == "" {
		response.Message = "当前没有运行中的作业"
	}

	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, jobConfig.CacheTTL); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache job monitoring failed"})
		return
	}
	response.CacheHit = false
	c.JSON(http.StatusOK, response)
}

func loadJobMonitoringArchiveState() models.ScheduledTaskState {
	var state models.ScheduledTaskState
	_ = database.DB.Where("key = ?", "job_monitoring_archive").Limit(1).Find(&state).Error
	return state
}

func applyJobMonitoringArchiveFreshness(response *JobMonitoringResponse, now time.Time, state models.ScheduledTaskState) {
	observedAt := response.ObservedAt
	hasClusterSnapshot := observedAt != nil && !observedAt.IsZero()
	if observedAt == nil && state.LastFinishedAt != nil {
		observedAt = state.LastFinishedAt
		response.ObservedAt = observedAt
	}
	if observedAt == nil || observedAt.IsZero() {
		response.DataStatus = "unavailable"
		response.Message = "作业归档尚未产生可用数据"
		return
	}
	age := now.Sub(*observedAt)
	if age < 0 {
		age = 0
	}
	response.DataAgeSeconds = int64(age / time.Second)
	// Task state is global across clusters. A failure in another cluster must
	// not make a recently archived cluster look stale; when the response has a
	// cluster-local observation time, use that evidence. If no cluster snapshot
	// exists, retain the global failure as a fail-closed signal.
	if age > jobMonitoringCurrentFreshness || (state.Status == "failed" && !hasClusterSnapshot) {
		response.DataStatus = "stale"
		if state.Status == "failed" && strings.TrimSpace(state.LastError) != "" {
			response.Message = "作业归档最近一次执行失败，当前展示最后一次成功保存的数据"
		} else {
			response.Message = "作业归档数据已延迟，当前展示最后一次成功保存的数据"
		}
		return
	}
	response.DataStatus = "fresh"
}

func fillJobMonitoringResponseFromArchive(repository jobmonitoring.MonitoringStore, cluster models.Cluster, config jobMetricConfig, req jobMonitoringRequest, response *JobMonitoringResponse) (bool, error) {
	rows, err := repository.FindActiveCurrents(cluster.ID)
	if err != nil {
		return false, err
	}
	items := archivedJobMonitoringItems(rows, config, req)
	if err := enrichJobMonitoringItemsFromDefinitions(cluster.Code, rows, items); err != nil {
		return false, err
	}
	recomputeJobMonitoringDerivedFields(items, config)
	_ = jobmonitoring.NewIdleWindowHealthService(repository).Apply(cluster.ID, items)
	items = filterJobMonitoringItems(items, req.State, config)
	response.ObservedAt = oldestJobMonitoringObservation(items)
	if response.ObservedAt == nil && len(items) > 0 {
		// An active archive row without a timestamp cannot prove freshness.
		// Keep a non-nil zero marker so the global task timestamp is not used as
		// a substitute for unresolved cluster-local data.
		unresolved := time.Time{}
		response.ObservedAt = &unresolved
	}

	projectJobMonitoringResponse(response, items, req.SortBy, req.SortOrder, req.Page, req.PageSize, config)
	if response.ObservedAt == nil && len(rows) > 0 {
		response.ObservedAt = &rows[0].LastSeenAt
	}
	if len(response.Items) == 0 && req.User == "" && req.Node == "" && req.State == "" {
		response.Message = "no job monitoring archive found for current filters"
	}
	return true, nil
}

func oldestJobMonitoringObservation(items []JobMonitoringItem) *time.Time {
	var oldest *time.Time
	for _, item := range items {
		if item.ObservedAt == nil || item.ObservedAt.IsZero() {
			return nil
		}
		if oldest == nil || item.ObservedAt.Before(*oldest) {
			observedAt := *item.ObservedAt
			oldest = &observedAt
		}
	}
	return oldest
}

func archivedJobMonitoringItems(rows []models.JobCurrent, config jobMetricConfig, req jobMonitoringRequest) []JobMonitoringItem {
	items := make([]JobMonitoringItem, 0, len(rows))
	for _, row := range rows {
		item := jobMonitoringItemFromArchive(row, config)
		if jobMonitoringResidualNodeProgramItem(item) {
			continue
		}
		if !jobArchiveTextFilterMatches(item.JobID, req.JobID) {
			continue
		}
		if req.ExactUser && item.User != req.User {
			continue
		}
		if !req.ExactUser && !jobArchiveTextFilterMatches(item.User, req.User) {
			continue
		}
		if !jobMonitoringItemFilterMatches(item, req.State, config) {
			continue
		}
		if !jobArchiveNodeFilterMatches(item.Nodes, req.Node) {
			continue
		}
		items = append(items, item)
	}
	return items
}

func jobMonitoringItemFromArchive(row models.JobCurrent, config jobMetricConfig) JobMonitoringItem {
	item := jobmonitoring.ItemFromCurrent(row)
	item.Users = splitNodeNamesFromAny(row.Values["users"])
	item.Nodes = splitNodeNamesFromAny(row.Values["nodes"])
	item.Roles = splitNodeNamesFromAny(row.Values["roles"])
	item.Programs = splitNodeNamesFromAny(row.Values["programs"])
	item.Sources = splitNodeNamesFromAny(row.Values["sources"])
	item.GPUIndexes = splitNodeNamesFromAny(row.Values["gpu_indexes"])
	item.GPUUUIDs = splitNodeNamesFromAny(row.Values["gpu_uuids"])
	item.GPUProcessNames = splitNodeNamesFromAny(row.Values["gpu_process_names"])
	item.AllocationSource = stringFromJSONB(row.Values, "allocation_source")
	item.AllocationAccuracy = stringFromJSONB(row.Values, "allocation_accuracy")
	item.MemoryLimitSet = monitorDefinitionBool(row.Values["memory_limit_set"])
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

func fillJobMonitoringResponse(ctx context.Context, repository jobmonitoring.MonitoringStore, prometheus jobmonitoring.PrometheusClient, dataSource models.DataSource, cluster models.Cluster, config jobMetricConfig, req jobMonitoringRequest, response *JobMonitoringResponse) error {
	config.JobSuffix = clusterJobSuffix(cluster)
	groups, observedAt, err := executeJobMonitoringQueryPlan(ctx, prometheus, dataSource, cluster.Code, req.User, req.Node, config)
	if err != nil {
		return err
	}
	if err := enrichJobMonitoringGroupsFromDefinitions(cluster.Code, groups); err != nil {
		return err
	}
	mergeJobArrayAliasGroups(groups)
	if observedAt != nil && (response.ObservedAt == nil || observedAt.After(*response.ObservedAt)) {
		response.ObservedAt = observedAt
	}
	nodeRoles, err := repository.FindNodeRoles(cluster.ID)
	if err != nil {
		nodeRoles = map[string]string{}
	}
	items := normalizeJobMonitoringGroups(groups, nodeRoles, config, req.JobID)
	// Apply the same non-overwriting definition projection before callers archive
	// the live result, then recompute fields whose inputs may now come from a
	// published definition instead of a legacy query.
	if err := enrichJobMonitoringItemsFromDefinitions(cluster.Code, nil, items); err != nil {
		return err
	}
	recomputeJobMonitoringDerivedFields(items, config)
	_ = jobmonitoring.NewIdleWindowHealthService(repository).Apply(cluster.ID, items)
	projectJobMonitoringResponse(response, filterJobMonitoringItems(items, req.State, config), req.SortBy, req.SortOrder, req.Page, req.PageSize, config)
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
