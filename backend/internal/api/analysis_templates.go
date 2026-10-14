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

const (
	legacyRunningProgramDistributionDescription = "统计所选时间范围内处于运行态的作业，优先使用节点侧 node_ext_slurm_program_job_info 识别出的程序；每个作业只计一次。"
	runningProgramDistributionDescription       = "展示所选周期内运行作业的程序分布。"
	alertUserCoverageDiagnosticsRevision        = "accounting-recovery-outcome-v1"
)

func loadAnalysisTemplates() ([]AnalysisTemplate, error) {
	dir, err := config.ResolveConfigDir("analysis-templates")
	if err != nil {
		return nil, fmt.Errorf("resolve analysis templates: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read analysis templates: %w", err)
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
		reconcileLegacyAnalysisDescriptions(&template)
		normalizeAnalysisTemplate(&template)
		if template.Key == "" || len(template.Panels) == 0 {
			continue
		}
		templates = append(templates, template)
	}
	if len(templates) == 0 {
		return nil, fmt.Errorf("no valid analysis templates found in %s", dir)
	}
	sort.Slice(templates, func(i, j int) bool {
		return templates[i].Key < templates[j].Key
	})
	return templates, nil
}

// reconcileLegacyAnalysisDescriptions hides one known platform-default
// implementation detail from existing runtime templates without overwriting
// user-authored descriptions or any other panel fields.
func reconcileLegacyAnalysisDescriptions(template *AnalysisTemplate) bool {
	if template == nil || strings.TrimSpace(template.Key) != "job-analysis-default" {
		return false
	}
	for index := range template.Panels {
		panel := &template.Panels[index]
		if strings.TrimSpace(panel.Key) != "running_program_distribution" || strings.TrimSpace(panel.Description) != legacyRunningProgramDistributionDescription {
			continue
		}
		panel.Description = runningProgramDistributionDescription
		return true
	}
	return false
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
	signatureInput := bytes
	for _, panel := range template.Panels {
		if panel.Dataset == "alert_user_coverage_reasons" {
			// The diagnostic SQL/reason semantics can change independently of the
			// preserved runtime template. Version this cache namespace so old
			// aggregate reasons do not survive a code-only semantic update.
			signatureInput = append(append([]byte(nil), bytes...), 0)
			signatureInput = append(signatureInput, alertUserCoverageDiagnosticsRevision...)
			break
		}
	}
	sum := sha1.Sum(signatureInput)
	return fmt.Sprintf("%x", sum)
}
