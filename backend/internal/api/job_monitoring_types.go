package api

import (
	"time"

	"ops-platform/backend/internal/models"
)

type JobMonitoringSummary struct {
	RunningJobs         int     `json:"running_jobs"`
	PendingJobs         int     `json:"pending_jobs"`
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
	JobID              string       `json:"job_id"`
	User               string       `json:"user"`
	Users              []string     `json:"users"`
	JobName            string       `json:"job_name"`
	State              string       `json:"state"`
	Reason             string       `json:"reason"`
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
	LabelAliases     map[string]string
	JobSuffix        string
	RateWindow       string
	CacheTTL         time.Duration
	View             JobMonitoringViewConfig
	Queries          []JobMonitoringQuery
	QueryIdentities  map[string]JobMonitoringIdentityConfig
	DerivedFields    []JobMonitoringDerivedField
	AggregationRules map[string]JobMonitoringAggregationRule
	FinalizeRules    []JobMonitoringFinalizeRule
	DeviceMappings   map[string]JobMonitoringDeviceMapping
	SupportQueries   map[string]JobMonitoringSupportQuery
	TopConfigs       []JobMonitoringTopConfig
	SummaryConfigs   []JobMonitoringSummaryConfig
	Fields           map[string]JobMonitoringFieldDefinition
	FieldCandidates  map[string][]string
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

type deviceSnapshot struct {
	index       string
	utilization float64
}

type jobMonitoringRequest struct {
	JobID     string
	User      string
	Node      string
	State     string
	SortBy    string
	SortOrder string
	Page      int
	PageSize  int
}
