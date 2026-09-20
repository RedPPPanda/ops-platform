package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	groundTruthNodePressure90 = 0.90
	groundTruthNodePressure95 = 0.95
	groundTruthNodeDrop10pp   = 0.10
)

// analyzeOOMGroundTruth is intentionally conservative.  A Slurm
// OUT_OF_MEMORY row is not, by itself, a node-wide OOM fact.  A job is called
// probable_node_memory_exhaustion only when a concrete node has a temporally
// aligned, strong node signal (or the equivalent complete pressure/release
// and independent corroboration).  Low node pressure without node evidence is
// classified as probable_job_or_cgroup_oom.  Anything that cannot be safely
// localized or time-aligned remains ambiguous.
func analyzeOOMGroundTruth(records []jobRecord, usage, oomCounter, cgroupHistory seriesIndex, cgroupSeriesHistory cgroupSeriesIndex, incidents []nodeOOMIncident, rules map[string]ruleReport, start, end time.Time) oomGroundTruthReport {
	result := oomGroundTruthReport{
		AnalysisWindow:       start.UTC().Format(time.RFC3339) + " to " + end.UTC().Format(time.RFC3339),
		ReadOnly:             true,
		ClassCounts:          map[string]int{},
		ClassCountsByCluster: map[string]map[string]int{},
		Definitions: map[string]string{
			"probable_node_memory_exhaustion": "至少一个可明确定位的节点存在与 Slurm OOM 时间相近的强节点证据：现有 vmstat_oom_kill 增量关联的完整高压/释放 incident，或完整的 >=95% 节点压力、>=10 个百分点释放并有 vmstat/cgroup 独立佐证。该分类是概率性节点归因，不等同于 kernel 日志级确证。",
			"probable_job_or_cgroup_oom":      "所有可可靠定位的节点在 OOM 前 10 分钟峰值均低于 90%，且没有相近 vmstat 节点增量或节点释放证据；ReqMem/平台内存字段只作为辅助上下文，不作为节点 OOM 判据。",
			"ambiguous":                       "节点映射、时间窗口、采样完整性或多节点归因不足，无法可靠区分节点级耗尽与 Job/cgroup 级 OOM。",
		},
		TimeSemantics: map[string]string{
			"oom_time":                    "job_histories.end_observed_at",
			"oom_time_exact":              "false；这是 Slurm accounting 终态被平台观察到的时间，不是 kernel OOM kill 的精确时间。",
			"node_metric_alignment":       "node_ext_node_memory_usage_ratio 及 node_ext_node_vmstat_oom_kill 采用 Prometheus 1 分钟回放样本，端点按现有回放容差对齐。",
			"post_release_interpretation": "OOM 后节点使用率/Job cgroup 下降是辅助证据；不能单独证明某一个 Job 触发了 kernel OOM。",
		},
		DataSources: map[string]string{
			"slurm_fact":       "job_histories.final_state=OUT_OF_MEMORY",
			"node_usage":       "node_ext_node_memory_usage_ratio，即 exporter 已提供的节点实际使用率",
			"node_oom_counter": "node_ext_node_vmstat_oom_kill，节点级辅助计数器，不做单 Job 归因",
			"job_memory":       "node_ext_slurm_job_cgroup_memory_current_bytes，按 cluster/instance/user/JobID（array 保留 array_display_id）关联",
			"job_memory_limit": "当前回放数据没有可靠的 cgroup memory.limit_bytes；job.memory_limit_set/allocated_memory_bytes 是平台归一化辅助字段",
			"kernel_logs":      "当前回放链路没有 exporter/journald/dmesg 的可持久化 Job 级 OOM kill 事件，因此不声称有精确 kernel 时间",
		},
		MetadataCoverage: oomGroundTruthMetadataCoverage{
			CgroupHardLimitBytesAvailable: false,
			AllocTRESAvailable:            false,
		},
	}

	oomRecords := make([]jobRecord, 0, len(records))
	for _, record := range records {
		if !strings.EqualFold(strings.TrimSpace(record.FinalState), "OUT_OF_MEMORY") || record.End.Before(start) || !record.End.Before(end) {
			continue
		}
		oomRecords = append(oomRecords, record)
	}
	sort.Slice(oomRecords, func(i, j int) bool {
		if !oomRecords[i].End.Equal(oomRecords[j].End) {
			return oomRecords[i].End.Before(oomRecords[j].End)
		}
		return oomRecords[i].JobID < oomRecords[j].JobID
	})
	result.Population = len(oomRecords)

	jobs := make([]oomGroundTruthJob, 0, len(oomRecords))
	for _, record := range oomRecords {
		item := buildOOMGroundTruthJob(record, usage, oomCounter, cgroupHistory, cgroupSeriesHistory, incidents, rules)
		jobs = append(jobs, item)
		result.ClassCounts[item.Classification]++
		if result.ClassCountsByCluster[item.Cluster] == nil {
			result.ClassCountsByCluster[item.Cluster] = map[string]int{}
		}
		result.ClassCountsByCluster[item.Cluster][item.Classification]++
		updateOOMGroundTruthSummary(&result, item)
		if item.ReqMem != "" {
			result.MetadataCoverage.ReqMemPresent++
		}
		if item.MemoryLimitSet != nil {
			result.MetadataCoverage.MemoryLimitSetKnown++
			if *item.MemoryLimitSet {
				result.MetadataCoverage.MemoryLimitSetTrue++
			} else {
				result.MetadataCoverage.MemoryLimitSetFalse++
			}
		}
		if item.AllocatedMemoryBytes != nil {
			result.MetadataCoverage.AllocatedMemoryBytesPresent++
		}
		if item.JobMemoryBytes != nil {
			result.MetadataCoverage.JobMemoryBytesPresent++
		}
		if item.AtMinus5MaxRatio != nil && *item.AtMinus5MaxRatio < 0.60 {
			result.LowAtMinus5Jobs = append(result.LowAtMinus5Jobs, lowPressureGroundTruthJob(item))
		}
	}
	result.Jobs = jobs
	result.RuleComparisons = compareRulesToOOMGroundTruth(rules, jobs)
	return result
}

func buildOOMGroundTruthJob(record jobRecord, usage, oomCounter, cgroupHistory seriesIndex, cgroupSeriesHistory cgroupSeriesIndex, incidents []nodeOOMIncident, rules map[string]ruleReport) oomGroundTruthJob {
	item := oomGroundTruthJob{
		Cluster:                 record.Cluster,
		JobID:                   record.JobID,
		User:                    record.User,
		OOMTime:                 record.End,
		OOMTimeSource:           "job_histories.end_observed_at",
		OOMTimeExact:            false,
		FinalState:              strings.ToUpper(strings.TrimSpace(record.FinalState)),
		Nodes:                   expandNodeList(record.NodesSpec),
		ReqMem:                  strings.TrimSpace(record.ReqMem),
		MemoryLimitSet:          cloneBool(record.MemoryLimitSet),
		AllocatedMemoryBytes:    cloneFloat64(record.AllocatedMemoryBytes),
		JobMemoryBytes:          cloneFloat64(record.JobMemoryBytes),
		RuleAlertTimes:          map[string]*time.Time{},
		AtMinus5AllNodesKnown:   true,
		Pre10mAllNodesComplete:  true,
		Post30mAllNodesComplete: true,
	}
	if !record.Start.IsZero() {
		item.StartTime = timePtr(record.Start)
	}
	if !record.End.IsZero() {
		item.EndTime = timePtr(record.End)
	}
	if len(item.Nodes) == 0 {
		item.NodeMappingComplete = false
		item.NodeMappingReason = "job history has no node list"
		item.AtMinus5AllNodesKnown = false
		item.Pre10mAllNodesComplete = false
		item.Post30mAllNodesComplete = false
	} else {
		for _, node := range item.Nodes {
			evidence := buildOOMGroundTruthNodeEvidence(record, node, usage, oomCounter, cgroupHistory, cgroupSeriesHistory, incidents)
			item.NodeEvidence = append(item.NodeEvidence, evidence)
			if evidence.MappingStatus != "unique" {
				item.NodeMappingComplete = false
				item.AtMinus5AllNodesKnown = false
				item.Pre10mAllNodesComplete = false
				item.Post30mAllNodesComplete = false
				if item.NodeMappingReason == "" {
					item.NodeMappingReason = fmt.Sprintf("node %s mapping is %s", node, evidence.MappingStatus)
				}
			} else {
				if evidence.AtMinus5Ratio == nil {
					item.AtMinus5AllNodesKnown = false
				}
				if !evidence.Pre10mWindowComplete {
					item.Pre10mAllNodesComplete = false
				}
				if !evidence.Post30mWindowComplete {
					item.Post30mAllNodesComplete = false
				}
			}
			if evidence.NearAnyNodeIncident {
				item.NearAnyNodeIncidentCount++
			}
			if evidence.NearStrongNodeIncident {
				item.NearStrongNodeIncidentCount++
			}
		}
		if item.NodeMappingReason == "" {
			item.NodeMappingComplete = true
			item.NodeMappingReason = "each requested node maps to exactly one exporter instance"
		}
	}
	if item.AtMinus5AllNodesKnown {
		var maximum float64
		for index, evidence := range item.NodeEvidence {
			if evidence.AtMinus5Ratio == nil {
				item.AtMinus5AllNodesKnown = false
				break
			}
			if index == 0 || *evidence.AtMinus5Ratio > maximum {
				maximum = *evidence.AtMinus5Ratio
			}
		}
		if item.AtMinus5AllNodesKnown && len(item.NodeEvidence) > 0 {
			item.AtMinus5MaxRatio = nodeOOMFloatPtr(maximum)
		}
	}
	item.Classification, item.ClassificationReason = classifyOOMGroundTruthJob(item)
	for ruleName, report := range rules {
		if alertAt, ok := earliestGroundTruthRuleAlert(report.Events, item.Cluster, item.JobID, item.OOMTime); ok {
			item.RuleAlertTimes[ruleName] = timePtr(alertAt)
		}
	}
	if len(item.RuleAlertTimes) == 0 {
		item.RuleAlertTimes = nil
	}
	return item
}

func buildOOMGroundTruthNodeEvidence(record jobRecord, node string, usage, oomCounter, cgroupHistory seriesIndex, cgroupSeriesHistory cgroupSeriesIndex, incidents []nodeOOMIncident) oomGroundTruthNodeEvidence {
	node = strings.Trim(strings.TrimSpace(node), `"`)
	instances := groundTruthNodeInstances(record.Cluster, node, usage, oomCounter, cgroupSeriesHistory, incidents)
	item := oomGroundTruthNodeEvidence{Node: node, Instances: instances, MappingStatus: "missing"}
	if len(instances) == 0 {
		item.Evidence = []string{"没有找到对应 exporter instance；不能评价节点压力或节点级 OOM counter"}
		return item
	}
	if len(instances) > 1 {
		item.MappingStatus = "ambiguous"
		item.Evidence = []string{"同一节点对应多个 instance，不能任意选择一个进行 OOM 归因"}
		return item
	}
	item.MappingStatus = "unique"
	item.Instance = instances[0]
	usageValues := usage[seriesKey(record.Cluster, item.Instance)]
	preStart := record.End.Add(-10 * time.Minute)
	if value, ok := valueNear(usageValues, record.End.Add(-5*time.Minute), 90*time.Second); ok && finiteRatio(value) {
		item.AtMinus5Ratio = nodeOOMFloatPtr(value)
	}
	if value, ok := valueNear(usageValues, record.End, 90*time.Second); ok && finiteRatio(value) {
		item.AtOOMRatio = nodeOOMFloatPtr(value)
	}
	if value, ok := windowMax(usageValues, preStart, record.End); ok && finiteRatio(value) {
		item.Pre10mWindowComplete = true
		item.Pre10mPeakRatio = nodeOOMFloatPtr(value)
		item.NodePrePeakGE90 = value >= groundTruthNodePressure90
		item.NodePrePeakGE95 = value >= groundTruthNodePressure95
	}
	post10End := record.End.Add(10 * time.Minute)
	post30End := record.End.Add(30 * time.Minute)
	post60End := record.End.Add(60 * time.Minute)
	if value, ok := windowMax(usageValues, record.End, post10End); ok && finiteRatio(value) {
		item.Post10mWindowComplete = true
		item.Post10mMaxRatio = nodeOOMFloatPtr(value)
	}
	if value, ok := windowMax(usageValues, record.End, post30End); ok && finiteRatio(value) {
		item.Post30mWindowComplete = true
		item.Post30mMaxRatio = nodeOOMFloatPtr(value)
	}
	if value, ok := windowMax(usageValues, record.End, post60End); ok && finiteRatio(value) {
		item.Post60mWindowComplete = true
		item.Post60mMaxRatio = nodeOOMFloatPtr(value)
	}
	if item.Pre10mWindowComplete && item.Post30mWindowComplete {
		if value, ok := windowMinWithQuality(usageValues, record.End, post30End, 90*time.Second, 3*time.Minute); ok && finiteRatio(value) {
			item.Post30mMinRatio = nodeOOMFloatPtr(value)
			drop := *item.Pre10mPeakRatio - value
			item.NodeDropRatio = nodeOOMFloatPtr(drop)
			item.NodeDropGE10pp = drop >= groundTruthNodeDrop10pp
		}
	}

	counterValues := oomCounter[seriesKey(record.Cluster, item.Instance)]
	item.VmstatBefore, item.VmstatAfter, item.VmstatDelta, item.VmstatBracketKnown = groundTruthCounterBracket(counterValues, record.End)
	item.VmstatIncreasedNearOOM = positiveCounterIncrement(counterValues, record.End.Add(-5*time.Minute), record.End.Add(5*time.Minute)) || item.VmstatBracketKnown && item.VmstatDelta != nil && *item.VmstatDelta > 0

	cgroupValues, available := groundTruthCgroupValues(cgroupHistory, cgroupSeriesHistory, record.Cluster, item.Instance, record.User, record.JobID)
	item.CgroupSeriesAvailable = available
	if available {
		if value, ok := valueNear(cgroupValues, record.End, 4*time.Minute); ok && finiteNonNegative(value) {
			item.CgroupMemoryBeforeBytes = nodeOOMFloatPtr(value)
		}
		if !post30End.After(record.End) {
			if value, ok := windowMinWithQuality(cgroupValues, record.End, post30End, 4*time.Minute, 6*time.Minute); ok && finiteNonNegative(value) {
				item.CgroupMemoryPost30mMinBytes = nodeOOMFloatPtr(value)
				item.CgroupWindowComplete = true
				if item.CgroupMemoryBeforeBytes != nil {
					drop := *item.CgroupMemoryBeforeBytes - value
					item.CgroupMemoryDropBytes = nodeOOMFloatPtr(drop)
					if *item.CgroupMemoryBeforeBytes > 0 {
						ratio := drop / *item.CgroupMemoryBeforeBytes
						item.CgroupMemoryDropRatio = nodeOOMFloatPtr(ratio)
						item.CgroupDropEvidence = ratio >= 0.10
					}
				}
			}
		}
	}

	item.NearAnyNodeIncident, item.NearStrongNodeIncident, item.NearestIncidentTime = groundTruthIncidentMatch(incidents, record.Cluster, item.Instance, item.Node, record.End)
	if item.NearestIncidentTime != nil {
		delta := item.NearestIncidentTime.Sub(record.End).Seconds()
		item.NearestIncidentDeltaSeconds = &delta
	}
	item.JobEndedAtOOMAnchor = !record.End.IsZero()
	item.Evidence = groundTruthNodeEvidenceLabels(item)
	return item
}

func classifyOOMGroundTruthJob(item oomGroundTruthJob) (string, string) {
	if len(item.NodeEvidence) == 0 {
		return "ambiguous", "没有可用的 Job 节点列表或节点证据"
	}
	var strongNode bool
	var uncertainNode bool
	var highPressure bool
	var vmstatIncrease bool
	for _, evidence := range item.NodeEvidence {
		if evidence.MappingStatus != "unique" {
			uncertainNode = true
			continue
		}
		if evidence.NearStrongNodeIncident || evidence.Pre10mWindowComplete && evidence.Post30mWindowComplete && evidence.NodePrePeakGE95 && evidence.NodeDropGE10pp && (evidence.VmstatIncreasedNearOOM || evidence.CgroupDropEvidence) {
			strongNode = true
		}
		if evidence.NodePrePeakGE90 || evidence.VmstatIncreasedNearOOM || evidence.NodeDropGE10pp {
			highPressure = true
		}
		if evidence.VmstatIncreasedNearOOM {
			vmstatIncrease = true
		}
		if !evidence.Pre10mWindowComplete || !evidence.Post30mWindowComplete || !evidence.VmstatBracketKnown {
			uncertainNode = true
		}
	}
	if strongNode {
		if item.NearStrongNodeIncidentCount > 0 {
			return "probable_node_memory_exhaustion", "至少一个具体节点存在与 Slurm accounting 终态相差 -5m/+30m 内的强 node incident（vmstat 增量 + 高压窗口 + >=10pp 释放）"
		}
		return "probable_node_memory_exhaustion", "至少一个具体节点满足完整 >=95% 压力、>=10pp 释放并有 vmstat 或 Job cgroup 独立佐证"
	}
	if uncertainNode {
		return "ambiguous", "节点映射、10m/30m 窗口或 vmstat 时间边界不完整；不能把缺失当作无节点 OOM 证据"
	}
	if !highPressure && !vmstatIncrease {
		return "probable_job_or_cgroup_oom", "所有节点 OOM 前 10m 峰值低于 90%，且未观察到相近节点 vmstat 增量或节点释放证据"
	}
	return "ambiguous", "存在节点高压、vmstat 或释放信号，但缺少足够独立且时间对齐的强节点证据"
}

func groundTruthNodeEvidenceLabels(item oomGroundTruthNodeEvidence) []string {
	labels := make([]string, 0, 8)
	if item.AtMinus5Ratio != nil && *item.AtMinus5Ratio < 0.60 {
		labels = append(labels, "OOM-5m 节点使用率低于 60%")
	}
	if item.NodePrePeakGE90 {
		labels = append(labels, "OOM 前 10m 节点峰值 >=90%")
	}
	if item.NodePrePeakGE95 {
		labels = append(labels, "OOM 前 10m 节点峰值 >=95%")
	}
	if item.NodeDropGE10pp {
		labels = append(labels, "OOM 后 30m 节点使用率下降 >=10 个百分点")
	}
	if item.VmstatIncreasedNearOOM {
		labels = append(labels, "OOM 附近 vmstat_oom_kill 增加")
	}
	if item.CgroupDropEvidence {
		labels = append(labels, "该 Job cgroup 在 OOM 附近下降 >=10%")
	}
	if item.NearStrongNodeIncident {
		labels = append(labels, "关联到强 node incident")
	}
	if len(labels) == 0 {
		labels = append(labels, "未观察到足够的节点级独立证据")
	}
	return labels
}

func updateOOMGroundTruthSummary(result *oomGroundTruthReport, item oomGroundTruthJob) {
	if item.NodeMappingComplete {
		result.EvidenceSummary.NodeMappingComplete++
	} else {
		result.EvidenceSummary.NodeMappingPartialOrAmbiguous++
	}
	if item.Pre10mAllNodesComplete {
		result.EvidenceSummary.Pre10mWindowComplete++
	}
	if item.Post30mAllNodesComplete {
		result.EvidenceSummary.Post30mWindowComplete++
	}
	var hasHighPrePeak, hasHighPrePeak95, hasDrop, hasCgroupDrop, hasVmstat, hasNearAny, hasNearStrong, hasCgroupSeries bool
	allVmstatBracketsKnown := item.NodeMappingComplete && len(item.NodeEvidence) > 0
	for _, evidence := range item.NodeEvidence {
		if evidence.NodePrePeakGE90 {
			hasHighPrePeak = true
		}
		if evidence.NodePrePeakGE95 {
			hasHighPrePeak95 = true
		}
		if evidence.NodeDropGE10pp {
			hasDrop = true
		}
		if evidence.CgroupSeriesAvailable {
			hasCgroupSeries = true
		}
		if evidence.CgroupDropEvidence {
			hasCgroupDrop = true
		}
		if !evidence.VmstatBracketKnown {
			allVmstatBracketsKnown = false
		}
		if evidence.VmstatIncreasedNearOOM {
			hasVmstat = true
		}
		if evidence.NearAnyNodeIncident {
			hasNearAny = true
		}
		if evidence.NearStrongNodeIncident {
			hasNearStrong = true
		}
	}
	if hasHighPrePeak {
		result.EvidenceSummary.NodePrePeakGE90++
	}
	if hasHighPrePeak95 {
		result.EvidenceSummary.NodePrePeakGE95++
	}
	if allVmstatBracketsKnown {
		result.EvidenceSummary.VmstatBracketKnown++
	}
	if hasCgroupSeries {
		result.EvidenceSummary.CgroupSeriesAvailable++
	}
	if hasDrop {
		result.EvidenceSummary.NodeDropGE10pp++
	}
	if hasCgroupDrop {
		result.EvidenceSummary.CgroupDropGE10Percent++
	}
	if hasVmstat {
		result.EvidenceSummary.VmstatIncreasedNearOOM++
	}
	if hasNearAny {
		result.EvidenceSummary.NearAnyNodeIncident++
	}
	if hasNearStrong {
		result.EvidenceSummary.NearStrongNodeIncident++
	}
	if item.AtMinus5MaxRatio != nil && *item.AtMinus5MaxRatio < 0.60 {
		result.EvidenceSummary.OOMMinus5Below60++
		if hasHighPrePeak {
			result.EvidenceSummary.OOMMinus5Below60WithHighPrePeak++
		}
		if hasVmstat {
			result.EvidenceSummary.OOMMinus5Below60WithVmstat++
		}
	}
}

func lowPressureGroundTruthJob(item oomGroundTruthJob) oomGroundTruthLowPressureJob {
	var prePeak *float64
	var vmstat, nearStrong, cgroupDrop bool
	for _, evidence := range item.NodeEvidence {
		if evidence.Pre10mPeakRatio != nil && (prePeak == nil || *evidence.Pre10mPeakRatio > *prePeak) {
			prePeak = cloneFloat64(evidence.Pre10mPeakRatio)
		}
		vmstat = vmstat || evidence.VmstatIncreasedNearOOM
		nearStrong = nearStrong || evidence.NearStrongNodeIncident
		cgroupDrop = cgroupDrop || evidence.CgroupDropEvidence
	}
	return oomGroundTruthLowPressureJob{
		Cluster: item.Cluster, JobID: item.JobID, User: item.User, OOMTime: item.OOMTime, Nodes: item.Nodes,
		AtMinus5MaxRatio: cloneFloat64(item.AtMinus5MaxRatio), Pre10mPeakMaxRatio: prePeak,
		Classification: item.Classification, ReqMem: item.ReqMem, MemoryLimitSet: cloneBool(item.MemoryLimitSet),
		AllocatedMemoryBytes: cloneFloat64(item.AllocatedMemoryBytes), NodeMappingComplete: item.NodeMappingComplete,
		VmstatIncreasedNearOOM: vmstat, NearStrongNodeIncident: nearStrong, CgroupDropEvidence: cgroupDrop,
		FinalState: item.FinalState, Evidence: item.ClassificationReason,
	}
}

func compareRulesToOOMGroundTruth(rules map[string]ruleReport, jobs []oomGroundTruthJob) []oomGroundTruthRuleComparison {
	groundKeys := make(map[string]struct{})
	for _, job := range jobs {
		if job.Classification == "probable_node_memory_exhaustion" {
			groundKeys[jobIdentity(job.Cluster, job.JobID)] = struct{}{}
		}
	}
	result := make([]oomGroundTruthRuleComparison, 0, len(rules))
	for ruleName, report := range rules {
		item := oomGroundTruthRuleComparison{Rule: ruleName, RiskJobIDs: report.UniqueRiskJobs, TheoreticalNotifications: report.TheoreticalNotifications, NotificationBatches: report.NotificationBatches, NodeGroundTruthJobs: len(groundKeys), SlurmOOMJobs: len(jobs)}
		riskKeys := make(map[string]struct{}, len(report.JobSummaries))
		for _, summary := range report.JobSummaries {
			riskKeys[jobIdentity(summary.Cluster, summary.JobID)] = struct{}{}
		}
		for key := range groundKeys {
			if _, ok := riskKeys[key]; ok {
				item.NodeGroundTruthJobsInRiskSet++
			}
		}
		captured := make(map[string]time.Time)
		slurmCaptured := make(map[string]time.Time)
		for _, job := range jobs {
			key := jobIdentity(job.Cluster, job.JobID)
			if alertAt, ok := earliestGroundTruthRuleAlert(report.Events, job.Cluster, job.JobID, job.OOMTime); ok {
				if job.Classification == "probable_node_memory_exhaustion" {
					captured[key] = alertAt
				}
				slurmCaptured[key] = alertAt
			}
		}
		item.NodeGroundTruthJobsCaptured = len(captured)
		item.SlurmOOMJobsCaptured = len(slurmCaptured)
		item.NodeGroundTruthNotificationDecisions = countGroundTruthNotificationDecisions(report.Notifications, groundKeys)
		item.NodeGroundTruthNotificationBatches = countGroundTruthNotificationBatches(report.NotificationBatchList, groundKeys)
		if item.NodeGroundTruthJobs > 0 {
			item.NodeGroundTruthRecall = float64(item.NodeGroundTruthJobsCaptured) / float64(item.NodeGroundTruthJobs)
		}
		if item.RiskJobIDs > 0 {
			item.NodeGroundTruthPrecisionAmongRiskJobs = float64(item.NodeGroundTruthJobsInRiskSet) / float64(item.RiskJobIDs)
		}
		if item.NotificationBatches > 0 {
			item.NodeGroundTruthNotificationShare = float64(item.NodeGroundTruthNotificationBatches) / float64(item.NotificationBatches)
		}
		if item.SlurmOOMJobs > 0 {
			item.SlurmOOMRecall = float64(item.SlurmOOMJobsCaptured) / float64(item.SlurmOOMJobs)
		}
		result = append(result, item)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Rule < result[j].Rule })
	return result
}

func earliestGroundTruthRuleAlert(events []eventReport, cluster, jobID string, oomTime time.Time) (time.Time, bool) {
	var result time.Time
	found := false
	for _, event := range events {
		if event.Cluster != cluster || event.JobID != jobID || !event.AlertTime.Before(oomTime) {
			continue
		}
		if event.AlertWithinRecordedRun == nil || !*event.AlertWithinRecordedRun {
			continue
		}
		if !found || event.AlertTime.Before(result) {
			result = event.AlertTime
			found = true
		}
	}
	return result, found
}

func countGroundTruthNotificationBatches(batches []notificationBatch, groundKeys map[string]struct{}) int {
	count := 0
	for _, batch := range batches {
		for _, jobID := range batch.JobIDs {
			if _, ok := groundKeys[jobIdentity(batch.Cluster, jobID)]; ok {
				count++
				break
			}
		}
	}
	return count
}

func countGroundTruthNotificationDecisions(decisions []notificationDecision, groundKeys map[string]struct{}) int {
	count := 0
	for _, decision := range decisions {
		if _, ok := groundKeys[jobIdentity(decision.Cluster, decision.JobID)]; ok {
			count++
		}
	}
	return count
}

func cloneBool(value *bool) *bool {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func groundTruthNodeInstances(cluster, node string, usage, oomCounter seriesIndex, cgroupSeriesHistory cgroupSeriesIndex, incidents []nodeOOMIncident) []string {
	set := map[string]struct{}{}
	add := func(instance string) {
		instance = strings.TrimSpace(instance)
		if instance != "" && nodeNameFromInstance(instance) == node {
			set[instance] = struct{}{}
		}
	}
	for key := range usage {
		parts := strings.SplitN(key, "\x00", 2)
		if len(parts) == 2 && parts[0] == cluster {
			add(parts[1])
		}
	}
	for key := range oomCounter {
		parts := strings.SplitN(key, "\x00", 2)
		if len(parts) == 2 && parts[0] == cluster {
			add(parts[1])
		}
	}
	for key, seriesList := range cgroupSeriesHistory {
		parts := strings.SplitN(key, "\x00", 3)
		if len(parts) != 3 || parts[0] != cluster {
			continue
		}
		for _, series := range seriesList {
			add(series.Instance)
		}
	}
	for _, incident := range incidents {
		if incident.Cluster == cluster && incident.Node == node {
			add(incident.Instance)
		}
	}
	result := make([]string, 0, len(set))
	for instance := range set {
		result = append(result, instance)
	}
	sort.Strings(result)
	return result
}

func groundTruthCounterBracket(values []sample, at time.Time) (before, after, delta *float64, known bool) {
	beforeValue, beforeOK := valueNear(values, at.Add(-10*time.Minute), 90*time.Second)
	afterValue, afterOK := valueNear(values, at.Add(10*time.Minute), 90*time.Second)
	if !beforeOK || !afterOK || math.IsNaN(beforeValue) || math.IsInf(beforeValue, 0) || math.IsNaN(afterValue) || math.IsInf(afterValue, 0) {
		return nil, nil, nil, false
	}
	difference := afterValue - beforeValue
	return nodeOOMFloatPtr(beforeValue), nodeOOMFloatPtr(afterValue), nodeOOMFloatPtr(difference), true
}

func positiveCounterIncrement(values []sample, start, end time.Time) bool {
	if len(values) < 2 {
		return false
	}
	for index := 1; index < len(values); index++ {
		previous, current := values[index-1], values[index]
		if current.At.Before(start) || current.At.After(end) || current.Value < previous.Value {
			continue
		}
		if current.Value-previous.Value > 0 {
			return true
		}
	}
	return false
}

func groundTruthCgroupValues(history seriesIndex, detailed cgroupSeriesIndex, cluster, instance, user, displayedJobID string) ([]sample, bool) {
	matched := make([][]sample, 0)
	for _, series := range detailed[replayMetricKey(cluster, instance, user)] {
		seriesDisplayed := strings.TrimSpace(series.ArrayDisplayID)
		if seriesDisplayed == "" {
			seriesDisplayed = strings.TrimSpace(series.InternalJobID)
		}
		if series.User == user && (seriesDisplayed == displayedJobID || strings.TrimSpace(series.InternalJobID) == displayedJobID || strings.TrimSpace(series.ArrayDisplayID) == displayedJobID) {
			matched = append(matched, series.Values)
		}
	}
	if len(matched) == 0 {
		for _, key := range []string{
			replayMetricKey(cluster, instance, displayedJobID, user),
		} {
			if values := history[key]; len(values) > 0 {
				return values, true
			}
		}
		return nil, false
	}
	byTimestamp := map[int64]sample{}
	for _, values := range matched {
		for _, value := range values {
			if !finiteNonNegative(value.Value) {
				continue
			}
			stamp := value.At.UnixNano()
			if previous, ok := byTimestamp[stamp]; !ok || value.Value > previous.Value {
				byTimestamp[stamp] = value
			}
		}
	}
	result := make([]sample, 0, len(byTimestamp))
	for _, value := range byTimestamp {
		result = append(result, value)
	}
	sort.Slice(result, func(i, j int) bool { return result[i].At.Before(result[j].At) })
	return result, len(result) > 0
}

func groundTruthIncidentMatch(incidents []nodeOOMIncident, cluster, instance, node string, oomTime time.Time) (any, strong bool, nearest *time.Time) {
	nearestDistance := time.Duration(1<<63 - 1)
	for _, incident := range incidents {
		if incident.Cluster != cluster || incident.Instance != instance {
			continue
		}
		delta := incident.At.Sub(oomTime)
		if delta < -5*time.Minute || delta > 30*time.Minute {
			continue
		}
		any = true
		if incident.StrongNodeEvidence {
			strong = true
		}
		distance := absDuration(delta)
		if distance < nearestDistance {
			nearestDistance = distance
			nearest = timePtr(incident.At)
		}
	}
	return any, strong, nearest
}
