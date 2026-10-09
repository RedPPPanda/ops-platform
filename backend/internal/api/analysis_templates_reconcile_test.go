package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestReconcileLegacyAnalysisDescriptionIsExactAndNarrow(t *testing.T) {
	template := AnalysisTemplate{
		Key: "job-analysis-default",
		Panels: []AnalysisPanelConfig{{
			Key:           "running_program_distribution",
			Description:   legacyRunningProgramDistributionDescription,
			Dataset:       "job_running_program_window",
			Metric:        "job_id",
			GroupBy:       "program",
			Visualization: "pie",
		}},
	}
	if !reconcileLegacyAnalysisDescriptions(&template) {
		t.Fatal("expected known legacy default description to be reconciled")
	}
	panel := template.Panels[0]
	if panel.Description != runningProgramDistributionDescription {
		t.Fatalf("description = %q", panel.Description)
	}
	if panel.Dataset != "job_running_program_window" || panel.Metric != "job_id" || panel.GroupBy != "program" || panel.Visualization != "pie" {
		t.Fatalf("reconciliation changed unrelated panel fields: %#v", panel)
	}
	if reconcileLegacyAnalysisDescriptions(&template) {
		t.Fatal("expected reconciliation to be idempotent")
	}
}

func TestReconcileLegacyAnalysisDescriptionPreservesUserChanges(t *testing.T) {
	customDescription := "用户定制的程序分布说明"
	cases := []AnalysisTemplate{
		{Key: "job-analysis-default", Panels: []AnalysisPanelConfig{{Key: "running_program_distribution", Description: customDescription}}},
		{Key: "job-analysis-default", Panels: []AnalysisPanelConfig{{Key: "other_panel", Description: legacyRunningProgramDistributionDescription}}},
		{Key: "custom-analysis", Panels: []AnalysisPanelConfig{{Key: "running_program_distribution", Description: legacyRunningProgramDistributionDescription}}},
	}
	for index := range cases {
		if reconcileLegacyAnalysisDescriptions(&cases[index]) {
			t.Fatalf("case %d unexpectedly changed a non-default description", index)
		}
	}
	if got := cases[0].Panels[0].Description; got != customDescription {
		t.Fatalf("user description changed to %q", got)
	}
}

func TestLoadAnalysisTemplatesReconcilesPreservedRuntimeDefault(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "analysis-templates")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	runtimeTemplate := AnalysisTemplate{
		Key:   "job-analysis-default",
		Title: "作业分析",
		Panels: []AnalysisPanelConfig{{
			Key:           "running_program_distribution",
			Title:         "运行作业程序分布",
			Description:   legacyRunningProgramDistributionDescription,
			Visualization: "pie",
			Dataset:       "job_running_program_window",
			GroupBy:       "program",
			Metric:        "job_id",
		}},
	}
	content, err := json.Marshal(runtimeTemplate)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "job-analysis-default.json")
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CONFIG_ROOT", root)

	loaded, err := loadAnalysisTemplates()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 1 || loaded[0].Panels[0].Description != runningProgramDistributionDescription {
		t.Fatalf("loaded preserved runtime description was not reconciled: %#v", loaded)
	}
	unchanged, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk AnalysisTemplate
	if err := json.Unmarshal(unchanged, &onDisk); err != nil {
		t.Fatal(err)
	}
	if onDisk.Panels[0].Description != legacyRunningProgramDistributionDescription {
		t.Fatal("read-time reconciliation unexpectedly modified runtime config")
	}
}
