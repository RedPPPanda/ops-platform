package api

import "time"

type MonitoringRangePoint struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

type MonitoringRangeSeries struct {
	Metric map[string]string      `json:"metric"`
	Points []MonitoringRangePoint `json:"points"`
}

type MonitoringRangeResponse struct {
	DataSourceID     uint                    `json:"data_source_id"`
	ClusterID        *uint                   `json:"cluster_id"`
	NodeID           *uint                   `json:"node_id"`
	RenderedQuery    string                  `json:"rendered_query"`
	ResultType       string                  `json:"result_type"`
	Series           []MonitoringRangeSeries `json:"series"`
	Status           string                  `json:"status"`
	Message          string                  `json:"message"`
	CacheKey         string                  `json:"cache_key"`
	CacheHit         bool                    `json:"cache_hit"`
	CacheStale       bool                    `json:"cache_stale"`
	CachedAt         *time.Time              `json:"cached_at"`
	FreshUntil       *time.Time              `json:"fresh_until"`
	RequestedFrom    *time.Time              `json:"requested_from,omitempty"`
	RequestedTo      *time.Time              `json:"requested_to,omitempty"`
	ActualFrom       *time.Time              `json:"actual_from,omitempty"`
	ActualTo         *time.Time              `json:"actual_to,omitempty"`
	CoverageComplete bool                    `json:"coverage_complete"`
}

type MonitoringInstantSample struct {
	Metric     map[string]string `json:"metric"`
	Value      float64           `json:"value"`
	ObservedAt *time.Time        `json:"observed_at"`
}

type MonitoringInstantResponse struct {
	DataSourceID  uint                      `json:"data_source_id"`
	ClusterID     *uint                     `json:"cluster_id"`
	NodeID        *uint                     `json:"node_id"`
	RenderedQuery string                    `json:"rendered_query"`
	ResultType    string                    `json:"result_type"`
	Samples       []MonitoringInstantSample `json:"samples"`
	Status        string                    `json:"status"`
	Message       string                    `json:"message"`
	CacheKey      string                    `json:"cache_key"`
	CacheHit      bool                      `json:"cache_hit"`
	CacheStale    bool                      `json:"cache_stale"`
	CachedAt      *time.Time                `json:"cached_at"`
	FreshUntil    *time.Time                `json:"fresh_until"`
}

type monitoringQueryCachePolicy struct {
	Enabled      bool
	Prefer       bool
	WarmOnlyMiss bool
	FreshTTL     time.Duration
	StoreTTL     time.Duration
}
