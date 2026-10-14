package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"

	"ops-platform/backend/internal/config"
)

const (
	defaultJobMonitoringTemplateKey = "job-monitoring-default"
	defaultNodeCPUUsageQuery        = `node_ext_node_cpu_usage_ratio{site="$cluster",instance=~"$node_regex:.*"} * 100`
	legacyNodeCPUUsageQuery         = defaultNodeCPUUsageQuery
	previousRateJobNodeCPUQuery     = `sum by (instance) (clamp_min(rate(node_ext_slurm_job_cpu_seconds_total{site="$cluster",job_id="$job_id"}[$rate_window]), 0) or clamp_min(rate(node_ext_slurm_job_cpu_seconds_total{site="$cluster",array_display_id="$job_id"}[$rate_window]), 0))`
	defaultJobNodeCPUQuery          = `sum by (instance) (clamp_min(deriv(node_ext_slurm_job_cpu_seconds_total{site="$cluster",job_id="$job_id"}[$rate_window]), 0) or clamp_min(deriv(node_ext_slurm_job_cpu_seconds_total{site="$cluster",array_display_id="$job_id"}[$rate_window]), 0))`
)

// reconcileDefaultJobMonitoringCPUQuery migrates only exact shipped defaults
// in the Job Monitoring node-detail panel: the prior rate-based job CPU query
// and stale node-CPU cache preference. User-edited queries or cache settings
// are preserved. It runs before the template is projected.
func reconcileDefaultJobMonitoringCPUQuery() (int, error) {
	dir, err := config.ResolveConfigDir("metric-templates")
	if err != nil {
		return 0, fmt.Errorf("resolve metric template config dir for Job CPU reconciliation: %w", err)
	}
	path := filepath.Join(dir, defaultJobMonitoringTemplateKey+".json")
	return reconcileExistingJSONFile(path, reconcileJobMonitoringCPUQueryJSON)
}

func reconcileJobMonitoringCPUQueryJSON(data []byte) ([]byte, int, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, 0, err
	}
	if rawJSONString(root["key"]) != defaultJobMonitoringTemplateKey || rawJSONString(root["type"]) != "job_panel" {
		return data, 0, nil
	}

	var templateConfig map[string]json.RawMessage
	if err := json.Unmarshal(root["config"], &templateConfig); err != nil {
		return nil, 0, fmt.Errorf("decode template config: %w", err)
	}
	var jobMonitoring map[string]json.RawMessage
	if err := json.Unmarshal(templateConfig["job_monitoring"], &jobMonitoring); err != nil {
		return nil, 0, fmt.Errorf("decode job_monitoring config: %w", err)
	}
	var nodeDetail map[string]json.RawMessage
	if err := json.Unmarshal(jobMonitoring["node_detail"], &nodeDetail); err != nil {
		return nil, 0, fmt.Errorf("decode node_detail config: %w", err)
	}
	var queries []json.RawMessage
	if err := json.Unmarshal(nodeDetail["queries"], &queries); err != nil {
		return nil, 0, fmt.Errorf("decode node_detail queries: %w", err)
	}

	changed := 0
	for index, rawQuery := range queries {
		var query map[string]json.RawMessage
		if err := json.Unmarshal(rawQuery, &query); err != nil {
			return nil, 0, fmt.Errorf("decode node_detail query %d: %w", index, err)
		}
		switch rawJSONString(query["key"]) {
		case "job_node_cpu_cores":
			if rawJSONString(query["query"]) != previousRateJobNodeCPUQuery {
				continue
			}
			query["query"], _ = json.Marshal(defaultJobNodeCPUQuery)
			queries[index], _ = marshalJSONMap(query)
			changed++
		case "node_cpu_usage":
			if rawJSONString(query["query"]) != defaultNodeCPUUsageQuery || !hasLegacyNodeCPUCacheSettings(query) {
				continue
			}
			delete(query, "cache_mode")
			delete(query, "cache_variable_key")
			delete(query, "cache_max_age_seconds")
			queries[index], _ = marshalJSONMap(query)
			changed++
		}
	}
	if changed == 0 {
		return data, 0, nil
	}

	encodedQueries, err := json.Marshal(queries)
	if err != nil {
		return nil, 0, err
	}
	nodeDetail["queries"] = encodedQueries
	encodedNodeDetail, err := marshalJSONMap(nodeDetail)
	if err != nil {
		return nil, 0, err
	}
	jobMonitoring["node_detail"] = encodedNodeDetail
	encodedJobMonitoring, err := marshalJSONMap(jobMonitoring)
	if err != nil {
		return nil, 0, err
	}
	templateConfig["job_monitoring"] = encodedJobMonitoring
	encodedTemplateConfig, err := marshalJSONMap(templateConfig)
	if err != nil {
		return nil, 0, err
	}
	root["config"] = encodedTemplateConfig
	updated, err := marshalJSONMap(root)
	if err != nil {
		return nil, 0, err
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, updated, "", "  "); err != nil {
		return nil, 0, err
	}
	pretty.WriteByte('\n')
	return pretty.Bytes(), changed, nil
}

func hasLegacyNodeCPUCacheSettings(query map[string]json.RawMessage) bool {
	return rawJSONString(query["cache_mode"]) == "prefer_cache" &&
		rawJSONString(query["cache_variable_key"]) == "node_ext.cpu_usage_percent" &&
		bytes.Equal(bytes.TrimSpace(query["cache_max_age_seconds"]), []byte("180"))
}
