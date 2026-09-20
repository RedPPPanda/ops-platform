package main

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// nodeAudienceAnalysisReport is an offline-only comparison of the audience
// model for a node-level risk.  It deliberately does not read or write
// production State/Notification records and never calls a sender.
type nodeAudienceAnalysisReport struct {
	AnalysisWindow     string                      `json:"analysis_window"`
	ReadOnly           bool                        `json:"read_only"`
	Rule               string                      `json:"rule"`
	ComparisonBaseline string                      `json:"comparison_baseline"`
	Variants           []nodeAudienceVariantReport `json:"variants"`
	Definitions        map[string]string           `json:"definitions"`
}

type nodeAudienceVariantReport struct {
	Name                                         string                       `json:"name"`
	Description                                  string                       `json:"description"`
	CandidateRiskPointCount                      int                          `json:"candidate_risk_point_count"`
	NodeIncidentCount                            int                          `json:"node_incident_count"`
	IncidentsWithAffectedJobs                    int                          `json:"incidents_with_affected_jobs"`
	IncidentsWithIncompleteAudienceData          int                          `json:"incidents_with_incomplete_audience_data"`
	TotalAffectedJobsAtIncidentStart             int                          `json:"total_affected_jobs_at_incident_start"`
	TotalAffectedUsersAtIncidentStart            int                          `json:"total_affected_users_at_incident_start"`
	AverageAffectedJobsPerIncident               float64                      `json:"average_affected_jobs_per_incident"`
	AverageAffectedUsersPerIncident              float64                      `json:"average_affected_users_per_incident"`
	AverageAffectedJobsPerObservedIncident       float64                      `json:"average_affected_jobs_per_observed_incident"`
	AverageAffectedUsersPerObservedIncident      float64                      `json:"average_affected_users_per_observed_incident"`
	MaxAffectedUsersPerIncident                  int                          `json:"max_affected_users_per_incident"`
	TheoreticalNotificationBatches               int                          `json:"theoretical_notification_batches"`
	NotificationBatchesFromCompleteSnapshots     int                          `json:"notification_batches_from_complete_snapshots"`
	NotificationBatchesFromIncompleteSnapshots   int                          `json:"notification_batches_from_incomplete_snapshots"`
	UniqueNotificationUsers                      int                          `json:"unique_notification_users"`
	AverageNotificationsPerUser                  float64                      `json:"average_notifications_per_user"`
	MaxNotificationsPerUser                      int                          `json:"max_notifications_per_user"`
	JobLevelNotificationBatches                  int                          `json:"job_level_notification_batches_same_replay"`
	NotificationBatchDeltaVsJobLevel             int                          `json:"notification_batch_delta_vs_job_level"`
	NotificationBatchIncreaseVsJobLevel          bool                         `json:"notification_batch_increase_vs_job_level"`
	MultiJobIncidentCount                        int                          `json:"multi_job_incident_count"`
	MultiUserIncidentCount                       int                          `json:"multi_user_incident_count"`
	MultiJobIncidentsWithCompleteAudience        int                          `json:"multi_job_incidents_with_complete_audience"`
	MultiJobIncidentsWithNonContributorUsers     int                          `json:"multi_job_incidents_with_non_contributor_users"`
	NonContributorAffectedUserCount              int                          `json:"non_contributor_affected_user_count"`
	ProbableNodeOOMJobs                          int                          `json:"probable_node_memory_exhaustion_jobs"`
	ProbableNodeOOMJobsWithEarlyIncident         int                          `json:"probable_node_oom_jobs_with_early_node_incident"`
	ProbableNodeOOMJobsWithPreOOMNotification    int                          `json:"probable_node_oom_jobs_with_pre_oom_notification"`
	ProbableNodeOOMUsersWithPreOOMNotification   int                          `json:"probable_node_oom_users_with_pre_oom_notification"`
	ProbableNodeOOMJobsWithoutPreOOMNotification int                          `json:"probable_node_oom_jobs_without_pre_oom_notification"`
	EarlyNodeIncidentRate                        float64                      `json:"early_node_incident_rate"`
	PreOOMNotificationRate                       float64                      `json:"pre_oom_notification_rate"`
	AudienceCoverageRate                         float64                      `json:"audience_coverage_rate"`
	Incidents                                    []nodeAudienceIncidentReport `json:"incidents"`
}

type nodeAudienceIncidentReport struct {
	ID                         string                  `json:"id"`
	Cluster                    string                  `json:"cluster"`
	Instance                   string                  `json:"instance"`
	Node                       string                  `json:"node"`
	Start                      time.Time               `json:"start"`
	End                        time.Time               `json:"end"`
	RiskPointCount             int                     `json:"risk_point_count"`
	RiskCycleCount             int                     `json:"risk_cycle_count"`
	AffectedJobs               []nodeAudienceJobReport `json:"affected_jobs"`
	AffectedUsers              []string                `json:"affected_users"`
	NotificationUsers          []string                `json:"notification_users"`
	NotificationBatchCount     int                     `json:"notification_batch_count"`
	AudienceSnapshotComplete   bool                    `json:"audience_snapshot_complete"`
	MissingAudienceDataReasons []string                `json:"missing_audience_data_reasons,omitempty"`
	NonContributorUsers        []string                `json:"non_contributor_users,omitempty"`
	ContributorJobIDs          []string                `json:"contributor_job_ids,omitempty"`
}

type nodeAudienceJobReport struct {
	JobID                  string   `json:"job_id"`
	User                   string   `json:"user"`
	ArrayDisplayID         string   `json:"array_display_id,omitempty"`
	InternalJobIDs         []string `json:"internal_job_ids,omitempty"`
	CurrentMemoryBytes     *float64 `json:"current_memory_bytes,omitempty"`
	Growth5mBytes          *float64 `json:"growth_5m_bytes,omitempty"`
	Growth10mBytes         *float64 `json:"growth_10m_bytes,omitempty"`
	Growth20mBytes         *float64 `json:"growth_20m_bytes,omitempty"`
	PredictedGrowthBytes   *float64 `json:"predicted_growth_bytes,omitempty"`
	PositiveGrowthShare5m  *float64 `json:"positive_growth_share_5m,omitempty"`
	PositiveGrowthShare10m *float64 `json:"positive_growth_share_10m,omitempty"`
	HistoryComplete5m      bool     `json:"history_complete_5m"`
	HistoryComplete10m     bool     `json:"history_complete_10m"`
	HistoryComplete20m     bool     `json:"history_complete_20m"`
	ContributorRank        int      `json:"contributor_rank"`
	ContributorScoreBytes  float64  `json:"contributor_score_bytes"`
	IsContributor          bool     `json:"is_contributor"`
	JobRecordKnown         bool     `json:"job_record_known"`
}

type nodeAudienceIncidentWork struct {
	ID       string
	Cluster  string
	Instance string
	Node     string
	Start    time.Time
	End      time.Time
	Points   []riskPoint
}

type nodeAudienceJobSource struct {
	Cluster        string
	Instance       string
	JobID          string
	User           string
	ArrayDisplayID string
	Record         jobRecord
	RecordKnown    bool
	Series         []cgroupSeries
}

func analyzeNodeAudienceVariants(
	pointsByVariant map[string][]riskPoint,
	usage seriesIndex,
	cgroupSeriesHistory cgroupSeriesIndex,
	records map[string]jobRecord,
	groundTruth oomGroundTruthReport,
	jobLevelNotificationBatches map[string]int,
	start, end time.Time,
) nodeAudienceAnalysisReport {
	variantNames := make([]string, 0, len(pointsByVariant))
	for name := range pointsByVariant {
		variantNames = append(variantNames, name)
	}
	sort.Strings(variantNames)
	variants := make([]nodeAudienceVariantReport, 0, len(variantNames))
	for _, name := range variantNames {
		variants = append(variants, analyzeNodeAudienceVariant(
			name,
			pointsByVariant[name],
			usage,
			cgroupSeriesHistory,
			records,
			groundTruth,
			jobLevelNotificationBatches[name],
			start,
			end,
		))
	}
	return nodeAudienceAnalysisReport{
		AnalysisWindow:     start.UTC().Format(time.RFC3339) + " to " + end.UTC().Format(time.RFC3339),
		ReadOnly:           true,
		Rule:               "current_20m_20m + B5GiB / node usage >=95% candidate risk",
		ComparisonBaseline: "The existing Job-level 12h cooldown and (cluster,user,alert_time) grouping is a comparison reference only; no production notification is changed.",
		Variants:           variants,
		Definitions: map[string]string{
			"node_risk_incident": "同一 cluster/instance/node 的候选风险点按 5 分钟检测周期连接；相邻风险点间隔大于 5 分钟则开始新 incident。该回放不把事后 vmstat OOM incident 当作告警输入。",
			"affected_jobs":      "incident 首次候选风险时间点可由 cgroup series 和 job_records 同时确认、且在该时间仍处于运行期的全部 Job；缺少稳定身份或生命周期证据时不猜测加入。",
			"affected_users":     "affected_jobs 的去重用户集合，通知受众使用该集合，不使用 contributor_jobs 的用户集合替代。",
			"contributor_jobs":   "仅按预测增长、5m/10m 实际增长和节点正增长份额排序的诊断信息，不表示确定责任，也不限制通知受众。",
			"notification_batch": "每个 (cluster,node incident,user) 一个理论通知批次；同一 incident 内同一用户的多个 Job 合并。",
			"audience_snapshot":  "本轮使用 incident 建立时的受众快照；incident 后新开始的 Job 不回溯加入首条通知，避免把未来数据当成当时可见数据。",
			"early_incident":     "对 ground truth 中 probable_node_memory_exhaustion Job，关联节点上 incident.Start 严格早于该 Job 的 OOM accounting anchor。",
			"coverage":           "受众快照完整且 notification_users 与 affected_users 完全一致时计为完整覆盖；缺少 cgroup/job 生命周期证据不会被当成覆盖成功。",
		},
	}
}

func analyzeNodeAudienceVariant(
	name string,
	points []riskPoint,
	usage seriesIndex,
	cgroupSeriesHistory cgroupSeriesIndex,
	records map[string]jobRecord,
	groundTruth oomGroundTruthReport,
	jobLevelBatches int,
	start, end time.Time,
) nodeAudienceVariantReport {
	validPoints := make([]riskPoint, 0, len(points))
	for _, point := range dedupeRiskPoints(points) {
		if riskPointWithinRecordedRun(point, records) {
			validPoints = append(validPoints, point)
		}
	}
	incidents := buildNodeAudienceIncidentWork(validPoints)
	result := nodeAudienceVariantReport{
		Name:                        name,
		Description:                 nodeAudienceVariantDescription(name),
		CandidateRiskPointCount:     len(validPoints),
		NodeIncidentCount:           len(incidents),
		JobLevelNotificationBatches: jobLevelBatches,
		Incidents:                   make([]nodeAudienceIncidentReport, 0, len(incidents)),
	}
	userNotificationCounts := make(map[string]int)
	completeCoverageCount := 0
	observedIncidentCount := 0
	coveredIncidentCount := 0
	for _, incident := range incidents {
		report := buildNodeAudienceIncidentReport(incident, cgroupSeriesHistory, records)
		result.Incidents = append(result.Incidents, report)
		result.TotalAffectedJobsAtIncidentStart += len(report.AffectedJobs)
		result.TotalAffectedUsersAtIncidentStart += len(report.AffectedUsers)
		result.TheoreticalNotificationBatches += report.NotificationBatchCount
		if report.AudienceSnapshotComplete {
			result.NotificationBatchesFromCompleteSnapshots += report.NotificationBatchCount
		} else {
			result.NotificationBatchesFromIncompleteSnapshots += report.NotificationBatchCount
		}
		if len(report.AffectedJobs) > 0 {
			result.IncidentsWithAffectedJobs++
			observedIncidentCount++
		}
		if len(report.MissingAudienceDataReasons) > 0 {
			result.IncidentsWithIncompleteAudienceData++
		}
		if len(report.AffectedJobs) > 1 {
			result.MultiJobIncidentCount++
		}
		if len(report.AffectedUsers) > 1 {
			result.MultiUserIncidentCount++
		}
		if len(report.AffectedJobs) > 1 && report.AudienceSnapshotComplete {
			result.MultiJobIncidentsWithCompleteAudience++
		}
		if len(report.NonContributorUsers) > 0 {
			result.MultiJobIncidentsWithNonContributorUsers++
			result.NonContributorAffectedUserCount += len(report.NonContributorUsers)
		}
		if report.AudienceSnapshotComplete && len(report.AffectedJobs) > 0 {
			completeCoverageCount++
			if len(report.NotificationUsers) == len(report.AffectedUsers) && sameSortedStrings(report.NotificationUsers, report.AffectedUsers) {
				coveredIncidentCount++
			}
		}
		for _, user := range report.NotificationUsers {
			userNotificationCounts[report.Cluster+"\x00"+user]++
		}
	}
	if result.NodeIncidentCount > 0 {
		result.AverageAffectedJobsPerIncident = float64(result.TotalAffectedJobsAtIncidentStart) / float64(result.NodeIncidentCount)
		result.AverageAffectedUsersPerIncident = float64(result.TotalAffectedUsersAtIncidentStart) / float64(result.NodeIncidentCount)
	}
	if observedIncidentCount > 0 {
		result.AverageAffectedJobsPerObservedIncident = float64(result.TotalAffectedJobsAtIncidentStart) / float64(observedIncidentCount)
		result.AverageAffectedUsersPerObservedIncident = float64(result.TotalAffectedUsersAtIncidentStart) / float64(observedIncidentCount)
	}
	result.UniqueNotificationUsers = len(userNotificationCounts)
	if result.UniqueNotificationUsers > 0 {
		result.AverageNotificationsPerUser = float64(result.TheoreticalNotificationBatches) / float64(result.UniqueNotificationUsers)
	}
	for _, count := range userNotificationCounts {
		if count > result.MaxNotificationsPerUser {
			result.MaxNotificationsPerUser = count
		}
	}
	for _, incident := range result.Incidents {
		if len(incident.AffectedUsers) > result.MaxAffectedUsersPerIncident {
			result.MaxAffectedUsersPerIncident = len(incident.AffectedUsers)
		}
	}
	result.NotificationBatchDeltaVsJobLevel = result.TheoreticalNotificationBatches - jobLevelBatches
	result.NotificationBatchIncreaseVsJobLevel = result.NotificationBatchDeltaVsJobLevel > 0
	if completeCoverageCount > 0 {
		result.AudienceCoverageRate = float64(coveredIncidentCount) / float64(completeCoverageCount)
	}
	fillNodeAudienceGroundTruthCoverage(&result, groundTruth)
	if result.ProbableNodeOOMJobs > 0 {
		result.EarlyNodeIncidentRate = float64(result.ProbableNodeOOMJobsWithEarlyIncident) / float64(result.ProbableNodeOOMJobs)
		result.PreOOMNotificationRate = float64(result.ProbableNodeOOMJobsWithPreOOMNotification) / float64(result.ProbableNodeOOMJobs)
	}
	_ = start
	_ = end
	return result
}

func nodeAudienceVariantDescription(name string) string {
	switch name {
	case "B_predicted_growth_5GiB":
		return "B5GiB 候选风险；Node Incident 内通知所有可确认 affected users。"
	case "B5GiB_or_node_usage_ge_95pct":
		return "B5GiB OR node memory >=95% 候选风险；Node Incident 内通知所有可确认 affected users。"
	default:
		return "候选风险点按 Node Incident 建立，并按 affected user 形成理论通知。"
	}
}

func buildNodeAudienceIncidentWork(points []riskPoint) []nodeAudienceIncidentWork {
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
	result := make([]nodeAudienceIncidentWork, 0)
	for _, key := range keys {
		nodePoints := byNode[key]
		sort.Slice(nodePoints, func(i, j int) bool {
			if !nodePoints[i].At.Equal(nodePoints[j].At) {
				return nodePoints[i].At.Before(nodePoints[j].At)
			}
			if nodePoints[i].JobID != nodePoints[j].JobID {
				return nodePoints[i].JobID < nodePoints[j].JobID
			}
			return nodePoints[i].User < nodePoints[j].User
		})
		cluster, instance, node := splitNotificationNodeKey(key)
		var current *nodeAudienceIncidentWork
		var last time.Time
		for _, point := range nodePoints {
			if current == nil || point.At.Sub(last) > 5*time.Minute {
				item := nodeAudienceIncidentWork{
					ID:       fmt.Sprintf("audience-incident:%s:%d", key, point.At.UnixNano()),
					Cluster:  cluster,
					Instance: instance,
					Node:     node,
					Start:    point.At,
					End:      point.At,
					Points:   []riskPoint{point},
				}
				result = append(result, item)
				current = &result[len(result)-1]
			} else {
				current.Points = append(current.Points, point)
				if point.At.After(current.End) {
					current.End = point.At
				}
			}
			last = point.At
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if !result[i].Start.Equal(result[j].Start) {
			return result[i].Start.Before(result[j].Start)
		}
		return result[i].ID < result[j].ID
	})
	return result
}

func buildNodeAudienceIncidentReport(
	incident nodeAudienceIncidentWork,
	cgroupSeriesHistory cgroupSeriesIndex,
	records map[string]jobRecord,
) nodeAudienceIncidentReport {
	jobs, missing := collectNodeAudienceJobs(incident, cgroupSeriesHistory, records)
	usersSet := make(map[string]struct{})
	contributorUsers := make(map[string]struct{})
	contributorIDs := make([]string, 0)
	for _, job := range jobs {
		usersSet[job.User] = struct{}{}
		if job.IsContributor {
			contributorUsers[job.User] = struct{}{}
			contributorIDs = append(contributorIDs, job.JobID)
		}
	}
	users := sortedStringSet(usersSet)
	nonContributorUsers := make([]string, 0)
	for user := range usersSet {
		if _, ok := contributorUsers[user]; !ok {
			nonContributorUsers = append(nonContributorUsers, user)
		}
	}
	sort.Strings(nonContributorUsers)
	sort.Strings(contributorIDs)
	return nodeAudienceIncidentReport{
		ID:                         incident.ID,
		Cluster:                    incident.Cluster,
		Instance:                   incident.Instance,
		Node:                       incident.Node,
		Start:                      incident.Start,
		End:                        incident.End,
		RiskPointCount:             len(incident.Points),
		RiskCycleCount:             nodeAudienceRiskCycleCount(incident.Points),
		AffectedJobs:               jobs,
		AffectedUsers:              users,
		NotificationUsers:          append([]string(nil), users...),
		NotificationBatchCount:     len(users),
		AudienceSnapshotComplete:   len(missing) == 0 && len(jobs) > 0,
		MissingAudienceDataReasons: missing,
		NonContributorUsers:        nonContributorUsers,
		ContributorJobIDs:          contributorIDs,
	}
}

func collectNodeAudienceJobs(incident nodeAudienceIncidentWork, history cgroupSeriesIndex, records map[string]jobRecord) ([]nodeAudienceJobReport, []string) {
	sources := make(map[string]*nodeAudienceJobSource)
	missing := make(map[string]struct{})
	prefix := replayMetricKey(incident.Cluster, incident.Instance) + "\x00"
	for key, seriesList := range history {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		for _, series := range seriesList {
			displayed := strings.TrimSpace(series.ArrayDisplayID)
			if displayed == "" {
				displayed = strings.TrimSpace(series.InternalJobID)
			}
			if displayed == "" || strings.TrimSpace(series.User) == "" {
				missing["cgroup_identity_missing"] = struct{}{}
				continue
			}
			record, fallback := findJobRecord(records, incident.Cluster, displayed, series.InternalJobID)
			if record.Cluster == "" || !nodeAudienceRecordActiveAt(record, incident.Start) {
				continue
			}
			current, ok := valueNear(series.Values, incident.Start, 90*time.Second)
			if !ok || math.IsNaN(current) || math.IsInf(current, 0) || current < 0 {
				missing["running_job_cgroup_snapshot_missing"] = struct{}{}
				continue
			}
			identity := replayMetricKey(series.User, displayed)
			source := sources[identity]
			if source == nil {
				source = &nodeAudienceJobSource{
					Cluster: incident.Cluster, Instance: incident.Instance, JobID: displayed,
					User: strings.TrimSpace(series.User), ArrayDisplayID: strings.TrimSpace(series.ArrayDisplayID),
					Record: record, RecordKnown: true,
				}
				sources[identity] = source
			}
			if fallback {
				// The displayed identity is still the stable report identity; retain
				// the internal series as evidence instead of replacing it.
				source.RecordKnown = source.RecordKnown && record.Cluster != ""
			}
			source.Series = append(source.Series, series)
		}
	}
	// A risk point has already passed the replay's RUNNING/data-validity
	// filters. Keep that known affected Job in the audience even when its
	// detailed cgroup snapshot is unavailable; mark the snapshot incomplete so
	// the report does not pretend that all co-located users were observed.
	for _, point := range incident.Points {
		identity := replayMetricKey(point.User, point.JobID)
		source := sources[identity]
		if source == nil && point.InternalJobID != "" {
			identity = replayMetricKey(point.User, point.InternalJobID)
			source = sources[identity]
		}
		if source != nil {
			continue
		}
		record, _ := findJobRecord(records, incident.Cluster, point.JobID, point.InternalJobID)
		if record.Cluster == "" || !nodeAudienceRecordActiveAt(record, incident.Start) {
			missing["risk_job_not_in_affected_snapshot"] = struct{}{}
			continue
		}
		identity = replayMetricKey(point.User, point.JobID)
		sources[identity] = &nodeAudienceJobSource{
			Cluster: incident.Cluster, Instance: incident.Instance, JobID: point.JobID,
			User: point.User, ArrayDisplayID: point.ArrayDisplayID,
			Record: record, RecordKnown: true,
		}
		missing["running_job_cgroup_snapshot_missing"] = struct{}{}
	}

	result := make([]nodeAudienceJobReport, 0, len(sources))
	for _, source := range sources {
		item := buildNodeAudienceJobReport(incident, source)
		result = append(result, item)
	}
	positive5 := 0.0
	positive10 := 0.0
	for _, item := range result {
		if item.Growth5mBytes != nil && *item.Growth5mBytes > 0 {
			positive5 += *item.Growth5mBytes
		}
		if item.Growth10mBytes != nil && *item.Growth10mBytes > 0 {
			positive10 += *item.Growth10mBytes
		}
	}
	for index := range result {
		if result[index].Growth5mBytes != nil && *result[index].Growth5mBytes > 0 && positive5 > 0 {
			value := *result[index].Growth5mBytes / positive5
			result[index].PositiveGrowthShare5m = &value
		}
		if result[index].Growth10mBytes != nil && *result[index].Growth10mBytes > 0 && positive10 > 0 {
			value := *result[index].Growth10mBytes / positive10
			result[index].PositiveGrowthShare10m = &value
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].ContributorScoreBytes != result[j].ContributorScoreBytes {
			return result[i].ContributorScoreBytes > result[j].ContributorScoreBytes
		}
		if result[i].CurrentMemoryBytes != nil && result[j].CurrentMemoryBytes != nil && *result[i].CurrentMemoryBytes != *result[j].CurrentMemoryBytes {
			return *result[i].CurrentMemoryBytes > *result[j].CurrentMemoryBytes
		}
		if result[i].User != result[j].User {
			return result[i].User < result[j].User
		}
		return result[i].JobID < result[j].JobID
	})
	for index := range result {
		result[index].ContributorRank = index + 1
	}
	return result, sortedStringSet(missing)
}

func buildNodeAudienceJobReport(incident nodeAudienceIncidentWork, source *nodeAudienceJobSource) nodeAudienceJobReport {
	item := nodeAudienceJobReport{
		JobID:          source.JobID,
		User:           source.User,
		ArrayDisplayID: source.ArrayDisplayID,
		JobRecordKnown: source.RecordKnown,
	}
	internalSet := make(map[string]struct{})
	var current, growth5, growth10, growth20, predicted float64
	currentKnown := false
	growth5Known, growth10Known, growth20Known, predictedKnown := false, false, false, false
	for _, series := range source.Series {
		internalSet[series.InternalJobID] = struct{}{}
		if value, ok := valueNear(series.Values, incident.Start, 90*time.Second); ok && !math.IsNaN(value) && !math.IsInf(value, 0) {
			if !currentKnown || value > current {
				current = value
			}
			currentKnown = true
		}
		if value, _, complete := recentCgroupStats(series.Values, incident.Start, 5*time.Minute); complete {
			if !growth5Known || value > growth5 {
				growth5 = value
			}
			growth5Known = true
		}
		if value, _, complete := recentCgroupStats(series.Values, incident.Start, 10*time.Minute); complete {
			if !growth10Known || value > growth10 {
				growth10 = value
			}
			growth10Known = true
		}
		if value, _, complete := recentCgroupStats(series.Values, incident.Start, 20*time.Minute); complete {
			if !growth20Known || value > growth20 {
				growth20 = value
			}
			growth20Known = true
		}
	}
	for _, point := range incident.Points {
		if point.User != source.User || (point.JobID != source.JobID && !nodeAudienceMapContains(internalSet, point.InternalJobID)) {
			continue
		}
		if !predictedKnown || point.PredictedBytes > predicted {
			predicted = point.PredictedBytes
		}
		predictedKnown = true
	}
	if currentKnown {
		item.CurrentMemoryBytes = &current
	}
	if growth5Known {
		item.Growth5mBytes = &growth5
		item.HistoryComplete5m = true
	}
	if growth10Known {
		item.Growth10mBytes = &growth10
		item.HistoryComplete10m = true
	}
	if growth20Known {
		item.Growth20mBytes = &growth20
		item.HistoryComplete20m = true
	}
	if predictedKnown {
		item.PredictedGrowthBytes = &predicted
	}
	item.ContributorScoreBytes = 0
	if predictedKnown && predicted > item.ContributorScoreBytes {
		item.ContributorScoreBytes = predicted
	}
	if growth10Known && growth10 > item.ContributorScoreBytes {
		item.ContributorScoreBytes = growth10
	}
	if growth5Known && growth5 > item.ContributorScoreBytes {
		item.ContributorScoreBytes = growth5
	}
	item.IsContributor = item.ContributorScoreBytes > 0
	for internal := range internalSet {
		item.InternalJobIDs = append(item.InternalJobIDs, internal)
	}
	sort.Strings(item.InternalJobIDs)
	return item
}

func fillNodeAudienceGroundTruthCoverage(result *nodeAudienceVariantReport, groundTruth oomGroundTruthReport) {
	result.ProbableNodeOOMJobs = groundTruth.ClassCounts["probable_node_memory_exhaustion"]
	if result.ProbableNodeOOMJobs == 0 {
		return
	}
	preNotifiedUsers := make(map[string]struct{})
	for _, job := range groundTruth.Jobs {
		if job.Classification != "probable_node_memory_exhaustion" {
			continue
		}
		early, notified := false, false
		for _, incident := range result.Incidents {
			if incident.Cluster != job.Cluster || job.OOMTime.IsZero() || !incident.Start.Before(job.OOMTime) || !nodeAudienceJobUsesIncidentNode(job, incident.Node) {
				continue
			}
			early = true
			if nodeAudienceContainsString(incident.NotificationUsers, job.User) {
				notified = true
			}
		}
		if early {
			result.ProbableNodeOOMJobsWithEarlyIncident++
		}
		if notified {
			result.ProbableNodeOOMJobsWithPreOOMNotification++
			preNotifiedUsers[job.Cluster+"\x00"+job.User] = struct{}{}
		} else {
			result.ProbableNodeOOMJobsWithoutPreOOMNotification++
		}
	}
	result.ProbableNodeOOMUsersWithPreOOMNotification = len(preNotifiedUsers)
}

func nodeAudienceJobUsesIncidentNode(job oomGroundTruthJob, node string) bool {
	for _, candidate := range job.Nodes {
		if strings.TrimSpace(candidate) == strings.TrimSpace(node) {
			return true
		}
	}
	for _, evidence := range job.NodeEvidence {
		if strings.TrimSpace(evidence.Node) == strings.TrimSpace(node) || nodeNameFromInstance(evidence.Instance) == strings.TrimSpace(node) {
			return true
		}
		for _, instance := range evidence.Instances {
			if nodeNameFromInstance(instance) == strings.TrimSpace(node) {
				return true
			}
		}
	}
	return false
}

func nodeAudienceRecordActiveAt(record jobRecord, at time.Time) bool {
	if !record.Start.IsZero() && at.Before(record.Start) {
		return false
	}
	if !record.End.IsZero() && !at.Before(record.End) {
		return false
	}
	if !record.FromCurrent && record.End.IsZero() && strings.TrimSpace(record.FinalState) != "" {
		return false
	}
	return true
}

func nodeAudienceRiskCycleCount(points []riskPoint) int {
	seen := make(map[int64]struct{})
	for _, point := range points {
		seen[point.At.Unix()] = struct{}{}
	}
	return len(seen)
}

func sortedStringSet(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func sameSortedStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	l := append([]string(nil), left...)
	r := append([]string(nil), right...)
	sort.Strings(l)
	sort.Strings(r)
	for index := range l {
		if l[index] != r[index] {
			return false
		}
	}
	return true
}

func nodeAudienceContainsString(values []string, target string) bool {
	for _, item := range values {
		if item == target {
			return true
		}
	}
	return false
}

func nodeAudienceMapContains(values map[string]struct{}, target string) bool {
	_, ok := values[target]
	return ok
}
