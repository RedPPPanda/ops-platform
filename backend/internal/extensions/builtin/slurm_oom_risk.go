package builtin

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

const SlurmOOMRiskExtensionKey = "slurm-oom-risk"

type SlurmOOMRiskProvider struct{}

func NewSlurmOOMRiskProvider() *SlurmOOMRiskProvider {
	return &SlurmOOMRiskProvider{}
}

func (provider *SlurmOOMRiskProvider) Manifest() extensions.Manifest {
	return extensions.Manifest{
		ContractVersion: extensions.ContractVersion,
		Key:             SlurmOOMRiskExtensionKey,
		Version:         "1.0.0",
		Name:            "Slurm 作业内存耗尽风险告警",
		Runtime:         extensions.RuntimeBuiltin,
		Provider:        "builtin.slurm_oom_risk",
		Capabilities:    []string{"prometheus.query", "state.store", "notification.send", "user.email.lookup"},
		Dependencies:    []string{"datasources", "alert_notifications"},
	}
}

func (provider *SlurmOOMRiskProvider) Evaluate(ctx context.Context, request extensions.EvaluationRequest) (extensions.EvaluationResult, error) {
	if provider == nil {
		return extensions.EvaluationResult{}, fmt.Errorf("slurm OOM risk provider is required")
	}
	if request.Runtime.SlurmOOMRisk == nil {
		return extensions.EvaluationResult{}, fmt.Errorf("slurm OOM risk data source capability is required")
	}
	if request.Runtime.State == nil {
		return extensions.EvaluationResult{}, fmt.Errorf("slurm OOM risk state capability is required")
	}
	policy := jsonObject(request.Config["policy"])
	if !builtinBoolWithDefault(policy["enabled"], true) {
		return extensions.EvaluationResult{}, nil
	}
	queryResult, err := request.Runtime.SlurmOOMRisk.Query(ctx, extensions.SlurmOOMRiskQuery{Config: request.Config, Now: request.Now})
	if err != nil {
		return extensions.EvaluationResult{}, err
	}
	result := extensions.EvaluationResult{Stats: ensureJSONB(queryResult.Stats), Quality: queryResult.Quality}
	for _, record := range queryResult.Records {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if record.ClusterID == 0 || strings.TrimSpace(record.JobID) == "" || strings.TrimSpace(record.User) == "" || strings.TrimSpace(record.JobName) == "" || strings.TrimSpace(record.Partition) == "" || len(record.Nodes) == 0 {
			continue
		}
		observedAt := record.ObservedAt.UTC()
		if observedAt.IsZero() {
			observedAt = request.Now.UTC()
		}
		stateKey := extensions.StateKey{
			ExtensionKey: SlurmOOMRiskExtensionKey,
			RuleKey:      "slurm-oom-risk",
			ClusterID:    record.ClusterID,
			ObjectType:   "slurm_job",
			ObjectKey:    strings.TrimSpace(record.JobID),
		}
		state, _, err := request.Runtime.State.Get(ctx, stateKey)
		if err != nil {
			return result, err
		}
		sequence := state.NotificationSequence + 1
		if state.NextRetryAt != nil && state.NotificationSequence > 0 {
			sequence = state.NotificationSequence
		}
		evidence := slurmOOMFindingEvidence(record)
		dedupKey := fmt.Sprintf("slurm-oom-risk:v2:%d:%s:%d", record.ClusterID, extensions.StableObjectKey(record.JobID), sequence)
		dedupKey = retryAwareDedupKey(state, dedupKey)
		result.Findings = append(result.Findings, extensions.Finding{
			ExtensionKey: SlurmOOMRiskExtensionKey,
			RuleKey:      "slurm-oom-risk",
			Identity: extensions.FindingIdentity{
				ClusterID: record.ClusterID, ObjectType: "slurm_job", ObjectKey: strings.TrimSpace(record.JobID),
				SubjectType: "user", SubjectKey: strings.TrimSpace(record.User),
			},
			DisplayID:  record.JobID,
			State:      "firing",
			Severity:   "warning",
			DedupKey:   dedupKey,
			ObservedAt: observedAt,
			Evidence:   evidence,
			Message:    "根据近期内存持续增长趋势判断，作业未来存在内存不足风险",
		})
	}
	return result, nil
}

func (provider *SlurmOOMRiskProvider) FormatNotifications(ctx context.Context, request extensions.EvaluationRequest, findings []extensions.Finding) ([]extensions.NotificationRequest, error) {
	if provider == nil || request.Runtime.SlurmOOMRiskNotifications == nil {
		return nil, fmt.Errorf("slurm OOM risk notification formatter capability is required")
	}
	return request.Runtime.SlurmOOMRiskNotifications.Format(ctx, request, findings)
}

func slurmOOMFindingEvidence(record extensions.SlurmOOMRiskRecord) models.JSONB {
	nodes := make([]any, 0, len(record.Nodes))
	for _, node := range record.Nodes {
		item := models.JSONB{
			"node": node.Node, "instance": node.Instance, "internal_job_id": node.InternalJobID,
			"predicted_growth_bytes": node.PredictedGrowthBytes,
			"observed_at":            node.ObservedAt.UTC().Format(time.RFC3339Nano),
		}
		if node.CurrentMemoryBytes != nil {
			item["current_memory_bytes"] = *node.CurrentMemoryBytes
		}
		if node.NodeMemoryUsageRatio != nil {
			item["node_memory_usage_ratio"] = *node.NodeMemoryUsageRatio
		}
		if node.NodeMemoryAvailableBytes != nil {
			item["node_memory_available_bytes"] = *node.NodeMemoryAvailableBytes
		}
		nodes = append(nodes, item)
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		left, _ := nodes[i].(models.JSONB)
		right, _ := nodes[j].(models.JSONB)
		return fmt.Sprint(left["node"]) < fmt.Sprint(right["node"])
	})
	return models.JSONB{
		"cluster_code": record.ClusterCode, "job_id": record.JobID, "user": record.User,
		"job_name": record.JobName, "partition": record.Partition,
		"internal_job_ids": record.InternalJobIDs, "risk_nodes": nodes,
		"observed_at": record.ObservedAt.UTC().Format(time.RFC3339Nano),
	}
}
