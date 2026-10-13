package api

import (
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

// Compatibility aliases keep the existing API surface stable while domain
// models live in internal/jobmonitoring.
type JobMonitoringSummary = jobmonitoring.Summary
type JobMonitoringItem = jobmonitoring.Item
type JobMonitoringRecord = jobmonitoring.Record

type JobMonitoringResponse struct {
	ClusterID      uint                             `json:"cluster_id"`
	Source         string                           `json:"source"`
	CacheKey       string                           `json:"cache_key"`
	CacheHit       bool                             `json:"cache_hit"`
	ObservedAt     *time.Time                       `json:"observed_at"`
	DataStatus     string                           `json:"data_status"`
	DataAgeSeconds int64                            `json:"data_age_seconds"`
	RateWindow     string                           `json:"rate_window"`
	Total          int                              `json:"total"`
	Page           int                              `json:"page"`
	PageSize       int                              `json:"page_size"`
	Summary        JobMonitoringSummary             `json:"summary"`
	SummaryValues  models.JSONB                     `json:"summary_values"`
	Config         JobMonitoringViewConfig          `json:"config"`
	ConfigStatus   configStatusResponse             `json:"config_status"`
	Records        []JobMonitoringRecord            `json:"records"`
	TopResults     map[string][]JobMonitoringRecord `json:"top_results"`
	Items          []JobMonitoringItem              `json:"-"`
	Message        string                           `json:"message"`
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
	// metricStatus records whether a resource metric was actually returned by
	// Prometheus for this exact canonical job identity.  Typed fields on
	// JobMonitoringItem use Go zero values, so they cannot carry this meaning
	// themselves.
	metricStatus map[string]string
	// identityQuality is separate from metricStatus because a numeric sample
	// can be present while its array-task identity is ambiguous.
	identityQuality     string
	arrayDisplayID      string
	identityInternalIDs map[string]struct{}
	sourceStateEvidence map[string]map[string]time.Time
	resourceSampleTimes map[string]time.Time
	variableSets        map[string]map[string]struct{}
	users               map[string]struct{}
	nodes               map[string]struct{}
	roles               map[string]struct{}
	programs            map[string]struct{}
	sources             map[string]struct{}
	gpuIdx              map[string]struct{}
	gpus                map[string]struct{}
	gpuProcs            map[string]struct{}
	gpuUtil             map[string]float64
	sets                map[string]map[string]struct{}
	touched             bool
}

type deviceSnapshot struct {
	index       string
	utilization float64
}

type jobMonitoringRequest = jobmonitoring.QueryRequest
