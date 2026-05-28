package api

import (
	"encoding/json"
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
var jobMonitoringConfigKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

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
	VariableKey      string                         `json:"variable_key,omitempty"`
	Title            string                         `json:"title"`
	Enabled          bool                           `json:"enabled"`
	Formatter        string                         `json:"formatter,omitempty"`
	ValueType        string                         `json:"value_type,omitempty"`
	Unit             string                         `json:"unit,omitempty"`
	Width            int                            `json:"width,omitempty"`
	MinWidth         int                            `json:"min_width,omitempty"`
	Fixed            string                         `json:"fixed,omitempty"`
	Sortable         bool                           `json:"sortable"`
	SortKey          string                         `json:"sort_key,omitempty"`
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
	Kind        string                      `json:"kind"`
	VariableKey string                      `json:"variable_key,omitempty"`
	Title       string                      `json:"title"`
	Query       string                      `json:"query"`
	Enabled     bool                        `json:"enabled"`
	Description string                      `json:"description,omitempty"`
	Identity    JobMonitoringIdentityConfig `json:"identity,omitempty"`
}

type JobMonitoringIdentityConfig struct {
	TargetVariable string   `json:"target_variable,omitempty"`
	SubjectType    string   `json:"subject_type,omitempty"`
	ValueFrom      string   `json:"value_from,omitempty"`
	Labels         []string `json:"labels,omitempty"`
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
	SortBy       string `json:"sort_by"`
	Formatter    string `json:"formatter,omitempty"`
	MetricTitle  string `json:"metric_title,omitempty"`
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
	Formatter   string `json:"formatter,omitempty"`
	Unit        string `json:"unit,omitempty"`
	ValueType   string `json:"value_type,omitempty"`
	Emphasis    string `json:"emphasis,omitempty"`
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
	Unit             string                         `json:"unit,omitempty"`
	StorageKind      string                         `json:"storage_kind,omitempty"`
	Collection       bool                           `json:"collection,omitempty"`
	SortExpression   string                         `json:"sort_expression,omitempty"`
	SortField        string                         `json:"sort_field,omitempty"`
	Width            int                            `json:"width,omitempty"`
	MinWidth         int                            `json:"min_width,omitempty"`
	Fixed            string                         `json:"fixed,omitempty"`
	Sortable         bool                           `json:"sortable"`
	SortKey          string                         `json:"sort_key,omitempty"`
	TooltipTemplate  string                         `json:"tooltip_template,omitempty"`
	TooltipVariables []JobMonitoringTooltipVariable `json:"tooltip_variables,omitempty"`
}

type JobMonitoringAggregationAction struct {
	Op             string   `json:"op"`
	Target         string   `json:"target,omitempty"`
	TargetVariable string   `json:"target_variable,omitempty"`
	Label          string   `json:"label,omitempty"`
	Labels         []string `json:"labels,omitempty"`
	Value          string   `json:"value,omitempty"`
	Source         string   `json:"source,omitempty"`
	Accuracy       string   `json:"accuracy,omitempty"`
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
	JobID              string       `json:"job_id"`
	User               string       `json:"user"`
	Users              []string     `json:"users"`
	JobName            string       `json:"job_name"`
	State              string       `json:"state"`
	Partition          string       `json:"partition"`
	Programs           []string     `json:"programs"`
	Sources            []string     `json:"sources"`
	Nodes              []string     `json:"nodes"`
	Roles              []string     `json:"roles"`
	CPU                float64      `json:"cpu"`
	AllocatedCPU       *float64     `json:"allocated_cpu,omitempty"`
	CPUUsagePercent    *float64     `json:"cpu_usage_percent,omitempty"`
	AllocationSource   string       `json:"allocation_source"`
	AllocationAccuracy string       `json:"allocation_accuracy"`
	AllocationHelp     string       `json:"allocation_help"`
	Memory             float64      `json:"memory"`
	AllocatedMemory    *float64     `json:"allocated_memory,omitempty"`
	MemoryLimitSet     bool         `json:"memory_limit_set"`
	ReadBPS            float64      `json:"read_bps"`
	WriteBPS           float64      `json:"write_bps"`
	Processes          float64      `json:"processes"`
	AllocatedGPU       *float64     `json:"allocated_gpu,omitempty"`
	GPUMemory          float64      `json:"gpu_memory"`
	GPUProcesses       float64      `json:"gpu_processes"`
	GPUUsagePercent    *float64     `json:"gpu_usage_percent,omitempty"`
	GPUIndexes         []string     `json:"gpu_indexes"`
	GPUUUIDs           []string     `json:"gpu_uuids"`
	GPUProcessNames    []string     `json:"gpu_process_names"`
	SubmitTime         *time.Time   `json:"submit_time,omitempty"`
	StartTime          *time.Time   `json:"start_time,omitempty"`
	ElapsedSeconds     *float64     `json:"elapsed_seconds,omitempty"`
	QueueSeconds       *float64     `json:"queue_seconds,omitempty"`
	TimeLimitSeconds   *float64     `json:"time_limit_seconds,omitempty"`
	TimeLeftSeconds    *float64     `json:"time_left_seconds,omitempty"`
	Health             string       `json:"health"`
	HealthMessage      string       `json:"health_message"`
	ObservedAt         *time.Time   `json:"observed_at"`
	Values             models.JSONB `json:"values"`
}

type JobMonitoringRecord struct {
	ID         string       `json:"id"`
	Labels     models.JSONB `json:"labels"`
	Values     models.JSONB `json:"values"`
	Status     string       `json:"status,omitempty"`
	ObservedAt *time.Time   `json:"observed_at,omitempty"`
}

type JobMonitoringResponse struct {
	ClusterID     uint                             `json:"cluster_id"`
	Source        string                           `json:"source"`
	CacheKey      string                           `json:"cache_key"`
	CacheHit      bool                             `json:"cache_hit"`
	ObservedAt    *time.Time                       `json:"observed_at"`
	RateWindow    string                           `json:"rate_window"`
	Total         int                              `json:"total"`
	Page          int                              `json:"page"`
	PageSize      int                              `json:"page_size"`
	Summary       JobMonitoringSummary             `json:"summary"`
	SummaryValues models.JSONB                     `json:"summary_values"`
	Config        JobMonitoringViewConfig          `json:"config"`
	Records       []JobMonitoringRecord            `json:"records"`
	TopResults    map[string][]JobMonitoringRecord `json:"top_results"`
	Items         []JobMonitoringItem              `json:"-"`
	Message       string                           `json:"message"`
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
	QueryIdentities  map[string]JobMonitoringIdentityConfig
	DerivedFields    []JobMonitoringDerivedField
	AggregationRules map[string]JobMonitoringAggregationRule
	SupportQueries   map[string]JobMonitoringSupportQuery
	TopConfigs       []JobMonitoringTopConfig
	SummaryConfigs   []JobMonitoringSummaryConfig
	Fields           map[string]JobMonitoringFieldDefinition
	ValidJobStates   map[string]struct{}
}

type jobAggregation struct {
	item           JobMonitoringItem
	variableValues models.JSONB
	variableSets   map[string]map[string]struct{}
	users          map[string]struct{}
	nodes          map[string]struct{}
	roles          map[string]struct{}
	programs       map[string]struct{}
	sources        map[string]struct{}
	gpuIdx         map[string]struct{}
	gpus           map[string]struct{}
	gpuProcs       map[string]struct{}
	gpuUtil        map[string]float64
	sets           map[string]map[string]struct{}
	touched        bool
}

type gpuDeviceSnapshot struct {
	index       string
	utilization float64
}

type jobMonitoringRequest struct {
	User      string
	Node      string
	SortBy    string
	SortOrder string
	Page      int
	PageSize  int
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
	req, err := parseJobMonitoringRequest(c, jobConfig)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	cacheKey := jobMonitoringCacheKey(cluster.ID, req.User, req.Node, req.SortBy, req.SortOrder, req.Page, req.PageSize, jobConfig.RateWindow, jobMonitoringConfigSignature(jobConfig))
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
		Page:          req.Page,
		PageSize:      req.PageSize,
		SummaryValues: models.JSONB{},
		Records:       []JobMonitoringRecord{},
		TopResults:    map[string][]JobMonitoringRecord{},
		Items:         []JobMonitoringItem{},
	}
	if err := fillJobMonitoringResponse(c, dataSource, cluster, jobConfig, req.User, req.Node, req.SortBy, req.SortOrder, req.Page, req.PageSize, &response); err != nil {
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
		setJobAggregationFinalVariableValues(group)
		if group.item.User == "" && len(group.item.Users) > 0 {
			group.item.User = group.item.Users[0]
		}
		applyJobAllocation(&group.item)
		group.item.Values = mergeJobMonitoringValues(group.item.Values, group.variableValues)
		applyJobDerivedFields(&group.item, config)
		group.item.Values = mergeJobMonitoringValues(jobMonitoringItemValues(group.item, config), group.variableValues)
		items = append(items, group.item)
	}
	applyJobSummaryConfigs(&response.Summary, items, config)
	response.Total = len(items)
	response.SummaryValues = jobMonitoringSummaryValues(response.Summary, config)
	response.TopResults = jobMonitoringTopResults(items, config)
	response.Items = pageJobs(sortJobs(items, sortBy, sortOrder, config), page, pageSize)
	response.Records = jobMonitoringRecords(response.Items, config)
	return nil
}

func parseJobMonitoringRequest(c *gin.Context, config jobMetricConfig) (jobMonitoringRequest, error) {
	req := jobMonitoringRequest{
		User:      strings.TrimSpace(c.Query("user")),
		Node:      strings.TrimSpace(c.Query("node")),
		SortBy:    strings.TrimSpace(c.Query("sort")),
		SortOrder: strings.ToLower(strings.TrimSpace(c.Query("sort_order"))),
		Page:      queryInt(c, "page", 1),
		PageSize:  queryInt(c, "page_size", queryInt(c, "limit", 50)),
	}
	if err := validateJobMonitoringFilterValue("user", req.User); err != nil {
		return req, err
	}
	if err := validateJobMonitoringFilterValue("node", req.Node); err != nil {
		return req, err
	}
	if req.SortBy == "" {
		req.SortBy = defaultJobMonitoringSort(config)
	}
	if !jobMonitoringAllowedSorts(config)[req.SortBy] {
		return req, fmt.Errorf("unsupported job monitoring sort: %s", req.SortBy)
	}
	if req.SortOrder != "asc" {
		req.SortOrder = "desc"
	}
	if req.Page <= 0 {
		req.Page = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 50
	}
	if req.PageSize > 500 {
		req.PageSize = 500
	}
	return req, nil
}

func validateJobMonitoringFilterValue(name string, value string) error {
	if len(value) > 128 {
		return fmt.Errorf("%s filter is too long", name)
	}
	for _, char := range value {
		if char < 32 || char == 127 {
			return fmt.Errorf("%s filter contains control characters", name)
		}
	}
	return nil
}

func defaultJobMonitoringSort(config jobMetricConfig) string {
	for _, item := range config.View.SortOptions {
		if strings.TrimSpace(item.Value) != "" {
			return item.Value
		}
	}
	return "cpu"
}

func jobMonitoringAllowedSorts(config jobMetricConfig) map[string]bool {
	allowed := map[string]bool{
		"cpu":                true,
		"cpu_usage":          true,
		"allocated_cpu":      true,
		"memory":             true,
		"allocated_memory":   true,
		"read":               true,
		"write":              true,
		"io":                 true,
		"processes":          true,
		"allocated_gpu":      true,
		"gpu_memory":         true,
		"gpu_processes":      true,
		"gpu_usage":          true,
		"submit_time":        true,
		"start_time":         true,
		"elapsed_seconds":    true,
		"queue_seconds":      true,
		"time_limit_seconds": true,
		"time_left_seconds":  true,
	}
	for key := range config.Fields {
		allowed[key] = true
	}
	for _, item := range config.View.SortOptions {
		if value := strings.TrimSpace(item.Value); value != "" {
			allowed[value] = true
		}
	}
	for _, item := range config.View.Columns {
		if item.Sortable {
			if value := strings.TrimSpace(item.SortKey); value != "" {
				allowed[value] = true
			}
			if value := strings.TrimSpace(item.Key); value != "" {
				allowed[value] = true
			}
		}
	}
	for _, item := range config.TopConfigs {
		if value := strings.TrimSpace(item.SortBy); value != "" {
			allowed[value] = true
		}
	}
	return allowed
}

func applyJobMetricSample(groups map[string]*jobAggregation, config jobMetricConfig, kind string, sample PrometheusQueryResult, gpuDevices map[string]gpuDeviceSnapshot, rule JobMonitoringAggregationRule) {
	jobID := jobMonitoringSampleIdentity(config, kind, sample)
	if jobID == "" {
		return
	}
	group := groups[jobID]
	if group == nil {
		group = &jobAggregation{
			item: JobMonitoringItem{
				JobID: jobID,
			},
			variableValues: models.JSONB{"job.id": jobID},
			variableSets:   map[string]map[string]struct{}{},
			users:          map[string]struct{}{},
			nodes:          map[string]struct{}{},
			roles:          map[string]struct{}{},
			programs:       map[string]struct{}{},
			sources:        map[string]struct{}{},
			gpuIdx:         map[string]struct{}{},
			gpus:           map[string]struct{}{},
			gpuProcs:       map[string]struct{}{},
			gpuUtil:        map[string]float64{},
			sets:           map[string]map[string]struct{}{},
		}
		groups[jobID] = group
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
		setJobAggregationVariableNumber(group, action.TargetVariable, value, false)
	case "set_field_if_zero":
		setJobNumericField(&group.item, config, action.Target, value, true)
		setJobAggregationVariableNumber(group, action.TargetVariable, value, true)
	case "set_allocated_cpu":
		allocatedCPU := value
		setJobNumericField(&group.item, config, "allocated_cpu", allocatedCPU, false)
		setJobAggregationVariableNumber(group, action.TargetVariable, allocatedCPU, false)
		group.item.AllocationSource = action.Source
		group.item.AllocationAccuracy = defaultString(action.Accuracy, "job")
	case "set_allocated_memory":
		allocatedMemory := value
		setJobNumericField(&group.item, config, "allocated_memory", allocatedMemory, false)
		setJobAggregationVariableNumber(group, action.TargetVariable, allocatedMemory, false)
		group.item.MemoryLimitSet = allocatedMemory > 0
	case "set_time_field":
		setJobTimeField(&group.item, config, action.Target, value)
		setJobAggregationVariableTime(group, action.TargetVariable, value)
	case "collect_from_label":
		collectJobLabel(group, action.Target, resolveJobAggregationLabel(action.Label, config), sample)
		collectJobVariableLabel(group, action.TargetVariable, resolveJobAggregationLabel(action.Label, config), sample)
	case "collect_instance_hostname":
		if node := hostnameFromInstance(sample.Metric["instance"]); node != "" {
			collectJobSet(group, action.Target, node)
			collectJobVariableSet(group, action.TargetVariable, node)
		}
	case "set_from_label":
		if jobAggregationSchedulerLabelUsable(config, kind, action.Target, sample) {
			text := strings.TrimSpace(sample.Metric[resolveJobAggregationLabel(action.Label, config)])
			setJobStringField(&group.item, config, action.Target, text, false)
			setJobAggregationVariableString(group, action.TargetVariable, text, false)
		}
	case "set_from_label_if_empty":
		if jobAggregationSchedulerLabelUsable(config, kind, action.Target, sample) {
			text := strings.TrimSpace(sample.Metric[resolveJobAggregationLabel(action.Label, config)])
			setJobStringField(&group.item, config, action.Target, text, true)
			setJobAggregationVariableString(group, action.TargetVariable, text, true)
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
			setJobAggregationVariableString(group, action.TargetVariable, jobName, true)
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
			collectJobVariableSet(group, action.TargetVariable, value)
		}
	case "touch":
		group.touched = true
	case "update_observed_at":
		if observedAt := prometheusSampleTimestamp(sample); observedAt != nil {
			if group.item.ObservedAt == nil || observedAt.After(*group.item.ObservedAt) {
				group.item.ObservedAt = observedAt
				setJobAggregationVariableValue(group, action.TargetVariable, observedAt)
			}
		}
	}
}

func setJobAggregationVariableNumber(group *jobAggregation, variableKey string, value float64, onlyIfZero bool) {
	if !isFiniteFloat(value) {
		return
	}
	if onlyIfZero {
		if current, ok := jobAggregationVariableNumber(group, variableKey); ok && current > 0 {
			return
		}
	}
	setJobAggregationVariableValue(group, variableKey, value)
}

func setJobAggregationVariableTime(group *jobAggregation, variableKey string, value float64) {
	if ts := unixSecondsTime(value); ts != nil {
		setJobAggregationVariableValue(group, variableKey, ts)
	}
}

func setJobAggregationVariableString(group *jobAggregation, variableKey string, value string, onlyIfEmpty bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	variableKey = strings.TrimSpace(variableKey)
	if onlyIfEmpty && variableKey != "" {
		if current, ok := group.variableValues[variableKey]; ok && strings.TrimSpace(fmt.Sprint(current)) != "" {
			return
		}
	}
	setJobAggregationVariableValue(group, variableKey, value)
}

func setJobAggregationVariableValue(group *jobAggregation, variableKey string, value any) {
	variableKey = strings.TrimSpace(variableKey)
	if variableKey == "" {
		return
	}
	if group.variableValues == nil {
		group.variableValues = models.JSONB{}
	}
	group.variableValues[variableKey] = value
}

func jobAggregationVariableNumber(group *jobAggregation, variableKey string) (float64, bool) {
	variableKey = strings.TrimSpace(variableKey)
	if variableKey == "" || group.variableValues == nil {
		return 0, false
	}
	switch value := group.variableValues[variableKey].(type) {
	case float64:
		return value, true
	case float32:
		return float64(value), true
	case int:
		return float64(value), true
	case int64:
		return float64(value), true
	default:
		return 0, false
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

func collectJobVariableLabel(group *jobAggregation, variableKey string, label string, sample PrometheusQueryResult) {
	if label == "" {
		return
	}
	collectJobVariableSet(group, variableKey, strings.TrimSpace(sample.Metric[label]))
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
	case "users":
		group.users[value] = struct{}{}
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

func collectJobVariableSet(group *jobAggregation, variableKey string, value string) {
	variableKey = strings.TrimSpace(variableKey)
	value = strings.TrimSpace(value)
	if variableKey == "" || value == "" {
		return
	}
	if group.variableSets == nil {
		group.variableSets = map[string]map[string]struct{}{}
	}
	if group.variableSets[variableKey] == nil {
		group.variableSets[variableKey] = map[string]struct{}{}
	}
	group.variableSets[variableKey][value] = struct{}{}
	setJobAggregationVariableValue(group, variableKey, sortedSet(group.variableSets[variableKey]))
}

func setJobAggregationFinalVariableValues(group *jobAggregation) {
	setJobAggregationVariableValue(group, "job.users", group.item.Users)
	setJobAggregationVariableValue(group, "job.nodes", group.item.Nodes)
	setJobAggregationVariableValue(group, "job.roles", group.item.Roles)
	setJobAggregationVariableValue(group, "job.programs", group.item.Programs)
	setJobAggregationVariableValue(group, "job.sources", group.item.Sources)
	setJobAggregationVariableValue(group, "job.gpu_process_names", group.item.GPUProcessNames)
	if len(group.item.GPUIndexes) > 0 {
		setJobAggregationVariableValue(group, "job.gpu_identity", group.item.GPUIndexes)
	} else {
		setJobAggregationVariableValue(group, "job.gpu_identity", group.item.GPUUUIDs)
	}
	if group.item.GPUUsagePercent != nil {
		setJobAggregationVariableValue(group, "job.gpu_usage_percent", *group.item.GPUUsagePercent)
	}
}

func mergeJobMonitoringValues(values models.JSONB, generated models.JSONB) models.JSONB {
	if values == nil {
		values = models.JSONB{}
	}
	for key, value := range generated {
		if strings.TrimSpace(key) == "" {
			continue
		}
		if _, exists := values[key]; exists {
			continue
		}
		values[key] = value
	}
	return values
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

func jobMonitoringItemValues(item JobMonitoringItem, config jobMetricConfig) models.JSONB {
	values := models.JSONB{}
	for key, field := range config.Fields {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(field.Field) == "" {
			continue
		}
		if value, ok := jobMonitoringItemJSONValue(item, field.Field); ok {
			values[key] = value
		}
	}
	for _, column := range config.View.Columns {
		if !column.Enabled || strings.TrimSpace(column.Key) == "" {
			continue
		}
		key := column.Key
		field := jobMonitoringStorageField(config, key)
		if key == "gpu_identity" {
			if len(item.GPUIndexes) > 0 {
				values[key] = item.GPUIndexes
			} else {
				values[key] = item.GPUUUIDs
			}
			continue
		}
		if value, ok := jobMonitoringItemJSONValue(item, field); ok {
			values[key] = value
		}
	}
	return values
}

func jobMonitoringItemJSONValue(item JobMonitoringItem, field string) (any, bool) {
	if value, ok := jobMonitoringValue(item, jobMetricConfig{}, field); ok {
		return value, true
	}
	return nil, false
}

func jobMonitoringValue(item JobMonitoringItem, config jobMetricConfig, key string) (any, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, false
	}
	if item.Values != nil {
		if value, ok := item.Values[key]; ok {
			return value, true
		}
	}
	if definition, ok := config.Fields[key]; ok {
		if value, ok := jobMonitoringStructValue(item, definition.Field); ok {
			return value, true
		}
	}
	if value, ok := jobMonitoringStructValue(item, key); ok {
		return value, true
	}
	return nil, false
}

func jobMonitoringStructValue(item JobMonitoringItem, field string) (any, bool) {
	structField := jobMonitoringItemValueField(reflect.ValueOf(item), field)
	if !structField.IsValid() {
		return nil, false
	}
	switch structField.Kind() {
	case reflect.String:
		return structField.String(), true
	case reflect.Bool:
		return structField.Bool(), true
	case reflect.Float64:
		return structField.Float(), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return structField.Int(), true
	case reflect.Slice:
		values := make([]string, 0, structField.Len())
		for i := 0; i < structField.Len(); i++ {
			values = append(values, fmt.Sprint(structField.Index(i).Interface()))
		}
		return values, true
	case reflect.Pointer:
		if structField.IsNil() {
			return nil, true
		}
		if structField.Type() == reflect.TypeOf((*time.Time)(nil)) {
			return structField.Interface().(*time.Time), true
		}
		if structField.Type().Elem().Kind() == reflect.Float64 {
			return structField.Elem().Float(), true
		}
	}
	return nil, false
}

func jobMonitoringNumericValue(item JobMonitoringItem, config jobMetricConfig, key string) (float64, bool) {
	value, ok := jobMonitoringValue(item, config, key)
	if !ok || value == nil {
		return 0, false
	}
	switch typed := value.(type) {
	case float64:
		return typed, isFiniteFloat(typed)
	case float32:
		value := float64(typed)
		return value, isFiniteFloat(value)
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil && isFiniteFloat(parsed)
	case *time.Time:
		if typed == nil || typed.IsZero() {
			return 0, false
		}
		return float64(typed.Unix()), true
	case time.Time:
		if typed.IsZero() {
			return 0, false
		}
		return float64(typed.Unix()), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed, err == nil && isFiniteFloat(parsed)
	default:
		return 0, false
	}
}

func jobMonitoringRecords(items []JobMonitoringItem, config jobMetricConfig) []JobMonitoringRecord {
	records := make([]JobMonitoringRecord, 0, len(items))
	for _, item := range items {
		records = append(records, jobMonitoringRecord(item, config))
	}
	return records
}

func jobMonitoringRecord(item JobMonitoringItem, config jobMetricConfig) JobMonitoringRecord {
	values := item.Values
	if len(values) == 0 {
		values = jobMonitoringItemValues(item, config)
	}
	return JobMonitoringRecord{
		ID: item.JobID,
		Labels: models.JSONB{
			"job_id":    item.JobID,
			"user":      item.User,
			"state":     item.State,
			"partition": item.Partition,
			"nodes":     item.Nodes,
			"roles":     item.Roles,
		},
		Values:     values,
		Status:     item.Health,
		ObservedAt: item.ObservedAt,
	}
}

func jobMonitoringSummaryValues(summary JobMonitoringSummary, config jobMetricConfig) models.JSONB {
	values := models.JSONB{}
	for _, item := range config.SummaryConfigs {
		if !item.Enabled || strings.TrimSpace(item.Target) == "" {
			continue
		}
		if value, ok := jobMonitoringSummaryJSONValue(summary, item.Target); ok {
			values[item.Target] = value
			if item.VariableKey != "" {
				values[item.VariableKey] = value
			}
			if item.Key != "" {
				values[item.Key] = value
			}
		}
	}
	return values
}

func jobMonitoringSummaryJSONValue(summary JobMonitoringSummary, field string) (any, bool) {
	value := reflect.ValueOf(summary)
	structField := jobMonitoringItemValueField(value, field)
	if !structField.IsValid() {
		return nil, false
	}
	switch structField.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return structField.Int(), true
	case reflect.Float64:
		return structField.Float(), true
	default:
		return nil, false
	}
}

func jobMonitoringTopResults(items []JobMonitoringItem, config jobMetricConfig) map[string][]JobMonitoringRecord {
	results := map[string][]JobMonitoringRecord{}
	for _, item := range config.TopConfigs {
		if !item.Enabled || strings.TrimSpace(item.Key) == "" {
			continue
		}
		limit := item.Limit
		if limit <= 0 {
			limit = 5
		}
		if item.PositiveOnly {
			results[item.Key] = jobMonitoringRecords(topPositiveJobs(items, item.SortBy, limit, config), config)
			continue
		}
		results[item.Key] = jobMonitoringRecords(topJobs(items, item.SortBy, limit, config), config)
	}
	return results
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

func jobMonitoringQueryIdentityMap(queries []JobMonitoringQuery) map[string]JobMonitoringIdentityConfig {
	result := map[string]JobMonitoringIdentityConfig{}
	for _, query := range queries {
		kind := strings.TrimSpace(query.Kind)
		if kind == "" || len(query.Identity.Labels) == 0 {
			continue
		}
		result[kind] = query.Identity
	}
	return result
}

func jobMonitoringSampleIdentity(config jobMetricConfig, kind string, sample PrometheusQueryResult) string {
	identity, ok := config.QueryIdentities[strings.TrimSpace(kind)]
	if !ok || len(identity.Labels) == 0 {
		return ""
	}
	switch strings.TrimSpace(identity.ValueFrom) {
	case "", "labels":
		for _, label := range identity.Labels {
			value := strings.TrimSpace(sample.Metric[resolveJobAggregationLabel(label, config)])
			if value != "" {
				return value
			}
		}
	}
	return ""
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
		QueryIdentities:  jobMonitoringQueryIdentityMap(queries),
		DerivedFields:    derivedFields,
		AggregationRules: jobMonitoringAggregationRuleMap(aggregationRules),
		SupportQueries:   jobMonitoringSupportQueryMap(supportQueries),
		TopConfigs:       topConfigs,
		SummaryConfigs:   summaryConfigs,
		Fields:           jobMonitoringFieldDefinitionMap(fields),
		ValidJobStates:   defaultJobMonitoringValidStates(),
	}
}

func validateJobMonitoringTemplateConfig(config models.JSONB) error {
	raw, ok := jsonMap(config["job_monitoring"])
	if !ok {
		return fmt.Errorf("job_monitoring config is required")
	}
	if err := validateJobMonitoringConfigArray(raw, "columns", validateJobMonitoringColumnConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "queries", validateJobMonitoringQueryConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "derived_fields", validateJobMonitoringDerivedFieldConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "top_configs", validateJobMonitoringTopConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "summary_configs", validateJobMonitoringSummaryConfig); err != nil {
		return err
	}
	return nil
}

func validateJobMonitoringConfigArray(config map[string]any, key string, validate func(int, map[string]any) error) error {
	raw := config[key]
	if raw == nil {
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		return fmt.Errorf("job_monitoring.%s must be an array", key)
	}
	for index, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			return fmt.Errorf("job_monitoring.%s[%d] must be an object", key, index)
		}
		if err := validate(index, item); err != nil {
			return err
		}
	}
	return nil
}

func validateJobMonitoringColumnConfig(index int, item map[string]any) error {
	key := strings.TrimSpace(configText(item, "key"))
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.columns[%d].key", index), key); err != nil {
		return err
	}
	if formatter := strings.TrimSpace(configText(item, "formatter")); formatter != "" && !jobMonitoringAllowedFormatters()[formatter] {
		return fmt.Errorf("job_monitoring.columns[%d].formatter is unsupported: %s", index, formatter)
	}
	if sortKey := strings.TrimSpace(configText(item, "sort_key")); sortKey != "" {
		if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.columns[%d].sort_key", index), sortKey); err != nil {
			return err
		}
	}
	for _, widthKey := range []string{"width", "min_width"} {
		if value, ok := item[widthKey]; ok && value != nil {
			width := configInteger(item, widthKey, 0)
			if width < 0 || width > 600 {
				return fmt.Errorf("job_monitoring.columns[%d].%s must be between 0 and 600", index, widthKey)
			}
		}
	}
	if fixed := strings.TrimSpace(configText(item, "fixed")); fixed != "" && fixed != "left" && fixed != "right" {
		return fmt.Errorf("job_monitoring.columns[%d].fixed must be left or right", index)
	}
	return validateJobMonitoringTooltipVariables(fmt.Sprintf("job_monitoring.columns[%d]", index), item["tooltip_variables"])
}

func validateJobMonitoringQueryConfig(index int, item map[string]any) error {
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.queries[%d].kind", index), strings.TrimSpace(configText(item, "kind"))); err != nil {
		return err
	}
	if configBool(item, "enabled", true) && strings.TrimSpace(configText(item, "query")) == "" {
		return fmt.Errorf("job_monitoring.queries[%d].query is required when enabled", index)
	}
	return nil
}

func validateJobMonitoringDerivedFieldConfig(index int, item map[string]any) error {
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.derived_fields[%d].key", index), strings.TrimSpace(configText(item, "key"))); err != nil {
		return err
	}
	fieldType := strings.TrimSpace(configText(item, "type"))
	switch fieldType {
	case "expression", "rules", "template", "":
		return nil
	default:
		return fmt.Errorf("job_monitoring.derived_fields[%d].type is unsupported: %s", index, fieldType)
	}
}

func validateJobMonitoringTopConfig(index int, item map[string]any) error {
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.top_configs[%d].key", index), strings.TrimSpace(configText(item, "key"))); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.top_configs[%d].sort_by", index), strings.TrimSpace(configText(item, "sort_by"))); err != nil {
		return err
	}
	if formatter := strings.TrimSpace(configText(item, "formatter")); formatter != "" && !jobMonitoringAllowedFormatters()[formatter] {
		return fmt.Errorf("job_monitoring.top_configs[%d].formatter is unsupported: %s", index, formatter)
	}
	if limit := configInteger(item, "limit", 5); limit < 1 || limit > 50 {
		return fmt.Errorf("job_monitoring.top_configs[%d].limit must be between 1 and 50", index)
	}
	return nil
}

func validateJobMonitoringSummaryConfig(index int, item map[string]any) error {
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.summary_configs[%d].key", index), strings.TrimSpace(configText(item, "key"))); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.summary_configs[%d].target", index), strings.TrimSpace(configText(item, "target"))); err != nil {
		return err
	}
	if formatter := strings.TrimSpace(configText(item, "formatter")); formatter != "" && !jobMonitoringAllowedFormatters()[formatter] {
		return fmt.Errorf("job_monitoring.summary_configs[%d].formatter is unsupported: %s", index, formatter)
	}
	op := strings.TrimSpace(configText(item, "op"))
	switch op {
	case "count", "count_unique", "sum", "count_where", "count_missing", "":
		return nil
	default:
		return fmt.Errorf("job_monitoring.summary_configs[%d].op is unsupported: %s", index, op)
	}
}

func validateJobMonitoringTooltipVariables(path string, raw any) error {
	if raw == nil {
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		return fmt.Errorf("%s.tooltip_variables must be an array", path)
	}
	for index, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			return fmt.Errorf("%s.tooltip_variables[%d] must be an object", path, index)
		}
		if err := validateJobMonitoringConfigKey(fmt.Sprintf("%s.tooltip_variables[%d].name", path, index), strings.TrimSpace(configText(item, "name"))); err != nil {
			return err
		}
		if err := validateJobMonitoringConfigKey(fmt.Sprintf("%s.tooltip_variables[%d].source", path, index), strings.TrimSpace(configText(item, "source"))); err != nil {
			return err
		}
		if formatter := strings.TrimSpace(configText(item, "format")); formatter != "" && !jobMonitoringAllowedFormatters()[formatter] {
			return fmt.Errorf("%s.tooltip_variables[%d].format is unsupported: %s", path, index, formatter)
		}
	}
	return nil
}

func validateJobMonitoringConfigKey(path string, value string) error {
	if value == "" {
		return fmt.Errorf("%s is required", path)
	}
	if !jobMonitoringConfigKeyPattern.MatchString(value) {
		return fmt.Errorf("%s must be an ASCII identifier", path)
	}
	return nil
}

func jobMonitoringAllowedFormatters() map[string]bool {
	return map[string]bool{
		"list":                      true,
		"time":                      true,
		"duration":                  true,
		"cores":                     true,
		"cores_optional":            true,
		"percent":                   true,
		"bytes":                     true,
		"bytes_optional":            true,
		"rate":                      true,
		"integer":                   true,
		"integer_positive_optional": true,
		"gpu_optional":              true,
		"gpu_identity":              true,
		"number":                    true,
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
		queryConfig := resolveJobMonitoringQueryConfig(configText(item, "variable_key"))
		if queryConfig.Kind == "" || queryConfig.Query == "" {
			continue
		}
		queries = append(queries, JobMonitoringQuery{
			Kind:        queryConfig.Kind,
			VariableKey: queryConfig.VariableKey,
			Title:       defaultString(queryConfig.Title, defaultJobMonitoringQueryTitle(queryConfig.Kind)),
			Query:       queryConfig.Query,
			Enabled:     configBool(item, "enabled", true),
			Description: queryConfig.Description,
			Identity:    queryConfig.Identity,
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
	Identity    JobMonitoringIdentityConfig
	Order       int
}

func resolveJobMonitoringQueryConfig(variableKey string) jobMonitoringQueryVariable {
	variableKey = strings.TrimSpace(variableKey)
	if variableKey != "" {
		if item, ok := jobMonitoringQueryVariableByKey(variableKey); ok {
			return item
		}
	}
	return jobMonitoringQueryVariable{}
}

func jobMonitoringQueryVariableByKey(key string) (jobMonitoringQueryVariable, bool) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return jobMonitoringQueryVariable{}, false
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND enabled = ? AND key = ?", platformVariableDefinitionSource, true, key).First(&variable).Error; err != nil {
		return jobMonitoringQueryVariable{}, false
	}
	item := jobMonitoringQueryVariableFromPlatformVariable(variable)
	return item, item.Kind != "" && item.Query != ""
}

func jobMonitoringQueryVariableFromPlatformVariable(variable models.PlatformVariable) jobMonitoringQueryVariable {
	return jobMonitoringQueryVariable{
		Kind:        configString(variable.Config, "kind", ""),
		VariableKey: variable.Key,
		Title:       defaultString(variable.Name, configString(variable.Config, "title", "")),
		Query:       configString(variable.Config, "query", ""),
		Description: defaultString(variable.Description, configString(variable.Config, "description", "")),
		Identity:    jobMonitoringIdentityConfigFromConfig(variable.Config["identity"]),
		Order:       configInt(variable.Config, "display_order", variable.Priority),
	}
}

func jobMonitoringIdentityConfigFromConfig(raw any) JobMonitoringIdentityConfig {
	item, ok := jsonMap(raw)
	if !ok {
		return JobMonitoringIdentityConfig{}
	}
	return JobMonitoringIdentityConfig{
		TargetVariable: configText(item, "target_variable"),
		SubjectType:    configText(item, "subject_type"),
		ValueFrom:      configText(item, "value_from"),
		Labels:         configTextList(item, "labels"),
	}
}

func jobMonitoringQueryVariables() []jobMonitoringQueryVariable {
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterKind: "metric_query",
		RuntimeType:   "job_monitoring",
		SourceKind:    "prometheus",
		SubjectType:   "job",
	})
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

type platformVariableSelector struct {
	ParameterKind string
	ParameterRole string
	RuntimeType   string
	SourceKind    string
	SubjectType   string
	DerivedField  *bool
}

func jobMonitoringVariablesBySchema(selector platformVariableSelector) []models.PlatformVariable {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return nil
	}
	query := database.DB.Where("definition_source = ? AND enabled = ?", platformVariableDefinitionSource, true)
	if value := strings.TrimSpace(selector.ParameterKind); value != "" {
		query = query.Where("config->>'parameter_kind' = ?", value)
	}
	if value := strings.TrimSpace(selector.ParameterRole); value != "" {
		query = query.Where("config->>'parameter_role' = ?", value)
	}
	if value := strings.TrimSpace(selector.RuntimeType); value != "" {
		query = query.Where("config->>'runtime_type' = ?", value)
	}
	if value := strings.TrimSpace(selector.SourceKind); value != "" {
		query = query.Where("config->>'source_kind' = ?", value)
	}
	if value := strings.TrimSpace(selector.SubjectType); value != "" {
		query = query.Where("config->>'subject_type' = ? OR scope_type = ?", value, value)
	}
	if selector.DerivedField != nil {
		query = query.Where("config->>'derived_field' = ?", strconv.FormatBool(*selector.DerivedField))
	}
	var variables []models.PlatformVariable
	err := query.Order("(config->>'display_order')::int ASC, priority ASC, id ASC").Find(&variables).Error
	if err != nil {
		return nil
	}
	return variables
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
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return defaults
	}
	byVariableKey := map[string]JobMonitoringAggregationRule{}
	for _, item := range defaults {
		if item.VariableKey != "" {
			byVariableKey[item.VariableKey] = item
		}
	}
	rules := make([]JobMonitoringAggregationRule, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		variableKey := configText(item, "variable_key")
		if variableKey == "" {
			continue
		}
		rule, ok := byVariableKey[variableKey]
		if !ok || rule.Kind == "" || len(rule.Actions) == 0 {
			continue
		}
		rules = append(rules, rule)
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
			Op:             op,
			Target:         configText(item, "target"),
			TargetVariable: configText(item, "target_variable"),
			Label:          configText(item, "label"),
			Labels:         configTextList(item, "labels"),
			Value:          configText(item, "value"),
			Source:         configText(item, "source"),
			Accuracy:       configText(item, "accuracy"),
		})
	}
	return actions
}

func defaultJobMonitoringAggregationRules() []JobMonitoringAggregationRule {
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterKind: "aggregation_rule",
		RuntimeType:   "job_monitoring",
		SourceKind:    "variable",
		SubjectType:   "job",
	})
	if len(variables) > 0 {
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
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterRole: "support",
		RuntimeType:   "job_monitoring",
		SubjectType:   "job",
	})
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
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterKind: "top",
		ParameterRole: "top",
		RuntimeType:   "job_monitoring",
		SubjectType:   "job",
	})
	configs := make([]JobMonitoringTopConfig, 0, len(variables))
	for _, variable := range variables {
		sortBy := configString(variable.Config, "sort_by", "")
		if sortBy == "" {
			continue
		}
		configs = append(configs, JobMonitoringTopConfig{
			Key:          variable.Key,
			Title:        defaultString(variable.Name, variable.Key),
			SortBy:       sortBy,
			Formatter:    configString(variable.Config, "formatter", defaultJobMonitoringTopFormatter(sortBy)),
			MetricTitle:  configString(variable.Config, "metric_title", defaultJobMonitoringTopMetricTitle(sortBy)),
			Limit:        maxInt(configInt(variable.Config, "limit", 5), 1),
			PositiveOnly: configBool(variable.Config, "positive_only", false),
			Enabled:      configBool(variable.Config, "display_enabled", true),
		})
	}
	return configs
}

func defaultJobMonitoringSummaryConfigs() []JobMonitoringSummaryConfig {
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterKind: "summary",
		ParameterRole: "summary",
		RuntimeType:   "job_monitoring",
		SubjectType:   "job",
	})
	if len(variables) == 0 {
		return nil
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
			Formatter:   configString(variable.Config, "formatter", defaultJobMonitoringFormatter(variable.ValueType, variable.Unit)),
			Unit:        variable.Unit,
			ValueType:   variable.ValueType,
			Emphasis:    configString(variable.Config, "emphasis", defaultJobMonitoringSummaryEmphasis(target)),
			Enabled:     configBool(variable.Config, "display_enabled", true),
		})
	}
	if len(configs) == 0 {
		return nil
	}
	return configs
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
			if item.VariableKey != "" {
				byKey[item.VariableKey] = item
			}
		}
		columns := make([]JobMonitoringColumn, 0, len(items))
		for _, rawItem := range items {
			item, ok := rawItem.(map[string]any)
			if !ok {
				continue
			}
			variableKey := configText(item, "variable_key")
			key := defaultString(configText(item, "key"), variableKey)
			if key == "" && variableKey == "" {
				continue
			}
			column, ok := byKey[defaultString(variableKey, key)]
			if !ok && key != "" {
				column, ok = byKey[key]
			}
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
			title = key
		}
		columns = append(columns, JobMonitoringColumn{
			Key:              key,
			VariableKey:      configText(item, "variable_key"),
			Title:            title,
			Enabled:          configBool(item, "enabled", true),
			Formatter:        configText(item, "formatter"),
			ValueType:        configText(item, "value_type"),
			Unit:             configText(item, "unit"),
			Width:            configInteger(item, "width", 0),
			MinWidth:         configInteger(item, "min_width", 0),
			Fixed:            configText(item, "fixed"),
			Sortable:         configBool(item, "sortable", true),
			SortKey:          configText(item, "sort_key"),
			TooltipTemplate:  configText(item, "tooltip_template"),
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
				VariableKey:      field.VariableKey,
				Title:            field.Title,
				Enabled:          field.Enabled,
				Formatter:        field.Formatter,
				ValueType:        field.ValueType,
				Unit:             field.Unit,
				Width:            field.Width,
				MinWidth:         field.MinWidth,
				Fixed:            field.Fixed,
				Sortable:         field.Sortable,
				SortKey:          field.SortKey,
				TooltipTemplate:  field.TooltipTemplate,
				TooltipVariables: field.TooltipVariables,
			})
		}
		return columns
	}
	return nil
}

func defaultJobMonitoringFieldDefinitions() []JobMonitoringFieldDefinition {
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterKind: "object_field",
		RuntimeType:   "job_monitoring",
		SourceKind:    "variable",
		SubjectType:   "job",
	})
	if len(variables) == 0 {
		return nil
	}
	fields := make([]JobMonitoringFieldDefinition, 0, len(variables))
	for _, variable := range variables {
		field := configString(variable.Config, "field", "")
		if field == "" {
			continue
		}
		if configString(variable.Config, "query", "") != "" || jsonArrayConfigLen(variable.Config, "actions") > 0 || configBool(variable.Config, "derived_field", false) || configString(variable.Config, "target", "") != "" || configString(variable.Config, "op", "") != "" {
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
			Unit:             variable.Unit,
			StorageKind:      defaultString(configString(variable.Config, "storage_kind", ""), jobMonitoringStorageKind(field)),
			Collection:       configBool(variable.Config, "collection", jobMonitoringFieldIsCollection(field)),
			SortExpression:   configString(variable.Config, "sort_expression", ""),
			SortField:        configString(variable.Config, "sort_field", ""),
			Width:            configInt(variable.Config, "width", 0),
			MinWidth:         configInt(variable.Config, "min_width", defaultJobMonitoringColumnMinWidth(field)),
			Fixed:            configString(variable.Config, "fixed", defaultJobMonitoringColumnFixed(field)),
			Sortable:         configBool(variable.Config, "sortable", true),
			SortKey:          defaultString(configString(variable.Config, "sort_key", ""), defaultJobMonitoringColumnSortKey(field)),
			TooltipTemplate:  configString(variable.Config, "tooltip_template", ""),
			TooltipVariables: jobTooltipVariablesFromConfig(variable.Config["tooltip_variables"]),
		})
	}
	return fields
}

func jsonArrayConfigLen(config models.JSONB, key string) int {
	value, ok := config[key]
	if !ok {
		return 0
	}
	items, ok := value.([]any)
	if !ok {
		return 0
	}
	return len(items)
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
	_ = columnKey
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
	if len(variables) == 0 {
		return nil
	}
	return variables
}

func defaultJobMonitoringDerivedFields() []JobMonitoringDerivedField {
	derived := true
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		RuntimeType:  "job_monitoring",
		SubjectType:  "job",
		DerivedField: &derived,
	})
	if len(variables) > 0 {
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
				Identity:    variable.Identity,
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

func defaultJobMonitoringFormatter(valueType string, unit string) string {
	switch unit {
	case "B":
		return "bytes"
	case "B/s":
		return "rate"
	case "cores":
		return "cores"
	case "%":
		return "percent"
	case "seconds":
		return "duration"
	}
	switch valueType {
	case "number":
		return "number"
	case "table":
		return "list"
	default:
		return ""
	}
}

func defaultJobMonitoringTopFormatter(sortBy string) string {
	switch sortBy {
	case "memory", "gpu_memory":
		return "bytes"
	case "read", "write", "io":
		return "rate"
	case "gpu_usage", "cpu_usage":
		return "percent"
	case "processes", "gpu_processes", "allocated_gpu":
		return "integer"
	default:
		return "cores"
	}
}

func defaultJobMonitoringTopMetricTitle(sortBy string) string {
	switch sortBy {
	case "memory":
		return "内存"
	case "io":
		return "IO"
	case "gpu_memory", "gpu_usage", "allocated_gpu":
		return "GPU"
	default:
		return "指标值"
	}
}

func defaultJobMonitoringSummaryEmphasis(target string) string {
	switch target {
	case "running_jobs", "active_users", "total_cpu", "total_memory":
		return "primary"
	case "idle_jobs", "overloaded_jobs", "unbounded_memory_jobs":
		return "risk"
	default:
		return ""
	}
}

func defaultJobMonitoringColumnMinWidth(field string) int {
	switch field {
	case "job_id":
		return 120
	case "user":
		return 130
	case "job_name":
		return 150
	case "nodes":
		return 220
	case "programs":
		return 140
	case "partition", "state":
		return 100
	case "roles":
		return 120
	case "submit_time", "start_time", "observed_at":
		return 170
	case "gpu_identity":
		return 180
	default:
		return 110
	}
}

func defaultJobMonitoringColumnFixed(field string) string {
	if field == "job_id" {
		return "left"
	}
	return ""
}

func defaultJobMonitoringColumnSortKey(field string) string {
	switch field {
	case "cpu":
		return "cpu"
	case "allocated_cpu":
		return "allocated_cpu"
	case "cpu_usage_percent":
		return "cpu_usage"
	case "memory":
		return "memory"
	case "allocated_memory":
		return "allocated_memory"
	case "read_bps":
		return "read"
	case "write_bps":
		return "write"
	case "processes":
		return "processes"
	case "allocated_gpu":
		return "allocated_gpu"
	case "gpu_usage_percent":
		return "gpu_usage"
	case "gpu_memory":
		return "gpu_memory"
	case "gpu_processes":
		return "gpu_processes"
	case "submit_time":
		return "submit_time"
	case "start_time":
		return "start_time"
	case "elapsed_seconds":
		return "elapsed_seconds"
	case "queue_seconds":
		return "queue_seconds"
	case "time_left_seconds":
		return "time_left_seconds"
	default:
		return ""
	}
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
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		return models.JSONB{}
	}
	var nodes []models.Node
	_ = database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Preload("Template").
		Where("metric_template_bindings.enabled = ?", true).
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_template_bindings.definition_source = ? AND metric_templates.definition_source = ? AND metric_templates.enabled = ? AND metric_templates.type = ?", metricTemplateBindingDefinitionSource, metricTemplateDefinitionSource, true, "job_panel").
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
		item.AllocationSource = strings.TrimSpace(item.AllocationSource)
		item.AllocationAccuracy = defaultString(item.AllocationAccuracy, "job")
		return
	}
	item.AllocationSource = "none"
	item.AllocationAccuracy = "none"
	item.MemoryLimitSet = item.AllocatedMemory != nil && *item.AllocatedMemory > 0
}

func applyJobDerivedFields(item *JobMonitoringItem, config jobMetricConfig) {
	view := config.View
	fields := view.DerivedFields
	if len(fields) == 0 {
		fields = defaultJobMonitoringDerivedFields()
	}
	for _, field := range fields {
		if !strings.EqualFold(field.Type, "expression") {
			continue
		}
		if value, ok := evaluateJobDerivedExpression(item, config, field); ok {
			setJobDerivedNumericField(item, config, field.Key, value)
		}
	}
	for _, field := range fields {
		if strings.EqualFold(field.Type, "expression") {
			continue
		}
		value := evaluateJobDerivedField(item, config, field)
		if value == "" {
			continue
		}
		setJobDerivedField(item, config, field.Key, value)
	}
	if item.Health == "" {
		item.Health = "normal"
		setJobDerivedField(item, config, "health", item.Health)
	}
	if item.HealthMessage == "" {
		item.HealthMessage = "资源使用正常"
		setJobDerivedField(item, config, "health_message", item.HealthMessage)
	}
	if item.AllocationHelp == "" {
		item.AllocationHelp = defaultJobAllocationHelp(item.AllocationAccuracy)
		setJobDerivedField(item, config, "allocation_help", item.AllocationHelp)
	}
}

func evaluateJobDerivedExpression(item *JobMonitoringItem, config jobMetricConfig, field JobMonitoringDerivedField) (float64, bool) {
	for _, rule := range field.Rules {
		if jobDerivedRuleMatches(item, config, rule) && rule.Skip {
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
	value, err := evalNumericExpression(expression, jobDerivedNumericValues(item, config))
	return value, err == nil && isFiniteFloat(value)
}

func evaluateJobDerivedField(item *JobMonitoringItem, config jobMetricConfig, field JobMonitoringDerivedField) string {
	for _, rule := range field.Rules {
		if jobDerivedRuleMatches(item, config, rule) {
			if rule.Skip {
				return ""
			}
			if rule.Template != "" {
				return renderJobDerivedTemplate(rule.Template, item, config)
			}
			if rule.Result != "" {
				return renderJobDerivedTemplate(rule.Result, item, config)
			}
		}
	}
	if field.Template != "" {
		return renderJobDerivedTemplate(field.Template, item, config)
	}
	return renderJobDerivedTemplate(field.DefaultValue, item, config)
}

func jobDerivedRuleMatches(item *JobMonitoringItem, config jobMetricConfig, rule JobMonitoringDerivedRule) bool {
	if rule.Field == "" || rule.Operator == "" {
		return false
	}
	value, exists := jobDerivedFieldValue(item, config, rule.Field)
	switch strings.ToLower(rule.Operator) {
	case "missing":
		return !exists || strings.TrimSpace(value) == ""
	case "present":
		return exists && strings.TrimSpace(value) != ""
	case "eq":
		return strings.EqualFold(value, resolveJobDerivedRuleValue(rule.Value, config.View))
	case "ne":
		return !strings.EqualFold(value, resolveJobDerivedRuleValue(rule.Value, config.View))
	case "lt", "lte", "gt", "gte":
		left, ok := jobDerivedFieldNumber(item, config, rule.Field)
		if !ok {
			return false
		}
		right, err := strconv.ParseFloat(resolveJobDerivedRuleValue(rule.Value, config.View), 64)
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

func setJobDerivedField(item *JobMonitoringItem, config jobMetricConfig, key string, value string) {
	setJobStringField(item, jobMetricConfig{}, key, value, false)
	setJobDerivedVariableValue(item, config, key, value)
}

func setJobDerivedNumericField(item *JobMonitoringItem, config jobMetricConfig, key string, value float64) {
	setJobNumericField(item, jobMetricConfig{}, key, value, false)
	setJobDerivedVariableValue(item, config, key, value)
}

func setJobDerivedVariableValue(item *JobMonitoringItem, config jobMetricConfig, key string, value any) {
	if item.Values == nil {
		item.Values = models.JSONB{}
	}
	if strings.TrimSpace(key) != "" {
		item.Values[key] = value
	}
	if definition, ok := config.Fields[key]; ok {
		if definition.Key != "" {
			item.Values[definition.Key] = value
		}
		if definition.VariableKey != "" {
			item.Values[definition.VariableKey] = value
		}
	}
}

func jobDerivedNumericValues(item *JobMonitoringItem, config jobMetricConfig) map[string]float64 {
	keys := []string{
		"cpu", "allocated_cpu", "cpu_usage_percent", "memory", "read_bps", "write_bps", "processes",
		"allocated_gpu", "gpu_memory", "gpu_processes", "gpu_usage_percent",
		"submit_time", "start_time", "elapsed_seconds", "queue_seconds", "time_limit_seconds", "time_left_seconds",
		"idle_cpu_usage_percent", "overloaded_cpu_usage_percent",
	}
	values := map[string]float64{}
	for _, key := range keys {
		if value, ok := jobDerivedFieldNumber(item, config, key); ok {
			values[key] = value
		}
	}
	for key := range config.Fields {
		if value, ok := jobDerivedFieldNumber(item, config, key); ok {
			values[key] = value
		}
	}
	for key := range item.Values {
		if value, ok := jobDerivedFieldNumber(item, config, key); ok {
			values[key] = value
		}
	}
	return values
}

func renderJobDerivedTemplate(template string, item *JobMonitoringItem, config jobMetricConfig) string {
	return jobTemplateVariablePattern.ReplaceAllStringFunc(template, func(match string) string {
		name := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(match, "{{"), "}}"))
		value, _ := jobDerivedFormattedValue(item, config, name)
		return value
	})
}

func jobDerivedFormattedValue(item *JobMonitoringItem, config jobMetricConfig, raw string) (string, bool) {
	parts := strings.SplitN(raw, "|", 2)
	key := strings.TrimSpace(parts[0])
	format := ""
	if len(parts) == 2 {
		format = strings.TrimSpace(parts[1])
	}
	value, ok := jobDerivedFieldValue(item, config, key)
	if !ok {
		return "-", false
	}
	number, numeric := jobDerivedFieldNumber(item, config, key)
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

func jobDerivedFieldValue(item *JobMonitoringItem, config jobMetricConfig, key string) (string, bool) {
	switch key {
	case "allocation_help":
		return defaultString(item.AllocationHelp, defaultJobAllocationHelp(item.AllocationAccuracy)), true
	case "idle_cpu_usage_percent":
		return strconv.FormatFloat(config.View.IdleCPUUsagePercent, 'f', -1, 64), true
	case "overloaded_cpu_usage_percent":
		return strconv.FormatFloat(config.View.OverloadedCPUUsagePercent, 'f', -1, 64), true
	case "gpu_identity":
		if len(item.GPUIndexes) > 0 {
			return strings.Join(item.GPUIndexes, ", "), true
		}
		return strings.Join(item.GPUUUIDs, ", "), len(item.GPUUUIDs) > 0
	}
	if number, ok := jobDerivedFieldNumber(item, config, key); ok {
		return strconv.FormatFloat(number, 'f', -1, 64), true
	}
	value, ok := jobMonitoringValue(*item, config, key)
	if !ok || value == nil {
		return "", false
	}
	switch typed := value.(type) {
	case string:
		value := strings.TrimSpace(typed)
		return value, value != ""
	case bool:
		return strconv.FormatBool(typed), true
	case []string:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(item); value != "" {
				items = append(items, value)
			}
		}
		return strings.Join(items, ", "), len(items) > 0
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
				items = append(items, value)
			}
		}
		return strings.Join(items, ", "), len(items) > 0
	case *time.Time:
		return formatJobTimeValue(typed), typed != nil
	case time.Time:
		return formatJobTimeValue(&typed), !typed.IsZero()
	}
	valueText := strings.TrimSpace(fmt.Sprint(value))
	return valueText, valueText != ""
}

func jobDerivedFieldNumber(item *JobMonitoringItem, config jobMetricConfig, key string) (float64, bool) {
	switch key {
	case "idle_cpu_usage_percent":
		return config.View.IdleCPUUsagePercent, true
	case "overloaded_cpu_usage_percent":
		return config.View.OverloadedCPUUsagePercent, true
	default:
		return jobNumericFieldValue(*item, key, config)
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
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return nil
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND enabled = ? AND key = ?", platformVariableDefinitionSource, true, "scheduler.slurm.valid_job_states").First(&variable).Error; err != nil {
		return nil
	}
	states := configStringList(variable.Config, "values")
	if len(states) == 0 {
		return nil
	}
	result := map[string]struct{}{}
	for _, state := range states {
		if normalized := strings.ToUpper(strings.TrimSpace(state)); normalized != "" {
			result[normalized] = struct{}{}
		}
	}
	if len(result) == 0 {
		return nil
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
		matchers = append(matchers, `instance=~"`+escapePrometheusRegexValue(node)+`:.*"`)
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
		variables["unified_node_matcher"] = `instance=~"` + escapePrometheusRegexValue(node) + `:.*"`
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

func escapePrometheusRegexValue(value string) string {
	return escapePrometheusLabelValue(regexp.QuoteMeta(value))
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
		parts = append(parts, fmt.Sprintf("top:%s:%s:%d:%t:%t", item.Key, item.SortBy, item.Limit, item.PositiveOnly, item.Enabled))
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

func applyJobSummaryConfigs(summary *JobMonitoringSummary, items []JobMonitoringItem, config jobMetricConfig) {
	for _, summaryConfig := range config.SummaryConfigs {
		if !summaryConfig.Enabled {
			continue
		}
		value := evaluateJobSummaryValue(items, summaryConfig, config)
		setJobSummaryValue(summary, summaryConfig.Target, value)
	}
}

func evaluateJobSummaryValue(items []JobMonitoringItem, summaryConfig JobMonitoringSummaryConfig, config jobMetricConfig) float64 {
	switch strings.ToLower(strings.TrimSpace(summaryConfig.Op)) {
	case "count":
		return float64(len(items))
	case "sum":
		total := 0.0
		for _, item := range items {
			if value := jobNumericSortValue(item, summaryConfig.Field, config); value >= 0 {
				total += value
			}
		}
		return total
	case "unique_count":
		values := map[string]struct{}{}
		for _, item := range items {
			collectJobSummaryUniqueValues(values, item, summaryConfig.Field, config)
		}
		return float64(len(values))
	case "count_eq":
		total := 0
		for _, item := range items {
			if strings.EqualFold(jobStringValue(item, summaryConfig.Field, config), summaryConfig.Value) {
				total++
			}
		}
		return float64(total)
	case "count_false":
		total := 0
		for _, item := range items {
			if value, ok := jobBoolValue(item, summaryConfig.Field, config); ok && !value {
				total++
			}
		}
		return float64(total)
	case "count_missing":
		total := 0
		for _, item := range items {
			if jobFieldMissing(item, summaryConfig.Field, config) {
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

func collectJobSummaryUniqueValues(values map[string]struct{}, item JobMonitoringItem, field string, config jobMetricConfig) {
	value, ok := jobMonitoringValue(item, config, field)
	if !ok || value == nil {
		return
	}
	switch typed := value.(type) {
	case []string:
		for _, item := range typed {
			if value := strings.TrimSpace(item); value != "" {
				values[value] = struct{}{}
			}
		}
	case []any:
		for _, item := range typed {
			if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
				values[value] = struct{}{}
			}
		}
	default:
		if value := strings.TrimSpace(fmt.Sprint(typed)); value != "" {
			values[value] = struct{}{}
		}
	}
}

func jobStringValue(item JobMonitoringItem, field string, config jobMetricConfig) string {
	value, ok := jobMonitoringValue(item, config, field)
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

func jobBoolValue(item JobMonitoringItem, field string, config jobMetricConfig) (bool, bool) {
	value, ok := jobMonitoringValue(item, config, field)
	if !ok || value == nil {
		return false, false
	}
	switch typed := value.(type) {
	case bool:
		return typed, true
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(typed))
		return parsed, err == nil
	default:
		return false, false
	}
}

func jobFieldMissing(item JobMonitoringItem, field string, config jobMetricConfig) bool {
	value, ok := jobMonitoringValue(item, config, field)
	if !ok || value == nil {
		return true
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed) == ""
	case []string:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	case bool:
		return !typed
	default:
		if number, ok := jobMonitoringNumericValue(item, config, field); ok {
			return number <= 0
		}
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
		return jobNumericSortValue(item, "allocated_cpu", config)
	case "memory":
		return jobNumericSortValue(item, "memory", config)
	case "allocated_memory":
		return jobNumericSortValue(item, "allocated_memory", config)
	case "read":
		return jobNumericSortValue(item, "read_bps", config)
	case "write":
		return jobNumericSortValue(item, "write_bps", config)
	case "io":
		return jobNumericSortValue(item, "read_bps", config) + jobNumericSortValue(item, "write_bps", config)
	case "processes":
		return jobNumericSortValue(item, "processes", config)
	case "allocated_gpu":
		return jobNumericSortValue(item, "allocated_gpu", config)
	case "gpu_memory":
		return jobNumericSortValue(item, "gpu_memory", config)
	case "gpu_processes":
		return jobNumericSortValue(item, "gpu_processes", config)
	case "gpu_usage":
		return jobSortValue(item, "gpu_usage_percent", config)
	case "submit_time":
		return jobNumericSortValue(item, "submit_time", config)
	case "start_time":
		return jobNumericSortValue(item, "start_time", config)
	case "elapsed_seconds":
		return jobNumericSortValue(item, "elapsed_seconds", config)
	case "queue_seconds":
		return jobNumericSortValue(item, "queue_seconds", config)
	case "time_limit_seconds":
		return jobNumericSortValue(item, "time_limit_seconds", config)
	case "time_left_seconds":
		return jobNumericSortValue(item, "time_left_seconds", config)
	default:
		return jobNumericSortValue(item, "cpu", config)
	}
}

func jobConfiguredSortValue(item JobMonitoringItem, definition JobMonitoringFieldDefinition, config jobMetricConfig) (float64, bool) {
	if expression := strings.TrimSpace(definition.SortExpression); expression != "" {
		value, err := evalNumericExpression(expression, jobDerivedNumericValues(&item, config))
		return value, err == nil && isFiniteFloat(value)
	}
	if field := strings.TrimSpace(definition.SortField); field != "" {
		return jobNumericFieldValue(item, field, config)
	}
	if value, ok := jobNumericFieldValue(item, definition.Key, config); ok {
		return value, true
	}
	return jobNumericFieldValue(item, definition.Field, config)
}

func jobNumericSortValue(item JobMonitoringItem, field string, config jobMetricConfig) float64 {
	if value, ok := jobNumericFieldValue(item, field, config); ok {
		return value
	}
	return -1
}

func jobNumericFieldValue(item JobMonitoringItem, field string, config jobMetricConfig) (float64, bool) {
	return jobMonitoringNumericValue(item, config, field)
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

func configInteger(config map[string]any, key string, fallback int) int {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok || value == nil {
		return fallback
	}
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err != nil {
			return fallback
		}
		return parsed
	default:
		return fallback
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
