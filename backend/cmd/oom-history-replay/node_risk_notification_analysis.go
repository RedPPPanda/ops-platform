package main

import (
	"sort"
	"strings"
	"time"
)

// nodeRiskNotificationAnalysisReport is deliberately offline-only.  It keeps
// the node-risk detector unchanged and evaluates only how a D2 incident would
// be classified and presented to users.  It never reads or writes production
// State/Notification records and never calls a sender.
type nodeRiskNotificationAnalysisReport struct {
	AnalysisWindow         string                           `json:"analysis_window"`
	ReadOnly               bool                             `json:"read_only"`
	Lifecycle              string                           `json:"lifecycle"`
	CrossNodeWindowMinutes int                              `json:"cross_node_window_minutes"`
	RuleVariants           []nodeRiskNotificationRuleReport `json:"rule_variants"`
	Definitions            map[string]string                `json:"definitions"`
}

type nodeRiskNotificationRuleReport struct {
	Name                    string                               `json:"name"`
	Description             string                               `json:"description"`
	CandidateRiskPointCount int                                  `json:"candidate_risk_point_count"`
	D2IncidentCount         int                                  `json:"d2_incident_count"`
	CriticalCandidates      []nodeRiskCriticalCandidateReport    `json:"critical_candidates"`
	Strategies              []nodeRiskNotificationStrategyReport `json:"strategies"`
}

type nodeRiskCriticalCandidateReport struct {
	Name                                        string  `json:"name"`
	Description                                 string  `json:"description"`
	CriticalRiskPointCount                      int     `json:"critical_risk_point_count"`
	CriticalIncidentCount                       int     `json:"critical_incident_count"`
	ProbableNodeOOMJobs                         int     `json:"probable_node_memory_exhaustion_jobs"`
	ProbableNodeOOMJobsWithCriticalBeforeOOM    int     `json:"probable_node_oom_jobs_with_critical_before_oom"`
	ProbableNodeOOMJobsWithoutCriticalBeforeOOM int     `json:"probable_node_oom_jobs_without_critical_before_oom"`
	CriticalCoverageRate                        float64 `json:"critical_coverage_rate"`
}

type nodeRiskNotificationStrategyReport struct {
	RuleVariant                                    string   `json:"rule_variant"`
	CriticalCandidate                              string   `json:"critical_candidate"`
	Strategy                                       string   `json:"strategy"`
	Description                                    string   `json:"description"`
	RawUserEventCount                              int      `json:"raw_user_event_count"`
	TotalUserMessages                              int      `json:"total_user_messages"`
	PredictiveMessages                             int      `json:"predictive_messages"`
	CriticalMessages                               int      `json:"critical_messages"`
	MixedMessages                                  int      `json:"mixed_messages"`
	UniqueAffectedUsers                            int      `json:"unique_affected_users"`
	UniqueNotifiedUsers                            int      `json:"unique_notified_users"`
	AverageMessagesPerUser                         float64  `json:"average_messages_per_notified_user"`
	MaxMessagesPerUser                             int      `json:"max_messages_per_user"`
	FocusUser                                      string   `json:"focus_user"`
	FocusUserMessages                              int      `json:"focus_user_messages"`
	CriticalRiskPointCount                         int      `json:"critical_risk_point_count"`
	CriticalIncidentCount                          int      `json:"critical_incident_count"`
	ProbableNodeOOMJobs                            int      `json:"probable_node_memory_exhaustion_jobs"`
	ProbableNodeOOMJobsWithCriticalEvidence        int      `json:"probable_node_oom_jobs_with_critical_evidence"`
	ProbableNodeOOMJobsWithoutCriticalEvidence     int      `json:"probable_node_oom_jobs_without_critical_evidence"`
	ProbableNodeOOMJobsWithPreOOMNotification      int      `json:"probable_node_oom_jobs_with_pre_oom_notification"`
	ProbableNodeOOMJobsWithoutPreOOMNotification   int      `json:"probable_node_oom_jobs_without_pre_oom_notification"`
	ProbableNodeOOMJobsWithPreOOMPredictive        int      `json:"probable_node_oom_jobs_with_pre_oom_predictive_notification"`
	ProbableNodeOOMJobsWithPreOOMCritical          int      `json:"probable_node_oom_jobs_with_pre_oom_critical_notification"`
	ProbableNodeOOMJobsWithoutCriticalNotification int      `json:"probable_node_oom_jobs_without_pre_oom_critical_notification"`
	ProbableNodeOOMUsers                           int      `json:"probable_node_memory_exhaustion_users"`
	ProbableNodeOOMUsersWithPreOOMNotification     int      `json:"probable_node_oom_users_with_pre_oom_notification"`
	ProbableNodeOOMUsersWithPreOOMPredictive       int      `json:"probable_node_oom_users_with_pre_oom_predictive_notification"`
	ProbableNodeOOMUsersWithPreOOMCritical         int      `json:"probable_node_oom_users_with_pre_oom_critical_notification"`
	AJobsPredictiveReminderBaseline                int      `json:"a_jobs_predictive_reminder_baseline"`
	AJobsPredictiveReminderLost                    int      `json:"a_jobs_predictive_reminder_lost"`
	CriticalMessagesLinkedToAJobs                  int      `json:"critical_messages_linked_to_a_jobs"`
	CriticalMessagesTotal                          int      `json:"critical_messages_total"`
	MessagesPerCapturedAJob                        float64  `json:"messages_per_captured_a_job"`
	MedianFirstNotificationLeadSeconds             *float64 `json:"median_first_notification_lead_seconds,omitempty"`
	P90FirstNotificationLeadSeconds                *float64 `json:"p90_first_notification_lead_seconds,omitempty"`
	CrossNodeAggregation                           string   `json:"cross_node_aggregation"`
}

type nodeRiskCriticalCandidate struct {
	Name        string
	Description string
	Match       func(riskPoint, seriesIndex, seriesIndex, cgroupSeriesIndex) bool
}

type nodeRiskNotificationSimulation struct {
	Report   nodeRiskNotificationStrategyReport
	Facts    map[string]nodeRiskAJobNotificationFacts
	Events   []nodeAudienceUserNotification
	Messages []nodeAudienceMergedMessage
}

type nodeRiskAJobNotificationFacts struct {
	HasPreOOM           bool
	HasPreOOMPredictive bool
	HasPreOOMCritical   bool
	FirstAt             time.Time
}

func analyzeNodeRiskNotificationStrategies(
	pointsByVariant map[string][]riskPoint,
	usage seriesIndex,
	available seriesIndex,
	cgroupHistory cgroupSeriesIndex,
	records map[string]jobRecord,
	groundTruth oomGroundTruthReport,
	start, end time.Time,
) nodeRiskNotificationAnalysisReport {
	variantNames := make([]string, 0, len(pointsByVariant))
	for name := range pointsByVariant {
		variantNames = append(variantNames, name)
	}
	sort.Strings(variantNames)

	result := nodeRiskNotificationAnalysisReport{
		AnalysisWindow:         start.UTC().Format(time.RFC3339) + " to " + end.UTC().Format(time.RFC3339),
		ReadOnly:               true,
		Lifecycle:              "D2: 连续至少 2 个无风险周期，且观察到节点 usage <80% 才关闭 incident。",
		CrossNodeWindowMinutes: 10,
		Definitions: map[string]string{
			"predictive":                 "已满足当前候选 Node Risk、但尚未满足所选 Critical 候选的风险点；仅按策略 A/B/C/D决定用户通知，不改变风险检测结果。",
			"critical":                   "离线候选信号，只表示节点进入较明确的内存耗尽危险状态；本报告不把它接入生产 Rule 或 Notification。",
			"critical_90_growth":         "node usage >=90%，且最近 10 分钟 usage 至少上升 5 个百分点。5 个百分点是少量代表性回放阈值，不是参数扫描结论。",
			"critical_90_available_drop": "node usage >=90%，且最近 10 分钟 MemAvailable 相对下降至少 10%。10% 是少量代表性回放阈值。",
			"critical_exhaustion":        "以最近 10 分钟各 Job cgroup 正增长斜率近似节点聚合增长，预测当前 node MemAvailable 在 40 分钟内耗尽；这是离线近似，不替代现有 PromQL。",
			"strategy_A":                 "Predictive 和 Critical 都面向当前 affected_users；同一 D2 incident 内同一用户只发送一次，Critical 事件仍立即旁路摘要。",
			"strategy_B":                 "Predictive 不向用户发送，只记录为平台/State 观察；Critical 首次满足时面向全部 affected_users立即发送。",
			"strategy_C":                 "Predictive 按每个 (cluster,user) 低频摘要节流，分别模拟 6 小时和 12 小时；Critical 面向全部当前 affected_users立即发送。",
			"strategy_D":                 "Predictive 只面向当前 contributor users；Critical 满足后面向全部 affected_users。contributor 仅是解释排序，不是 OOM 责任认定。",
			"audience":                   "Node Risk 成立时，affected_users 是该节点当前可确认 RUNNING Job 的全部用户；不能用 contributor_users替代。",
			"dedup":                      "同一 D2 incident 内同一用户跨 Predictive/Critical 也只计一次通知；尚未在该 incident 收到 Predictive 的用户，Critical 时仍可收到一次。",
		},
	}

	candidates := nodeRiskCriticalCandidates()
	for _, variantName := range variantNames {
		points := validReplayRiskPoints(pointsByVariant[variantName], records)
		policy := nodeAudienceLifecyclePolicy{Name: "D_2cycles_node_usage_lt_80pct", MissingCycles: 2, RequireNodeRecovery: true, RecoveryThreshold: 0.80}
		incidents := buildNodeAudienceLifecycleIncidents(points, usage, policy)
		variantReport := nodeRiskNotificationRuleReport{
			Name:                    variantName,
			Description:             nodeRiskNotificationVariantDescription(variantName),
			CandidateRiskPointCount: len(points),
			D2IncidentCount:         len(incidents),
		}
		candidateMasks := make(map[string]map[string]bool, len(candidates))
		for _, candidate := range candidates {
			mask := make(map[string]bool)
			criticalIncidents := make(map[string]struct{})
			for _, point := range points {
				if candidate.Match(point, usage, available, cgroupHistory) {
					key := notificationPointKey(point)
					mask[key] = true
					if incidentID := nodeRiskIncidentIDForPoint(incidents, point); incidentID != "" {
						criticalIncidents[incidentID] = struct{}{}
					}
				}
			}
			candidateMasks[candidate.Name] = mask
			item := nodeRiskCriticalCandidateReport{
				Name:                   candidate.Name,
				Description:            candidate.Description,
				CriticalRiskPointCount: len(mask),
				CriticalIncidentCount:  len(criticalIncidents),
				ProbableNodeOOMJobs:    groundTruth.ClassCounts["probable_node_memory_exhaustion"],
			}
			item.ProbableNodeOOMJobsWithCriticalBeforeOOM = countAJobsWithCriticalEvidence(points, mask, groundTruth)
			item.ProbableNodeOOMJobsWithoutCriticalBeforeOOM = item.ProbableNodeOOMJobs - item.ProbableNodeOOMJobsWithCriticalBeforeOOM
			if item.ProbableNodeOOMJobs > 0 {
				item.CriticalCoverageRate = float64(item.ProbableNodeOOMJobsWithCriticalBeforeOOM) / float64(item.ProbableNodeOOMJobs)
			}
			variantReport.CriticalCandidates = append(variantReport.CriticalCandidates, item)

			simulations := make([]nodeRiskNotificationSimulation, 0)
			for _, strategy := range nodeRiskNotificationStrategies() {
				simulation := simulateNodeRiskNotificationStrategy(
					variantName, candidate, strategy, points, incidents, mask, usage, cgroupHistory, records, groundTruth,
				)
				simulations = append(simulations, simulation)
			}
			baselinePredictive := 0
			baselineFacts := map[string]nodeRiskAJobNotificationFacts{}
			for _, simulation := range simulations {
				if simulation.Report.Strategy == "A_predictive_all_affected_immediate" {
					baselineFacts = simulation.Facts
					baselinePredictive = countAJobFacts(baselineFacts, groundTruth, func(fact nodeRiskAJobNotificationFacts) bool { return fact.HasPreOOMPredictive })
					break
				}
			}
			for _, simulation := range simulations {
				simulation.Report.AJobsPredictiveReminderBaseline = baselinePredictive
				simulation.Report.AJobsPredictiveReminderLost = countAJobReminderLoss(simulation.Facts, baselineFacts, groundTruth)
				variantReport.Strategies = append(variantReport.Strategies, simulation.Report)
			}
		}
		// The current report deliberately keeps both the 6h and 12h C rows.  No
		// production choice is made by the replay.
		result.RuleVariants = append(result.RuleVariants, variantReport)
	}
	return result
}

func nodeRiskCriticalCandidates() []nodeRiskCriticalCandidate {
	return []nodeRiskCriticalCandidate{
		{
			Name:        "node_usage_ge_95pct",
			Description: "当前节点 memory usage ratio >=95%。",
			Match: func(point riskPoint, usage, _ seriesIndex, _ cgroupSeriesIndex) bool {
				value, ok := nodeRiskUsageAt(point, usage)
				return ok && value >= 0.95
			},
		},
		{
			Name:        "node_usage_ge_90pct_and_growth_ge_5pp_10m",
			Description: "节点 usage >=90%，且最近 10 分钟至少上升 5 个百分点。",
			Match: func(point riskPoint, usage, _ seriesIndex, _ cgroupSeriesIndex) bool {
				current, previous, ok := nodeRiskUsagePair(point, usage)
				return ok && current >= 0.90 && current-previous >= 0.05
			},
		},
		{
			Name:        "node_usage_ge_90pct_and_available_drop_ge_10pct_10m",
			Description: "节点 usage >=90%，且最近 10 分钟 MemAvailable 相对下降至少 10%。",
			Match: func(point riskPoint, usage, available seriesIndex, _ cgroupSeriesIndex) bool {
				current, ok := nodeRiskUsageAt(point, usage)
				if !ok || current < 0.90 {
					return false
				}
				before, beforeOK := valueNear(available[seriesKey(point.Cluster, point.Instance)], point.At.Add(-10*time.Minute), 90*time.Second)
				after, afterOK := valueNear(available[seriesKey(point.Cluster, point.Instance)], point.At, 90*time.Second)
				return beforeOK && afterOK && before > 0 && (before-after)/before >= 0.10
			},
		},
		{
			Name:        "node_exhaustion_predicted_within_40m",
			Description: "按最近 10 分钟 Job cgroup 聚合正增长斜率，预测节点 MemAvailable 在 40 分钟内耗尽。",
			Match: func(point riskPoint, _ seriesIndex, available seriesIndex, history cgroupSeriesIndex) bool {
				return nodeRiskExhaustionWithin(point, available, history, 40*time.Minute)
			},
		},
	}
}

type nodeRiskNotificationStrategy struct {
	Name           string
	Description    string
	PredictiveMode string
	Throttle       time.Duration
}

func nodeRiskNotificationStrategies() []nodeRiskNotificationStrategy {
	return []nodeRiskNotificationStrategy{
		{Name: "A_predictive_all_affected_immediate", Description: "Predictive 和 Critical 都立即面向 affected_users；同一 D2 incident/user 只一次。", PredictiveMode: "all"},
		{Name: "B_predictive_record_only", Description: "Predictive 只记录，不发送用户消息；Critical 面向全部 affected_users 立即发送。", PredictiveMode: "none"},
		{Name: "C_predictive_user_digest_6h", Description: "Predictive 按 (cluster,user) 每 6 小时至多一次；Critical 立即发送。", PredictiveMode: "throttled", Throttle: 6 * time.Hour},
		{Name: "C_predictive_user_digest_12h", Description: "Predictive 按 (cluster,user) 每 12 小时至多一次；Critical 立即发送。", PredictiveMode: "throttled", Throttle: 12 * time.Hour},
		{Name: "D_predictive_contributors_only", Description: "Predictive 只发送给 contributor users；Critical 面向全部 affected_users。", PredictiveMode: "contributors"},
	}
}

func simulateNodeRiskNotificationStrategy(
	variantName string,
	candidate nodeRiskCriticalCandidate,
	strategy nodeRiskNotificationStrategy,
	points []riskPoint,
	incidents []nodeAudienceLifecycleIncidentWork,
	criticalMask map[string]bool,
	usage seriesIndex,
	history cgroupSeriesIndex,
	records map[string]jobRecord,
	groundTruth oomGroundTruthReport,
) nodeRiskNotificationSimulation {
	cache := make(map[string]nodeAudienceSnapshot)
	events := make([]nodeAudienceUserNotification, 0)
	uniqueAffected := make(map[string]struct{})
	lastPredictive := make(map[string]time.Time)
	for _, incident := range incidents {
		notifiedInIncident := make(map[string]struct{})
		for _, point := range incident.Points {
			snapshot := nodeAudienceSnapshotForPoint(point, history, records, cache)
			users := make(map[string]struct{})
			jobsByUser := make(map[string][]string)
			contributorsByUser := make(map[string]bool)
			for _, job := range snapshot.Jobs {
				user := strings.TrimSpace(job.User)
				if user == "" {
					continue
				}
				users[user] = struct{}{}
				uniqueAffected[point.Cluster+"\x00"+user] = struct{}{}
				jobsByUser[user] = append(jobsByUser[user], job.JobID)
				if job.IsContributor {
					contributorsByUser[user] = true
				}
			}
			for user := range users {
				if _, alreadySent := notifiedInIncident[user]; alreadySent {
					continue
				}
				critical := criticalMask[notificationPointKey(point)]
				kind := ""
				if critical {
					kind = "critical"
				} else if nodeRiskPredictiveAllowed(strategy, point.At, point.Cluster, user, contributorsByUser[user], lastPredictive) {
					kind = "predictive"
				}
				if kind == "" {
					continue
				}
				notifiedInIncident[user] = struct{}{}
				if kind == "predictive" && strategy.Throttle > 0 {
					lastPredictive[point.Cluster+"\x00"+user] = point.At
				}
				events = append(events, nodeAudienceUserNotification{
					At: point.At, Cluster: point.Cluster, Instance: point.Instance, Node: point.Node,
					IncidentID: incident.ID, User: user, JobIDs: uniqueSortedStrings(jobsByUser[user]),
					Critical: critical, Kind: kind,
				})
			}
		}
	}
	messages := mergeNodeRiskUserNotifications(events, 10*time.Minute)
	report, facts := summarizeNodeRiskNotificationSimulation(
		variantName, candidate, strategy, points, incidents, criticalMask, messages, events, uniqueAffected, groundTruth,
	)
	return nodeRiskNotificationSimulation{Report: report, Facts: facts, Events: events, Messages: messages}
}

func nodeRiskPredictiveAllowed(strategy nodeRiskNotificationStrategy, at time.Time, cluster, user string, contributor bool, last map[string]time.Time) bool {
	switch strategy.PredictiveMode {
	case "all":
		return true
	case "none":
		return false
	case "contributors":
		return contributor
	case "throttled":
		key := cluster + "\x00" + user
		previous, ok := last[key]
		return !ok || strategy.Throttle <= 0 || at.Sub(previous) >= strategy.Throttle
	default:
		return false
	}
}

func summarizeNodeRiskNotificationSimulation(
	variantName string,
	candidate nodeRiskCriticalCandidate,
	strategy nodeRiskNotificationStrategy,
	points []riskPoint,
	incidents []nodeAudienceLifecycleIncidentWork,
	criticalMask map[string]bool,
	messages []nodeAudienceMergedMessage,
	events []nodeAudienceUserNotification,
	uniqueAffected map[string]struct{},
	groundTruth oomGroundTruthReport,
) (nodeRiskNotificationStrategyReport, map[string]nodeRiskAJobNotificationFacts) {
	counts := make(map[string]int)
	focusCount := 0
	predictiveMessages, criticalMessages, mixedMessages := 0, 0, 0
	for _, message := range messages {
		key := message.Cluster + "\x00" + message.User
		counts[key]++
		if message.User == "compphys_08" {
			focusCount++
		}
		switch message.Kind {
		case "predictive":
			predictiveMessages++
		case "critical":
			criticalMessages++
		default:
			mixedMessages++
		}
	}
	maxPerUser := 0
	for _, count := range counts {
		if count > maxPerUser {
			maxPerUser = count
		}
	}
	average := 0.0
	if len(counts) > 0 {
		average = float64(len(messages)) / float64(len(counts))
	}
	facts := nodeRiskAJobFacts(messages, groundTruth)
	probable := groundTruth.ClassCounts["probable_node_memory_exhaustion"]
	withPre, withPredictive, withCritical := 0, 0, 0
	aUsers := make(map[string]struct{})
	aUsersWithPre := make(map[string]struct{})
	aUsersWithPredictive := make(map[string]struct{})
	aUsersWithCritical := make(map[string]struct{})
	leads := make([]float64, 0)
	for _, job := range groundTruth.Jobs {
		if job.Classification != "probable_node_memory_exhaustion" || job.OOMTime.IsZero() {
			continue
		}
		userKey := job.Cluster + "\x00" + job.User
		aUsers[userKey] = struct{}{}
		fact := facts[job.Cluster+"\x00"+job.JobID]
		if fact.HasPreOOM {
			withPre++
			aUsersWithPre[userKey] = struct{}{}
			leads = append(leads, job.OOMTime.Sub(fact.FirstAt).Seconds())
		}
		if fact.HasPreOOMPredictive {
			withPredictive++
			aUsersWithPredictive[userKey] = struct{}{}
		}
		if fact.HasPreOOMCritical {
			withCritical++
			aUsersWithCritical[userKey] = struct{}{}
		}
	}
	criticalEvidenceJobs := countAJobsWithCriticalEvidence(points, criticalMask, groundTruth)
	criticalLinkedMessages := countCriticalMessagesLinkedToA(messages, groundTruth)
	item := nodeRiskNotificationStrategyReport{
		RuleVariant: variantName, CriticalCandidate: candidate.Name, Strategy: strategy.Name,
		Description: strategy.Description, RawUserEventCount: len(events), TotalUserMessages: len(messages),
		PredictiveMessages: predictiveMessages, CriticalMessages: criticalMessages, MixedMessages: mixedMessages,
		UniqueAffectedUsers: len(uniqueAffected), UniqueNotifiedUsers: len(counts), AverageMessagesPerUser: average,
		MaxMessagesPerUser: maxPerUser, FocusUser: "compphys_08", FocusUserMessages: focusCount,
		CriticalRiskPointCount: len(criticalMask), CriticalIncidentCount: countCriticalIncidents(incidents, criticalMask),
		ProbableNodeOOMJobs: probable, ProbableNodeOOMJobsWithCriticalEvidence: criticalEvidenceJobs,
		ProbableNodeOOMJobsWithoutCriticalEvidence: probable - criticalEvidenceJobs,
		ProbableNodeOOMJobsWithPreOOMNotification:  withPre, ProbableNodeOOMJobsWithoutPreOOMNotification: probable - withPre,
		ProbableNodeOOMJobsWithPreOOMPredictive: withPredictive, ProbableNodeOOMJobsWithPreOOMCritical: withCritical,
		ProbableNodeOOMJobsWithoutCriticalNotification: probable - withCritical,
		ProbableNodeOOMUsers:                           len(aUsers),
		ProbableNodeOOMUsersWithPreOOMNotification:     len(aUsersWithPre),
		ProbableNodeOOMUsersWithPreOOMPredictive:       len(aUsersWithPredictive),
		ProbableNodeOOMUsersWithPreOOMCritical:         len(aUsersWithCritical),
		CriticalMessagesLinkedToAJobs:                  criticalLinkedMessages, CriticalMessagesTotal: criticalMessages,
		CrossNodeAggregation: "10m leading；第一条消息立即发送，Critical 事件立即旁路，窗口内后续 Predictive 合并为摘要。",
	}
	if withPre > 0 {
		item.MessagesPerCapturedAJob = float64(len(messages)) / float64(withPre)
	}
	if len(leads) > 0 {
		sort.Float64s(leads)
		median := percentile(leads, 0.50)
		p90 := percentile(leads, 0.90)
		item.MedianFirstNotificationLeadSeconds = &median
		item.P90FirstNotificationLeadSeconds = &p90
	}
	return item, facts
}

func nodeRiskAJobFacts(messages []nodeAudienceMergedMessage, groundTruth oomGroundTruthReport) map[string]nodeRiskAJobNotificationFacts {
	result := make(map[string]nodeRiskAJobNotificationFacts)
	for _, job := range groundTruth.Jobs {
		if job.Classification != "probable_node_memory_exhaustion" || job.OOMTime.IsZero() {
			continue
		}
		key := job.Cluster + "\x00" + job.JobID
		fact := result[key]
		for _, message := range messages {
			if message.Cluster != job.Cluster || message.User != job.User || !message.At.Before(job.OOMTime) {
				continue
			}
			matchedNode := false
			for node := range message.Nodes {
				if nodeAudienceJobUsesIncidentNode(job, node) {
					matchedNode = true
					break
				}
			}
			if !matchedNode {
				continue
			}
			if !fact.HasPreOOM || message.At.Before(fact.FirstAt) {
				fact.FirstAt = message.At
			}
			fact.HasPreOOM = true
			switch message.Kind {
			case "predictive":
				fact.HasPreOOMPredictive = true
			case "critical":
				fact.HasPreOOMCritical = true
			case "mixed":
				fact.HasPreOOMPredictive = true
				fact.HasPreOOMCritical = true
			}
		}
		result[key] = fact
	}
	return result
}

func countCriticalMessagesLinkedToA(messages []nodeAudienceMergedMessage, groundTruth oomGroundTruthReport) int {
	count := 0
	for _, message := range messages {
		if message.Kind != "critical" && message.Kind != "mixed" {
			continue
		}
		for _, job := range groundTruth.Jobs {
			if job.Classification != "probable_node_memory_exhaustion" || job.OOMTime.IsZero() || message.Cluster != job.Cluster || message.User != job.User || !message.At.Before(job.OOMTime) {
				continue
			}
			matched := false
			for node := range message.Nodes {
				if nodeAudienceJobUsesIncidentNode(job, node) {
					matched = true
					break
				}
			}
			if matched {
				count++
				break
			}
		}
	}
	return count
}

func countAJobFacts(facts map[string]nodeRiskAJobNotificationFacts, groundTruth oomGroundTruthReport, predicate func(nodeRiskAJobNotificationFacts) bool) int {
	count := 0
	for _, job := range groundTruth.Jobs {
		if job.Classification != "probable_node_memory_exhaustion" || job.OOMTime.IsZero() {
			continue
		}
		if predicate(facts[job.Cluster+"\x00"+job.JobID]) {
			count++
		}
	}
	return count
}

func countAJobReminderLoss(facts, baselineFacts map[string]nodeRiskAJobNotificationFacts, groundTruth oomGroundTruthReport) int {
	lost := 0
	for _, job := range groundTruth.Jobs {
		if job.Classification != "probable_node_memory_exhaustion" || job.OOMTime.IsZero() {
			continue
		}
		key := job.Cluster + "\x00" + job.JobID
		baseline, baselineOK := baselineFacts[key]
		current, currentOK := facts[key]
		if !baselineOK || !baseline.HasPreOOMPredictive {
			continue
		}
		if currentOK && current.HasPreOOMPredictive {
			continue
		}
		lost++
	}
	return lost
}

func nodeRiskIncidentIDForPoint(incidents []nodeAudienceLifecycleIncidentWork, point riskPoint) string {
	key := notificationPointKey(point)
	for _, incident := range incidents {
		for _, candidate := range incident.Points {
			if notificationPointKey(candidate) == key {
				return incident.ID
			}
		}
	}
	return ""
}

func countCriticalIncidents(incidents []nodeAudienceLifecycleIncidentWork, mask map[string]bool) int {
	count := 0
	for _, incident := range incidents {
		for _, point := range incident.Points {
			if mask[notificationPointKey(point)] {
				count++
				break
			}
		}
	}
	return count
}

func countAJobsWithCriticalEvidence(points []riskPoint, mask map[string]bool, groundTruth oomGroundTruthReport) int {
	count := 0
	for _, job := range groundTruth.Jobs {
		if job.Classification != "probable_node_memory_exhaustion" || job.OOMTime.IsZero() {
			continue
		}
		found := false
		for _, point := range points {
			if !mask[notificationPointKey(point)] || point.Cluster != job.Cluster || !point.At.Before(job.OOMTime) || !nodeAudienceJobUsesIncidentNode(job, point.Node) {
				continue
			}
			found = true
			break
		}
		if found {
			count++
		}
	}
	return count
}

func mergeNodeRiskUserNotifications(events []nodeAudienceUserNotification, window time.Duration) []nodeAudienceMergedMessage {
	byUser := make(map[string][]nodeAudienceUserNotification)
	for _, event := range events {
		byUser[event.Cluster+"\x00"+event.User] = append(byUser[event.Cluster+"\x00"+event.User], event)
	}
	messages := make([]nodeAudienceMergedMessage, 0)
	for _, userEvents := range byUser {
		sort.SliceStable(userEvents, func(i, j int) bool {
			if !userEvents[i].At.Equal(userEvents[j].At) {
				return userEvents[i].At.Before(userEvents[j].At)
			}
			if userEvents[i].Critical != userEvents[j].Critical {
				return userEvents[i].Critical
			}
			return userEvents[i].Node < userEvents[j].Node
		})
		for index := 0; index < len(userEvents); {
			first := userEvents[index]
			messages = append(messages, nodeAudienceMergedMessage{At: first.At, Cluster: first.Cluster, User: first.User, Kind: first.Kind, Nodes: map[string]struct{}{first.Node: {}}, JobIDs: nodeAudienceJobSet(first.JobIDs)})
			index++
			windowStart := first.At
			pending := make([]nodeAudienceUserNotification, 0)
			for index < len(userEvents) {
				event := userEvents[index]
				if event.Critical {
					if len(pending) > 0 {
						messages = append(messages, nodeAudienceSummaryMessage(pending, event.At))
						pending = pending[:0]
					}
					messages = append(messages, nodeAudienceMergedMessage{At: event.At, Cluster: event.Cluster, User: event.User, Kind: event.Kind, Nodes: map[string]struct{}{event.Node: {}}, JobIDs: nodeAudienceJobSet(event.JobIDs)})
					windowStart = event.At
					index++
					continue
				}
				if event.At.Before(windowStart.Add(window)) {
					pending = append(pending, event)
					index++
					continue
				}
				if len(pending) > 0 {
					messages = append(messages, nodeAudienceSummaryMessage(pending, windowStart.Add(window)))
					pending = pending[:0]
				}
				messages = append(messages, nodeAudienceMergedMessage{At: event.At, Cluster: event.Cluster, User: event.User, Kind: event.Kind, Nodes: map[string]struct{}{event.Node: {}}, JobIDs: nodeAudienceJobSet(event.JobIDs)})
				windowStart = event.At
				index++
			}
			if len(pending) > 0 {
				messages = append(messages, nodeAudienceSummaryMessage(pending, windowStart.Add(window)))
			}
		}
	}
	sort.SliceStable(messages, func(i, j int) bool {
		if !messages[i].At.Equal(messages[j].At) {
			return messages[i].At.Before(messages[j].At)
		}
		if messages[i].Cluster != messages[j].Cluster {
			return messages[i].Cluster < messages[j].Cluster
		}
		return messages[i].User < messages[j].User
	})
	return messages
}

func validReplayRiskPoints(points []riskPoint, records map[string]jobRecord) []riskPoint {
	result := make([]riskPoint, 0, len(points))
	for _, point := range dedupeRiskPoints(points) {
		if riskPointWithinRecordedRun(point, records) {
			result = append(result, point)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if !result[i].At.Equal(result[j].At) {
			return result[i].At.Before(result[j].At)
		}
		if result[i].Cluster != result[j].Cluster {
			return result[i].Cluster < result[j].Cluster
		}
		if result[i].Instance != result[j].Instance {
			return result[i].Instance < result[j].Instance
		}
		return result[i].JobID < result[j].JobID
	})
	return result
}

func nodeRiskUsageAt(point riskPoint, usage seriesIndex) (float64, bool) {
	value, ok := valueNear(usage[seriesKey(point.Cluster, point.Instance)], point.At, 90*time.Second)
	return value, ok && value >= 0 && value <= 1.5
}

func nodeRiskUsagePair(point riskPoint, usage seriesIndex) (float64, float64, bool) {
	current, currentOK := valueNear(usage[seriesKey(point.Cluster, point.Instance)], point.At, 90*time.Second)
	previous, previousOK := valueNear(usage[seriesKey(point.Cluster, point.Instance)], point.At.Add(-10*time.Minute), 90*time.Second)
	return current, previous, currentOK && previousOK && current >= 0 && previous >= 0
}

func nodeRiskExhaustionWithin(point riskPoint, available seriesIndex, history cgroupSeriesIndex, horizon time.Duration) bool {
	availableValue, ok := valueNear(available[seriesKey(point.Cluster, point.Instance)], point.At, 90*time.Second)
	if !ok || availableValue <= 0 {
		return false
	}
	prefix := replayMetricKey(point.Cluster, point.Instance) + "\x00"
	slopes := make(map[string]float64)
	for key, seriesList := range history {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		for _, item := range seriesList {
			_, slope, complete := recentCgroupStats(item.Values, point.At, 10*time.Minute)
			if complete && slope > 0 {
				slopes[item.InternalJobID] += slope
			}
		}
	}
	var aggregateSlope float64
	for _, slope := range slopes {
		aggregateSlope += slope
	}
	if aggregateSlope <= 0 {
		return false
	}
	return availableValue/aggregateSlope <= horizon.Seconds()
}

func nodeRiskNotificationVariantDescription(name string) string {
	switch name {
	case "B_predicted_growth_5GiB":
		return "20m/20m + B5GiB 风险输入。"
	case "B5GiB_or_node_usage_ge_95pct":
		return "20m/20m + (Job predicted growth >=5GiB OR node usage >=95%) 风险输入。"
	default:
		return "20m/20m 离线候选风险输入。"
	}
}
