package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestMonitoringTemplateImportUsesConfigRoot(t *testing.T) {
	root := t.TempDir()
	monitoringDir := filepath.Join(root, "monitoring-templates")
	if err := os.MkdirAll(monitoringDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := map[string]any{
		"templates": []map[string]any{{
			"name":   "{{prefix}} node panel",
			"type":   "node_panel",
			"config": map[string]any{"query": "up{site=\"$cluster\"}"},
		}},
	}
	data, err := json.Marshal(content)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(monitoringDir, "unified_exporter.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_ROOT", root)

	items, _, ok := loadMonitoringTemplateImportItems("unified_exporter", models.Cluster{Code: "public-test"})
	if !ok || len(items) != 1 {
		t.Fatalf("expected one template from CONFIG_ROOT, got ok=%v items=%d", ok, len(items))
	}
	if items[0].Name != "public-test node panel" {
		t.Fatalf("prefix substitution failed: %q", items[0].Name)
	}
}

func TestUnifiedExporterJobPanelGetsCurrentDefaultContract(t *testing.T) {
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	configRoot := filepath.Join(filepath.Dir(filename), "..", "..", "..", "configs")
	t.Setenv("CONFIG_ROOT", configRoot)

	items, _, ok := loadMonitoringTemplateImportItems("unified_exporter", models.Cluster{Code: "public-test"})
	if !ok {
		t.Fatal("unified_exporter config was not loaded")
	}
	for _, item := range items {
		if item.Type != "job_panel" {
			continue
		}
		if err := validateMetricTemplateConfig(models.MetricTemplate{Type: item.Type, Config: item.Config}); err != nil {
			t.Fatalf("imported job panel is invalid: %v", err)
		}
		jobConfig, ok := item.Config["job_monitoring"].(models.JSONB)
		if !ok {
			if raw, exists := item.Config["job_monitoring"].(map[string]any); exists {
				jobConfig = models.JSONB(raw)
				ok = true
			}
		}
		if !ok || len(jobConfig) == 0 || jobConfig["execution_plan"] == nil {
			t.Fatal("imported job panel has no execution_plan")
		}
		return
	}
	t.Fatal("unified_exporter config has no job_panel")
}

func TestMonitoringTemplateBlocksRestoreMissingGPFSQuotaQueries(t *testing.T) {
	groups := monitoringTemplateBlocks(models.JSONB{
		"blocks": []any{models.JSONB{
			"key":     "gpfs_quota_usage",
			"type":    "table",
			"queries": models.JSONB{},
		}},
	})
	if len(groups) != 1 {
		t.Fatalf("expected one monitoring block, got %d", len(groups))
	}
	queries, ok := jsonMap(groups[0]["queries"])
	if !ok || len(queries) != 7 {
		t.Fatalf("expected seven GPFS quota queries, got %#v", groups[0]["queries"])
	}
	if queries["block_usage_bytes"] != `cluster_ext_gpfs_api_quota_block_usage_bytes{site="$cluster"}` {
		t.Fatalf("unexpected GPFS usage query: %#v", queries["block_usage_bytes"])
	}
}
