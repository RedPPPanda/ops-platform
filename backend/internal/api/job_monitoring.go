package api

import (
	"fmt"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

var jobTemplateVariablePattern = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*(?:\|[A-Za-z_][A-Za-z0-9_]*)?)\s*\}\}`)

type JobMonitoringSummary struct {
	RunningJobs         int     `json:"running_jobs"`
	ActiveUsers         int     `json:"active_users"`
	TotalCPU            float64 `json:"total_cpu"`
	TotalAllocatedCPU   float64 `json:"total_allocated_cpu"`
	TotalMemory         float64 `json:"total_memory"`
	TotalReadBPS        float64 `json:"total_read_bps"`
	TotalWriteBPS       float64 `json:"total_write_bps"`
	TotalProcesses      float64 `json:"total_processes"`
	TotalAllocatedGPU   float64 `json:"total_allocated_gpu"`
	TotalGPUMemory      float64 `json:"total_gpu_memory"`
	TotalGPUProcesses   float64 `json:"total_gpu_processes"`
	IdleJobs            int     `json:"idle_jobs"`
	OverloadedJobs      int     `json:"overloaded_jobs"`
	UnboundedMemoryJobs int     `json:"unbounded_memory_jobs"`
}

type JobMonitoringColumn struct {
	Key              string                         `json:"key"`
	Title            string                         `json:"title"`
	Enabled          bool                           `json:"enabled"`
	TooltipTemplate  string                         `json:"tooltip_template,omitempty"`
	TooltipVariables []JobMonitoringTooltipVariable `json:"tooltip_variables,omitempty"`
}

type JobMonitoringTooltipVariable struct {
	Name   string `json:"name"`
	Title  string `json:"title,omitempty"`
	Source string `json:"source"`
	Format string `json:"format,omitempty"`
	Join   string `json:"join,omitempty"`
}

type JobMonitoringQuery struct {
	Kind        string `json:"kind"`
	VariableKey string `json:"variable_key,omitempty"`
	Title       string `json:"title"`
	Query       string `json:"query"`
	Enabled     bool   `json:"enabled"`
	Description string `json:"description,omitempty"`
}

type JobMonitoringDerivedField struct {
	Key          string                     `json:"key"`
	Title        string                     `json:"title,omitempty"`
	Type         string                     `json:"type"`
	Template     string                     `json:"template,omitempty"`
	DefaultValue string                     `json:"default_value,omitempty"`
	Rules        []JobMonitoringDerivedRule `json:"rules,omitempty"`
}

type JobMonitoringDerivedRule struct {
	Field    string `json:"field,omitempty"`
	Operator string `json:"operator,omitempty"`
	Value    string `json:"value,omitempty"`
	Result   string `json:"result,omitempty"`
	Template string `json:"template,omitempty"`
}

type JobMonitoringAggregationRule struct {
	Kind        string                           `json:"kind"`
	VariableKey string                           `json:"variable_key,omitempty"`
	Title       string                           `json:"title,omitempty"`
	Description string                           `json:"description,omitempty"`
	Actions     []JobMonitoringAggregationAction `json:"actions,omitempty"`
}

type JobMonitoringAggregationAction struct {
	Op       string `json:"op"`
	Target   string `json:"target,omitempty"`
	Label    string `json:"label,omitempty"`
	Value    string `json:"value,omitempty"`
	Source   string `json:"source,omitempty"`
	Accuracy string `json:"accuracy,omitempty"`
}

type JobMonitoringViewConfig struct {
	IdleCPUUsagePercent       float64                        `json:"idle_cpu_usage_percent"`
	OverloadedCPUUsagePercent float64                        `json:"overloaded_cpu_usage_percent"`
	ShowUnboundedMemory       bool                           `json:"show_unbounded_memory"`
	Columns                   []JobMonitoringColumn          `json:"columns"`
	Queries                   []JobMonitoringQuery           `json:"queries"`
	DerivedFields             []JobMonitoringDerivedField    `json:"derived_fields"`
	AggregationRules          []JobMonitoringAggregationRule `json:"aggregation_rules"`
}

type JobMonitoringItem struct {
	JobID              string     `json:"job_id"`
	User               string     `json:"user"`
	Users              []string   `json:"users"`
	JobName            string     `json:"job_name"`
	State              string     `json:"state"`
	Partition          string     `json:"partition"`
	Programs           []string   `json:"programs"`
	Sources            []string   `json:"sources"`
	Nodes              []string   `json:"nodes"`
	Roles              []string   `json:"roles"`
	CPU                float64    `json:"cpu"`
	AllocatedCPU       *float64   `json:"allocated_cpu,omitempty"`
	CPUUsagePercent    *float64   `json:"cpu_usage_percent,omitempty"`
	AllocationSource   string     `json:"allocation_source"`
	AllocationAccuracy string     `json:"allocation_accuracy"`
	AllocationHelp     string     `json:"allocation_help"`
	Memory             float64    `json:"memory"`
	AllocatedMemory    *float64   `json:"allocated_memory,omitempty"`
	MemoryLimitSet     bool       `json:"memory_limit_set"`
	ReadBPS            float64    `json:"read_bps"`
	WriteBPS           float64    `json:"write_bps"`
	Processes          float64    `json:"processes"`
	AllocatedGPU       *float64   `json:"allocated_gpu,omitempty"`
	GPUMemory          float64    `json:"gpu_memory"`
	GPUProcesses       float64    `json:"gpu_processes"`
	GPUUsagePercent    *float64   `json:"gpu_usage_percent,omitempty"`
	GPUIndexes         []string   `json:"gpu_indexes"`
	GPUUUIDs           []string   `json:"gpu_uuids"`
	GPUProcessNames    []string   `json:"gpu_process_names"`
	SubmitTime         *time.Time `json:"submit_time,omitempty"`
	StartTime          *time.Time `json:"start_time,omitempty"`
	ElapsedSeconds     *float64   `json:"elapsed_seconds,omitempty"`
	QueueSeconds       *float64   `json:"queue_seconds,omitempty"`
	TimeLimitSeconds   *float64   `json:"time_limit_seconds,omitempty"`
	TimeLeftSeconds    *float64   `json:"time_left_seconds,omitempty"`
	Health             string     `json:"health"`
	HealthMessage      string     `json:"health_message"`
	ObservedAt         *time.Time `json:"observed_at"`
}

type JobMonitoringResponse struct {
	ClusterID  uint                    `json:"cluster_id"`
	Source     string                  `json:"source"`
	CacheKey   string                  `json:"cache_key"`
	CacheHit   bool                    `json:"cache_hit"`
	ObservedAt *time.Time              `json:"observed_at"`
	RateWindow string                  `json:"rate_window"`
	Total      int                     `json:"total"`
	Page       int                     `json:"page"`
	PageSize   int                     `json:"page_size"`
	Summary    JobMonitoringSummary    `json:"summary"`
	Config     JobMonitoringViewConfig `json:"config"`
	Items      []JobMonitoringItem     `json:"items"`
	TopCPU     []JobMonitoringItem     `json:"top_cpu"`
	TopMemory  []JobMonitoringItem     `json:"top_memory"`
	TopIO      []JobMonitoringItem     `json:"top_io"`
	TopGPU     []JobMonitoringItem     `json:"top_gpu"`
	Message    string                  `json:"message"`
}

type jobMetricConfig struct {
	JobIDLabel       string
	UserLabel        string
	NodeLabel        string
	RoleLabel        string
	RateWindow       string
	CacheTTL         time.Duration
	View             JobMonitoringViewConfig
	Queries          []JobMonitoringQuery
	DerivedFields    []JobMonitoringDerivedField
	AggregationRules map[string]JobMonitoringAggregationRule
}

type jobAggregation struct {
	item     JobMonitoringItem
	users    map[string]struct{}
	nodes    map[string]struct{}
	roles    map[string]struct{}
	programs map[string]struct{}
	sources  map[string]struct{}
	gpuIdx   map[string]struct{}
	gpus     map[string]struct{}
	gpuProcs map[string]struct{}
	gpuUtil  map[string]float64
	touched  bool
}

type gpuDeviceSnapshot struct {
	index       string
	utilization float64
}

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

	templateConfig := jobMonitoringTemplateConfig(cluster)
	jobConfig := parseJobMetricConfig(config, templateConfig)
	user := strings.TrimSpace(c.Query("user"))
	node := strings.TrimSpace(c.Query("node"))
	sortBy := strings.TrimSpace(c.Query("sort"))
	if sortBy == "" {
		sortBy = "cpu"
	}
	sortOrder := strings.ToLower(strings.TrimSpace(c.Query("sort_order")))
	if sortOrder != "asc" {
		sortOrder = "desc"
	}
	page := queryInt(c, "page", 1)
	if page <= 0 {
		page = 1
	}
	pageSize := queryInt(c, "page_size", queryInt(c, "limit", 50))
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 500 {
		pageSize = 500
	}

	cacheKey := jobMonitoringCacheKey(cluster.ID, user, node, sortBy, sortOrder, page, pageSize, jobConfig.RateWindow, jobMonitoringConfigSignature(jobConfig.Queries, jobConfig.DerivedFields))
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
		ClusterID:  cluster.ID,
		Source:     dataSource.Name,
		CacheKey:   cacheKey,
		RateWindow: jobConfig.RateWindow,
		Config:     jobConfig.View,
		Page:       page,
		PageSize:   pageSize,
		Items:      []JobMonitoringItem{},
		TopCPU:     []JobMonitoringItem{},
		TopMemory:  []JobMonitoringItem{},
		TopIO:      []JobMonitoringItem{},
		TopGPU:     []JobMonitoringItem{},
	}
	if err := fillJobMonitoringResponse(c, dataSource, cluster, jobConfig, user, node, sortBy, sortOrder, page, pageSize, &response); err != nil {
		response.Message = err.Error()
		c.JSON(http.StatusOK, response)
		return
	}
	if len(response.Items) == 0 {
		response.Message = "no job monitoring metrics found for current filters"
	}

	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, jobConfig.CacheTTL); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache job monitoring failed"})
		return
	}
	response.CacheHit = false
	c.JSON(http.StatusOK, response)
}

func fillJobMonitoringResponse(c *gin.Context, dataSource models.DataSource, cluster models.Cluster, config jobMetricConfig, user string, node string, sortBy string, sortOrder string, page int, pageSize int, response *JobMonitoringResponse) error {
	groups := map[string]*jobAggregation{}
	gpuDevices := queryGPUDeviceSnapshots(c, dataSource, cluster.Code, node)

	for _, item := range config.Queries {
		if !item.Enabled || strings.TrimSpace(item.Kind) == "" || strings.TrimSpace(item.Query) == "" {
			continue
		}
		query := renderJobMonitoringQuery(item.Query, cluster.Code, config, user, node)
		result, err := queryPrometheus(c.Request.Context(), dataSource, query)
		if err != nil {
			return err
		}
		for _, sample := range result.Data.Result {
			applyJobMetricSample(groups, config, item.Kind, sample, gpuDevices, config.AggregationRules[item.Kind])
			if observedAt := prometheusSampleTimestamp(sample); observedAt != nil {
				if response.ObservedAt == nil || observedAt.After(*response.ObservedAt) {
					response.ObservedAt = observedAt
				}
			}
		}
	}

	hasSchedulerJobInfo := false
	for _, group := range groups {
		if group.item.State != "" {
			hasSchedulerJobInfo = true
			break
		}
	}

	items := make([]JobMonitoringItem, 0, len(groups))
	users := map[string]struct{}{}
	nodeRoles := jobNodeRoles(cluster.ID)
	for _, group := range groups {
		if group.item.JobID == "" || !group.touched {
			continue
		}
		if hasSchedulerJobInfo && group.item.State == "" {
			continue
		}
		if group.item.Processes <= 0 && len(group.nodes) == 0 {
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
		if group.item.User == "" && len(group.item.Users) > 0 {
			group.item.User = group.item.Users[0]
		}
		applyJobAllocation(&group.item)
		applyJobDerivedFields(&group.item, config.View)
		items = append(items, group.item)
		for _, itemUser := range group.item.Users {
			if itemUser != "" {
				users[itemUser] = struct{}{}
			}
		}
		response.Summary.TotalCPU += group.item.CPU
		if group.item.AllocatedCPU != nil {
			response.Summary.TotalAllocatedCPU += *group.item.AllocatedCPU
		}
		response.Summary.TotalMemory += group.item.Memory
		response.Summary.TotalReadBPS += group.item.ReadBPS
		response.Summary.TotalWriteBPS += group.item.WriteBPS
		response.Summary.TotalProcesses += group.item.Processes
		if group.item.AllocatedGPU != nil {
			response.Summary.TotalAllocatedGPU += *group.item.AllocatedGPU
		}
		response.Summary.TotalGPUMemory += group.item.GPUMemory
		response.Summary.TotalGPUProcesses += group.item.GPUProcesses
		if group.item.Health == "idle" {
			response.Summary.IdleJobs++
		}
		if group.item.Health == "overloaded" {
			response.Summary.OverloadedJobs++
		}
		if !group.item.MemoryLimitSet {
			response.Summary.UnboundedMemoryJobs++
		}
	}
	response.Summary.RunningJobs = len(items)
	response.Summary.ActiveUsers = len(users)
	response.TopCPU = topJobs(items, "cpu", 5)
	response.TopMemory = topJobs(items, "memory", 5)
	response.TopIO = topJobs(items, "io", 5)
	response.TopGPU = topPositiveJobs(items, "gpu_memory", 5)
	response.Total = len(items)
	response.Items = pageJobs(sortJobs(items, sortBy, sortOrder), page, pageSize)
	return nil
}

func applyJobMetricSample(groups map[string]*jobAggregation, config jobMetricConfig, kind string, sample PrometheusQueryResult, gpuDevices map[string]gpuDeviceSnapshot, rule JobMonitoringAggregationRule) {
	jobID := strings.TrimSpace(sample.Metric[config.JobIDLabel])
	if jobID == "" {
		jobID = strings.TrimSpace(sample.Metric["job_id"])
	}
	if jobID == "" {
		jobID = strings.TrimSpace(sample.Metric["jobid"])
	}
	user := strings.TrimSpace(sample.Metric[config.UserLabel])
	if user == "" {
		user = strings.TrimSpace(sample.Metric["user"])
	}
	if jobID == "" {
		return
	}
	group := groups[jobID]
	if group == nil {
		group = &jobAggregation{
			item: JobMonitoringItem{
				JobID: jobID,
			},
			users:    map[string]struct{}{},
			nodes:    map[string]struct{}{},
			roles:    map[string]struct{}{},
			programs: map[string]struct{}{},
			sources:  map[string]struct{}{},
			gpuIdx:   map[string]struct{}{},
			gpus:     map[string]struct{}{},
			gpuProcs: map[string]struct{}{},
			gpuUtil:  map[string]float64{},
		}
		groups[jobID] = group
	}
	if jobMetricUserUsable(kind, sample) && user != "" {
		group.users[user] = struct{}{}
		if group.item.User == "" || group.item.User == "unknown" {
			group.item.User = user
		}
	}

	if len(rule.Actions) == 0 {
		rule = fallbackJobAggregationRule(kind)
	}
	for _, action := range rule.Actions {
		applyJobAggregationAction(group, config, kind, sample, prometheusSampleValue(sample), gpuDevices, action)
	}
}

func applyJobAggregationAction(group *jobAggregation, config jobMetricConfig, kind string, sample PrometheusQueryResult, value float64, gpuDevices map[string]gpuDeviceSnapshot, action JobMonitoringAggregationAction) {
	switch strings.TrimSpace(action.Op) {
	case "set_number":
		setJobNumberField(&group.item, action.Target, value, false)
	case "set_number_if_zero":
		setJobNumberField(&group.item, action.Target, value, true)
	case "set_pointer":
		setJobPointerField(&group.item, action.Target, value)
	case "set_allocated_cpu":
		allocatedCPU := value
		group.item.AllocatedCPU = &allocatedCPU
		group.item.AllocationSource = defaultString(action.Source, "cluster_ext_slurm_job_cpus_requested")
		group.item.AllocationAccuracy = defaultString(action.Accuracy, "job")
		if allocatedCPU > 0 && group.item.CPU > 0 {
			usage := group.item.CPU / allocatedCPU * 100
			group.item.CPUUsagePercent = &usage
		}
	case "set_allocated_memory":
		allocatedMemory := value
		group.item.AllocatedMemory = &allocatedMemory
		group.item.MemoryLimitSet = allocatedMemory > 0
	case "set_time":
		setJobTimeField(&group.item, action.Target, value)
	case "set_float_pointer":
		setJobFloatPointerField(&group.item, action.Target, value)
	case "collect_label":
		collectJobLabel(group, action.Target, resolveJobAggregationLabel(action.Label, config), sample)
	case "collect_instance_hostname":
		if node := hostnameFromInstance(sample.Metric["instance"]); node != "" {
			collectJobSet(group, action.Target, node)
		}
	case "set_string":
		if jobAggregationSchedulerLabelUsable(kind, action.Target, sample) {
			setJobStringField(&group.item, action.Target, strings.TrimSpace(sample.Metric[resolveJobAggregationLabel(action.Label, config)]), false)
		}
	case "set_string_if_empty":
		if jobAggregationSchedulerLabelUsable(kind, action.Target, sample) {
			setJobStringField(&group.item, action.Target, strings.TrimSpace(sample.Metric[resolveJobAggregationLabel(action.Label, config)]), true)
		}
	case "set_job_name_if_empty":
		if !jobAggregationSchedulerLabelUsable(kind, "job_name", sample) {
			return
		}
		jobName := strings.TrimSpace(sample.Metric["job_name"])
		if jobName == "" {
			jobName = strings.TrimSpace(sample.Metric["jobname"])
		}
		if !strings.EqualFold(jobName, "job_name") && jobName != "" && group.item.JobName == "" {
			group.item.JobName = jobName
		}
	case "collect_gpu_device":
		hasDeviceIndex := false
		if uuid := strings.TrimSpace(sample.Metric["uuid"]); uuid != "" {
			group.gpus[uuid] = struct{}{}
			if device := gpuDevices[uuid]; strings.TrimSpace(device.index) != "" {
				index := strings.TrimSpace(device.index)
				group.gpuIdx[index] = struct{}{}
				hasDeviceIndex = true
				group.gpuUtil[uuid] = device.utilization
			}
		}
		if !hasDeviceIndex {
			collectGPUIndexes(group.gpuIdx, sample.Metric["cuda_visible_devices"], sample.Metric["slurm_step_gpus"], sample.Metric["slurm_job_gpus"])
		}
	case "collect_gpu_indexes":
		collectGPUIndexes(group.gpuIdx, sample.Metric["cuda_visible_devices"], sample.Metric["slurm_step_gpus"], sample.Metric["slurm_job_gpus"])
	case "add_source":
		if value := strings.TrimSpace(action.Value); value != "" {
			group.sources[value] = struct{}{}
		}
	case "touch":
		group.touched = true
	case "update_observed_at":
		if observedAt := prometheusSampleTimestamp(sample); observedAt != nil {
			if group.item.ObservedAt == nil || observedAt.After(*group.item.ObservedAt) {
				group.item.ObservedAt = observedAt
			}
		}
	}
}

func jobAggregationSchedulerLabelUsable(kind string, target string, sample PrometheusQueryResult) bool {
	if kind != "cluster_info" && kind != "cluster_state" {
		return true
	}
	switch target {
	case "partition", "job_name", "state":
		return jobSchedulerInfoUsable(kind, sample)
	default:
		return true
	}
}

func setJobNumberField(item *JobMonitoringItem, target string, value float64, onlyIfZero bool) {
	switch target {
	case "cpu":
		if !onlyIfZero || item.CPU <= 0 {
			item.CPU = value
		}
	case "memory":
		if !onlyIfZero || item.Memory <= 0 {
			item.Memory = value
		}
	case "read_bps":
		if !onlyIfZero || item.ReadBPS <= 0 {
			item.ReadBPS = value
		}
	case "write_bps":
		if !onlyIfZero || item.WriteBPS <= 0 {
			item.WriteBPS = value
		}
	case "processes":
		if !onlyIfZero || item.Processes <= 0 {
			item.Processes = value
		}
	case "gpu_memory":
		if !onlyIfZero || item.GPUMemory <= 0 {
			item.GPUMemory = value
		}
	case "gpu_processes":
		if !onlyIfZero || item.GPUProcesses <= 0 {
			item.GPUProcesses = value
		}
	}
}

func setJobPointerField(item *JobMonitoringItem, target string, value float64) {
	switch target {
	case "allocated_gpu":
		item.AllocatedGPU = &value
	case "allocated_cpu":
		item.AllocatedCPU = &value
	case "allocated_memory":
		item.AllocatedMemory = &value
	}
}

func setJobTimeField(item *JobMonitoringItem, target string, value float64) {
	switch target {
	case "submit_time":
		item.SubmitTime = unixSecondsTime(value)
	case "start_time":
		item.StartTime = unixSecondsTime(value)
	}
}

func setJobFloatPointerField(item *JobMonitoringItem, target string, value float64) {
	switch target {
	case "elapsed_seconds":
		item.ElapsedSeconds = finitePointer(value)
	case "queue_seconds":
		item.QueueSeconds = finitePointer(value)
	case "time_limit_seconds":
		item.TimeLimitSeconds = finitePointer(value)
	case "time_left_seconds":
		item.TimeLeftSeconds = finitePointer(value)
	}
}

func setJobStringField(item *JobMonitoringItem, target string, value string, onlyIfEmpty bool) {
	if value == "" {
		return
	}
	switch target {
	case "partition":
		if !onlyIfEmpty || item.Partition == "" {
			item.Partition = value
		}
	case "job_name":
		if !onlyIfEmpty || item.JobName == "" {
			item.JobName = value
		}
	case "state":
		if !onlyIfEmpty || item.State == "" {
			item.State = value
		}
	}
}

func collectJobLabel(group *jobAggregation, target string, label string, sample PrometheusQueryResult) {
	if label == "" {
		return
	}
	collectJobSet(group, target, strings.TrimSpace(sample.Metric[label]))
}

func collectJobSet(group *jobAggregation, target string, value string) {
	if value == "" {
		return
	}
	switch target {
	case "nodes":
		group.nodes[value] = struct{}{}
	case "roles":
		group.roles[value] = struct{}{}
	case "programs":
		group.programs[value] = struct{}{}
	case "sources":
		group.sources[value] = struct{}{}
	case "gpu_uuids":
		group.gpus[value] = struct{}{}
	case "gpu_process_names":
		group.gpuProcs[value] = struct{}{}
	}
}

func resolveJobAggregationLabel(label string, config jobMetricConfig) string {
	switch strings.TrimSpace(label) {
	case "$node_label":
		return config.NodeLabel
	case "$role_label":
		return config.RoleLabel
	case "$user_label":
		return config.UserLabel
	case "$job_id_label":
		return config.JobIDLabel
	default:
		return strings.TrimSpace(label)
	}
}

func jobMonitoringDataSource(c *gin.Context) (models.Cluster, models.DataSource, models.JSONB, bool, error) {
	rawClusterID := strings.TrimSpace(c.Query("cluster_id"))
	if rawClusterID == "" {
		return models.Cluster{}, models.DataSource{}, models.JSONB{}, false, errInvalidQuery("cluster_id is required")
	}
	id, err := strconv.ParseUint(rawClusterID, 10, 64)
	if err != nil || id == 0 {
		return models.Cluster{}, models.DataSource{}, models.JSONB{}, false, errInvalidQuery("invalid cluster_id")
	}
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", uint(id)).First(&cluster).Error; err != nil {
		return models.Cluster{}, models.DataSource{}, models.JSONB{}, false, errInvalidQuery("cluster not found")
	}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	return cluster, dataSource, config, ok, err
}

func parseJobMetricConfig(config models.JSONB, templateConfig models.JSONB) jobMetricConfig {
	jobConfig := configObjectFromJSONB(config, "job_monitoring")
	templateJobConfig := configObjectFromJSONB(templateConfig, "job_monitoring")
	rateWindow := configString(jobConfig, "rate_window", "5m")
	if _, err := time.ParseDuration(rateWindow); err != nil {
		rateWindow = "5m"
	}
	ttlSeconds := configInt(jobConfig, "cache_ttl_seconds", 30)
	if ttlSeconds < 10 {
		ttlSeconds = 10
	}
	view := parseJobMonitoringViewConfig(templateJobConfig)
	queries := parseJobMonitoringQueries(templateJobConfig["queries"])
	derivedFields := parseJobMonitoringDerivedFields(templateJobConfig["derived_fields"])
	aggregationRules := parseJobMonitoringAggregationRules(templateJobConfig["aggregation_rules"])
	view.Queries = queries
	view.DerivedFields = derivedFields
	view.AggregationRules = aggregationRules
	return jobMetricConfig{
		JobIDLabel:       configString(jobConfig, "job_id_label", "jobid"),
		UserLabel:        configString(jobConfig, "user_label", "user"),
		NodeLabel:        configString(jobConfig, "node_label", "node"),
		RoleLabel:        configString(jobConfig, "role_label", "role"),
		RateWindow:       rateWindow,
		CacheTTL:         time.Duration(ttlSeconds) * time.Second,
		View:             view,
		Queries:          queries,
		DerivedFields:    derivedFields,
		AggregationRules: jobMonitoringAggregationRuleMap(aggregationRules),
	}
}

func parseJobMonitoringViewConfig(config models.JSONB) JobMonitoringViewConfig {
	return JobMonitoringViewConfig{
		IdleCPUUsagePercent:       configFloat(config, "idle_cpu_usage_percent", 10),
		OverloadedCPUUsagePercent: configFloat(config, "overloaded_cpu_usage_percent", 120),
		ShowUnboundedMemory:       configBool(config, "show_unbounded_memory", false),
		Columns:                   parseJobMonitoringColumns(config["columns"]),
		Queries:                   parseJobMonitoringQueries(config["queries"]),
		DerivedFields:             parseJobMonitoringDerivedFields(config["derived_fields"]),
		AggregationRules:          parseJobMonitoringAggregationRules(config["aggregation_rules"]),
	}
}

func parseJobMonitoringQueries(raw any) []JobMonitoringQuery {
	defaults := defaultJobMonitoringQueries()
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return defaults
	}
	queries := make([]JobMonitoringQuery, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		queryConfig := resolveJobMonitoringQueryConfig(configText(item, "variable_key"), configText(item, "kind"), configText(item, "query"))
		kind := defaultString(configText(item, "kind"), queryConfig.Kind)
		query := defaultString(queryConfig.Query, configText(item, "query"))
		if kind == "" || query == "" {
			continue
		}
		queries = append(queries, JobMonitoringQuery{
			Kind:        kind,
			VariableKey: queryConfig.VariableKey,
			Title:       defaultString(queryConfig.Title, defaultString(configText(item, "title"), defaultJobMonitoringQueryTitle(kind))),
			Query:       query,
			Enabled:     configBool(item, "enabled", true),
			Description: defaultString(queryConfig.Description, configText(item, "description")),
		})
	}
	if len(queries) == 0 {
		return defaults
	}
	return queries
}

type jobMonitoringQueryVariable struct {
	Kind        string
	VariableKey string
	Title       string
	Query       string
	Description string
	Order       int
}

func resolveJobMonitoringQueryConfig(variableKey string, kind string, query string) jobMonitoringQueryVariable {
	variableKey = strings.TrimSpace(variableKey)
	if variableKey != "" {
		if item, ok := jobMonitoringQueryVariableByKey(variableKey); ok {
			return item
		}
	}
	if kind != "" {
		if item, ok := jobMonitoringQueryVariableByKind(kind); ok {
			return item
		}
	}
	if query != "" {
		if item, ok := jobMonitoringQueryVariableByQuery(query); ok {
			return item
		}
	}
	return jobMonitoringQueryVariable{}
}

func jobMonitoringQueryVariableByKey(key string) (jobMonitoringQueryVariable, bool) {
	var variable models.PlatformVariable
	if err := database.DB.Where("enabled = ? AND key = ?", true, key).First(&variable).Error; err != nil {
		return jobMonitoringQueryVariable{}, false
	}
	item := jobMonitoringQueryVariableFromPlatformVariable(variable)
	return item, item.Kind != "" && item.Query != ""
}

func jobMonitoringQueryVariableByKind(kind string) (jobMonitoringQueryVariable, bool) {
	var variable models.PlatformVariable
	if err := database.DB.
		Where("enabled = ? AND source_type = ? AND config->>'display_section' = ? AND config->>'kind' = ?", true, "job_monitoring", "job_query", kind).
		First(&variable).Error; err != nil {
		return jobMonitoringQueryVariable{}, false
	}
	item := jobMonitoringQueryVariableFromPlatformVariable(variable)
	return item, item.Kind != "" && item.Query != ""
}

func jobMonitoringQueryVariableByQuery(query string) (jobMonitoringQueryVariable, bool) {
	normalized := normalizePromQLForJobQuery(query)
	if normalized == "" {
		return jobMonitoringQueryVariable{}, false
	}
	for _, item := range jobMonitoringQueryVariables() {
		if normalizePromQLForJobQuery(item.Query) == normalized {
			return item, true
		}
	}
	return jobMonitoringQueryVariable{}, false
}

func jobMonitoringQueryVariableFromPlatformVariable(variable models.PlatformVariable) jobMonitoringQueryVariable {
	return jobMonitoringQueryVariable{
		Kind:        configString(variable.Config, "kind", ""),
		VariableKey: variable.Key,
		Title:       defaultString(variable.Name, configString(variable.Config, "title", "")),
		Query:       configString(variable.Config, "query", ""),
		Description: defaultString(variable.Description, configString(variable.Config, "description", "")),
		Order:       configInt(variable.Config, "display_order", variable.Priority),
	}
}

func jobMonitoringQueryVariables() []jobMonitoringQueryVariable {
	var variables []models.PlatformVariable
	if err := database.DB.Where("enabled = ? AND source_type = ? AND config->>'display_section' = ?", true, "job_monitoring", "job_query").
		Order("(config->>'display_order')::int ASC, priority ASC, id ASC").
		Find(&variables).Error; err != nil {
		return nil
	}
	items := make([]jobMonitoringQueryVariable, 0, len(variables))
	for _, variable := range variables {
		item := jobMonitoringQueryVariableFromPlatformVariable(variable)
		if item.Kind == "" || item.Query == "" {
			continue
		}
		items = append(items, item)
	}
	return items
}

func parseJobMonitoringDerivedFields(raw any) []JobMonitoringDerivedField {
	defaults := defaultJobMonitoringDerivedFields()
	if len(defaults) > 0 {
		return defaults
	}
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return defaults
	}
	fields := make([]JobMonitoringDerivedField, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		key := configText(item, "key")
		if key == "" {
			continue
		}
		fields = append(fields, JobMonitoringDerivedField{
			Key:          key,
			Title:        configText(item, "title"),
			Type:         defaultString(configText(item, "type"), "template"),
			Template:     configText(item, "template"),
			DefaultValue: configText(item, "default_value"),
			Rules:        parseJobMonitoringDerivedRules(item["rules"]),
		})
	}
	if len(fields) == 0 {
		return defaults
	}
	return fields
}

func parseJobMonitoringDerivedRules(raw any) []JobMonitoringDerivedRule {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	rules := make([]JobMonitoringDerivedRule, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		rules = append(rules, JobMonitoringDerivedRule{
			Field:    configText(item, "field"),
			Operator: configText(item, "operator"),
			Value:    configText(item, "value"),
			Result:   configText(item, "result"),
			Template: configText(item, "template"),
		})
	}
	return rules
}

func parseJobMonitoringAggregationRules(raw any) []JobMonitoringAggregationRule {
	defaults := defaultJobMonitoringAggregationRules()
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return defaults
	}
	rules := make([]JobMonitoringAggregationRule, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		kind := configText(item, "kind")
		if kind == "" {
			continue
		}
		actions := parseJobMonitoringAggregationActions(item["actions"])
		if len(actions) == 0 {
			continue
		}
		rules = append(rules, JobMonitoringAggregationRule{
			Kind:        kind,
			VariableKey: configText(item, "variable_key"),
			Title:       configText(item, "title"),
			Description: configText(item, "description"),
			Actions:     actions,
		})
	}
	if len(rules) == 0 {
		return defaults
	}
	return rules
}

func parseJobMonitoringAggregationActions(raw any) []JobMonitoringAggregationAction {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	actions := make([]JobMonitoringAggregationAction, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		op := configText(item, "op")
		if op == "" {
			continue
		}
		actions = append(actions, JobMonitoringAggregationAction{
			Op:       op,
			Target:   configText(item, "target"),
			Label:    configText(item, "label"),
			Value:    configText(item, "value"),
			Source:   configText(item, "source"),
			Accuracy: configText(item, "accuracy"),
		})
	}
	return actions
}

func defaultJobMonitoringAggregationRules() []JobMonitoringAggregationRule {
	var variables []models.PlatformVariable
	if err := database.DB.Where("enabled = ? AND source_type = ? AND config->>'display_section' = ?", true, "job_monitoring", "job_aggregation").
		Order("(config->>'display_order')::int ASC, priority ASC, id ASC").
		Find(&variables).Error; err == nil && len(variables) > 0 {
		rules := make([]JobMonitoringAggregationRule, 0, len(variables))
		for _, variable := range variables {
			rule := JobMonitoringAggregationRule{
				Kind:        configString(variable.Config, "kind", ""),
				VariableKey: variable.Key,
				Title:       variable.Name,
				Description: variable.Description,
				Actions:     parseJobMonitoringAggregationActions(variable.Config["actions"]),
			}
			if rule.Kind != "" && len(rule.Actions) > 0 {
				rules = append(rules, rule)
			}
		}
		if len(rules) > 0 {
			return rules
		}
	}
	return fallbackJobAggregationRules()
}

func jobMonitoringAggregationRuleMap(rules []JobMonitoringAggregationRule) map[string]JobMonitoringAggregationRule {
	result := map[string]JobMonitoringAggregationRule{}
	for _, rule := range rules {
		if rule.Kind == "" {
			continue
		}
		result[rule.Kind] = rule
	}
	return result
}

func fallbackJobAggregationRule(kind string) JobMonitoringAggregationRule {
	for _, rule := range fallbackJobAggregationRules() {
		if rule.Kind == kind {
			return rule
		}
	}
	return JobMonitoringAggregationRule{}
}

func fallbackJobAggregationRules() []JobMonitoringAggregationRule {
	return []JobMonitoringAggregationRule{
		{Kind: "cpu", Actions: []JobMonitoringAggregationAction{{Op: "set_number", Target: "cpu"}, {Op: "touch"}}},
		{Kind: "memory_cgroup", Actions: []JobMonitoringAggregationAction{{Op: "set_number", Target: "memory"}, {Op: "touch"}}},
		{Kind: "memory_rss", Actions: []JobMonitoringAggregationAction{{Op: "set_number_if_zero", Target: "memory"}, {Op: "touch"}}},
		{Kind: "read", Actions: []JobMonitoringAggregationAction{{Op: "set_number", Target: "read_bps"}, {Op: "touch"}}},
		{Kind: "write", Actions: []JobMonitoringAggregationAction{{Op: "set_number", Target: "write_bps"}, {Op: "touch"}}},
		{Kind: "processes", Actions: []JobMonitoringAggregationAction{{Op: "set_number", Target: "processes"}, {Op: "touch"}}},
		{Kind: "allocated_cpu", Actions: []JobMonitoringAggregationAction{{Op: "set_allocated_cpu", Source: "cluster_ext_slurm_job_cpus_requested", Accuracy: "job"}, {Op: "touch"}}},
		{Kind: "allocated_memory", Actions: []JobMonitoringAggregationAction{{Op: "set_allocated_memory"}, {Op: "touch"}}},
		{Kind: "allocated_gpu", Actions: []JobMonitoringAggregationAction{{Op: "set_pointer", Target: "allocated_gpu"}, {Op: "touch"}}},
		{Kind: "gpu_memory", Actions: []JobMonitoringAggregationAction{{Op: "set_number", Target: "gpu_memory"}, {Op: "touch"}}},
		{Kind: "gpu_process_memory", Actions: []JobMonitoringAggregationAction{{Op: "set_number_if_zero", Target: "gpu_memory"}, {Op: "touch"}}},
		{Kind: "gpu_processes", Actions: []JobMonitoringAggregationAction{{Op: "set_number", Target: "gpu_processes"}, {Op: "touch"}}},
		{Kind: "submit_time", Actions: []JobMonitoringAggregationAction{{Op: "set_time", Target: "submit_time"}, {Op: "touch"}}},
		{Kind: "start_time", Actions: []JobMonitoringAggregationAction{{Op: "set_time", Target: "start_time"}, {Op: "touch"}}},
		{Kind: "elapsed_seconds", Actions: []JobMonitoringAggregationAction{{Op: "set_float_pointer", Target: "elapsed_seconds"}, {Op: "touch"}}},
		{Kind: "queue_seconds", Actions: []JobMonitoringAggregationAction{{Op: "set_float_pointer", Target: "queue_seconds"}, {Op: "touch"}}},
		{Kind: "time_limit_seconds", Actions: []JobMonitoringAggregationAction{{Op: "set_float_pointer", Target: "time_limit_seconds"}, {Op: "touch"}}},
		{Kind: "time_left_seconds", Actions: []JobMonitoringAggregationAction{{Op: "set_float_pointer", Target: "time_left_seconds"}, {Op: "touch"}}},
		{Kind: "cluster_info", Actions: fallbackInfoAggregationActions(false, "cluster_ext_slurm")},
		{Kind: "cluster_state", Actions: fallbackInfoAggregationActions(false, "cluster_ext_slurm")},
		{Kind: "hpc_info", Actions: fallbackInfoAggregationActions(true, "")},
		{Kind: "slurm_info", Actions: fallbackInfoAggregationActions(true, "")},
		{Kind: "program_info", Actions: fallbackInfoAggregationActions(true, "node_ext_slurm_program")},
		{Kind: "gpu_info", Actions: fallbackInfoAggregationActions(true, "node_ext_gpu")},
	}
}

func fallbackInfoAggregationActions(includeInstanceNode bool, source string) []JobMonitoringAggregationAction {
	actions := []JobMonitoringAggregationAction{
		{Op: "collect_label", Target: "nodes", Label: "$node_label"},
		{Op: "collect_label", Target: "roles", Label: "$role_label"},
		{Op: "set_string_if_empty", Target: "partition", Label: "partition"},
		{Op: "set_job_name_if_empty"},
		{Op: "set_string", Target: "state", Label: "state"},
		{Op: "collect_label", Target: "programs", Label: "program"},
		{Op: "collect_gpu_device"},
		{Op: "collect_gpu_indexes"},
		{Op: "collect_label", Target: "gpu_process_names", Label: "process"},
		{Op: "collect_label", Target: "sources", Label: "source"},
		{Op: "touch"},
		{Op: "update_observed_at"},
	}
	if includeInstanceNode {
		actions = append(actions, JobMonitoringAggregationAction{Op: "collect_instance_hostname", Target: "nodes"})
	}
	if source != "" {
		actions = append(actions, JobMonitoringAggregationAction{Op: "add_source", Value: source})
	}
	return actions
}

func parseJobMonitoringColumns(raw any) []JobMonitoringColumn {
	defaults := defaultJobMonitoringColumns()
	if len(defaults) > 0 {
		items, ok := raw.([]any)
		if !ok || len(items) == 0 {
			return defaults
		}
		byKey := map[string]JobMonitoringColumn{}
		for _, item := range defaults {
			byKey[item.Key] = item
		}
		columns := make([]JobMonitoringColumn, 0, len(items))
		for _, rawItem := range items {
			item, ok := rawItem.(map[string]any)
			if !ok {
				continue
			}
			key := configText(item, "key")
			if key == "" {
				continue
			}
			column, ok := byKey[key]
			if !ok {
				continue
			}
			if title := configText(item, "title"); title != "" {
				column.Title = title
			}
			column.Enabled = configBool(item, "enabled", true)
			if tooltip := configText(item, "tooltip_template"); tooltip != "" {
				column.TooltipTemplate = tooltip
			}
			if variables := parseJobMonitoringTooltipVariables(item["tooltip_variables"], key); len(variables) > 0 {
				column.TooltipVariables = variables
			}
			columns = append(columns, column)
		}
		if len(columns) > 0 {
			return columns
		}
		return defaults
	}
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return defaults
	}
	columns := make([]JobMonitoringColumn, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		key := configText(item, "key")
		if key == "" {
			continue
		}
		title := configText(item, "title")
		if title == "" {
			title = defaultJobMonitoringColumnTitle(key)
		}
		columns = append(columns, JobMonitoringColumn{
			Key:              key,
			Title:            title,
			Enabled:          configBool(item, "enabled", true),
			TooltipTemplate:  defaultString(configText(item, "tooltip_template"), defaultJobMonitoringColumnTooltip(key)),
			TooltipVariables: parseJobMonitoringTooltipVariables(item["tooltip_variables"], key),
		})
	}
	if len(columns) == 0 {
		return defaults
	}
	return columns
}

func defaultJobMonitoringColumns() []JobMonitoringColumn {
	var variables []models.PlatformVariable
	if err := database.DB.Where("enabled = ? AND source_type = ? AND config->>'display_section' = ?", true, "job_monitoring", "job_table").
		Order("(config->>'display_order')::int ASC, priority ASC, id ASC").
		Find(&variables).Error; err == nil && len(variables) > 0 {
		columns := make([]JobMonitoringColumn, 0, len(variables))
		for _, variable := range variables {
			field := configString(variable.Config, "field", "")
			if field == "" {
				continue
			}
			columns = append(columns, JobMonitoringColumn{
				Key:              field,
				Title:            defaultString(variable.Name, field),
				Enabled:          configBool(variable.Config, "display_enabled", true),
				TooltipTemplate:  configString(variable.Config, "tooltip_template", ""),
				TooltipVariables: jobTooltipVariablesFromConfig(variable.Config["tooltip_variables"]),
			})
		}
		if len(columns) > 0 {
			return columns
		}
	}
	keys := []string{
		"job_id", "user", "job_name", "state", "health", "nodes", "programs", "partition", "roles",
		"submit_time", "start_time", "elapsed_seconds", "queue_seconds", "time_left_seconds",
		"cpu", "allocated_cpu", "cpu_usage_percent", "memory", "read_bps", "write_bps", "processes",
		"allocated_gpu", "gpu_usage_percent", "gpu_memory", "gpu_processes", "gpu_identity", "observed_at",
	}
	columns := make([]JobMonitoringColumn, 0, len(keys))
	for _, key := range keys {
		columns = append(columns, JobMonitoringColumn{
			Key:              key,
			Title:            defaultJobMonitoringColumnTitle(key),
			Enabled:          true,
			TooltipTemplate:  defaultJobMonitoringColumnTooltip(key),
			TooltipVariables: defaultJobMonitoringTooltipVariables(key),
		})
	}
	return columns
}

func jobTooltipVariablesFromConfig(raw any) []JobMonitoringTooltipVariable {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	variables := make([]JobMonitoringTooltipVariable, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		name := configText(item, "name")
		source := configText(item, "source")
		if name == "" || source == "" {
			continue
		}
		variables = append(variables, JobMonitoringTooltipVariable{
			Name:   name,
			Title:  configText(item, "title"),
			Source: source,
			Format: configText(item, "format"),
			Join:   defaultString(configText(item, "join"), ", "),
		})
	}
	return variables
}

func parseJobMonitoringTooltipVariables(raw any, columnKey string) []JobMonitoringTooltipVariable {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return defaultJobMonitoringTooltipVariables(columnKey)
	}
	variables := make([]JobMonitoringTooltipVariable, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		name := configText(item, "name")
		source := configText(item, "source")
		if name == "" || source == "" {
			continue
		}
		variables = append(variables, JobMonitoringTooltipVariable{
			Name:   name,
			Title:  configText(item, "title"),
			Source: source,
			Format: configText(item, "format"),
			Join:   defaultString(configText(item, "join"), ", "),
		})
	}
	if len(variables) == 0 {
		return defaultJobMonitoringTooltipVariables(columnKey)
	}
	return variables
}

func defaultJobMonitoringColumnTitle(key string) string {
	titles := map[string]string{
		"job_id":             "Job ID",
		"user":               "用户",
		"job_name":           "名称",
		"state":              "状态",
		"health":             "健康",
		"nodes":              "节点",
		"programs":           "程序",
		"partition":          "分区",
		"roles":              "节点类型",
		"submit_time":        "提交时间",
		"start_time":         "开始时间",
		"elapsed_seconds":    "运行时长",
		"queue_seconds":      "排队时长",
		"time_limit_seconds": "时间限制",
		"time_left_seconds":  "剩余时间",
		"cpu":                "CPU 使用核数",
		"allocated_cpu":      "申请核数",
		"cpu_usage_percent":  "CPU 利用率",
		"memory":             "作业内存",
		"read_bps":           "读取",
		"write_bps":          "写入",
		"processes":          "进程",
		"allocated_gpu":      "申请 GPU",
		"gpu_usage_percent":  "GPU 利用率",
		"gpu_memory":         "GPU 显存",
		"gpu_processes":      "GPU 进程",
		"gpu_identity":       "GPU 序号",
		"observed_at":        "观测时间",
	}
	if title := titles[key]; title != "" {
		return title
	}
	return key
}

func defaultJobMonitoringColumnTooltip(key string) string {
	tooltips := map[string]string{
		"user":          "{{value}}",
		"job_name":      "{{value}}",
		"health":        "{{message}}",
		"nodes":         "{{items}}",
		"programs":      "{{items}}",
		"partition":     "{{value}}",
		"roles":         "{{items}}",
		"allocated_cpu": "{{help}}",
		"gpu_identity":  "{{items}}",
	}
	return tooltips[key]
}

func defaultJobMonitoringTooltipVariables(key string) []JobMonitoringTooltipVariable {
	variables := map[string][]JobMonitoringTooltipVariable{
		"user":          {{Name: "value", Title: "用户", Source: "user"}},
		"job_name":      {{Name: "value", Title: "作业名称", Source: "job_name"}},
		"health":        {{Name: "message", Title: "健康说明", Source: "health_message"}},
		"nodes":         {{Name: "items", Title: "完整节点列表", Source: "nodes", Format: "list", Join: ", "}},
		"programs":      {{Name: "items", Title: "完整程序列表", Source: "programs", Format: "list", Join: ", "}},
		"partition":     {{Name: "value", Title: "分区", Source: "partition"}},
		"roles":         {{Name: "items", Title: "完整节点类型列表", Source: "roles", Format: "list", Join: ", "}},
		"submit_time":   {{Name: "value", Title: "提交时间", Source: "submit_time", Format: "time"}},
		"start_time":    {{Name: "value", Title: "开始时间", Source: "start_time", Format: "time"}},
		"allocated_cpu": {{Name: "help", Title: "申请核数说明", Source: "allocation_help"}},
		"gpu_identity":  {{Name: "items", Title: "GPU 序号或 UUID", Source: "gpu_identity", Format: "list", Join: ", "}},
	}
	return variables[key]
}

func defaultJobMonitoringDerivedFields() []JobMonitoringDerivedField {
	var variables []models.PlatformVariable
	if err := database.DB.Where("enabled = ? AND source_type = ? AND config->>'derived_field' = ?", true, "job_monitoring", "true").
		Order("priority ASC, id ASC").
		Find(&variables).Error; err == nil && len(variables) > 0 {
		fields := make([]JobMonitoringDerivedField, 0, len(variables))
		for _, variable := range variables {
			field := configString(variable.Config, "field", "")
			if field == "" {
				continue
			}
			fields = append(fields, JobMonitoringDerivedField{
				Key:          field,
				Title:        variable.Name,
				Type:         defaultString(configString(variable.Config, "derived_type", ""), "template"),
				Template:     configString(variable.Config, "template", ""),
				DefaultValue: configString(variable.Config, "default_value", ""),
				Rules:        parseJobMonitoringDerivedRules(variable.Config["rules"]),
			})
		}
		if len(fields) > 0 {
			return fields
		}
	}
	return []JobMonitoringDerivedField{
		{
			Key:          "health",
			Title:        "作业健康状态",
			Type:         "condition",
			DefaultValue: "normal",
			Rules: []JobMonitoringDerivedRule{
				{Field: "allocated_cpu", Operator: "missing", Result: "unknown"},
				{Field: "allocated_cpu", Operator: "lte", Value: "0", Result: "unknown"},
				{Field: "cpu_usage_percent", Operator: "lt", Value: "$idle_cpu_usage_percent", Result: "idle"},
				{Field: "cpu_usage_percent", Operator: "gt", Value: "$overloaded_cpu_usage_percent", Result: "overloaded"},
			},
		},
		{
			Key:          "health_message",
			Title:        "作业健康说明",
			Type:         "condition",
			DefaultValue: "实际 {{cpu|cores}} / 申请 {{allocated_cpu|cores}}，约 {{cpu_usage_percent|percent}}",
			Rules: []JobMonitoringDerivedRule{
				{Field: "allocated_cpu", Operator: "missing", Template: "缺少 Job 级申请 CPU，无法判断闲置或超额运行"},
				{Field: "allocated_cpu", Operator: "lte", Value: "0", Template: "缺少 Job 级申请 CPU，无法判断闲置或超额运行"},
				{Field: "cpu_usage_percent", Operator: "lt", Value: "$idle_cpu_usage_percent", Template: "CPU 使用低于申请量的 {{idle_cpu_usage_percent|percent}}；实际 {{cpu|cores}} / 申请 {{allocated_cpu|cores}}，约 {{cpu_usage_percent|percent}}"},
				{Field: "cpu_usage_percent", Operator: "gt", Value: "$overloaded_cpu_usage_percent", Template: "CPU 使用高于申请量的 {{overloaded_cpu_usage_percent|percent}}，疑似超额运行或节点负载过高；实际 {{cpu|cores}} / 申请 {{allocated_cpu|cores}}，约 {{cpu_usage_percent|percent}}"},
			},
		},
		{
			Key:      "allocation_help",
			Title:    "申请量来源说明",
			Type:     "template",
			Template: "来自 Job 级 Slurm 申请 CPU 指标。",
			Rules: []JobMonitoringDerivedRule{
				{Field: "allocation_accuracy", Operator: "eq", Value: "none", Template: "缺少 Slurm 申请量指标。"},
			},
		},
	}
}

func defaultJobMonitoringQueries() []JobMonitoringQuery {
	if variables := jobMonitoringQueryVariables(); len(variables) > 0 {
		queries := make([]JobMonitoringQuery, 0, len(variables))
		for _, variable := range variables {
			queries = append(queries, JobMonitoringQuery{
				Kind:        variable.Kind,
				VariableKey: variable.VariableKey,
				Title:       variable.Title,
				Query:       variable.Query,
				Enabled:     true,
				Description: variable.Description,
			})
		}
		return queries
	}
	return []JobMonitoringQuery{
		{Kind: "cluster_info", Title: "Slurm 作业信息", Enabled: true, Description: "补充 Job 名称、用户、状态、分区", Query: `max by (job_id,job_name,user,state,partition,reason) (cluster_ext_slurm_job_info{$unified_selector})`},
		{Kind: "cluster_state", Title: "Slurm 作业状态", Enabled: true, Description: "补充调度状态", Query: `max by (job_id,user,state,partition) (cluster_ext_slurm_job_state{$unified_selector})`},
		{Kind: "allocated_cpu", Title: "申请 CPU", Enabled: true, Description: "Job 级申请核数", Query: `max by (job_id) (cluster_ext_slurm_job_cpus_requested{$unified_selector})`},
		{Kind: "allocated_memory", Title: "申请内存", Enabled: true, Description: "Job 级申请内存，单位转换为 bytes", Query: `max by (job_id) (cluster_ext_slurm_job_memory_requested_megabytes{$unified_selector}) * 1024 * 1024`},
		{Kind: "allocated_gpu", Title: "申请 GPU", Enabled: true, Description: "Job 级申请 GPU 数", Query: `max by (job_id) (cluster_ext_slurm_job_gpus_requested{$unified_selector})`},
		{Kind: "submit_time", Title: "提交时间", Enabled: true, Description: "Job 提交时间戳，Unix 秒", Query: `max by (job_id) (cluster_ext_slurm_job_submit_timestamp_seconds{$unified_selector})`},
		{Kind: "start_time", Title: "开始时间", Enabled: true, Description: "Job 开始时间戳，Unix 秒", Query: `max by (job_id) (cluster_ext_slurm_job_start_timestamp_seconds{$unified_selector})`},
		{Kind: "elapsed_seconds", Title: "运行时长", Enabled: true, Description: "Job 已运行秒数", Query: `max by (job_id) (cluster_ext_slurm_job_elapsed_seconds{$unified_selector})`},
		{Kind: "queue_seconds", Title: "排队时长", Enabled: true, Description: "Job 排队秒数", Query: `max by (job_id) (cluster_ext_slurm_job_queue_duration_seconds{$unified_selector})`},
		{Kind: "time_limit_seconds", Title: "时间限制", Enabled: true, Description: "Job 时间限制秒数", Query: `max by (job_id) (cluster_ext_slurm_job_time_limit_seconds{$unified_selector})`},
		{Kind: "time_left_seconds", Title: "剩余时间", Enabled: true, Description: "Job 剩余运行秒数", Query: `max by (job_id) (cluster_ext_slurm_job_time_left_seconds{$unified_selector})`},
		{Kind: "cpu", Title: "实际 CPU 使用核数", Enabled: true, Description: "节点 exporter 采集的 Job CPU seconds rate", Query: `sum by (job_id) (rate(node_ext_slurm_job_cpu_seconds_total{$unified_node_selector}[$rate_window]))`},
		{Kind: "memory_rss", Title: "RSS 内存", Enabled: true, Description: "进程 RSS 内存兜底值", Query: `sum by (job_id) (node_ext_slurm_job_memory_rss_bytes{$unified_node_selector})`},
		{Kind: "memory_cgroup", Title: "Cgroup 当前内存", Enabled: true, Description: "优先作为作业内存使用量", Query: `sum by (job_id) (node_ext_slurm_job_cgroup_memory_current_bytes{$unified_node_selector})`},
		{Kind: "read", Title: "读取速率", Enabled: true, Query: `sum by (job_id) (rate(node_ext_slurm_job_read_bytes_total{$unified_node_selector}[$rate_window]))`},
		{Kind: "write", Title: "写入速率", Enabled: true, Query: `sum by (job_id) (rate(node_ext_slurm_job_write_bytes_total{$unified_node_selector}[$rate_window]))`},
		{Kind: "processes", Title: "进程数", Enabled: true, Query: `sum by (job_id) (node_ext_slurm_job_processes{$unified_node_selector})`},
		{Kind: "gpu_memory", Title: "GPU 显存", Enabled: true, Query: `sum by (job_id) (node_ext_slurm_job_gpu_memory_used_bytes{$unified_node_selector})`},
		{Kind: "gpu_processes", Title: "GPU 进程", Enabled: true, Query: `sum by (job_id) (node_ext_slurm_job_gpu_processes{$unified_node_selector})`},
		{Kind: "gpu_process_memory", Title: "GPU 进程显存兜底", Enabled: true, Query: `sum by (job_id) (node_ext_gpu_process_memory_used_bytes{$unified_node_selector})`},
		{Kind: "gpu_info", Title: "GPU 分配信息", Enabled: true, Description: "补充 GPU UUID、序号和进程名", Query: `max by (job_id,user,uuid,process,instance,cuda_visible_devices,slurm_step_gpus,slurm_job_gpus) (node_ext_slurm_job_gpu_allocation_info{$unified_node_selector})`},
		{Kind: "program_info", Title: "程序信息", Enabled: true, Query: `max by (job_id,user,state,program) (node_ext_slurm_program_job_info{$unified_node_selector})`},
		{Kind: "cpu", Title: "HPC CPU 兼容", Enabled: true, Query: `sum by ($job_id_label) (rate(hpc_job_cpu_seconds_total{$hpc_selector}[$rate_window]))`},
		{Kind: "memory_rss", Title: "HPC RSS 内存兼容", Enabled: true, Query: `sum by ($job_id_label) (hpc_job_memory_rss_bytes{$hpc_selector})`},
		{Kind: "read", Title: "HPC 读取兼容", Enabled: true, Query: `sum by ($job_id_label) (rate(hpc_job_io_read_bytes_total{$hpc_selector}[$rate_window]))`},
		{Kind: "write", Title: "HPC 写入兼容", Enabled: true, Query: `sum by ($job_id_label) (rate(hpc_job_io_write_bytes_total{$hpc_selector}[$rate_window]))`},
		{Kind: "processes", Title: "HPC 进程数兼容", Enabled: true, Query: `sum by ($job_id_label) (hpc_job_processes{$hpc_selector})`},
		{Kind: "hpc_info", Title: "HPC 标签信息兼容", Enabled: true, Query: `max by ($job_id_label,$user_label,$node_label,$role_label) (hpc_job_processes{$hpc_selector})`},
		{Kind: "slurm_info", Title: "旧 Slurm 程序信息兼容", Enabled: true, Query: `max by ($job_id_label,$user_label,$node_label,$role_label,jobname,state,program,source) (slurm_real_program_local_job_info{$hpc_selector})`},
	}
}

func normalizePromQLForJobQuery(query string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(query)), " ")
}

func defaultJobMonitoringQueryTitle(kind string) string {
	for _, item := range defaultJobMonitoringQueries() {
		if item.Kind == kind && item.Title != "" {
			return item.Title
		}
	}
	return kind
}

func jobMonitoringTemplateConfig(cluster models.Cluster) models.JSONB {
	var nodes []models.Node
	_ = database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Preload("Template").
		Where("metric_template_bindings.enabled = ?", true).
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_templates.enabled = ? AND metric_templates.type = ?", true, "job_panel").
		Order("metric_template_bindings.priority ASC, metric_template_bindings.id ASC").
		Find(&bindings).Error; err != nil {
		return models.JSONB{}
	}
	for _, binding := range bindings {
		if metricTemplateBindingMatches(binding, cluster, nodes) {
			return binding.Template.Config
		}
	}
	return models.JSONB{}
}

func applyJobAllocation(item *JobMonitoringItem) {
	if item.AllocatedCPU != nil {
		item.AllocationSource = defaultString(item.AllocationSource, "cluster_ext_slurm_job_cpus_requested")
		item.AllocationAccuracy = defaultString(item.AllocationAccuracy, "job")
		if *item.AllocatedCPU > 0 {
			usage := item.CPU / *item.AllocatedCPU * 100
			item.CPUUsagePercent = &usage
		}
		return
	}
	item.AllocationSource = "none"
	item.AllocationAccuracy = "none"
	item.MemoryLimitSet = item.AllocatedMemory != nil && *item.AllocatedMemory > 0
}

func applyJobDerivedFields(item *JobMonitoringItem, view JobMonitoringViewConfig) {
	fields := view.DerivedFields
	if len(fields) == 0 {
		fields = defaultJobMonitoringDerivedFields()
	}
	for _, field := range fields {
		value := evaluateJobDerivedField(item, view, field)
		if value == "" {
			continue
		}
		setJobDerivedField(item, field.Key, value)
	}
	if item.Health == "" {
		item.Health = "normal"
	}
	if item.HealthMessage == "" {
		item.HealthMessage = "资源使用正常"
	}
	if item.AllocationHelp == "" {
		item.AllocationHelp = defaultJobAllocationHelp(item.AllocationAccuracy)
	}
}

func evaluateJobDerivedField(item *JobMonitoringItem, view JobMonitoringViewConfig, field JobMonitoringDerivedField) string {
	for _, rule := range field.Rules {
		if jobDerivedRuleMatches(item, view, rule) {
			if rule.Template != "" {
				return renderJobDerivedTemplate(rule.Template, item, view)
			}
			if rule.Result != "" {
				return renderJobDerivedTemplate(rule.Result, item, view)
			}
		}
	}
	if field.Template != "" {
		return renderJobDerivedTemplate(field.Template, item, view)
	}
	return renderJobDerivedTemplate(field.DefaultValue, item, view)
}

func jobDerivedRuleMatches(item *JobMonitoringItem, view JobMonitoringViewConfig, rule JobMonitoringDerivedRule) bool {
	if rule.Field == "" || rule.Operator == "" {
		return false
	}
	value, exists := jobDerivedFieldValue(item, view, rule.Field)
	switch strings.ToLower(rule.Operator) {
	case "missing":
		return !exists || strings.TrimSpace(value) == ""
	case "present":
		return exists && strings.TrimSpace(value) != ""
	case "eq":
		return strings.EqualFold(value, resolveJobDerivedRuleValue(rule.Value, view))
	case "ne":
		return !strings.EqualFold(value, resolveJobDerivedRuleValue(rule.Value, view))
	case "lt", "lte", "gt", "gte":
		left, ok := jobDerivedFieldNumber(item, view, rule.Field)
		if !ok {
			return false
		}
		right, err := strconv.ParseFloat(resolveJobDerivedRuleValue(rule.Value, view), 64)
		if err != nil {
			return false
		}
		switch strings.ToLower(rule.Operator) {
		case "lt":
			return left < right
		case "lte":
			return left <= right
		case "gt":
			return left > right
		case "gte":
			return left >= right
		}
	}
	return false
}

func resolveJobDerivedRuleValue(value string, view JobMonitoringViewConfig) string {
	switch strings.TrimSpace(value) {
	case "$idle_cpu_usage_percent":
		return strconv.FormatFloat(view.IdleCPUUsagePercent, 'f', -1, 64)
	case "$overloaded_cpu_usage_percent":
		return strconv.FormatFloat(view.OverloadedCPUUsagePercent, 'f', -1, 64)
	default:
		return value
	}
}

func setJobDerivedField(item *JobMonitoringItem, key string, value string) {
	switch key {
	case "health":
		item.Health = value
	case "health_message":
		item.HealthMessage = value
	case "allocation_help":
		item.AllocationHelp = value
	}
}

func renderJobDerivedTemplate(template string, item *JobMonitoringItem, view JobMonitoringViewConfig) string {
	return jobTemplateVariablePattern.ReplaceAllStringFunc(template, func(match string) string {
		name := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(match, "{{"), "}}"))
		value, _ := jobDerivedFormattedValue(item, view, name)
		return value
	})
}

func jobDerivedFormattedValue(item *JobMonitoringItem, view JobMonitoringViewConfig, raw string) (string, bool) {
	parts := strings.SplitN(raw, "|", 2)
	key := strings.TrimSpace(parts[0])
	format := ""
	if len(parts) == 2 {
		format = strings.TrimSpace(parts[1])
	}
	value, ok := jobDerivedFieldValue(item, view, key)
	if !ok {
		return "-", false
	}
	number, numeric := jobDerivedFieldNumber(item, view, key)
	if numeric {
		switch format {
		case "cores":
			return fmt.Sprintf("%.1f cores", number), true
		case "percent":
			return fmt.Sprintf("%.1f%%", number), true
		case "bytes":
			return formatBytesForDisplay(number), true
		case "duration":
			return formatDurationForDisplay(number), true
		case "time":
			t := unixSecondsTime(number)
			return formatJobTimeValue(t), t != nil
		}
	}
	return value, true
}

func jobDerivedFieldValue(item *JobMonitoringItem, view JobMonitoringViewConfig, key string) (string, bool) {
	switch key {
	case "job_id":
		return item.JobID, item.JobID != ""
	case "user":
		return item.User, item.User != ""
	case "job_name":
		return item.JobName, item.JobName != ""
	case "state":
		return item.State, item.State != ""
	case "partition":
		return item.Partition, item.Partition != ""
	case "allocation_accuracy":
		return item.AllocationAccuracy, item.AllocationAccuracy != ""
	case "allocation_help":
		return defaultString(item.AllocationHelp, defaultJobAllocationHelp(item.AllocationAccuracy)), true
	case "health":
		return item.Health, item.Health != ""
	case "health_message":
		return item.HealthMessage, item.HealthMessage != ""
	case "idle_cpu_usage_percent":
		return strconv.FormatFloat(view.IdleCPUUsagePercent, 'f', -1, 64), true
	case "overloaded_cpu_usage_percent":
		return strconv.FormatFloat(view.OverloadedCPUUsagePercent, 'f', -1, 64), true
	case "nodes":
		return strings.Join(item.Nodes, ", "), len(item.Nodes) > 0
	case "roles":
		return strings.Join(item.Roles, ", "), len(item.Roles) > 0
	case "programs":
		return strings.Join(item.Programs, ", "), len(item.Programs) > 0
	case "gpu_identity":
		if len(item.GPUIndexes) > 0 {
			return strings.Join(item.GPUIndexes, ", "), true
		}
		return strings.Join(item.GPUUUIDs, ", "), len(item.GPUUUIDs) > 0
	case "submit_time":
		return formatJobTimeValue(item.SubmitTime), item.SubmitTime != nil
	case "start_time":
		return formatJobTimeValue(item.StartTime), item.StartTime != nil
	default:
		if number, ok := jobDerivedFieldNumber(item, view, key); ok {
			return strconv.FormatFloat(number, 'f', -1, 64), true
		}
	}
	return "", false
}

func jobDerivedFieldNumber(item *JobMonitoringItem, view JobMonitoringViewConfig, key string) (float64, bool) {
	switch key {
	case "cpu":
		return item.CPU, true
	case "allocated_cpu":
		if item.AllocatedCPU == nil {
			return 0, false
		}
		return *item.AllocatedCPU, true
	case "cpu_usage_percent":
		if item.CPUUsagePercent == nil {
			return 0, false
		}
		return *item.CPUUsagePercent, true
	case "memory":
		return item.Memory, true
	case "read_bps":
		return item.ReadBPS, true
	case "write_bps":
		return item.WriteBPS, true
	case "processes":
		return item.Processes, true
	case "allocated_gpu":
		if item.AllocatedGPU == nil {
			return 0, false
		}
		return *item.AllocatedGPU, true
	case "gpu_memory":
		return item.GPUMemory, true
	case "gpu_processes":
		return item.GPUProcesses, true
	case "gpu_usage_percent":
		if item.GPUUsagePercent == nil {
			return 0, false
		}
		return *item.GPUUsagePercent, true
	case "submit_time":
		if item.SubmitTime == nil {
			return 0, false
		}
		return float64(item.SubmitTime.Unix()), true
	case "start_time":
		if item.StartTime == nil {
			return 0, false
		}
		return float64(item.StartTime.Unix()), true
	case "elapsed_seconds":
		if item.ElapsedSeconds == nil {
			return 0, false
		}
		return *item.ElapsedSeconds, true
	case "queue_seconds":
		if item.QueueSeconds == nil {
			return 0, false
		}
		return *item.QueueSeconds, true
	case "time_limit_seconds":
		if item.TimeLimitSeconds == nil {
			return 0, false
		}
		return *item.TimeLimitSeconds, true
	case "time_left_seconds":
		if item.TimeLeftSeconds == nil {
			return 0, false
		}
		return *item.TimeLeftSeconds, true
	case "idle_cpu_usage_percent":
		return view.IdleCPUUsagePercent, true
	case "overloaded_cpu_usage_percent":
		return view.OverloadedCPUUsagePercent, true
	default:
		return 0, false
	}
}

func defaultJobAllocationHelp(accuracy string) string {
	if accuracy == "job" {
		return "来自 Job 级 Slurm 申请 CPU 指标。"
	}
	return "缺少 Slurm 申请量指标。"
}

func formatBytesForDisplay(value float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	size := value
	unit := 0
	for size >= 1024 && unit < len(units)-1 {
		size /= 1024
		unit++
	}
	return fmt.Sprintf("%.1f %s", size, units[unit])
}

func formatDurationForDisplay(value float64) string {
	if value < 0 || !isFiniteFloat(value) {
		return "-"
	}
	seconds := int64(value + 0.5)
	days := seconds / 86400
	seconds %= 86400
	hours := seconds / 3600
	seconds %= 3600
	minutes := seconds / 60
	seconds %= 60
	if days > 0 {
		return fmt.Sprintf("%dd %02d:%02d:%02d", days, hours, minutes, seconds)
	}
	return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds)
}

func formatJobTimeValue(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.Format(time.RFC3339)
}

func unixSecondsTime(value float64) *time.Time {
	if value <= 0 || !isFiniteFloat(value) {
		return nil
	}
	seconds := int64(value)
	nanos := int64((value - float64(seconds)) * 1e9)
	t := time.Unix(seconds, nanos).UTC()
	return &t
}

func finitePointer(value float64) *float64 {
	if !isFiniteFloat(value) {
		return nil
	}
	return &value
}

func isFiniteFloat(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func averageGPUUtilization(values map[string]float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	var sum float64
	var count float64
	for _, value := range values {
		sum += value
		count++
	}
	if count <= 0 {
		return nil
	}
	average := sum / count
	return &average
}

func jobMetricUserUsable(kind string, sample PrometheusQueryResult) bool {
	if kind != "cluster_info" && kind != "cluster_state" {
		return true
	}
	return jobSchedulerInfoUsable(kind, sample)
}

func jobSchedulerInfoUsable(kind string, sample PrometheusQueryResult) bool {
	if kind != "cluster_info" && kind != "cluster_state" {
		return true
	}
	return validSlurmJobState(sample.Metric["state"])
}

func validSlurmJobState(value string) bool {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "BOOT_FAIL", "CANCELLED", "COMPLETED", "CONFIGURING", "COMPLETING", "DEADLINE", "FAILED", "NODE_FAIL", "OUT_OF_MEMORY", "PENDING", "PREEMPTED", "REQUEUED", "RESIZING", "REVOKED", "RUNNING", "SIGNALING", "SPECIAL_EXIT", "STAGE_OUT", "STOPPED", "SUSPENDED", "TIMEOUT":
		return true
	default:
		return false
	}
}

func jobNodeRoles(clusterID uint) map[string]string {
	var nodes []models.Node
	if err := database.DB.Select("hostname", "role").Where("cluster_id = ?", clusterID).Find(&nodes).Error; err != nil {
		return map[string]string{}
	}
	roles := make(map[string]string, len(nodes))
	for _, node := range nodes {
		hostname := strings.TrimSpace(node.Hostname)
		role := strings.TrimSpace(node.Role)
		if hostname != "" && role != "" {
			roles[hostname] = role
		}
	}
	return roles
}

func jobRolesForNodes(nodes map[string]struct{}, nodeRoles map[string]string, fallback map[string]struct{}) []string {
	roles := map[string]struct{}{}
	for node := range nodes {
		if role := strings.TrimSpace(nodeRoles[node]); role != "" {
			roles[role] = struct{}{}
		}
	}
	if len(roles) == 0 {
		for role := range fallback {
			if isLikelyNodeRole(role) {
				roles[role] = struct{}{}
			}
		}
	}
	return sortedSet(roles)
}

func isLikelyNodeRole(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	switch {
	case strings.HasSuffix(value, "node"):
		return true
	case strings.Contains(value, "CPU-"), strings.Contains(value, "GPU-"):
		return true
	default:
		return false
	}
}

func classifyJobHealth(item *JobMonitoringItem, view JobMonitoringViewConfig) {
	idleThreshold := view.IdleCPUUsagePercent
	if idleThreshold <= 0 {
		idleThreshold = 10
	}
	overloadedThreshold := view.OverloadedCPUUsagePercent
	if overloadedThreshold <= 0 {
		overloadedThreshold = 120
	}
	item.Health = "normal"
	item.HealthMessage = "资源使用正常"
	if item.AllocatedCPU == nil || *item.AllocatedCPU <= 0 || item.CPUUsagePercent == nil {
		item.Health = "unknown"
		item.HealthMessage = "缺少 Job 级申请 CPU，无法判断闲置或超额运行"
		return
	}
	usageMessage := fmt.Sprintf("实际 %.1f cores / 申请 %.1f cores，约 %.1f%%", item.CPU, *item.AllocatedCPU, *item.CPUUsagePercent)
	if *item.CPUUsagePercent < idleThreshold {
		item.Health = "idle"
		item.HealthMessage = fmt.Sprintf("CPU 使用低于申请量的 %.1f%%；%s", idleThreshold, usageMessage)
		return
	}
	if *item.CPUUsagePercent > overloadedThreshold {
		item.Health = "overloaded"
		item.HealthMessage = fmt.Sprintf("CPU 使用高于申请量的 %.1f%%，疑似超额运行或节点负载过高；%s", overloadedThreshold, usageMessage)
		return
	}
	item.HealthMessage = usageMessage
}

func jobMetricSelector(clusterCode string, config jobMetricConfig, user string, node string) string {
	matchers := []string{`cluster="` + escapePrometheusLabelValue(clusterCode) + `"`}
	if user != "" {
		matchers = append(matchers, config.UserLabel+`="`+escapePrometheusLabelValue(user)+`"`)
	}
	if node != "" {
		matchers = append(matchers, config.NodeLabel+`="`+escapePrometheusLabelValue(node)+`"`)
	}
	return strings.Join(matchers, ",")
}

func unifiedExporterJobMetricSelector(clusterCode string, user string) string {
	matchers := []string{`site="` + escapePrometheusLabelValue(clusterCode) + `"`}
	if user != "" {
		matchers = append(matchers, `user="`+escapePrometheusLabelValue(user)+`"`)
	}
	return strings.Join(matchers, ",")
}

func unifiedExporterNodeJobMetricSelector(clusterCode string, user string, node string) string {
	matchers := []string{`site="` + escapePrometheusLabelValue(clusterCode) + `"`}
	if user != "" {
		matchers = append(matchers, `user="`+escapePrometheusLabelValue(user)+`"`)
	}
	if node != "" {
		matchers = append(matchers, `instance=~"`+escapePrometheusLabelValue(node)+`:.*"`)
	}
	return strings.Join(matchers, ",")
}

func renderJobMonitoringQuery(query string, clusterCode string, config jobMetricConfig, user string, node string) string {
	variables := map[string]string{
		"cluster":               clusterCode,
		"rate_window":           config.RateWindow,
		"job_id_label":          config.JobIDLabel,
		"user_label":            config.UserLabel,
		"node_label":            config.NodeLabel,
		"role_label":            config.RoleLabel,
		"hpc_selector":          jobMetricSelector(clusterCode, config, user, node),
		"unified_selector":      unifiedExporterJobMetricSelector(clusterCode, user),
		"unified_node_selector": unifiedExporterNodeJobMetricSelector(clusterCode, user, node),
	}
	if user != "" {
		variables["user"] = user
		variables["user_matcher"] = config.UserLabel + `="` + escapePrometheusLabelValue(user) + `"`
		variables["unified_user_matcher"] = `user="` + escapePrometheusLabelValue(user) + `"`
	} else {
		variables["user"] = ""
		variables["user_matcher"] = ""
		variables["unified_user_matcher"] = ""
	}
	if node != "" {
		variables["hostname"] = node
		variables["node"] = node
		variables["node_matcher"] = config.NodeLabel + `="` + escapePrometheusLabelValue(node) + `"`
		variables["unified_node_matcher"] = `instance=~"` + escapePrometheusLabelValue(node) + `:.*"`
	} else {
		variables["hostname"] = ""
		variables["node"] = ""
		variables["node_matcher"] = ""
		variables["unified_node_matcher"] = ""
	}
	return renderMetricQueryWithVariables(query, variables)
}

func queryGPUDeviceSnapshots(c *gin.Context, dataSource models.DataSource, clusterCode string, node string) map[string]gpuDeviceSnapshot {
	matchers := []string{`site="` + escapePrometheusLabelValue(clusterCode) + `"`}
	if node != "" {
		matchers = append(matchers, `instance=~"`+escapePrometheusLabelValue(node)+`:.*"`)
	}
	infoQuery := fmt.Sprintf("max by (instance,uuid,index) (node_ext_gpu_info{%s})", strings.Join(matchers, ","))
	infoResult, err := queryPrometheus(c.Request.Context(), dataSource, infoQuery)
	if err != nil {
		return map[string]gpuDeviceSnapshot{}
	}
	devices := map[string]gpuDeviceSnapshot{}
	for _, sample := range infoResult.Data.Result {
		uuid := strings.TrimSpace(sample.Metric["uuid"])
		index := strings.TrimSpace(sample.Metric["index"])
		if uuid != "" && index != "" {
			device := devices[uuid]
			device.index = index
			devices[uuid] = device
		}
	}
	utilQuery := fmt.Sprintf("max by (instance,uuid) (node_ext_gpu_utilization_ratio{%s} * 100)", strings.Join(matchers, ","))
	utilResult, err := queryPrometheus(c.Request.Context(), dataSource, utilQuery)
	if err != nil {
		return devices
	}
	for _, sample := range utilResult.Data.Result {
		uuid := strings.TrimSpace(sample.Metric["uuid"])
		if uuid == "" {
			continue
		}
		device := devices[uuid]
		device.utilization = prometheusSampleValue(sample)
		devices[uuid] = device
	}
	return devices
}

func collectGPUIndexes(target map[string]struct{}, values ...string) {
	for _, value := range values {
		for _, part := range strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == ';'
		}) {
			part = strings.TrimSpace(part)
			part = strings.TrimPrefix(part, "gpu:")
			if part == "" {
				continue
			}
			if _, err := strconv.Atoi(part); err == nil {
				target[part] = struct{}{}
			}
		}
	}
}

func escapePrometheusLabelValue(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	return value
}

func jobMonitoringCacheKey(clusterID uint, user string, node string, sortBy string, sortOrder string, page int, pageSize int, rateWindow string, querySignature string) string {
	parts := []string{
		fmt.Sprintf("ops:jobs:monitoring:v5:%d", clusterID),
		strings.ReplaceAll(user, ":", "_"),
		strings.ReplaceAll(node, ":", "_"),
		strings.ReplaceAll(sortBy, ":", "_"),
		strings.ReplaceAll(sortOrder, ":", "_"),
		strconv.Itoa(page),
		strconv.Itoa(pageSize),
		strings.ReplaceAll(rateWindow, ":", "_"),
		querySignature,
	}
	return strings.Join(parts, ":")
}

func jobMonitoringConfigSignature(queries []JobMonitoringQuery, derivedFields []JobMonitoringDerivedField) string {
	parts := make([]string, 0, len(queries)+len(derivedFields))
	for _, item := range queries {
		parts = append(parts, fmt.Sprintf("%s:%t:%s", item.Kind, item.Enabled, item.Query))
	}
	for _, item := range derivedFields {
		parts = append(parts, fmt.Sprintf("derived:%s:%s:%s:%s:%v", item.Key, item.Type, item.Template, item.DefaultValue, item.Rules))
	}
	return monitoringRangeQueryHash(strings.Join(parts, "|"))
}

func topJobs(items []JobMonitoringItem, sortBy string, limit int) []JobMonitoringItem {
	copied := sortJobs(items, sortBy, "desc")
	if limit > 0 && len(copied) > limit {
		copied = copied[:limit]
	}
	return copied
}

func sortJobs(items []JobMonitoringItem, sortBy string, sortOrder string) []JobMonitoringItem {
	copied := append([]JobMonitoringItem{}, items...)
	sort.SliceStable(copied, func(i, j int) bool {
		left := jobSortValue(copied[i], sortBy)
		right := jobSortValue(copied[j], sortBy)
		if left == right {
			return copied[i].JobID < copied[j].JobID
		}
		if sortOrder == "asc" {
			return left < right
		}
		return left > right
	})
	return copied
}

func pageJobs(items []JobMonitoringItem, page int, pageSize int) []JobMonitoringItem {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	start := (page - 1) * pageSize
	if start >= len(items) {
		return []JobMonitoringItem{}
	}
	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}
	return items[start:end]
}

func topPositiveJobs(items []JobMonitoringItem, sortBy string, limit int) []JobMonitoringItem {
	filtered := make([]JobMonitoringItem, 0, len(items))
	for _, item := range items {
		if jobSortValue(item, sortBy) > 0 {
			filtered = append(filtered, item)
		}
	}
	return topJobs(filtered, sortBy, limit)
}

func jobSortValue(item JobMonitoringItem, sortBy string) float64 {
	switch sortBy {
	case "cpu_usage":
		if item.CPUUsagePercent == nil {
			return -1
		}
		return *item.CPUUsagePercent
	case "allocated_cpu":
		if item.AllocatedCPU == nil {
			return -1
		}
		return *item.AllocatedCPU
	case "memory":
		return item.Memory
	case "allocated_memory":
		if item.AllocatedMemory == nil {
			return -1
		}
		return *item.AllocatedMemory
	case "read":
		return item.ReadBPS
	case "write":
		return item.WriteBPS
	case "io":
		return item.ReadBPS + item.WriteBPS
	case "processes":
		return item.Processes
	case "allocated_gpu":
		if item.AllocatedGPU == nil {
			return -1
		}
		return *item.AllocatedGPU
	case "gpu_memory":
		return item.GPUMemory
	case "gpu_processes":
		return item.GPUProcesses
	case "gpu_usage":
		if item.GPUUsagePercent == nil {
			return -1
		}
		return *item.GPUUsagePercent
	case "submit_time":
		if item.SubmitTime == nil {
			return -1
		}
		return float64(item.SubmitTime.Unix())
	case "start_time":
		if item.StartTime == nil {
			return -1
		}
		return float64(item.StartTime.Unix())
	case "elapsed_seconds":
		if item.ElapsedSeconds == nil {
			return -1
		}
		return *item.ElapsedSeconds
	case "queue_seconds":
		if item.QueueSeconds == nil {
			return -1
		}
		return *item.QueueSeconds
	case "time_limit_seconds":
		if item.TimeLimitSeconds == nil {
			return -1
		}
		return *item.TimeLimitSeconds
	case "time_left_seconds":
		if item.TimeLeftSeconds == nil {
			return -1
		}
		return *item.TimeLeftSeconds
	default:
		return item.CPU
	}
}

func configBool(config map[string]any, key string, fallback bool) bool {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(typed))
		if err != nil {
			return fallback
		}
		return parsed
	default:
		return fallback
	}
}

func configText(config map[string]any, key string) string {
	if config == nil {
		return ""
	}
	value, ok := config[key]
	if !ok || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func sortedSet(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func queryInt(c *gin.Context, key string, fallback int) int {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}
