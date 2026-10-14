package api

import "strings"

func jobNodeDetailQueryCacheMode(query JobMonitoringNodeDetailQuery) string {
	mode := strings.TrimSpace(query.CacheMode)
	if mode == "" && strings.TrimSpace(query.CacheVariableKey) != "" {
		return "prefer_cache"
	}
	if mode == "" {
		return "disabled"
	}
	return mode
}

func renderJobNodeDetailQuery(query string, clusterCode string, config jobMetricConfig, jobID string, rows []JobNodeDetailRow) string {
	arrayJobID, arrayTaskID := jobNodeDetailArrayIdentity(jobID)
	variables := map[string]string{
		"cluster":               clusterCode,
		"rate_window":           config.RateWindow,
		"job_id":                escapePrometheusLabelValue(jobID),
		"array_job_id":          escapePrometheusLabelValue(arrayJobID),
		"array_task_id":         escapePrometheusLabelValue(arrayTaskID),
		"job_id_label":          resolveJobAggregationLabel("$job_id_label", config),
		"node_label":            resolveJobAggregationLabel("$node_label", config),
		"instance_label":        resolveJobAggregationLabel("$instance_label", config),
		"unified_selector":      unifiedExporterJobMetricSelector(clusterCode, ""),
		"unified_node_selector": unifiedExporterNodeJobMetricSelector(clusterCode, "", ""),
		"node_regex":            jobNodeDetailRegex(rows),
		"single_node":           escapePrometheusLabelValue(jobNodeDetailSingleNode(rows)),
	}
	variables["job_id_matcher"] = variables["job_id_label"] + `="` + escapePrometheusLabelValue(jobID) + `"`
	return renderMetricQueryWithVariables(query, variables)
}

func jobNodeDetailArrayIdentity(jobID string) (string, string) {
	parent, task, ok := strings.Cut(strings.TrimSpace(jobID), "_")
	if !ok || strings.Contains(task, "_") || !numericJobIDPattern.MatchString(parent) || !numericJobIDPattern.MatchString(task) {
		// A non-array sentinel prevents matchers for missing array labels from
		// accidentally selecting unrelated non-array series.
		return "__not_array__", "__not_array__"
	}
	return parent, task
}

func jobNodeDetailSingleNode(rows []JobNodeDetailRow) string {
	if len(rows) != 1 {
		return ""
	}
	if strings.TrimSpace(rows[0].Node.Hostname) != "" {
		return strings.TrimSpace(rows[0].Node.Hostname)
	}
	return strings.TrimSpace(rows[0].Name)
}

func jobNodeDetailRegex(rows []JobNodeDetailRow) string {
	items := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.Node.Hostname != "" {
			items = append(items, escapePrometheusRegexValue(row.Node.Hostname))
		}
	}
	if len(items) == 0 {
		return ".*"
	}
	if len(items) == 1 {
		return items[0]
	}
	// Keep the hostname alternatives grouped. Templates commonly append a
	// port suffix (for example, "$node_regex:.*"); without grouping that
	// suffix applies only to the final alternative.
	return "(" + strings.Join(items, "|") + ")"
}

func jobNodeDetailRowIndex(rows []JobNodeDetailRow, relation JobMonitoringNodeRelationConfig) map[string]int {
	index := map[string]int{}
	for rowIndex, row := range rows {
		for _, candidate := range normalizeJobNodeCandidates(row.Node.Hostname, relation.Normalizers) {
			index[candidate] = rowIndex
		}
		for _, candidate := range normalizeJobNodeCandidates(row.Name, relation.Normalizers) {
			index[candidate] = rowIndex
		}
	}
	return index
}

func jobNodeDetailSampleNodeName(labels map[string]string, query JobMonitoringNodeDetailQuery, config jobMetricConfig) string {
	nodeLabel := defaultString(query.NodeLabel, config.View.NodeDetail.NodeLabel)
	if nodeLabel == "" {
		nodeLabel = "node"
	}
	if value := strings.TrimSpace(labels[nodeLabel]); value != "" {
		return value
	}
	instanceLabel := defaultString(query.InstanceLabel, config.View.NodeDetail.InstanceLabel)
	if instanceLabel == "" {
		instanceLabel = "instance"
	}
	return hostnameFromInstance(labels[instanceLabel])
}

func findJobNodeDetailRow(nodeName string, relation JobMonitoringNodeRelationConfig, index map[string]int) (int, bool) {
	for _, candidate := range normalizeJobNodeCandidates(nodeName, relation.Normalizers) {
		if row, ok := index[candidate]; ok {
			return row, true
		}
	}
	return 0, false
}
