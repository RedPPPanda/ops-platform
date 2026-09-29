package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

const (
	slurmNodeObject            = "slurm_node"
	slurmNodeIncidentObject    = "slurm_node_incident"
	slurmNodeRiskSupplementKey = "slurm-node-risk"
	slurmNodeRiskRuleKey       = "slurm-node-critical-risk"
	slurmNodeCriticalUsage     = 0.90
	slurmNodeCriticalGrowthPP  = 0.05
	slurmNodeIncidentRecovery  = 0.80
	slurmNodeMissingRiskCycles = 2
)

// The five-minute polling boundary is intentional. Historical replay found
// 25 Critical-only misses in the A-class node OOM set; 15 were too_fast_to_warn.
// Lowering this node threshold broadly to recover those events would re-add a
// large amount of low-value Predictive noise. Accounting end_observed_at is
// not the kernel OOM timestamp, vmstat_oom_kill is node-level evidence rather
// than Job attribution, and contributor_jobs are diagnostic rankings rather
// than responsibility findings.
type nodeIncidentState struct {
	IncidentID        string            `json:"incident_id"`
	State             string            `json:"state"`
	IncidentStartedAt *time.Time        `json:"incident_started_at,omitempty"`
	LastRiskAt        *time.Time        `json:"last_risk_at,omitempty"`
	ClosedAt          *time.Time        `json:"closed_at,omitempty"`
	NoRiskCycles      int               `json:"no_risk_cycles"`
	RecoveredBelow80  bool              `json:"recovered_below_80"`
	CriticalSeen      bool              `json:"critical_seen"`
	AffectedJobs      []nodeAffectedJob `json:"affected_jobs,omitempty"`
	AffectedUsers     []string          `json:"affected_users,omitempty"`
	NotifiedUsers     []string          `json:"notified_users,omitempty"`
}

type nodeAffectedJob struct {
	JobID              string  `json:"job_id"`
	InternalJobID      string  `json:"internal_job_id,omitempty"`
	User               string  `json:"user"`
	CgroupUser         string  `json:"cgroup_user,omitempty"`
	CgroupUserMismatch bool    `json:"cgroup_user_mismatch,omitempty"`
	JobName            string  `json:"job_name,omitempty"`
	Partition          string  `json:"partition,omitempty"`
	Node               string  `json:"node"`
	CurrentMemoryBytes float64 `json:"current_memory_bytes"`
}

type nodeContributorJob struct {
	nodeAffectedJob
	Growth5mBytes          float64  `json:"growth_5m_bytes"`
	Growth10mBytes         float64  `json:"growth_10m_bytes"`
	Growth10mPerSecond     float64  `json:"growth_10m_per_second"`
	PredictedGrowthBytes   *float64 `json:"predicted_growth_bytes,omitempty"`
	PositiveGrowthShare    float64  `json:"positive_growth_share"`
	ContributionScoreBytes float64  `json:"contribution_score_bytes"`
	Rank                   int      `json:"rank"`
}

type nodeNotificationBatch struct {
	GroupKey        string   `json:"group_key"`
	Mode            string   `json:"mode"`
	Users           []string `json:"users"`
	IncidentIDs     []string `json:"incident_ids"`
	Nodes           []string `json:"nodes"`
	AffectedJobIDs  []string `json:"affected_job_ids"`
	DedupIdentities []string `json:"dedup_identities"`
}

type nodeIncidentStoredState struct {
	State     nodeIncidentState
	Identity  extensions.ObjectIdentity
	ClusterID uint
}

// nodeRiskQualityView is the Shadow-side normalized quality contract. The
// source may report quality for a whole query, but this view is always
// calculated for one node before it can affect Incident, audience, or
// contributor state.
type nodeRiskQualityView struct {
	NodeQualityUsable           bool
	AudienceQualityUsable       bool
	ContributorQualityUsable    bool
	NodeMappingMissing          bool
	RunningJobMissingCgroup     bool
	CgroupMissingRunningState   bool
	CgroupUserMismatch          bool
	CgroupStateTemporalMismatch bool
	AudienceIncomplete          bool
	ContributorIncomplete       bool
	NodeQueryFailure            bool
	AudienceQueryFailure        bool
	ContributorQueryFailure     bool
	NodeQualityReasons          []string
	AudienceQualityReasons      []string
	ContributorQualityReasons   []string
}

func nodeRiskQualityForRecord(record extensions.SlurmOOMNodeRiskRecord, quality []extensions.DataQuality) nodeRiskQualityView {
	view := nodeRiskQualityView{
		NodeQualityUsable:        record.Reliable,
		AudienceQualityUsable:    true,
		ContributorQualityUsable: true,
	}
	if record.Quality != nil {
		view.NodeQualityUsable = record.Reliable && record.Quality.NodeQualityUsable
		view.AudienceQualityUsable = record.Quality.AudienceQualityUsable
		view.ContributorQualityUsable = record.Quality.ContributorQualityUsable
		view.NodeMappingMissing = record.Quality.NodeMappingMissing
		view.RunningJobMissingCgroup = record.Quality.RunningJobMissingCgroup
		view.CgroupMissingRunningState = record.Quality.CgroupMissingRunningState
		view.CgroupUserMismatch = record.Quality.CgroupUserMismatch
		view.CgroupStateTemporalMismatch = record.Quality.CgroupStateTemporalMismatch
		view.AudienceIncomplete = record.Quality.AudienceIncomplete
		view.ContributorIncomplete = record.Quality.ContributorIncomplete
		view.NodeQueryFailure = record.Quality.NodeQueryFailure
		view.AudienceQueryFailure = record.Quality.AudienceQueryFailure
		view.ContributorQueryFailure = record.Quality.ContributorQueryFailure
		view.NodeQualityReasons = append(view.NodeQualityReasons, record.Quality.NodeQualityReasons...)
		view.AudienceQualityReasons = append(view.AudienceQualityReasons, record.Quality.AudienceQualityReasons...)
		view.ContributorQualityReasons = append(view.ContributorQualityReasons, record.Quality.ContributorQualityReasons...)
	}
	if strings.TrimSpace(record.Node) == "" || strings.TrimSpace(record.Instance) == "" {
		view.NodeQualityUsable = false
		appendNodeRiskReason(&view.NodeQualityReasons, "node_identity_missing")
	}
	if record.CurrentUsageRatio == nil || record.UsageRatio10mAgo == nil || record.CurrentUsageObservedAt.IsZero() || record.UsageRatio10mAgoObservedAt.IsZero() {
		view.NodeQualityUsable = false
		appendNodeRiskReason(&view.NodeQualityReasons, "node_telemetry_timestamp_or_sample_missing")
	}
	for _, item := range quality {
		if item.Status == extensions.DataQualityOK || !nodeRiskQualityScopeMatches(item.Scope, record) {
			continue
		}
		applyNodeRiskDataQuality(&view, item.Code)
	}
	if !view.AudienceQualityUsable {
		view.AudienceIncomplete = true
	}
	if !view.ContributorQualityUsable {
		view.ContributorIncomplete = true
	}
	return view
}

func nodeRiskQualityScopeMatches(scope models.JSONB, record extensions.SlurmOOMNodeRiskRecord) bool {
	if boolValue(scope["unlocalized"]) {
		// A quality item that cannot be mapped to a node is retained in the
		// supplement history, but must not be broadcast to every node record.
		return false
	}
	if value := strings.TrimSpace(fmt.Sprint(scope["cluster_id"])); value != "" && value != "<nil>" && value != fmt.Sprint(record.ClusterID) {
		return false
	}
	if value := strings.TrimSpace(fmt.Sprint(scope["cluster_code"])); value != "" && value != "<nil>" && value != record.ClusterCode {
		return false
	}
	if value := strings.TrimSpace(fmt.Sprint(scope["instance"])); value != "" && value != "<nil>" && value != record.Instance {
		return false
	}
	if value := strings.TrimSpace(fmt.Sprint(scope["node"])); value != "" && value != "<nil>" && value != record.Node {
		return false
	}
	return true
}

func applyNodeRiskDataQuality(view *nodeRiskQualityView, code string) {
	code = strings.TrimSpace(code)
	if code == "" {
		return
	}
	switch {
	case code == "node_risk_node_mapping_missing":
		view.NodeQualityUsable = false
		view.NodeMappingMissing = true
		appendNodeRiskReason(&view.NodeQualityReasons, code)
	case strings.Contains(code, "prometheus_query_failed"),
		strings.Contains(code, "node_usage_query_failed"),
		strings.Contains(code, "node_usage_10m_query_failed"),
		strings.Contains(code, "node_info_query_failed"),
		strings.Contains(code, "node_usage_10m_missing"):
		view.NodeQualityUsable = false
		view.NodeQueryFailure = view.NodeQueryFailure || strings.Contains(code, "query_failed")
		appendNodeRiskReason(&view.NodeQualityReasons, code)
	case strings.Contains(code, "running_state"),
		strings.Contains(code, "running_job_memory_missing"),
		strings.Contains(code, "memory_running_state_missing"),
		strings.Contains(code, "job_node_usage_missing"),
		strings.Contains(code, "job_identity_missing"):
		view.AudienceQualityUsable = false
		view.ContributorQualityUsable = false
		view.AudienceQueryFailure = view.AudienceQueryFailure || strings.Contains(code, "query_failed")
		view.ContributorQueryFailure = view.ContributorQueryFailure || strings.Contains(code, "query_failed")
		appendNodeRiskReason(&view.AudienceQualityReasons, code)
		appendNodeRiskReason(&view.ContributorQualityReasons, code)
	case strings.Contains(code, "cgroup_user_mismatch"):
		// Once the scheduler allocation, canonical JobID, and node have
		// established the audience, a root/unknown cgroup user is a diagnostic
		// mismatch rather than an audience-quality failure.
		view.CgroupUserMismatch = true
		appendNodeRiskReason(&view.AudienceQualityReasons, code)
		appendNodeRiskReason(&view.ContributorQualityReasons, code)
	case strings.Contains(code, "cgroup_state_temporal_mismatch"):
		view.CgroupStateTemporalMismatch = true
		view.AudienceQualityUsable = false
		view.ContributorQualityUsable = false
		appendNodeRiskReason(&view.AudienceQualityReasons, code)
		appendNodeRiskReason(&view.ContributorQualityReasons, code)
	case strings.Contains(code, "memory_5m"), strings.Contains(code, "memory_10m"), strings.Contains(code, "memory_query_failed"):
		view.ContributorQualityUsable = false
		view.ContributorQueryFailure = view.ContributorQueryFailure || strings.Contains(code, "query_failed")
		appendNodeRiskReason(&view.ContributorQualityReasons, code)
	default:
		// Unknown partial input is fail-closed for the affected audience and
		// contributor views, but it must not block node telemetry without a
		// node-scoped reason.
		view.AudienceQualityUsable = false
		view.ContributorQualityUsable = false
		appendNodeRiskReason(&view.AudienceQualityReasons, code)
		appendNodeRiskReason(&view.ContributorQualityReasons, code)
	}
}

func appendNodeRiskReason(target *[]string, reason string) {
	if !containsNodeRiskString(*target, reason) {
		*target = append(*target, reason)
	}
}

func containsNodeRiskString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func (quality nodeRiskQualityView) data() models.JSONB {
	return models.JSONB{
		"node_quality_usable":            quality.NodeQualityUsable,
		"audience_quality_usable":        quality.AudienceQualityUsable,
		"contributor_quality_usable":     quality.ContributorQualityUsable,
		"node_mapping_missing":           quality.NodeMappingMissing,
		"running_job_missing_cgroup":     quality.RunningJobMissingCgroup,
		"cgroup_missing_running_state":   quality.CgroupMissingRunningState,
		"cgroup_user_mismatch":           quality.CgroupUserMismatch,
		"cgroup_state_temporal_mismatch": quality.CgroupStateTemporalMismatch,
		"audience_incomplete":            quality.AudienceIncomplete,
		"contributor_incomplete":         quality.ContributorIncomplete,
		"node_query_failure":             quality.NodeQueryFailure,
		"audience_query_failure":         quality.AudienceQueryFailure,
		"contributor_query_failure":      quality.ContributorQueryFailure,
		"node_quality_reasons":           quality.NodeQualityReasons,
		"audience_quality_reasons":       quality.AudienceQualityReasons,
		"contributor_quality_reasons":    quality.ContributorQualityReasons,
	}
}

// slurmNodeObjectDescriptor is shared by the Node Risk supplement and the
// provider capability catalog. The node and instance are source identity
// fields; a display name alone is never used as identity.
func slurmNodeObjectDescriptor() extensions.ObjectDescriptor {
	return extensions.ObjectDescriptor{
		Key:             slurmNodeObject,
		DisplayName:     "Slurm 计算节点",
		IdentityFields:  []string{"cluster_id", "node", "instance"},
		DimensionFields: []string{"cluster_code", "node", "instance"},
		DisplayFields:   []string{"cluster_code", "node", "instance"},
	}
}

func slurmNodeIncidentIdentity(record extensions.SlurmOOMNodeRiskRecord) (extensions.ObjectIdentity, error) {
	return extensions.NewObjectIdentity(slurmNodeObjectDescriptor(), models.JSONB{
		"cluster_id":   record.ClusterID,
		"cluster_code": record.ClusterCode,
		"node":         record.Node,
		"instance":     record.Instance,
	})
}

func slurmNodeCriticalRuleDefinition() extensions.RuleDefinition {
	return extensions.RuleDefinition{
		ContractVersion: extensions.ContractVersion,
		Key:             slurmNodeRiskRuleKey,
		Name:            "Slurm 节点内存耗尽风险（Critical）",
		ExtensionKey:    SlurmOOMRiskExtensionKey,
		ObjectType:      slurmNodeObject,
		Enabled:         true,
		Conditions: []extensions.RuleCondition{
			{MetricKey: "node_risk_memory_usage_percent", Operator: ">=", Value: slurmNodeCriticalUsage * 100},
			{MetricKey: "node_risk_memory_delta_10m_percent", Operator: ">=", Value: slurmNodeCriticalGrowthPP * 100},
		},
		DedupBy: []string{"cluster_id", "node", "instance"},
	}
}

// BuildShadowSupplement evaluates the node-level predictive/critical model in
// the existing Shadow pass. It only observes and persists diagnostic state;
// it never claims a notification and never calls a sender.
func (provider *SlurmOOMRiskProvider) BuildShadowSupplement(ctx context.Context, request extensions.EvaluationRequest) (extensions.ShadowSupplementResult, error) {
	if provider == nil {
		return extensions.ShadowSupplementResult{}, fmt.Errorf("slurm OOM risk provider is required")
	}
	if request.Runtime.SlurmOOMRisk == nil {
		return extensions.ShadowSupplementResult{}, fmt.Errorf("slurm OOM risk data source capability is required")
	}
	if request.Runtime.State == nil {
		return extensions.ShadowSupplementResult{}, fmt.Errorf("slurm node risk shadow state capability is required")
	}
	queryResult, err := request.Runtime.SlurmOOMRisk.Query(ctx, extensions.SlurmOOMRiskQuery{Config: request.Config, Now: request.Now})
	if err != nil {
		return extensions.ShadowSupplementResult{}, err
	}
	previous, err := loadNodeIncidentStates(ctx, request.Runtime.State)
	if err != nil {
		// Node Incident is diagnostic Shadow state. A state-store read failure
		// must not disable the existing OOM Finding/Notification path; record the
		// blocked supplement evaluation and leave the previous durable state
		// untouched for the next run.
		return extensions.ShadowSupplementResult{
			Key:             slurmNodeRiskSupplementKey,
			ComparisonPhase: extensions.ShadowComparisonPhasePreSend,
			ComparedAt:      request.Now.UTC(),
			Stats: models.JSONB{
				"node_records": 0, "data_quality_blocked": 1,
				"state_load_error": err.Error(),
			},
		}, nil
	}

	criticalRule := slurmNodeCriticalRuleDefinition()
	records := make([]extensions.ShadowSupplementRecord, 0, len(queryResult.NodeRisks))
	stats := models.JSONB{
		"node_records":                             0,
		"predictive_hits":                          0,
		"critical_hits":                            0,
		"incident_created":                         0,
		"incident_reopened":                        0,
		"incident_continued":                       0,
		"incident_closed":                          0,
		"affected_jobs":                            0,
		"affected_users":                           0,
		"theoretical_notification_batches":         0,
		"predictive_user_notifications_suppressed": 0,
		"data_quality_blocked":                     0,
		"blocked_nodes":                            0,
		"node_mapping_missing":                     0,
		"running_job_missing_cgroup":               0,
		"cgroup_missing_running_state":             0,
		"audience_incomplete":                      0,
		"contributor_incomplete":                   0,
	}
	for key, value := range queryResult.NodeRiskStats {
		stats["query_"+key] = value
	}
	if len(queryResult.NodeRiskQuality) > 0 {
		stats["query_quality"] = queryResult.NodeRiskQuality
	}
	diagnostics := nodeRiskDiagnosticRecords(queryResult.NodeRisks, queryResult.NodeRiskQuality)
	for _, item := range queryResult.NodeRiskQuality {
		if item.Status == extensions.DataQualityOK {
			continue
		}
		switch item.Code {
		case "node_risk_node_mapping_missing":
			incrementInt(stats, "node_mapping_missing", 1)
			incrementInt(stats, "blocked_nodes", 1)
			incrementInt(stats, "data_quality_blocked", 1)
		}
	}
	for _, record := range queryResult.NodeRisks {
		quality := nodeRiskQualityForRecord(record, queryResult.NodeRiskQuality)
		if !quality.AudienceQualityUsable {
			incrementInt(stats, "audience_incomplete", 1)
		}
		if !quality.ContributorQualityUsable {
			incrementInt(stats, "contributor_incomplete", 1)
		}
		if quality.RunningJobMissingCgroup {
			incrementInt(stats, "running_job_missing_cgroup", 1)
		}
		if quality.CgroupMissingRunningState {
			incrementInt(stats, "cgroup_missing_running_state", 1)
		}
	}

	seenIdentities := map[string]struct{}{}
	for _, record := range queryResult.NodeRisks {
		if err := ctx.Err(); err != nil {
			return extensions.ShadowSupplementResult{}, err
		}
		identity, err := slurmNodeIncidentIdentity(record)
		if err != nil {
			incrementInt(stats, "data_quality_blocked", 1)
			incrementInt(stats, "invalid_records", 1)
			continue
		}
		if _, duplicate := seenIdentities[identity.Key]; duplicate {
			incrementInt(stats, "data_quality_blocked", 1)
			incrementInt(stats, "duplicate_records", 1)
			continue
		}
		seenIdentities[identity.Key] = struct{}{}
		nodeQuality := nodeRiskQualityForRecord(record, queryResult.NodeRiskQuality)
		if !nodeQuality.NodeQualityUsable {
			incrementInt(stats, "data_quality_blocked", 1)
			incrementInt(stats, "blocked_nodes", 1)
			incrementInt(stats, "unreliable_records", 1)
			continue
		}
		critical := nodeRiskCriticalMatch(record, criticalRule)
		predictive := record.Predictive
		riskDetected := predictive || critical
		if predictive {
			incrementInt(stats, "predictive_hits", 1)
		}
		if critical {
			incrementInt(stats, "critical_hits", 1)
		}

		stored, found := previous[identity.Key]
		state := stored.State
		transition := "no_incident"
		if !found || state.State == "closed" {
			if !riskDetected {
				continue
			}
			state = newNodeIncidentState(record, request.Now)
			if found {
				incrementInt(stats, "incident_reopened", 1)
				transition = "reopened"
			} else {
				incrementInt(stats, "incident_created", 1)
				transition = "created"
			}
		} else {
			incrementInt(stats, "incident_continued", 1)
			transition = "continued"
		}

		if record.Reliable && record.CurrentUsageRatio != nil && *record.CurrentUsageRatio < slurmNodeIncidentRecovery {
			state.RecoveredBelow80 = true
		}
		if riskDetected {
			state.State = "active"
			state.NoRiskCycles = 0
			state.ClosedAt = nil
			lastRiskAt := request.Now.UTC()
			state.LastRiskAt = &lastRiskAt
		} else if state.State == "active" {
			if !record.Reliable {
				incrementInt(stats, "data_quality_blocked", 1)
				transition = "data_quality_blocked"
			} else {
				state.NoRiskCycles++
				if state.NoRiskCycles >= slurmNodeMissingRiskCycles && state.RecoveredBelow80 {
					state.State = "closed"
					closedAt := request.Now.UTC()
					state.ClosedAt = &closedAt
					incrementInt(stats, "incident_closed", 1)
					transition = "closed_d2_recovered"
				}
			}
		}

		contributors := rankNodeContributors(record.Jobs)
		newUsers := []string{}
		if record.Reliable && riskDetected {
			// Keep the current reliable RUNNING audience as a snapshot. The
			// notified_users set is the incident history; affected_jobs/users
			// must not retain jobs that have already left the node.
			state.AffectedJobs = snapshotAffectedJobs(record.Jobs)
			state.AffectedUsers = snapshotAffectedUsers(record.Jobs)
			incrementInt(stats, "affected_jobs", len(record.Jobs))
			incrementInt(stats, "affected_users", len(uniqueStrings(state.AffectedUsers)))
		}
		if critical {
			state.CriticalSeen = true
			if nodeQuality.AudienceQualityUsable {
				notified := stringSet(state.NotifiedUsers)
				for _, user := range state.AffectedUsers {
					if _, alreadyNotified := notified[user]; alreadyNotified {
						continue
					}
					newUsers = append(newUsers, user)
					notified[user] = struct{}{}
				}
				state.NotifiedUsers = sortedSet(notified)
			}
		} else if predictive {
			incrementInt(stats, "predictive_user_notifications_suppressed", len(state.AffectedUsers))
		}

		data := nodeIncidentShadowData(record, state, predictive, critical, riskDetected, transition, contributors, newUsers, nodeQuality)
		records = append(records, extensions.ShadowSupplementRecord{
			ClusterID:      record.ClusterID,
			ObjectType:     slurmNodeIncidentObject,
			ObjectIdentity: identity,
			Data:           data,
		})
		incrementInt(stats, "node_records", 1)
	}

	// An omitted node is not treated as a recovery. The source did not provide
	// reliable current usage and D2 therefore cannot be advanced. The old
	// durable state remains available for the next complete snapshot.
	batches := buildNodeRiskNotificationBatches(records)
	stats["theoretical_notification_batches"] = len(batches)
	for index := range records {
		if records[index].Data == nil {
			records[index].Data = models.JSONB{}
		}
		records[index].Data["notification_batches"] = batches
	}

	return extensions.ShadowSupplementResult{
		Key:             slurmNodeRiskSupplementKey,
		ComparisonPhase: extensions.ShadowComparisonPhasePreSend,
		ComparedAt:      request.Now.UTC(),
		Records:         records,
		Diagnostics:     diagnostics,
		Stats:           stats,
	}, nil
}

func loadNodeIncidentStates(ctx context.Context, stateStore extensions.StateStore) (map[string]nodeIncidentStoredState, error) {
	scanner, ok := stateStore.(extensions.StateScanner)
	if !ok {
		return map[string]nodeIncidentStoredState{}, nil
	}
	records, err := scanner.List(ctx, extensions.StateQuery{
		ExtensionKey: extensions.ShadowExtensionKey(SlurmOOMRiskExtensionKey),
		RuleKey:      slurmNodeRiskSupplementKey,
		ObjectType:   slurmNodeIncidentObject,
	})
	if err != nil {
		return nil, fmt.Errorf("list node incident shadow state: %w", err)
	}
	previous := make(map[string]nodeIncidentStoredState, len(records))
	for _, record := range records {
		identity := recordIdentity(record)
		data := jsonObject(record.Data["supplement_data"])
		var incident nodeIncidentState
		if err := jsonRoundTrip(data["incident_state"], &incident); err != nil {
			return nil, fmt.Errorf("decode node incident state %s: %w", record.Key.ObjectKey, err)
		}
		if incident.State == "" || identity.Key == "" {
			continue
		}
		previous[identity.Key] = nodeIncidentStoredState{State: incident, Identity: identity, ClusterID: record.Key.ClusterID}
	}
	return previous, nil
}

func recordIdentity(record extensions.StateRecord) extensions.ObjectIdentity {
	identity := extensions.ObjectIdentity{}
	if raw := record.Data["object_identity"]; raw != nil {
		_ = jsonRoundTrip(raw, &identity)
	}
	if identity.Key == "" {
		identity.Key = record.Key.ObjectKey
	}
	if identity.Fields == nil {
		identity.Fields = models.JSONB{"cluster_id": record.Key.ClusterID}
	}
	return identity
}

func newNodeIncidentState(record extensions.SlurmOOMNodeRiskRecord, now time.Time) nodeIncidentState {
	started := now.UTC()
	naturalIdentity := extensions.StableObjectKey(
		fmt.Sprint(record.ClusterID),
		strings.TrimSpace(record.Node),
		strings.TrimSpace(record.Instance),
		started.Format(time.RFC3339Nano),
	)
	return nodeIncidentState{IncidentID: "node-incident:" + naturalIdentity, State: "active", IncidentStartedAt: &started}
}

func nodeRiskCriticalMatch(record extensions.SlurmOOMNodeRiskRecord, rule extensions.RuleDefinition) bool {
	if !record.Reliable || record.CurrentUsageRatio == nil || record.UsageRatio10mAgo == nil {
		return false
	}
	identity, err := slurmNodeIncidentIdentity(record)
	if err != nil {
		return false
	}
	observations := []extensions.Observation{
		nodeObservation(identity, record, "node_risk_memory_usage_percent", *record.CurrentUsageRatio*100),
		nodeObservation(identity, record, "node_risk_memory_delta_10m_percent", (*record.CurrentUsageRatio-*record.UsageRatio10mAgo)*100),
	}
	result, err := extensions.NewRuleEngine().Evaluate(context.Background(), extensions.RuleEvaluationRequest{Rule: rule, Observations: observations, Now: record.CurrentUsageObservedAt})
	return err == nil && len(result.Matches) == 1
}

func nodeObservation(identity extensions.ObjectIdentity, record extensions.SlurmOOMNodeRiskRecord, metric string, value float64) extensions.Observation {
	return extensions.Observation{
		ObjectType: slurmNodeObject, ObjectIdentity: identity, MetricKey: metric, Value: value,
		Dimensions:      models.JSONB{"cluster_id": record.ClusterID, "cluster_code": record.ClusterCode, "node": record.Node, "instance": record.Instance},
		SourceTimestamp: record.CurrentUsageObservedAt, ObservedAt: record.CurrentUsageObservedAt,
		DataQuality: extensions.DataQuality{Status: extensions.DataQualityOK},
	}
}

func rankNodeContributors(jobs []extensions.SlurmOOMNodeRiskJob) []nodeContributorJob {
	positiveTotal := 0.0
	for _, job := range jobs {
		if job.Growth10mBytes > 0 {
			positiveTotal += job.Growth10mBytes
		}
	}
	result := make([]nodeContributorJob, 0, len(jobs))
	for _, job := range jobs {
		predicted := 0.0
		if job.PredictedGrowthBytes != nil {
			predicted = *job.PredictedGrowthBytes
		}
		result = append(result, nodeContributorJob{
			nodeAffectedJob: nodeAffectedJob{
				JobID: job.JobID, InternalJobID: job.InternalJobID, User: job.User, JobName: job.JobName,
				Partition: job.Partition, Node: job.Node, CurrentMemoryBytes: job.CurrentMemoryBytes,
			},
			Growth5mBytes: job.Growth5mBytes, Growth10mBytes: job.Growth10mBytes,
			Growth10mPerSecond: job.Growth10mPerSecond, PredictedGrowthBytes: job.PredictedGrowthBytes,
			ContributionScoreBytes: maxFloat(job.Growth5mBytes, 0) + maxFloat(job.Growth10mBytes, 0) + maxFloat(predicted, 0),
		})
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].ContributionScoreBytes != result[j].ContributionScoreBytes {
			return result[i].ContributionScoreBytes > result[j].ContributionScoreBytes
		}
		if result[i].CurrentMemoryBytes != result[j].CurrentMemoryBytes {
			return result[i].CurrentMemoryBytes > result[j].CurrentMemoryBytes
		}
		return result[i].JobID < result[j].JobID
	})
	for index := range result {
		if positiveTotal > 0 && result[index].Growth10mBytes > 0 {
			result[index].PositiveGrowthShare = result[index].Growth10mBytes / positiveTotal
		}
		result[index].Rank = index + 1
	}
	return result
}

func nodeIncidentShadowData(record extensions.SlurmOOMNodeRiskRecord, state nodeIncidentState, predictive, critical, riskDetected bool, transition string, contributors []nodeContributorJob, newUsers []string, quality nodeRiskQualityView) models.JSONB {
	var delta *float64
	if record.CurrentUsageRatio != nil && record.UsageRatio10mAgo != nil {
		value := (*record.CurrentUsageRatio - *record.UsageRatio10mAgo) * 100
		delta = &value
	}
	affectedJobs := make([]nodeAffectedJob, 0, len(record.Jobs))
	for _, job := range record.Jobs {
		affectedJobs = append(affectedJobs, nodeAffectedJob{JobID: job.JobID, InternalJobID: job.InternalJobID, User: job.User, CgroupUser: job.CgroupUser, CgroupUserMismatch: job.CgroupUserMismatch, JobName: job.JobName, Partition: job.Partition, Node: job.Node, CurrentMemoryBytes: job.CurrentMemoryBytes})
	}
	dedupIdentities := make([]string, 0, len(newUsers))
	for _, user := range newUsers {
		dedupIdentities = append(dedupIdentities, extensions.StableObjectKey(fmt.Sprint(record.ClusterID), state.IncidentID, strings.TrimSpace(user)))
	}
	notificationPlan := models.JSONB{
		"mode":                  "suppressed",
		"reason":                "predictive_only_or_no_new_affected_user",
		"grouping":              "cluster_user_leading_10m",
		"delivery":              "shadow_only",
		"dedup_identity_format": "cluster_id:node_incident_id:user",
		"dedup_identities":      dedupIdentities,
	}
	if critical && !quality.AudienceQualityUsable {
		notificationPlan["reason"] = "audience_incomplete"
		notificationPlan["audience_incomplete"] = true
	} else if critical && len(newUsers) > 0 {
		notificationPlan = models.JSONB{
			"mode":                   "critical_immediate",
			"recipients":             newUsers,
			"grouping":               "cluster_user_leading_10m",
			"delivery":               "shadow_only",
			"dedup_identity_format":  "cluster_id:node_incident_id:user",
			"dedup_identities":       dedupIdentities,
			"message":                "当前节点存在较高的内存竞争 / OOM 风险，您的作业可能受到影响。",
			"cluster":                record.ClusterCode,
			"node":                   record.Node,
			"incident_id":            state.IncidentID,
			"incident_started_at":    state.IncidentStartedAt,
			"affected_jobs":          affectedJobs,
			"current_usage_ratio":    record.CurrentUsageRatio,
			"usage_delta_10m_points": delta,
		}
	}
	return models.JSONB{
		"incident_state": state,
		"node_risk": models.JSONB{
			"predictive": predictive, "critical": critical, "risk_detected": riskDetected,
			"reliable": record.Reliable, "quality_code": record.QualityCode,
			"node": record.Node, "instance": record.Instance,
			"current_usage_ratio": record.CurrentUsageRatio, "usage_ratio_10m_ago": record.UsageRatio10mAgo,
			"usage_delta_10m_percentage_points": delta,
			"current_usage_observed_at":         record.CurrentUsageObservedAt, "usage_10m_observed_at": record.UsageRatio10mAgoObservedAt,
			"node_oom_kill_count": record.NodeOOMKillCount, "node_oom_kill_observed_at": record.NodeOOMKillObservedAt,
			"affected_jobs": affectedJobs, "affected_users": uniqueStrings(state.AffectedUsers),
			"contributor_jobs": contributors, "new_notification_users": newUsers,
			"notification_suppression": map[string]string{"predictive": "predictive risk is recorded only; no ordinary user notification"},
			"transition":               transition, "data_quality": quality.data(), "quality": quality.data(),
			"node_quality_usable":            quality.NodeQualityUsable,
			"audience_quality_usable":        quality.AudienceQualityUsable,
			"contributor_quality_usable":     quality.ContributorQualityUsable,
			"node_mapping_missing":           quality.NodeMappingMissing,
			"running_job_missing_cgroup":     quality.RunningJobMissingCgroup,
			"cgroup_missing_running_state":   quality.CgroupMissingRunningState,
			"cgroup_user_mismatch":           quality.CgroupUserMismatch,
			"cgroup_state_temporal_mismatch": quality.CgroupStateTemporalMismatch,
			"audience_incomplete":            quality.AudienceIncomplete,
			"contributor_incomplete":         quality.ContributorIncomplete,
			"query_failure":                  quality.NodeQueryFailure || quality.AudienceQueryFailure || quality.ContributorQueryFailure,
			"audience_semantics":             "affected_users are all reliable RUNNING jobs; contributor_jobs are diagnostic only",
			"notification_plan":              notificationPlan,
		},
	}
}

// nodeRiskDiagnosticRecords contains the complete node telemetry snapshot,
// including nodes that did not create an Incident. It is written only to the
// append-only diagnostic history, never to extension_states, so observing a
// node cannot alter the frozen D2 state machine.
func nodeRiskDiagnosticRecords(records []extensions.SlurmOOMNodeRiskRecord, quality []extensions.DataQuality) []extensions.ShadowSupplementRecord {
	result := make([]extensions.ShadowSupplementRecord, 0, len(records))
	for _, record := range records {
		identity, err := slurmNodeIncidentIdentity(record)
		if err != nil {
			continue
		}
		qualityView := nodeRiskQualityForRecord(record, quality)
		jobs := make([]nodeAffectedJob, 0, len(record.Jobs))
		for _, job := range record.Jobs {
			jobs = append(jobs, nodeAffectedJob{
				JobID: job.JobID, InternalJobID: job.InternalJobID, User: job.User, CgroupUser: job.CgroupUser, CgroupUserMismatch: job.CgroupUserMismatch,
				JobName: job.JobName, Partition: job.Partition, Node: job.Node,
				CurrentMemoryBytes: job.CurrentMemoryBytes,
			})
		}
		data := models.JSONB{
			"diagnostic_only": true,
			"node_risk": models.JSONB{
				"predictive": record.Predictive, "reliable": record.Reliable, "quality_code": record.QualityCode,
				"node": record.Node, "instance": record.Instance,
				"current_usage_ratio": record.CurrentUsageRatio, "usage_ratio_10m_ago": record.UsageRatio10mAgo,
				"current_usage_observed_at": record.CurrentUsageObservedAt,
				"usage_10m_observed_at":     record.UsageRatio10mAgoObservedAt,
				"node_oom_kill_count":       record.NodeOOMKillCount, "node_oom_kill_observed_at": record.NodeOOMKillObservedAt,
				"jobs": jobs, "affected_jobs": jobs, "affected_users": snapshotAffectedUsers(record.Jobs),
				"contributor_jobs": rankNodeContributors(record.Jobs), "data_quality": qualityView.data(), "quality": qualityView.data(),
				"node_quality_usable":            qualityView.NodeQualityUsable,
				"audience_quality_usable":        qualityView.AudienceQualityUsable,
				"contributor_quality_usable":     qualityView.ContributorQualityUsable,
				"node_mapping_missing":           qualityView.NodeMappingMissing,
				"running_job_missing_cgroup":     qualityView.RunningJobMissingCgroup,
				"cgroup_missing_running_state":   qualityView.CgroupMissingRunningState,
				"cgroup_user_mismatch":           qualityView.CgroupUserMismatch,
				"cgroup_state_temporal_mismatch": qualityView.CgroupStateTemporalMismatch,
				"audience_incomplete":            qualityView.AudienceIncomplete,
				"contributor_incomplete":         qualityView.ContributorIncomplete,
				"query_failure":                  qualityView.NodeQueryFailure || qualityView.AudienceQueryFailure || qualityView.ContributorQueryFailure,
			},
		}
		result = append(result, extensions.ShadowSupplementRecord{
			ClusterID: record.ClusterID, ObjectType: slurmNodeObject, ObjectIdentity: identity, Data: data,
		})
	}
	return result
}

// buildNodeRiskNotificationBatches keeps the 10-minute leading aggregation
// identity at (cluster,user). Critical entries are immediate in this Shadow
// plan; later critical entries in the same leading window can be merged by a
// notification layer without delaying the first entry.
func buildNodeRiskNotificationBatches(records []extensions.ShadowSupplementRecord) []nodeNotificationBatch {
	type batchBuilder struct {
		user                           string
		incidents, nodes, jobs, dedups map[string]struct{}
	}
	byGroup := map[string]*batchBuilder{}
	for _, record := range records {
		nodeRisk := jsonObject(record.Data["node_risk"])
		if !boolValue(nodeRisk["critical"]) {
			continue
		}
		newUsers := stringList(nodeRisk["new_notification_users"])
		if len(newUsers) == 0 {
			continue
		}
		state := nodeIncidentState{}
		if err := jsonRoundTrip(record.Data["incident_state"], &state); err != nil {
			continue
		}
		fields := record.ObjectIdentity.Fields
		clusterID := strings.TrimSpace(fmt.Sprint(fields["cluster_id"]))
		node := strings.TrimSpace(fmt.Sprint(fields["node"]))
		currentJobs := []nodeAffectedJob{}
		_ = jsonRoundTrip(nodeRisk["affected_jobs"], &currentJobs)
		for _, user := range newUsers {
			user = strings.TrimSpace(user)
			if user == "" {
				continue
			}
			groupKey := clusterID + ":" + user
			builder := byGroup[groupKey]
			if builder == nil {
				builder = &batchBuilder{user: user, incidents: map[string]struct{}{}, nodes: map[string]struct{}{}, jobs: map[string]struct{}{}, dedups: map[string]struct{}{}}
				byGroup[groupKey] = builder
			}
			builder.incidents[state.IncidentID] = struct{}{}
			builder.dedups[extensions.StableObjectKey(clusterID, state.IncidentID, user)] = struct{}{}
			builder.nodes[node] = struct{}{}
			for _, job := range currentJobs {
				if job.User == user {
					builder.jobs[job.JobID] = struct{}{}
				}
			}
		}
	}
	keys := make([]string, 0, len(byGroup))
	for key := range byGroup {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]nodeNotificationBatch, 0, len(keys))
	for _, key := range keys {
		builder := byGroup[key]
		result = append(result, nodeNotificationBatch{GroupKey: key, Mode: "critical_immediate", Users: []string{builder.user}, IncidentIDs: sortedSet(builder.incidents), Nodes: sortedSet(builder.nodes), AffectedJobIDs: sortedSet(builder.jobs), DedupIdentities: sortedSet(builder.dedups)})
	}
	return result
}

func snapshotAffectedJobs(jobs []extensions.SlurmOOMNodeRiskJob) []nodeAffectedJob {
	byKey := map[string]nodeAffectedJob{}
	for _, job := range jobs {
		byKey[job.JobID] = nodeAffectedJob{JobID: job.JobID, InternalJobID: job.InternalJobID, User: job.User, JobName: job.JobName, Partition: job.Partition, Node: job.Node, CurrentMemoryBytes: job.CurrentMemoryBytes}
	}
	keys := make([]string, 0, len(byKey))
	for key := range byKey {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	result := make([]nodeAffectedJob, 0, len(keys))
	for _, key := range keys {
		result = append(result, byKey[key])
	}
	return result
}

func snapshotAffectedUsers(jobs []extensions.SlurmOOMNodeRiskJob) []string {
	set := map[string]struct{}{}
	for _, job := range jobs {
		if strings.TrimSpace(job.User) != "" {
			set[strings.TrimSpace(job.User)] = struct{}{}
		}
	}
	return sortedSet(set)
}

func stringSet(values []string) map[string]struct{} {
	result := map[string]struct{}{}
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			result[value] = struct{}{}
		}
	}
	return result
}

func sortedSet(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func uniqueStrings(values []string) []string { return sortedSet(stringSet(values)) }

func boolValue(raw any) bool {
	switch value := raw.(type) {
	case bool:
		return value
	case string:
		return strings.EqualFold(strings.TrimSpace(value), "true")
	default:
		return false
	}
}

func incrementInt(values models.JSONB, key string, amount int) {
	current, ok := values[key].(int)
	if !ok {
		current = 0
	}
	values[key] = current + amount
}

func maxFloat(left, right float64) float64 {
	if left > right {
		return left
	}
	return right
}

func jsonRoundTrip(input any, output any) error {
	payload, err := json.Marshal(input)
	if err != nil {
		return err
	}
	return json.Unmarshal(payload, output)
}
