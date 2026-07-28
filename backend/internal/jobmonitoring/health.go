package jobmonitoring

import (
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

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
