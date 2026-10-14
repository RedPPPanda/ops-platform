package jobs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReconcileLegacyJobHistoryBackfillCPUQueries(t *testing.T) {
	fixture := map[string]any{
		"key":  "job_history_backfill",
		"type": "job_history_backfill",
		"config": map[string]any{
			"enabled": true,
			"backfill": map[string]any{
				"job_metrics": []any{
					map[string]any{"key": "cpu", "query": previousRateJobHistoryBackfillCPUQuery},
					map[string]any{"key": "memory", "query": "custom_memory_query"},
				},
				"node_metrics": []any{
					map[string]any{"key": "cpu", "query": previousRateJobHistoryBackfillNodeCPUQuery},
					map[string]any{"key": "gpu", "query": "custom_gpu_query"},
				},
			},
		},
	}
	original, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}

	updated, changed, err := reconcileLegacyJobHistoryBackfillCPUQueries(original)
	if err != nil || !changed {
		t.Fatalf("reconcile changed=%t err=%v, want changed", changed, err)
	}
	var got map[string]any
	if err := json.Unmarshal(updated, &got); err != nil {
		t.Fatal(err)
	}
	config := got["config"].(map[string]any)
	backfill := config["backfill"].(map[string]any)
	jobMetrics := backfill["job_metrics"].([]any)
	if query := jobMetrics[0].(map[string]any)["query"]; query != defaultJobHistoryBackfillCPUQuery {
		t.Fatalf("job CPU query = %v, want migrated reset-tolerant deriv query", query)
	}
	if query := jobMetrics[1].(map[string]any)["query"]; query != "custom_memory_query" {
		t.Fatalf("unrelated memory query changed: %v", query)
	}
	nodeMetrics := backfill["node_metrics"].([]any)
	if query := nodeMetrics[0].(map[string]any)["query"]; query != defaultJobHistoryBackfillNodeCPUQuery {
		t.Fatalf("node CPU query = %v, want migrated reset-tolerant deriv query", query)
	}
	if query := nodeMetrics[1].(map[string]any)["query"]; query != "custom_gpu_query" {
		t.Fatalf("unrelated GPU query changed: %v", query)
	}
	if config["enabled"] != true {
		t.Fatalf("task enabled state changed: %v", config["enabled"])
	}

	second, changed, err := reconcileLegacyJobHistoryBackfillCPUQueries(updated)
	if err != nil || changed || !reflect.DeepEqual(updated, second) {
		t.Fatalf("second reconciliation changed=%t err=%v; migration must be idempotent", changed, err)
	}
}

func TestReconcileLegacyJobHistoryBackfillPreservesCustomQueries(t *testing.T) {
	fixture := map[string]any{
		"key":  "job_history_backfill",
		"type": "job_history_backfill",
		"config": map[string]any{"backfill": map[string]any{
			"job_metrics": []any{
				map[string]any{"key": "cpu", "query": "user_custom_cpu_query"},
				map[string]any{"key": "cpu_raw_rate", "query": `sum by (job_id) (rate(node_ext_slurm_job_cpu_seconds_total{site="$cluster",job_id="$job_id"}[$rate_window]))`},
			},
			"node_metrics": []any{
				map[string]any{"key": "cpu_raw_rate", "query": `sum by (node) (label_replace(rate(node_ext_slurm_job_cpu_seconds_total{site="$cluster",job_id="$job_id"}[$rate_window]), "node", "$1", "instance", "([^:]+).*"))`},
			},
		}},
	}
	original, err := json.Marshal(fixture)
	if err != nil {
		t.Fatal(err)
	}
	updated, changed, err := reconcileLegacyJobHistoryBackfillCPUQueries(original)
	if err != nil || changed || !reflect.DeepEqual(original, updated) {
		t.Fatalf("custom config changed=%t err=%v", changed, err)
	}
}

func TestReconcileLegacyJobHistoryBackfillIgnoresOtherTasks(t *testing.T) {
	document := map[string]any{
		"key": "other_task", "type": "job_history_backfill",
		"config": map[string]any{"backfill": map[string]any{
			"job_metrics": []any{map[string]any{"key": "cpu", "query": previousRateJobHistoryBackfillCPUQuery}},
		}},
	}
	original, err := json.Marshal(document)
	if err != nil {
		t.Fatal(err)
	}
	updated, changed, err := reconcileLegacyJobHistoryBackfillCPUQueries(original)
	if err != nil || changed || string(updated) != string(original) {
		t.Fatalf("non-target task changed=%t err=%v: %s", changed, err, updated)
	}
}

func TestScheduledTaskLoaderPersistsExactBackfillCPUQueryMigration(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scheduled-tasks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_ROOT", root)
	fixture := map[string]any{
		"key": "job_history_backfill", "name": "backfill", "type": "job_history_backfill", "enabled": true,
		"interval_seconds": 300,
		"config": map[string]any{"backfill": map[string]any{
			"job_metrics": []any{map[string]any{"key": "cpu", "query": previousRateJobHistoryBackfillCPUQuery}},
		}},
	}
	data, err := json.MarshalIndent(fixture, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "job_history_backfill.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadScheduledTaskPackageFile(); err != nil {
		t.Fatalf("load task package: %v", err)
	}
	first, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var persisted map[string]any
	if err := json.Unmarshal(first, &persisted); err != nil {
		t.Fatal(err)
	}
	backfill := persisted["config"].(map[string]any)["backfill"].(map[string]any)
	query := backfill["job_metrics"].([]any)[0].(map[string]any)["query"]
	if query != defaultJobHistoryBackfillCPUQuery {
		t.Fatalf("persisted CPU query = %v, want reset-tolerant deriv default", query)
	}
	if _, err := loadScheduledTaskPackageFile(); err != nil {
		t.Fatalf("second load task package: %v", err)
	}
	second, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("second scheduled-task load changed the reconciled file")
	}
}
