package api

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"ops-platform/backend/internal/config"
)

const (
	legacyJobNodeCPUAllocationQuery  = `max by (node) (cluster_ext_slurm_job_node_cpus_allocated{site="$cluster",job_id="$job_id"} or cluster_ext_slurm_job_node_cpus_allocated{site="$cluster",array_display_id="$job_id"}) or label_replace(max by (job_id) (cluster_ext_slurm_job_cpus_requested{site="$cluster",job_id="$job_id"}), "node", "$single_node", "job_id", ".+")`
	defaultJobNodeCPUAllocationQuery = `max by (node) (cluster_ext_slurm_job_node_cpus_allocated{site="$cluster",job_id="$job_id"} or cluster_ext_slurm_job_node_cpus_allocated{site="$cluster",array_display_id="$job_id"} or cluster_ext_slurm_job_node_cpus_allocated{site="$cluster",array_job_id="$array_job_id",array_task_id="$array_task_id"}) or label_replace(max by (job_id) (cluster_ext_slurm_job_cpus_requested{site="$cluster",job_id="$job_id"}), "node", "$single_node", "job_id", ".+")`
)

// reconcileDefaultJobNodeAllocation upgrades only the known platform-default
// node-allocation action and per-node CPU allocation query. User-edited rules,
// actions, and queries are left intact.
func reconcileDefaultJobNodeAllocation() (int, error) {
	dir, err := config.ResolveConfigDir("metric-templates")
	if err != nil {
		return 0, fmt.Errorf("resolve metric template config dir for node allocation reconciliation: %w", err)
	}
	path := filepath.Join(dir, defaultJobMonitoringTemplateKey+".json")
	return reconcileExistingJSONFile(path, reconcileJobNodeAllocationJSON)
}

func reconcileJobNodeAllocationJSON(data []byte) ([]byte, int, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, 0, err
	}
	if rawJSONString(root["key"]) != defaultJobMonitoringTemplateKey || rawJSONString(root["type"]) != "job_panel" {
		return data, 0, nil
	}
	var configObject map[string]json.RawMessage
	if err := json.Unmarshal(root["config"], &configObject); err != nil {
		return nil, 0, fmt.Errorf("decode template config: %w", err)
	}
	var jobMonitoring map[string]json.RawMessage
	if err := json.Unmarshal(configObject["job_monitoring"], &jobMonitoring); err != nil {
		return nil, 0, fmt.Errorf("decode job_monitoring config: %w", err)
	}
	changed := 0

	var rules []json.RawMessage
	if err := json.Unmarshal(jobMonitoring["aggregation_rules"], &rules); err != nil {
		return nil, 0, fmt.Errorf("decode aggregation_rules: %w", err)
	}
	for index, rawRule := range rules {
		var rule map[string]json.RawMessage
		if err := json.Unmarshal(rawRule, &rule); err != nil {
			return nil, 0, fmt.Errorf("decode aggregation rule %d: %w", index, err)
		}
		if rawJSONString(rule["input_variable"]) != "job.query.node_allocation_info" || rawJSONString(rule["target_kind"]) != "node_allocation_info" {
			continue
		}
		var actions []json.RawMessage
		if err := json.Unmarshal(rule["actions"], &actions); err != nil {
			return nil, 0, fmt.Errorf("decode node allocation actions: %w", err)
		}
		if hasJobNodeLabelCollection(actions) || !isLegacyNodeAllocationActions(actions) {
			continue
		}
		actions = append(actions, json.RawMessage(`{"op":"collect_variable_from_label","target_variable":"job.nodes","label":"node"}`))
		encodedActions, err := json.Marshal(actions)
		if err != nil {
			return nil, 0, err
		}
		rule["actions"] = encodedActions
		rules[index], err = marshalJSONMap(rule)
		if err != nil {
			return nil, 0, err
		}
		changed++
	}
	if changed > 0 {
		encodedRules, err := json.Marshal(rules)
		if err != nil {
			return nil, 0, err
		}
		jobMonitoring["aggregation_rules"] = encodedRules
	}

	var nodeDetail map[string]json.RawMessage
	if err := json.Unmarshal(jobMonitoring["node_detail"], &nodeDetail); err != nil {
		return nil, 0, fmt.Errorf("decode node_detail config: %w", err)
	}
	var queries []json.RawMessage
	if err := json.Unmarshal(nodeDetail["queries"], &queries); err != nil {
		return nil, 0, fmt.Errorf("decode node_detail queries: %w", err)
	}
	for index, rawQuery := range queries {
		var query map[string]json.RawMessage
		if err := json.Unmarshal(rawQuery, &query); err != nil {
			return nil, 0, fmt.Errorf("decode node detail query %d: %w", index, err)
		}
		if rawJSONString(query["key"]) != "job_node_cpus_allocated" || rawJSONString(query["query"]) != legacyJobNodeCPUAllocationQuery {
			continue
		}
		encoded, err := json.Marshal(defaultJobNodeCPUAllocationQuery)
		if err != nil {
			return nil, 0, err
		}
		query["query"] = encoded
		queries[index], err = marshalJSONMap(query)
		if err != nil {
			return nil, 0, err
		}
		changed++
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
	configObject["job_monitoring"] = encodedJobMonitoring
	encodedConfig, err := marshalJSONMap(configObject)
	if err != nil {
		return nil, 0, err
	}
	root["config"] = encodedConfig
	return marshalReconciledJSON(data, root, changed)
}

func isLegacyNodeAllocationActions(actions []json.RawMessage) bool {
	if len(actions) != 2 {
		return false
	}
	var first, second map[string]json.RawMessage
	if json.Unmarshal(actions[0], &first) != nil || json.Unmarshal(actions[1], &second) != nil {
		return false
	}
	return len(first) == 3 && rawJSONString(first["op"]) == "add_source" &&
		rawJSONString(first["value"]) == "cluster_ext_slurm_job_node_info" &&
		rawJSONString(first["target_variable"]) == "job.sources" &&
		len(second) == 1 && rawJSONString(second["op"]) == "touch"
}

func hasJobNodeLabelCollection(actions []json.RawMessage) bool {
	for _, raw := range actions {
		var action map[string]json.RawMessage
		if json.Unmarshal(raw, &action) != nil {
			continue
		}
		if rawJSONString(action["op"]) == "collect_variable_from_label" &&
			rawJSONString(action["target_variable"]) == "job.nodes" &&
			rawJSONString(action["label"]) == "node" {
			return true
		}
	}
	return false
}
