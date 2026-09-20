package main

import (
	"math"
	"sort"
	"strings"
	"time"
)

// criticalOnlyMissAnalysisReport is an offline diagnostic for the fixed
// Critical-only candidate.  It deliberately consumes the same replay points,
// D2 lifecycle and notification simulation as the existing report; it does
// not read or write runtime state and never calls a sender.
type criticalOnlyMissAnalysisReport struct {
	AnalysisWindow               string                             `json:"analysis_window"`
	ReadOnly                     bool                               `json:"read_only"`
	RuleVariant                  string                             `json:"rule_variant"`
	CriticalCondition            string                             `json:"critical_condition"`
	Lifecycle                    string                             `json:"lifecycle"`
	AccountingAnchor             string                             `json:"accounting_anchor"`
	MissCount                    int                                `json:"miss_count"`
	CapturedAJobs                int                                `json:"captured_a_jobs"`
	CriticalRiskPointCount       int                                `json:"critical_risk_point_count"`
	CriticalIncidentCount        int                                `json:"critical_incident_count"`
	CriticalIncidentsWithMessage int                                `json:"critical_incidents_with_message"`
	CategoryCounts               map[string]int                     `json:"category_counts"`
	Definitions                  map[string]string                  `json:"definitions"`
	NotificationEfficiency       criticalOnlyNotificationEfficiency `json:"notification_efficiency"`
	SupplementaryPaths           []criticalOnlySupplementaryPath    `json:"supplementary_paths"`
	Misses                       []criticalOnlyMiss                 `json:"misses"`
}

type criticalOnlyNotificationEfficiency struct {
	CriticalMessages                    int     `json:"critical_messages"`
	IndependentNodeIncidents            int     `json:"independent_node_incidents"`
	IndependentNodeIncidentsWithMessage int     `json:"independent_node_incidents_with_message"`
	AffectedUsers                       int     `json:"affected_users"`
	NotifiedUsers                       int     `json:"notified_users"`
	CapturedAJobs                       int     `json:"captured_a_jobs"`
	MessagesPerCapturedAJob             float64 `json:"messages_per_captured_a_job"`
	AverageMessagesPerNotifiedUser      float64 `json:"average_messages_per_notified_user"`
	MaxMessagesPerUser                  int     `json:"max_messages_per_user"`
	FocusUser                           string  `json:"focus_user"`
	FocusUserMessages                   int     `json:"focus_user_messages"`
}

type criticalOnlySupplementaryPath struct {
	Name                         string `json:"name"`
	Description                  string `json:"description"`
	CriticalRiskPointCount       int    `json:"critical_risk_point_count"`
	CriticalIncidentCount        int    `json:"critical_incident_count"`
	CriticalMessages             int    `json:"critical_messages"`
	AdditionalMessagesVsBaseline int    `json:"additional_messages_vs_baseline"`
	UniqueNotifiedUsers          int    `json:"unique_notified_users"`
	CapturedAJobs                int    `json:"captured_a_jobs"`
	RecoveredMissedAJobs         int    `json:"recovered_missed_a_jobs"`
	MissedAJobs                  int    `json:"missed_a_jobs"`
}

type criticalOnlyMiss struct {
	Cluster          string    `json:"cluster"`
	JobID            string    `json:"job_id"`
	User             string    `json:"user"`
	Nodes            []string  `json:"nodes"`
	FinalState       string    `json:"final_state"`
	OOMTime          time.Time `json:"oom_time"`
	OOMTimeSource    string    `json:"oom_time_source"`
	OOMTimeExact     bool      `json:"oom_time_exact"`
	AccountingAnchor string    `json:"accounting_anchor"`

	SelectedNode          string `json:"selected_node,omitempty"`
	SelectedInstance      string `json:"selected_instance,omitempty"`
	SelectedMappingStatus string `json:"selected_mapping_status,omitempty"`
	NodeSelectionReason   string `json:"node_selection_reason"`
	MultiNode             bool   `json:"multi_node"`
	AttributionUncertain  bool   `json:"attribution_uncertain"`

	EvidenceNodes []criticalOnlyEvidenceNode `json:"evidence_nodes,omitempty"`

	NodeUsageAtMinus30m   *float64   `json:"node_usage_at_minus_30m,omitempty"`
	NodeUsageAtMinus15m   *float64   `json:"node_usage_at_minus_15m,omitempty"`
	NodeUsageAtMinus10m   *float64   `json:"node_usage_at_minus_10m,omitempty"`
	NodeUsageAtMinus5m    *float64   `json:"node_usage_at_minus_5m,omitempty"`
	NodeUsageAtAnchor     *float64   `json:"node_usage_at_anchor,omitempty"`
	NodePreOOMPeak        *float64   `json:"node_pre_oom_peak,omitempty"`
	NodePreOOMPeakAt      *time.Time `json:"node_pre_oom_peak_at,omitempty"`
	NodeReleaseAt         *time.Time `json:"node_release_at,omitempty"`
	NodeReleaseLagSeconds *float64   `json:"node_release_lag_seconds,omitempty"`
	NodeReleaseDropRatio  *float64   `json:"node_release_drop_ratio,omitempty"`

	FirstAt80       *time.Time `json:"first_at_80,omitempty"`
	FirstAt85       *time.Time `json:"first_at_85,omitempty"`
	FirstAt90       *time.Time `json:"first_at_90,omitempty"`
	FirstAt95       *time.Time `json:"first_at_95,omitempty"`
	LeadTo80Seconds *float64   `json:"lead_to_80_seconds,omitempty"`
	LeadTo85Seconds *float64   `json:"lead_to_85_seconds,omitempty"`
	LeadTo90Seconds *float64   `json:"lead_to_90_seconds,omitempty"`
	LeadTo95Seconds *float64   `json:"lead_to_95_seconds,omitempty"`

	NodeGrowth5mRatio        *float64 `json:"node_growth_5m_ratio,omitempty"`
	NodeGrowth5mSlope        *float64 `json:"node_growth_5m_slope,omitempty"`
	NodeGrowth10mRatio       *float64 `json:"node_growth_10m_ratio,omitempty"`
	NodeGrowth10mSlope       *float64 `json:"node_growth_10m_slope,omitempty"`
	MemAvailableAtAnchor     *float64 `json:"mem_available_at_anchor,omitempty"`
	MemAvailableDelta5m      *float64 `json:"mem_available_delta_5m,omitempty"`
	MemAvailableDelta10m     *float64 `json:"mem_available_delta_10m,omitempty"`
	MemAvailableDropRatio5m  *float64 `json:"mem_available_drop_ratio_5m,omitempty"`
	MemAvailableDropRatio10m *float64 `json:"mem_available_drop_ratio_10m,omitempty"`

	SameNodeCgroupJobCount               int      `json:"same_node_cgroup_job_count"`
	SameNodeCgroupCompleteJobCount       int      `json:"same_node_cgroup_complete_job_count"`
	SameNodeCgroupUnknownJobCount        int      `json:"same_node_cgroup_unknown_job_count"`
	SameNodeCgroupCurrentBytes           *float64 `json:"same_node_cgroup_current_bytes,omitempty"`
	SameNodeCgroupGrowth5mBytes          *float64 `json:"same_node_cgroup_growth_5m_bytes,omitempty"`
	SameNodeCgroupGrowth10mBytes         *float64 `json:"same_node_cgroup_growth_10m_bytes,omitempty"`
	SameNodeCgroupGrowth5mSlopeBytesSec  *float64 `json:"same_node_cgroup_growth_5m_slope_bytes_per_second,omitempty"`
	SameNodeCgroupGrowth10mSlopeBytesSec *float64 `json:"same_node_cgroup_growth_10m_slope_bytes_per_second,omitempty"`

	VmstatAtMinus10m    *float64   `json:"vmstat_at_minus_10m,omitempty"`
	VmstatAtPlus10m     *float64   `json:"vmstat_at_plus_10m,omitempty"`
	VmstatDelta         *float64   `json:"vmstat_delta,omitempty"`
	VmstatIncreaseAt    *time.Time `json:"vmstat_increase_at,omitempty"`
	VmstatIncreaseKnown bool       `json:"vmstat_increase_known"`

	NodeIncidentID         string     `json:"node_incident_id,omitempty"`
	NodeIncidentStart      *time.Time `json:"node_incident_start,omitempty"`
	NodeIncidentEnd        *time.Time `json:"node_incident_end,omitempty"`
	FirstCriticalAt        *time.Time `json:"first_critical_at,omitempty"`
	FirstCriticalMessageAt *time.Time `json:"first_critical_message_at,omitempty"`
	HasCriticalBeforeOOM   bool       `json:"has_critical_before_oom"`
	HasCriticalMessage     bool       `json:"has_critical_message"`

	SupplementaryAvailableDropBeforeOOM bool     `json:"supplementary_available_drop_before_oom"`
	SufficientLeadForFiveMinuteCycle    bool     `json:"sufficient_lead_for_five_minute_cycle"`
	TheoreticallyIdentifiable           bool     `json:"theoretically_identifiable"`
	Classification                      string   `json:"classification"`
	ClassificationReason                string   `json:"classification_reason"`
	EvidenceFlags                       []string `json:"evidence_flags,omitempty"`
}

type criticalOnlyEvidenceNode struct {
	Node            string   `json:"node"`
	Instance        string   `json:"instance,omitempty"`
	MappingStatus   string   `json:"mapping_status"`
	AtMinus5Ratio   *float64 `json:"at_minus_5_ratio,omitempty"`
	AtOOMRatio      *float64 `json:"at_oom_ratio,omitempty"`
	Pre10mPeakRatio *float64 `json:"pre_10m_peak_ratio,omitempty"`
	Post30mMaxRatio *float64 `json:"post_30m_max_ratio,omitempty"`
	NodeDropRatio   *float64 `json:"node_drop_ratio,omitempty"`
	VmstatDelta     *float64 `json:"vmstat_delta,omitempty"`
	VmstatIncreased bool     `json:"vmstat_increased"`
}

type criticalOnlySelectedNode struct {
	Node       string
	Instance   string
	Status     string
	Reason     string
	Uncertain  bool
	Candidates []criticalOnlyEvidenceNode
}

type criticalOnlyCgroupAggregate struct {
	JobCount         int
	CompleteJobCount int
	UnknownJobCount  int
	CurrentBytes     *float64
	Growth5mBytes    *float64
	Growth10mBytes   *float64
	Slope5m          *float64
	Slope10m         *float64
}

func analyzeCriticalOnlyMisses(
	points []riskPoint,
	usage seriesIndex,
	available seriesIndex,
	oomKill seriesIndex,
	cgroupSeriesHistory cgroupSeriesIndex,
	records map[string]jobRecord,
	groundTruth oomGroundTruthReport,
	start, end time.Time,
) criticalOnlyMissAnalysisReport {
	validPoints := validReplayRiskPoints(points, records)
	policy := nodeAudienceLifecyclePolicy{Name: "D_2cycles_node_usage_lt_80pct", MissingCycles: 2, RequireNodeRecovery: true, RecoveryThreshold: 0.80}
	incidents := buildNodeAudienceLifecycleIncidents(validPoints, usage, policy)
	candidate := criticalOnlyCandidate("node_usage_ge_90pct_and_growth_ge_5pp_10m")
	criticalMask := criticalOnlyMask(validPoints, candidate, usage, available, cgroupSeriesHistory)
	strategy := nodeRiskNotificationStrategy{Name: "B_predictive_record_only", Description: "仅发送 Critical", PredictiveMode: "none"}
	baseline := simulateNodeRiskNotificationStrategy("B5GiB_or_node_usage_ge_95pct", candidate, strategy, validPoints, incidents, criticalMask, usage, cgroupSeriesHistory, records, groundTruth)

	result := criticalOnlyMissAnalysisReport{
		AnalysisWindow:         start.UTC().Format(time.RFC3339) + " to " + end.UTC().Format(time.RFC3339),
		ReadOnly:               true,
		RuleVariant:            "B5GiB_or_node_usage_ge_95pct",
		CriticalCondition:      "node memory >=90% AND 10m node memory increase >=5 percentage points",
		Lifecycle:              "D2: 连续至少 2 个无风险周期，且观察到节点 usage <80% 才关闭 incident。",
		AccountingAnchor:       "OOMTime 使用 job_history 的 accounting end time；通常不是 kernel OOM kill 的精确时间，Prometheus 样本按最近 90 秒匹配。",
		MissCount:              0,
		CapturedAJobs:          groundTruth.ClassCounts["probable_node_memory_exhaustion"],
		CriticalRiskPointCount: len(criticalMask),
		CriticalIncidentCount:  countCriticalIncidents(incidents, criticalMask),
		CategoryCounts:         make(map[string]int),
		Definitions: map[string]string{
			"miss":                       "A 类 probable_node_memory_exhaustion Job 在 OOM accounting anchor 之前没有收到 Critical-only 用户消息；消息关联按 cluster/user/node 判断。",
			"node_evidence":              "多节点 Job 不跨节点求和；优先使用 ground truth 中可唯一映射的节点/instance。多个可映射节点时保留全部 evidence_nodes，并将主节点标记为诊断选择，不宣称唯一归因。",
			"growth":                     "node growth 是 node_ext_node_memory_usage_ratio 的端点差和线性斜率；aggregate cgroup growth 是同一 cluster/instance 在 anchor 附近可确认活动 Job cgroup 的逐 Job 求和。",
			"release":                    "节点释放指 OOM anchor 后首次比 OOM 前峰值下降至少 10 个百分点；它是时间对齐辅助证据，不是精确 kill 时间。",
			"theoretically_identifiable": "在现有 Prometheus 可见指标中，节点至少有一条可解释的高压/增长证据，并且不是明显缺失或归因不确定；不等同于当前 Critical 条件已经命中。",
		},
	}
	// Use the exact simulation facts rather than the rule-level Critical
	// evidence count: an evidence point does not necessarily yield a user
	// message after incident/audience processing.
	result.CapturedAJobs = countAJobFacts(baseline.Facts, groundTruth, func(fact nodeRiskAJobNotificationFacts) bool { return fact.HasPreOOMCritical })
	result.NotificationEfficiency = criticalOnlyNotificationEfficiencyFromSimulation(baseline.Report, baseline.Events, baseline.Messages, groundTruth, incidents, criticalMask)
	result.CriticalIncidentsWithMessage = criticalOnlyIncidentMessages(baseline.Events)

	for _, job := range groundTruth.Jobs {
		if job.Classification != "probable_node_memory_exhaustion" || job.OOMTime.IsZero() {
			continue
		}
		fact := baseline.Facts[job.Cluster+"\x00"+job.JobID]
		if fact.HasPreOOMCritical {
			continue
		}
		miss := buildCriticalOnlyMiss(job, validPoints, incidents, criticalMask, baseline.Messages, usage, available, oomKill, cgroupSeriesHistory, records, start)
		result.Misses = append(result.Misses, miss)
		result.CategoryCounts[miss.Classification]++
	}
	sort.Slice(result.Misses, func(i, j int) bool {
		if result.Misses[i].OOMTime.Equal(result.Misses[j].OOMTime) {
			return result.Misses[i].JobID < result.Misses[j].JobID
		}
		return result.Misses[i].OOMTime.Before(result.Misses[j].OOMTime)
	})
	result.MissCount = len(result.Misses)

	// Keep one narrow supplementary path only: add the existing
	// node>=90% + 10m MemAvailable-drop evidence to the fixed Critical path.
	// It is a diagnostic trade-off, not a production recommendation.
	supplement := criticalOnlyCandidate("node_usage_ge_90pct_and_available_drop_ge_10pct_10m")
	unionCandidate := criticalOnlyCandidateWithMatch(
		"critical_90_growth_or_available_drop",
		"fixed Critical OR node>=90% with 10m MemAvailable relative drop>=10%",
		func(point riskPoint, u, a seriesIndex, h cgroupSeriesIndex) bool {
			return candidate.Match(point, u, a, h) || supplement.Match(point, u, a, h)
		},
	)
	unionMask := criticalOnlyMask(validPoints, unionCandidate, usage, available, cgroupSeriesHistory)
	unionSimulation := simulateNodeRiskNotificationStrategy("B5GiB_or_node_usage_ge_95pct", unionCandidate, strategy, validPoints, incidents, unionMask, usage, cgroupSeriesHistory, records, groundTruth)
	unionFacts := unionSimulation.Facts
	recovered := 0
	for _, miss := range result.Misses {
		fact := unionFacts[miss.Cluster+"\x00"+miss.JobID]
		if fact.HasPreOOMCritical {
			recovered++
		}
	}
	result.SupplementaryPaths = []criticalOnlySupplementaryPath{{
		Name:                   "fixed_critical_or_available_drop",
		Description:            "固定 Critical 条件，或 node usage >=90% 且最近 10m MemAvailable 相对下降 >=10%；仍只通知 Node Incident 的 affected users。",
		CriticalRiskPointCount: len(unionMask), CriticalIncidentCount: countCriticalIncidents(incidents, unionMask),
		CriticalMessages:             unionSimulation.Report.TotalUserMessages,
		AdditionalMessagesVsBaseline: unionSimulation.Report.TotalUserMessages - baseline.Report.TotalUserMessages,
		UniqueNotifiedUsers:          unionSimulation.Report.UniqueNotifiedUsers,
		CapturedAJobs:                countAJobFacts(unionFacts, groundTruth, func(fact nodeRiskAJobNotificationFacts) bool { return fact.HasPreOOMCritical }),
		RecoveredMissedAJobs:         recovered,
		MissedAJobs:                  groundTruth.ClassCounts["probable_node_memory_exhaustion"] - countAJobFacts(unionFacts, groundTruth, func(fact nodeRiskAJobNotificationFacts) bool { return fact.HasPreOOMCritical }),
	}}
	return result
}

func criticalOnlyCandidate(name string) nodeRiskCriticalCandidate {
	for _, candidate := range nodeRiskCriticalCandidates() {
		if candidate.Name == name {
			return candidate
		}
	}
	return criticalOnlyCandidateWithMatch(name, "", func(riskPoint, seriesIndex, seriesIndex, cgroupSeriesIndex) bool { return false })
}

func criticalOnlyCandidateWithMatch(name, description string, match func(riskPoint, seriesIndex, seriesIndex, cgroupSeriesIndex) bool) nodeRiskCriticalCandidate {
	return nodeRiskCriticalCandidate{Name: name, Description: description, Match: match}
}

func criticalOnlyMask(points []riskPoint, candidate nodeRiskCriticalCandidate, usage, available seriesIndex, history cgroupSeriesIndex) map[string]bool {
	mask := make(map[string]bool)
	for _, point := range points {
		if candidate.Match(point, usage, available, history) {
			mask[notificationPointKey(point)] = true
		}
	}
	return mask
}

func criticalOnlyNotificationEfficiencyFromSimulation(report nodeRiskNotificationStrategyReport, events []nodeAudienceUserNotification, messages []nodeAudienceMergedMessage, groundTruth oomGroundTruthReport, incidents []nodeAudienceLifecycleIncidentWork, mask map[string]bool) criticalOnlyNotificationEfficiency {
	withMessage := criticalOnlyIncidentMessages(events)
	result := criticalOnlyNotificationEfficiency{
		CriticalMessages:                    report.TotalUserMessages,
		IndependentNodeIncidents:            countCriticalIncidents(incidents, mask),
		IndependentNodeIncidentsWithMessage: withMessage,
		AffectedUsers:                       report.UniqueAffectedUsers,
		NotifiedUsers:                       report.UniqueNotifiedUsers,
		CapturedAJobs:                       countAJobFactsFromReport(report, groundTruth),
		AverageMessagesPerNotifiedUser:      report.AverageMessagesPerUser,
		MaxMessagesPerUser:                  report.MaxMessagesPerUser,
		FocusUser:                           report.FocusUser,
		FocusUserMessages:                   report.FocusUserMessages,
	}
	if result.CapturedAJobs > 0 {
		result.MessagesPerCapturedAJob = float64(result.CriticalMessages) / float64(result.CapturedAJobs)
	}
	return result
}

// countAJobFactsFromReport cannot recover the fact map from the summary.  The
// caller fills the exact value after building the simulation; this fallback is
// intentionally conservative and only used for the report helper itself.
func countAJobFactsFromReport(report nodeRiskNotificationStrategyReport, groundTruth oomGroundTruthReport) int {
	return report.ProbableNodeOOMJobsWithPreOOMCritical
}

func criticalOnlyIncidentMessages(events []nodeAudienceUserNotification) int {
	seen := make(map[string]struct{})
	for _, event := range events {
		if event.Critical && event.IncidentID != "" {
			seen[event.IncidentID] = struct{}{}
		}
	}
	return len(seen)
}

func buildCriticalOnlyMiss(
	job oomGroundTruthJob,
	points []riskPoint,
	incidents []nodeAudienceLifecycleIncidentWork,
	criticalMask map[string]bool,
	messages []nodeAudienceMergedMessage,
	usage, available, oomKill seriesIndex,
	cgroupSeriesHistory cgroupSeriesIndex,
	records map[string]jobRecord,
	analysisStart time.Time,
) criticalOnlyMiss {
	selected := selectCriticalOnlyNode(job, usage)
	result := criticalOnlyMiss{
		Cluster: job.Cluster, JobID: job.JobID, User: job.User, Nodes: append([]string(nil), job.Nodes...),
		FinalState: job.FinalState, OOMTime: job.OOMTime, OOMTimeSource: job.OOMTimeSource, OOMTimeExact: job.OOMTimeExact,
		AccountingAnchor: "job_history.end / " + job.OOMTimeSource,
		SelectedNode:     selected.Node, SelectedInstance: selected.Instance, SelectedMappingStatus: selected.Status,
		NodeSelectionReason: selected.Reason, MultiNode: len(job.Nodes) > 1 || len(selected.Candidates) > 1,
		AttributionUncertain: selected.Uncertain,
	}
	result.EvidenceNodes = selected.Candidates
	values := usage[seriesKey(job.Cluster, selected.Instance)]
	if selected.Instance == "" && selected.Node != "" {
		for key, candidateValues := range usage {
			if !strings.HasPrefix(key, strings.TrimSpace(job.Cluster)+"\x00") {
				continue
			}
			instance := strings.TrimPrefix(key, strings.TrimSpace(job.Cluster)+"\x00")
			if nodeNameFromInstance(instance) == selected.Node {
				values = candidateValues
				break
			}
		}
	}
	anchor := job.OOMTime
	result.NodeUsageAtMinus30m = criticalOnlyValuePtr(values, anchor.Add(-30*time.Minute))
	result.NodeUsageAtMinus15m = criticalOnlyValuePtr(values, anchor.Add(-15*time.Minute))
	result.NodeUsageAtMinus10m = criticalOnlyValuePtr(values, anchor.Add(-10*time.Minute))
	result.NodeUsageAtMinus5m = criticalOnlyValuePtr(values, anchor.Add(-5*time.Minute))
	result.NodeUsageAtAnchor = criticalOnlyValuePtr(values, anchor)
	peak, peakAt := criticalOnlyPeakBefore(values, anchor, job.StartTime, analysisStart)
	if peakAt != nil {
		result.NodePreOOMPeak = &peak
		result.NodePreOOMPeakAt = peakAt
	}
	result.FirstAt80, result.FirstAt85, result.FirstAt90, result.FirstAt95 = criticalOnlyFirstThresholds(values, job.StartTime, analysisStart, anchor)
	result.LeadTo80Seconds = criticalOnlyLead(result.FirstAt80, anchor)
	result.LeadTo85Seconds = criticalOnlyLead(result.FirstAt85, anchor)
	result.LeadTo90Seconds = criticalOnlyLead(result.FirstAt90, anchor)
	result.LeadTo95Seconds = criticalOnlyLead(result.FirstAt95, anchor)
	if window := criticalOnlyPreAnchorWindow(values, anchor, 5*time.Minute, 90*time.Second, 3*time.Minute); window.Complete {
		result.NodeGrowth5mRatio = floatPtr(window.Delta)
		result.NodeGrowth5mSlope = floatPtr(window.Slope)
	}
	if window := criticalOnlyPreAnchorWindow(values, anchor, 10*time.Minute, 90*time.Second, 3*time.Minute); window.Complete {
		result.NodeGrowth10mRatio = floatPtr(window.Delta)
		result.NodeGrowth10mSlope = floatPtr(window.Slope)
	}
	availableValues := available[seriesKey(job.Cluster, selected.Instance)]
	result.MemAvailableAtAnchor = criticalOnlyValuePtr(availableValues, anchor)
	if window := criticalOnlyPreAnchorWindow(availableValues, anchor, 5*time.Minute, 90*time.Second, 6*time.Minute); window.Complete {
		result.MemAvailableDelta5m = floatPtr(window.Delta)
		if window.Start > 0 {
			result.MemAvailableDropRatio5m = floatPtr((window.Start - window.End) / window.Start)
		}
	}
	if window := criticalOnlyPreAnchorWindow(availableValues, anchor, 10*time.Minute, 90*time.Second, 6*time.Minute); window.Complete {
		result.MemAvailableDelta10m = floatPtr(window.Delta)
		if window.Start > 0 {
			result.MemAvailableDropRatio10m = floatPtr((window.Start - window.End) / window.Start)
		}
	}
	aggregate := criticalOnlyAggregateCgroup(job.Cluster, selected.Instance, anchor, cgroupSeriesHistory, records)
	result.SameNodeCgroupJobCount = aggregate.JobCount
	result.SameNodeCgroupCompleteJobCount = aggregate.CompleteJobCount
	result.SameNodeCgroupUnknownJobCount = aggregate.UnknownJobCount
	result.SameNodeCgroupCurrentBytes = aggregate.CurrentBytes
	result.SameNodeCgroupGrowth5mBytes = aggregate.Growth5mBytes
	result.SameNodeCgroupGrowth10mBytes = aggregate.Growth10mBytes
	result.SameNodeCgroupGrowth5mSlopeBytesSec = aggregate.Slope5m
	result.SameNodeCgroupGrowth10mSlopeBytesSec = aggregate.Slope10m
	vmstatValues := oomKill[seriesKey(job.Cluster, selected.Instance)]
	result.VmstatAtMinus10m = criticalOnlyValuePtr(vmstatValues, anchor.Add(-10*time.Minute))
	result.VmstatAtPlus10m = criticalOnlyValuePtr(vmstatValues, anchor.Add(10*time.Minute))
	if before, beforeOK := criticalOnlyValue(vmstatValues, anchor.Add(-10*time.Minute)); beforeOK {
		if after, afterOK := criticalOnlyValue(vmstatValues, anchor.Add(10*time.Minute)); afterOK {
			result.VmstatDelta = floatPtr(after - before)
		}
	}
	if increaseAt, ok := criticalOnlyCounterIncrease(vmstatValues, anchor.Add(-15*time.Minute), anchor.Add(10*time.Minute)); ok {
		result.VmstatIncreaseAt = &increaseAt
		result.VmstatIncreaseKnown = true
	}
	if result.NodePreOOMPeak != nil {
		if releaseAt, releaseValue, ok := criticalOnlyRelease(values, anchor, *result.NodePreOOMPeak); ok {
			result.NodeReleaseAt = &releaseAt
			lag := releaseAt.Sub(anchor).Seconds()
			result.NodeReleaseLagSeconds = &lag
			drop := (*result.NodePreOOMPeak - releaseValue) / *result.NodePreOOMPeak
			result.NodeReleaseDropRatio = &drop
		}
	}
	result.SupplementaryAvailableDropBeforeOOM = criticalOnlyHasSupplementaryEvidence(job.Cluster, selected.Instance, job.OOMTime, usage, available)
	incidentID := ""
	if incident, ok := criticalOnlyIncidentBeforeOOM(incidents, selected.Node, selected.Instance, job.OOMTime); ok {
		result.NodeIncidentID = incident.ID
		result.NodeIncidentStart = timePtr(incident.Start)
		result.NodeIncidentEnd = timePtr(incident.End)
		incidentID = incident.ID
	}
	result.HasCriticalBeforeOOM, result.FirstCriticalAt = criticalOnlyFirstCritical(points, criticalMask, incidents, selected.Node, selected.Instance, job.OOMTime, incidentID)
	result.HasCriticalMessage, result.FirstCriticalMessageAt = criticalOnlyFirstMessage(messages, job, job.OOMTime)
	if result.FirstCriticalAt != nil && job.OOMTime.Sub(*result.FirstCriticalAt) >= 5*time.Minute {
		result.SufficientLeadForFiveMinuteCycle = true
	}
	result.TheoreticallyIdentifiable = !result.AttributionUncertain && (result.HasCriticalBeforeOOM || result.SupplementaryAvailableDropBeforeOOM || criticalOnlyStrongEvidence(result))
	result.Classification, result.ClassificationReason = classifyCriticalOnlyMiss(result)
	result.EvidenceFlags = criticalOnlyEvidenceFlags(result)
	return result
}

func selectCriticalOnlyNode(job oomGroundTruthJob, usage seriesIndex) criticalOnlySelectedNode {
	candidates := make([]criticalOnlyEvidenceNode, 0, len(job.NodeEvidence))
	for _, evidence := range job.NodeEvidence {
		instance := strings.TrimSpace(evidence.Instance)
		if instance == "" && len(evidence.Instances) == 1 {
			instance = strings.TrimSpace(evidence.Instances[0])
		}
		candidates = append(candidates, criticalOnlyEvidenceNode{
			Node: evidence.Node, Instance: instance, MappingStatus: evidence.MappingStatus,
			AtMinus5Ratio: evidence.AtMinus5Ratio, AtOOMRatio: evidence.AtOOMRatio,
			Pre10mPeakRatio: evidence.Pre10mPeakRatio, Post30mMaxRatio: evidence.Post30mMaxRatio,
			NodeDropRatio: evidence.NodeDropRatio, VmstatDelta: evidence.VmstatDelta,
			VmstatIncreased: evidence.VmstatIncreasedNearOOM,
		})
	}
	selected := criticalOnlySelectedNode{Candidates: candidates, Uncertain: !job.NodeMappingComplete}
	selectedScore := -1.0
	for _, candidate := range candidates {
		if candidate.MappingStatus != "unique" || candidate.Instance == "" {
			continue
		}
		if selected.Instance == "" || criticalOnlyEvidenceScore(candidate) > selectedScore {
			selected.Node, selected.Instance, selected.Status = candidate.Node, candidate.Instance, candidate.MappingStatus
			selectedScore = criticalOnlyEvidenceScore(candidate)
		}
	}
	if selected.Instance != "" {
		if len(candidates) > 1 {
			selected.Uncertain = true
			selected.Reason = "选择 evidence score 最高的 unique node 作为诊断主节点；该 Job 仍保留多节点归因不确定性。"
		} else {
			selected.Reason = "使用唯一可映射的 ground-truth node/instance。"
		}
		return selected
	}
	for _, node := range job.Nodes {
		matches := criticalOnlyInstancesForNode(usage, job.Cluster, node)
		if len(matches) == 1 {
			selected.Node, selected.Instance, selected.Status = node, matches[0], "derived_unique_instance"
			selected.Uncertain = true
			selected.Reason = "ground-truth 未提供唯一 instance，按 node 到 Prometheus instance 的唯一映射补充诊断；不改变归因结论。"
			return selected
		}
	}
	selected.Reason = "没有可靠的唯一 node/instance 映射，指标仅能作为缺失/不确定证据处理。"
	return selected
}

func criticalOnlyEvidenceScore(evidence criticalOnlyEvidenceNode) float64 {
	score := 0.0
	if evidence.Pre10mPeakRatio != nil {
		score += *evidence.Pre10mPeakRatio * 100
	}
	if evidence.AtOOMRatio != nil {
		score += *evidence.AtOOMRatio * 50
	}
	if evidence.VmstatIncreased {
		score += 10
	}
	return score
}

func criticalOnlyInstancesForNode(usage seriesIndex, cluster, node string) []string {
	result := make([]string, 0)
	prefix := strings.TrimSpace(cluster) + "\x00"
	for key := range usage {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		instance := strings.TrimPrefix(key, prefix)
		if nodeNameFromInstance(instance) == strings.TrimSpace(node) {
			result = append(result, instance)
		}
	}
	sort.Strings(result)
	return result
}

func criticalOnlyValue(values []sample, at time.Time) (float64, bool) {
	value, ok := valueNear(values, at, 90*time.Second)
	return value, ok && !math.IsNaN(value) && !math.IsInf(value, 0)
}

func criticalOnlyValuePtr(values []sample, at time.Time) *float64 {
	if value, ok := criticalOnlyValue(values, at); ok {
		return &value
	}
	return nil
}

// criticalOnlyPreAnchorWindow intentionally ends at the last valid sample at
// or before the accounting anchor.  It prevents a sample collected just after
// a kernel OOM kill and memory release from being treated as pre-OOM growth.
func criticalOnlyPreAnchorWindow(values []sample, anchor time.Time, window, endpointTolerance, maxGap time.Duration) numericWindowStats {
	endAt := time.Time{}
	for _, value := range values {
		if value.At.After(anchor) || !finiteNonNegative(value.Value) {
			continue
		}
		if endAt.IsZero() || value.At.After(endAt) {
			endAt = value.At
		}
	}
	if endAt.IsZero() || anchor.Sub(endAt) > endpointTolerance {
		return numericWindowStats{}
	}
	start := endAt.Add(-window)
	selected := make([]sample, 0)
	for _, value := range values {
		if !value.At.Before(start) && !value.At.After(endAt) && finiteNonNegative(value.Value) {
			selected = append(selected, value)
		}
	}
	if len(selected) < 2 || !completeSampleWindow(selected, start, endAt, endpointTolerance, maxGap) {
		return numericWindowStats{}
	}
	slope, ok := linearSlope(selected)
	if !ok || math.IsNaN(slope) || math.IsInf(slope, 0) {
		return numericWindowStats{}
	}
	return numericWindowStats{Start: selected[0].Value, End: selected[len(selected)-1].Value, Delta: selected[len(selected)-1].Value - selected[0].Value, Slope: slope, Complete: true}
}

func criticalOnlyPeakBefore(values []sample, anchor time.Time, jobStart *time.Time, analysisStart time.Time) (float64, *time.Time) {
	start := analysisStart
	if jobStart != nil && jobStart.After(start) {
		start = *jobStart
	}
	found := false
	var peak float64
	var peakAt time.Time
	for _, value := range values {
		if value.At.Before(start) || value.At.After(anchor) || !finiteRatio(value.Value) {
			continue
		}
		if !found || value.Value > peak {
			found, peak, peakAt = true, value.Value, value.At
		}
	}
	if !found {
		return 0, nil
	}
	return peak, &peakAt
}

func criticalOnlyFirstThresholds(values []sample, jobStart *time.Time, analysisStart, anchor time.Time) (*time.Time, *time.Time, *time.Time, *time.Time) {
	start := analysisStart
	if jobStart != nil && jobStart.After(start) {
		start = *jobStart
	}
	var first [4]*time.Time
	thresholds := [4]float64{0.80, 0.85, 0.90, 0.95}
	for _, value := range values {
		if value.At.Before(start) || !value.At.Before(anchor) || !finiteRatio(value.Value) {
			continue
		}
		for index, threshold := range thresholds {
			if first[index] == nil && value.Value >= threshold {
				at := value.At
				first[index] = &at
			}
		}
	}
	return first[0], first[1], first[2], first[3]
}

func criticalOnlyLead(at *time.Time, anchor time.Time) *float64 {
	if at == nil || !at.Before(anchor) {
		return nil
	}
	lead := anchor.Sub(*at).Seconds()
	return &lead
}

func criticalOnlyAggregateCgroup(cluster, instance string, anchor time.Time, history cgroupSeriesIndex, records map[string]jobRecord) criticalOnlyCgroupAggregate {
	result := criticalOnlyCgroupAggregate{}
	prefix := replayMetricKey(cluster, instance) + "\x00"
	seen := make(map[string]struct{})
	for key, seriesList := range history {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		for _, item := range seriesList {
			seriesID := item.InternalJobID + "\x00" + item.ArrayDisplayID
			if _, ok := seen[seriesID]; ok {
				continue
			}
			current, ok := criticalOnlyValue(item.Values, anchor)
			if !ok {
				continue
			}
			displayed := strings.TrimSpace(item.ArrayDisplayID)
			if displayed == "" {
				displayed = strings.TrimSpace(item.InternalJobID)
			}
			record, _ := findJobRecord(records, cluster, displayed, item.InternalJobID)
			known := strings.TrimSpace(record.JobID) != ""
			if known && !nodeAudienceRecordActiveAt(record, anchor) {
				continue
			}
			seen[seriesID] = struct{}{}
			result.JobCount++
			if !known {
				result.UnknownJobCount++
			}
			result.CurrentBytes = criticalOnlyAdd(result.CurrentBytes, current)
			growth5, slope5, complete5 := recentCgroupStats(item.Values, anchor, 5*time.Minute)
			growth10, slope10, complete10 := recentCgroupStats(item.Values, anchor, 10*time.Minute)
			if complete5 {
				result.CompleteJobCount++
				result.Growth5mBytes = criticalOnlyAdd(result.Growth5mBytes, growth5)
				result.Slope5m = criticalOnlyAdd(result.Slope5m, slope5)
			}
			if complete10 {
				result.Growth10mBytes = criticalOnlyAdd(result.Growth10mBytes, growth10)
				result.Slope10m = criticalOnlyAdd(result.Slope10m, slope10)
			}
		}
	}
	return result
}

func criticalOnlyAdd(target *float64, value float64) *float64 {
	if target == nil {
		return floatPtr(value)
	}
	*target += value
	return target
}

func criticalOnlyCounterIncrease(values []sample, start, end time.Time) (time.Time, bool) {
	var previous sample
	hasPrevious := false
	for _, value := range values {
		if value.At.Before(start) || value.At.After(end) || !finiteNonNegative(value.Value) {
			continue
		}
		if hasPrevious && value.Value > previous.Value {
			return value.At, true
		}
		previous, hasPrevious = value, true
	}
	return time.Time{}, false
}

func criticalOnlyRelease(values []sample, anchor time.Time, peak float64) (time.Time, float64, bool) {
	if peak <= 0 {
		return time.Time{}, 0, false
	}
	for _, value := range values {
		if !value.At.After(anchor) || value.At.After(anchor.Add(60*time.Minute)) || !finiteRatio(value.Value) {
			continue
		}
		if value.Value <= peak-0.10 {
			return value.At, value.Value, true
		}
	}
	return time.Time{}, 0, false
}

func criticalOnlyFirstCritical(points []riskPoint, mask map[string]bool, incidents []nodeAudienceLifecycleIncidentWork, node, instance string, anchor time.Time, incidentID string) (bool, *time.Time) {
	var first *time.Time
	for _, point := range points {
		if !mask[notificationPointKey(point)] || point.Cluster == "" || point.Node != node || point.Instance != instance || !point.At.Before(anchor) {
			continue
		}
		if incidentID != "" {
			if !criticalOnlyPointInIncident(incidents, incidentID, point) {
				continue
			}
		}
		at := point.At
		if first == nil || at.Before(*first) {
			first = &at
		}
	}
	return first != nil, first
}

func criticalOnlyPointInIncident(incidents []nodeAudienceLifecycleIncidentWork, incidentID string, point riskPoint) bool {
	key := notificationPointKey(point)
	for _, incident := range incidents {
		if incident.ID != incidentID {
			continue
		}
		for _, candidate := range incident.Points {
			if notificationPointKey(candidate) == key {
				return true
			}
		}
	}
	return false
}

func criticalOnlyIncidentBeforeOOM(incidents []nodeAudienceLifecycleIncidentWork, node, instance string, anchor time.Time) (nodeAudienceLifecycleIncidentWork, bool) {
	var selected nodeAudienceLifecycleIncidentWork
	found := false
	for _, incident := range incidents {
		if incident.Node != node || incident.Instance != instance || !incident.Start.Before(anchor) {
			continue
		}
		if !found || incident.Start.After(selected.Start) {
			selected, found = incident, true
		}
	}
	return selected, found
}

func criticalOnlyFirstMessage(messages []nodeAudienceMergedMessage, job oomGroundTruthJob, anchor time.Time) (bool, *time.Time) {
	var first *time.Time
	for _, message := range messages {
		if message.Cluster != job.Cluster || message.User != job.User || message.Kind != "critical" || !message.At.Before(anchor) {
			continue
		}
		matched := false
		for node := range message.Nodes {
			if nodeAudienceJobUsesIncidentNode(job, node) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		at := message.At
		if first == nil || at.Before(*first) {
			first = &at
		}
	}
	return first != nil, first
}

func criticalOnlyHasSupplementaryEvidence(cluster, instance string, anchor time.Time, usage, available seriesIndex) bool {
	values := usage[seriesKey(cluster, instance)]
	if len(values) == 0 {
		return false
	}
	current, ok := criticalOnlyValue(values, anchor)
	if !ok || current < 0.90 {
		return false
	}
	availableValues := available[seriesKey(cluster, instance)]
	window := criticalOnlyPreAnchorWindow(availableValues, anchor, 10*time.Minute, 90*time.Second, 6*time.Minute)
	return window.Complete && window.Start > 0 && (window.Start-window.End)/window.Start >= 0.10
}

func criticalOnlyStrongEvidence(item criticalOnlyMiss) bool {
	return (item.NodePreOOMPeak != nil && *item.NodePreOOMPeak >= 0.90) ||
		(item.VmstatDelta != nil && *item.VmstatDelta > 0) ||
		(item.NodeReleaseDropRatio != nil && *item.NodeReleaseDropRatio >= 0.10)
}

func classifyCriticalOnlyMiss(item criticalOnlyMiss) (string, string) {
	if item.SelectedInstance == "" || item.AttributionUncertain && len(item.EvidenceNodes) == 0 {
		return "data_or_attribution_uncertain", "没有可靠的唯一节点/instance 映射，无法把节点指标与该 Job 安全关联。"
	}
	if item.NodeReleaseLagSeconds != nil && *item.NodeReleaseLagSeconds > 10*60 {
		return "time_alignment_uncertain", "节点明显释放发生在 accounting anchor 之后超过 10 分钟，OOM 时间与节点事件可能错位。"
	}
	if item.FirstAt90 != nil && item.LeadTo90Seconds != nil && *item.LeadTo90Seconds < 5*60 {
		return "too_fast_to_warn", "节点首次达到 90% 距 accounting OOM anchor 少于一个 5 分钟检测周期。"
	}
	if item.NodePreOOMPeak != nil && *item.NodePreOOMPeak < 0.90 && criticalOnlyStrongEvidence(item) {
		return "below_90_but_exhausted", "可见节点峰值未达到 90%，但存在 vmstat 增量或快速释放等节点级耗尽辅助证据。"
	}
	if item.NodePreOOMPeak != nil && *item.NodePreOOMPeak >= 0.90 && !item.HasCriticalBeforeOOM {
		return "growth_condition_missed", "节点达到 90%，但未在 OOM anchor 前同时满足 10 分钟增长至少 5 个百分点。"
	}
	if item.HasCriticalBeforeOOM && !item.HasCriticalMessage {
		return "critical_evidence_but_notification_timing", "固定 Critical 指标曾在 OOM 前命中，但该用户未在同一 Incident 的受众通知阶段收到消息。"
	}
	return "data_or_attribution_uncertain", "已有部分节点证据，但不足以把漏报唯一归因于阈值、轮询速度或通知阶段。"
}

func criticalOnlyEvidenceFlags(item criticalOnlyMiss) []string {
	flags := make([]string, 0, 8)
	if item.MultiNode {
		flags = append(flags, "multi_node_job")
	}
	if item.NodeUsageAtMinus5m == nil || item.NodeUsageAtAnchor == nil {
		flags = append(flags, "node_usage_anchor_missing")
	}
	if item.SameNodeCgroupUnknownJobCount > 0 {
		flags = append(flags, "some_cgroup_job_identity_unknown")
	}
	if item.VmstatIncreaseKnown {
		flags = append(flags, "vmstat_oom_kill_increased_near_anchor")
	}
	if item.NodeReleaseAt != nil {
		flags = append(flags, "post_anchor_node_release_observed")
	}
	if item.SupplementaryAvailableDropBeforeOOM {
		flags = append(flags, "available_drop_supplementary_path")
	}
	if item.HasCriticalBeforeOOM {
		flags = append(flags, "fixed_critical_point_before_oom")
	}
	return flags
}
