package api

import (
	"time"

	"ops-platform/backend/internal/models"
)

type ClusterRequest struct {
	Name           string       `json:"name" binding:"required"`
	Code           string       `json:"code" binding:"required"`
	Type           string       `json:"type" binding:"required"`
	Environment    string       `json:"environment"`
	Status         string       `json:"status"`
	Endpoint       string       `json:"endpoint"`
	DataSourceType string       `json:"data_source_type"`
	Description    string       `json:"description"`
	Labels         models.JSONB `json:"labels"`
	Metadata       models.JSONB `json:"metadata"`
}

type NodeRequest struct {
	ClusterID    uint         `json:"cluster_id" binding:"required"`
	Hostname     string       `json:"hostname" binding:"required"`
	ManagementIP string       `json:"management_ip"`
	ServiceIP    string       `json:"service_ip"`
	Role         string       `json:"role"`
	Status       string       `json:"status"`
	CPUCoreCount int          `json:"cpu_core_count"`
	MemoryGB     int          `json:"memory_gb"`
	GPUCount     int          `json:"gpu_count"`
	OS           string       `json:"os"`
	Kernel       string       `json:"kernel"`
	Arch         string       `json:"arch"`
	Description  string       `json:"description"`
	Labels       models.JSONB `json:"labels"`
	Metadata     models.JSONB `json:"metadata"`
}

type NodeImportReport struct {
	Created int64    `json:"created"`
	Updated int64    `json:"updated"`
	Skipped int64    `json:"skipped"`
	Errors  []string `json:"errors"`
}

type ClusterStatusCount struct {
	Status string `json:"status"`
	Count  int64  `json:"count"`
}

type ClusterRoleCount struct {
	Role  string `json:"role"`
	Count int64  `json:"count"`
}

type ClusterCapacity struct {
	NodeCount int64 `json:"node_count"`
	CPUCore   int64 `json:"cpu_core"`
	MemoryGB  int64 `json:"memory_gb"`
	GPUCount  int64 `json:"gpu_count"`
}

type ClusterCapacityBreakdown struct {
	Compute        ClusterCapacity            `json:"compute"`
	Infrastructure ClusterCapacity            `json:"infrastructure"`
	Roles          map[string]ClusterCapacity `json:"roles"`
}

type ClusterDetailResponse struct {
	Cluster           models.Cluster           `json:"cluster"`
	Capacity          ClusterCapacity          `json:"capacity"`
	CapacityBreakdown ClusterCapacityBreakdown `json:"capacity_breakdown"`
	StatusCounts      []ClusterStatusCount     `json:"status_counts"`
	RoleCounts        []ClusterRoleCount       `json:"role_counts"`
}

type NodeStatusSnapshot struct {
	NodeID     uint         `json:"node_id"`
	ClusterID  uint         `json:"cluster_id"`
	Hostname   string       `json:"hostname"`
	Status     string       `json:"status"`
	Source     string       `json:"source"`
	ObservedAt *time.Time   `json:"observed_at"`
	Message    string       `json:"message"`
	Metrics    models.JSONB `json:"metrics"`
}

type ClusterStatusSummary struct {
	ClusterID    uint                 `json:"cluster_id"`
	Source       string               `json:"source"`
	ObservedAt   *time.Time           `json:"observed_at"`
	StatusCounts []ClusterStatusCount `json:"status_counts"`
	Metrics      models.JSONB         `json:"metrics"`
}

type NodeMetricPanel struct {
	Key        string     `json:"key"`
	Title      string     `json:"title"`
	Type       string     `json:"type"`
	Unit       string     `json:"unit"`
	Value      *float64   `json:"value"`
	Status     string     `json:"status"`
	Message    string     `json:"message"`
	ObservedAt *time.Time `json:"observed_at"`
}

type NodeMetricsResponse struct {
	NodeID         uint                   `json:"node_id"`
	Source         string                 `json:"source"`
	ObservedAt     *time.Time             `json:"observed_at"`
	CacheKey       string                 `json:"cache_key"`
	CacheHit       bool                   `json:"cache_hit"`
	Panels         []NodeMetricPanel      `json:"panels"`
	HardwareHealth *HardwareHealthSummary `json:"hardware_health,omitempty"`
}

type HardwareHealthSummary struct {
	Status     string                         `json:"status"`
	Reasons    []string                       `json:"reasons"`
	Evidence   []HardwareHealthEvidence       `json:"evidence"`
	Categories map[string]HardwareHealthGroup `json:"categories"`
}

type HardwareHealthGroup struct {
	Status  string                   `json:"status"`
	Items   []HardwareHealthEvidence `json:"items"`
	Message string                   `json:"message,omitempty"`
}

type HardwareHealthEvidence struct {
	Key        string     `json:"key"`
	Title      string     `json:"title"`
	Value      *float64   `json:"value,omitempty"`
	Unit       string     `json:"unit,omitempty"`
	Status     string     `json:"status"`
	Message    string     `json:"message,omitempty"`
	ObservedAt *time.Time `json:"observed_at,omitempty"`
}

type SmartDiskResponse struct {
	Status     string          `json:"status"`
	Reason     string          `json:"reason,omitempty"`
	ObservedAt *time.Time      `json:"observed_at"`
	Items      []SmartDiskItem `json:"items"`
}

type SmartDiskItem struct {
	Device              string   `json:"device"`
	Model               string   `json:"model"`
	Serial              string   `json:"serial"`
	MediaType           string   `json:"media_type"`
	Health              string   `json:"health"`
	Temperature         *float64 `json:"temperature"`
	PowerOnHours        *float64 `json:"power_on_hours"`
	MediaErrors         *float64 `json:"media_errors"`
	ReallocatedSectors  *float64 `json:"reallocated_sectors"`
	PendingSectors      *float64 `json:"pending_sectors"`
	NVMeCriticalWarning *float64 `json:"nvme_critical_warning"`
}

type ClusterMetricsResponse struct {
	ClusterID  uint              `json:"cluster_id"`
	Source     string            `json:"source"`
	ObservedAt *time.Time        `json:"observed_at"`
	CacheKey   string            `json:"cache_key"`
	CacheHit   bool              `json:"cache_hit"`
	Panels     []NodeMetricPanel `json:"panels"`
}

type NodeTableMetricValue struct {
	Value      *float64   `json:"value"`
	Text       string     `json:"text,omitempty"`
	Status     string     `json:"status"`
	Message    string     `json:"message"`
	ObservedAt *time.Time `json:"observed_at"`
}

type NodeTableMetricColumn struct {
	Key          string `json:"key"`
	Title        string `json:"title"`
	Unit         string `json:"unit"`
	Type         string `json:"type"`
	Category     string `json:"category,omitempty"`
	DisplayOrder int    `json:"display_order,omitempty"`
}

type NodeTableMetricRow struct {
	NodeID         uint                            `json:"node_id"`
	Hostname       string                          `json:"hostname"`
	Values         map[string]NodeTableMetricValue `json:"values"`
	HardwareHealth *HardwareHealthSummary          `json:"hardware_health,omitempty"`
}

type NodeTableMetricsResponse struct {
	ClusterID  uint                    `json:"cluster_id"`
	Source     string                  `json:"source"`
	ObservedAt *time.Time              `json:"observed_at"`
	CacheKey   string                  `json:"cache_key"`
	CacheHit   bool                    `json:"cache_hit"`
	Columns    []NodeTableMetricColumn `json:"columns"`
	Rows       []NodeTableMetricRow    `json:"rows"`
}

type ClusterMonitoringSummary struct {
	ClusterID        uint                    `json:"cluster_id"`
	Source           string                  `json:"source"`
	ObservedAt       *time.Time              `json:"observed_at"`
	CacheKey         string                  `json:"cache_key"`
	CacheHit         bool                    `json:"cache_hit"`
	CachedAt         *time.Time              `json:"cached_at"`
	StatusCounts     []ClusterStatusCount    `json:"status_counts"`
	OfflineNodes     []ClusterMonitoringNode `json:"offline_nodes"`
	StaleNodes       []ClusterMonitoringNode `json:"stale_nodes"`
	UnknownNodes     []ClusterMonitoringNode `json:"unknown_nodes"`
	OldObservedNodes []ClusterMonitoringNode `json:"old_observed_nodes"`
	MetricAlerts     []ClusterMetricAlert    `json:"metric_alerts"`
}

type ClusterMonitoringNode struct {
	ID             uint       `json:"id"`
	Hostname       string     `json:"hostname"`
	ManagementIP   string     `json:"management_ip"`
	Role           string     `json:"role"`
	Status         string     `json:"status"`
	LastObservedAt *time.Time `json:"last_observed_at"`
	Message        string     `json:"message"`
}

type ClusterMetricAlert struct {
	Key        string     `json:"key"`
	Title      string     `json:"title"`
	Hostname   string     `json:"hostname"`
	Value      *float64   `json:"value"`
	Unit       string     `json:"unit"`
	Severity   string     `json:"severity"`
	ObservedAt *time.Time `json:"observed_at"`
	Message    string     `json:"message"`
}

type metricPanelConfig struct {
	Key          string
	Title        string
	Type         string
	Unit         string
	Category     string
	DisplayOrder int
	Source       string
	Query        string
	TTLSeconds   int
	VariableKey  string
	ValueLabel   string
}

type monitoringRuleConfig struct {
	Key       string
	Title     string
	Query     string
	Unit      string
	Operator  string
	Threshold float64
	Severity  string
	Limit     int
	Hostnames map[string]struct{}
}

type observedNodeStatus struct {
	Status     string
	ObservedAt *time.Time
}
