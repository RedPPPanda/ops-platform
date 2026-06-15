package api

import (
	"context"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

type PlatformVariableRequest struct {
	Key               string       `json:"key" binding:"required"`
	Name              string       `json:"name" binding:"required"`
	SourceType        string       `json:"source_type" binding:"required"`
	ValueType         string       `json:"value_type" binding:"required"`
	ScopeType         string       `json:"scope_type"`
	DataSourceKey     string       `json:"data_source_key"`
	MetricTemplateKey string       `json:"metric_template_key"`
	Unit              string       `json:"unit"`
	ManagedBy         string       `json:"managed_by"`
	Category          string       `json:"category"`
	Visibility        string       `json:"visibility"`
	Editable          *bool        `json:"editable"`
	LockFields        models.JSONB `json:"lock_fields"`
	Dimensions        models.JSONB `json:"dimensions"`
	Config            models.JSONB `json:"config"`
	RefreshSeconds    int          `json:"refresh_seconds"`
	RetentionSeconds  int          `json:"retention_seconds"`
	Priority          int          `json:"priority"`
	Enabled           *bool        `json:"enabled"`
	Description       string       `json:"description"`
}

type PlatformVariablePreviewRequest struct {
	Variable  *PlatformVariableRequest `json:"variable"`
	ClusterID *uint                    `json:"cluster_id"`
	NodeID    *uint                    `json:"node_id"`
	Limit     int                      `json:"limit"`
}

type PlatformVariablePreviewSample struct {
	ClusterID   *uint        `json:"cluster_id,omitempty"`
	NodeID      *uint        `json:"node_id,omitempty"`
	SubjectType string       `json:"subject_type"`
	SubjectKey  string       `json:"subject_key"`
	Labels      models.JSONB `json:"labels"`
	ValueNumber *float64     `json:"value_number,omitempty"`
	ValueString string       `json:"value_string,omitempty"`
	ValueBool   *bool        `json:"value_bool,omitempty"`
	Status      string       `json:"status"`
	ObservedAt  time.Time    `json:"observed_at"`
}

type PlatformVariablePreviewResponse struct {
	Variable models.PlatformVariable         `json:"variable"`
	Samples  []PlatformVariablePreviewSample `json:"samples"`
	Columns  []PlatformVariablePreviewColumn `json:"columns"`
	Lineage  []PlatformVariableLineageItem   `json:"lineage"`
	Message  string                          `json:"message"`
}

type PlatformVariablePreviewColumn struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

type PlatformVariableLineageItem struct {
	Stage       string `json:"stage"`
	Title       string `json:"title"`
	VariableKey string `json:"variable_key,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Field       string `json:"field,omitempty"`
	Query       string `json:"query,omitempty"`
	Description string `json:"description,omitempty"`
}

type PlatformVariableReference struct {
	SourceType   string `json:"source_type"`
	SourceID     uint   `json:"source_id"`
	SourceName   string `json:"source_name"`
	RelationType string `json:"relation_type"`
	Path         string `json:"path"`
	Description  string `json:"description"`
}

type scheduledTaskReferenceConfig struct {
	Key    string       `json:"key"`
	Name   string       `json:"name"`
	Config models.JSONB `json:"config"`
}

type scheduledTaskReferencePackage struct {
	Items []scheduledTaskReferenceConfig `json:"items"`
}

type platformVariablePreviewOptions struct {
	ClusterID *uint
	NodeID    *uint
	Limit     int
}

type platformVariableSchema struct {
	SourceKind     string
	RuntimeType    string
	SubjectType    string
	LegacyType     string
	LegacySection  string
	PrometheusBack bool
}

type platformVariableSource interface {
	Preview(context.Context, models.PlatformVariable, platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error)
}

var platformVariableSources = map[string]platformVariableSource{
	"promql":           promQLVariableSource{},
	"transform":        transformVariableSource{},
	"job_monitoring":   jobMonitoringVariableSource{},
	"node_health":      nodeHealthVariableSource{},
	"monitoring_table": nodeHealthVariableSource{},
	"datasource":       configRuleVariableSource{},
	"scheduler":        configRuleVariableSource{},
}

func platformVariableSchemaFor(variable models.PlatformVariable) platformVariableSchema {
	config := ensureJSONB(variable.Config)
	sourceType := strings.TrimSpace(variable.SourceType)
	sourceKind := strings.TrimSpace(configString(config, "source_kind", ""))
	runtimeType := strings.TrimSpace(configString(config, "runtime_type", ""))
	subjectType := strings.TrimSpace(configString(config, "subject_type", ""))
	if subjectType == "" {
		if rule, ok := configMap(config, "extract_rule"); ok {
			subjectType = configString(rule, "subject_type", "")
		}
	}
	if subjectType == "" {
		subjectType = strings.TrimSpace(variable.ScopeType)
	}
	return platformVariableSchema{
		SourceKind:     sourceKind,
		RuntimeType:    runtimeType,
		SubjectType:    subjectType,
		LegacyType:     sourceType,
		LegacySection:  "",
		PrometheusBack: runtimeType == "promql",
	}
}

func normalizePlatformVariableConfig(req PlatformVariableRequest) models.JSONB {
	config := ensureJSONB(req.Config)
	delete(config, "display_section")
	return config
}
