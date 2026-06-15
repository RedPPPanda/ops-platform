package api

import (
	"time"

	"ops-platform/backend/internal/models"
)

type MetricTemplateRequest struct {
	Name        string       `json:"name" binding:"required"`
	Type        string       `json:"type" binding:"required"`
	Enabled     bool         `json:"enabled"`
	Config      models.JSONB `json:"config"`
	Description string       `json:"description"`
}

type MetricTemplateBindingRequest struct {
	TemplateKey  string       `json:"template_key" binding:"required"`
	TargetType   string       `json:"target_type"`
	ClusterCode  string       `json:"cluster_code"`
	NodeHostname string       `json:"node_hostname"`
	Role         string       `json:"role"`
	Selector     models.JSONB `json:"selector"`
	Priority     int          `json:"priority"`
	Enabled      bool         `json:"enabled"`
}

type ImportMonitoringTemplatesRequest struct {
	ClusterID       uint   `json:"cluster_id" binding:"required"`
	Source          string `json:"source"`
	ReplaceBindings bool   `json:"replace_bindings"`
}

type ImportMonitoringTemplatesResponse struct {
	ClusterID        uint     `json:"cluster_id"`
	CreatedTemplates int      `json:"created_templates"`
	CreatedBindings  int      `json:"created_bindings"`
	UpdatedBindings  int      `json:"updated_bindings"`
	DisabledBindings int      `json:"disabled_bindings"`
	SkippedTemplates int      `json:"skipped_templates"`
	TemplateIDs      []uint   `json:"template_ids"`
	Messages         []string `json:"messages"`
}

type MonitoringPanelGroup struct {
	Type        string                    `json:"type"`
	Title       string                    `json:"title"`
	Description string                    `json:"description"`
	Blocks      []MonitoringTemplateBlock `json:"blocks"`
}

type MonitoringTemplatePanel struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Type      string `json:"type"`
	Unit      string `json:"unit"`
	Query     string `json:"query"`
	NodeQuery string `json:"node_query"`
}

type MonitoringTemplateBlock map[string]any

type DiagnoseMetricTemplateRequest struct {
	TemplateID uint   `json:"template_id" binding:"required"`
	PanelKey   string `json:"panel_key" binding:"required"`
	ClusterID  *uint  `json:"cluster_id"`
	NodeID     *uint  `json:"node_id"`
	Scope      string `json:"scope"`
}

type DiagnoseMetricTemplateSample struct {
	Metric     map[string]string `json:"metric"`
	Value      float64           `json:"value"`
	ObservedAt *time.Time        `json:"observed_at"`
}

type DiagnoseMetricTemplateResponse struct {
	TemplateID    uint                           `json:"template_id"`
	PanelKey      string                         `json:"panel_key"`
	PanelTitle    string                         `json:"panel_title"`
	Scope         string                         `json:"scope"`
	DataSourceID  uint                           `json:"data_source_id"`
	DataSource    string                         `json:"data_source"`
	RenderedQuery string                         `json:"rendered_query"`
	ResultType    string                         `json:"result_type"`
	SampleCount   int                            `json:"sample_count"`
	Status        string                         `json:"status"`
	Message       string                         `json:"message"`
	LatestAt      *time.Time                     `json:"latest_at"`
	Samples       []DiagnoseMetricTemplateSample `json:"samples"`
}

type monitoringTemplateImportItem struct {
	Name        string
	Type        string
	Description string
	Priority    int
	Config      models.JSONB
}

type monitoringTemplateFile struct {
	Messages  []string                     `json:"messages"`
	Templates []monitoringTemplateFileItem `json:"templates"`
}

type monitoringTemplateFileItem struct {
	Name        string       `json:"name"`
	Type        string       `json:"type"`
	Description string       `json:"description"`
	Priority    int          `json:"priority"`
	Config      models.JSONB `json:"config"`
}
