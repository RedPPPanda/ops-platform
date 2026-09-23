package api

import (
	"context"
	"fmt"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

type promQLVariableSource struct{}

func (promQLVariableSource) Preview(ctx context.Context, variable models.PlatformVariable, opts platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error) {
	executionVariable, err := promQLExecutionVariable(variable)
	if err != nil {
		return nil, nil, err
	}
	query := configString(executionVariable.Config, "query", "")
	if query == "" {
		return nil, nil, fmt.Errorf("config.query is required")
	}
	dataSource, cluster, err := variableDataSourceAndCluster(executionVariable, opts.ClusterID)
	if err != nil {
		return nil, nil, err
	}
	if dataSource.Type != "prometheus" {
		return nil, nil, fmt.Errorf("unsupported data source type")
	}
	if cluster != nil {
		query = renderMetricQueryForCluster(query, *cluster, "", "")
	}
	result, err := queryPrometheus(ctx, dataSource, query)
	if err != nil {
		return nil, nil, err
	}
	if rule, ok := configMap(variable.Config, "extract_rule"); ok && len(rule) > 0 {
		return extractPrometheusVariableSamples(variable, cluster, result.Data.Result, rule), defaultPlatformVariablePreviewColumns(), nil
	}
	subjectType := configString(variable.Config, "subject_type", variable.ScopeType)
	subjectLabel := configString(variable.Config, "subject_label", "")
	nodeLabel := configString(variable.Config, "node_label", "instance")
	samples := make([]PlatformVariablePreviewSample, 0, len(result.Data.Result))
	for _, item := range result.Data.Result {
		value := normalizeMetricValue(variable.Unit, prometheusSampleValue(item))
		labels := models.JSONB{}
		for key, labelValue := range item.Metric {
			labels[key] = labelValue
		}
		subjectKey := ""
		if subjectLabel != "" {
			subjectKey = item.Metric[subjectLabel]
		}
		if subjectKey == "" && subjectType == "node" {
			subjectKey = hostnameFromInstance(item.Metric[nodeLabel])
		}
		if subjectKey == "" {
			subjectKey = strings.Join(sortedMetricLabels(item.Metric), ",")
		}
		var clusterID *uint
		if cluster != nil {
			id := cluster.ID
			clusterID = &id
		}
		samples = append(samples, platformVariableSample(variable, clusterID, nil, subjectType, subjectKey, labels, &value, "", nil, prometheusSampleTimestampOrNow(item)))
	}
	return samples, defaultPlatformVariablePreviewColumns(), nil
}

func promQLExecutionVariable(variable models.PlatformVariable) (models.PlatformVariable, error) {
	sourceKey := strings.TrimSpace(configString(variable.Config, "source_variable_key", ""))
	if sourceKey == "" {
		return variable, nil
	}
	if sourceKey == variable.Key {
		return models.PlatformVariable{}, fmt.Errorf("source_variable_key cannot reference itself")
	}
	var source models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND key = ?", platformVariableDefinitionSource, sourceKey).First(&source).Error; err != nil {
		return models.PlatformVariable{}, fmt.Errorf("source platform variable not found")
	}
	if strings.TrimSpace(configString(source.Config, "source_variable_key", "")) != "" {
		return models.PlatformVariable{}, fmt.Errorf("nested source_variable_key is not supported")
	}
	if platformVariableSchemaFor(source).RuntimeType != "promql" || strings.TrimSpace(configString(source.Config, "query", "")) == "" {
		return models.PlatformVariable{}, fmt.Errorf("source platform variable must provide a PromQL query")
	}
	if !source.Enabled {
		return models.PlatformVariable{}, fmt.Errorf("source platform variable is disabled")
	}
	return source, nil
}
