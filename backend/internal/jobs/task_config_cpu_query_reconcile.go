package jobs

import (
	"bytes"
	"encoding/json"
	"fmt"
)

const (
	previousRateJobHistoryBackfillCPUQuery     = `sum by (job_id) (clamp_min(rate(node_ext_slurm_job_cpu_seconds_total{site="$cluster",job_id="$job_id"}[$rate_window]), 0))`
	defaultJobHistoryBackfillCPUQuery          = `sum by (job_id) (clamp_min(deriv(node_ext_slurm_job_cpu_seconds_total{site="$cluster",job_id="$job_id"}[$rate_window]), 0))`
	previousRateJobHistoryBackfillNodeCPUQuery = `sum by (node) (label_replace(clamp_min(rate(node_ext_slurm_job_cpu_seconds_total{site="$cluster",job_id="$job_id"}[$rate_window]), 0), "node", "$1", "instance", "([^:]+).*"))`
	defaultJobHistoryBackfillNodeCPUQuery      = `sum by (node) (label_replace(clamp_min(deriv(node_ext_slurm_job_cpu_seconds_total{site="$cluster",job_id="$job_id"}[$rate_window]), 0), "node", "$1", "instance", "([^:]+).*"))`
)

// reconcileLegacyJobHistoryBackfillCPUQueries changes only exact shipped
// rate-based CPU queries that predate the reset-tolerant deriv default. Any
// customized query and all unrelated task fields are preserved.
func reconcileLegacyJobHistoryBackfillCPUQueries(data []byte) ([]byte, bool, error) {
	var document map[string]any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&document); err != nil {
		return nil, false, err
	}
	if document["key"] != "job_history_backfill" || document["type"] != "job_history_backfill" {
		return data, false, nil
	}
	config, ok := document["config"].(map[string]any)
	if !ok {
		return data, false, nil
	}
	backfill, ok := config["backfill"].(map[string]any)
	if !ok {
		return data, false, nil
	}
	changed := reconcileBackfillCPUQueryList(backfill, "job_metrics", previousRateJobHistoryBackfillCPUQuery, defaultJobHistoryBackfillCPUQuery)
	changed = reconcileBackfillCPUQueryList(backfill, "node_metrics", previousRateJobHistoryBackfillNodeCPUQuery, defaultJobHistoryBackfillNodeCPUQuery) || changed
	if !changed {
		return data, false, nil
	}
	updated, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return nil, false, fmt.Errorf("encode migrated backfill config: %w", err)
	}
	return append(updated, '\n'), true, nil
}

func reconcileBackfillCPUQueryList(backfill map[string]any, key, previous, current string) bool {
	items, ok := backfill[key].([]any)
	if !ok {
		return false
	}
	changed := false
	for _, value := range items {
		item, ok := value.(map[string]any)
		if !ok || item["key"] != "cpu" {
			continue
		}
		if item["query"] == previous {
			item["query"] = current
			changed = true
		}
	}
	return changed
}
