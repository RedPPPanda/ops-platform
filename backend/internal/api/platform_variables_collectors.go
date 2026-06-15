package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func collectVariablesIndividually(ctx context.Context, variables []models.PlatformVariable, clusterID *uint, limit int) ([]models.PlatformVariableSample, error) {
	samples := []models.PlatformVariableSample{}
	var firstErr error
	for _, variable := range variables {
		collected, err := CollectPlatformVariableSamples(ctx, variable, clusterID, nil, limit)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		samples = append(samples, collected...)
	}
	return samples, firstErr
}

func collectJobMonitoringVariablesSamples(ctx context.Context, variables []models.PlatformVariable, clusterID *uint, limit int) ([]models.PlatformVariableSample, error) {
	if clusterID == nil || *clusterID == 0 {
		return nil, fmt.Errorf("cluster_id is required")
	}
	cluster, dataSource, config, err := variableClusterMonitoringContext(clusterID)
	if err != nil {
		return nil, err
	}
	templateConfig, _ := jobMonitoringTemplateConfig(cluster)
	jobConfig := parseJobMetricConfig(config, templateConfig)
	response := JobMonitoringResponse{Records: []JobMonitoringRecord{}}
	ginCtx := &gin.Context{Request: &http.Request{}}
	if err := fillJobMonitoringResponse(ginCtx, dataSource, cluster, jobConfig, "", "", "", "", "cpu", "desc", 1, limit, &response); err != nil {
		return nil, err
	}
	clusterIDValue := cluster.ID
	samples := []models.PlatformVariableSample{}
	for _, variable := range variables {
		if jobMonitoringVariableIsSummary(variable) {
			previewSample, ok := jobMonitoringSummaryVariableSample(variable, cluster, response)
			if !ok {
				continue
			}
			samples = append(samples, platformVariablePreviewSamplesToModels(variable, []PlatformVariablePreviewSample{previewSample})...)
			continue
		}
		field := configString(variable.Config, "field", "")
		if field == "" {
			continue
		}
		previewSamples := make([]PlatformVariablePreviewSample, 0, len(response.Records))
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
			previewSamples = append(previewSamples, platformVariableSample(variable, &clusterIDValue, nil, "job", item.ID, labels, number, text, boolValue, observedAt))
		}
		samples = append(samples, platformVariablePreviewSamplesToModels(variable, previewSamples)...)
	}
	return samples, nil
}

func jobMonitoringVariableIsSummary(variable models.PlatformVariable) bool {
	if strings.TrimSpace(configString(variable.Config, "parameter_kind", "")) == "summary" {
		return true
	}
	return strings.HasPrefix(strings.TrimSpace(variable.Key), "job.summary.")
}

func jobMonitoringSummaryVariableSample(variable models.PlatformVariable, cluster models.Cluster, response JobMonitoringResponse) (PlatformVariablePreviewSample, bool) {
	value, ok := response.SummaryValues[variable.Key]
	if !ok {
		target := strings.TrimSpace(configString(variable.Config, "target", ""))
		if target != "" {
			value, ok = response.SummaryValues[target]
		}
	}
	if !ok {
		return PlatformVariablePreviewSample{}, false
	}
	number, text, boolValue, ok := variableScalarValue(value)
	if !ok {
		return PlatformVariablePreviewSample{}, false
	}
	observedAt := time.Now()
	if response.ObservedAt != nil {
		observedAt = *response.ObservedAt
	}
	labels := models.JSONB{
		"cluster": cluster.Code,
		"site":    cluster.Code,
		"target":  strings.TrimSpace(configString(variable.Config, "target", "")),
	}
	return platformVariableSample(variable, &cluster.ID, nil, "cluster", cluster.Code, labels, number, text, boolValue, observedAt), true
}

func collectNodeHealthVariablesSamples(ctx context.Context, variables []models.PlatformVariable, clusterID *uint, limit int) ([]models.PlatformVariableSample, error) {
	if clusterID == nil || *clusterID == 0 {
		return nil, fmt.Errorf("cluster_id is required")
	}
	cluster, dataSource, config, err := variableClusterMonitoringContext(clusterID)
	if err != nil {
		return nil, err
	}
	var nodes []models.Node
	query := database.DB.Where("cluster_id = ?", cluster.ID).Order("hostname ASC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	if err := query.Find(&nodes).Error; err != nil {
		return nil, err
	}
	columns, templateSource := nodeHealthTableColumns(cluster, nodes, config)
	response, _ := buildNodeTableMetricsResponse(ctx, cluster, nodes, dataSource, config, columns, templateSource, "")
	clusterIDValue := cluster.ID
	samples := []models.PlatformVariableSample{}
	for _, variable := range variables {
		field := configString(variable.Config, "field", "")
		if field == "" {
			continue
		}
		previewSamples := make([]PlatformVariablePreviewSample, 0, len(response.Rows))
		for _, row := range response.Rows {
			value, ok := row.Values[field]
			if !ok {
				continue
			}
			if nodeTableMetricValueIsError(value) {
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
			previewSamples = append(previewSamples, platformVariableSample(variable, &clusterIDValue, &row.NodeID, "node", row.Hostname, labels, value.Value, text, nil, observedAt))
		}
		samples = append(samples, platformVariablePreviewSamplesToModels(variable, previewSamples)...)
	}
	return samples, nil
}

func nodeTableMetricValueIsError(value NodeTableMetricValue) bool {
	if strings.EqualFold(strings.TrimSpace(value.Status), "error") {
		return true
	}
	return strings.TrimSpace(value.Message) != ""
}

func platformVariablePreviewSamplesToModels(variable models.PlatformVariable, samples []PlatformVariablePreviewSample) []models.PlatformVariableSample {
	now := time.Now()
	var expiresAt *time.Time
	if variable.RetentionSeconds > 0 {
		value := now.Add(time.Duration(variable.RetentionSeconds) * time.Second)
		expiresAt = &value
	}
	modelsSamples := make([]models.PlatformVariableSample, 0, len(samples))
	for _, sample := range samples {
		modelsSamples = append(modelsSamples, models.PlatformVariableSample{
			VariableID:  variable.ID,
			ClusterID:   sample.ClusterID,
			NodeID:      sample.NodeID,
			SubjectType: sample.SubjectType,
			SubjectKey:  sample.SubjectKey,
			Labels:      ensureJSONB(sample.Labels),
			ValueNumber: sample.ValueNumber,
			ValueString: sample.ValueString,
			ValueBool:   sample.ValueBool,
			Status:      defaultString(sample.Status, "normal"),
			ObservedAt:  sample.ObservedAt,
			ExpiresAt:   expiresAt,
		})
	}
	return modelsSamples
}
