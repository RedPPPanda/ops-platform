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
	monitoringContext, err := variableJobMonitoringContext(clusterID)
	if err != nil {
		return nil, err
	}
	cluster := monitoringContext.Cluster
	dataSource := monitoringContext.DataSource
	jobConfig := parseJobMetricConfig(monitoringContext.DataSourceConfig, monitoringContext.TemplateConfig)
	jobConfig.JobSuffix = clusterJobSuffix(cluster)
	directSamples, deferredVariables, directErr := collectJobMonitoringMetricQuerySamples(ctx, variables, cluster, dataSource, jobConfig, limit)
	response := JobMonitoringResponse{Records: []JobMonitoringRecord{}}
	ginCtx := &gin.Context{Request: &http.Request{}}
	req := jobMonitoringRequest{SortBy: "cpu", SortOrder: "desc", Page: 1, PageSize: limit}
	if err := fillJobMonitoringResponse(ginCtx.Request.Context(), jobmonitoring.NewRepository(database.DB), newFixedTimeJobMonitoringPrometheusClient(time.Now()), dataSource, cluster, jobConfig, req, &response); err != nil {
		return nil, err
	}
	if limit > 0 && response.Total > limit {
		return nil, fmt.Errorf("job monitoring source returned %d jobs, exceeding complete-snapshot limit %d", response.Total, limit)
	}
	clusterIDValue := cluster.ID
	samples := directSamples
	for _, variable := range deferredVariables {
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
	return samples, directErr
}

func collectJobMonitoringMetricQuerySamples(ctx context.Context, variables []models.PlatformVariable, cluster models.Cluster, dataSource models.DataSource, jobConfig jobMetricConfig, limit int) ([]models.PlatformVariableSample, []models.PlatformVariable, error) {
	samples := []models.PlatformVariableSample{}
	deferred := make([]models.PlatformVariable, 0, len(variables))
	var firstErr error
	for _, variable := range variables {
		if !jobMonitoringVariableShouldCollectDirectly(variable) {
			deferred = append(deferred, variable)
			continue
		}
		collected, err := collectJobMonitoringMetricQueryVariableSamples(ctx, variable, cluster, dataSource, jobConfig, limit)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		samples = append(samples, collected...)
	}
	return samples, deferred, firstErr
}

func jobMonitoringVariableShouldCollectDirectly(variable models.PlatformVariable) bool {
	if strings.TrimSpace(variable.Key) != "job.query.program_info" && strings.TrimSpace(configString(variable.Config, "kind", "")) != "program_info" {
		return false
	}
	if strings.TrimSpace(configString(variable.Config, "parameter_kind", "")) != "metric_query" {
		return false
	}
	return strings.TrimSpace(configString(variable.Config, "query", "")) != "" && len(jobMonitoringIdentityConfigFromConfig(variable.Config["identity"]).Labels) > 0
}

func collectJobMonitoringMetricQueryVariableSamples(ctx context.Context, variable models.PlatformVariable, cluster models.Cluster, dataSource models.DataSource, jobConfig jobMetricConfig, limit int) ([]models.PlatformVariableSample, error) {
	query := renderJobMonitoringQuery(configString(variable.Config, "query", ""), cluster.Code, jobConfig, "", "")
	now := time.Now()
	window := jobMonitoringMetricQuerySampleWindow(variable)
	result, err := queryPrometheusRange(ctx, dataSource, query, now.Add(-window).Format(time.RFC3339), now.Format(time.RFC3339), "30s")
	if err != nil {
		return nil, err
	}
	identity := jobMonitoringIdentityConfigFromConfig(variable.Config["identity"])
	clusterID := cluster.ID
	previewSamples := make([]PlatformVariablePreviewSample, 0, len(result.Data.Result))
	for _, item := range result.Data.Result {
		subjectKey := jobMonitoringSampleIdentity(jobConfig, configString(variable.Config, "kind", ""), item)
		if subjectKey == "" {
			labelValues := models.JSONB{}
			for key, value := range item.Metric {
				labelValues[key] = value
			}
			for _, label := range identity.Labels {
				if value := strings.TrimSpace(item.Metric[resolveJobAggregationLabel(label, jobConfig)]); value != "" {
					subjectKey = value
					break
				}
			}
			if subjectKey != "" {
				subjectKey = jobmonitoring.CanonicalJobIdentity(subjectKey, labelValues).DisplayJobID
			}
		}
		if subjectKey == "" {
			continue
		}
		labels := models.JSONB{}
		for key, labelValue := range item.Metric {
			labels[key] = labelValue
		}
		text := strings.TrimSpace(item.Metric["program"])
		if text == "" {
			text = strings.TrimSpace(item.Metric["process"])
		}
		value, observedAt, ok := latestPrometheusRangePoint(item)
		if !ok {
			continue
		}
		normalizedValue := normalizeMetricValue(variable.Unit, value)
		previewSamples = append(previewSamples, platformVariableSample(variable, &clusterID, nil, defaultString(identity.SubjectType, "job"), subjectKey, labels, &normalizedValue, text, nil, observedAt))
	}
	if limit > 0 && len(previewSamples) > limit {
		return nil, fmt.Errorf("platform variable %s returned %d series, exceeding complete-snapshot limit %d", variable.Key, len(previewSamples), limit)
	}
	return platformVariablePreviewSamplesToModels(variable, previewSamples), nil
}

func jobMonitoringMetricQuerySampleWindow(variable models.PlatformVariable) time.Duration {
	policy, _ := configMap(variable.Config, "sample_policy")
	seconds := configInt(policy, "range_lookback_seconds", 0)
	if seconds <= 0 {
		seconds = variable.RefreshSeconds * 3
	}
	if seconds < 300 {
		seconds = 300
	}
	if seconds > 1800 {
		seconds = 1800
	}
	return time.Duration(seconds) * time.Second
}

func latestPrometheusRangePoint(item PrometheusQueryResult) (float64, time.Time, bool) {
	points := prometheusBackfillPoints(item)
	if len(points) == 0 {
		return 0, time.Time{}, false
	}
	point := points[len(points)-1]
	return point.value, point.timestamp, true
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
		query = query.Limit(limit + 1)
	}
	if err := query.Find(&nodes).Error; err != nil {
		return nil, err
	}
	if limit > 0 && len(nodes) > limit {
		return nil, fmt.Errorf("cluster %s has more than %d nodes; refusing an incomplete node-health snapshot", cluster.Code, limit)
	}
	columns, templateSource := nodeHealthTableColumns(cluster, nodes, config)
	columns = nodeHealthColumnsForVariables(columns, variables)
	// A sampler must read the upstream source. Reusing the latest projection
	// here creates a feedback loop in which old observations are written back
	// indefinitely and the configured sampling interval is never honored.
	response, _ := buildNodeTableMetricsResponseWithLatest(ctx, cluster, nodes, dataSource, config, columns, templateSource, "", false)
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
			text := nodeTableMetricSampleText(value)
			if value.Message != "" {
				labels["message"] = value.Message
			}
			previewSamples = append(previewSamples, platformVariableSample(variable, &clusterIDValue, &row.NodeID, "node", row.Hostname, labels, value.Value, text, nil, observedAt))
		}
		samples = append(samples, platformVariablePreviewSamplesToModels(variable, previewSamples)...)
	}
	return samples, nil
}

func nodeTableMetricSampleText(value NodeTableMetricValue) string {
	if text := strings.TrimSpace(value.Text); text != "" {
		return text
	}
	return strings.TrimSpace(value.Status)
}

func nodeHealthColumnsForVariables(columns []metricPanelConfig, variables []models.PlatformVariable) []metricPanelConfig {
	wanted := map[string]struct{}{}
	matchedVariables := map[string]struct{}{}
	for _, variable := range variables {
		if field := strings.TrimSpace(configString(variable.Config, "field", "")); field != "" {
			wanted[field] = struct{}{}
		}
		if key := strings.TrimSpace(variable.Key); key != "" {
			wanted[key] = struct{}{}
		}
	}
	result := make([]metricPanelConfig, 0, len(columns))
	for _, column := range columns {
		if _, ok := wanted[strings.TrimSpace(column.Key)]; ok {
			result = append(result, column)
			matchedVariables[strings.TrimSpace(column.Key)] = struct{}{}
			matchedVariables[strings.TrimSpace(column.VariableKey)] = struct{}{}
			continue
		}
		if _, ok := wanted[strings.TrimSpace(column.VariableKey)]; ok {
			result = append(result, column)
			matchedVariables[strings.TrimSpace(column.Key)] = struct{}{}
			matchedVariables[strings.TrimSpace(column.VariableKey)] = struct{}{}
		}
	}
	// Node-detail-only variables are not necessarily visible in the node list
	// template. They still belong to the same node-health upstream collector,
	// so synthesize collector columns from their canonical variable definitions.
	for _, variable := range variables {
		field := strings.TrimSpace(configString(variable.Config, "field", ""))
		if _, ok := matchedVariables[variable.Key]; ok {
			continue
		}
		if _, ok := matchedVariables[field]; ok {
			continue
		}
		query := strings.TrimSpace(configString(variable.Config, "query", ""))
		if field == "" || query == "" {
			continue
		}
		result = append(result, metricPanelConfig{
			Key:         field,
			Title:       variable.Name,
			Type:        defaultString(configString(variable.Config, "column_type", ""), "stat"),
			Unit:        variable.Unit,
			Query:       query,
			VariableKey: variable.Key,
			ValueLabel:  configString(variable.Config, "value_label", ""),
			TTLSeconds:  configInt(variable.Config, "ttl_seconds", 0),
		})
	}
	return result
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
