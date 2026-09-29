package api

import (
	"context"
	"regexp"
	"strconv"
	"strings"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

func unifiedExporterJobMetricSelector(clusterCode string, user string) string {
	matchers := []string{`site="` + escapePrometheusLabelValue(clusterCode) + `"`}
	if user != "" {
		matchers = append(matchers, `user="`+escapePrometheusLabelValue(user)+`"`)
	}
	return strings.Join(matchers, ",")
}

func unifiedExporterNodeJobMetricSelector(clusterCode string, user string, node string) string {
	matchers := []string{`site="` + escapePrometheusLabelValue(clusterCode) + `"`}
	if user != "" {
		matchers = append(matchers, `user="`+escapePrometheusLabelValue(user)+`"`)
	}
	if node != "" {
		matchers = append(matchers, `instance=~"`+escapePrometheusRegexValue(node)+`:.*"`)
	}
	return strings.Join(matchers, ",")
}

func renderJobMonitoringQuery(query string, clusterCode string, config jobMetricConfig, user string, node string) string {
	userLabel := resolveJobAggregationLabel("$user_label", config)
	nodeLabel := resolveJobAggregationLabel("$node_label", config)
	jobSuffix := config.JobSuffix
	if strings.TrimSpace(jobSuffix) == "" {
		jobSuffix = clusterCode
	}
	variables := map[string]string{
		"cluster":               clusterCode,
		"job_suffix":            jobSuffix,
		"rate_window":           config.RateWindow,
		"job_id_label":          resolveJobAggregationLabel("$job_id_label", config),
		"user_label":            userLabel,
		"node_label":            nodeLabel,
		"role_label":            resolveJobAggregationLabel("$role_label", config),
		"unified_selector":      unifiedExporterJobMetricSelector(clusterCode, user),
		"unified_node_selector": unifiedExporterNodeJobMetricSelector(clusterCode, user, node),
	}
	if user != "" {
		variables["user"] = user
		variables["user_matcher"] = userLabel + `="` + escapePrometheusLabelValue(user) + `"`
		variables["unified_user_matcher"] = `user="` + escapePrometheusLabelValue(user) + `"`
	} else {
		variables["user"] = ""
		variables["user_matcher"] = ""
		variables["unified_user_matcher"] = ""
	}
	if node != "" {
		variables["hostname"] = node
		variables["node"] = node
		variables["node_matcher"] = nodeLabel + `="` + escapePrometheusLabelValue(node) + `"`
		variables["unified_node_matcher"] = `instance=~"` + escapePrometheusRegexValue(node) + `:.*"`
	} else {
		variables["hostname"] = ""
		variables["node"] = ""
		variables["node_matcher"] = ""
		variables["unified_node_matcher"] = ""
	}
	return renderMetricQueryWithVariables(query, variables)
}

func queryDeviceSnapshots(ctx context.Context, prometheus jobmonitoring.PrometheusClient, dataSource models.DataSource, clusterCode string, node string, config jobMetricConfig) map[string]map[string]deviceSnapshot {
	snapshots := map[string]map[string]deviceSnapshot{}
	for key, mapping := range config.DeviceMappings {
		devices := queryDeviceMappingSnapshots(ctx, prometheus, dataSource, clusterCode, node, config, mapping)
		if len(devices) > 0 {
			snapshots[key] = devices
		}
	}
	return snapshots
}

func queryDeviceMappingSnapshots(ctx context.Context, prometheus jobmonitoring.PrometheusClient, dataSource models.DataSource, clusterCode string, node string, config jobMetricConfig, mapping JobMonitoringDeviceMapping) map[string]deviceSnapshot {
	infoConfig, ok := config.SupportQueries[mapping.IndexSource.SupportQuery]
	if !ok || strings.TrimSpace(infoConfig.Query) == "" {
		return map[string]deviceSnapshot{}
	}
	infoQuery := renderJobMonitoringQuery(infoConfig.Query, clusterCode, config, "", node)
	infoResult, err := prometheus.Query(ctx, dataSource, infoQuery)
	if err != nil {
		return map[string]deviceSnapshot{}
	}
	infoUUIDLabel := defaultString(mapping.IndexSource.IdentityLabel, mapping.IdentityLabel)
	infoIndexLabel := mapping.IndexSource.ValueLabel
	devices := map[string]deviceSnapshot{}
	for _, sample := range infoResult.Data.Result {
		uuid := strings.TrimSpace(sample.Metric[infoUUIDLabel])
		index := strings.TrimSpace(sample.Metric[infoIndexLabel])
		if uuid != "" && index != "" {
			device := devices[uuid]
			device.index = index
			devices[uuid] = device
		}
	}
	utilConfig, ok := config.SupportQueries[mapping.UtilizationSource.SupportQuery]
	if !ok || strings.TrimSpace(utilConfig.Query) == "" {
		return devices
	}
	utilQuery := renderJobMonitoringQuery(utilConfig.Query, clusterCode, config, "", node)
	utilResult, err := prometheus.Query(ctx, dataSource, utilQuery)
	if err != nil {
		return devices
	}
	utilUUIDLabel := defaultString(mapping.UtilizationSource.IdentityLabel, mapping.IdentityLabel)
	for _, sample := range utilResult.Data.Result {
		uuid := strings.TrimSpace(sample.Metric[utilUUIDLabel])
		if uuid == "" {
			continue
		}
		device := devices[uuid]
		device.utilization = prometheusSampleValue(sample)
		devices[uuid] = device
	}
	return devices
}

func collectDeviceIndexes(target map[string]struct{}, values ...string) {
	for _, value := range values {
		for _, part := range strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == ';'
		}) {
			part = strings.TrimSpace(part)
			if before, after, ok := strings.Cut(part, ":"); ok && before != "" && after != "" {
				part = after
			}
			if part == "" {
				continue
			}
			if _, err := strconv.Atoi(part); err == nil {
				target[part] = struct{}{}
			}
		}
	}
}

func collectDeviceIndexesFromLabels(target map[string]struct{}, sample PrometheusQueryResult, labels []string) {
	values := make([]string, 0, len(labels))
	for _, label := range labels {
		if value := strings.TrimSpace(sample.Metric[label]); value != "" {
			values = append(values, value)
		}
	}
	collectDeviceIndexes(target, values...)
}

func escapePrometheusLabelValue(value string) string {
	value = strings.ReplaceAll(value, `\`, `\\`)
	value = strings.ReplaceAll(value, `"`, `\"`)
	value = strings.ReplaceAll(value, "\n", `\n`)
	return value
}

func escapePrometheusRegexValue(value string) string {
	return escapePrometheusLabelValue(regexp.QuoteMeta(value))
}
