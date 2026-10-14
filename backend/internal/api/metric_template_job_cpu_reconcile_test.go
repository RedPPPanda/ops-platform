package api

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestJobMonitoringNodeCPUReconciliationRemovesOnlyExactDefaultCacheAndIsIdempotent(t *testing.T) {
	root := t.TempDir()
	metricDir := filepath.Join(root, "metric-templates")
	if err := os.MkdirAll(metricDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_ROOT", root)

	path := filepath.Join(metricDir, defaultJobMonitoringTemplateKey+".json")
	original := jobMonitoringCPUFixture(legacyNodeCPUUsageQuery, true)
	writeTestJSON(t, path, original)

	changed, err := reconcileDefaultJobMonitoringCPUQuery()
	if err != nil {
		t.Fatal(err)
	}
	if changed != 1 {
		t.Fatalf("migrated cache settings count = %d, want 1", changed)
	}

	var migrated map[string]any
	readTestJSON(t, path, &migrated)
	query := jobMonitoringCPUFixtureQuery(t, migrated)
	if query["query"] != defaultNodeCPUUsageQuery {
		t.Fatalf("query = %v, want supported node CPU metric unchanged", query["query"])
	}
	for _, key := range []string{"cache_mode", "cache_variable_key", "cache_max_age_seconds"} {
		if _, exists := query[key]; exists {
			t.Errorf("legacy cache field %q remains", key)
		}
	}
	if query["title"] != "节点 CPU" || query["unit"] != "%" || query["node_label"] != "instance" {
		t.Fatalf("unrelated query fields changed: %#v", query)
	}

	secondRunBefore, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	changed, err = reconcileDefaultJobMonitoringCPUQuery()
	if err != nil || changed != 0 {
		t.Fatalf("second run changed=%d err=%v", changed, err)
	}
	secondRunAfter, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(secondRunBefore, secondRunAfter) {
		t.Fatal("second run rewrote the migrated runtime config")
	}
}

func TestJobMonitoringNodeCPUReconciliationPreservesUserOverrides(t *testing.T) {
	cases := []struct {
		name  string
		query string
		cache bool
	}{
		{name: "custom query", query: "custom_cpu_metric * 7", cache: true},
		{name: "custom cache policy", query: legacyNodeCPUUsageQuery, cache: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			data, err := json.Marshal(jobMonitoringCPUFixture(testCase.query, testCase.cache))
			if err != nil {
				t.Fatal(err)
			}
			updated, changed, err := reconcileJobMonitoringCPUQueryJSON(data)
			if err != nil || changed != 0 {
				t.Fatalf("changed=%d err=%v", changed, err)
			}
			if !bytes.Equal(data, updated) {
				t.Fatal("user-edited config was modified")
			}
		})
	}
}

func TestJobMonitoringNodeCPUReconciliationPreservesUnrelatedTemplates(t *testing.T) {
	data, err := json.Marshal(map[string]any{
		"key": "user-job-template", "type": "job_panel",
		"config": map[string]any{"job_monitoring": map[string]any{"node_detail": map[string]any{"queries": []any{
			map[string]any{"key": "node_cpu_usage", "query": legacyNodeCPUUsageQuery, "cache_mode": "prefer_cache", "cache_variable_key": "node_ext.cpu_usage_percent", "cache_max_age_seconds": 180},
		}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	updated, changed, err := reconcileJobMonitoringCPUQueryJSON(data)
	if err != nil || changed != 0 || !bytes.Equal(data, updated) {
		t.Fatalf("unrelated template changed=%d err=%v", changed, err)
	}
}

func TestJobMonitoringDetailCPUQueryMigratesExactRateDefaultToDeriv(t *testing.T) {
	data, err := json.Marshal(map[string]any{
		"key": defaultJobMonitoringTemplateKey, "type": "job_panel", "enabled": true,
		"config": map[string]any{"job_monitoring": map[string]any{"node_detail": map[string]any{"queries": []any{
			map[string]any{"key": "job_node_cpu_cores", "title": "作业 CPU", "query": previousRateJobNodeCPUQuery},
			map[string]any{"key": "unrelated", "query": "keep_me"},
		}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	updated, changed, err := reconcileJobMonitoringCPUQueryJSON(data)
	if err != nil || changed != 1 {
		t.Fatalf("changed=%d err=%v, want one exact default migration", changed, err)
	}
	var document map[string]any
	if err := json.Unmarshal(updated, &document); err != nil {
		t.Fatal(err)
	}
	jobMonitoring := document["config"].(map[string]any)["job_monitoring"].(map[string]any)
	queries := jobMonitoring["node_detail"].(map[string]any)["queries"].([]any)
	if got := queries[0].(map[string]any)["query"]; got != defaultJobNodeCPUQuery {
		t.Fatalf("job node CPU query = %v, want reset-tolerant deriv query", got)
	}
	if got := queries[1].(map[string]any)["query"]; got != "keep_me" {
		t.Fatalf("unrelated query changed: %v", got)
	}
	second, secondChanged, err := reconcileJobMonitoringCPUQueryJSON(updated)
	if err != nil || secondChanged != 0 || !bytes.Equal(second, updated) {
		t.Fatalf("second migration changed=%d err=%v; want idempotent", secondChanged, err)
	}
}

func TestJobMonitoringDetailPreservesCustomCPUQuery(t *testing.T) {
	data, err := json.Marshal(map[string]any{
		"key": defaultJobMonitoringTemplateKey, "type": "job_panel",
		"config": map[string]any{"job_monitoring": map[string]any{"node_detail": map[string]any{"queries": []any{
			map[string]any{"key": "job_node_cpu_cores", "query": "user_custom_cpu_query"},
		}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	updated, changed, err := reconcileJobMonitoringCPUQueryJSON(data)
	if err != nil || changed != 0 || !bytes.Equal(updated, data) {
		t.Fatalf("custom CPU query was modified: changed=%d err=%v", changed, err)
	}
}

func TestJobMonitoringProjectionReadsReconciledNodeCPUQuery(t *testing.T) {
	root := t.TempDir()
	metricDir := filepath.Join(root, "metric-templates")
	if err := os.MkdirAll(metricDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_ROOT", root)
	path := filepath.Join(metricDir, defaultJobMonitoringTemplateKey+".json")
	writeTestJSON(t, path, jobMonitoringCPUFixture(legacyNodeCPUUsageQuery, true))

	if _, err := reconcileDefaultJobMonitoringCPUQuery(); err != nil {
		t.Fatal(err)
	}
	items, err := loadMetricTemplateConfigFiles()
	if err != nil {
		t.Fatal(err)
	}
	var projected map[string]any
	for _, item := range items {
		if item.Key != defaultJobMonitoringTemplateKey {
			continue
		}
		projected = item.Config
		break
	}
	if projected == nil {
		t.Fatal("default Job Monitoring template missing from projection input")
	}
	jobMonitoring := projected["job_monitoring"].(map[string]any)
	nodeDetail := jobMonitoring["node_detail"].(map[string]any)
	queries := nodeDetail["queries"].([]any)
	query := queries[0].(map[string]any)
	if query["query"] != defaultNodeCPUUsageQuery {
		t.Fatalf("projection query = %v, want supported node CPU query", query["query"])
	}
}

func jobMonitoringCPUFixture(query string, legacyCache bool) map[string]any {
	item := map[string]any{
		"key":         defaultJobMonitoringTemplateKey,
		"type":        "job_panel",
		"enabled":     true,
		"name":        "Job Monitoring",
		"description": "preserve this description",
		"config": map[string]any{"job_monitoring": map[string]any{"node_detail": map[string]any{"enabled": true, "queries": []any{
			map[string]any{"key": "node_cpu_usage", "title": "节点 CPU", "type": "stat", "unit": "%", "node_label": "instance", "query": query},
			map[string]any{"key": "other", "query": "keep_me"},
		}}}},
		"custom": map[string]any{"value": "preserve"},
	}
	if legacyCache {
		queries := item["config"].(map[string]any)["job_monitoring"].(map[string]any)["node_detail"].(map[string]any)["queries"].([]any)
		cpuQuery := queries[0].(map[string]any)
		cpuQuery["cache_mode"] = "prefer_cache"
		cpuQuery["cache_variable_key"] = "node_ext.cpu_usage_percent"
		cpuQuery["cache_max_age_seconds"] = 180
	}
	return item
}

func jobMonitoringCPUFixtureQuery(t *testing.T, template map[string]any) map[string]any {
	t.Helper()
	config := template["config"].(map[string]any)
	jobMonitoring := config["job_monitoring"].(map[string]any)
	nodeDetail := jobMonitoring["node_detail"].(map[string]any)
	queries := nodeDetail["queries"].([]any)
	query := queries[0].(map[string]any)
	if len(queries) < 2 || !reflect.DeepEqual(queries[1].(map[string]any)["query"], "keep_me") {
		t.Fatal("unrelated query was not preserved")
	}
	return query
}
