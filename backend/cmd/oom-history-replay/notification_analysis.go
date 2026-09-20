package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// notificationAnalysisReport is an offline comparison of notification
// policies. It deliberately consumes the selected Rule points and never
// writes State/Notification data or calls a sender.
type notificationAnalysisReport struct {
	AnalysisWindow            string                       `json:"analysis_window"`
	ReadOnly                  bool                         `json:"read_only"`
	Rule                      string                       `json:"rule"`
	RiskPointCount            int                          `json:"risk_point_count"`
	CurrentA                  notificationStrategyReport   `json:"current_a"`
	CurrentBreakdown          notificationCurrentBreakdown `json:"current_breakdown"`
	Strategies                []notificationStrategyReport `json:"strategies"`
	GlobalIncidentSuppression []notificationStrategyReport `json:"global_incident_suppression"`
	UserWindowAggregation     []notificationStrategyReport `json:"user_window_aggregation"`
	TopUser                   notificationTopUserAnalysis  `json:"top_user"`
	Definitions               map[string]string            `json:"definitions"`
}

type notificationTopUserAnalysis struct {
	Cluster                     string `json:"cluster"`
	User                        string `json:"user"`
	NotificationCount           int    `json:"notification_count"`
	JobCount                    int    `json:"job_count"`
	NodeCount                   int    `json:"node_count"`
	NodeIncidentCount           int    `json:"node_incident_count"`
	PersistentNodeIncidentCount int    `json:"persistent_node_incident_count"`
	CooldownRepeatJobCount      int    `json:"cooldown_repeat_job_count"`
	CooldownRepeatMessageCount  int    `json:"cooldown_repeat_message_count"`
}

type notificationCurrentBreakdown struct {
	RiskPointCount                         int `json:"risk_point_count"`
	CurrentTheoreticalDecisions            int `json:"current_theoretical_decisions"`
	CurrentNotificationBatches             int `json:"current_notification_batches"`
	CurrentBatchesWithMultipleJobs         int `json:"current_batches_with_multiple_jobs"`
	CurrentJobsInMultiJobBatches           int `json:"current_jobs_in_multi_job_batches"`
	CurrentBatchesWithSameJobMultipleNodes int `json:"current_batches_with_same_job_multiple_nodes"`
	CurrentJobsInMultiNodeBatches          int `json:"current_jobs_in_multi_node_batches"`
	SameNodeSameCycleGroups                int `json:"same_node_same_cycle_groups"`
	JobsInSameNodeSameCycleGroups          int `json:"jobs_in_same_node_same_cycle_groups"`
	SameJobMultiNodeCycles                 int `json:"same_job_multi_node_cycles"`
	JobsInSameJobMultiNodeCycles           int `json:"jobs_in_same_job_multi_node_cycles"`
	RiskEventCount                         int `json:"risk_event_count"`
	RiskEventsWithMultipleCycles           int `json:"risk_events_with_multiple_cycles"`
	RiskCyclesAcrossEvents                 int `json:"risk_cycles_across_events"`
	JobsWithMultipleRiskCycles             int `json:"jobs_with_multiple_risk_cycles"`
	JobsWithRiskSpanAtLeast12h             int `json:"jobs_with_risk_span_at_least_12h"`
	RepeatedNotificationJobs               int `json:"repeated_notification_jobs"`
	RepeatedNotificationMessages           int `json:"repeated_notification_messages"`
	NodeIncidentsWithRepeatedMessages      int `json:"node_incidents_with_repeated_messages"`
	RepeatedMessagesWithinSameNodeIncident int `json:"repeated_messages_within_same_node_incident"`
	CooldownExpiredPersistentRiskMessages  int `json:"cooldown_expired_persistent_risk_messages"`
}

type notificationStrategyReport struct {
	Name                                    string                                     `json:"name"`
	Description                             string                                     `json:"description"`
	NotificationCount                       int                                        `json:"notification_count"`
	InvolvedUserCount                       int                                        `json:"involved_user_count"`
	AverageNotificationsPerUser             float64                                    `json:"average_notifications_per_user"`
	MaxNotificationsPerUser                 int                                        `json:"max_notifications_per_user"`
	RiskEventCount                          int                                        `json:"risk_event_count"`
	NodeIncidentCount                       int                                        `json:"node_incident_count"`
	NotificationUnitsWithMessage            int                                        `json:"notification_units_with_message"`
	AverageNotificationsPerNodeIncident     float64                                    `json:"average_notifications_per_node_incident"`
	MessagesWithMultipleJobs                int                                        `json:"messages_with_multiple_jobs"`
	MaxJobsPerMessage                       int                                        `json:"max_jobs_per_message"`
	TotalJobsInMessages                     int                                        `json:"total_jobs_in_messages"`
	AverageJobsPerMessage                   float64                                    `json:"average_jobs_per_message"`
	ConfirmedOOMJobsCapturedByRule          int                                        `json:"confirmed_oom_jobs_captured_by_rule"`
	ConfirmedOOMJobsWithPreOOMNotification  int                                        `json:"confirmed_oom_jobs_with_pre_oom_notification"`
	ConfirmedOOMUsersCapturedByRule         int                                        `json:"confirmed_oom_users_captured_by_rule"`
	ConfirmedOOMUsersWithPreOOMNotification int                                        `json:"confirmed_oom_users_with_pre_oom_notification"`
	CapturedOOMJobsWithoutReminder          int                                        `json:"captured_oom_jobs_without_reminder"`
	CapturedOOMUsersWithoutReminder         int                                        `json:"captured_oom_users_without_reminder"`
	MedianFirstNotificationLeadSeconds      *float64                                   `json:"median_first_notification_lead_seconds,omitempty"`
	P90FirstNotificationLeadSeconds         *float64                                   `json:"p90_first_notification_lead_seconds,omitempty"`
	NotificationReductionVsCurrent          int                                        `json:"notification_reduction_vs_current"`
	RepeatedNotificationJobs                int                                        `json:"repeated_notification_jobs"`
	RepeatedNotificationMessages            int                                        `json:"repeated_notification_messages"`
	RepeatedNotificationJobsReduced         int                                        `json:"repeated_notification_jobs_reduced"`
	RepeatedNotificationMessagesReduced     int                                        `json:"repeated_notification_messages_reduced"`
	FocusUserNotificationCount              int                                        `json:"focus_user_notification_count"`
	MedianFirstNotificationDelayVsCurrent   *float64                                   `json:"median_first_notification_delay_vs_current_seconds,omitempty"`
	P90FirstNotificationDelayVsCurrent      *float64                                   `json:"p90_first_notification_delay_vs_current_seconds,omitempty"`
	OOMLeadBucketImpact                     map[string]notificationOOMLeadBucketImpact `json:"oom_lead_bucket_impact,omitempty"`
	EmergencyRecoveredShortLeadOOM          int                                        `json:"emergency_recovered_short_lead_oom"`
	SuppressedConfirmedOOM                  []notificationSuppressedOOM                `json:"suppressed_confirmed_oom,omitempty"`
}

type notificationOOMLeadBucketImpact struct {
	CurrentCount               int `json:"current_count"`
	StrategyPreOOMCount        int `json:"strategy_pre_oom_count"`
	LostPreOOMCount            int `json:"lost_pre_oom_count"`
	DelayedBeyondCurrentBucket int `json:"delayed_beyond_current_bucket"`
}

type notificationSuppressedOOM struct {
	Cluster                   string     `json:"cluster"`
	JobID                     string     `json:"job_id"`
	User                      string     `json:"user"`
	OOMTime                   time.Time  `json:"oom_time"`
	CurrentFirstNotification  *time.Time `json:"current_first_notification,omitempty"`
	StrategyFirstNotification *time.Time `json:"strategy_first_notification,omitempty"`
	SuppressionReason         string     `json:"suppression_reason"`
}

type notificationOOMCoverageResult struct {
	CapturedJobs                 int
	JobsWithReminder             int
	CapturedUsers                int
	UsersWithReminder            int
	CapturedJobsWithoutReminder  int
	CapturedUsersWithoutReminder int
	MedianLeadSeconds            *float64
	P90LeadSeconds               *float64
	SuppressedConfirmedOOM       []notificationSuppressedOOM
}

type notificationMessage struct {
	At              time.Time
	Cluster         string
	Instance        string
	Node            string
	User            string
	JobIDs          []string
	RiskEventID     string
	NodeIncidentID  string
	UnitID          string
	RiskLevel       string
	Emergency       bool
	RiskEventIDs    []string
	NodeIncidentIDs []string
	UnitIDs         []string
}

type notificationRiskEvent struct {
	ID         string
	Cluster    string
	Instance   string
	Node       string
	Start      time.Time
	End        time.Time
	CycleCount int
}

type notificationNodeIncident struct {
	ID             string
	Cluster        string
	Instance       string
	Node           string
	Start          time.Time
	End            time.Time
	RiskPointCount int
}

type notificationRecoveryPolicy struct {
	Name          string
	Description   string
	Kind          string
	MissingCycles int
}

func analyzeNotificationStrategies(points []riskPoint, usage seriesIndex, records map[string]jobRecord, start, end time.Time) notificationAnalysisReport {
	validPoints := make([]riskPoint, 0, len(points))
	for _, point := range dedupeRiskPoints(points) {
		if riskPointWithinRecordedRun(point, records) {
			validPoints = append(validPoints, point)
		}
	}
	sort.Slice(validPoints, func(i, j int) bool {
		if validPoints[i].At != validPoints[j].At {
			return validPoints[i].At.Before(validPoints[j].At)
		}
		if validPoints[i].Cluster != validPoints[j].Cluster {
			return validPoints[i].Cluster < validPoints[j].Cluster
		}
		if validPoints[i].Instance != validPoints[j].Instance {
			return validPoints[i].Instance < validPoints[j].Instance
		}
		return validPoints[i].JobID < validPoints[j].JobID
	})

	riskEvents, riskEventByPoint := buildNotificationRiskEvents(validPoints)
	nodeIncidents, nodeIncidentByPoint := buildNotificationNodeIncidents(validPoints, usage, start, end)
	currentDecisions, currentBatches := simulateNotifications(validPoints, records, usage)
	currentMessages := notificationMessagesFromBatches(currentDecisions, currentBatches, riskEventByPoint, nodeIncidentByPoint)
	current := summarizeNotificationStrategy("A_current", "当前语义：每个 JobID 12 小时冷却，通知按 (cluster,user,alert_time) 聚合。", currentMessages, len(nodeIncidents), len(riskEvents), len(nodeIncidents), currentMessages, records, start, end)

	breakdown := buildNotificationCurrentBreakdown(validPoints, currentDecisions, currentMessages, currentBatches, riskEvents, nodeIncidents)
	strategies := []notificationStrategyReport{current}

	bMessages := simulateNotificationUnitPolicy(validPoints, riskEventByPoint)
	strategies = append(strategies, summarizeNotificationStrategy(
		"B_same_user_node_event",
		"同一用户、同一节点、同一连续风险事件只保留一条通知；仍保留 JobID 12 小时基础冷却。风险事件由风险结果连续周期组成。",
		bMessages, len(nodeIncidents), len(riskEvents), len(nodeIncidents), currentMessages, records, start, end,
	))

	cMessages := simulateNotificationUnitPolicy(validPoints, nodeIncidentByPoint)
	strategies = append(strategies, summarizeNotificationStrategy(
		"C_node_incident",
		"节点风险 incident 首次出现时按用户通知；节点风险结果消失且节点使用率恢复到 <95% 后才关闭 incident；持续期间不重复通知。",
		cMessages, len(nodeIncidents), len(riskEvents), len(nodeIncidents), currentMessages, records, start, end,
	))

	dMessages := simulateNotificationEscalationPolicy(validPoints, nodeIncidentByPoint, usage)
	strategies = append(strategies, summarizeNotificationStrategy(
		"D_node_incident_with_escalation",
		"C 策略加风险升级：普通预测风险 → 节点 >=90% → 节点 >=95%，每个 incident/user/等级最多追加一次通知。",
		dMessages, len(nodeIncidents), len(riskEvents), len(nodeIncidents), currentMessages, records, start, end,
	))

	eMessages := simulateNotificationUnitPolicy(validPoints, nodeIncidentByPoint)
	strategies = append(strategies, summarizeNotificationStrategy(
		"E_user_job_aggregation",
		"C 策略的用户级消息聚合：同一用户、同一 node incident 的同周期多个 Job 合并为一封消息；计数上应与 C 一致，差异体现在消息对象集合。",
		eMessages, len(nodeIncidents), len(riskEvents), len(nodeIncidents), currentMessages, records, start, end,
	))

	recoveryPolicies := []notificationRecoveryPolicy{
		{
			Name:        "A_plus_incident_usage_recovered",
			Description: "保留 A 的全局用户/时间批次聚合；同一用户在同一 Node Incident 通知过后，只有观测到该节点实际回落到 <95% 才允许后续风险重新建立通知资格。缺少安全区样本时不臆测已恢复。",
			Kind:        "usage_recovered",
		},
		{
			Name:          "A_plus_incident_risk_absent_2_cycles",
			Description:   "保留 A 的全局用户/时间批次聚合；同一节点连续缺少 2 个 5 分钟风险检测周期后关闭 incident，之后再次命中才允许通知。",
			Kind:          "risk_absent",
			MissingCycles: 2,
		},
		{
			Name:        "A_plus_incident_all_jobs_terminal",
			Description: "保留 A 的全局用户/时间批次聚合；节点风险间隔超过一个检测周期且该 incident 已参与的所有 Job 都已结束时关闭 incident。未知 Job 生命周期时保持 incident，不猜测恢复。",
			Kind:        "all_jobs_terminal",
		},
	}
	incidentStrategies := make([]notificationStrategyReport, 0, len(recoveryPolicies))
	for _, policy := range recoveryPolicies {
		policyIncidents, policyIncidentByPoint := buildNotificationIncidentsForRecovery(validPoints, usage, records, policy, start, end)
		filteredDecisions := suppressNotificationDecisionsByIncident(currentDecisions, policyIncidentByPoint)
		policyBatches := notificationBatchesFromDecisions(filteredDecisions)
		policyMessages := notificationMessagesFromBatches(filteredDecisions, policyBatches, riskEventByPoint, policyIncidentByPoint)
		incidentStrategies = append(incidentStrategies, summarizeNotificationStrategy(
			policy.Name, policy.Description, policyMessages, len(policyIncidents), len(riskEvents), len(policyIncidents), currentMessages, records, start, end,
		))
	}

	fixed10Messages := simulateUserFixedWindowAggregation(currentDecisions, 10*time.Minute, riskEventByPoint, nodeIncidentByPoint)
	fixed30Messages := simulateUserFixedWindowAggregation(currentDecisions, 30*time.Minute, riskEventByPoint, nodeIncidentByPoint)
	fixed60Messages := simulateUserFixedWindowAggregation(currentDecisions, 60*time.Minute, riskEventByPoint, nodeIncidentByPoint)
	leading30Messages := simulateUserLeadingWindowAggregation(currentDecisions, 30*time.Minute, riskEventByPoint, nodeIncidentByPoint)
	emergencyMessages := simulateUserEmergencyBypassAggregation(currentDecisions, 30*time.Minute, riskEventByPoint, nodeIncidentByPoint)
	windowAggregation := make([]notificationStrategyReport, 0, 5)
	windowMessagesByName := make(map[string][]notificationMessage)
	for _, item := range []struct {
		name        string
		description string
		messages    []notificationMessage
	}{
		{
			name:        "B_user_10m_fixed_window",
			description: "保留 A 的 JobID 12 小时 cooldown 和同用户全局聚合；以该用户第一条 A 决策为窗口起点，10 分钟内的不同 Job/节点风险在窗口结束时合并发送。",
			messages:    fixed10Messages,
		},
		{
			name:        "C_user_30m_fixed_window",
			description: "保留 A 的 JobID 12 小时 cooldown 和同用户全局聚合；以该用户第一条 A 决策为窗口起点，30 分钟内风险在窗口结束时合并发送。",
			messages:    fixed30Messages,
		},
		{
			name:        "D_user_60m_fixed_window",
			description: "保留 A 的 JobID 12 小时 cooldown 和同用户全局聚合；以该用户第一条 A 决策为窗口起点，60 分钟内风险在窗口结束时合并发送。",
			messages:    fixed60Messages,
		},
		{
			name:        "C_user_30m_leading_then_summary",
			description: "首个同用户同时间 A 批次立即发送；其后 30 分钟内的新 Job/节点风险合并为窗口结束摘要，同一 Job 不重复加入。",
			messages:    leading30Messages,
		},
		{
			name:        "E_user_30m_summary_emergency_immediate",
			description: "普通风险进入 30 分钟用户摘要；已有节点实际使用率 >=95% 的决策按同用户同时间批次立即发送，其余风险在窗口结束汇总；不改变 A 的 JobID cooldown。",
			messages:    emergencyMessages,
		},
	} {
		report := summarizeNotificationStrategy(item.name, item.description, item.messages, len(nodeIncidents), len(riskEvents), len(nodeIncidents), currentMessages, records, start, end)
		if item.name == "E_user_30m_summary_emergency_immediate" {
			report.EmergencyRecoveredShortLeadOOM = countEmergencyRecoveredShortLeadOOM(currentMessages, fixed30Messages, item.messages, records, start, end)
		}
		windowAggregation = append(windowAggregation, report)
		windowMessagesByName[item.name] = item.messages
	}
	topUser := analyzeNotificationTopUser(currentMessages, validPoints, nodeIncidentByPoint, nodeIncidents)
	for index := range windowAggregation {
		windowAggregation[index].FocusUserNotificationCount = countNotificationMessagesForUser(windowMessagesByName[windowAggregation[index].Name], topUser)
	}

	return notificationAnalysisReport{
		AnalysisWindow:            start.UTC().Format(time.RFC3339) + " to " + end.UTC().Format(time.RFC3339),
		ReadOnly:                  true,
		Rule:                      "B5GiB_or_node_usage_ge_95pct",
		RiskPointCount:            len(validPoints),
		CurrentA:                  current,
		CurrentBreakdown:          breakdown,
		Strategies:                strategies,
		GlobalIncidentSuppression: incidentStrategies,
		UserWindowAggregation:     windowAggregation,
		TopUser:                   topUser,
		Definitions: map[string]string{
			"risk_point":             "已经通过 B5GiB OR node usage >=95% 的完整现有 Rule 表达式、RUNNING 及数据有效性检查的 node/job 风险点",
			"risk_event":             "同一 cluster/instance/node 的风险点相邻周期差 <=5 分钟形成的连续事件",
			"node_incident":          "风险点与同一节点 node_ext_node_memory_usage_ratio >=95% 信号的连续区间；恢复到 <95% 且无风险信号后结束",
			"notification_unit":      "B 使用 risk_event，C/D/E 使用 node_incident；每个用户仍是独立收件人消息",
			"oom_ground_truth":       "Slurm 最终 OUT_OF_MEMORY；node_ext_node_vmstat_oom_kill 只作为节点级辅助证据，不单独归因到 Job",
			"global_baseline":        "所有新增策略先复用 A 已完成的 JobID 12 小时 cooldown 和 (cluster,user,alert_time) 全局消息聚合，再应用 Node Incident 用户级抑制",
			"cooldown_repeat_counts": "RepeatedNotificationJobs/RepeatedNotificationMessages 统计同一 Job 在 A 消息中的首次通知之后的额外 Job-消息关联；simulateNotifications 已保证这些重复至少跨越 12 小时 cooldown。",
			"fixed_window":           "B/C/D 使用以用户第一条 A 决策为起点的半开时间窗口，窗口结束时发送；最后一个未闭合窗口也按其计划结束时间计入，不把分析边界当作风险恢复。",
			"leading_window":         "首个同用户同时间 A 批次立即发送；同一窗口内后续未发送 Job 在窗口结束时形成一封摘要。",
			"emergency_bypass":       "E 只把已有决策中的 node_memory_usage_ratio >=0.95 视为紧急；同一用户同一时间的紧急 Job 合并，普通待摘要对象不被挪入紧急消息。",
		},
	}
}

func buildNotificationRiskEvents(points []riskPoint) ([]notificationRiskEvent, map[string]string) {
	byNode := make(map[string][]riskPoint)
	for _, point := range points {
		key := notificationNodeKey(point.Cluster, point.Instance, point.Node)
		byNode[key] = append(byNode[key], point)
	}
	var events []notificationRiskEvent
	byPoint := make(map[string]string)
	for key, nodePoints := range byNode {
		sort.Slice(nodePoints, func(i, j int) bool { return nodePoints[i].At.Before(nodePoints[j].At) })
		var current *notificationRiskEvent
		var last time.Time
		for _, point := range nodePoints {
			if current == nil || point.At.Sub(last) > 5*time.Minute {
				id := fmt.Sprintf("risk:%s:%d", key, point.At.UnixNano())
				events = append(events, notificationRiskEvent{ID: id, Cluster: point.Cluster, Instance: point.Instance, Node: point.Node, Start: point.At, End: point.At, CycleCount: 1})
				current = &events[len(events)-1]
			} else if !point.At.Equal(last) {
				current.CycleCount++
				current.End = point.At
			}
			last = point.At
			byPoint[notificationPointKey(point)] = current.ID
		}
	}
	sort.Slice(events, func(i, j int) bool { return events[i].Start.Before(events[j].Start) })
	return events, byPoint
}

func buildNotificationNodeIncidents(points []riskPoint, usage seriesIndex, start, end time.Time) ([]notificationNodeIncident, map[string]string) {
	pointsByNode := make(map[string][]riskPoint)
	signalsByNode := make(map[string][]time.Time)
	for _, point := range points {
		key := notificationNodeKey(point.Cluster, point.Instance, point.Node)
		pointsByNode[key] = append(pointsByNode[key], point)
		signalsByNode[key] = append(signalsByNode[key], point.At)
	}
	for key, values := range usage {
		parts := strings.SplitN(key, "\x00", 2)
		if len(parts) != 2 {
			continue
		}
		cluster, instance := parts[0], parts[1]
		node := nodeNameFromInstance(instance)
		nodeKey := notificationNodeKey(cluster, instance, node)
		for _, value := range values {
			if value.At.Before(start) || value.At.After(end) || value.Value < 0.95 || math.IsNaN(value.Value) || math.IsInf(value.Value, 0) {
				continue
			}
			signalsByNode[nodeKey] = append(signalsByNode[nodeKey], value.At)
		}
	}

	var incidents []notificationNodeIncident
	byPoint := make(map[string]string)
	for key, signals := range signalsByNode {
		sort.Slice(signals, func(i, j int) bool { return signals[i].Before(signals[j]) })
		uniqueSignals := signals[:0]
		for _, signal := range signals {
			if len(uniqueSignals) == 0 || !uniqueSignals[len(uniqueSignals)-1].Equal(signal) {
				uniqueSignals = append(uniqueSignals, signal)
			}
		}
		for index := 0; index < len(uniqueSignals); {
			last := index
			for last+1 < len(uniqueSignals) && uniqueSignals[last+1].Sub(uniqueSignals[last]) <= 5*time.Minute {
				last++
			}
			componentStart := uniqueSignals[index]
			componentEnd := uniqueSignals[last]
			nodePoints := pointsByNode[key]
			associated := make([]riskPoint, 0)
			for _, point := range nodePoints {
				if !point.At.Before(componentStart) && !point.At.After(componentEnd.Add(5*time.Minute)) {
					associated = append(associated, point)
				}
			}
			if len(associated) > 0 {
				id := fmt.Sprintf("incident:%s:%d", key, componentStart.UnixNano())
				cluster, instance, node := splitNotificationNodeKey(key)
				incidents = append(incidents, notificationNodeIncident{ID: id, Cluster: cluster, Instance: instance, Node: node, Start: componentStart, End: componentEnd, RiskPointCount: len(associated)})
				for _, point := range associated {
					byPoint[notificationPointKey(point)] = id
				}
			}
			index = last + 1
		}
	}
	sort.Slice(incidents, func(i, j int) bool { return incidents[i].Start.Before(incidents[j].Start) })
	return incidents, byPoint
}

// buildNotificationIncidentsForRecovery creates the incident identity used by
// the additional suppression simulations. It only changes the boundary at
// which a new incident is started; it does not change the risk points or the
// A decisions that are eligible for notification.
func buildNotificationIncidentsForRecovery(points []riskPoint, usage seriesIndex, records map[string]jobRecord, policy notificationRecoveryPolicy, start, end time.Time) ([]notificationNodeIncident, map[string]string) {
	switch policy.Kind {
	case "usage_recovered":
		return buildNotificationUsageRecoveredIncidents(points, usage, policy, start, end)
	case "risk_absent":
		missingCycles := policy.MissingCycles
		if missingCycles < 1 {
			missingCycles = 1
		}
		// At a five-minute detection cadence, a 15-minute gap contains two
		// absent cycles (at +5m and +10m), so the point at +15m starts a new
		// incident.
		return buildNotificationGapIncidents(points, policy, time.Duration(missingCycles+1)*5*time.Minute)
	case "all_jobs_terminal":
		return buildNotificationTerminalIncidents(points, records, policy)
	default:
		// Unknown policies are kept conservative and use the normal one-cycle
		// boundary rather than silently suppressing across an undefined rule.
		return buildNotificationGapIncidents(points, policy, 5*time.Minute)
	}
}

func buildNotificationGapIncidents(points []riskPoint, policy notificationRecoveryPolicy, newIncidentGap time.Duration) ([]notificationNodeIncident, map[string]string) {
	pointsByNode := notificationPointsByNode(points)
	nodeKeys := sortedNotificationNodeKeys(pointsByNode)
	incidents := make([]notificationNodeIncident, 0)
	byPoint := make(map[string]string)
	for _, nodeKey := range nodeKeys {
		nodePoints := pointsByNode[nodeKey]
		sortNotificationRiskPoints(nodePoints)
		currentIndex := -1
		var lastAt time.Time
		for _, point := range nodePoints {
			if currentIndex < 0 || point.At.Sub(lastAt) >= newIncidentGap {
				cluster, instance, node := splitNotificationNodeKey(nodeKey)
				incidents = append(incidents, notificationNodeIncident{
					ID:             notificationRecoveryIncidentID(policy, nodeKey, point.At),
					Cluster:        cluster,
					Instance:       instance,
					Node:           node,
					Start:          point.At,
					End:            point.At,
					RiskPointCount: 0,
				})
				currentIndex = len(incidents) - 1
			} else if point.At.After(incidents[currentIndex].End) {
				incidents[currentIndex].End = point.At
			}
			incidents[currentIndex].RiskPointCount++
			byPoint[notificationPointKey(point)] = incidents[currentIndex].ID
			lastAt = point.At
		}
	}
	sortNotificationIncidents(incidents)
	return incidents, byPoint
}

func buildNotificationUsageRecoveredIncidents(points []riskPoint, usage seriesIndex, policy notificationRecoveryPolicy, start, end time.Time) ([]notificationNodeIncident, map[string]string) {
	pointsByNode := notificationPointsByNode(points)
	nodeKeys := sortedNotificationNodeKeys(pointsByNode)
	incidents := make([]notificationNodeIncident, 0)
	byPoint := make(map[string]string)
	for _, nodeKey := range nodeKeys {
		nodePoints := pointsByNode[nodeKey]
		sortNotificationRiskPoints(nodePoints)
		currentIndex := -1
		var lastAt time.Time
		for _, point := range nodePoints {
			newIncident := currentIndex < 0
			if !newIncident && hasSafeNodeUsageBetween(usage[seriesKey(point.Cluster, point.Instance)], lastAt, point.At, start, end) {
				newIncident = true
			}
			if newIncident {
				cluster, instance, node := splitNotificationNodeKey(nodeKey)
				incidents = append(incidents, notificationNodeIncident{
					ID:             notificationRecoveryIncidentID(policy, nodeKey, point.At),
					Cluster:        cluster,
					Instance:       instance,
					Node:           node,
					Start:          point.At,
					End:            point.At,
					RiskPointCount: 0,
				})
				currentIndex = len(incidents) - 1
			} else if point.At.After(incidents[currentIndex].End) {
				incidents[currentIndex].End = point.At
			}
			incidents[currentIndex].RiskPointCount++
			byPoint[notificationPointKey(point)] = incidents[currentIndex].ID
			lastAt = point.At
		}
	}
	sortNotificationIncidents(incidents)
	return incidents, byPoint
}

func buildNotificationTerminalIncidents(points []riskPoint, records map[string]jobRecord, policy notificationRecoveryPolicy) ([]notificationNodeIncident, map[string]string) {
	pointsByNode := notificationPointsByNode(points)
	nodeKeys := sortedNotificationNodeKeys(pointsByNode)
	incidents := make([]notificationNodeIncident, 0)
	byPoint := make(map[string]string)
	for _, nodeKey := range nodeKeys {
		nodePoints := pointsByNode[nodeKey]
		sortNotificationRiskPoints(nodePoints)
		currentIndex := -1
		var lastAt time.Time
		currentJobs := make(map[string]struct{})
		for _, point := range nodePoints {
			newIncident := currentIndex < 0
			if !newIncident && point.At.Sub(lastAt) > 5*time.Minute && notificationAllJobsTerminal(currentJobs, records, point.At) {
				newIncident = true
			}
			if newIncident {
				cluster, instance, node := splitNotificationNodeKey(nodeKey)
				incidents = append(incidents, notificationNodeIncident{
					ID:             notificationRecoveryIncidentID(policy, nodeKey, point.At),
					Cluster:        cluster,
					Instance:       instance,
					Node:           node,
					Start:          point.At,
					End:            point.At,
					RiskPointCount: 0,
				})
				currentIndex = len(incidents) - 1
				currentJobs = make(map[string]struct{})
			} else if point.At.After(incidents[currentIndex].End) {
				incidents[currentIndex].End = point.At
			}
			incidents[currentIndex].RiskPointCount++
			currentJobs[jobIdentity(point.Cluster, point.JobID)] = struct{}{}
			byPoint[notificationPointKey(point)] = incidents[currentIndex].ID
			lastAt = point.At
		}
	}
	sortNotificationIncidents(incidents)
	return incidents, byPoint
}

func notificationPointsByNode(points []riskPoint) map[string][]riskPoint {
	byNode := make(map[string][]riskPoint)
	for _, point := range points {
		key := notificationNodeKey(point.Cluster, point.Instance, point.Node)
		byNode[key] = append(byNode[key], point)
	}
	return byNode
}

func sortedNotificationNodeKeys(pointsByNode map[string][]riskPoint) []string {
	keys := make([]string, 0, len(pointsByNode))
	for key := range pointsByNode {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortNotificationRiskPoints(points []riskPoint) {
	sort.Slice(points, func(i, j int) bool {
		if !points[i].At.Equal(points[j].At) {
			return points[i].At.Before(points[j].At)
		}
		if points[i].Cluster != points[j].Cluster {
			return points[i].Cluster < points[j].Cluster
		}
		if points[i].User != points[j].User {
			return points[i].User < points[j].User
		}
		return points[i].JobID < points[j].JobID
	})
}

func sortNotificationIncidents(incidents []notificationNodeIncident) {
	sort.Slice(incidents, func(i, j int) bool {
		if !incidents[i].Start.Equal(incidents[j].Start) {
			return incidents[i].Start.Before(incidents[j].Start)
		}
		return incidents[i].ID < incidents[j].ID
	})
}

func notificationRecoveryIncidentID(policy notificationRecoveryPolicy, nodeKey string, at time.Time) string {
	return fmt.Sprintf("incident:%s:%s:%d", policy.Kind, nodeKey, at.UnixNano())
}

func hasSafeNodeUsageBetween(values []sample, previous, next, start, end time.Time) bool {
	for _, value := range values {
		if value.At.Before(start) || value.At.After(end) || !value.At.After(previous) || value.At.After(next) {
			continue
		}
		if math.IsNaN(value.Value) || math.IsInf(value.Value, 0) {
			continue
		}
		if value.Value < 0.95 {
			return true
		}
	}
	return false
}

func notificationAllJobsTerminal(jobs map[string]struct{}, records map[string]jobRecord, before time.Time) bool {
	if len(jobs) == 0 {
		return false
	}
	for key := range jobs {
		record, ok := records[key]
		if !ok || record.End.IsZero() || !record.End.Before(before) || strings.TrimSpace(record.FinalState) == "" {
			return false
		}
	}
	return true
}

// suppressNotificationDecisionsByIncident starts with the already-cooldown
// filtered A decisions and removes only later decisions for the same
// (cluster,user,incident). Decisions in one A batch are all retained before
// the incident is marked notified, so the current global user aggregation is
// preserved exactly.
func suppressNotificationDecisionsByIncident(decisions []notificationDecision, incidentByPoint map[string]string) []notificationDecision {
	if len(decisions) == 0 {
		return nil
	}
	batches := notificationBatchesFromDecisions(decisions)
	byBatch := make(map[string][]notificationDecision)
	for _, decision := range decisions {
		key := notificationBatchKey(decision.Cluster, decision.User, decision.At)
		byBatch[key] = append(byBatch[key], decision)
	}
	for key := range byBatch {
		sortNotificationDecisions(byBatch[key])
	}
	notified := make(map[string]struct{})
	result := make([]notificationDecision, 0, len(decisions))
	for _, batch := range batches {
		batchKey := notificationBatchKey(batch.Cluster, batch.User, batch.At)
		pending := make(map[string]struct{})
		for _, decision := range byBatch[batchKey] {
			incidentID := incidentByPoint[notificationDecisionPointKey(decision)]
			if incidentID == "" {
				result = append(result, decision)
				continue
			}
			userIncidentKey := jobIdentity(decision.Cluster, decision.User) + "\x00" + incidentID
			if _, ok := notified[userIncidentKey]; ok {
				continue
			}
			result = append(result, decision)
			pending[userIncidentKey] = struct{}{}
		}
		for key := range pending {
			notified[key] = struct{}{}
		}
	}
	sortNotificationDecisions(result)
	return result
}

func notificationBatchesFromDecisions(decisions []notificationDecision) []notificationBatch {
	batchMap := make(map[string]*notificationBatch)
	for _, decision := range decisions {
		key := notificationBatchKey(decision.Cluster, decision.User, decision.At)
		batch := batchMap[key]
		if batch == nil {
			batch = &notificationBatch{At: decision.At, Cluster: decision.Cluster, User: decision.User}
			batchMap[key] = batch
		}
		batch.JobCount++
		batch.JobIDs = append(batch.JobIDs, decision.JobID)
	}
	batches := make([]notificationBatch, 0, len(batchMap))
	for _, batch := range batchMap {
		sort.Strings(batch.JobIDs)
		batches = append(batches, *batch)
	}
	sort.Slice(batches, func(i, j int) bool {
		if !batches[i].At.Equal(batches[j].At) {
			return batches[i].At.Before(batches[j].At)
		}
		if batches[i].Cluster != batches[j].Cluster {
			return batches[i].Cluster < batches[j].Cluster
		}
		return batches[i].User < batches[j].User
	})
	return batches
}

func buildNotificationMessageFromDecisions(decisions []notificationDecision, at time.Time, riskEventByPoint, nodeIncidentByPoint map[string]string) (notificationMessage, bool) {
	if len(decisions) == 0 {
		return notificationMessage{}, false
	}
	ordered := append([]notificationDecision(nil), decisions...)
	sortNotificationDecisions(ordered)
	first := ordered[0]
	message := notificationMessage{
		At: at, Cluster: first.Cluster, Instance: first.Instance,
		Node: first.Node, User: first.User,
	}
	seenJobs := make(map[string]struct{})
	for _, decision := range ordered {
		jobKey := jobIdentity(decision.Cluster, decision.JobID)
		if _, ok := seenJobs[jobKey]; !ok {
			seenJobs[jobKey] = struct{}{}
			message.JobIDs = append(message.JobIDs, decision.JobID)
		}
		pointKey := notificationDecisionPointKey(decision)
		message.RiskEventIDs = appendUniqueString(message.RiskEventIDs, riskEventByPoint[pointKey])
		message.NodeIncidentIDs = appendUniqueString(message.NodeIncidentIDs, nodeIncidentByPoint[pointKey])
	}
	sort.Strings(message.JobIDs)
	message.RiskEventID = singleStringOrEmpty(message.RiskEventIDs)
	message.NodeIncidentID = singleStringOrEmpty(message.NodeIncidentIDs)
	message.UnitIDs = append(message.UnitIDs, message.NodeIncidentIDs...)
	if len(message.UnitIDs) == 0 {
		message.UnitIDs = append(message.UnitIDs, message.RiskEventIDs...)
	}
	message.UnitID = singleStringOrEmpty(message.UnitIDs)
	return message, len(message.JobIDs) > 0
}

func notificationDecisionsByUser(decisions []notificationDecision) map[string][]notificationDecision {
	byUser := make(map[string][]notificationDecision)
	for _, decision := range decisions {
		key := jobIdentity(decision.Cluster, decision.User)
		byUser[key] = append(byUser[key], decision)
	}
	for key := range byUser {
		sortNotificationDecisions(byUser[key])
	}
	return byUser
}

func sortedNotificationUserKeys(byUser map[string][]notificationDecision) []string {
	keys := make([]string, 0, len(byUser))
	for key := range byUser {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// simulateUserFixedWindowAggregation models a first-decision-anchored,
// half-open tumbling window. A window is flushed at its end, including the
// final window even when the end lies after the replay boundary.
func simulateUserFixedWindowAggregation(decisions []notificationDecision, window time.Duration, riskEventByPoint, nodeIncidentByPoint map[string]string) []notificationMessage {
	if window <= 0 {
		return nil
	}
	byUser := notificationDecisionsByUser(decisions)
	messages := make([]notificationMessage, 0)
	for _, userKey := range sortedNotificationUserKeys(byUser) {
		group := byUser[userKey]
		for index := 0; index < len(group); {
			windowEnd := group[index].At.Add(window)
			next := index
			for next < len(group) && group[next].At.Before(windowEnd) {
				next++
			}
			message, ok := buildNotificationMessageFromDecisions(group[index:next], windowEnd, riskEventByPoint, nodeIncidentByPoint)
			if ok {
				messages = append(messages, message)
			}
			index = next
		}
	}
	sortNotificationMessages(messages)
	return messages
}

// simulateUserLeadingWindowAggregation sends the first A batch immediately,
// then emits at most one summary at the end of the anchored window for later
// decisions. This keeps all decisions sharing the first timestamp in one
// message, preserving A's same-user/same-round aggregation.
func simulateUserLeadingWindowAggregation(decisions []notificationDecision, window time.Duration, riskEventByPoint, nodeIncidentByPoint map[string]string) []notificationMessage {
	if window <= 0 {
		return nil
	}
	byUser := notificationDecisionsByUser(decisions)
	messages := make([]notificationMessage, 0)
	for _, userKey := range sortedNotificationUserKeys(byUser) {
		group := byUser[userKey]
		for index := 0; index < len(group); {
			windowStart := group[index].At
			windowEnd := windowStart.Add(window)
			firstAtEnd := index
			for firstAtEnd < len(group) && group[firstAtEnd].At.Equal(windowStart) {
				firstAtEnd++
			}
			firstMessage, ok := buildNotificationMessageFromDecisions(group[index:firstAtEnd], windowStart, riskEventByPoint, nodeIncidentByPoint)
			if ok {
				messages = append(messages, firstMessage)
			}
			sentJobs := make(map[string]struct{})
			for _, decision := range group[index:firstAtEnd] {
				sentJobs[jobIdentity(decision.Cluster, decision.JobID)] = struct{}{}
			}
			pending := make([]notificationDecision, 0)
			pendingJobs := make(map[string]struct{})
			next := firstAtEnd
			for next < len(group) && group[next].At.Before(windowEnd) {
				jobKey := jobIdentity(group[next].Cluster, group[next].JobID)
				if _, sent := sentJobs[jobKey]; !sent {
					if _, alreadyPending := pendingJobs[jobKey]; !alreadyPending {
						pending = append(pending, group[next])
						pendingJobs[jobKey] = struct{}{}
					}
				}
				next++
			}
			pendingForSummary := make([]notificationDecision, 0, len(pending))
			for _, decision := range pending {
				if _, sent := sentJobs[jobIdentity(decision.Cluster, decision.JobID)]; !sent {
					pendingForSummary = append(pendingForSummary, decision)
				}
			}
			if summary, ok := buildNotificationMessageFromDecisions(pendingForSummary, windowEnd, riskEventByPoint, nodeIncidentByPoint); ok {
				messages = append(messages, summary)
			}
			index = next
		}
	}
	sortNotificationMessages(messages)
	return messages
}

// simulateUserEmergencyBypassAggregation keeps ordinary decisions in a
// 30-minute user summary and sends node >=95% decisions immediately. Immediate
// decisions are still grouped by the existing exact A timestamp and user;
// pending ordinary decisions are not copied into that emergency message.
func simulateUserEmergencyBypassAggregation(decisions []notificationDecision, window time.Duration, riskEventByPoint, nodeIncidentByPoint map[string]string) []notificationMessage {
	if window <= 0 {
		return nil
	}
	byUser := notificationDecisionsByUser(decisions)
	messages := make([]notificationMessage, 0)
	for _, userKey := range sortedNotificationUserKeys(byUser) {
		group := byUser[userKey]
		for index := 0; index < len(group); {
			windowStart := group[index].At
			windowEnd := windowStart.Add(window)
			sentJobs := make(map[string]struct{})
			pending := make([]notificationDecision, 0)
			pendingJobs := make(map[string]struct{})
			next := index
			for next < len(group) && group[next].At.Before(windowEnd) {
				at := group[next].At
				atEnd := next
				for atEnd < len(group) && group[atEnd].At.Equal(at) {
					atEnd++
				}
				immediate := make([]notificationDecision, 0)
				ordinary := make([]notificationDecision, 0)
				for _, decision := range group[next:atEnd] {
					jobKey := jobIdentity(decision.Cluster, decision.JobID)
					if _, sent := sentJobs[jobKey]; sent {
						continue
					}
					if decision.NodeMemoryUsageRatio != nil && *decision.NodeMemoryUsageRatio >= 0.95 {
						immediate = append(immediate, decision)
					} else {
						ordinary = append(ordinary, decision)
					}
				}
				if urgentMessage, ok := buildNotificationMessageFromDecisions(immediate, at, riskEventByPoint, nodeIncidentByPoint); ok {
					urgentMessage.Emergency = true
					urgentMessage.RiskLevel = "node_ge_95_immediate"
					messages = append(messages, urgentMessage)
					for _, decision := range immediate {
						sentJobs[jobIdentity(decision.Cluster, decision.JobID)] = struct{}{}
						delete(pendingJobs, jobIdentity(decision.Cluster, decision.JobID))
					}
				}
				for _, decision := range ordinary {
					jobKey := jobIdentity(decision.Cluster, decision.JobID)
					if _, sent := sentJobs[jobKey]; sent {
						continue
					}
					if _, alreadyPending := pendingJobs[jobKey]; !alreadyPending {
						pending = append(pending, decision)
						pendingJobs[jobKey] = struct{}{}
					}
				}
				next = atEnd
			}
			pendingForSummary := make([]notificationDecision, 0, len(pending))
			for _, decision := range pending {
				if _, sent := sentJobs[jobIdentity(decision.Cluster, decision.JobID)]; !sent {
					pendingForSummary = append(pendingForSummary, decision)
				}
			}
			if summary, ok := buildNotificationMessageFromDecisions(pendingForSummary, windowEnd, riskEventByPoint, nodeIncidentByPoint); ok {
				messages = append(messages, summary)
			}
			index = next
		}
	}
	sortNotificationMessages(messages)
	return messages
}

func sortNotificationDecisions(decisions []notificationDecision) {
	sort.Slice(decisions, func(i, j int) bool {
		if !decisions[i].At.Equal(decisions[j].At) {
			return decisions[i].At.Before(decisions[j].At)
		}
		if decisions[i].Cluster != decisions[j].Cluster {
			return decisions[i].Cluster < decisions[j].Cluster
		}
		if decisions[i].User != decisions[j].User {
			return decisions[i].User < decisions[j].User
		}
		if decisions[i].JobID != decisions[j].JobID {
			return decisions[i].JobID < decisions[j].JobID
		}
		if decisions[i].Instance != decisions[j].Instance {
			return decisions[i].Instance < decisions[j].Instance
		}
		return decisions[i].Node < decisions[j].Node
	})
}

func notificationFirstNotificationTimes(messages []notificationMessage) map[string]time.Time {
	result := make(map[string]time.Time)
	for _, message := range messages {
		for _, jobID := range message.JobIDs {
			key := jobIdentity(message.Cluster, jobID)
			if previous, ok := result[key]; !ok || message.At.Before(previous) {
				result[key] = message.At
			}
		}
	}
	return result
}

func notificationFirstNotificationDelay(currentMessages, messages []notificationMessage) (*float64, *float64) {
	currentFirst := notificationFirstNotificationTimes(currentMessages)
	strategyFirst := notificationFirstNotificationTimes(messages)
	delays := make([]float64, 0, len(currentFirst))
	for jobKey, currentAt := range currentFirst {
		strategyAt, ok := strategyFirst[jobKey]
		if !ok {
			continue
		}
		delays = append(delays, strategyAt.Sub(currentAt).Seconds())
	}
	if len(delays) == 0 {
		return nil, nil
	}
	sort.Float64s(delays)
	medianValue := percentile(delays, 0.50)
	p90Value := percentile(delays, 0.90)
	return &medianValue, &p90Value
}

func notificationOOMLeadBucketImpacts(currentMessages, messages []notificationMessage, records map[string]jobRecord, start, end time.Time) map[string]notificationOOMLeadBucketImpact {
	currentFirst := notificationFirstNotificationTimes(currentMessages)
	strategyFirst := notificationFirstNotificationTimes(messages)
	result := make(map[string]notificationOOMLeadBucketImpact)
	for jobKey, currentAt := range currentFirst {
		record, ok := records[jobKey]
		if !ok || !strings.EqualFold(strings.TrimSpace(record.FinalState), "OUT_OF_MEMORY") || record.End.Before(start) || !record.End.Before(end) || !currentAt.Before(record.End) {
			continue
		}
		bucket := notificationOOMLeadBucket(record.End.Sub(currentAt).Seconds())
		impact := result[bucket]
		impact.CurrentCount++
		if strategyAt, ok := strategyFirst[jobKey]; ok && strategyAt.Before(record.End) {
			impact.StrategyPreOOMCount++
			strategyLead := record.End.Sub(strategyAt).Seconds()
			if strategyLead < notificationOOMLeadBucketLowerBound(bucket) {
				impact.DelayedBeyondCurrentBucket++
			}
		} else {
			impact.LostPreOOMCount++
		}
		result[bucket] = impact
	}
	return result
}

func notificationOOMLeadBucket(seconds float64) string {
	switch {
	case seconds < 5*60:
		return "under_5m"
	case seconds < 15*60:
		return "5m_to_15m"
	case seconds < 30*60:
		return "15m_to_30m"
	default:
		return "30m_or_more"
	}
}

func notificationOOMLeadBucketLowerBound(bucket string) float64 {
	switch bucket {
	case "5m_to_15m":
		return 5 * 60
	case "15m_to_30m":
		return 15 * 60
	case "30m_or_more":
		return 30 * 60
	default:
		return 0
	}
}

func countEmergencyRecoveredShortLeadOOM(currentMessages, fixedMessages, emergencyMessages []notificationMessage, records map[string]jobRecord, start, end time.Time) int {
	currentFirst := notificationFirstNotificationTimes(currentMessages)
	fixedFirst := notificationFirstNotificationTimes(fixedMessages)
	emergencyFirst := firstEmergencyNotificationTimes(emergencyMessages)
	count := 0
	for jobKey, currentAt := range currentFirst {
		record, ok := records[jobKey]
		if !ok || !strings.EqualFold(strings.TrimSpace(record.FinalState), "OUT_OF_MEMORY") || record.End.Before(start) || !record.End.Before(end) || !currentAt.Before(record.End) {
			continue
		}
		if fixedAt, ok := fixedFirst[jobKey]; ok && fixedAt.Before(record.End) {
			continue
		}
		emergencyAt, ok := emergencyFirst[jobKey]
		if !ok || !emergencyAt.Before(record.End) || record.End.Sub(emergencyAt) > 30*time.Minute {
			continue
		}
		count++
	}
	return count
}

func firstEmergencyNotificationTimes(messages []notificationMessage) map[string]time.Time {
	result := make(map[string]time.Time)
	for _, message := range messages {
		if !message.Emergency {
			continue
		}
		for _, jobID := range message.JobIDs {
			key := jobIdentity(message.Cluster, jobID)
			if previous, ok := result[key]; !ok || message.At.Before(previous) {
				result[key] = message.At
			}
		}
	}
	return result
}

func countNotificationMessagesForUser(messages []notificationMessage, user notificationTopUserAnalysis) int {
	count := 0
	for _, message := range messages {
		if message.Cluster == user.Cluster && message.User == user.User {
			count++
		}
	}
	return count
}

func analyzeNotificationTopUser(messages []notificationMessage, _ []riskPoint, _ map[string]string, incidents []notificationNodeIncident) notificationTopUserAnalysis {
	counts := make(map[string]int)
	for _, message := range messages {
		counts[jobIdentity(message.Cluster, message.User)]++
	}
	if len(counts) == 0 {
		return notificationTopUserAnalysis{}
	}
	topKey := ""
	topCount := 0
	for key, count := range counts {
		if count > topCount || (count == topCount && (topKey == "" || key < topKey)) {
			topKey, topCount = key, count
		}
	}
	parts := strings.SplitN(topKey, "\x00", 2)
	if len(parts) != 2 {
		return notificationTopUserAnalysis{}
	}
	topMessages := make([]notificationMessage, 0, topCount)
	incidentByID := make(map[string]notificationNodeIncident, len(incidents))
	for _, incident := range incidents {
		incidentByID[incident.ID] = incident
	}
	jobs := make(map[string]struct{})
	nodes := make(map[string]struct{})
	incidentIDs := make(map[string]struct{})
	incidentTimes := make(map[string]map[string]struct{})
	for _, message := range messages {
		if message.Cluster != parts[0] || message.User != parts[1] {
			continue
		}
		topMessages = append(topMessages, message)
		for _, jobID := range message.JobIDs {
			jobs[jobIdentity(message.Cluster, jobID)] = struct{}{}
		}
		if message.Node != "" {
			nodes[notificationNodeKey(message.Cluster, message.Instance, message.Node)] = struct{}{}
		}
		for _, incidentID := range message.NodeIncidentIDs {
			if incidentID == "" {
				continue
			}
			incidentIDs[incidentID] = struct{}{}
			if incidentTimes[incidentID] == nil {
				incidentTimes[incidentID] = make(map[string]struct{})
			}
			incidentTimes[incidentID][message.At.Format(time.RFC3339Nano)] = struct{}{}
			if incident, ok := incidentByID[incidentID]; ok {
				nodes[notificationNodeKey(incident.Cluster, incident.Instance, incident.Node)] = struct{}{}
			}
		}
	}
	persistentIncidents := 0
	for incidentID := range incidentIDs {
		incident, ok := incidentByID[incidentID]
		if (ok && incident.End.After(incident.Start)) || len(incidentTimes[incidentID]) > 1 {
			persistentIncidents++
		}
	}
	repeatedJobs, repeatedMessages := repeatedNotificationCounts(topMessages)
	return notificationTopUserAnalysis{
		Cluster:                     parts[0],
		User:                        parts[1],
		NotificationCount:           len(topMessages),
		JobCount:                    len(jobs),
		NodeCount:                   len(nodes),
		NodeIncidentCount:           len(incidentIDs),
		PersistentNodeIncidentCount: persistentIncidents,
		CooldownRepeatJobCount:      repeatedJobs,
		CooldownRepeatMessageCount:  repeatedMessages,
	}
}

func simulateNotificationUnitPolicy(points []riskPoint, unitByPoint map[string]string) []notificationMessage {
	groups := make(map[string][]riskPoint)
	for _, point := range points {
		unit := unitByPoint[notificationPointKey(point)]
		if unit == "" {
			continue
		}
		key := unit + "\x00" + point.Cluster + "\x00" + point.User
		groups[key] = append(groups[key], point)
	}
	type candidate struct {
		key    string
		at     time.Time
		points []riskPoint
	}
	candidates := make([]candidate, 0, len(groups))
	for key, group := range groups {
		sort.Slice(group, func(i, j int) bool { return group[i].At.Before(group[j].At) })
		entryAt := group[0].At
		entryPoints := make([]riskPoint, 0)
		for _, point := range group {
			if point.At.Equal(entryAt) {
				entryPoints = append(entryPoints, point)
			}
		}
		candidates = append(candidates, candidate{key: key, at: entryAt, points: entryPoints})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].at != candidates[j].at {
			return candidates[i].at.Before(candidates[j].at)
		}
		return candidates[i].key < candidates[j].key
	})
	var messages []notificationMessage
	lastNotification := make(map[string]time.Time)
	for _, item := range candidates {
		if message, ok := buildNotificationMessage(item.points, unitByPoint, lastNotification); ok {
			messages = append(messages, message)
		}
	}
	sortNotificationMessages(messages)
	return messages
}

func simulateNotificationEscalationPolicy(points []riskPoint, unitByPoint map[string]string, usage seriesIndex) []notificationMessage {
	groups := make(map[string][]riskPoint)
	for _, point := range points {
		unit := unitByPoint[notificationPointKey(point)]
		if unit == "" {
			continue
		}
		groups[unit+"\x00"+point.Cluster+"\x00"+point.User] = append(groups[unit+"\x00"+point.Cluster+"\x00"+point.User], point)
	}
	type candidate struct {
		key    string
		at     time.Time
		label  string
		points []riskPoint
	}
	candidates := make([]candidate, 0)
	for key, group := range groups {
		sort.Slice(group, func(i, j int) bool { return group[i].At.Before(group[j].At) })
		maxSentLevel := 0
		for index := 0; index < len(group); {
			at := group[index].At
			end := index + 1
			level, label := notificationRiskLevel(group[index], usage)
			for end < len(group) && group[end].At.Equal(at) {
				candidateLevel, candidateLabel := notificationRiskLevel(group[end], usage)
				if candidateLevel > level {
					level, label = candidateLevel, candidateLabel
				}
				end++
			}
			if level > maxSentLevel {
				candidates = append(candidates, candidate{key: key, at: at, label: label, points: append([]riskPoint(nil), group[index:end]...)})
				maxSentLevel = level
			}
			index = end
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].at != candidates[j].at {
			return candidates[i].at.Before(candidates[j].at)
		}
		return candidates[i].key < candidates[j].key
	})
	var messages []notificationMessage
	lastNotification := make(map[string]time.Time)
	for _, item := range candidates {
		if message, ok := buildNotificationMessage(item.points, unitByPoint, lastNotification); ok {
			message.RiskLevel = item.label
			messages = append(messages, message)
		}
	}
	sortNotificationMessages(messages)
	return messages
}

func buildNotificationMessage(points []riskPoint, unitByPoint map[string]string, lastNotification map[string]time.Time) (notificationMessage, bool) {
	if len(points) == 0 {
		return notificationMessage{}, false
	}
	first := points[0]
	jobIDs := make([]string, 0, len(points))
	seen := make(map[string]struct{})
	for _, point := range points {
		key := jobIdentity(point.Cluster, point.JobID)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		last := lastNotification[key]
		if !last.IsZero() && point.At.Sub(last) < cooldown {
			continue
		}
		jobIDs = append(jobIDs, point.JobID)
	}
	if len(jobIDs) == 0 {
		return notificationMessage{}, false
	}
	sort.Strings(jobIDs)
	for _, jobID := range jobIDs {
		lastNotification[jobIdentity(first.Cluster, jobID)] = first.At
	}
	message := notificationMessage{At: first.At, Cluster: first.Cluster, Instance: first.Instance, Node: first.Node, User: first.User, JobIDs: jobIDs}
	message.setUnitIdentity(unitByPoint[notificationPointKey(first)])
	return message, true
}

func notificationMessagesFromBatches(decisions []notificationDecision, batches []notificationBatch, riskEventByPoint, nodeIncidentByPoint map[string]string) []notificationMessage {
	byBatch := make(map[string][]notificationDecision)
	for _, decision := range decisions {
		key := notificationBatchKey(decision.Cluster, decision.User, decision.At)
		byBatch[key] = append(byBatch[key], decision)
	}
	result := make([]notificationMessage, 0, len(batches))
	for _, batch := range batches {
		decisionSet := byBatch[notificationBatchKey(batch.Cluster, batch.User, batch.At)]
		if len(decisionSet) == 0 {
			continue
		}
		sort.Slice(decisionSet, func(i, j int) bool {
			if decisionSet[i].JobID != decisionSet[j].JobID {
				return decisionSet[i].JobID < decisionSet[j].JobID
			}
			return decisionSet[i].Instance < decisionSet[j].Instance
		})
		first := decisionSet[0]
		message := notificationMessage{At: batch.At, Cluster: batch.Cluster, Instance: first.Instance, Node: first.Node, User: batch.User, JobIDs: append([]string(nil), batch.JobIDs...)}
		for _, decision := range decisionSet {
			pointKey := notificationDecisionPointKey(decision)
			message.RiskEventIDs = appendUniqueString(message.RiskEventIDs, riskEventByPoint[pointKey])
			message.NodeIncidentIDs = appendUniqueString(message.NodeIncidentIDs, nodeIncidentByPoint[pointKey])
		}
		message.RiskEventID = singleStringOrEmpty(message.RiskEventIDs)
		message.NodeIncidentID = singleStringOrEmpty(message.NodeIncidentIDs)
		message.UnitIDs = append(message.UnitIDs, message.NodeIncidentIDs...)
		if len(message.UnitIDs) == 0 {
			message.UnitIDs = append(message.UnitIDs, message.RiskEventIDs...)
		}
		message.UnitID = singleStringOrEmpty(message.UnitIDs)
		result = append(result, message)
	}
	sortNotificationMessages(result)
	return result
}

func (message *notificationMessage) setUnitIdentity(unitID string) {
	if unitID == "" {
		return
	}
	message.UnitID = unitID
	message.UnitIDs = appendUniqueString(message.UnitIDs, unitID)
	if strings.HasPrefix(unitID, "risk:") {
		message.RiskEventID = unitID
		message.RiskEventIDs = appendUniqueString(message.RiskEventIDs, unitID)
	}
	if strings.HasPrefix(unitID, "incident:") {
		message.NodeIncidentID = unitID
		message.NodeIncidentIDs = appendUniqueString(message.NodeIncidentIDs, unitID)
	}
}

func appendUniqueString(values []string, value string) []string {
	if value == "" {
		return values
	}
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func singleStringOrEmpty(values []string) string {
	if len(values) != 1 {
		return ""
	}
	return values[0]
}

func notificationBatchKey(cluster, user string, at time.Time) string {
	return fmt.Sprintf("%s\x00%s\x00%s", cluster, user, at.Format(time.RFC3339))
}

func notificationRiskLevel(point riskPoint, usage seriesIndex) (int, string) {
	if value, ok := valueNear(usage[seriesKey(point.Cluster, point.Instance)], point.At, 90*time.Second); ok && !math.IsNaN(value) && !math.IsInf(value, 0) {
		if value >= 0.95 {
			return 3, "node_ge_95"
		}
		if value >= 0.90 {
			return 2, "node_ge_90"
		}
	}
	return 1, "predicted_growth"
}

func sortNotificationMessages(messages []notificationMessage) {
	sort.Slice(messages, func(i, j int) bool {
		if messages[i].At != messages[j].At {
			return messages[i].At.Before(messages[j].At)
		}
		if messages[i].Cluster != messages[j].Cluster {
			return messages[i].Cluster < messages[j].Cluster
		}
		if messages[i].User != messages[j].User {
			return messages[i].User < messages[j].User
		}
		return messages[i].Node < messages[j].Node
	})
}

func summarizeNotificationStrategy(name, description string, messages []notificationMessage, nodeIncidentCount, riskEventCount, unitCount int, currentMessages []notificationMessage, records map[string]jobRecord, start, end time.Time) notificationStrategyReport {
	userCounts := make(map[string]int)
	unitSet := make(map[string]struct{})
	maxJobs := 0
	multiJobMessages := 0
	totalJobs := 0
	for _, message := range messages {
		userCounts[jobIdentity(message.Cluster, message.User)]++
		for _, unitID := range message.UnitIDs {
			unitSet[unitID] = struct{}{}
		}
		if message.UnitID != "" {
			unitSet[message.UnitID] = struct{}{}
		}
		if len(message.JobIDs) > 1 {
			multiJobMessages++
		}
		totalJobs += len(message.JobIDs)
		if len(message.JobIDs) > maxJobs {
			maxJobs = len(message.JobIDs)
		}
	}
	maxPerUser := 0
	for _, count := range userCounts {
		if count > maxPerUser {
			maxPerUser = count
		}
	}
	result := notificationStrategyReport{
		Name: name, Description: description, NotificationCount: len(messages), InvolvedUserCount: len(userCounts),
		MaxNotificationsPerUser: maxPerUser, RiskEventCount: riskEventCount, NodeIncidentCount: nodeIncidentCount,
		NotificationUnitsWithMessage: len(unitSet), AverageNotificationsPerNodeIncident: safeRatioFloat(len(messages), unitCount),
		MessagesWithMultipleJobs: multiJobMessages, MaxJobsPerMessage: maxJobs,
		TotalJobsInMessages: totalJobs, AverageJobsPerMessage: safeRatioFloat(totalJobs, len(messages)),
		NotificationReductionVsCurrent: len(currentMessages) - len(messages),
	}
	result.RepeatedNotificationJobs, result.RepeatedNotificationMessages = repeatedNotificationCounts(messages)
	currentRepeatedJobs, currentRepeatedMessages := repeatedNotificationCounts(currentMessages)
	result.RepeatedNotificationJobsReduced = currentRepeatedJobs - result.RepeatedNotificationJobs
	result.RepeatedNotificationMessagesReduced = currentRepeatedMessages - result.RepeatedNotificationMessages
	if len(userCounts) > 0 {
		result.AverageNotificationsPerUser = float64(len(messages)) / float64(len(userCounts))
	}
	coverage := notificationOOMCoverageDetail(currentMessages, messages, records, start, end)
	result.ConfirmedOOMJobsCapturedByRule = coverage.CapturedJobs
	result.ConfirmedOOMJobsWithPreOOMNotification = coverage.JobsWithReminder
	result.ConfirmedOOMUsersCapturedByRule = coverage.CapturedUsers
	result.ConfirmedOOMUsersWithPreOOMNotification = coverage.UsersWithReminder
	result.CapturedOOMJobsWithoutReminder = coverage.CapturedJobsWithoutReminder
	result.CapturedOOMUsersWithoutReminder = coverage.CapturedUsersWithoutReminder
	result.MedianFirstNotificationLeadSeconds = coverage.MedianLeadSeconds
	result.P90FirstNotificationLeadSeconds = coverage.P90LeadSeconds
	result.SuppressedConfirmedOOM = coverage.SuppressedConfirmedOOM
	result.MedianFirstNotificationDelayVsCurrent, result.P90FirstNotificationDelayVsCurrent = notificationFirstNotificationDelay(currentMessages, messages)
	result.OOMLeadBucketImpact = notificationOOMLeadBucketImpacts(currentMessages, messages, records, start, end)
	return result
}

// repeatedNotificationCounts reports the same quantities used by the current
// A breakdown: a job is repeated when it occurs in more than one message, and
// the message count is the number of additional job-message associations
// after that job's first message. Since the A decisions are produced by the
// existing 12-hour cooldown simulation, these are cooldown-eligible repeats,
// not every risk point observed during a persistent incident.
func repeatedNotificationCounts(messages []notificationMessage) (int, int) {
	byJob := make(map[string]int)
	for _, message := range messages {
		for _, jobID := range message.JobIDs {
			byJob[jobIdentity(message.Cluster, jobID)]++
		}
	}
	jobs, extraMessages := 0, 0
	for _, count := range byJob {
		if count > 1 {
			jobs++
			extraMessages += count - 1
		}
	}
	return jobs, extraMessages
}

func notificationOOMCoverage(currentMessages, messages []notificationMessage, records map[string]jobRecord, start, end time.Time) (int, int, int, int, int, int, *float64, *float64) {
	result := notificationOOMCoverageDetail(currentMessages, messages, records, start, end)
	return result.CapturedJobs, result.JobsWithReminder, result.CapturedUsers, result.UsersWithReminder, result.CapturedJobsWithoutReminder, result.CapturedUsersWithoutReminder, result.MedianLeadSeconds, result.P90LeadSeconds
}

func notificationOOMCoverageDetail(currentMessages, messages []notificationMessage, records map[string]jobRecord, start, end time.Time) notificationOOMCoverageResult {
	captured := make(map[string]jobRecord)
	for _, message := range currentMessages {
		for _, jobID := range message.JobIDs {
			key := jobIdentity(message.Cluster, jobID)
			record, ok := records[key]
			if !ok || !strings.EqualFold(strings.TrimSpace(record.FinalState), "OUT_OF_MEMORY") || record.End.Before(start) || !record.End.Before(end) || !message.At.Before(record.End) {
				continue
			}
			captured[key] = record
		}
	}
	withReminder := make(map[string]time.Time)
	for _, message := range messages {
		for _, jobID := range message.JobIDs {
			key := jobIdentity(message.Cluster, jobID)
			record, ok := captured[key]
			if !ok || !message.At.Before(record.End) {
				continue
			}
			if previous, ok := withReminder[key]; !ok || message.At.Before(previous) {
				withReminder[key] = message.At
			}
		}
	}
	users := make(map[string]struct{})
	remindedUsers := make(map[string]struct{})
	var leads []float64
	suppressed := make([]notificationSuppressedOOM, 0)
	for key, record := range captured {
		userKey := jobIdentity(record.Cluster, record.User)
		users[userKey] = struct{}{}
		if at, ok := withReminder[key]; ok {
			remindedUsers[userKey] = struct{}{}
			leads = append(leads, record.End.Sub(at).Seconds())
			continue
		}
		var currentAt *time.Time
		for _, message := range currentMessages {
			if message.Cluster != record.Cluster || !message.At.Before(record.End) || !containsString(message.JobIDs, record.JobID) {
				continue
			}
			at := message.At
			if currentAt == nil || at.Before(*currentAt) {
				currentAt = &at
			}
		}
		suppressed = append(suppressed, notificationSuppressedOOM{
			Cluster: record.Cluster, JobID: record.JobID, User: record.User, OOMTime: record.End,
			CurrentFirstNotification: currentAt,
			SuppressionReason:        "strategy_no_pre_oom_message",
		})
	}
	sort.Float64s(leads)
	var median, p90 *float64
	if len(leads) > 0 {
		medianValue := percentile(leads, 0.50)
		p90Value := percentile(leads, 0.90)
		median = &medianValue
		p90 = &p90Value
	}
	sort.Slice(suppressed, func(i, j int) bool {
		if suppressed[i].Cluster != suppressed[j].Cluster {
			return suppressed[i].Cluster < suppressed[j].Cluster
		}
		return suppressed[i].JobID < suppressed[j].JobID
	})
	return notificationOOMCoverageResult{
		CapturedJobs: len(captured), JobsWithReminder: len(withReminder), CapturedUsers: len(users), UsersWithReminder: len(remindedUsers),
		CapturedJobsWithoutReminder: len(captured) - len(withReminder), CapturedUsersWithoutReminder: len(users) - len(remindedUsers), MedianLeadSeconds: median, P90LeadSeconds: p90,
		SuppressedConfirmedOOM: suppressed,
	}
}

func buildNotificationCurrentBreakdown(points []riskPoint, decisions []notificationDecision, messages []notificationMessage, batches []notificationBatch, events []notificationRiskEvent, incidents []notificationNodeIncident) notificationCurrentBreakdown {
	result := notificationCurrentBreakdown{RiskPointCount: len(points), CurrentTheoreticalDecisions: len(decisions), CurrentNotificationBatches: len(batches), RiskEventCount: len(events)}
	batchJobNodes := make(map[string]map[string]map[string]struct{})
	for _, decision := range decisions {
		batchKey := notificationBatchKey(decision.Cluster, decision.User, decision.At)
		if batchJobNodes[batchKey] == nil {
			batchJobNodes[batchKey] = make(map[string]map[string]struct{})
		}
		jobKey := jobIdentity(decision.Cluster, decision.JobID)
		if batchJobNodes[batchKey][jobKey] == nil {
			batchJobNodes[batchKey][jobKey] = make(map[string]struct{})
		}
		batchJobNodes[batchKey][jobKey][notificationNodeKey(decision.Cluster, decision.Instance, decision.Node)] = struct{}{}
	}
	for _, batch := range batches {
		if batch.JobCount > 1 {
			result.CurrentBatchesWithMultipleJobs++
			result.CurrentJobsInMultiJobBatches += batch.JobCount
		}
		for _, nodes := range batchJobNodes[notificationBatchKey(batch.Cluster, batch.User, batch.At)] {
			if len(nodes) > 1 {
				result.CurrentBatchesWithSameJobMultipleNodes++
				result.CurrentJobsInMultiNodeBatches++
			}
		}
	}

	nodeCycleJobs := make(map[string]map[string]struct{})
	jobCycleNodes := make(map[string]map[string]struct{})
	for _, point := range points {
		nodeKey := notificationNodeKey(point.Cluster, point.Instance, point.Node) + "\x00" + point.At.Format(time.RFC3339)
		if nodeCycleJobs[nodeKey] == nil {
			nodeCycleJobs[nodeKey] = make(map[string]struct{})
		}
		nodeCycleJobs[nodeKey][jobIdentity(point.Cluster, point.JobID)] = struct{}{}
		jobKey := jobIdentity(point.Cluster, point.JobID) + "\x00" + point.At.Format(time.RFC3339)
		if jobCycleNodes[jobKey] == nil {
			jobCycleNodes[jobKey] = make(map[string]struct{})
		}
		jobCycleNodes[jobKey][notificationNodeKey(point.Cluster, point.Instance, point.Node)] = struct{}{}
	}
	for _, jobs := range nodeCycleJobs {
		if len(jobs) > 1 {
			result.SameNodeSameCycleGroups++
			result.JobsInSameNodeSameCycleGroups += len(jobs)
		}
	}
	for _, nodes := range jobCycleNodes {
		if len(nodes) > 1 {
			result.SameJobMultiNodeCycles++
			result.JobsInSameJobMultiNodeCycles++
		}
	}

	for _, event := range events {
		result.RiskCyclesAcrossEvents += event.CycleCount
		if event.CycleCount > 1 {
			result.RiskEventsWithMultipleCycles++
		}
	}
	jobTimes := make(map[string][]time.Time)
	for _, point := range points {
		jobTimes[jobIdentity(point.Cluster, point.JobID)] = append(jobTimes[jobIdentity(point.Cluster, point.JobID)], point.At)
	}
	for _, times := range jobTimes {
		sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
		unique := times[:0]
		for _, at := range times {
			if len(unique) == 0 || !unique[len(unique)-1].Equal(at) {
				unique = append(unique, at)
			}
		}
		if len(unique) > 1 {
			result.JobsWithMultipleRiskCycles++
		}
		if len(unique) > 1 && unique[len(unique)-1].Sub(unique[0]) >= cooldown {
			result.JobsWithRiskSpanAtLeast12h++
		}
	}

	byJob := make(map[string][]notificationMessage)
	byIncident := make(map[string][]notificationMessage)
	for _, message := range messages {
		for _, jobID := range message.JobIDs {
			byJob[jobIdentity(message.Cluster, jobID)] = append(byJob[jobIdentity(message.Cluster, jobID)], message)
		}
		for _, incidentID := range message.NodeIncidentIDs {
			byIncident[incidentID] = append(byIncident[incidentID], message)
		}
	}
	for _, jobMessages := range byJob {
		if len(jobMessages) > 1 {
			result.RepeatedNotificationJobs++
			result.RepeatedNotificationMessages += len(jobMessages) - 1
		}
		sortNotificationMessages(jobMessages)
		for index := 1; index < len(jobMessages); index++ {
			previous, current := jobMessages[index-1], jobMessages[index]
			if sharesString(previous.NodeIncidentIDs, current.NodeIncidentIDs) {
				result.RepeatedMessagesWithinSameNodeIncident++
				if current.At.Sub(previous.At) >= cooldown {
					result.CooldownExpiredPersistentRiskMessages++
				}
			}
		}
	}
	for _, incidentMessages := range byIncident {
		if len(incidentMessages) > 1 {
			result.NodeIncidentsWithRepeatedMessages++
		}
	}
	_ = incidents
	return result
}

func sharesString(left, right []string) bool {
	for _, leftValue := range left {
		for _, rightValue := range right {
			if leftValue != "" && leftValue == rightValue {
				return true
			}
		}
	}
	return false
}

func notificationPointKey(point riskPoint) string {
	return notificationNodeKey(point.Cluster, point.Instance, point.Node) + "\x00" + point.User + "\x00" + point.JobID + "\x00" + point.At.Format(time.RFC3339Nano)
}

func notificationDecisionPointKey(decision notificationDecision) string {
	return notificationNodeKey(decision.Cluster, decision.Instance, decision.Node) + "\x00" + decision.User + "\x00" + decision.JobID + "\x00" + decision.At.Format(time.RFC3339Nano)
}

func notificationNodeKey(cluster, instance, node string) string {
	return strings.Join([]string{strings.TrimSpace(cluster), strings.TrimSpace(instance), strings.TrimSpace(node)}, "\x00")
}

func splitNotificationNodeKey(key string) (string, string, string) {
	parts := strings.SplitN(key, "\x00", 3)
	if len(parts) != 3 {
		return "", "", ""
	}
	return parts[0], parts[1], parts[2]
}

func safeRatioFloat(numerator, denominator int) float64 {
	if denominator <= 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}
