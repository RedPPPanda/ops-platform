package api

import (
	"regexp"
	"strconv"
	"strings"

	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func jobMetricSelector(clusterCode string, config jobMetricConfig, user string, node string) string {
	matchers := []string{`cluster="` + escapePrometheusLabelValue(clusterCode) + `"`}
	if user != "" {
		matchers = append(matchers, config.UserLabel+`="`+escapePrometheusLabelValue(user)+`"`)
	}
	if node != "" {
		matchers = append(matchers, config.NodeLabel+`="`+escapePrometheusLabelValue(node)+`"`)
	}
	return strings.Join(matchers, ",")
}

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
	variables := map[string]string{
		"cluster":               clusterCode,
		"rate_window":           config.RateWindow,
		"job_id_label":          config.JobIDLabel,
		"user_label":            config.UserLabel,
		"node_label":            config.NodeLabel,
		"role_label":            config.RoleLabel,
		"hpc_selector":          jobMetricSelector(clusterCode, config, user, node),
		"unified_selector":      unifiedExporterJobMetricSelector(clusterCode, user),
		"unified_node_selector": unifiedExporterNodeJobMetricSelector(clusterCode, user, node),
	}
	if user != "" {
		variables["user"] = user
		variables["user_matcher"] = config.UserLabel + `="` + escapePrometheusLabelValue(user) + `"`
		variables["unified_user_matcher"] = `user="` + escapePrometheusLabelValue(user) + `"`
	} else {
		variables["user"] = ""
		variables["user_matcher"] = ""
		variables["unified_user_matcher"] = ""
	}
	if node != "" {
		variables["hostname"] = node
		variables["node"] = node
		variables["node_matcher"] = config.NodeLabel + `="` + escapePrometheusLabelValue(node) + `"`
		variables["unified_node_matcher"] = `instance=~"` + escapePrometheusRegexValue(node) + `:.*"`
	} else {
		variables["hostname"] = ""
		variables["node"] = ""
		variables["node_matcher"] = ""
		variables["unified_node_matcher"] = ""
	}
	return renderMetricQueryWithVariables(query, variables)
}

func queryGPUDeviceSnapshots(c *gin.Context, dataSource models.DataSource, clusterCode string, node string, config jobMetricConfig) map[string]gpuDeviceSnapshot {
	infoConfig, ok := config.SupportQueries["gpu_device_info"]
	if !ok || strings.TrimSpace(infoConfig.Query) == "" {
		return map[string]gpuDeviceSnapshot{}
	}
	infoQuery := renderJobMonitoringQuery(infoConfig.Query, clusterCode, config, "", node)
	infoResult, err := queryPrometheus(c.Request.Context(), dataSource, infoQuery)
	if err != nil {
		return map[string]gpuDeviceSnapshot{}
	}
	infoUUIDLabel := defaultString(infoConfig.Labels["uuid"], "uuid")
	infoIndexLabel := defaultString(infoConfig.Labels["index"], "index")
	devices := map[string]gpuDeviceSnapshot{}
	for _, sample := range infoResult.Data.Result {
		uuid := strings.TrimSpace(sample.Metric[infoUUIDLabel])
		index := strings.TrimSpace(sample.Metric[infoIndexLabel])
		if uuid != "" && index != "" {
			device := devices[uuid]
			device.index = index
			devices[uuid] = device
		}
	}
	utilConfig, ok := config.SupportQueries["gpu_device_utilization"]
	if !ok || strings.TrimSpace(utilConfig.Query) == "" {
		return devices
	}
	utilQuery := renderJobMonitoringQuery(utilConfig.Query, clusterCode, config, "", node)
	utilResult, err := queryPrometheus(c.Request.Context(), dataSource, utilQuery)
	if err != nil {
		return devices
	}
	utilUUIDLabel := defaultString(utilConfig.Labels["uuid"], "uuid")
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

func collectGPUIndexes(target map[string]struct{}, values ...string) {
	for _, value := range values {
		for _, part := range strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == ' ' || r == '\t' || r == ';'
		}) {
			part = strings.TrimSpace(part)
			part = strings.TrimPrefix(part, "gpu:")
			if part == "" {
				continue
			}
			if _, err := strconv.Atoi(part); err == nil {
				target[part] = struct{}{}
			}
		}
	}
}

func collectGPUIndexesFromLabels(target map[string]struct{}, sample PrometheusQueryResult, labels []string) {
	values := make([]string, 0, len(labels))
	for _, label := range labels {
		if value := strings.TrimSpace(sample.Metric[label]); value != "" {
			values = append(values, value)
		}
	}
	collectGPUIndexes(target, values...)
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
