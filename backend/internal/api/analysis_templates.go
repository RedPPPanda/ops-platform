package api

import (
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ops-platform/backend/internal/config"
)

func loadAnalysisTemplates() ([]AnalysisTemplate, error) {
	dir, err := config.ResolveConfigDir("analysis-templates")
	if err != nil {
		return defaultAnalysisTemplates(), nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return defaultAnalysisTemplates(), nil
	}
	templates := []AnalysisTemplate{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var template AnalysisTemplate
		content, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		if err := json.Unmarshal(content, &template); err != nil {
			continue
		}
		normalizeAnalysisTemplate(&template)
		if template.Key == "" || len(template.Panels) == 0 {
			continue
		}
		templates = append(templates, template)
	}
	if len(templates) == 0 {
		templates = defaultAnalysisTemplates()
	}
	sort.Slice(templates, func(i, j int) bool {
		return templates[i].Key < templates[j].Key
	})
	return templates, nil
}

func findAnalysisTemplate(key string) (AnalysisTemplate, bool, error) {
	templates, err := loadAnalysisTemplates()
	if err != nil {
		return AnalysisTemplate{}, false, err
	}
	key = strings.TrimSpace(key)
	if key == "" && len(templates) > 0 {
		return templates[0], true, nil
	}
	for _, template := range templates {
		if template.Key == key {
			return template, true, nil
		}
	}
	return AnalysisTemplate{}, false, nil
}

func normalizeAnalysisTemplate(template *AnalysisTemplate) {
	template.Key = strings.TrimSpace(template.Key)
	template.Title = defaultString(strings.TrimSpace(template.Title), template.Key)
	template.Description = strings.TrimSpace(template.Description)
	template.DefaultRange = defaultString(strings.TrimSpace(template.DefaultRange), "7d")
	normalizeAnalysisCacheConfig(&template.Cache)
	panels := make([]AnalysisPanelConfig, 0, len(template.Panels))
	for _, panel := range template.Panels {
		panel.Key = strings.TrimSpace(panel.Key)
		panel.Title = defaultString(strings.TrimSpace(panel.Title), panel.Key)
		panel.Description = strings.TrimSpace(panel.Description)
		panel.Visualization = defaultString(strings.TrimSpace(panel.Visualization), "bar")
		panel.Dataset = strings.TrimSpace(panel.Dataset)
		panel.GroupBy = strings.TrimSpace(panel.GroupBy)
		panel.Metric = strings.TrimSpace(panel.Metric)
		panel.MetricVariable = strings.TrimSpace(panel.MetricVariable)
		panel.Op = defaultString(strings.TrimSpace(panel.Op), "count")
		panel.Unit = strings.TrimSpace(panel.Unit)
		panel.Condition = strings.TrimSpace(panel.Condition)
		if panel.Limit <= 0 {
			panel.Limit = 20
		}
		if panel.MinSamples <= 0 {
			panel.MinSamples = 5
		}
		if panel.MinSustainedSeconds <= 0 {
			panel.MinSustainedSeconds = 1800
		}
		if panel.Dataset == "job_sample_window" {
			if panel.RangeStepSeconds == nil {
				panel.RangeStepSeconds = map[string]int{}
			}
			defaults := map[string]int{"1h": 60, "6h": 120, "24h": 300, "7d": 900, "30d": 3600, "90d": 10800, "180d": 21600, "365d": 43200}
			for key, value := range defaults {
				if panel.RangeStepSeconds[key] <= 0 {
					panel.RangeStepSeconds[key] = value
				}
			}
		}
		if panel.Key != "" && panel.Dataset == "job_sample_window" && panel.MetricVariable != "" {
			panels = append(panels, panel)
			continue
		}
		if panel.Key != "" && panel.Dataset == "job_running_program_window" {
			panels = append(panels, panel)
			continue
		}
		if panel.Key != "" && strings.HasPrefix(panel.Dataset, "alert_") {
			panels = append(panels, panel)
			continue
		}
		if panel.Key != "" && panel.Dataset != "" && panel.GroupBy != "" && panel.Metric != "" {
			panels = append(panels, panel)
		}
	}
	template.Panels = panels
}

func normalizeAnalysisCacheConfig(config *AnalysisCacheConfig) {
	if config.RangeTTLSeconds == nil {
		config.RangeTTLSeconds = map[string]int{}
	}
	if config.RangeRefreshAheadSeconds == nil {
		config.RangeRefreshAheadSeconds = map[string]int{}
	}
	config.Enabled = true
	if config.TTLSeconds <= 0 {
		config.TTLSeconds = 3600
	}
	defaults := map[string]int{"1h": 300, "6h": 600, "24h": 1800, "7d": 3600, "30d": 86400, "90d": 86400, "180d": 86400, "365d": 86400, "all": 86400}
	for key, value := range defaults {
		if config.RangeTTLSeconds[key] <= 0 {
			config.RangeTTLSeconds[key] = value
		}
	}
	for key, ttl := range config.RangeTTLSeconds {
		if config.RangeRefreshAheadSeconds[key] <= 0 {
			config.RangeRefreshAheadSeconds[key] = max(ttl/5, 60)
		}
	}
	if config.RefreshAheadSeconds <= 0 {
		config.RefreshAheadSeconds = max(config.TTLSeconds/5, 60)
	}
}

func analysisTemplateSignature(template AnalysisTemplate) string {
	bytes, _ := json.Marshal(template)
	sum := sha1.Sum(bytes)
	return fmt.Sprintf("%x", sum)
}

func defaultAnalysisTemplates() []AnalysisTemplate {
	template := AnalysisTemplate{
		Key:          "job-analysis-default",
		Title:        "作业分析",
		Description:  "基于当前作业、历史作业和事件归档进行资源与状态分析。",
		DefaultRange: "7d",
		Cache: AnalysisCacheConfig{
			Enabled:         true,
			RangeTTLSeconds: map[string]int{"1h": 300, "6h": 600, "24h": 1800, "7d": 3600, "30d": 86400},
		},
		Panels: []AnalysisPanelConfig{
			{Key: "current_state_distribution", Title: "当前作业状态分布", Visualization: "pie", Dataset: "job_current", GroupBy: "state", Metric: "job_id", Op: "count", Limit: 20},
			{Key: "current_user_jobs", Title: "当前用户作业数排行", Visualization: "bar", Dataset: "job_current", GroupBy: "user", Metric: "job_id", Op: "count", Limit: 10},
			{Key: "current_user_cpu", Title: "当前用户 CPU 使用排行", Visualization: "bar", Dataset: "job_current", GroupBy: "user", Metric: "cpu", Op: "sum", Unit: "core", Limit: 10},
			{Key: "current_partition_jobs", Title: "当前分区作业数排行", Visualization: "bar", Dataset: "job_current", GroupBy: "partition", Metric: "job_id", Op: "count", Limit: 10},
			{Key: "running_program_distribution", Title: "运行作业程序分布", Description: "统计所选时间范围内处于运行态的作业，优先使用节点侧 node_ext_slurm_program_job_info 识别出的程序；每个作业只计一次。", Visualization: "pie", Dataset: "job_running_program_window", GroupBy: "program", Metric: "job_id", Op: "count", Unit: "count", Limit: 15},
			{Key: "pending_reason_distribution", Title: "排队原因分布", Visualization: "pie", Dataset: "job_current", GroupBy: "reason", Metric: "job_id", Op: "count", Limit: 10, Filters: map[string]string{"state": "PENDING"}},
			{Key: "pending_reason_queue_seconds", Title: "排队原因平均等待时长", Visualization: "bar", Dataset: "job_current", GroupBy: "reason", Metric: "queue_seconds", Op: "avg", Unit: "s", Limit: 10, Filters: map[string]string{"state": "PENDING"}},
			{Key: "long_idle_cpu_jobs", Title: "长时间低 CPU 作业", Visualization: "table", Dataset: "job_sample_window", MetricVariable: "job.cpu_usage_percent", Unit: "%", Limit: 20, Condition: "lte", Threshold: 10, MinSamples: 5, MinElapsedSeconds: 1800, MinSustainedSeconds: 1800, RangeStepSeconds: map[string]int{"1h": 60, "6h": 120, "24h": 300, "7d": 900, "30d": 3600}},
			{Key: "long_overloaded_cpu_jobs", Title: "长时间 CPU 超额作业", Visualization: "table", Dataset: "job_sample_window", MetricVariable: "job.cpu_usage_percent", Unit: "%", Limit: 20, Condition: "gte", Threshold: 120, MinSamples: 5, MinElapsedSeconds: 1800, MinSustainedSeconds: 1800, RangeStepSeconds: map[string]int{"1h": 60, "6h": 120, "24h": 300, "7d": 900, "30d": 3600}},
		},
	}
	normalizeAnalysisTemplate(&template)
	return []AnalysisTemplate{template}
}
