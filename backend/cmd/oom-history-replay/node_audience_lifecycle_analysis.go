package main

import (
	"sort"
	"strings"
	"time"
)

type nodeAudienceLifecycleAnalysisReport struct {
	AnalysisWindow string                               `json:"analysis_window"`
	ReadOnly       bool                                 `json:"read_only"`
	Variants       []nodeAudienceLifecycleVariantReport `json:"variants"`
	Definitions    map[string]string                    `json:"definitions"`
}

type nodeAudienceLifecycleVariantReport struct {
	Name     string                              `json:"name"`
	Policies []nodeAudienceLifecyclePolicyReport `json:"policies"`
}

type nodeAudienceLifecyclePolicyReport struct {
	PolicyName                                   string                                `json:"policy_name"`
	Description                                  string                                `json:"description"`
	CandidateRiskPointCount                      int                                   `json:"candidate_risk_point_count"`
	NodeIncidentCount                            int                                   `json:"node_incident_count"`
	TheoreticalUserNotificationCount             int                                   `json:"theoretical_user_notification_count"`
	ReferenceIncidentStartOnlyNotificationCount  int                                   `json:"reference_incident_start_only_notification_count"`
	NotificationDeltaVsReference                 int                                   `json:"notification_delta_vs_reference"`
	NotificationReductionVsPolicyA               int                                   `json:"notification_reduction_vs_policy_a"`
	AverageAffectedUsersPerIncident              float64                               `json:"average_affected_users_per_incident"`
	AverageAffectedJobsPerIncident               float64                               `json:"average_affected_jobs_per_incident"`
	MaxAffectedUsersPerIncident                  int                                   `json:"max_affected_users_per_incident"`
	UniqueNotificationUsers                      int                                   `json:"unique_notification_users"`
	AverageNotificationsPerUser                  float64                               `json:"average_notifications_per_user"`
	MaxNotificationsPerUser                      int                                   `json:"max_notifications_per_user"`
	IncompleteAudienceIncidentCount              int                                   `json:"incomplete_audience_incident_count"`
	LateAffectedUserEntryCount                   int                                   `json:"late_affected_user_entry_count"`
	LateUserEntryNotificationCount               int                                   `json:"late_user_entry_notification_count"`
	LateUserEntryNotNotifiedCount                int                                   `json:"late_user_entry_not_notified_count"`
	PotentialOverMergedIncidentCount             int                                   `json:"potential_over_merged_incident_count"`
	PotentialOverMergedGapCount                  int                                   `json:"potential_over_merged_gap_count"`
	ProbableNodeOOMJobs                          int                                   `json:"probable_node_memory_exhaustion_jobs"`
	ProbableNodeOOMJobsWithEarlyIncident         int                                   `json:"probable_node_oom_jobs_with_early_incident"`
	ProbableNodeOOMJobsWithPreOOMNotification    int                                   `json:"probable_node_oom_jobs_with_pre_oom_notification"`
	ProbableNodeOOMJobsWithoutPreOOMNotification int                                   `json:"probable_node_oom_jobs_without_pre_oom_notification"`
	EarlyNodeIncidentRate                        float64                               `json:"early_node_incident_rate"`
	PreOOMNotificationRate                       float64                               `json:"pre_oom_notification_rate"`
	FocusUser                                    string                                `json:"focus_user"`
	FocusUserNotificationCount                   int                                   `json:"focus_user_notification_count"`
	FocusUserIncidentCount                       int                                   `json:"focus_user_incident_count"`
	FocusUserDistinctNodeCount                   int                                   `json:"focus_user_distinct_node_count"`
	FocusUserDistinctJobCount                    int                                   `json:"focus_user_distinct_job_count"`
	FocusUserPersistentIncidentCount             int                                   `json:"focus_user_persistent_incident_count"`
	FocusUserMessagesFromPersistentIncidents     int                                   `json:"focus_user_messages_from_persistent_incidents"`
	CrossNodeAggregation                         []nodeAudienceCrossNodeWindowReport   `json:"cross_node_aggregation"`
	Incidents                                    []nodeAudienceLifecycleIncidentReport `json:"incidents"`
}

type nodeAudienceLifecycleIncidentReport struct {
	ID                             string    `json:"id"`
	Cluster                        string    `json:"cluster"`
	Instance                       string    `json:"instance"`
	Node                           string    `json:"node"`
	Start                          time.Time `json:"start"`
	End                            time.Time `json:"end"`
	RiskPointCount                 int       `json:"risk_point_count"`
	RiskCycleCount                 int       `json:"risk_cycle_count"`
	AffectedJobCount               int       `json:"affected_job_count"`
	AffectedUserCount              int       `json:"affected_user_count"`
	NotifiedUserCount              int       `json:"notified_user_count"`
	NotificationCount              int       `json:"notification_count"`
	LateAffectedUserEntryCount     int       `json:"late_affected_user_entry_count"`
	LateUserEntryNotificationCount int       `json:"late_user_entry_notification_count"`
	AudienceSnapshotComplete       bool      `json:"audience_snapshot_complete"`
	PotentialOverMerged            bool      `json:"potential_over_merged"`
	PotentialOverMergedGapCount    int       `json:"potential_over_merged_gap_count"`
}

type nodeAudienceCrossNodeWindowReport struct {
	WindowMinutes                             int     `json:"window_minutes"`
	UnmergedNotificationCount                 int     `json:"unmerged_notification_count"`
	MergedMessageCount                        int     `json:"merged_message_count"`
	MessagesReduced                           int     `json:"messages_reduced"`
	AverageNotificationsPerUser               float64 `json:"average_notifications_per_user"`
	MaxNotificationsPerUser                   int     `json:"max_notifications_per_user"`
	FocusUserNotificationCount                int     `json:"focus_user_notification_count"`
	ProbableNodeOOMJobsWithPreOOMNotification int     `json:"probable_node_oom_jobs_with_pre_oom_notification"`
	FirstNotificationDelaySeconds             float64 `json:"first_notification_delay_seconds"`
	DelayedFirstCriticalNotificationCount     int     `json:"delayed_first_critical_notification_count"`
}

type nodeAudienceLifecyclePolicy struct {
	Name                string
	Description         string
	MissingCycles       int
	RequireNodeRecovery bool
	RecoveryThreshold   float64
}

type nodeAudienceLifecycleIncidentWork struct {
	ID                     string
	Cluster                string
	Instance               string
	Node                   string
	Start                  time.Time
	End                    time.Time
	Points                 []riskPoint
	PotentialOverMerged    bool
	PotentialOverMergeGaps int
}

type nodeAudienceUserNotification struct {
	At         time.Time
	Cluster    string
	Instance   string
	Node       string
	IncidentID string
	User       string
	JobIDs     []string
	Critical   bool
	Kind       string
}

type nodeAudienceMergedMessage struct {
	At      time.Time
	Cluster string
	User    string
	Kind    string
	Nodes   map[string]struct{}
	JobIDs  map[string]struct{}
}

type nodeAudienceSnapshot struct {
	Jobs     []nodeAudienceJobReport
	Users    []string
	Complete bool
}

func analyzeNodeAudienceLifecycleVariants(
	pointsByVariant map[string][]riskPoint,
	usage seriesIndex,
	cgroupSeriesHistory cgroupSeriesIndex,
	records map[string]jobRecord,
	groundTruth oomGroundTruthReport,
	previous nodeAudienceAnalysisReport,
	start, end time.Time,
) nodeAudienceLifecycleAnalysisReport {
	previousCounts := make(map[string]int)
	for _, variant := range previous.Variants {
		previousCounts[variant.Name] = variant.TheoreticalNotificationBatches
	}
	variantNames := make([]string, 0, len(pointsByVariant))
	for name := range pointsByVariant {
		variantNames = append(variantNames, name)
	}
	sort.Strings(variantNames)
	result := nodeAudienceLifecycleAnalysisReport{
		AnalysisWindow: start.UTC().Format(time.RFC3339) + " to " + end.UTC().Format(time.RFC3339),
		ReadOnly:       true,
		Definitions: map[string]string{
			"audience":   "每个风险周期读取该节点当时可确认的全部 RUNNING affected jobs/users；同一用户在同一 active incident 内只在首次进入时通知一次。",
			"new_user":   "用户在已有 active incident 期间首次出现在可确认 affected_users 集合中时，产生一次用户通知；贡献 Job 变化不会重新通知已通知用户。",
			"policy_A":   "风险点间隔大于 5 分钟开始新 incident。",
			"policy_B":   "连续 3 个 5 分钟检测周期无风险后关闭；下一次风险点通常与上次风险点相隔 20 分钟才建立新 incident。",
			"policy_C":   "连续 6 个 5 分钟检测周期无风险后关闭；下一次风险点通常与上次风险点相隔 35 分钟才建立新 incident。",
			"policy_D":   "连续 2 或 3 个无风险周期，并且期间观察到节点 usage <80%，才关闭；缺少恢复样本时不猜测关闭。",
			"over_merge": "仅是诊断候选：同一 incident 内出现 >5 分钟风险空档且期间 node usage 曾低于 80%；这不能单独证明两个事件因果独立。",
			"cross_node": "用户级 leading window：第一条风险立即产生消息，窗口内后续节点风险进入摘要；窗口结束时仅在有新增事件时追加摘要，不延迟第一条消息。",
		},
	}
	policies := []nodeAudienceLifecyclePolicy{
		{Name: "A_gap_gt_5m", Description: "当前定义：风险点间隔 >5 分钟即关闭旧 Incident。", MissingCycles: 1},
		{Name: "B_15m_no_risk", Description: "连续 3 个 5 分钟周期无风险后关闭。", MissingCycles: 3},
		{Name: "C_30m_no_risk", Description: "连续 6 个 5 分钟周期无风险后关闭。", MissingCycles: 6},
		{Name: "D_2cycles_node_usage_lt_80pct", Description: "连续至少 2 个无风险周期，且期间节点 usage <80% 才关闭。", MissingCycles: 2, RequireNodeRecovery: true, RecoveryThreshold: 0.80},
		{Name: "D_3cycles_node_usage_lt_80pct", Description: "连续至少 3 个无风险周期，且期间节点 usage <80% 才关闭。", MissingCycles: 3, RequireNodeRecovery: true, RecoveryThreshold: 0.80},
	}
	for _, name := range variantNames {
		valid := make([]riskPoint, 0, len(pointsByVariant[name]))
		for _, point := range dedupeRiskPoints(pointsByVariant[name]) {
			if riskPointWithinRecordedRun(point, records) {
				valid = append(valid, point)
			}
		}
		variant := nodeAudienceLifecycleVariantReport{Name: name}
		policyA := 0
		for _, policy := range policies {
			item := simulateNodeAudienceLifecyclePolicy(name, valid, usage, cgroupSeriesHistory, records, groundTruth, policy, previousCounts[name], start, end)
			if policy.Name == "A_gap_gt_5m" {
				policyA = item.TheoreticalUserNotificationCount
			}
			variant.Policies = append(variant.Policies, item)
		}
		for index := range variant.Policies {
			variant.Policies[index].NotificationReductionVsPolicyA = policyA - variant.Policies[index].TheoreticalUserNotificationCount
		}
		result.Variants = append(result.Variants, variant)
	}
	return result
}

func simulateNodeAudienceLifecyclePolicy(
	variantName string,
	points []riskPoint,
	usage seriesIndex,
	history cgroupSeriesIndex,
	records map[string]jobRecord,
	groundTruth oomGroundTruthReport,
	policy nodeAudienceLifecyclePolicy,
	referenceCount int,
	start, end time.Time,
) nodeAudienceLifecyclePolicyReport {
	incidents := buildNodeAudienceLifecycleIncidents(points, usage, policy)
	snapshotCache := make(map[string]nodeAudienceSnapshot)
	events := make([]nodeAudienceUserNotification, 0)
	incidentReports := make([]nodeAudienceLifecycleIncidentReport, 0, len(incidents))
	userCounts := make(map[string]int)
	userNodes := make(map[string]map[string]struct{})
	userJobs := make(map[string]map[string]struct{})
	userIncidents := make(map[string]map[string]struct{})
	userPersistent := make(map[string]map[string]struct{})
	userPersistentMessages := make(map[string]int)
	totalAffectedUsers := 0
	totalAffectedJobs := 0
	maxAffectedUsers := 0
	incompleteCount := 0
	lateEntries := 0
	lateNotified := 0
	potentialOverMergedIncidents := 0
	potentialOverMergedGaps := 0
	for _, incident := range incidents {
		notifiedUsers := make(map[string]struct{})
		allUsers := make(map[string]struct{})
		allJobs := make(map[string]struct{})
		initialUsers := make(map[string]struct{})
		incidentEvents := 0
		incidentLateEntries := 0
		incidentLateNotified := 0
		complete := true
		firstPoint := true
		for _, point := range incident.Points {
			snapshot := nodeAudienceSnapshotForPoint(point, history, records, snapshotCache)
			if !snapshot.Complete {
				complete = false
			}
			currentUsers := make(map[string]struct{})
			jobsByUser := make(map[string][]string)
			for _, job := range snapshot.Jobs {
				currentUsers[job.User] = struct{}{}
				allUsers[job.User] = struct{}{}
				allJobs[replayMetricKey(job.User, job.JobID)] = struct{}{}
				jobsByUser[job.User] = append(jobsByUser[job.User], job.JobID)
				userKey := point.Cluster + "\x00" + job.User
				if userNodes[userKey] == nil {
					userNodes[userKey] = make(map[string]struct{})
				}
				userNodes[userKey][point.Node] = struct{}{}
				if userJobs[userKey] == nil {
					userJobs[userKey] = make(map[string]struct{})
				}
				userJobs[userKey][job.JobID] = struct{}{}
				if userIncidents[userKey] == nil {
					userIncidents[userKey] = make(map[string]struct{})
				}
				userIncidents[userKey][incident.ID] = struct{}{}
			}
			if firstPoint {
				for user := range currentUsers {
					initialUsers[user] = struct{}{}
				}
				firstPoint = false
			}
			for user := range currentUsers {
				if _, alreadyNotified := notifiedUsers[user]; alreadyNotified {
					continue
				}
				if _, wasInitial := initialUsers[user]; !wasInitial {
					incidentLateEntries++
					lateEntries++
					incidentLateNotified++
					lateNotified++
				}
				notifiedUsers[user] = struct{}{}
				jobIDs := uniqueSortedStrings(jobsByUser[user])
				events = append(events, nodeAudienceUserNotification{At: point.At, Cluster: point.Cluster, Instance: point.Instance, Node: point.Node, IncidentID: incident.ID, User: user, JobIDs: jobIDs, Critical: nodeAudiencePointCritical(point, usage), Kind: "audience"})
				incidentEvents++
				key := point.Cluster + "\x00" + user
				userCounts[key]++
				if userNodes[key] == nil {
					userNodes[key] = make(map[string]struct{})
				}
				userNodes[key][point.Node] = struct{}{}
				if userJobs[key] == nil {
					userJobs[key] = make(map[string]struct{})
				}
				for _, jobID := range jobIDs {
					userJobs[key][jobID] = struct{}{}
				}
				if incident.End.Sub(incident.Start) >= 5*time.Minute || nodeAudienceRiskCycleCount(incident.Points) >= 2 {
					if userPersistent[key] == nil {
						userPersistent[key] = make(map[string]struct{})
					}
					if _, seen := userPersistent[key][incident.ID]; !seen {
						userPersistent[key][incident.ID] = struct{}{}
					}
					userPersistentMessages[key]++
				}
			}
		}
		if len(allUsers) > maxAffectedUsers {
			maxAffectedUsers = len(allUsers)
		}
		totalAffectedUsers += len(allUsers)
		totalAffectedJobs += len(allJobs)
		if !complete {
			incompleteCount++
		}
		if incident.PotentialOverMerged {
			potentialOverMergedIncidents++
			potentialOverMergedGaps += incident.PotentialOverMergeGaps
		}
		incidentReports = append(incidentReports, nodeAudienceLifecycleIncidentReport{
			ID: incident.ID, Cluster: incident.Cluster, Instance: incident.Instance, Node: incident.Node,
			Start: incident.Start, End: incident.End, RiskPointCount: len(incident.Points),
			RiskCycleCount: nodeAudienceRiskCycleCount(incident.Points), AffectedJobCount: len(allJobs),
			AffectedUserCount: len(allUsers), NotifiedUserCount: len(notifiedUsers), NotificationCount: incidentEvents,
			LateAffectedUserEntryCount: incidentLateEntries, LateUserEntryNotificationCount: incidentLateNotified,
			AudienceSnapshotComplete: complete, PotentialOverMerged: incident.PotentialOverMerged,
			PotentialOverMergedGapCount: incident.PotentialOverMergeGaps,
		})
	}
	result := nodeAudienceLifecyclePolicyReport{
		PolicyName: policy.Name, Description: policy.Description, CandidateRiskPointCount: len(points), NodeIncidentCount: len(incidents),
		TheoreticalUserNotificationCount: len(events), ReferenceIncidentStartOnlyNotificationCount: referenceCount,
		NotificationDeltaVsReference: len(events) - referenceCount, AverageAffectedUsersPerIncident: safeRatioFloat(totalAffectedUsers, len(incidents)),
		AverageAffectedJobsPerIncident: safeRatioFloat(totalAffectedJobs, len(incidents)), MaxAffectedUsersPerIncident: maxAffectedUsers,
		UniqueNotificationUsers: len(userCounts), IncompleteAudienceIncidentCount: incompleteCount, LateAffectedUserEntryCount: lateEntries,
		LateUserEntryNotificationCount: lateNotified, LateUserEntryNotNotifiedCount: lateEntries - lateNotified,
		PotentialOverMergedIncidentCount: potentialOverMergedIncidents, PotentialOverMergedGapCount: potentialOverMergedGaps,
		ProbableNodeOOMJobs: groundTruth.ClassCounts["probable_node_memory_exhaustion"], FocusUser: "hanhai22/compphys_08",
		Incidents: incidentReports,
	}
	for _, count := range userCounts {
		if count > result.MaxNotificationsPerUser {
			result.MaxNotificationsPerUser = count
		}
		result.AverageNotificationsPerUser += float64(count)
	}
	if result.UniqueNotificationUsers > 0 {
		result.AverageNotificationsPerUser /= float64(result.UniqueNotificationUsers)
	}
	key := "hanhai22\x00compphys_08"
	result.FocusUserNotificationCount = userCounts[key]
	result.FocusUserDistinctNodeCount = len(userNodes[key])
	result.FocusUserDistinctJobCount = len(userJobs[key])
	result.FocusUserIncidentCount = len(userIncidents[key])
	result.FocusUserPersistentIncidentCount = len(userPersistent[key])
	result.FocusUserMessagesFromPersistentIncidents = userPersistentMessages[key]
	fillNodeAudienceLifecycleOOMCoverage(&result, events, incidentReports, groundTruth)
	for _, window := range []time.Duration{5 * time.Minute, 10 * time.Minute} {
		result.CrossNodeAggregation = append(result.CrossNodeAggregation, simulateNodeAudienceCrossNodeWindow(events, window, groundTruth, result.FocusUser))
	}
	_ = variantName
	_ = start
	_ = end
	return result
}

func buildNodeAudienceLifecycleIncidents(points []riskPoint, usage seriesIndex, policy nodeAudienceLifecyclePolicy) []nodeAudienceLifecycleIncidentWork {
	byNode := make(map[string][]riskPoint)
	for _, point := range points {
		key := notificationNodeKey(point.Cluster, point.Instance, point.Node)
		byNode[key] = append(byNode[key], point)
	}
	keys := make([]string, 0, len(byNode))
	for key := range byNode {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]nodeAudienceLifecycleIncidentWork, 0)
	for _, key := range keys {
		nodePoints := byNode[key]
		sort.Slice(nodePoints, func(i, j int) bool {
			if !nodePoints[i].At.Equal(nodePoints[j].At) {
				return nodePoints[i].At.Before(nodePoints[j].At)
			}
			return nodePoints[i].JobID < nodePoints[j].JobID
		})
		cluster, instance, node := splitNotificationNodeKey(key)
		var current *nodeAudienceLifecycleIncidentWork
		var last time.Time
		for _, point := range nodePoints {
			startNew := current == nil
			if current != nil {
				startNew = nodeAudienceLifecycleBoundary(last, point.At, usage[seriesKey(cluster, instance)], policy)
			}
			if startNew {
				item := nodeAudienceLifecycleIncidentWork{
					ID: "lifecycle-incident:" + key + ":" + point.At.Format(time.RFC3339), Cluster: cluster, Instance: instance, Node: node,
					Start: point.At, End: point.At, Points: []riskPoint{point},
				}
				result = append(result, item)
				current = &result[len(result)-1]
			} else {
				if point.At.Sub(last) > 5*time.Minute && hasNodeUsageBelowBetween(usage[seriesKey(cluster, instance)], last, point.At, 0.80) {
					current.PotentialOverMerged = true
					current.PotentialOverMergeGaps++
				}
				current.Points = append(current.Points, point)
				if point.At.After(current.End) {
					current.End = point.At
				}
			}
			last = point.At
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Start.Before(result[j].Start) })
	return result
}

func nodeAudienceLifecycleBoundary(last, next time.Time, values []sample, policy nodeAudienceLifecyclePolicy) bool {
	gap := next.Sub(last)
	if policy.Name == "A_gap_gt_5m" {
		return gap > 5*time.Minute
	}
	minimumGap := time.Duration(policy.MissingCycles+1) * 5 * time.Minute
	if gap < minimumGap {
		return false
	}
	if policy.RequireNodeRecovery {
		return hasNodeUsageBelowBetween(values, last, next, policy.RecoveryThreshold)
	}
	return true
}

func hasNodeUsageBelowBetween(values []sample, start, end time.Time, threshold float64) bool {
	for _, value := range values {
		if value.At.After(start) && value.At.Before(end) && value.Value >= 0 && value.Value < threshold {
			return true
		}
	}
	return false
}

func nodeAudienceSnapshotForPoint(point riskPoint, history cgroupSeriesIndex, records map[string]jobRecord, cache map[string]nodeAudienceSnapshot) nodeAudienceSnapshot {
	key := replayMetricKey(point.Cluster, point.Instance, point.At.Format(time.RFC3339))
	if snapshot, ok := cache[key]; ok {
		return snapshot
	}
	work := nodeAudienceIncidentWork{ID: "snapshot:" + key, Cluster: point.Cluster, Instance: point.Instance, Node: point.Node, Start: point.At, End: point.At, Points: []riskPoint{point}}
	jobs, missing := collectNodeAudienceJobs(work, history, records)
	snapshot := nodeAudienceSnapshot{Jobs: jobs, Complete: len(missing) == 0 && len(jobs) > 0}
	for _, job := range jobs {
		snapshot.Users = append(snapshot.Users, job.User)
	}
	snapshot.Users = uniqueSortedStrings(snapshot.Users)
	cache[key] = snapshot
	return snapshot
}

func fillNodeAudienceLifecycleOOMCoverage(result *nodeAudienceLifecyclePolicyReport, events []nodeAudienceUserNotification, incidents []nodeAudienceLifecycleIncidentReport, groundTruth oomGroundTruthReport) {
	for _, job := range groundTruth.Jobs {
		if job.Classification != "probable_node_memory_exhaustion" || job.OOMTime.IsZero() {
			continue
		}
		early, notified := false, false
		for _, incident := range incidents {
			if incident.Cluster == job.Cluster && incident.Start.Before(job.OOMTime) && nodeAudienceJobUsesIncidentNode(job, incident.Node) {
				early = true
			}
		}
		for _, event := range events {
			if event.Cluster == job.Cluster && event.User == job.User && event.At.Before(job.OOMTime) && nodeAudienceJobUsesIncidentNode(job, event.Node) {
				notified = true
				break
			}
		}
		if early {
			result.ProbableNodeOOMJobsWithEarlyIncident++
		}
		if notified {
			result.ProbableNodeOOMJobsWithPreOOMNotification++
		}
	}
	result.ProbableNodeOOMJobsWithoutPreOOMNotification = result.ProbableNodeOOMJobs - result.ProbableNodeOOMJobsWithPreOOMNotification
	if result.ProbableNodeOOMJobs > 0 {
		result.EarlyNodeIncidentRate = float64(result.ProbableNodeOOMJobsWithEarlyIncident) / float64(result.ProbableNodeOOMJobs)
		result.PreOOMNotificationRate = float64(result.ProbableNodeOOMJobsWithPreOOMNotification) / float64(result.ProbableNodeOOMJobs)
	}
}

func simulateNodeAudienceCrossNodeWindow(events []nodeAudienceUserNotification, window time.Duration, groundTruth oomGroundTruthReport, focusUser string) nodeAudienceCrossNodeWindowReport {
	byUser := make(map[string][]nodeAudienceUserNotification)
	for _, event := range events {
		byUser[event.Cluster+"\x00"+event.User] = append(byUser[event.Cluster+"\x00"+event.User], event)
	}
	messages := make([]nodeAudienceMergedMessage, 0)
	for _, userEvents := range byUser {
		sort.Slice(userEvents, func(i, j int) bool { return userEvents[i].At.Before(userEvents[j].At) })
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
	sort.Slice(messages, func(i, j int) bool { return messages[i].At.Before(messages[j].At) })
	userCounts := make(map[string]int)
	focusKey := strings.ReplaceAll(focusUser, "/", "\x00")
	focusCount := 0
	for _, message := range messages {
		key := message.Cluster + "\x00" + message.User
		userCounts[key]++
		if key == focusKey {
			focusCount++
		}
	}
	result := nodeAudienceCrossNodeWindowReport{WindowMinutes: int(window / time.Minute), UnmergedNotificationCount: len(events), MergedMessageCount: len(messages), MessagesReduced: len(events) - len(messages), FocusUserNotificationCount: focusCount}
	if len(userCounts) > 0 {
		result.AverageNotificationsPerUser = float64(len(messages)) / float64(len(userCounts))
	}
	for _, count := range userCounts {
		if count > result.MaxNotificationsPerUser {
			result.MaxNotificationsPerUser = count
		}
	}
	for _, job := range groundTruth.Jobs {
		if job.Classification != "probable_node_memory_exhaustion" || job.OOMTime.IsZero() {
			continue
		}
		matchedJob := false
		for _, message := range messages {
			if message.Cluster != job.Cluster || message.User != job.User || !message.At.Before(job.OOMTime) {
				continue
			}
			for node := range message.Nodes {
				if nodeAudienceJobUsesIncidentNode(job, node) {
					matchedJob = true
					break
				}
			}
			if matchedJob {
				break
			}
		}
		if matchedJob {
			result.ProbableNodeOOMJobsWithPreOOMNotification++
		}
	}
	// Leading-window aggregation sends the first event immediately; therefore
	// this diagnostic remains zero by construction and is not an assumption
	// that future summaries are immediate.
	result.FirstNotificationDelaySeconds = 0
	result.DelayedFirstCriticalNotificationCount = 0
	return result
}

func nodeAudiencePointCritical(point riskPoint, usage seriesIndex) bool {
	value, ok := valueNear(usage[seriesKey(point.Cluster, point.Instance)], point.At, 90*time.Second)
	return ok && value >= 0.95
}

func nodeAudienceJobSet(jobIDs []string) map[string]struct{} {
	result := make(map[string]struct{}, len(jobIDs))
	for _, jobID := range jobIDs {
		result[jobID] = struct{}{}
	}
	return result
}

func nodeAudienceSummaryMessage(events []nodeAudienceUserNotification, at time.Time) nodeAudienceMergedMessage {
	if len(events) == 0 {
		return nodeAudienceMergedMessage{At: at, Nodes: map[string]struct{}{}, JobIDs: map[string]struct{}{}}
	}
	result := nodeAudienceMergedMessage{At: at, Cluster: events[0].Cluster, User: events[0].User, Kind: events[0].Kind, Nodes: map[string]struct{}{}, JobIDs: map[string]struct{}{}}
	for _, event := range events {
		if result.Kind != event.Kind {
			result.Kind = "mixed"
		}
		result.Nodes[event.Node] = struct{}{}
		for _, jobID := range event.JobIDs {
			result.JobIDs[jobID] = struct{}{}
		}
	}
	return result
}

func uniqueSortedStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			seen[value] = struct{}{}
		}
	}
	result := make([]string, 0, len(seen))
	for value := range seen {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}
