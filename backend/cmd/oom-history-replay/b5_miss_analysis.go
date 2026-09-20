package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const b5MissGrowthThresholdBytes = float64(5 * (1 << 30))

// b5MissAnalysisReport is an offline diagnostic report.  It is deliberately
// kept separate from Rule/State/Notification runtime data: nothing in this
// report is used to write production state or to call a sender.
type b5MissAnalysisReport struct {
	AnalysisWindow string            `json:"analysis_window"`
	ReadOnly       bool              `json:"read_only"`
	Population     int               `json:"a_population"`
	B5Misses       int               `json:"b5gib_misses"`
	Baseline       string            `json:"baseline"`
	Definitions    map[string]string `json:"definitions"`
	Counts         map[string]int    `json:"counts"`
	Jobs           []b5MissJob       `json:"jobs"`
}

type b5MissJob struct {
	Cluster                         string               `json:"cluster"`
	JobID                           string               `json:"job_id"`
	User                            string               `json:"user"`
	OOMTime                         time.Time            `json:"oom_time"`
	FinalState                      string               `json:"final_state"`
	Nodes                           []string             `json:"nodes"`
	BaselineFirstEventAt            *time.Time           `json:"baseline_first_event_at,omitempty"`
	BaselinePreOOMEventCount        int                  `json:"baseline_pre_oom_event_count"`
	BaselinePostOrAtOOMEventCount   int                  `json:"baseline_post_or_at_oom_event_count"`
	BaselineMaxPredictedGrowthBytes *float64             `json:"baseline_max_predicted_growth_bytes,omitempty"`
	BaselineFirstPreOOMPredicted    *float64             `json:"baseline_first_pre_oom_predicted_growth_bytes,omitempty"`
	BaselineRiskEvents              []b5MissRiskEvent    `json:"baseline_risk_events,omitempty"`
	B5Node95FirstEventAt            *time.Time           `json:"b5_node95_first_event_at,omitempty"`
	DirectB5ThresholdFilter         bool                 `json:"direct_b5_threshold_filter"`
	MissReason                      string               `json:"miss_reason"`
	PrimaryPattern                  string               `json:"primary_pattern"`
	PatternFlags                    map[string]bool      `json:"pattern_flags"`
	DataQuality                     []string             `json:"data_quality,omitempty"`
	AnalysisNotes                   []string             `json:"analysis_notes,omitempty"`
	NodeEvidence                    []b5MissNodeEvidence `json:"node_evidence"`
}

type b5MissRiskEvent struct {
	AlertTime              time.Time `json:"alert_time"`
	Node                   string    `json:"node"`
	Instance               string    `json:"instance"`
	AlertNodeUsageRatio    *float64  `json:"alert_node_usage_ratio,omitempty"`
	AlertJobCgroupBytes    *float64  `json:"alert_job_cgroup_memory_current_bytes,omitempty"`
	Recent20mGrowthBytes   *float64  `json:"recent_20m_growth_bytes,omitempty"`
	Recent20mSlopeBytesSec *float64  `json:"recent_20m_slope_bytes_per_second,omitempty"`
	Recent20mComplete      bool      `json:"recent_20m_complete"`
	PredictedGrowthBytes   float64   `json:"predicted_growth_bytes"`
}

type b5MissNodeEvidence struct {
	Node                         string               `json:"node"`
	Instance                     string               `json:"instance"`
	NodeUsageAtMinus20m          *float64             `json:"node_usage_at_minus20m,omitempty"`
	NodeUsageAtMinus10m          *float64             `json:"node_usage_at_minus10m,omitempty"`
	NodeUsageAtMinus5m           *float64             `json:"node_usage_at_minus5m,omitempty"`
	NodeUsageAtOOM               *float64             `json:"node_usage_at_oom,omitempty"`
	NodeGrowth5m                 b5MissWindow         `json:"node_growth_5m"`
	NodeGrowth10m                b5MissWindow         `json:"node_growth_10m"`
	NodeGrowth20m                b5MissWindow         `json:"node_growth_20m"`
	Pre10mPeakRatio              *float64             `json:"pre10m_peak_ratio,omitempty"`
	Pre10mWindowComplete         bool                 `json:"pre10m_window_complete"`
	VmstatIncreasedNearOOM       bool                 `json:"vmstat_increased_near_oom"`
	JobCgroupAvailable           bool                 `json:"job_cgroup_available"`
	JobCgroupGrowth5m            b5MissWindow         `json:"job_cgroup_growth_5m"`
	JobCgroupGrowth10m           b5MissWindow         `json:"job_cgroup_growth_10m"`
	JobCgroupGrowth20m           b5MissWindow         `json:"job_cgroup_growth_20m"`
	OtherGrowingJobCount5m       int                  `json:"other_growing_job_count_5m"`
	OtherGrowingJobCount10m      int                  `json:"other_growing_job_count_10m"`
	OtherGrowingJobCount20m      int                  `json:"other_growing_job_count_20m"`
	TotalPositiveGrowth5m        *float64             `json:"total_positive_growth_5m,omitempty"`
	TotalPositiveGrowth10m       *float64             `json:"total_positive_growth_10m,omitempty"`
	TotalPositiveGrowth20m       *float64             `json:"total_positive_growth_20m,omitempty"`
	TargetGrowthShare5m          *float64             `json:"target_growth_share_5m,omitempty"`
	TargetGrowthShare10m         *float64             `json:"target_growth_share_10m,omitempty"`
	TargetGrowthShare20m         *float64             `json:"target_growth_share_20m,omitempty"`
	OtherGrowingJobs             []b5MissCoGrowingJob `json:"other_growing_jobs,omitempty"`
	NodeEvidenceLabels           []string             `json:"node_evidence_labels,omitempty"`
	AccountingAnchorAfterRelease bool                 `json:"accounting_anchor_after_release"`
}

type b5MissWindow struct {
	RequestedWindowMinutes int        `json:"requested_window_minutes"`
	FirstSampleAt          *time.Time `json:"first_sample_at,omitempty"`
	LastSampleAt           *time.Time `json:"last_sample_at,omitempty"`
	FirstValue             *float64   `json:"first_value,omitempty"`
	LastValue              *float64   `json:"last_value,omitempty"`
	Growth                 *float64   `json:"growth,omitempty"`
	SlopeBytesPerSecond    *float64   `json:"slope_bytes_per_second,omitempty"`
	SampleCount            int        `json:"sample_count"`
	Complete               bool       `json:"complete"`
}

type b5MissCoGrowingJob struct {
	JobID              string   `json:"job_id"`
	User               string   `json:"user"`
	FinalState         string   `json:"final_state,omitempty"`
	Growth5m           *float64 `json:"growth_5m,omitempty"`
	Growth10m          *float64 `json:"growth_10m,omitempty"`
	Growth20m          *float64 `json:"growth_20m,omitempty"`
	HistoryComplete5m  bool     `json:"history_complete_5m"`
	HistoryComplete10m bool     `json:"history_complete_10m"`
	HistoryComplete20m bool     `json:"history_complete_20m"`
}

type b5CgroupJobGroup struct {
	JobID  string
	User   string
	Values []sample
}

func analyzeB5Misses(groundTruth oomGroundTruthReport, baseline, b5, b5Node95 ruleReport, usage seriesIndex, cgroupHistory seriesIndex, cgroupSeriesHistory cgroupSeriesIndex, records map[string]jobRecord, start, end time.Time) b5MissAnalysisReport {
	result := b5MissAnalysisReport{
		AnalysisWindow: start.UTC().Format(time.RFC3339) + " to " + end.UTC().Format(time.RFC3339),
		ReadOnly:       true,
		Baseline:       "current_20m_20m risk result + B5GiB predicted growth filter",
		Definitions: map[string]string{
			"direct_b5_threshold_filter":      "同一 Job 在 baseline 中存在 OOM anchor 之前的有效风险事件，但该事件的 predicted_growth <5GiB；B5GiB 在相同输入上过滤它。",
			"multi_job_co_growth":             "同一节点、同一 OOM anchor 前窗口内，目标 Job 之外至少还有一个 cgroup Job 具有正向实际增长；这里只描述共同增长，不把节点级事件归因给每个 Job。",
			"distributed_multi_job":           "共同增长存在，且目标 Job 的实际增长占同节点所有可计算正增长的 50% 以下；50% 仅用于报告分组，不是生产规则。",
			"single_job_dominant":             "目标 Job 的实际增长占同节点可计算正增长的 50% 或以上；这是责任排序的描述性指标，不等同于因果证明。",
			"rapid_node_burst":                "OOM anchor 前 5 分钟节点使用率增长达到 10 个百分点或以上，且窗口数据完整；OOM anchor 是 accounting 的 end_observed_at，不是 kernel 精确时间。",
			"accounting_anchor_after_release": "OOM anchor 前 5 分钟节点使用率下降至少 10 个百分点；该窗口可能已经包含实际 OOM/释放之后的样本，不能用来证明 OOM 前目标 Job 在增长。",
			"first_risk_too_late":             "baseline 首个风险事件在 OOM anchor 之后或同一时刻；这表示没有在当前时间语义下形成 OOM 前告警，不代表 kernel 事件精确发生在该时刻。",
			"data_incomplete":                 "目标 Job cgroup 或节点窗口缺少足够样本；不把缺失数据当作没有增长。",
			"cgroup_identity":                 "使用 user + array_display_id；没有 array_display_id 时使用内部 job_id，与现有 array identity 语义一致。",
		},
		Counts: map[string]int{},
	}

	for _, item := range groundTruth.Jobs {
		if item.Classification != "probable_node_memory_exhaustion" {
			continue
		}
		result.Population++
		if item.RuleAlertTimes != nil && item.RuleAlertTimes["b5gib"] != nil {
			continue
		}
		result.B5Misses++
		miss := buildB5MissJob(item, baseline, b5, b5Node95, usage, cgroupHistory, cgroupSeriesHistory, records)
		result.Jobs = append(result.Jobs, miss)
		result.Counts["miss_total"]++
		for flag, enabled := range miss.PatternFlags {
			if enabled {
				result.Counts[flag]++
			}
		}
		result.Counts["primary:"+miss.PrimaryPattern]++
	}
	sort.Slice(result.Jobs, func(i, j int) bool {
		if !result.Jobs[i].OOMTime.Equal(result.Jobs[j].OOMTime) {
			return result.Jobs[i].OOMTime.Before(result.Jobs[j].OOMTime)
		}
		return result.Jobs[i].JobID < result.Jobs[j].JobID
	})
	return result
}

func buildB5MissJob(item oomGroundTruthJob, baseline, b5, b5Node95 ruleReport, usage seriesIndex, cgroupHistory seriesIndex, cgroupSeriesHistory cgroupSeriesIndex, records map[string]jobRecord) b5MissJob {
	result := b5MissJob{
		Cluster: item.Cluster, JobID: item.JobID, User: item.User, OOMTime: item.OOMTime,
		FinalState: item.FinalState, Nodes: append([]string(nil), item.Nodes...),
		PatternFlags: map[string]bool{},
	}

	allBaseline := matchingOOMMissEvents(baseline.Events, item.Cluster, item.JobID)
	preBaseline := make([]eventReport, 0, len(allBaseline))
	postBaseline := make([]eventReport, 0, len(allBaseline))
	for _, event := range allBaseline {
		if event.AlertTime.Before(item.OOMTime) {
			preBaseline = append(preBaseline, event)
		} else {
			postBaseline = append(postBaseline, event)
		}
	}
	if len(allBaseline) > 0 {
		first := allBaseline[0].AlertTime
		result.BaselineFirstEventAt = timePtr(first)
	}
	result.BaselinePreOOMEventCount = len(preBaseline)
	result.BaselinePostOrAtOOMEventCount = len(postBaseline)
	for _, event := range allBaseline {
		result.BaselineRiskEvents = append(result.BaselineRiskEvents, b5MissRiskEvent{
			AlertTime: event.AlertTime, Node: event.Node, Instance: event.Instance,
			AlertNodeUsageRatio:    cloneFloat64(event.AlertNodeMemoryUsageRatio),
			AlertJobCgroupBytes:    cloneFloat64(event.AlertJobCgroupMemoryCurrentBytes),
			Recent20mGrowthBytes:   cloneFloat64(event.Recent20mJobMemoryGrowthBytes),
			Recent20mSlopeBytesSec: cloneFloat64(event.Recent20mJobGrowthSlopeBytesPerSecond),
			Recent20mComplete:      event.Recent20mHistoryComplete,
			PredictedGrowthBytes:   event.PredictedGrowthBytesAtAlert,
		})
		value := event.PredictedGrowthBytesAtAlert
		if result.BaselineMaxPredictedGrowthBytes == nil || value > *result.BaselineMaxPredictedGrowthBytes {
			result.BaselineMaxPredictedGrowthBytes = cloneFloat64(&value)
		}
		if event.AlertTime.Before(item.OOMTime) && result.BaselineFirstPreOOMPredicted == nil {
			result.BaselineFirstPreOOMPredicted = cloneFloat64(&value)
		}
	}

	if alert, ok := earliestMatchingEvent(b5Node95.Events, item.Cluster, item.JobID); ok {
		result.B5Node95FirstEventAt = timePtr(alert.AlertTime)
	}

	preThresholdOnly := len(preBaseline) > 0
	for _, event := range preBaseline {
		if event.PredictedGrowthBytesAtAlert >= b5MissGrowthThresholdBytes {
			preThresholdOnly = false
			break
		}
	}
	if preThresholdOnly {
		b5PreEvents := matchingOOMMissEventsBefore(b5.Events, item.Cluster, item.JobID, item.OOMTime)
		result.DirectB5ThresholdFilter = len(b5PreEvents) == 0
	}

	if result.DirectB5ThresholdFilter {
		result.MissReason = "predicted_growth_below_5GiB"
	} else if len(preBaseline) == 0 && len(allBaseline) > 0 {
		result.MissReason = "baseline_first_risk_at_or_after_oom"
	} else if len(allBaseline) == 0 {
		result.MissReason = "no_baseline_risk_event"
	} else {
		result.MissReason = "baseline_not_captured_before_oom"
	}

	for _, evidence := range item.NodeEvidence {
		node := buildB5MissNodeEvidence(item, evidence, usage, cgroupHistory, cgroupSeriesHistory, records)
		result.NodeEvidence = append(result.NodeEvidence, node)
		if !node.JobCgroupAvailable || !node.JobCgroupGrowth5m.Complete || !node.JobCgroupGrowth10m.Complete || !node.JobCgroupGrowth20m.Complete {
			result.PatternFlags["data_incomplete"] = true
			result.DataQuality = appendUniqueString(result.DataQuality, fmt.Sprintf("%s 的目标 Job cgroup 5/10/20m 窗口至少一项不完整", node.Node))
		}
		for _, label := range node.NodeEvidenceLabels {
			if label == "multi_job_co_growth" {
				result.PatternFlags["multi_job_co_growth"] = true
			}
			if label == "distributed_multi_job" {
				result.PatternFlags["distributed_multi_job"] = true
			}
			if label == "single_job_dominant" {
				result.PatternFlags["single_job_dominant"] = true
			}
			if label == "rapid_node_burst" {
				result.PatternFlags["rapid_node_burst"] = true
			}
		}
	}
	if result.DirectB5ThresholdFilter {
		result.PatternFlags["direct_b5_threshold_filter"] = true
	}
	if len(preBaseline) == 0 {
		result.PatternFlags["no_pre_oom_baseline_event"] = true
		if len(allBaseline) > 0 {
			result.PatternFlags["first_risk_too_late"] = true
		}
	}

	switch {
	case result.DirectB5ThresholdFilter:
		result.PrimaryPattern = "predicted_growth_threshold"
	case result.PatternFlags["distributed_multi_job"]:
		result.PrimaryPattern = "multi_job_aggregate"
	case result.PatternFlags["rapid_node_burst"]:
		result.PrimaryPattern = "rapid_node_burst"
	case result.PatternFlags["data_incomplete"]:
		result.PrimaryPattern = "data_incomplete"
	case result.PatternFlags["first_risk_too_late"]:
		result.PrimaryPattern = "late_first_risk"
	default:
		result.PrimaryPattern = "baseline_rule_missed"
	}
	if result.PatternFlags["no_pre_oom_baseline_event"] {
		result.AnalysisNotes = append(result.AnalysisNotes, "当前 baseline 没有 OOM anchor 之前的风险事件；因此不能把 B5GiB 过滤解释为漏报原因。")
	}
	if result.PatternFlags["data_incomplete"] {
		result.AnalysisNotes = append(result.AnalysisNotes, "部分 cgroup 窗口不完整；增长量仅表示已观测样本，不足以证明完整窗口内没有增长。")
	}
	for _, node := range result.NodeEvidence {
		if node.AccountingAnchorAfterRelease {
			result.PatternFlags["accounting_anchor_after_release"] = true
			break
		}
	}
	if result.PatternFlags["accounting_anchor_after_release"] {
		result.AnalysisNotes = append(result.AnalysisNotes, "至少一个节点在 accounting anchor 前 5 分钟已经明显释放；该 Job 的 anchor 末端 cgroup 负增长不能直接解释为 OOM 前行为。")
	}
	if len(result.NodeEvidence) > 1 {
		result.AnalysisNotes = append(result.AnalysisNotes, "该 Job 是多节点 Job；证据按具体 node/instance 分开，未跨节点求和。")
	}
	return result
}

func matchingOOMMissEvents(events []eventReport, cluster, jobID string) []eventReport {
	result := make([]eventReport, 0)
	for _, event := range events {
		if event.Cluster == cluster && event.JobID == jobID {
			result = append(result, event)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].AlertTime.Before(result[j].AlertTime) })
	return result
}

func matchingOOMMissEventsBefore(events []eventReport, cluster, jobID string, at time.Time) []eventReport {
	result := matchingOOMMissEvents(events, cluster, jobID)
	filtered := result[:0]
	for _, event := range result {
		if event.AlertTime.Before(at) {
			filtered = append(filtered, event)
		}
	}
	return filtered
}

func earliestMatchingEvent(events []eventReport, cluster, jobID string) (eventReport, bool) {
	items := matchingOOMMissEvents(events, cluster, jobID)
	if len(items) == 0 {
		return eventReport{}, false
	}
	return items[0], true
}

func buildB5MissNodeEvidence(item oomGroundTruthJob, groundTruth oomGroundTruthNodeEvidence, usage seriesIndex, cgroupHistory seriesIndex, cgroupSeriesHistory cgroupSeriesIndex, records map[string]jobRecord) b5MissNodeEvidence {
	result := b5MissNodeEvidence{
		Node: groundTruth.Node, Instance: groundTruth.Instance,
		Pre10mPeakRatio: cloneFloat64(groundTruth.Pre10mPeakRatio), Pre10mWindowComplete: groundTruth.Pre10mWindowComplete,
		VmstatIncreasedNearOOM: groundTruth.VmstatIncreasedNearOOM,
	}
	if groundTruth.Instance == "" {
		result.NodeEvidenceLabels = append(result.NodeEvidenceLabels, "node_mapping_missing_or_ambiguous")
		return result
	}

	usageValues := usage[seriesKey(item.Cluster, groundTruth.Instance)]
	if value, ok := valueNear(usageValues, item.OOMTime.Add(-20*time.Minute), 90*time.Second); ok && finiteRatio(value) {
		result.NodeUsageAtMinus20m = cloneFloat64(&value)
	}
	if value, ok := valueNear(usageValues, item.OOMTime.Add(-10*time.Minute), 90*time.Second); ok && finiteRatio(value) {
		result.NodeUsageAtMinus10m = cloneFloat64(&value)
	}
	if value, ok := valueNear(usageValues, item.OOMTime.Add(-5*time.Minute), 90*time.Second); ok && finiteRatio(value) {
		result.NodeUsageAtMinus5m = cloneFloat64(&value)
	}
	if value, ok := valueNear(usageValues, item.OOMTime, 90*time.Second); ok && finiteRatio(value) {
		result.NodeUsageAtOOM = cloneFloat64(&value)
	}
	result.NodeGrowth5m = offlineB5Window(usageValues, item.OOMTime, 5*time.Minute, 90*time.Second, 3*time.Minute, false)
	result.NodeGrowth10m = offlineB5Window(usageValues, item.OOMTime, 10*time.Minute, 90*time.Second, 3*time.Minute, false)
	result.NodeGrowth20m = offlineB5Window(usageValues, item.OOMTime, 20*time.Minute, 90*time.Second, 3*time.Minute, false)
	if !result.NodeGrowth5m.Complete || !result.NodeGrowth10m.Complete || !result.NodeGrowth20m.Complete {
		result.NodeEvidenceLabels = append(result.NodeEvidenceLabels, "node_window_incomplete")
	}
	if result.NodeGrowth5m.Growth != nil && *result.NodeGrowth5m.Growth >= 0.10 {
		result.NodeEvidenceLabels = append(result.NodeEvidenceLabels, "rapid_node_burst")
	}
	if result.NodeGrowth5m.Growth != nil && *result.NodeGrowth5m.Growth <= -0.10 {
		result.AccountingAnchorAfterRelease = true
		result.NodeEvidenceLabels = append(result.NodeEvidenceLabels, "accounting_anchor_after_release")
	}

	targetValues, available := groundTruthCgroupValues(cgroupHistory, cgroupSeriesHistory, item.Cluster, groundTruth.Instance, item.User, item.JobID)
	result.JobCgroupAvailable = available
	if !available {
		result.NodeEvidenceLabels = append(result.NodeEvidenceLabels, "target_cgroup_missing")
	}
	result.JobCgroupGrowth5m = offlineB5Window(targetValues, item.OOMTime, 5*time.Minute, 90*time.Second, 6*time.Minute, true)
	result.JobCgroupGrowth10m = offlineB5Window(targetValues, item.OOMTime, 10*time.Minute, 90*time.Second, 6*time.Minute, true)
	result.JobCgroupGrowth20m = offlineB5Window(targetValues, item.OOMTime, 20*time.Minute, 90*time.Second, 6*time.Minute, true)

	groups := b5CgroupGroupsAtNode(cgroupSeriesHistory, item.Cluster, groundTruth.Instance)
	targetKey := replayMetricKey(item.User, item.JobID)
	for duration, output := range map[time.Duration]*b5MissWindow{
		5 * time.Minute:  &result.JobCgroupGrowth5m,
		10 * time.Minute: &result.JobCgroupGrowth10m,
		20 * time.Minute: &result.JobCgroupGrowth20m,
	} {
		positiveTotal := 0.0
		positiveCount := 0
		var targetGrowth *float64
		for key, group := range groups {
			window := offlineB5Window(group.Values, item.OOMTime, duration, 90*time.Second, 6*time.Minute, true)
			if key == targetKey {
				targetGrowth = cloneFloat64(window.Growth)
				continue
			}
			if window.Growth != nil && *window.Growth > 0 {
				positiveTotal += *window.Growth
				if window.Complete {
					positiveCount++
				}
				if duration == 5*time.Minute {
					if co := buildB5MissCoGrowingJob(item.Cluster, group, item.OOMTime, records); co != nil {
						result.OtherGrowingJobs = append(result.OtherGrowingJobs, *co)
					}
				}
			}
		}
		if targetGrowth != nil && *targetGrowth > 0 {
			positiveTotal += *targetGrowth
		}
		if positiveTotal > 0 {
			result.TotalPositiveGrowthFor(duration, positiveTotal)
			if targetGrowth != nil && *targetGrowth > 0 {
				share := *targetGrowth / positiveTotal
				result.TargetGrowthShareFor(duration, share)
			}
		}
		result.OtherGrowingCountFor(duration, positiveCount)
		_ = output
	}
	preferredOtherCount, preferredShare, preferredTargetGrowth := b5PreferredGrowthWindow(result)
	if preferredTargetGrowth != nil && *preferredTargetGrowth > 0 && preferredOtherCount > 0 {
		result.NodeEvidenceLabels = append(result.NodeEvidenceLabels, "multi_job_co_growth")
		if preferredShare != nil && *preferredShare < 0.50 {
			result.NodeEvidenceLabels = append(result.NodeEvidenceLabels, "distributed_multi_job")
		} else if preferredShare != nil {
			result.NodeEvidenceLabels = append(result.NodeEvidenceLabels, "single_job_dominant")
		}
	}
	sort.Slice(result.OtherGrowingJobs, func(i, j int) bool {
		left, right := 0.0, 0.0
		if result.OtherGrowingJobs[i].Growth20m != nil {
			left = *result.OtherGrowingJobs[i].Growth20m
		}
		if result.OtherGrowingJobs[j].Growth20m != nil {
			right = *result.OtherGrowingJobs[j].Growth20m
		}
		return left > right
	})
	return result
}

func b5PreferredGrowthWindow(item b5MissNodeEvidence) (otherCount int, share, targetGrowth *float64) {
	// Prefer the closest complete window.  Longer windows remain in the
	// report, but can include a terminal/accounting transition.
	if item.JobCgroupGrowth5m.Growth != nil && item.JobCgroupGrowth5m.Complete {
		return item.OtherGrowingJobCount5m, item.TargetGrowthShare5m, item.JobCgroupGrowth5m.Growth
	}
	if item.JobCgroupGrowth10m.Growth != nil && item.JobCgroupGrowth10m.Complete {
		return item.OtherGrowingJobCount10m, item.TargetGrowthShare10m, item.JobCgroupGrowth10m.Growth
	}
	return item.OtherGrowingJobCount20m, item.TargetGrowthShare20m, item.JobCgroupGrowth20m.Growth
}

func (item *b5MissNodeEvidence) OtherGrowingCountFor(duration time.Duration, count int) {
	switch duration {
	case 5 * time.Minute:
		item.OtherGrowingJobCount5m = count
	case 10 * time.Minute:
		item.OtherGrowingJobCount10m = count
	case 20 * time.Minute:
		item.OtherGrowingJobCount20m = count
	}
}

func (item *b5MissNodeEvidence) TotalPositiveGrowthFor(duration time.Duration, value float64) {
	p := cloneFloat64(&value)
	switch duration {
	case 5 * time.Minute:
		item.TotalPositiveGrowth5m = p
	case 10 * time.Minute:
		item.TotalPositiveGrowth10m = p
	case 20 * time.Minute:
		item.TotalPositiveGrowth20m = p
	}
}

func (item *b5MissNodeEvidence) TargetGrowthShareFor(duration time.Duration, value float64) {
	p := cloneFloat64(&value)
	switch duration {
	case 5 * time.Minute:
		item.TargetGrowthShare5m = p
	case 10 * time.Minute:
		item.TargetGrowthShare10m = p
	case 20 * time.Minute:
		item.TargetGrowthShare20m = p
	}
}

func buildB5MissCoGrowingJob(cluster string, group b5CgroupJobGroup, at time.Time, records map[string]jobRecord) *b5MissCoGrowingJob {
	current := offlineB5Window(group.Values, at, 5*time.Minute, 90*time.Second, 6*time.Minute, true)
	if group.JobID == "" || group.User == "" || current.Growth == nil || *current.Growth <= 0 {
		return nil
	}
	item := b5MissCoGrowingJob{JobID: group.JobID, User: group.User}
	if record, ok := b5FindJobRecord(records, cluster, group.JobID); ok {
		item.FinalState = strings.ToUpper(strings.TrimSpace(record.FinalState))
	}
	// The caller supplies the same group three times.  Keep all three windows
	// on the object by recomputing them from the original values here.
	item.Growth5m = cloneFloat64(offlineB5Window(group.Values, at, 5*time.Minute, 90*time.Second, 6*time.Minute, true).Growth)
	item.Growth10m = cloneFloat64(offlineB5Window(group.Values, at, 10*time.Minute, 90*time.Second, 6*time.Minute, true).Growth)
	item.Growth20m = cloneFloat64(offlineB5Window(group.Values, at, 20*time.Minute, 90*time.Second, 6*time.Minute, true).Growth)
	item.HistoryComplete5m = offlineB5Window(group.Values, at, 5*time.Minute, 90*time.Second, 6*time.Minute, true).Complete
	item.HistoryComplete10m = offlineB5Window(group.Values, at, 10*time.Minute, 90*time.Second, 6*time.Minute, true).Complete
	item.HistoryComplete20m = offlineB5Window(group.Values, at, 20*time.Minute, 90*time.Second, 6*time.Minute, true).Complete
	return &item
}

func b5CgroupGroupsAtNode(index cgroupSeriesIndex, cluster, instance string) map[string]b5CgroupJobGroup {
	groups := make(map[string]b5CgroupJobGroup)
	for key, seriesList := range index {
		parts := strings.Split(key, "\x00")
		if len(parts) != 3 || parts[0] != cluster || parts[1] != instance {
			continue
		}
		for _, series := range seriesList {
			displayed := strings.TrimSpace(series.ArrayDisplayID)
			if displayed == "" {
				displayed = strings.TrimSpace(series.InternalJobID)
			}
			user := strings.TrimSpace(series.User)
			if displayed == "" || user == "" {
				continue
			}
			key := replayMetricKey(user, displayed)
			item := groups[key]
			item.JobID, item.User = displayed, user
			item.Values = append(item.Values, series.Values...)
			groups[key] = item
		}
	}
	for key, group := range groups {
		groups[key] = b5CgroupJobGroup{JobID: group.JobID, User: group.User, Values: aggregateMaxSamples(group.Values)}
	}
	return groups
}

func b5FindJobRecord(records map[string]jobRecord, cluster, jobID string) (jobRecord, bool) {
	if record, ok := records[jobIdentity(cluster, jobID)]; ok {
		return record, true
	}
	for key, record := range records {
		parts := strings.Split(key, "\x00")
		if len(parts) == 2 && parts[0] == cluster && parts[1] == jobID {
			return record, true
		}
	}
	return jobRecord{}, false
}

func aggregateMaxSamples(values []sample) []sample {
	byTime := make(map[int64]sample)
	for _, value := range values {
		if !finiteNonNegative(value.Value) {
			continue
		}
		key := value.At.UnixNano()
		if previous, ok := byTime[key]; !ok || value.Value > previous.Value {
			byTime[key] = value
		}
	}
	result := make([]sample, 0, len(byTime))
	for _, value := range byTime {
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].At.Before(result[j].At) })
	return result
}

func offlineB5Window(values []sample, end time.Time, duration, endpointTolerance, maxGap time.Duration, nonNegative bool) b5MissWindow {
	result := b5MissWindow{RequestedWindowMinutes: int(duration / time.Minute)}
	if len(values) == 0 {
		return result
	}
	start := end.Add(-duration)
	selected := make([]sample, 0)
	for _, value := range values {
		if value.At.Before(start) || value.At.After(end) {
			continue
		}
		if nonNegative && !finiteNonNegative(value.Value) {
			continue
		}
		if !nonNegative && (math.IsNaN(value.Value) || math.IsInf(value.Value, 0)) {
			continue
		}
		selected = append(selected, value)
	}
	if len(selected) == 0 {
		return result
	}
	sort.Slice(selected, func(i, j int) bool { return selected[i].At.Before(selected[j].At) })
	first, last := selected[0], selected[len(selected)-1]
	result.FirstSampleAt, result.LastSampleAt = timePtr(first.At), timePtr(last.At)
	result.FirstValue, result.LastValue = cloneFloat64(&first.Value), cloneFloat64(&last.Value)
	result.SampleCount = len(selected)
	delta := last.Value - first.Value
	result.Growth = cloneFloat64(&delta)
	if slope, ok := linearSlope(selected); ok && !math.IsNaN(slope) && !math.IsInf(slope, 0) {
		result.SlopeBytesPerSecond = cloneFloat64(&slope)
	}
	result.Complete = completeSampleWindow(selected, start, end, endpointTolerance, maxGap)
	return result
}
