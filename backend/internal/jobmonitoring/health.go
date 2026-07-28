package jobmonitoring

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

const idleWindowHistoryState = "idle"

type IdleWindowStore interface {
	FindIdleWindowRules(clusterID uint) ([]models.AlertRule, error)
	FindIdleWindowEvidence(clusterID uint, jobIDs []string, cutoff time.Time, rule IdleWindowRule) ([]IdleWindowEvidence, error)
}

type IdleWindowHealthService struct {
	store IdleWindowStore
	now   func() time.Time
}

func NewIdleWindowHealthService(store IdleWindowStore) *IdleWindowHealthService {
	return &IdleWindowHealthService{store: store, now: time.Now}
}

// IdleWindowRule describes the evidence window required to classify a running job as idle.
type IdleWindowRule struct {
	WindowSeconds    int
	MinSamples       int
	RatioThreshold   float64
	MinCoverageRatio float64
	MinCoverageSecs  float64
}

// IdleWindowEvidence contains the aggregated history used by an idle-window rule.
type IdleWindowEvidence struct {
	JobID           string
	Samples         int
	IdleSamples     int
	IdleRatio       float64
	CoverageSeconds float64
	FirstObservedAt time.Time
	LastObservedAt  time.Time
	Rule            IdleWindowRule `gorm:"-"`
}

func IdleWindowRunningStates() []string {
	return []string{"RUNNING", "COMPLETING"}
}

func IdleWindowStateIsRunning(state string) bool {
	state = strings.ToUpper(strings.TrimSpace(state))
	for _, runningState := range IdleWindowRunningStates() {
		if state == runningState {
			return true
		}
	}
	return false
}

func IdleWindowJobIDs(items []Item) []string {
	seen := map[string]struct{}{}
	result := make([]string, 0, len(items))
	for _, item := range items {
		jobID := strings.TrimSpace(item.JobID)
		if jobID == "" {
			continue
		}
		if _, ok := seen[jobID]; ok {
			continue
		}
		if !IdleWindowStateIsRunning(item.State) || strings.EqualFold(strings.TrimSpace(item.Health), "overloaded") {
			continue
		}
		seen[jobID] = struct{}{}
		result = append(result, jobID)
	}
	return result
}

func (service *IdleWindowHealthService) Apply(clusterID uint, items []Item) error {
	jobIDs := IdleWindowJobIDs(items)
	if len(jobIDs) == 0 {
		return nil
	}
	rules, err := service.store.FindIdleWindowRules(clusterID)
	if err != nil || len(rules) == 0 {
		return err
	}
	byJobID := map[string]IdleWindowEvidence{}
	now := service.now()
	for _, storedRule := range rules {
		rule := IdleWindowRuleFromAlertRule(storedRule)
		rows, queryErr := service.store.FindIdleWindowEvidence(clusterID, jobIDs, now.Add(-time.Duration(rule.WindowSeconds)*time.Second), rule)
		if queryErr != nil {
			continue
		}
		for _, row := range rows {
			if _, exists := byJobID[row.JobID]; exists {
				continue
			}
			row.Rule = rule
			byJobID[row.JobID] = row
		}
	}
	for index := range items {
		if evidence, ok := byJobID[items[index].JobID]; ok {
			ApplyIdleWindowHealth(&items[index], evidence)
		}
	}
	return nil
}

func IdleWindowRuleFromAlertRule(rule models.AlertRule) IdleWindowRule {
	windowSeconds := healthConfigInt(rule.Selector, "window_seconds", 3600)
	if windowSeconds <= 0 {
		windowSeconds = 3600
	}
	minSamples := healthConfigInt(rule.Selector, "min_samples", 6)
	if minSamples <= 0 {
		minSamples = 1
	}
	ratioThreshold := healthConfigFloat(rule.Selector, "idle_ratio_threshold", rule.Threshold)
	if ratioThreshold <= 0 {
		ratioThreshold = 0.8
	}
	if ratioThreshold > 1 {
		ratioThreshold /= 100
	}
	minCoverageRatio := healthConfigFloat(rule.Selector, "min_coverage_ratio", 0.8)
	if minCoverageRatio > 1 {
		minCoverageRatio /= 100
	}
	if minCoverageRatio < 0 {
		minCoverageRatio = 0
	}
	if minCoverageRatio > 1 {
		minCoverageRatio = 1
	}
	return IdleWindowRule{
		WindowSeconds:    windowSeconds,
		MinSamples:       minSamples,
		RatioThreshold:   ratioThreshold,
		MinCoverageRatio: minCoverageRatio,
		MinCoverageSecs:  float64(windowSeconds) * minCoverageRatio,
	}
}

func healthConfigInt(config models.JSONB, key string, fallback int) int {
	value, ok := config[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil {
			return parsed
		}
	}
	return fallback
}

func healthConfigFloat(config models.JSONB, key string, fallback float64) float64 {
	value, ok := config[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case float64:
		return typed
	case int:
		return float64(typed)
	case int64:
		return float64(typed)
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err == nil {
			return parsed
		}
	}
	return fallback
}

func ApplyIdleWindowHealth(item *Item, evidence IdleWindowEvidence) {
	if item == nil {
		return
	}
	windowSeconds := evidence.Rule.WindowSeconds
	if windowSeconds <= 0 {
		windowSeconds = 3600
	}
	message := fmt.Sprintf("最近 %.0f 分钟运行态低利用采样占比 %.1f%%（%d/%d 个采样点，采样范围 %s 至 %s），满足窗口期疑似闲置规则",
		float64(windowSeconds)/60,
		evidence.IdleRatio*100,
		evidence.IdleSamples,
		evidence.Samples,
		evidence.FirstObservedAt.Format("2006-01-02 15:04:05"),
		evidence.LastObservedAt.Format("2006-01-02 15:04:05"),
	)
	item.Health = "idle"
	item.HealthMessage = message
	if item.Values == nil {
		item.Values = models.JSONB{}
	}
	item.Values["health"] = item.Health
	item.Values["job.health"] = item.Health
	item.Values["health_message"] = message
	item.Values["job.health_message"] = message
	item.Values["idle_window_ratio"] = evidence.IdleRatio
	item.Values["job.idle_window_ratio"] = evidence.IdleRatio
	item.Values["idle_window_samples"] = evidence.Samples
	item.Values["job.idle_window_samples"] = evidence.Samples
	item.Values["idle_window_idle_samples"] = evidence.IdleSamples
	item.Values["job.idle_window_idle_samples"] = evidence.IdleSamples
	item.Values["idle_window_coverage_seconds"] = evidence.CoverageSeconds
	item.Values["job.idle_window_coverage_seconds"] = evidence.CoverageSeconds
	item.Values["idle_window_min_samples"] = evidence.Rule.MinSamples
	item.Values["job.idle_window_min_samples"] = evidence.Rule.MinSamples
	item.Values["idle_window_ratio_threshold"] = evidence.Rule.RatioThreshold
	item.Values["job.idle_window_ratio_threshold"] = evidence.Rule.RatioThreshold
	item.Values["idle_window_seconds"] = windowSeconds
	item.Values["job.idle_window_seconds"] = windowSeconds
	item.Values["idle_window_first_observed_at"] = evidence.FirstObservedAt.Format(time.RFC3339)
	item.Values["idle_window_last_observed_at"] = evidence.LastObservedAt.Format(time.RFC3339)
}
