package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type jobMonitoringVariableSource struct{}

func (jobMonitoringVariableSource) Preview(ctx context.Context, variable models.PlatformVariable, opts platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error) {
	monitoringContext, err := variableJobMonitoringContext(opts.ClusterID)
	if err != nil {
		return nil, nil, err
	}
	cluster := monitoringContext.Cluster
	dataSource := monitoringContext.DataSource
	jobConfig := parseJobMetricConfig(monitoringContext.DataSourceConfig, monitoringContext.TemplateConfig)
	sortBy := configString(variable.Config, "sort", "cpu")
	sortOrder := configString(variable.Config, "sort_order", "desc")
	response := JobMonitoringResponse{Records: []JobMonitoringRecord{}}
	ginCtx := &gin.Context{Request: &http.Request{}}
	req := jobMonitoringRequest{
		JobID: configString(variable.Config, "job_id", ""), User: configString(variable.Config, "user", ""),
		Node: configString(variable.Config, "node", ""), State: configString(variable.Config, "state", ""),
		SortBy: sortBy, SortOrder: sortOrder, Page: 1, PageSize: opts.Limit,
	}
	if err := fillJobMonitoringResponse(ginCtx.Request.Context(), jobmonitoring.NewRepository(database.DB), jobMonitoringPrometheusClient{}, dataSource, cluster, jobConfig, req, &response); err != nil {
		return nil, nil, err
	}
	field := jobPreviewFieldForVariable(variable)
	if field == "" {
		return nil, nil, fmt.Errorf("config.field is required")
	}
	samples := make([]PlatformVariablePreviewSample, 0, len(response.Records))
	clusterID := cluster.ID
	for _, item := range response.Records {
		number, text, boolValue, ok := jobRecordVariableValue(item, field)
		if !ok {
			continue
		}
		labels := jobRecordLabels(item)
		observedAt := time.Now()
		if item.ObservedAt != nil {
			observedAt = *item.ObservedAt
		}
		samples = append(samples, platformVariableSample(variable, &clusterID, nil, "job", item.ID, labels, number, text, boolValue, observedAt))
	}
	return samples, defaultPlatformVariablePreviewColumns(), nil
}

func jobPreviewFieldForVariable(variable models.PlatformVariable) string {
	if field := configString(variable.Config, "field", ""); field != "" {
		return field
	}
	if field := configString(variable.Config, "preview_field", ""); field != "" {
		return field
	}
	return "job_id"
}

type nodeHealthVariableSource struct{}

func (nodeHealthVariableSource) Preview(ctx context.Context, variable models.PlatformVariable, opts platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error) {
	cluster, dataSource, config, err := variableClusterMonitoringContext(opts.ClusterID)
	if err != nil {
		return nil, nil, err
	}
	var nodes []models.Node
	query := database.DB.Where("cluster_id = ?", cluster.ID).Order("hostname ASC")
	if opts.NodeID != nil {
		query = query.Where("id = ?", *opts.NodeID)
	}
	if err := query.Limit(opts.Limit).Find(&nodes).Error; err != nil {
		return nil, nil, err
	}
	columns, templateSource := nodeHealthTableColumns(cluster, nodes, config)
	response, _ := buildNodeTableMetricsResponse(ctx, cluster, nodes, dataSource, config, columns, templateSource, "")
	field := configString(variable.Config, "field", "")
	if field == "" {
		return nil, nil, fmt.Errorf("config.field is required")
	}
	clusterID := cluster.ID
	samples := make([]PlatformVariablePreviewSample, 0, len(response.Rows))
	for _, row := range response.Rows {
		value, ok := row.Values[field]
		if !ok {
			continue
		}
		labels := models.JSONB{"hostname": row.Hostname}
		observedAt := time.Now()
		if value.ObservedAt != nil {
			observedAt = *value.ObservedAt
		}
		text := value.Status
		if value.Message != "" {
			labels["message"] = value.Message
		}
		samples = append(samples, platformVariableSample(variable, &clusterID, &row.NodeID, "node", row.Hostname, labels, value.Value, text, nil, observedAt))
	}
	return samples, defaultPlatformVariablePreviewColumns(), nil
}

type configRuleVariableSource struct{}

func (configRuleVariableSource) Preview(ctx context.Context, variable models.PlatformVariable, opts platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error) {
	observedAt := time.Now()
	schema := platformVariableSchemaFor(variable)
	sample := PlatformVariablePreviewSample{
		SubjectType: schema.SubjectType,
		SubjectKey:  variable.Key,
		ValueString: configRulePreviewValue(variable),
		Labels: models.JSONB{
			"source_kind":    schema.SourceKind,
			"runtime_type":   schema.RuntimeType,
			"parameter_kind": platformVariableParameterKind(variable.Config),
			"parameter_role": platformVariableParameterRole(variable.Config),
		},
		Status:     "normal",
		ObservedAt: observedAt,
	}
	return []PlatformVariablePreviewSample{sample}, defaultPlatformVariablePreviewColumns(), nil
}

func configRulePreviewValue(variable models.PlatformVariable) string {
	if query := configString(variable.Config, "query", ""); query != "" {
		return query
	}
	if values := configStringList(variable.Config, "values"); len(values) > 0 {
		return strings.Join(values, ", ")
	}
	return variable.Key
}
