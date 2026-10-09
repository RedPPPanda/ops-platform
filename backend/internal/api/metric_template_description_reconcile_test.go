package api

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMetricTemplateDescriptionReconciliationIsScopedAndPreservesOtherFields(t *testing.T) {
	root := t.TempDir()
	metricDir := filepath.Join(root, "metric-templates")
	if err := os.MkdirAll(metricDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_ROOT", root)

	originalItems := map[string]map[string]any{}
	for key, target := range metricTemplateDescriptionTargets() {
		rule := monitoringDescriptionRules[target.Description]
		config := map[string]any{"query": "sum(rate(test_metric[5m]))", "enabled": true}
		if len(target.Nested) > 0 {
			config["rows"] = []any{
				map[string]any{"description": monitoringDescriptionRules["gpfs_storage_pool"].Old, "query": "storage_pool_query"},
				map[string]any{"description": monitoringDescriptionRules["gpfs_pdisk"].Old, "query": "pdisk_query"},
			}
		}
		description := rule.Old
		if key == "hanhai22-新-exporter-性能监控" {
			description = "管理员自定义的性能说明"
		}
		item := map[string]any{
			"key": key, "name": key, "type": target.Type, "enabled": false,
			"description": description, "config": config, "custom_field": "must stay",
		}
		originalItems[key] = item
		writeTestJSON(t, filepath.Join(metricDir, key+".json"), item)
	}
	// A matching legacy sentence outside the known platform template set must not move.
	writeTestJSON(t, filepath.Join(metricDir, "user-template.json"), map[string]any{
		"key": "user-template", "name": "user-template", "type": "custom", "enabled": true,
		"description": monitoringDescriptionRules["cluster_performance"].Old,
		"config":      map[string]any{"query": "user_query"},
	})

	changed, err := reconcileDefaultMonitoringDescriptions()
	if err != nil {
		t.Fatal(err)
	}
	if changed != 15 { // 12 top-level defaults plus two nested GPFS descriptions per cluster.
		t.Fatalf("expected 15 migrated descriptions (one customized description is protected), got %d", changed)
	}

	for key, target := range metricTemplateDescriptionTargets() {
		path := filepath.Join(metricDir, key+".json")
		var after map[string]any
		readTestJSON(t, path, &after)
		wantDescription := monitoringDescriptionRules[target.Description].New
		if key == "hanhai22-新-exporter-性能监控" {
			wantDescription = "管理员自定义的性能说明"
		}
		if after["description"] != wantDescription {
			t.Errorf("%s description = %v, want %q", key, after["description"], wantDescription)
		}
		if after["enabled"] != false || after["custom_field"] != "must stay" {
			t.Errorf("%s non-description fields changed: %#v", key, after)
		}
		if !reflect.DeepEqual(withoutDescriptions(originalItems[key]), withoutDescriptions(after)) {
			t.Errorf("%s fields other than descriptions changed", key)
		}
		cfg := after["config"].(map[string]any)
		if cfg["query"] != "sum(rate(test_metric[5m]))" || cfg["enabled"] != true {
			t.Errorf("%s config fields changed: %#v", key, cfg)
		}
		if len(target.Nested) > 0 {
			rows := cfg["rows"].([]any)
			if rows[0].(map[string]any)["description"] != monitoringDescriptionRules["gpfs_storage_pool"].New || rows[1].(map[string]any)["description"] != monitoringDescriptionRules["gpfs_pdisk"].New {
				t.Errorf("%s nested GPFS descriptions were not migrated: %#v", key, rows)
			}
		}
	}

	var userTemplate map[string]any
	readTestJSON(t, filepath.Join(metricDir, "user-template.json"), &userTemplate)
	if userTemplate["description"] != monitoringDescriptionRules["cluster_performance"].Old {
		t.Fatalf("unrelated template was modified: %v", userTemplate["description"])
	}

	beforeSecondRun, err := os.ReadFile(filepath.Join(metricDir, "hanhai25-新-exporter-gpfs-监控.json"))
	if err != nil {
		t.Fatal(err)
	}
	changed, err = reconcileDefaultMonitoringDescriptions()
	if err != nil {
		t.Fatal(err)
	}
	if changed != 0 {
		t.Fatalf("second reconciliation changed %d descriptions; want 0", changed)
	}
	afterSecondRun, err := os.ReadFile(filepath.Join(metricDir, "hanhai25-新-exporter-gpfs-监控.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(beforeSecondRun, afterSecondRun) {
		t.Fatal("second reconciliation rewrote an already reconciled file")
	}
}

func TestUnifiedExporterDescriptionReconciliationIsScoped(t *testing.T) {
	root := t.TempDir()
	monitoringDir := filepath.Join(root, "monitoring-templates")
	if err := os.MkdirAll(monitoringDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_ROOT", root)

	templates := make([]map[string]any, 0, len(unifiedExporterDescriptionTargets)+1)
	for name, target := range unifiedExporterDescriptionTargets {
		description := monitoringDescriptionRules[target.Description].Old
		if name == "{{prefix}} 新 Exporter 加速卡监控" {
			description = "用户自定义加速卡描述"
		}
		config := map[string]any{"query": "preserve_query", "enabled": false}
		if len(target.Nested) > 0 {
			config["tables"] = []any{
				map[string]any{"description": monitoringDescriptionRules["gpfs_storage_pool"].Old, "query": "pool_query"},
				map[string]any{"description": monitoringDescriptionRules["gpfs_pdisk"].Old, "query": "disk_query"},
			}
		}
		templates = append(templates, map[string]any{"name": name, "type": target.Type, "description": description, "config": config})
	}
	templates = append(templates, map[string]any{
		"name": "custom monitoring", "type": "custom", "description": monitoringDescriptionRules["cluster_performance"].Old,
		"config": map[string]any{"query": "custom_query"},
	})
	path := filepath.Join(monitoringDir, "unified_exporter.json")
	originalRoot := map[string]any{"messages": []string{"keep"}, "templates": templates, "custom_root": true}
	writeTestJSON(t, path, originalRoot)

	changed, err := reconcileDefaultMonitoringDescriptions()
	if err != nil {
		t.Fatal(err)
	}
	if changed != 8 { // Six standard descriptions (GPU is customized) and two GPFS table descriptions.
		t.Fatalf("expected 8 unified-exporter description updates, got %d", changed)
	}

	var result map[string]any
	readTestJSON(t, path, &result)
	if result["custom_root"] != true || !reflect.DeepEqual(result["messages"], []any{"keep"}) {
		t.Fatalf("unrelated root fields changed: %#v", result)
	}
	if !reflect.DeepEqual(withoutDescriptions(originalRoot), withoutDescriptions(result)) {
		t.Fatal("unified exporter fields other than descriptions changed")
	}
	items := result["templates"].([]any)
	byName := map[string]map[string]any{}
	for _, raw := range items {
		item := raw.(map[string]any)
		byName[item["name"].(string)] = item
	}
	for name, target := range unifiedExporterDescriptionTargets {
		want := monitoringDescriptionRules[target.Description].New
		if name == "{{prefix}} 新 Exporter 加速卡监控" {
			want = "用户自定义加速卡描述"
		}
		item := byName[name]
		if item["description"] != want {
			t.Errorf("%s description = %v, want %q", name, item["description"], want)
		}
		cfg := item["config"].(map[string]any)
		if cfg["query"] != "preserve_query" || cfg["enabled"] != false {
			t.Errorf("%s config changed: %#v", name, cfg)
		}
	}
	if byName["custom monitoring"]["description"] != monitoringDescriptionRules["cluster_performance"].Old {
		t.Fatal("unrelated unified-exporter template was modified")
	}

	changed, err = reconcileDefaultMonitoringDescriptions()
	if err != nil || changed != 0 {
		t.Fatalf("unified-exporter reconciliation is not idempotent: changed=%d err=%v", changed, err)
	}
}

func TestMetricTemplateProjectionLoadsReconciledDescription(t *testing.T) {
	root := t.TempDir()
	metricDir := filepath.Join(root, "metric-templates")
	if err := os.MkdirAll(metricDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_ROOT", root)

	key := "hanhai22-新-exporter-性能监控"
	old := map[string]any{
		"id": 91, "key": key, "name": "performance", "type": "cluster_panel", "enabled": true,
		"description": monitoringDescriptionRules["cluster_performance"].Old,
		"config":      map[string]any{"query": "must_remain", "threshold": 7},
	}
	path := filepath.Join(metricDir, key+".json")
	writeTestJSON(t, path, old)

	if _, err := reconcileDefaultMonitoringDescriptions(); err != nil {
		t.Fatal(err)
	}
	items, err := loadMetricTemplateConfigFiles()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range items {
		if item.Key != key {
			continue
		}
		found = true
		if item.Description != monitoringDescriptionRules["cluster_performance"].New {
			t.Fatalf("projection input description = %q", item.Description)
		}
		if item.ID != 91 || !item.Enabled || item.Config["query"] != "must_remain" {
			t.Fatalf("projection input fields changed: %#v", item)
		}
	}
	if !found {
		t.Fatalf("reconciled template %q missing from projection input", key)
	}
}

func TestMetricTemplateReconciliationSkipsUnexpectedTemplateType(t *testing.T) {
	key := "hanhai22-新-exporter-性能监控"
	data, err := json.Marshal(map[string]any{
		"key": key, "type": "custom", "description": monitoringDescriptionRules["cluster_performance"].Old,
	})
	if err != nil {
		t.Fatal(err)
	}
	updated, changed, err := reconcileMetricTemplateDescriptions(data, key)
	if err != nil || changed != 0 || !bytes.Equal(updated, data) {
		t.Fatalf("unexpected template type should be untouched: changed=%d err=%v", changed, err)
	}
}

func writeTestJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readTestJSON(t *testing.T, path string, target any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		t.Fatal(err)
	}
}

func withoutDescriptions(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		copy := make(map[string]any, len(typed))
		for key, item := range typed {
			if key == "description" {
				continue
			}
			copy[key] = withoutDescriptions(item)
		}
		return copy
	case []any:
		copy := make([]any, len(typed))
		for index, item := range typed {
			copy[index] = withoutDescriptions(item)
		}
		return copy
	case []map[string]any:
		copy := make([]any, len(typed))
		for index, item := range typed {
			copy[index] = withoutDescriptions(item)
		}
		return copy
	case []string:
		copy := make([]any, len(typed))
		for index, item := range typed {
			copy[index] = item
		}
		return copy
	default:
		return value
	}
}
