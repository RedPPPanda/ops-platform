package main

import (
	"math"
	"sort"
	"strings"
	"time"
)

// riskStratificationReport is deliberately an offline-only report. It keeps
// the current 20m/20m + B5GiB OR node>=95% risk result unchanged and studies
// which signals are useful for a higher-severity notification path.
type riskStratificationReport struct {
	AnalysisWindow       string                        `json:"analysis_window"`
	ReadOnly             bool                          `json:"read_only"`
	BaseRule             string                        `json:"base_rule"`
	CandidateRiskPoints  int                           `json:"candidate_risk_points"`
	CandidateRiskEvents  int                           `json:"candidate_risk_events"`
	CandidateRiskJobs    int                           `json:"candidate_risk_jobs"`
	SlurmOOMJobs         int                           `json:"slurm_oom_jobs"`
	OOMPreWindowSummary  []riskOOMHorizonSummary       `json:"oom_pre_window_summary"`
	Signals              []riskSignalConditionReport   `json:"signals"`
	CriticalCandidates   []riskCriticalCandidateReport `json:"critical_candidates"`
	NotificationEstimate []riskNotificationEstimate    `json:"notification_estimate"`
	OOMJobs              []riskOOMJobReport            `json:"oom_jobs"`
	DataQuality          riskStratificationDataQuality `json:"data_quality"`
	Definitions          map[string]string             `json:"definitions"`
}

type riskStratificationDataQuality struct {
	OOMJobsWithNodeRecord      int `json:"oom_jobs_with_node_record"`
	OOMJobsWithoutNodeRecord   int `json:"oom_jobs_without_node_record"`
	OOMHorizonCompleteSamples  int `json:"oom_horizon_complete_samples"`
	OOMHorizonPartialSamples   int `json:"oom_horizon_partial_samples"`
	OOMHorizonMissingSamples   int `json:"oom_horizon_missing_samples"`
	CandidateEventsWithData    int `json:"candidate_events_with_data"`
	CandidateEventsMissingData int `json:"candidate_events_missing_data"`
	CandidateOutcomeUnknown    int `json:"candidate_outcome_unknown"`
}

type riskOOMHorizonSummary struct {
	Horizon                  string         `json:"horizon"`
	OOMJobs                  int            `json:"oom_jobs"`
	JobsWithNodeData         int            `json:"jobs_with_node_data"`
	JobsWithCompleteNodeData int            `json:"jobs_with_complete_node_data"`
	JobsWithPartialNodeData  int            `json:"jobs_with_partial_node_data"`
	JobsWithNoNodeData       int            `json:"jobs_with_no_node_data"`
	NodeUsageBands           map[string]int `json:"node_usage_bands"`
	NodeUsageP50             *float64       `json:"node_usage_p50,omitempty"`
	NodeUsageP90             *float64       `json:"node_usage_p90,omitempty"`
	VmstatIncreasedJobs      int            `json:"vmstat_increased_jobs"`
	VmstatKnownJobs          int            `json:"vmstat_known_jobs"`
	SignalCoverage           map[string]int `json:"signal_coverage"`
	SignalHits               map[string]int `json:"signal_hits"`
	SignalUnknown            map[string]int `json:"signal_unknown"`
}

type riskSignalCondition struct {
	Name        string
	Description string
}

type riskSignalConditionReport struct {
	Name                        string                       `json:"name"`
	Description                 string                       `json:"description"`
	CandidateEventCount         int                          `json:"candidate_event_count"`
	CandidateKnownSignalCount   int                          `json:"candidate_known_signal_count"`
	CandidateUnknownSignalCount int                          `json:"candidate_unknown_signal_count"`
	CandidateSignalHitCount     int                          `json:"candidate_signal_hit_count"`
	CandidateNonOOMEventHits    int                          `json:"candidate_non_oom_event_hits"`
	CandidateEventuallyOOMHits  int                          `json:"candidate_eventually_oom_hits"`
	Horizon                     map[string]riskSignalHorizon `json:"horizon"`
}

type riskSignalHorizon struct {
	Horizon                      string  `json:"horizon"`
	CandidateKnownOutcomeEvents  int     `json:"candidate_known_outcome_events"`
	CandidateFutureOOMEvents     int     `json:"candidate_future_oom_events"`
	CandidateSignalHitEvents     int     `json:"candidate_signal_hit_events"`
	CandidateTruePositiveEvents  int     `json:"candidate_true_positive_events"`
	CandidateFalsePositiveEvents int     `json:"candidate_false_positive_events"`
	CandidateUnknownEvents       int     `json:"candidate_unknown_events"`
	CandidatePrecision           float64 `json:"candidate_precision"`
	CandidateEventRecall         float64 `json:"candidate_event_recall"`
	OOMJobs                      int     `json:"oom_jobs"`
	OOMJobsWithKnownSignal       int     `json:"oom_jobs_with_known_signal"`
	OOMJobsWithUnknownSignal     int     `json:"oom_jobs_with_unknown_signal"`
	OOMJobsSignalHit             int     `json:"oom_jobs_signal_hit"`
	OOMRecallAll                 float64 `json:"oom_recall_all"`
	OOMRecallKnown               float64 `json:"oom_recall_known"`
}

type riskCriticalCandidateReport struct {
	Name                            string             `json:"name"`
	Description                     string             `json:"description"`
	CandidateSignalHitEvents        int                `json:"candidate_signal_hit_events"`
	CandidateNonOOMEventHits        int                `json:"candidate_non_oom_event_hits"`
	CandidateEventuallyOOMEventHits int                `json:"candidate_eventually_oom_hits"`
	OOMJobsWithSignalAtPreWindow    map[string]int     `json:"oom_jobs_with_signal_at_pre_window"`
	OOMRecallAtPreWindow            map[string]float64 `json:"oom_recall_at_pre_window"`
}

type riskNotificationEstimate struct {
	Condition                                string `json:"condition"`
	CurrentCandidateNotificationDecisions    int    `json:"current_candidate_notification_decisions"`
	CurrentCandidateMessageBatches           int    `json:"current_candidate_message_batches"`
	CriticalNotificationDecisions            int    `json:"critical_notification_decisions"`
	CriticalImmediateMessageBatches          int    `json:"critical_immediate_message_batches"`
	CriticalNonOOMNotificationDecisions      int    `json:"critical_non_oom_notification_decisions"`
	CriticalNonOOMMessageBatches             int    `json:"critical_non_oom_message_batches"`
	PredictiveWarningDecisions               int    `json:"predictive_warning_decisions"`
	PredictiveWarningMessageBatches          int    `json:"predictive_warning_message_batches"`
	CriticalOOMJobsWithPreOOMNotification    int    `json:"critical_oom_jobs_with_pre_oom_notification"`
	CriticalOOMJobsWithoutPreOOMNotification int    `json:"critical_oom_jobs_without_pre_oom_notification"`
	TotalIfOnlyCriticalImmediate             int    `json:"total_if_only_critical_immediate"`
	TotalIfPredictiveRetainsCurrentSemantics int    `json:"total_if_predictive_retains_current_semantics"`
}

type riskOOMJobReport struct {
	Cluster                     string                 `json:"cluster"`
	JobID                       string                 `json:"job_id"`
	User                        string                 `json:"user"`
	OOMTime                     time.Time              `json:"oom_time"`
	FinalState                  string                 `json:"final_state"`
	Nodes                       []string               `json:"nodes"`
	FirstCandidateAlertTime     *time.Time             `json:"first_candidate_alert_time,omitempty"`
	PredictedGrowthAtAlertBytes *float64               `json:"predicted_growth_at_alert_bytes,omitempty"`
	ActualGrowth20mAtAlertBytes *float64               `json:"actual_growth_20m_at_alert_bytes,omitempty"`
	Horizons                    []riskOOMHorizonReport `json:"horizons"`
}

type riskOOMHorizonReport struct {
	Horizon               string          `json:"horizon"`
	ObservationAt         time.Time       `json:"observation_at"`
	ExpectedNodeCount     int             `json:"expected_node_count"`
	MatchedNodeCount      int             `json:"matched_node_count"`
	CompleteNodeCount     int             `json:"complete_node_count"`
	DataStatus            string          `json:"data_status"`
	SelectedNode          string          `json:"selected_node,omitempty"`
	NodeMemoryUsageRatio  *float64        `json:"node_memory_usage_ratio,omitempty"`
	NodeUsage5mDelta      *float64        `json:"node_usage_5m_delta,omitempty"`
	NodeUsage5mSlope      *float64        `json:"node_usage_5m_slope,omitempty"`
	NodeUsage10mDelta     *float64        `json:"node_usage_10m_delta,omitempty"`
	NodeUsage10mSlope     *float64        `json:"node_usage_10m_slope,omitempty"`
	JobMemoryCurrentBytes *float64        `json:"job_memory_current_bytes,omitempty"`
	JobGrowth5mBytes      *float64        `json:"job_growth_5m_bytes,omitempty"`
	JobGrowth10mBytes     *float64        `json:"job_growth_10m_bytes,omitempty"`
	JobGrowth20mBytes     *float64        `json:"job_growth_20m_bytes,omitempty"`
	AvailableBytes        *float64        `json:"available_bytes,omitempty"`
	AvailableDrop5mBytes  *float64        `json:"available_drop_5m_bytes,omitempty"`
	AvailableDrop5mRatio  *float64        `json:"available_drop_5m_ratio,omitempty"`
	AvailableDrop10mBytes *float64        `json:"available_drop_10m_bytes,omitempty"`
	AvailableDrop10mRatio *float64        `json:"available_drop_10m_ratio,omitempty"`
	VmstatDelta5m         *float64        `json:"vmstat_delta_5m,omitempty"`
	VmstatDelta10m        *float64        `json:"vmstat_delta_10m,omitempty"`
	SignalKnown           map[string]bool `json:"signal_known"`
	SignalHits            map[string]bool `json:"signal_hits"`
}

type riskSignalSnapshot struct {
	At                   time.Time
	Cluster              string
	Instance             string
	Node                 string
	JobID                string
	User                 string
	NodeUsageRatio       float64
	NodeUsageKnown       bool
	NodeUsage5m          numericWindowStats
	NodeUsage10m         numericWindowStats
	JobMemoryCurrent     float64
	JobMemoryKnown       bool
	JobGrowth5m          numericWindowStats
	JobGrowth10m         numericWindowStats
	JobGrowth20m         numericWindowStats
	AvailableBytes       float64
	AvailableKnown       bool
	Available5m          numericWindowStats
	Available10m         numericWindowStats
	Vmstat5m             numericWindowStats
	Vmstat10m            numericWindowStats
	PredictedGrowthBytes float64
	PredictedGrowthKnown bool
}

type numericWindowStats struct {
	Start    float64
	End      float64
	Delta    float64
	Slope    float64
	Complete bool
}

var riskStratificationConditions = []riskSignalCondition{
	{Name: "node_ge_90", Description: "节点 node_ext_node_memory_usage_ratio >= 0.90"},
	{Name: "node_ge_95", Description: "节点 node_ext_node_memory_usage_ratio >= 0.95"},
	{Name: "node_ge_98", Description: "节点 node_ext_node_memory_usage_ratio >= 0.98"},
	{Name: "node_rising_5m", Description: "最近 5 分钟节点使用率窗口完整、端点上升且线性斜率为正"},
	{Name: "node_rising_10m", Description: "最近 10 分钟节点使用率窗口完整、端点上升且线性斜率为正"},
	{Name: "job_growth_5m_positive", Description: "最近 5 分钟 Job cgroup 内存净增长且窗口完整"},
	{Name: "job_growth_10m_ge_1gib", Description: "最近 10 分钟 Job cgroup 实际增长 >= 1 GiB"},
	{Name: "job_growth_10m_ge_5gib", Description: "最近 10 分钟 Job cgroup 实际增长 >= 5 GiB"},
	{Name: "available_drop_5m_ge_10pct", Description: "最近 5 分钟 MemAvailable 下降 >= 10%"},
	{Name: "available_drop_10m_ge_10pct", Description: "最近 10 分钟 MemAvailable 下降 >= 10%"},
	{Name: "available_drop_10m_ge_20pct", Description: "最近 10 分钟 MemAvailable 下降 >= 20%"},
	{Name: "vmstat_oom_kill_increased_10m", Description: "最近 10 分钟节点 vmstat_oom_kill counter 出现正增量"},
	{Name: "node_ge_95_and_rising_5m", Description: "node >=95% 且最近 5 分钟节点使用率持续上升"},
	{Name: "node_ge_95_and_job_growth_10m_ge_1gib", Description: "node >=95% 且最近 10 分钟 Job 实际增长 >=1 GiB"},
	{Name: "node_ge_90_and_job_growth_10m_ge_5gib", Description: "node >=90% 且最近 10 分钟 Job 实际增长 >=5 GiB"},
}

func analyzeRiskStratification(points []riskPoint, candidateRule ruleReport, usage, available, oomKill seriesIndex, cgroupHistory seriesIndex, cgroupSeriesHistory cgroupSeriesIndex, records map[string]jobRecord, start, end, observationEnd time.Time) riskStratificationReport {
	candidateEvents := candidateRule.Events
	candidateJobs := make(map[string]struct{})
	for _, event := range candidateEvents {
		candidateJobs[jobIdentity(event.Cluster, event.JobID)] = struct{}{}
	}
	instanceByNode := riskStratificationNodeInstances(usage, cgroupSeriesHistory, candidateEvents)
	oomRecords := riskStratificationOOMRecords(records, start, end)
	oomJobs := make([]riskOOMJobReport, 0, len(oomRecords))
	quality := riskStratificationDataQuality{}
	firstCandidateByJob := make(map[string]eventReport)
	for _, event := range candidateEvents {
		key := jobIdentity(event.Cluster, event.JobID)
		if previous, ok := firstCandidateByJob[key]; !ok || event.AlertTime.Before(previous.AlertTime) {
			firstCandidateByJob[key] = event
		}
	}
	for _, record := range oomRecords {
		item := buildRiskOOMJobReport(record, instanceByNode, usage, available, oomKill, cgroupHistory, cgroupSeriesHistory, firstCandidateByJob)
		oomJobs = append(oomJobs, item)
		if len(item.Nodes) > 0 {
			quality.OOMJobsWithNodeRecord++
		} else {
			quality.OOMJobsWithoutNodeRecord++
		}
		for _, horizon := range item.Horizons {
			switch horizon.DataStatus {
			case "complete":
				quality.OOMHorizonCompleteSamples++
			case "partial":
				quality.OOMHorizonPartialSamples++
			default:
				quality.OOMHorizonMissingSamples++
			}
		}
	}

	conditionReports := make([]riskSignalConditionReport, 0, len(riskStratificationConditions))
	criticalReports := make([]riskCriticalCandidateReport, 0, len(riskStratificationConditions))
	for _, event := range candidateEvents {
		snapshot := riskSignalSnapshotFromEvent(event, usage, available, oomKill, cgroupHistory)
		if snapshot.NodeUsageKnown {
			quality.CandidateEventsWithData++
		} else {
			quality.CandidateEventsMissingData++
		}
		if event.AlertWithinRecordedRun == nil || !*event.AlertWithinRecordedRun || !event.FinalStateKnown || strings.TrimSpace(event.JobFinalState) == "" {
			quality.CandidateOutcomeUnknown++
		}
	}
	for _, condition := range riskStratificationConditions {
		report := riskSignalConditionReport{
			Name: condition.Name, Description: condition.Description, CandidateEventCount: len(candidateEvents),
			Horizon: make(map[string]riskSignalHorizon),
		}
		for _, event := range candidateEvents {
			snapshot := riskSignalSnapshotFromEvent(event, usage, available, oomKill, cgroupHistory)
			hit, known := riskSignalMatches(snapshot, condition.Name)
			if known {
				report.CandidateKnownSignalCount++
				if hit {
					report.CandidateSignalHitCount++
					if event.JobFinalState == "OUT_OF_MEMORY" {
						report.CandidateEventuallyOOMHits++
					} else {
						report.CandidateNonOOMEventHits++
					}
				}
			} else {
				report.CandidateUnknownSignalCount++
			}
			for _, horizon := range []struct {
				name  string
				value time.Duration
			}{
				{name: "5m", value: 5 * time.Minute},
				{name: "15m", value: 15 * time.Minute},
				{name: "30m", value: 30 * time.Minute},
			} {
				result := report.Horizon[horizon.name]
				result.Horizon = horizon.name
				knownOutcome, futureOOM := riskEventFutureOOM(event, horizon.value)
				if knownOutcome {
					result.CandidateKnownOutcomeEvents++
					if futureOOM {
						result.CandidateFutureOOMEvents++
					}
				}
				if known && hit {
					result.CandidateSignalHitEvents++
					if knownOutcome {
						if futureOOM {
							result.CandidateTruePositiveEvents++
						} else {
							result.CandidateFalsePositiveEvents++
						}
					} else {
						result.CandidateUnknownEvents++
					}
				}
				report.Horizon[horizon.name] = result
			}
		}
		for name, result := range report.Horizon {
			if result.CandidateTruePositiveEvents+result.CandidateFalsePositiveEvents > 0 {
				result.CandidatePrecision = float64(result.CandidateTruePositiveEvents) / float64(result.CandidateTruePositiveEvents+result.CandidateFalsePositiveEvents)
			}
			if result.CandidateFutureOOMEvents > 0 {
				result.CandidateEventRecall = float64(result.CandidateTruePositiveEvents) / float64(result.CandidateFutureOOMEvents)
			}
			result.OOMJobs = len(oomJobs)
			for _, job := range oomJobs {
				for _, item := range job.Horizons {
					if item.Horizon != name {
						continue
					}
					known := item.SignalKnown[condition.Name]
					if known {
						result.OOMJobsWithKnownSignal++
						if item.SignalHits[condition.Name] {
							result.OOMJobsSignalHit++
						}
					} else {
						result.OOMJobsWithUnknownSignal++
					}
				}
			}
			result.OOMRecallAll = safeRatioFloat(result.OOMJobsSignalHit, result.OOMJobs)
			result.OOMRecallKnown = safeRatioFloat(result.OOMJobsSignalHit, result.OOMJobsWithKnownSignal)
			report.Horizon[name] = result
		}
		conditionReports = append(conditionReports, report)
		criticalReports = append(criticalReports, buildRiskCriticalCandidateReport(report, oomJobs))
	}

	notificationEstimates := make([]riskNotificationEstimate, 0, len(riskStratificationConditions))
	for _, condition := range riskStratificationConditions {
		notificationEstimates = append(notificationEstimates, estimateRiskNotification(condition.Name, candidateRule.Notifications, candidateRule.NotificationBatchList, usage, available, oomKill, cgroupHistory, cgroupSeriesHistory, records, start, end))
	}
	return riskStratificationReport{
		AnalysisWindow: start.UTC().Format(time.RFC3339) + " to " + end.UTC().Format(time.RFC3339),
		ReadOnly:       true, BaseRule: "current_20m_20m + predicted_growth >= 5GiB OR node_memory_usage_ratio >= 0.95",
		CandidateRiskPoints: len(points), CandidateRiskEvents: len(candidateEvents), CandidateRiskJobs: len(candidateJobs),
		SlurmOOMJobs: len(oomJobs), OOMPreWindowSummary: summarizeOOMPreWindows(oomJobs), Signals: conditionReports,
		CriticalCandidates: criticalReports, NotificationEstimate: notificationEstimates, OOMJobs: oomJobs, DataQuality: quality,
		Definitions: map[string]string{
			"candidate_event_unit":  "candidate Rule 的首个 cluster/instance/node/job_id 风险事件；连续 5 分钟风险周期不重复作为独立样本",
			"oom_positive":          "job_histories 中最终状态为 OUT_OF_MEMORY，且结束时间位于回放窗口",
			"future_horizon":        "候选风险事件时刻之后 5/15/30 分钟内发生 Slurm OUT_OF_MEMORY",
			"oom_pre_window":        "对每个 OOM Job 在 OOM 时间减去 5/15/30 分钟处检查其所有可识别节点；Job 级命中采用任一节点命中",
			"node_rising":           "窗口数据完整、末值大于首值且线性斜率为正；不宣称逐点严格单调",
			"vmstat":                "node_ext_node_vmstat_oom_kill 是节点级辅助信号，不能单独归因到某个 Job",
			"precision_recall":      "candidate precision 以候选风险事件为分母；OOM recall 以 113 个 Slurm OOM Job 的 OOM 前窗口为分母，数据缺失另列 unknown",
			"notification_estimate": "沿用候选 Rule 的现有 JobID cooldown、Dedup 和 (cluster,user,alert_time) 批次；仅将命中的候选通知标为 Critical 做离线计数",
			"dispatch_boundary":     "Critical 立即发送的数量可以确定；Predictive Warning 的最终总量取决于其后续调度策略，报告同时给出仅 Critical 和普通通知保留当前语义两种口径",
		},
	}
}

func riskStratificationOOMRecords(records map[string]jobRecord, start, end time.Time) []jobRecord {
	result := make([]jobRecord, 0)
	for _, record := range records {
		if !strings.EqualFold(strings.TrimSpace(record.FinalState), "OUT_OF_MEMORY") || record.End.Before(start) || !record.End.Before(end) {
			continue
		}
		result = append(result, record)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].End != result[j].End {
			return result[i].End.Before(result[j].End)
		}
		return result[i].JobID < result[j].JobID
	})
	return result
}

func riskStratificationNodeInstances(usage seriesIndex, cgroups cgroupSeriesIndex, events []eventReport) map[string][]string {
	result := make(map[string]map[string]struct{})
	add := func(cluster, node, instance string) {
		cluster = strings.TrimSpace(cluster)
		node = strings.Trim(strings.TrimSpace(node), `"`)
		instance = strings.TrimSpace(instance)
		if cluster == "" || node == "" || instance == "" {
			return
		}
		key := replayMetricKey(cluster, node)
		if result[key] == nil {
			result[key] = make(map[string]struct{})
		}
		result[key][instance] = struct{}{}
	}
	for key := range usage {
		parts := strings.Split(key, "\x00")
		if len(parts) != 2 {
			continue
		}
		add(parts[0], nodeNameFromInstance(parts[1]), parts[1])
	}
	for key, values := range cgroups {
		parts := strings.Split(key, "\x00")
		if len(parts) != 3 {
			continue
		}
		for _, item := range values {
			add(parts[0], nodeNameFromInstance(item.Instance), item.Instance)
		}
	}
	for _, event := range events {
		add(event.Cluster, event.Node, event.Instance)
	}
	resultByNode := make(map[string][]string, len(result))
	for key, instances := range result {
		for instance := range instances {
			resultByNode[key] = append(resultByNode[key], instance)
		}
		sort.Strings(resultByNode[key])
	}
	return resultByNode
}

func buildRiskOOMJobReport(record jobRecord, instanceByNode map[string][]string, usage, available, oomKill seriesIndex, cgroupHistory seriesIndex, cgroupSeriesHistory cgroupSeriesIndex, firstCandidate map[string]eventReport) riskOOMJobReport {
	nodes := expandNodeList(record.NodesSpec)
	first, hasFirst := firstCandidate[jobIdentity(record.Cluster, record.JobID)]
	result := riskOOMJobReport{Cluster: record.Cluster, JobID: record.JobID, User: record.User, OOMTime: record.End, FinalState: strings.ToUpper(strings.TrimSpace(record.FinalState)), Nodes: nodes}
	if hasFirst {
		result.FirstCandidateAlertTime = timePtr(first.AlertTime)
		predicted := first.PredictedGrowthBytesAtAlert
		result.PredictedGrowthAtAlertBytes = &predicted
		if first.Recent20mJobMemoryGrowthBytes != nil {
			growth := *first.Recent20mJobMemoryGrowthBytes
			result.ActualGrowth20mAtAlertBytes = &growth
		}
	}
	for _, horizon := range []struct {
		name     string
		duration time.Duration
	}{
		{name: "5m", duration: 5 * time.Minute},
		{name: "15m", duration: 15 * time.Minute},
		{name: "30m", duration: 30 * time.Minute},
	} {
		at := record.End.Add(-horizon.duration)
		instances := make([]string, 0)
		for _, node := range nodes {
			instances = appendUniqueInstance(instances, instanceByNode[replayMetricKey(record.Cluster, node)]...)
		}
		snapshots := make([]riskSignalSnapshot, 0, len(instances))
		for _, instance := range instances {
			values := riskStratificationCgroupValues(cgroupHistory, cgroupSeriesHistory, record.Cluster, instance, record.User, record.JobID)
			snapshots = append(snapshots, buildRiskSignalSnapshot(record.Cluster, instance, nodeNameFromInstance(instance), record.JobID, record.User, at, nil, usage, available, oomKill, values))
		}
		result.Horizons = append(result.Horizons, aggregateRiskOOMHorizon(horizon.name, at, len(nodes), snapshots))
	}
	return result
}

func appendUniqueInstance(values []string, additions ...string) []string {
	for _, addition := range additions {
		if addition == "" {
			continue
		}
		found := false
		for _, value := range values {
			if value == addition {
				found = true
				break
			}
		}
		if !found {
			values = append(values, addition)
		}
	}
	return values
}

func riskStratificationCgroupValues(history seriesIndex, detailed cgroupSeriesIndex, cluster, instance, user, displayedJobID string) []sample {
	for _, item := range detailed[replayMetricKey(cluster, instance, user)] {
		seriesDisplayed := strings.TrimSpace(item.ArrayDisplayID)
		if seriesDisplayed == "" {
			seriesDisplayed = strings.TrimSpace(item.InternalJobID)
		}
		if seriesDisplayed == strings.TrimSpace(displayedJobID) || strings.TrimSpace(item.InternalJobID) == strings.TrimSpace(displayedJobID) {
			return item.Values
		}
	}
	// Non-array jobs use the displayed JobID as the internal cgroup label.
	return history[replayMetricKey(cluster, instance, displayedJobID, user)]
}

func riskSignalSnapshotFromEvent(event eventReport, usage, available, oomKill, cgroupHistory seriesIndex) riskSignalSnapshot {
	values := cgroupHistory[replayMetricKey(event.Cluster, event.Instance, event.InternalJobID, event.User)]
	predicted := event.PredictedGrowthBytesAtAlert
	return buildRiskSignalSnapshot(event.Cluster, event.Instance, event.Node, event.JobID, event.User, event.AlertTime, &predicted, usage, available, oomKill, values)
}

func buildRiskSignalSnapshot(cluster, instance, node, jobID, user string, at time.Time, predicted *float64, usage, available, oomKill seriesIndex, cgroupValues []sample) riskSignalSnapshot {
	result := riskSignalSnapshot{At: at, Cluster: cluster, Instance: instance, Node: node, JobID: jobID, User: user}
	usageValues := usage[seriesKey(cluster, instance)]
	if value, ok := valueNear(usageValues, at, 90*time.Second); ok && finiteRatio(value) {
		result.NodeUsageRatio = value
		result.NodeUsageKnown = true
	}
	result.NodeUsage5m = riskNumericWindow(usageValues, at, 5*time.Minute, 90*time.Second, 3*time.Minute)
	result.NodeUsage10m = riskNumericWindow(usageValues, at, 10*time.Minute, 90*time.Second, 3*time.Minute)
	if value, ok := valueNear(cgroupValues, at, 3*time.Minute); ok && finiteNonNegative(value) {
		result.JobMemoryCurrent = value
		result.JobMemoryKnown = true
	}
	result.JobGrowth5m = riskNumericWindow(cgroupValues, at, 5*time.Minute, 90*time.Second, 6*time.Minute)
	result.JobGrowth10m = riskNumericWindow(cgroupValues, at, 10*time.Minute, 90*time.Second, 6*time.Minute)
	result.JobGrowth20m = riskNumericWindow(cgroupValues, at, 20*time.Minute, 90*time.Second, 6*time.Minute)
	availableValues := available[seriesKey(cluster, instance)]
	if value, ok := valueNear(availableValues, at, 90*time.Second); ok && finiteNonNegative(value) {
		result.AvailableBytes = value
		result.AvailableKnown = true
	}
	result.Available5m = riskNumericWindow(availableValues, at, 5*time.Minute, 90*time.Second, 6*time.Minute)
	result.Available10m = riskNumericWindow(availableValues, at, 10*time.Minute, 90*time.Second, 6*time.Minute)
	vmstatValues := oomKill[seriesKey(cluster, instance)]
	result.Vmstat5m = riskNumericWindow(vmstatValues, at, 5*time.Minute, 90*time.Second, 3*time.Minute)
	result.Vmstat10m = riskNumericWindow(vmstatValues, at, 10*time.Minute, 90*time.Second, 3*time.Minute)
	if predicted != nil && finiteNonNegative(*predicted) {
		result.PredictedGrowthBytes = *predicted
		result.PredictedGrowthKnown = true
	}
	return result
}

func riskNumericWindow(values []sample, at time.Time, window, endpointTolerance, maxGap time.Duration) numericWindowStats {
	endAt, ok := riskNearestSampleTime(values, at, endpointTolerance)
	if !ok {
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

func riskNearestSampleTime(values []sample, at time.Time, tolerance time.Duration) (time.Time, bool) {
	best := time.Time{}
	bestDistance := time.Duration(1<<63 - 1)
	for _, value := range values {
		if !finiteNonNegative(value.Value) {
			continue
		}
		distance := value.At.Sub(at)
		if distance < 0 {
			distance = -distance
		}
		if distance <= tolerance && (best.IsZero() || distance < bestDistance) {
			best = value.At
			bestDistance = distance
		}
	}
	return best, !best.IsZero()
}

func finiteRatio(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 1
}

func finiteNonNegative(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0
}

func riskSignalMatches(snapshot riskSignalSnapshot, condition string) (bool, bool) {
	nodeAtLeast := func(threshold float64) (bool, bool) {
		return snapshot.NodeUsageKnown && snapshot.NodeUsageRatio >= threshold, snapshot.NodeUsageKnown
	}
	rising := func(window numericWindowStats) (bool, bool) {
		return window.Complete && window.Delta > 0 && window.Slope > 0, window.Complete
	}
	jobGrowth := func(window numericWindowStats, threshold float64) (bool, bool) {
		return window.Complete && window.Delta >= threshold, window.Complete
	}
	availableDrop := func(window numericWindowStats, threshold float64) (bool, bool) {
		if !window.Complete || window.Start <= 0 {
			return false, window.Complete && window.Start > 0
		}
		dropRatio := (window.Start - window.End) / window.Start
		return dropRatio >= threshold, true
	}
	vmstatIncreased := func(window numericWindowStats) (bool, bool) {
		return window.Complete && window.Delta > 0, window.Complete && window.Delta >= 0
	}
	switch condition {
	case "node_ge_90":
		return nodeAtLeast(0.90)
	case "node_ge_95":
		return nodeAtLeast(0.95)
	case "node_ge_98":
		return nodeAtLeast(0.98)
	case "node_rising_5m":
		return rising(snapshot.NodeUsage5m)
	case "node_rising_10m":
		return rising(snapshot.NodeUsage10m)
	case "job_growth_5m_positive":
		return jobGrowth(snapshot.JobGrowth5m, 0)
	case "job_growth_10m_ge_1gib":
		return jobGrowth(snapshot.JobGrowth10m, float64(1<<30))
	case "job_growth_10m_ge_5gib":
		return jobGrowth(snapshot.JobGrowth10m, 5*float64(1<<30))
	case "available_drop_5m_ge_10pct":
		return availableDrop(snapshot.Available5m, 0.10)
	case "available_drop_10m_ge_10pct":
		return availableDrop(snapshot.Available10m, 0.10)
	case "available_drop_10m_ge_20pct":
		return availableDrop(snapshot.Available10m, 0.20)
	case "vmstat_oom_kill_increased_10m":
		return vmstatIncreased(snapshot.Vmstat10m)
	case "node_ge_95_and_rising_5m":
		a, ak := nodeAtLeast(0.95)
		b, bk := rising(snapshot.NodeUsage5m)
		return a && b, ak && bk
	case "node_ge_95_and_job_growth_10m_ge_1gib":
		a, ak := nodeAtLeast(0.95)
		b, bk := jobGrowth(snapshot.JobGrowth10m, float64(1<<30))
		return a && b, ak && bk
	case "node_ge_90_and_job_growth_10m_ge_5gib":
		a, ak := nodeAtLeast(0.90)
		b, bk := jobGrowth(snapshot.JobGrowth10m, 5*float64(1<<30))
		return a && b, ak && bk
	default:
		return false, false
	}
}

func riskEventFutureOOM(event eventReport, horizon time.Duration) (bool, bool) {
	if event.AlertWithinRecordedRun == nil || !*event.AlertWithinRecordedRun || !event.FinalStateKnown || strings.TrimSpace(event.JobFinalState) == "" {
		return false, false
	}
	if event.JobFinalState == "OUT_OF_MEMORY" && event.OOMTime != nil && event.OOMTime.After(event.AlertTime) {
		return true, !event.OOMTime.After(event.AlertTime.Add(horizon))
	}
	return true, false
}

func buildRiskCriticalCandidateReport(report riskSignalConditionReport, oomJobs []riskOOMJobReport) riskCriticalCandidateReport {
	preWindow := make(map[string]int)
	recall := make(map[string]float64)
	for _, horizon := range []string{"5m", "15m", "30m"} {
		hits := 0
		for _, job := range oomJobs {
			for _, item := range job.Horizons {
				if item.Horizon == horizon && item.SignalKnown[report.Name] && item.SignalHits[report.Name] {
					hits++
				}
			}
		}
		preWindow[horizon] = hits
		recall[horizon] = safeRatioFloat(hits, len(oomJobs))
	}
	return riskCriticalCandidateReport{
		Name: report.Name, Description: report.Description, CandidateSignalHitEvents: report.CandidateSignalHitCount,
		CandidateNonOOMEventHits: report.CandidateNonOOMEventHits, CandidateEventuallyOOMEventHits: report.CandidateEventuallyOOMHits,
		OOMJobsWithSignalAtPreWindow: preWindow, OOMRecallAtPreWindow: recall,
	}
}

func aggregateRiskOOMHorizon(name string, at time.Time, expectedNodes int, snapshots []riskSignalSnapshot) riskOOMHorizonReport {
	result := riskOOMHorizonReport{Horizon: name, ObservationAt: at, ExpectedNodeCount: expectedNodes, MatchedNodeCount: len(snapshots), SignalKnown: make(map[string]bool), SignalHits: make(map[string]bool)}
	if expectedNodes == 0 || len(snapshots) == 0 {
		result.DataStatus = "missing"
	} else if len(snapshots) < expectedNodes {
		result.DataStatus = "partial"
	} else {
		result.DataStatus = "complete"
	}
	var selected *riskSignalSnapshot
	for index := range snapshots {
		item := &snapshots[index]
		if item.NodeUsageKnown && (selected == nil || item.NodeUsageRatio > selected.NodeUsageRatio) {
			selected = item
		}
		if item.NodeUsageKnown {
			result.CompleteNodeCount++
		}
		for _, condition := range riskStratificationConditions {
			hit, known := riskSignalMatches(*item, condition.Name)
			result.SignalKnown[condition.Name] = result.SignalKnown[condition.Name] || known
			result.SignalHits[condition.Name] = result.SignalHits[condition.Name] || (known && hit)
		}
	}
	if selected != nil {
		result.SelectedNode = selected.Node
		result.NodeMemoryUsageRatio = floatPtr(selected.NodeUsageRatio)
	}
	for index := range snapshots {
		item := &snapshots[index]
		result.NodeUsage5mDelta = maxKnownFloatPtr(result.NodeUsage5mDelta, item.NodeUsage5m, func(value numericWindowStats) float64 { return value.Delta })
		result.NodeUsage5mSlope = maxKnownFloatPtr(result.NodeUsage5mSlope, item.NodeUsage5m, func(value numericWindowStats) float64 { return value.Slope })
		result.NodeUsage10mDelta = maxKnownFloatPtr(result.NodeUsage10mDelta, item.NodeUsage10m, func(value numericWindowStats) float64 { return value.Delta })
		result.NodeUsage10mSlope = maxKnownFloatPtr(result.NodeUsage10mSlope, item.NodeUsage10m, func(value numericWindowStats) float64 { return value.Slope })
		if item.JobMemoryKnown {
			result.JobMemoryCurrentBytes = maxPointerValue(result.JobMemoryCurrentBytes, item.JobMemoryCurrent)
		}
		result.JobGrowth5mBytes = maxKnownFloatPtr(result.JobGrowth5mBytes, item.JobGrowth5m, func(value numericWindowStats) float64 { return value.Delta })
		result.JobGrowth10mBytes = maxKnownFloatPtr(result.JobGrowth10mBytes, item.JobGrowth10m, func(value numericWindowStats) float64 { return value.Delta })
		result.JobGrowth20mBytes = maxKnownFloatPtr(result.JobGrowth20mBytes, item.JobGrowth20m, func(value numericWindowStats) float64 { return value.Delta })
		if item.AvailableKnown {
			if result.AvailableBytes == nil || item.AvailableBytes < *result.AvailableBytes {
				result.AvailableBytes = floatPtr(item.AvailableBytes)
			}
		}
		result.AvailableDrop5mBytes = maxKnownFloatPtr(result.AvailableDrop5mBytes, item.Available5m, func(value numericWindowStats) float64 { return value.Start - value.End })
		result.AvailableDrop5mRatio = maxDropRatioPtr(result.AvailableDrop5mRatio, item.Available5m)
		result.AvailableDrop10mBytes = maxKnownFloatPtr(result.AvailableDrop10mBytes, item.Available10m, func(value numericWindowStats) float64 { return value.Start - value.End })
		result.AvailableDrop10mRatio = maxDropRatioPtr(result.AvailableDrop10mRatio, item.Available10m)
		result.VmstatDelta5m = maxKnownFloatPtr(result.VmstatDelta5m, item.Vmstat5m, func(value numericWindowStats) float64 { return value.Delta })
		result.VmstatDelta10m = maxKnownFloatPtr(result.VmstatDelta10m, item.Vmstat10m, func(value numericWindowStats) float64 { return value.Delta })
	}
	return result
}

func maxKnownFloatPtr(target *float64, stats numericWindowStats, value func(numericWindowStats) float64) *float64 {
	if !stats.Complete {
		return target
	}
	current := value(stats)
	if target == nil || current > *target {
		return floatPtr(current)
	}
	return target
}

func maxPointerValue(target *float64, value float64) *float64 {
	if target == nil || value > *target {
		return floatPtr(value)
	}
	return target
}

func maxDropRatioPtr(target *float64, stats numericWindowStats) *float64 {
	if !stats.Complete || stats.Start <= 0 {
		return target
	}
	value := (stats.Start - stats.End) / stats.Start
	if target == nil || value > *target {
		return floatPtr(value)
	}
	return target
}

func floatPtr(value float64) *float64 { return &value }

func summarizeOOMPreWindows(jobs []riskOOMJobReport) []riskOOMHorizonSummary {
	result := make([]riskOOMHorizonSummary, 0, 3)
	for _, name := range []string{"5m", "15m", "30m"} {
		summary := riskOOMHorizonSummary{Horizon: name, OOMJobs: len(jobs), NodeUsageBands: make(map[string]int), SignalCoverage: make(map[string]int), SignalHits: make(map[string]int), SignalUnknown: make(map[string]int)}
		usages := make([]float64, 0, len(jobs))
		for _, job := range jobs {
			for _, horizon := range job.Horizons {
				if horizon.Horizon != name {
					continue
				}
				switch horizon.DataStatus {
				case "complete":
					summary.JobsWithCompleteNodeData++
				case "partial":
					summary.JobsWithPartialNodeData++
				case "missing":
					summary.JobsWithNoNodeData++
				}
				if horizon.NodeMemoryUsageRatio == nil {
					summary.NodeUsageBands["unknown"]++
				} else {
					usage := *horizon.NodeMemoryUsageRatio
					usages = append(usages, usage)
					summary.NodeUsageBands[riskNodeUsageBand(usage)]++
				}
				if horizon.VmstatDelta10m != nil {
					summary.VmstatKnownJobs++
					if *horizon.VmstatDelta10m > 0 {
						summary.VmstatIncreasedJobs++
					}
				}
				for _, condition := range riskStratificationConditions {
					if horizon.SignalKnown[condition.Name] {
						summary.SignalCoverage[condition.Name]++
						if horizon.SignalHits[condition.Name] {
							summary.SignalHits[condition.Name]++
						}
					} else {
						summary.SignalUnknown[condition.Name]++
					}
				}
			}
		}
		if len(usages) > 0 {
			sort.Float64s(usages)
			p50, p90 := percentile(usages, 0.50), percentile(usages, 0.90)
			summary.NodeUsageP50, summary.NodeUsageP90 = &p50, &p90
		}
		summary.JobsWithNodeData = summary.JobsWithCompleteNodeData + summary.JobsWithPartialNodeData
		result = append(result, summary)
	}
	return result
}

func riskNodeUsageBand(value float64) string {
	switch {
	case value < 0.60:
		return "<60%"
	case value < 0.70:
		return "60-70%"
	case value < 0.80:
		return "70-80%"
	case value < 0.90:
		return "80-90%"
	case value < 0.95:
		return "90-95%"
	case value < 0.98:
		return "95-98%"
	default:
		return ">=98%"
	}
}

func estimateRiskNotification(condition string, decisions []notificationDecision, batches []notificationBatch, usage, available, oomKill, cgroupHistory seriesIndex, cgroupSeriesHistory cgroupSeriesIndex, records map[string]jobRecord, start, end time.Time) riskNotificationEstimate {
	critical := make([]notificationDecision, 0)
	predictive := make([]notificationDecision, 0)
	for _, decision := range decisions {
		snapshot := riskSignalSnapshot{
			At: decision.At, Cluster: decision.Cluster, Instance: decision.Instance, Node: decision.Node, JobID: decision.JobID, User: decision.User,
			PredictedGrowthBytes: decision.PredictedGrowthBytes, PredictedGrowthKnown: true,
		}
		values := riskStratificationCgroupValues(cgroupHistory, cgroupSeriesHistory, decision.Cluster, decision.Instance, decision.User, decision.JobID)
		snapshot = buildRiskSignalSnapshot(decision.Cluster, decision.Instance, decision.Node, decision.JobID, decision.User, decision.At, &decision.PredictedGrowthBytes, usage, available, oomKill, values)
		hit, known := riskSignalMatches(snapshot, condition)
		if known && hit {
			critical = append(critical, decision)
		} else {
			predictive = append(predictive, decision)
		}
	}
	criticalBatches := riskNotificationBatchCount(critical)
	predictiveBatches := riskNotificationBatchCount(predictive)
	currentBatches := len(batches)
	criticalNonOOM := filterRiskNotificationNonOOM(critical, records, start, end)
	criticalOOMJobs := riskNotificationOOMJobsWithReminder(critical, records, start, end)
	knownOOMJobs := riskStratificationOOMRecords(records, start, end)
	return riskNotificationEstimate{
		Condition: condition, CurrentCandidateNotificationDecisions: len(decisions), CurrentCandidateMessageBatches: currentBatches,
		CriticalNotificationDecisions: len(critical), CriticalImmediateMessageBatches: criticalBatches,
		CriticalNonOOMNotificationDecisions: len(criticalNonOOM), CriticalNonOOMMessageBatches: riskNotificationBatchCount(criticalNonOOM),
		PredictiveWarningDecisions: len(predictive), PredictiveWarningMessageBatches: predictiveBatches,
		CriticalOOMJobsWithPreOOMNotification: len(criticalOOMJobs), CriticalOOMJobsWithoutPreOOMNotification: len(knownOOMJobs) - len(criticalOOMJobs),
		TotalIfOnlyCriticalImmediate: criticalBatches, TotalIfPredictiveRetainsCurrentSemantics: currentBatches,
	}
}

func riskNotificationBatchCount(decisions []notificationDecision) int {
	keys := make(map[string]struct{})
	for _, decision := range decisions {
		keys[notificationBatchKey(decision.Cluster, decision.User, decision.At)] = struct{}{}
	}
	return len(keys)
}

func filterRiskNotificationNonOOM(decisions []notificationDecision, records map[string]jobRecord, start, end time.Time) []notificationDecision {
	result := make([]notificationDecision, 0)
	for _, decision := range decisions {
		record, ok := records[jobIdentity(decision.Cluster, decision.JobID)]
		if !ok || record.End.Before(start) || !record.End.Before(end) || !strings.EqualFold(strings.TrimSpace(record.FinalState), "OUT_OF_MEMORY") {
			result = append(result, decision)
		}
	}
	return result
}

func riskNotificationOOMJobsWithReminder(decisions []notificationDecision, records map[string]jobRecord, start, end time.Time) map[string]struct{} {
	result := make(map[string]struct{})
	for _, decision := range decisions {
		record, ok := records[jobIdentity(decision.Cluster, decision.JobID)]
		if !ok || record.End.Before(start) || !record.End.Before(end) || !strings.EqualFold(strings.TrimSpace(record.FinalState), "OUT_OF_MEMORY") || !decision.At.Before(record.End) {
			continue
		}
		result[jobIdentity(decision.Cluster, decision.JobID)] = struct{}{}
	}
	return result
}
