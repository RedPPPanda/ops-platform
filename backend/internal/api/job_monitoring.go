package api

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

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
	Memory             float64    `json:"memory"`
	AllocatedMemory    *float64   `json:"allocated_memory,omitempty"`
	MemoryLimitSet     bool       `json:"memory_limit_set"`
	ReadBPS            float64    `json:"read_bps"`
	WriteBPS           float64    `json:"write_bps"`
	Processes          float64    `json:"processes"`
	AllocatedGPU       *float64   `json:"allocated_gpu,omitempty"`
	GPUMemory          float64    `json:"gpu_memory"`
	GPUProcesses       float64    `json:"gpu_processes"`
	GPUIndexes         []string   `json:"gpu_indexes"`
	GPUUUIDs           []string   `json:"gpu_uuids"`
	GPUProcessNames    []string   `json:"gpu_process_names"`
	Health             string     `json:"health"`
	HealthMessage      string     `json:"health_message"`
	ObservedAt         *time.Time `json:"observed_at"`
}

type JobMonitoringResponse struct {
	ClusterID  uint                 `json:"cluster_id"`
	Source     string               `json:"source"`
	CacheKey   string               `json:"cache_key"`
	CacheHit   bool                 `json:"cache_hit"`
	ObservedAt *time.Time           `json:"observed_at"`
	RateWindow string               `json:"rate_window"`
	Total      int                  `json:"total"`
	Page       int                  `json:"page"`
	PageSize   int                  `json:"page_size"`
	Summary    JobMonitoringSummary `json:"summary"`
	Items      []JobMonitoringItem  `json:"items"`
	TopCPU     []JobMonitoringItem  `json:"top_cpu"`
	TopMemory  []JobMonitoringItem  `json:"top_memory"`
	TopIO      []JobMonitoringItem  `json:"top_io"`
	TopGPU     []JobMonitoringItem  `json:"top_gpu"`
	Message    string               `json:"message"`
}

type jobMetricConfig struct {
	JobIDLabel string
	UserLabel  string
	NodeLabel  string
	RoleLabel  string
	RateWindow string
	CacheTTL   time.Duration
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
	touched  bool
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

	jobConfig := parseJobMetricConfig(config)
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

	cacheKey := jobMonitoringCacheKey(cluster.ID, user, node, sortBy, sortOrder, page, pageSize, jobConfig.RateWindow)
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
	selector := jobMetricSelector(cluster.Code, config, user, node)
	unifiedSelector := unifiedExporterJobMetricSelector(cluster.Code, user)
	unifiedNodeSelector := unifiedExporterNodeJobMetricSelector(cluster.Code, user, node)
	groups := map[string]*jobAggregation{}
	gpuDeviceIndexes := queryGPUDeviceIndexes(c, dataSource, cluster.Code, node)
	queries := []struct {
		kind  string
		query string
	}{
		{"cluster_info", fmt.Sprintf("max by (job_id,job_name,user,state,partition,reason) (cluster_ext_slurm_job_info{%s})", unifiedSelector)},
		{"cluster_state", fmt.Sprintf("max by (job_id,user,state,partition) (cluster_ext_slurm_job_state{%s})", unifiedSelector)},
		{"allocated_cpu", fmt.Sprintf("max by (job_id) (cluster_ext_slurm_job_cpus_requested{%s})", unifiedSelector)},
		{"allocated_memory", fmt.Sprintf("max by (job_id) (cluster_ext_slurm_job_memory_requested_megabytes{%s}) * 1024 * 1024", unifiedSelector)},
		{"allocated_gpu", fmt.Sprintf("max by (job_id) (cluster_ext_slurm_job_gpus_requested{%s})", unifiedSelector)},
		{"cpu", fmt.Sprintf("sum by (job_id) (rate(node_ext_slurm_job_cpu_seconds_total{%s}[%s]))", unifiedNodeSelector, config.RateWindow)},
		{"memory_rss", fmt.Sprintf("sum by (job_id) (node_ext_slurm_job_memory_rss_bytes{%s})", unifiedNodeSelector)},
		{"memory_cgroup", fmt.Sprintf("sum by (job_id) (node_ext_slurm_job_cgroup_memory_current_bytes{%s})", unifiedNodeSelector)},
		{"read", fmt.Sprintf("sum by (job_id) (rate(node_ext_slurm_job_read_bytes_total{%s}[%s]))", unifiedNodeSelector, config.RateWindow)},
		{"write", fmt.Sprintf("sum by (job_id) (rate(node_ext_slurm_job_write_bytes_total{%s}[%s]))", unifiedNodeSelector, config.RateWindow)},
		{"processes", fmt.Sprintf("sum by (job_id) (node_ext_slurm_job_processes{%s})", unifiedNodeSelector)},
		{"gpu_memory", fmt.Sprintf("sum by (job_id) (node_ext_slurm_job_gpu_memory_used_bytes{%s})", unifiedNodeSelector)},
		{"gpu_processes", fmt.Sprintf("sum by (job_id) (node_ext_slurm_job_gpu_processes{%s})", unifiedNodeSelector)},
		{"gpu_process_memory", fmt.Sprintf("sum by (job_id) (node_ext_gpu_process_memory_used_bytes{%s})", unifiedNodeSelector)},
		{"gpu_info", fmt.Sprintf("max by (job_id,user,uuid,process,instance,cuda_visible_devices,slurm_step_gpus,slurm_job_gpus) (node_ext_slurm_job_gpu_allocation_info{%s})", unifiedNodeSelector)},
		{"program_info", fmt.Sprintf("max by (job_id,user,state,program) (node_ext_slurm_program_job_info{%s})", unifiedNodeSelector)},
		{"cpu", fmt.Sprintf("sum by (%s) (rate(hpc_job_cpu_seconds_total{%s}[%s]))", config.JobIDLabel, selector, config.RateWindow)},
		{"memory_rss", fmt.Sprintf("sum by (%s) (hpc_job_memory_rss_bytes{%s})", config.JobIDLabel, selector)},
		{"read", fmt.Sprintf("sum by (%s) (rate(hpc_job_io_read_bytes_total{%s}[%s]))", config.JobIDLabel, selector, config.RateWindow)},
		{"write", fmt.Sprintf("sum by (%s) (rate(hpc_job_io_write_bytes_total{%s}[%s]))", config.JobIDLabel, selector, config.RateWindow)},
		{"processes", fmt.Sprintf("sum by (%s) (hpc_job_processes{%s})", config.JobIDLabel, selector)},
		{"hpc_info", fmt.Sprintf("max by (%s,%s,%s,%s) (hpc_job_processes{%s})", config.JobIDLabel, config.UserLabel, config.NodeLabel, config.RoleLabel, selector)},
		{"slurm_info", fmt.Sprintf("max by (%s,%s,%s,%s,jobname,state,program,source) (slurm_real_program_local_job_info{%s})", config.JobIDLabel, config.UserLabel, config.NodeLabel, config.RoleLabel, selector)},
	}

	for _, item := range queries {
		result, err := queryPrometheus(c.Request.Context(), dataSource, item.query)
		if err != nil {
			return err
		}
		for _, sample := range result.Data.Result {
			applyJobMetricSample(groups, config, item.kind, sample, gpuDeviceIndexes)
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
		if group.item.User == "" && len(group.item.Users) > 0 {
			group.item.User = group.item.Users[0]
		}
		applyJobAllocation(&group.item)
		classifyJobHealth(&group.item)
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

func applyJobMetricSample(groups map[string]*jobAggregation, config jobMetricConfig, kind string, sample PrometheusQueryResult, gpuDeviceIndexes map[string]string) {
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
		}
		groups[jobID] = group
	}
	if jobMetricUserUsable(kind, sample) && user != "" {
		group.users[user] = struct{}{}
		if group.item.User == "" || group.item.User == "unknown" {
			group.item.User = user
		}
	}

	value := prometheusSampleValue(sample)
	switch kind {
	case "cpu":
		group.item.CPU = value
		group.touched = true
	case "memory_cgroup":
		group.item.Memory = value
		group.touched = true
	case "memory_rss":
		if group.item.Memory <= 0 {
			group.item.Memory = value
		}
		group.touched = true
	case "read":
		group.item.ReadBPS = value
		group.touched = true
	case "write":
		group.item.WriteBPS = value
		group.touched = true
	case "processes":
		group.item.Processes = value
		group.touched = true
	case "allocated_gpu":
		allocatedGPU := value
		group.item.AllocatedGPU = &allocatedGPU
		group.touched = true
	case "gpu_memory":
		group.item.GPUMemory = value
		group.touched = true
	case "gpu_process_memory":
		if group.item.GPUMemory <= 0 {
			group.item.GPUMemory = value
		}
		group.touched = true
	case "gpu_processes":
		group.item.GPUProcesses = value
		group.touched = true
	case "allocated_cpu":
		allocatedCPU := value
		group.item.AllocatedCPU = &allocatedCPU
		group.item.AllocationSource = "cluster_ext_slurm_job_cpus_requested"
		group.item.AllocationAccuracy = "job"
		if allocatedCPU > 0 && group.item.CPU > 0 {
			usage := group.item.CPU / allocatedCPU * 100
			group.item.CPUUsagePercent = &usage
		}
		group.touched = true
	case "allocated_memory":
		allocatedMemory := value
		group.item.AllocatedMemory = &allocatedMemory
		group.item.MemoryLimitSet = allocatedMemory > 0
		group.touched = true
	case "hpc_info", "slurm_info", "cluster_info", "cluster_state", "program_info", "gpu_info":
		if node := strings.TrimSpace(sample.Metric[config.NodeLabel]); node != "" {
			group.nodes[node] = struct{}{}
		}
		if node := hostnameFromInstance(sample.Metric["instance"]); node != "" && kind != "cluster_info" && kind != "cluster_state" {
			group.nodes[node] = struct{}{}
		}
		if role := strings.TrimSpace(sample.Metric[config.RoleLabel]); role != "" {
			group.roles[role] = struct{}{}
		}
		schedulerInfoUsable := jobSchedulerInfoUsable(kind, sample)
		if partition := strings.TrimSpace(sample.Metric["partition"]); schedulerInfoUsable && partition != "" {
			group.item.Partition = partition
		}
		jobName := strings.TrimSpace(sample.Metric["job_name"])
		if jobName == "" {
			jobName = strings.TrimSpace(sample.Metric["jobname"])
		}
		if strings.EqualFold(jobName, "job_name") {
			jobName = ""
		}
		if jobName != "" && group.item.JobName == "" && (schedulerInfoUsable || kind != "cluster_info") {
			group.item.JobName = jobName
		}
		if state := strings.TrimSpace(sample.Metric["state"]); state != "" && (schedulerInfoUsable || kind != "cluster_state") {
			group.item.State = state
		}
		if program := strings.TrimSpace(sample.Metric["program"]); program != "" {
			group.programs[program] = struct{}{}
		}
		hasDeviceIndex := false
		if uuid := strings.TrimSpace(sample.Metric["uuid"]); uuid != "" {
			group.gpus[uuid] = struct{}{}
			if index := strings.TrimSpace(gpuDeviceIndexes[uuid]); index != "" {
				group.gpuIdx[index] = struct{}{}
				hasDeviceIndex = true
			}
		}
		if !hasDeviceIndex {
			collectGPUIndexes(group.gpuIdx, sample.Metric["cuda_visible_devices"], sample.Metric["slurm_step_gpus"], sample.Metric["slurm_job_gpus"])
		}
		if process := strings.TrimSpace(sample.Metric["process"]); process != "" {
			group.gpuProcs[process] = struct{}{}
		}
		if source := strings.TrimSpace(sample.Metric["source"]); source != "" {
			group.sources[source] = struct{}{}
		}
		if kind == "cluster_info" || kind == "cluster_state" {
			group.sources["cluster_ext_slurm"] = struct{}{}
		}
		if kind == "program_info" {
			group.sources["node_ext_slurm_program"] = struct{}{}
		}
		if kind == "gpu_info" {
			group.sources["node_ext_gpu"] = struct{}{}
		}
		if kind == "slurm_info" || kind == "cluster_info" || kind == "cluster_state" || kind == "program_info" || kind == "gpu_info" {
			group.touched = true
		}
		if observedAt := prometheusSampleTimestamp(sample); observedAt != nil {
			if group.item.ObservedAt == nil || observedAt.After(*group.item.ObservedAt) {
				group.item.ObservedAt = observedAt
			}
		}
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

func parseJobMetricConfig(config models.JSONB) jobMetricConfig {
	jobConfig := configObjectFromJSONB(config, "job_monitoring")
	rateWindow := configString(jobConfig, "rate_window", "5m")
	if _, err := time.ParseDuration(rateWindow); err != nil {
		rateWindow = "5m"
	}
	ttlSeconds := configInt(jobConfig, "cache_ttl_seconds", 30)
	if ttlSeconds < 10 {
		ttlSeconds = 10
	}
	return jobMetricConfig{
		JobIDLabel: configString(jobConfig, "job_id_label", "jobid"),
		UserLabel:  configString(jobConfig, "user_label", "user"),
		NodeLabel:  configString(jobConfig, "node_label", "node"),
		RoleLabel:  configString(jobConfig, "role_label", "role"),
		RateWindow: rateWindow,
		CacheTTL:   time.Duration(ttlSeconds) * time.Second,
	}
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

func classifyJobHealth(item *JobMonitoringItem) {
	item.Health = "normal"
	item.HealthMessage = "资源使用正常"
	if item.AllocatedCPU == nil || *item.AllocatedCPU <= 0 || item.CPUUsagePercent == nil {
		item.Health = "unknown"
		item.HealthMessage = "缺少 Job 级申请 CPU，无法判断闲置或超额运行"
		return
	}
	usageMessage := fmt.Sprintf("实际 %.1f cores / 申请 %.1f cores，约 %.1f%%", item.CPU, *item.AllocatedCPU, *item.CPUUsagePercent)
	if *item.CPUUsagePercent < 10 {
		item.Health = "idle"
		item.HealthMessage = "CPU 使用低于申请量的 10%；" + usageMessage
		return
	}
	if *item.CPUUsagePercent > 120 {
		item.Health = "overloaded"
		item.HealthMessage = "CPU 使用高于申请量的 120%，疑似超额运行或节点负载过高；" + usageMessage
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

func queryGPUDeviceIndexes(c *gin.Context, dataSource models.DataSource, clusterCode string, node string) map[string]string {
	matchers := []string{`site="` + escapePrometheusLabelValue(clusterCode) + `"`}
	if node != "" {
		matchers = append(matchers, `instance=~"`+escapePrometheusLabelValue(node)+`:.*"`)
	}
	query := fmt.Sprintf("max by (instance,uuid,index) (node_ext_gpu_info{%s})", strings.Join(matchers, ","))
	result, err := queryPrometheus(c.Request.Context(), dataSource, query)
	if err != nil {
		return map[string]string{}
	}
	indexes := map[string]string{}
	for _, sample := range result.Data.Result {
		uuid := strings.TrimSpace(sample.Metric["uuid"])
		index := strings.TrimSpace(sample.Metric["index"])
		if uuid != "" && index != "" {
			indexes[uuid] = index
		}
	}
	return indexes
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

func jobMonitoringCacheKey(clusterID uint, user string, node string, sortBy string, sortOrder string, page int, pageSize int, rateWindow string) string {
	parts := []string{
		fmt.Sprintf("ops:jobs:monitoring:v3:%d", clusterID),
		strings.ReplaceAll(user, ":", "_"),
		strings.ReplaceAll(node, ":", "_"),
		strings.ReplaceAll(sortBy, ":", "_"),
		strings.ReplaceAll(sortOrder, ":", "_"),
		strconv.Itoa(page),
		strconv.Itoa(pageSize),
		strings.ReplaceAll(rateWindow, ":", "_"),
	}
	return strings.Join(parts, ":")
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
	default:
		return item.CPU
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
