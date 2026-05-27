package api

import (
	"fmt"
	"math"
	"net/http"
	"reflect"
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
	Formatter        string                         `json:"formatter,omitempty"`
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
	Expression   string                     `json:"expression,omitempty"`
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
	Skip     bool   `json:"skip,omitempty"`
}

type JobMonitoringAggregationRule struct {
	Kind        string                           `json:"kind"`
	VariableKey string                           `json:"variable_key,omitempty"`
	Title       string                           `json:"title,omitempty"`
	Description string                           `json:"description,omitempty"`
	Actions     []JobMonitoringAggregationAction `json:"actions,omitempty"`
}

type JobMonitoringSupportQuery struct {
	Kind        string            `json:"kind"`
	VariableKey string            `json:"variable_key,omitempty"`
	Title       string            `json:"title,omitempty"`
	Query       string            `json:"query"`
	Labels      map[string]string `json:"labels,omitempty"`
	Enabled     bool              `json:"enabled"`
}

type JobMonitoringTopConfig struct {
	Key          string `json:"key"`
	Title        string `json:"title,omitempty"`
	ResponseKey  string `json:"response_key"`
	SortBy       string `json:"sort_by"`
	Limit        int    `json:"limit"`
	PositiveOnly bool   `json:"positive_only"`
	Enabled      bool   `json:"enabled"`
}

type JobMonitoringSummaryConfig struct {
	Key         string `json:"key"`
	VariableKey string `json:"variable_key,omitempty"`
	Title       string `json:"title,omitempty"`
	Target      string `json:"target"`
	Op          string `json:"op"`
	Field       string `json:"field,omitempty"`
	Value       string `json:"value,omitempty"`
	Enabled     bool   `json:"enabled"`
}

type JobMonitoringSortOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type JobMonitoringValueLabel struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Type  string `json:"type,omitempty"`
}

type JobMonitoringFieldDefinition struct {
	Key              string                         `json:"key"`
	VariableKey      string                         `json:"variable_key,omitempty"`
	Title            string                         `json:"title,omitempty"`
	Field            string                         `json:"field"`
	Enabled          bool                           `json:"enabled"`
	ValueType        string                         `json:"value_type,omitempty"`
	Formatter        string                         `json:"formatter,omitempty"`
	StorageKind      string                         `json:"storage_kind,omitempty"`
	Collection       bool                           `json:"collection,omitempty"`
	SortExpression   string                         `json:"sort_expression,omitempty"`
	SortField        string                         `json:"sort_field,omitempty"`
	TooltipTemplate  string                         `json:"tooltip_template,omitempty"`
	TooltipVariables []JobMonitoringTooltipVariable `json:"tooltip_variables,omitempty"`
}

type JobMonitoringAggregationAction struct {
	Op       string   `json:"op"`
	Target   string   `json:"target,omitempty"`
	Label    string   `json:"label,omitempty"`
	Labels   []string `json:"labels,omitempty"`
	Value    string   `json:"value,omitempty"`
	Source   string   `json:"source,omitempty"`
	Accuracy string   `json:"accuracy,omitempty"`
}

type JobMonitoringViewConfig struct {
	IdleCPUUsagePercent       float64                        `json:"idle_cpu_usage_percent"`
	OverloadedCPUUsagePercent float64                        `json:"overloaded_cpu_usage_percent"`
	ShowUnboundedMemory       bool                           `json:"show_unbounded_memory"`
	Columns                   []JobMonitoringColumn          `json:"columns"`
	Queries                   []JobMonitoringQuery           `json:"queries"`
	DerivedFields             []JobMonitoringDerivedField    `json:"derived_fields"`
	AggregationRules          []JobMonitoringAggregationRule `json:"aggregation_rules"`
	SupportQueries            []JobMonitoringSupportQuery    `json:"support_queries"`
	TopConfigs                []JobMonitoringTopConfig       `json:"top_configs"`
	SummaryConfigs            []JobMonitoringSummaryConfig   `json:"summary_configs"`
	SortOptions               []JobMonitoringSortOption      `json:"sort_options"`
	HealthLabels              []JobMonitoringValueLabel      `json:"health_labels"`
	AllocationAccuracyLabels  []JobMonitoringValueLabel      `json:"allocation_accuracy_labels"`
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
	SupportQueries   map[string]JobMonitoringSupportQuery
	TopConfigs       []JobMonitoringTopConfig
	SummaryConfigs   []JobMonitoringSummaryConfig
	Fields           map[string]JobMonitoringFieldDefinition
	ValidJobStates   map[string]struct{}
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
	sets     map[string]map[string]struct{}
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

	cacheKey := jobMonitoringCacheKey(cluster.ID, user, node, sortBy, sortOrder, page, pageSize, jobConfig.RateWindow, jobMonitoringConfigSignature(jobConfig))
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
	gpuDevices := queryGPUDeviceSnapshots(c, dataSource, cluster.Code, node, config)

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
	}
	applyJobSummaryConfigs(&response.Summary, items, config)
	applyJobTopConfigs(response, items, config)
	response.Total = len(items)
	response.Items = pageJobs(sortJobs(items, sortBy, sortOrder, config), page, pageSize)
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
			sets:     map[string]map[string]struct{}{},
		}
		groups[jobID] = group
	}
	if jobMetricUserUsable(config, kind, sample) && user != "" {
		group.users[user] = struct{}{}
		if group.item.User == "" || group.item.User == "unknown" {
			group.item.User = user
		}
	}

	if len(rule.Actions) == 0 {
		return
	}
	for _, action := range rule.Actions {
		applyJobAggregationAction(group, config, kind, sample, prometheusSampleValue(sample), gpuDevices, action)
	}
}

func applyJobAggregationAction(group *jobAggregation, config jobMetricConfig, kind string, sample PrometheusQueryResult, value float64, gpuDevices map[string]gpuDeviceSnapshot, action JobMonitoringAggregationAction) {
	switch strings.TrimSpace(action.Op) {
	case "set_field":
		setJobNumericField(&group.item, config, action.Target, value, false)
	case "set_field_if_zero":
		setJobNumericField(&group.item, config, action.Target, value, true)
	case "set_allocated_cpu":
		allocatedCPU := value
		setJobNumericField(&group.item, config, "allocated_cpu", allocatedCPU, false)
		group.item.AllocationSource = defaultString(action.Source, "cluster_ext_slurm_job_cpus_requested")
		group.item.AllocationAccuracy = defaultString(action.Accuracy, "job")
	case "set_allocated_memory":
		allocatedMemory := value
		setJobNumericField(&group.item, config, "allocated_memory", allocatedMemory, false)
		group.item.MemoryLimitSet = allocatedMemory > 0
	case "set_time_field":
		setJobTimeField(&group.item, config, action.Target, value)
	case "collect_from_label":
		collectJobLabel(group, action.Target, resolveJobAggregationLabel(action.Label, config), sample)
	case "collect_instance_hostname":
		if node := hostnameFromInstance(sample.Metric["instance"]); node != "" {
			collectJobSet(group, action.Target, node)
		}
	case "set_from_label":
		if jobAggregationSchedulerLabelUsable(config, kind, action.Target, sample) {
			setJobStringField(&group.item, config, action.Target, strings.TrimSpace(sample.Metric[resolveJobAggregationLabel(action.Label, config)]), false)
		}
	case "set_from_label_if_empty":
		if jobAggregationSchedulerLabelUsable(config, kind, action.Target, sample) {
			setJobStringField(&group.item, config, action.Target, strings.TrimSpace(sample.Metric[resolveJobAggregationLabel(action.Label, config)]), true)
		}
	case "set_job_name_if_empty":
		if !jobAggregationSchedulerLabelUsable(config, kind, "job_name", sample) {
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
		uuidLabel := defaultString(resolveJobAggregationLabel(action.Label, config), "uuid")
		if uuid := strings.TrimSpace(sample.Metric[uuidLabel]); uuid != "" {
			group.gpus[uuid] = struct{}{}
			if device := gpuDevices[uuid]; strings.TrimSpace(device.index) != "" {
				index := strings.TrimSpace(device.index)
				group.gpuIdx[index] = struct{}{}
				hasDeviceIndex = true
				group.gpuUtil[uuid] = device.utilization
			}
		}
		if !hasDeviceIndex {
			collectGPUIndexesFromLabels(group.gpuIdx, sample, action.Labels)
		}
	case "collect_gpu_indexes":
		collectGPUIndexesFromLabels(group.gpuIdx, sample, action.Labels)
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

func jobAggregationSchedulerLabelUsable(config jobMetricConfig, kind string, target string, sample PrometheusQueryResult) bool {
	if kind != "cluster_info" && kind != "cluster_state" {
		return true
	}
	switch target {
	case "partition", "job_name", "state":
		return jobSchedulerInfoUsable(config, kind, sample)
	default:
		return true
	}
}

func setJobNumericField(item *JobMonitoringItem, config jobMetricConfig, target string, value float64, onlyIfZero bool) {
	field := jobMonitoringStorageField(config, target)
	structField := jobMonitoringItemField(item, field)
	if !structField.IsValid() || !structField.CanSet() {
		return
	}
	switch structField.Kind() {
	case reflect.Float64:
		if !onlyIfZero || structField.Float() <= 0 {
			structField.SetFloat(value)
		}
	case reflect.Pointer:
		if structField.Type().Elem().Kind() != reflect.Float64 {
			return
		}
		if onlyIfZero && !structField.IsNil() && structField.Elem().Float() > 0 {
			return
		}
		if pointer := finitePointer(value); pointer != nil {
			structField.Set(reflect.ValueOf(pointer))
		}
	}
}

func setJobTimeField(item *JobMonitoringItem, config jobMetricConfig, target string, value float64) {
	field := jobMonitoringStorageField(config, target)
	structField := jobMonitoringItemField(item, field)
	if !structField.IsValid() || !structField.CanSet() || structField.Kind() != reflect.Pointer || structField.Type() != reflect.TypeOf((*time.Time)(nil)) {
		return
	}
	if ts := unixSecondsTime(value); ts != nil {
		structField.Set(reflect.ValueOf(ts))
	}
}

func setJobStringField(item *JobMonitoringItem, config jobMetricConfig, target string, value string, onlyIfEmpty bool) {
	if value == "" {
		return
	}
	field := jobMonitoringStorageField(config, target)
	structField := jobMonitoringItemField(item, field)
	if !structField.IsValid() || !structField.CanSet() || structField.Kind() != reflect.String {
		return
	}
	if !onlyIfEmpty || strings.TrimSpace(structField.String()) == "" {
		structField.SetString(value)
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
	if group.sets == nil {
		group.sets = map[string]map[string]struct{}{}
	}
	if group.sets[target] == nil {
		group.sets[target] = map[string]struct{}{}
	}
	group.sets[target][value] = struct{}{}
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

func jobMonitoringStorageField(config jobMetricConfig, target string) string {
	target = strings.TrimSpace(target)
	if target == "" {
		return ""
	}
	if definition, ok := config.Fields[target]; ok {
		if definition.Field != "" {
			return definition.Field
		}
	}
	return target
}

func jobMonitoringItemField(item *JobMonitoringItem, jsonField string) reflect.Value {
	if jsonField == "" {
		return reflect.Value{}
	}
	value := reflect.ValueOf(item)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return reflect.Value{}
	}
	elem := value.Elem()
	typ := elem.Type()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag := strings.Split(field.Tag.Get("json"), ",")[0]
		if tag == jsonField {
			return elem.Field(i)
		}
	}
	return reflect.Value{}
}

func jobMonitoringItemValueField(value reflect.Value, jsonField string) reflect.Value {
	if jsonField == "" {
		return reflect.Value{}
	}
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	typ := value.Type()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag := strings.Split(field.Tag.Get("json"), ",")[0]
		if tag == jsonField {
			return value.Field(i)
		}
	}
	return reflect.Value{}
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
	supportQueries := defaultJobMonitoringSupportQueries()
	topConfigs := defaultJobMonitoringTopConfigs()
	summaryConfigs := defaultJobMonitoringSummaryConfigs()
	fields := defaultJobMonitoringFieldDefinitions()
	view.Queries = queries
	view.DerivedFields = derivedFields
	view.AggregationRules = aggregationRules
	view.SupportQueries = supportQueries
	view.TopConfigs = topConfigs
	view.SummaryConfigs = summaryConfigs
	view.SortOptions = defaultJobMonitoringSortOptions(view.Columns)
	view.HealthLabels = defaultJobMonitoringHealthLabels()
	view.AllocationAccuracyLabels = defaultJobMonitoringAllocationAccuracyLabels()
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
		SupportQueries:   jobMonitoringSupportQueryMap(supportQueries),
		TopConfigs:       topConfigs,
		SummaryConfigs:   summaryConfigs,
		Fields:           jobMonitoringFieldDefinitionMap(fields),
		ValidJobStates:   defaultJobMonitoringValidStates(),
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
		SupportQueries:            defaultJobMonitoringSupportQueries(),
		TopConfigs:                defaultJobMonitoringTopConfigs(),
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
	normalized := normalizeQueryForJobMonitoring(query)
	if normalized == "" {
		return jobMonitoringQueryVariable{}, false
	}
	for _, item := range jobMonitoringQueryVariables() {
		if normalizeQueryForJobMonitoring(item.Query) == normalized {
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
		return nil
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
			Expression:   configText(item, "expression"),
			Template:     configText(item, "template"),
			DefaultValue: configText(item, "default_value"),
			Rules:        parseJobMonitoringDerivedRules(item["rules"]),
		})
	}
	if len(fields) == 0 {
		return nil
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
			Skip:     configBool(item, "skip", false),
		})
	}
	return rules
}

func parseJobMonitoringAggregationRules(raw any) []JobMonitoringAggregationRule {
	defaults := defaultJobMonitoringAggregationRules()
	if len(defaults) > 0 {
		return defaults
	}
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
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
		return nil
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
		var item map[string]any
		switch typed := rawItem.(type) {
		case map[string]any:
			item = typed
		case models.JSONB:
			item = map[string]any(typed)
		default:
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
			Labels:   configTextList(item, "labels"),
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
	return nil
}

func defaultJobMonitoringSupportQueries() []JobMonitoringSupportQuery {
	var variables []models.PlatformVariable
	if err := database.DB.Where("enabled = ? AND source_type = ? AND config->>'display_section' = ?", true, "job_monitoring", "job_support_query").
		Order("(config->>'display_order')::int ASC, priority ASC, id ASC").
		Find(&variables).Error; err != nil {
		return nil
	}
	queries := make([]JobMonitoringSupportQuery, 0, len(variables))
	for _, variable := range variables {
		kind := configString(variable.Config, "kind", "")
		query := configString(variable.Config, "query", "")
		if kind == "" || query == "" {
			continue
		}
		queries = append(queries, JobMonitoringSupportQuery{
			Kind:        kind,
			VariableKey: variable.Key,
			Title:       defaultString(variable.Name, kind),
			Query:       query,
			Labels:      transformRuleStringMap(variable.Config, "labels"),
			Enabled:     configBool(variable.Config, "display_enabled", true),
		})
	}
	return queries
}

func jobMonitoringSupportQueryMap(queries []JobMonitoringSupportQuery) map[string]JobMonitoringSupportQuery {
	result := map[string]JobMonitoringSupportQuery{}
	for _, query := range queries {
		if query.Kind == "" || !query.Enabled {
			continue
		}
		result[query.Kind] = query
	}
	return result
}

func defaultJobMonitoringTopConfigs() []JobMonitoringTopConfig {
	var variables []models.PlatformVariable
	if err := database.DB.Where("enabled = ? AND source_type = ? AND config->>'display_section' = ?", true, "job_monitoring", "job_top").
		Order("(config->>'display_order')::int ASC, priority ASC, id ASC").
		Find(&variables).Error; err != nil {
		return nil
	}
	configs := make([]JobMonitoringTopConfig, 0, len(variables))
	for _, variable := range variables {
		responseKey := configString(variable.Config, "response_key", "")
		sortBy := configString(variable.Config, "sort_by", "")
		if responseKey == "" || sortBy == "" {
			continue
		}
		configs = append(configs, JobMonitoringTopConfig{
			Key:          variable.Key,
			Title:        defaultString(variable.Name, responseKey),
			ResponseKey:  responseKey,
			SortBy:       sortBy,
			Limit:        maxInt(configInt(variable.Config, "limit", 5), 1),
			PositiveOnly: configBool(variable.Config, "positive_only", false),
			Enabled:      configBool(variable.Config, "display_enabled", true),
		})
	}
	return configs
}

func defaultJobMonitoringSummaryConfigs() []JobMonitoringSummaryConfig {
	var variables []models.PlatformVariable
	if err := database.DB.Where("enabled = ? AND source_type = ? AND config->>'display_section' = ?", true, "job_monitoring", "job_summary").
		Order("(config->>'display_order')::int ASC, priority ASC, id ASC").
		Find(&variables).Error; err != nil || len(variables) == 0 {
		return defaultJobMonitoringSummaryConfigFallbacks()
	}
	configs := make([]JobMonitoringSummaryConfig, 0, len(variables))
	for _, variable := range variables {
		target := configString(variable.Config, "target", "")
		op := configString(variable.Config, "op", "")
		if target == "" || op == "" {
			continue
		}
		configs = append(configs, JobMonitoringSummaryConfig{
			Key:         variable.Key,
			VariableKey: variable.Key,
			Title:       defaultString(variable.Name, target),
			Target:      target,
			Op:          op,
			Field:       configString(variable.Config, "field", ""),
			Value:       configString(variable.Config, "value", ""),
			Enabled:     configBool(variable.Config, "display_enabled", true),
		})
	}
	if len(configs) == 0 {
		return defaultJobMonitoringSummaryConfigFallbacks()
	}
	return configs
}

func defaultJobMonitoringSummaryConfigFallbacks() []JobMonitoringSummaryConfig {
	return []JobMonitoringSummaryConfig{
		{Key: "job.summary.running_jobs", Target: "running_jobs", Op: "count", Enabled: true},
		{Key: "job.summary.active_users", Target: "active_users", Op: "unique_count", Field: "users", Enabled: true},
		{Key: "job.summary.total_cpu", Target: "total_cpu", Op: "sum", Field: "cpu", Enabled: true},
		{Key: "job.summary.total_allocated_cpu", Target: "total_allocated_cpu", Op: "sum", Field: "allocated_cpu", Enabled: true},
		{Key: "job.summary.total_memory", Target: "total_memory", Op: "sum", Field: "memory", Enabled: true},
		{Key: "job.summary.total_read_bps", Target: "total_read_bps", Op: "sum", Field: "read_bps", Enabled: true},
		{Key: "job.summary.total_write_bps", Target: "total_write_bps", Op: "sum", Field: "write_bps", Enabled: true},
		{Key: "job.summary.total_processes", Target: "total_processes", Op: "sum", Field: "processes", Enabled: true},
		{Key: "job.summary.total_allocated_gpu", Target: "total_allocated_gpu", Op: "sum", Field: "allocated_gpu", Enabled: true},
		{Key: "job.summary.total_gpu_memory", Target: "total_gpu_memory", Op: "sum", Field: "gpu_memory", Enabled: true},
		{Key: "job.summary.total_gpu_processes", Target: "total_gpu_processes", Op: "sum", Field: "gpu_processes", Enabled: true},
		{Key: "job.summary.idle_jobs", Target: "idle_jobs", Op: "count_eq", Field: "health", Value: "idle", Enabled: true},
		{Key: "job.summary.overloaded_jobs", Target: "overloaded_jobs", Op: "count_eq", Field: "health", Value: "overloaded", Enabled: true},
		{Key: "job.summary.unbounded_memory_jobs", Target: "unbounded_memory_jobs", Op: "count_false", Field: "memory_limit_set", Enabled: true},
	}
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
			Formatter:        configText(item, "formatter"),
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
	if fields := defaultJobMonitoringFieldDefinitions(); len(fields) > 0 {
		columns := make([]JobMonitoringColumn, 0, len(fields))
		for _, field := range fields {
			columns = append(columns, JobMonitoringColumn{
				Key:              field.Field,
				Title:            field.Title,
				Enabled:          field.Enabled,
				Formatter:        field.Formatter,
				TooltipTemplate:  field.TooltipTemplate,
				TooltipVariables: field.TooltipVariables,
			})
		}
		return columns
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
			Formatter:        defaultJobMonitoringColumnFormatter(key),
			TooltipTemplate:  defaultJobMonitoringColumnTooltip(key),
			TooltipVariables: defaultJobMonitoringTooltipVariables(key),
		})
	}
	return columns
}

func defaultJobMonitoringFieldDefinitions() []JobMonitoringFieldDefinition {
	var variables []models.PlatformVariable
	if err := database.DB.Where("enabled = ? AND source_type = ? AND config->>'display_section' = ?", true, "job_monitoring", "job_table").
		Order("(config->>'display_order')::int ASC, priority ASC, id ASC").
		Find(&variables).Error; err != nil || len(variables) == 0 {
		return nil
	}
	fields := make([]JobMonitoringFieldDefinition, 0, len(variables))
	for _, variable := range variables {
		field := configString(variable.Config, "field", "")
		if field == "" {
			continue
		}
		key := strings.TrimSpace(variable.Key)
		if key == "" {
			key = field
		}
		fields = append(fields, JobMonitoringFieldDefinition{
			Key:              key,
			VariableKey:      variable.Key,
			Title:            defaultString(variable.Name, field),
			Field:            field,
			Enabled:          configBool(variable.Config, "display_enabled", true),
			ValueType:        variable.ValueType,
			Formatter:        configString(variable.Config, "formatter", ""),
			StorageKind:      defaultString(configString(variable.Config, "storage_kind", ""), jobMonitoringStorageKind(field)),
			Collection:       configBool(variable.Config, "collection", jobMonitoringFieldIsCollection(field)),
			SortExpression:   configString(variable.Config, "sort_expression", ""),
			SortField:        configString(variable.Config, "sort_field", ""),
			TooltipTemplate:  configString(variable.Config, "tooltip_template", ""),
			TooltipVariables: jobTooltipVariablesFromConfig(variable.Config["tooltip_variables"]),
		})
	}
	return fields
}

func jobMonitoringFieldDefinitionMap(fields []JobMonitoringFieldDefinition) map[string]JobMonitoringFieldDefinition {
	result := map[string]JobMonitoringFieldDefinition{}
	for _, field := range fields {
		if field.Field != "" {
			result[field.Field] = field
		}
		if field.Key != "" {
			result[field.Key] = field
		}
		if field.VariableKey != "" {
			result[field.VariableKey] = field
		}
	}
	return result
}

func jobMonitoringStorageKind(field string) string {
	if structField, ok := jobMonitoringItemStructField(field); ok {
		switch structField.Type.Kind() {
		case reflect.Float64:
			return "number"
		case reflect.String:
			return "string"
		case reflect.Slice:
			return "collection"
		case reflect.Pointer:
			if structField.Type == reflect.TypeOf((*time.Time)(nil)) {
				return "time"
			}
			if structField.Type.Elem().Kind() == reflect.Float64 {
				return "number_pointer"
			}
		case reflect.Bool:
			return "bool"
		}
	}
	return ""
}

func jobMonitoringFieldIsCollection(field string) bool {
	if structField, ok := jobMonitoringItemStructField(field); ok {
		return structField.Type.Kind() == reflect.Slice
	}
	return false
}

func jobMonitoringItemStructField(jsonField string) (reflect.StructField, bool) {
	typ := reflect.TypeOf(JobMonitoringItem{})
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag := strings.Split(field.Tag.Get("json"), ",")[0]
		if tag == jsonField {
			return field, true
		}
	}
	return reflect.StructField{}, false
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

func defaultJobMonitoringColumnFormatter(key string) string {
	formatters := map[string]string{
		"nodes":             "list",
		"programs":          "list",
		"roles":             "list",
		"submit_time":       "time",
		"start_time":        "time",
		"elapsed_seconds":   "duration",
		"queue_seconds":     "duration",
		"time_left_seconds": "duration",
		"cpu":               "cores",
		"allocated_cpu":     "cores_optional",
		"cpu_usage_percent": "percent",
		"memory":            "bytes",
		"allocated_memory":  "bytes_optional",
		"read_bps":          "rate",
		"write_bps":         "rate",
		"processes":         "integer",
		"allocated_gpu":     "gpu_optional",
		"gpu_usage_percent": "percent",
		"gpu_memory":        "bytes_optional",
		"gpu_processes":     "integer_positive_optional",
		"gpu_identity":      "gpu_identity",
		"observed_at":       "time",
	}
	return formatters[key]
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
				Expression:   configString(variable.Config, "expression", ""),
				Template:     configString(variable.Config, "template", ""),
				DefaultValue: configString(variable.Config, "default_value", ""),
				Rules:        parseJobMonitoringDerivedRules(variable.Config["rules"]),
			})
		}
		if len(fields) > 0 {
			return fields
		}
	}
	return nil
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
	return nil
}

func defaultJobMonitoringSortOptions(columns []JobMonitoringColumn) []JobMonitoringSortOption {
	sortByField := map[string]string{
		"cpu":               "cpu",
		"cpu_usage_percent": "cpu_usage",
		"memory":            "memory",
		"read_bps":          "read",
		"write_bps":         "write",
		"allocated_gpu":     "allocated_gpu",
		"gpu_usage_percent": "gpu_usage",
		"gpu_memory":        "gpu_memory",
		"gpu_processes":     "gpu_processes",
		"processes":         "processes",
		"submit_time":       "submit_time",
		"start_time":        "start_time",
		"elapsed_seconds":   "elapsed_seconds",
		"queue_seconds":     "queue_seconds",
		"time_left_seconds": "time_left_seconds",
	}
	options := make([]JobMonitoringSortOption, 0, len(sortByField)+1)
	for _, column := range columns {
		if !column.Enabled {
			continue
		}
		value, ok := sortByField[column.Key]
		if !ok {
			continue
		}
		options = append(options, JobMonitoringSortOption{Label: column.Title, Value: value})
	}
	options = append(options, JobMonitoringSortOption{Label: "IO 总量", Value: "io"})
	return options
}

func defaultJobMonitoringHealthLabels() []JobMonitoringValueLabel {
	return []JobMonitoringValueLabel{
		{Value: "idle", Label: "疑似闲置", Type: "warning"},
		{Value: "overloaded", Label: "疑似超额", Type: "danger"},
		{Value: "normal", Label: "正常", Type: "success"},
		{Value: "unknown", Label: "未知", Type: "info"},
	}
}

func defaultJobMonitoringAllocationAccuracyLabels() []JobMonitoringValueLabel {
	return []JobMonitoringValueLabel{
		{Value: "job", Label: "来自 Job 级 Slurm 申请 CPU 指标。"},
		{Value: "none", Label: "缺少 Slurm 申请量指标。"},
	}
}

func normalizeQueryForJobMonitoring(query string) string {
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
		if !strings.EqualFold(field.Type, "expression") {
			continue
		}
		if value, ok := evaluateJobDerivedExpression(item, view, field); ok {
			setJobDerivedNumericField(item, field.Key, value)
		}
	}
	for _, field := range fields {
		if strings.EqualFold(field.Type, "expression") {
			continue
		}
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

func evaluateJobDerivedExpression(item *JobMonitoringItem, view JobMonitoringViewConfig, field JobMonitoringDerivedField) (float64, bool) {
	for _, rule := range field.Rules {
		if jobDerivedRuleMatches(item, view, rule) && rule.Skip {
			return 0, false
		}
	}
	expression := strings.TrimSpace(field.Expression)
	if expression == "" {
		expression = strings.TrimSpace(field.DefaultValue)
	}
	if expression == "" {
		return 0, false
	}
	value, err := evalNumericExpression(expression, jobDerivedNumericValues(item, view))
	return value, err == nil && isFiniteFloat(value)
}

func evaluateJobDerivedField(item *JobMonitoringItem, view JobMonitoringViewConfig, field JobMonitoringDerivedField) string {
	for _, rule := range field.Rules {
		if jobDerivedRuleMatches(item, view, rule) {
			if rule.Skip {
				return ""
			}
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
	setJobStringField(item, jobMetricConfig{}, key, value, false)
}

func setJobDerivedNumericField(item *JobMonitoringItem, key string, value float64) {
	setJobNumericField(item, jobMetricConfig{}, key, value, false)
}

func jobDerivedNumericValues(item *JobMonitoringItem, view JobMonitoringViewConfig) map[string]float64 {
	keys := []string{
		"cpu", "allocated_cpu", "cpu_usage_percent", "memory", "read_bps", "write_bps", "processes",
		"allocated_gpu", "gpu_memory", "gpu_processes", "gpu_usage_percent",
		"submit_time", "start_time", "elapsed_seconds", "queue_seconds", "time_limit_seconds", "time_left_seconds",
		"idle_cpu_usage_percent", "overloaded_cpu_usage_percent",
	}
	values := map[string]float64{}
	for _, key := range keys {
		if value, ok := jobDerivedFieldNumber(item, view, key); ok {
			values[key] = value
		}
	}
	return values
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
	case "allocation_help":
		return defaultString(item.AllocationHelp, defaultJobAllocationHelp(item.AllocationAccuracy)), true
	case "idle_cpu_usage_percent":
		return strconv.FormatFloat(view.IdleCPUUsagePercent, 'f', -1, 64), true
	case "overloaded_cpu_usage_percent":
		return strconv.FormatFloat(view.OverloadedCPUUsagePercent, 'f', -1, 64), true
	case "gpu_identity":
		if len(item.GPUIndexes) > 0 {
			return strings.Join(item.GPUIndexes, ", "), true
		}
		return strings.Join(item.GPUUUIDs, ", "), len(item.GPUUUIDs) > 0
	}
	if number, ok := jobDerivedFieldNumber(item, view, key); ok {
		return strconv.FormatFloat(number, 'f', -1, 64), true
	}
	structField := jobMonitoringItemValueField(reflect.ValueOf(*item), key)
	if !structField.IsValid() {
		return "", false
	}
	switch structField.Kind() {
	case reflect.String:
		value := strings.TrimSpace(structField.String())
		return value, value != ""
	case reflect.Bool:
		return strconv.FormatBool(structField.Bool()), true
	case reflect.Slice:
		items := make([]string, 0, structField.Len())
		for i := 0; i < structField.Len(); i++ {
			if value := strings.TrimSpace(fmt.Sprint(structField.Index(i).Interface())); value != "" {
				items = append(items, value)
			}
		}
		return strings.Join(items, ", "), len(items) > 0
	case reflect.Pointer:
		if structField.IsNil() {
			return "", false
		}
		if structField.Type() == reflect.TypeOf((*time.Time)(nil)) {
			return formatJobTimeValue(structField.Interface().(*time.Time)), true
		}
	}
	return "", false
}

func jobDerivedFieldNumber(item *JobMonitoringItem, view JobMonitoringViewConfig, key string) (float64, bool) {
	switch key {
	case "idle_cpu_usage_percent":
		return view.IdleCPUUsagePercent, true
	case "overloaded_cpu_usage_percent":
		return view.OverloadedCPUUsagePercent, true
	default:
		return jobNumericFieldValue(*item, key)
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

func jobMetricUserUsable(config jobMetricConfig, kind string, sample PrometheusQueryResult) bool {
	if kind != "cluster_info" && kind != "cluster_state" {
		return true
	}
	return jobSchedulerInfoUsable(config, kind, sample)
}

func jobSchedulerInfoUsable(config jobMetricConfig, kind string, sample PrometheusQueryResult) bool {
	if kind != "cluster_info" && kind != "cluster_state" {
		return true
	}
	return validJobState(config, sample.Metric["state"])
}

func validJobState(config jobMetricConfig, value string) bool {
	state := strings.ToUpper(strings.TrimSpace(value))
	if state == "" {
		return false
	}
	if len(config.ValidJobStates) == 0 {
		return true
	}
	_, ok := config.ValidJobStates[state]
	return ok
}

func defaultJobMonitoringValidStates() map[string]struct{} {
	var variable models.PlatformVariable
	if err := database.DB.Where("enabled = ? AND key = ?", true, "scheduler.slurm.valid_job_states").First(&variable).Error; err != nil {
		return defaultSlurmJobStateSet()
	}
	states := configStringList(variable.Config, "values")
	if len(states) == 0 {
		return defaultSlurmJobStateSet()
	}
	result := map[string]struct{}{}
	for _, state := range states {
		if normalized := strings.ToUpper(strings.TrimSpace(state)); normalized != "" {
			result[normalized] = struct{}{}
		}
	}
	if len(result) == 0 {
		return defaultSlurmJobStateSet()
	}
	return result
}

func defaultSlurmJobStateSet() map[string]struct{} {
	states := []string{"BOOT_FAIL", "CANCELLED", "COMPLETED", "CONFIGURING", "COMPLETING", "DEADLINE", "FAILED", "NODE_FAIL", "OUT_OF_MEMORY", "PENDING", "PREEMPTED", "REQUEUED", "RESIZING", "REVOKED", "RUNNING", "SIGNALING", "SPECIAL_EXIT", "STAGE_OUT", "STOPPED", "SUSPENDED", "TIMEOUT"}
	result := map[string]struct{}{}
	for _, state := range states {
		result[state] = struct{}{}
	}
	return result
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

func queryGPUDeviceSnapshots(c *gin.Context, dataSource models.DataSource, clusterCode string, node string, config jobMetricConfig) map[string]gpuDeviceSnapshot {
	infoConfig, ok := config.SupportQueries["gpu_device_info"]
	if !ok || strings.TrimSpace(infoConfig.Query) == "" {
		return map[string]gpuDeviceSnapshot{}
	}
	infoQuery := renderJobMonitoringQuery(infoConfig.Query, clusterCode, config, "", node)
	infoResult, err := queryPrometheus(c.Request.Context(), dataSource, infoQuery)
	if err != nil {
		return map[string]gpuDeviceSnapshot{}
	}
	infoUUIDLabel := defaultString(infoConfig.Labels["uuid"], "uuid")
	infoIndexLabel := defaultString(infoConfig.Labels["index"], "index")
	devices := map[string]gpuDeviceSnapshot{}
	for _, sample := range infoResult.Data.Result {
		uuid := strings.TrimSpace(sample.Metric[infoUUIDLabel])
		index := strings.TrimSpace(sample.Metric[infoIndexLabel])
		if uuid != "" && index != "" {
			device := devices[uuid]
			device.index = index
			devices[uuid] = device
		}
	}
	utilConfig, ok := config.SupportQueries["gpu_device_utilization"]
	if !ok || strings.TrimSpace(utilConfig.Query) == "" {
		return devices
	}
	utilQuery := renderJobMonitoringQuery(utilConfig.Query, clusterCode, config, "", node)
	utilResult, err := queryPrometheus(c.Request.Context(), dataSource, utilQuery)
	if err != nil {
		return devices
	}
	utilUUIDLabel := defaultString(utilConfig.Labels["uuid"], "uuid")
	for _, sample := range utilResult.Data.Result {
		uuid := strings.TrimSpace(sample.Metric[utilUUIDLabel])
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

func collectGPUIndexesFromLabels(target map[string]struct{}, sample PrometheusQueryResult, labels []string) {
	if len(labels) == 0 {
		labels = []string{"cuda_visible_devices", "slurm_step_gpus", "slurm_job_gpus"}
	}
	values := make([]string, 0, len(labels))
	for _, label := range labels {
		if value := strings.TrimSpace(sample.Metric[label]); value != "" {
			values = append(values, value)
		}
	}
	collectGPUIndexes(target, values...)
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

func jobMonitoringConfigSignature(config jobMetricConfig) string {
	parts := make([]string, 0, len(config.Queries)+len(config.DerivedFields)+len(config.AggregationRules)+len(config.SupportQueries)+len(config.TopConfigs))
	for _, item := range config.Queries {
		parts = append(parts, fmt.Sprintf("%s:%t:%s", item.Kind, item.Enabled, item.Query))
	}
	for _, item := range config.DerivedFields {
		parts = append(parts, fmt.Sprintf("derived:%s:%s:%s:%s:%s:%v", item.Key, item.Type, item.Expression, item.Template, item.DefaultValue, item.Rules))
	}
	aggregationKinds := make([]string, 0, len(config.AggregationRules))
	for kind := range config.AggregationRules {
		aggregationKinds = append(aggregationKinds, kind)
	}
	sort.Strings(aggregationKinds)
	for _, kind := range aggregationKinds {
		item := config.AggregationRules[kind]
		parts = append(parts, fmt.Sprintf("aggregation:%s:%s:%v", kind, item.VariableKey, item.Actions))
	}
	supportKinds := make([]string, 0, len(config.SupportQueries))
	for kind := range config.SupportQueries {
		supportKinds = append(supportKinds, kind)
	}
	sort.Strings(supportKinds)
	for _, kind := range supportKinds {
		item := config.SupportQueries[kind]
		parts = append(parts, fmt.Sprintf("support:%s:%s:%s:%v", kind, item.VariableKey, item.Query, item.Labels))
	}
	for _, item := range config.TopConfigs {
		parts = append(parts, fmt.Sprintf("top:%s:%s:%s:%d:%t:%t", item.Key, item.ResponseKey, item.SortBy, item.Limit, item.PositiveOnly, item.Enabled))
	}
	for _, item := range config.SummaryConfigs {
		parts = append(parts, fmt.Sprintf("summary:%s:%s:%s:%s:%s:%t", item.Key, item.Target, item.Op, item.Field, item.Value, item.Enabled))
	}
	return monitoringRangeQueryHash(strings.Join(parts, "|"))
}

func topJobs(items []JobMonitoringItem, sortBy string, limit int, config jobMetricConfig) []JobMonitoringItem {
	copied := sortJobs(items, sortBy, "desc", config)
	if limit > 0 && len(copied) > limit {
		copied = copied[:limit]
	}
	return copied
}

func sortJobs(items []JobMonitoringItem, sortBy string, sortOrder string, config jobMetricConfig) []JobMonitoringItem {
	copied := append([]JobMonitoringItem{}, items...)
	sort.SliceStable(copied, func(i, j int) bool {
		left := jobSortValue(copied[i], sortBy, config)
		right := jobSortValue(copied[j], sortBy, config)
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

func topPositiveJobs(items []JobMonitoringItem, sortBy string, limit int, config jobMetricConfig) []JobMonitoringItem {
	filtered := make([]JobMonitoringItem, 0, len(items))
	for _, item := range items {
		if jobSortValue(item, sortBy, config) > 0 {
			filtered = append(filtered, item)
		}
	}
	return topJobs(filtered, sortBy, limit, config)
}

func applyJobTopConfigs(response *JobMonitoringResponse, items []JobMonitoringItem, metricConfig jobMetricConfig) {
	for _, topConfig := range metricConfig.TopConfigs {
		if !topConfig.Enabled {
			continue
		}
		limit := topConfig.Limit
		if limit <= 0 {
			limit = 5
		}
		var top []JobMonitoringItem
		if topConfig.PositiveOnly {
			top = topPositiveJobs(items, topConfig.SortBy, limit, metricConfig)
		} else {
			top = topJobs(items, topConfig.SortBy, limit, metricConfig)
		}
		switch topConfig.ResponseKey {
		case "top_cpu":
			response.TopCPU = top
		case "top_memory":
			response.TopMemory = top
		case "top_io":
			response.TopIO = top
		case "top_gpu":
			response.TopGPU = top
		}
	}
}

func applyJobSummaryConfigs(summary *JobMonitoringSummary, items []JobMonitoringItem, config jobMetricConfig) {
	for _, summaryConfig := range config.SummaryConfigs {
		if !summaryConfig.Enabled {
			continue
		}
		value := evaluateJobSummaryValue(items, summaryConfig)
		setJobSummaryValue(summary, summaryConfig.Target, value)
	}
}

func evaluateJobSummaryValue(items []JobMonitoringItem, config JobMonitoringSummaryConfig) float64 {
	switch strings.ToLower(strings.TrimSpace(config.Op)) {
	case "count":
		return float64(len(items))
	case "sum":
		total := 0.0
		for _, item := range items {
			if value := jobNumericSortValue(item, config.Field); value >= 0 {
				total += value
			}
		}
		return total
	case "unique_count":
		values := map[string]struct{}{}
		for _, item := range items {
			collectJobSummaryUniqueValues(values, item, config.Field)
		}
		return float64(len(values))
	case "count_eq":
		total := 0
		for _, item := range items {
			if strings.EqualFold(jobStringValue(item, config.Field), config.Value) {
				total++
			}
		}
		return float64(total)
	case "count_false":
		total := 0
		for _, item := range items {
			if value, ok := jobBoolValue(item, config.Field); ok && !value {
				total++
			}
		}
		return float64(total)
	case "count_missing":
		total := 0
		for _, item := range items {
			if jobFieldMissing(item, config.Field) {
				total++
			}
		}
		return float64(total)
	default:
		return 0
	}
}

func setJobSummaryValue(summary *JobMonitoringSummary, target string, value float64) {
	field := jobMonitoringSummaryField(summary, target)
	if !field.IsValid() || !field.CanSet() {
		return
	}
	switch field.Kind() {
	case reflect.Int:
		field.SetInt(int64(value))
	case reflect.Float64:
		field.SetFloat(value)
	}
}

func jobMonitoringSummaryField(summary *JobMonitoringSummary, jsonField string) reflect.Value {
	value := reflect.ValueOf(summary)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return reflect.Value{}
	}
	elem := value.Elem()
	typ := elem.Type()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag := strings.Split(field.Tag.Get("json"), ",")[0]
		if tag == jsonField {
			return elem.Field(i)
		}
	}
	return reflect.Value{}
}

func collectJobSummaryUniqueValues(values map[string]struct{}, item JobMonitoringItem, field string) {
	structField := jobMonitoringItemValueField(reflect.ValueOf(item), field)
	if !structField.IsValid() {
		return
	}
	switch structField.Kind() {
	case reflect.String:
		if value := strings.TrimSpace(structField.String()); value != "" {
			values[value] = struct{}{}
		}
	case reflect.Slice:
		for i := 0; i < structField.Len(); i++ {
			if value := strings.TrimSpace(fmt.Sprint(structField.Index(i).Interface())); value != "" {
				values[value] = struct{}{}
			}
		}
	}
}

func jobStringValue(item JobMonitoringItem, field string) string {
	structField := jobMonitoringItemValueField(reflect.ValueOf(item), field)
	if !structField.IsValid() {
		return ""
	}
	if structField.Kind() == reflect.String {
		return strings.TrimSpace(structField.String())
	}
	return strings.TrimSpace(fmt.Sprint(structField.Interface()))
}

func jobBoolValue(item JobMonitoringItem, field string) (bool, bool) {
	structField := jobMonitoringItemValueField(reflect.ValueOf(item), field)
	if !structField.IsValid() || structField.Kind() != reflect.Bool {
		return false, false
	}
	return structField.Bool(), true
}

func jobFieldMissing(item JobMonitoringItem, field string) bool {
	structField := jobMonitoringItemValueField(reflect.ValueOf(item), field)
	if !structField.IsValid() {
		return true
	}
	switch structField.Kind() {
	case reflect.Pointer:
		return structField.IsNil()
	case reflect.String:
		return strings.TrimSpace(structField.String()) == ""
	case reflect.Slice:
		return structField.Len() == 0
	case reflect.Float64:
		return structField.Float() <= 0
	case reflect.Bool:
		return !structField.Bool()
	default:
		return false
	}
}

func jobSortValue(item JobMonitoringItem, sortBy string, config jobMetricConfig) float64 {
	sortBy = strings.TrimSpace(sortBy)
	if definition, ok := config.Fields[sortBy]; ok {
		if value, ok := jobConfiguredSortValue(item, definition, config); ok {
			return value
		}
	}
	switch sortBy {
	case "cpu_usage":
		return jobSortValue(item, "cpu_usage_percent", config)
	case "allocated_cpu":
		return jobNumericSortValue(item, "allocated_cpu")
	case "memory":
		return jobNumericSortValue(item, "memory")
	case "allocated_memory":
		return jobNumericSortValue(item, "allocated_memory")
	case "read":
		return jobNumericSortValue(item, "read_bps")
	case "write":
		return jobNumericSortValue(item, "write_bps")
	case "io":
		return jobNumericSortValue(item, "read_bps") + jobNumericSortValue(item, "write_bps")
	case "processes":
		return jobNumericSortValue(item, "processes")
	case "allocated_gpu":
		return jobNumericSortValue(item, "allocated_gpu")
	case "gpu_memory":
		return jobNumericSortValue(item, "gpu_memory")
	case "gpu_processes":
		return jobNumericSortValue(item, "gpu_processes")
	case "gpu_usage":
		return jobSortValue(item, "gpu_usage_percent", config)
	case "submit_time":
		return jobNumericSortValue(item, "submit_time")
	case "start_time":
		return jobNumericSortValue(item, "start_time")
	case "elapsed_seconds":
		return jobNumericSortValue(item, "elapsed_seconds")
	case "queue_seconds":
		return jobNumericSortValue(item, "queue_seconds")
	case "time_limit_seconds":
		return jobNumericSortValue(item, "time_limit_seconds")
	case "time_left_seconds":
		return jobNumericSortValue(item, "time_left_seconds")
	default:
		return jobNumericSortValue(item, "cpu")
	}
}

func jobConfiguredSortValue(item JobMonitoringItem, definition JobMonitoringFieldDefinition, config jobMetricConfig) (float64, bool) {
	if expression := strings.TrimSpace(definition.SortExpression); expression != "" {
		value, err := evalNumericExpression(expression, jobDerivedNumericValues(&item, config.View))
		return value, err == nil && isFiniteFloat(value)
	}
	if field := strings.TrimSpace(definition.SortField); field != "" {
		return jobNumericFieldValue(item, field)
	}
	return jobNumericFieldValue(item, definition.Field)
}

func jobNumericSortValue(item JobMonitoringItem, field string) float64 {
	if value, ok := jobNumericFieldValue(item, field); ok {
		return value
	}
	return -1
}

func jobNumericFieldValue(item JobMonitoringItem, field string) (float64, bool) {
	value := reflect.ValueOf(item)
	structField := jobMonitoringItemValueField(value, field)
	if !structField.IsValid() {
		return 0, false
	}
	switch structField.Kind() {
	case reflect.Float64:
		return structField.Float(), true
	case reflect.Pointer:
		if structField.IsNil() {
			return 0, false
		}
		if structField.Type() == reflect.TypeOf((*time.Time)(nil)) {
			return float64(structField.Interface().(*time.Time).Unix()), true
		}
		if structField.Type().Elem().Kind() == reflect.Float64 {
			return structField.Elem().Float(), true
		}
	}
	return 0, false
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

func configTextList(config map[string]any, key string) []string {
	if config == nil {
		return nil
	}
	raw, ok := config[key]
	if !ok || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
				values = append(values, value)
			}
		}
		return values
	case []string:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(item); value != "" {
				values = append(values, value)
			}
		}
		return values
	case string:
		parts := strings.Split(typed, ",")
		values := make([]string, 0, len(parts))
		for _, item := range parts {
			if value := strings.TrimSpace(item); value != "" {
				values = append(values, value)
			}
		}
		return values
	default:
		return nil
	}
}

func configStringList(config models.JSONB, key string) []string {
	if config == nil {
		return nil
	}
	raw, ok := config[key]
	if !ok || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
				values = append(values, value)
			}
		}
		return values
	case []string:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(item); value != "" {
				values = append(values, value)
			}
		}
		return values
	case string:
		parts := strings.Split(typed, ",")
		values := make([]string, 0, len(parts))
		for _, item := range parts {
			if value := strings.TrimSpace(item); value != "" {
				values = append(values, value)
			}
		}
		return values
	default:
		return nil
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
