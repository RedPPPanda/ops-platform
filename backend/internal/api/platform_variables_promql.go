package api

import (
	"context"
	"fmt"
	"strings"

	"ops-platform/backend/internal/models"
)

type promQLVariableSource struct{}

func (promQLVariableSource) Preview(ctx context.Context, variable models.PlatformVariable, opts platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error) {
	query := configString(variable.Config, "query", "")
	if query == "" {
		return nil, nil, fmt.Errorf("config.query is required")
	}
	dataSource, cluster, err := variableDataSourceAndCluster(variable, opts.ClusterID)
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
