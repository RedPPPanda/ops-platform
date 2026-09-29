package api

import "time"

type AnalysisTemplate struct {
	Key          string                `json:"key"`
	Title        string                `json:"title"`
	Description  string                `json:"description"`
	DefaultRange string                `json:"default_range"`
	Cache        AnalysisCacheConfig   `json:"cache"`
	Panels       []AnalysisPanelConfig `json:"panels"`
}

type AnalysisCacheConfig struct {
	Enabled                  bool           `json:"enabled"`
	TTLSeconds               int            `json:"ttl_seconds"`
	RefreshAheadSeconds      int            `json:"refresh_ahead_seconds"`
	RangeTTLSeconds          map[string]int `json:"range_ttl_seconds"`
	RangeRefreshAheadSeconds map[string]int `json:"range_refresh_ahead_seconds"`
}

type AnalysisPanelConfig struct {
	Key                 string            `json:"key"`
	Title               string            `json:"title"`
	Description         string            `json:"description"`
	Section             string            `json:"section"`
	Visualization       string            `json:"visualization"`
	Dataset             string            `json:"dataset"`
	GroupBy             string            `json:"group_by"`
	Metric              string            `json:"metric"`
	MetricVariable      string            `json:"metric_variable"`
	Op                  string            `json:"op"`
	Unit                string            `json:"unit"`
	Limit               int               `json:"limit"`
	Filters             map[string]string `json:"filters"`
	Condition           string            `json:"condition"`
	Threshold           float64           `json:"threshold"`
	MinSamples          int               `json:"min_samples"`
	MinElapsedSeconds   float64           `json:"min_elapsed_seconds"`
	MinSustainedSeconds float64           `json:"min_sustained_seconds"`
	SampleStepSeconds   int               `json:"sample_step_seconds"`
	RangeStepSeconds    map[string]int    `json:"range_step_seconds"`
	RowAction           map[string]any    `json:"row_action"`
}

type AnalysisDashboardResponse struct {
	TemplateKey string                `json:"template_key"`
	Title       string                `json:"title"`
	Description string                `json:"description"`
	ClusterID   uint                  `json:"cluster_id"`
	Range       string                `json:"range"`
	From        time.Time             `json:"from"`
	To          time.Time             `json:"to"`
	Panels      []AnalysisPanelResult `json:"panels"`
	CacheKey    string                `json:"cache_key"`
	CacheHit    bool                  `json:"cache_hit"`
	CachedAt    *time.Time            `json:"cached_at"`
}

type AnalysisPanelResult struct {
	AnalysisPanelConfig
	Status  string              `json:"status"`
	Message string              `json:"message"`
	Rows    []AnalysisDataRow   `json:"rows"`
	Summary AnalysisDataSummary `json:"summary"`
}

type AnalysisDataRow struct {
	Label  string         `json:"label"`
	Value  *float64       `json:"value"`
	Fields map[string]any `json:"fields,omitempty"`
}

type AnalysisDataSummary struct {
	Total float64 `json:"total"`
	Count int     `json:"count"`
}
