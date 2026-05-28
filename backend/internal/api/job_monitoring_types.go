package api

import (
	"time"

	"ops-platform/backend/internal/models"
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
	ConfigStatus  configStatusResponse             `json:"config_status"`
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
