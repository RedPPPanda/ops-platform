package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/extensions/builtin"
	"ops-platform/backend/internal/models"
)

func TestSlurmOOMRiskExtensionFormatterGroupsByClusterAndUser(t *testing.T) {
	now := time.Date(2026, 9, 14, 9, 0, 0, 0, time.UTC)
	formatter := NewSlurmOOMRiskNotificationFormatter()
	findings := []extensions.Finding{
		testOOMFinding("1001", "alice", 25, "hanhai25", "train-a", "gpu", "cnode01"),
		testOOMFinding("1002", "alice", 25, "hanhai25", "train-b", "gpu", "cnode02"),
	}
	result, err := formatter.Format(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: "slurm-oom-risk", Now: now,
		Config: models.JSONB{
			"policy":       models.JSONB{"trend_window_seconds": 600, "forecast_seconds": 2400, "cooldown_seconds": 43200},
			"notification": models.JSONB{"channel_key": "feishu-webhook", "email_connector_key": "ustc-email-lookup", "subject": "OOM 风险", "content_type": "text/plain"},
		},
	}, findings)
	if err != nil {
		t.Fatal(err)
	}
	if len(result) != 1 || len(result[0].FindingKeys) != 2 {
		t.Fatalf("expected one grouped notification: %#v", result)
	}
	if result[0].Recipients[0].Key != "alice" || !strings.Contains(result[0].Content, "JobID：1001") || !strings.Contains(result[0].Content, "JobID：1002") {
		t.Fatalf("grouped notification lost user/job details: %#v", result[0])
	}
}

func TestSlurmOOMNotificationShadowUsesBuiltInFormatterObjectSet(t *testing.T) {
	now := time.Date(2026, 9, 14, 9, 0, 0, 0, time.UTC)
	registry := builtin.NewProviderRegistry()
	identity := func(jobID string) extensions.ObjectIdentity {
		return extensions.ObjectIdentity{
			Key:    extensions.StableObjectKey("cluster=25/job=" + jobID),
			Fields: models.JSONB{"cluster_id": uint(25), "job_id": jobID, "user": "alice", "object_type": "slurm_job"},
		}
	}
	objects := make([]extensions.ShadowObjectComparison, 0, 2)
	for _, jobID := range []string{"1001", "1002"} {
		objectIdentity := identity(jobID)
		finding := testOOMFinding(jobID, "alice", 25, "hanhai25", "train-"+jobID, "gpu", "cnode01")
		objects = append(objects, extensions.ShadowObjectComparison{
			ObjectType: "slurm_job", ObjectIdentity: objectIdentity, LegacyObjectIdentity: objectIdentity,
			LegacyResult: true, RuleResult: true, LegacyState: "firing", LegacyFinding: &finding,
			LegacyEvidence: finding.Evidence, ComparedAt: now,
		})
	}
	rule := extensions.RuleDefinition{
		ContractVersion: extensions.ContractVersion, Key: "slurm-oom-risk", Name: "OOM risk", ExtensionKey: "slurm-oom-risk", ObjectType: "slurm_job", Enabled: true,
		Condition: extensions.RuleCondition{MetricKey: "risk", Operator: "==", Value: true},
	}
	state := extensions.StateShadowEvaluationResult{ExtensionKey: "slurm-oom-risk", RuleKey: rule.Key, ComparedAt: now}
	for _, object := range objects {
		state.Objects = append(state.Objects, extensions.StateShadowObjectComparison{
			ObjectType: object.ObjectType, ObjectIdentity: object.ObjectIdentity,
			PreviousState: "inactive", ShadowPreviousState: "inactive", LegacyNextState: "firing", ShadowNextState: "firing",
			LegacyShouldNotify: true, ShadowShouldNotify: true, TransitionReason: "legacy=condition_met;shadow=condition_met", ComparedAt: now,
		})
	}
	result, err := extensions.NewNotificationShadowEngine(registry).Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: "slurm-oom-risk", Now: now, Config: models.JSONB{
			"policy":       models.JSONB{"trend_window_seconds": 600, "forecast_seconds": 2400, "cooldown_seconds": 43200},
			"notification": models.JSONB{"channel_key": "feishu-webhook", "email_connector_key": "ustc-email-lookup", "subject": "OOM 风险", "content_type": "text/plain"},
		},
		Runtime: extensions.Runtime{SlurmOOMRiskNotifications: NewSlurmOOMRiskNotificationFormatter()},
	}, extensions.ShadowEvaluationResult{ExtensionKey: "slurm-oom-risk", RuleKey: rule.Key, ComparedAt: now, Rule: rule, Objects: objects}, state)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Groups) != 1 || result.Groups[0].Mismatch {
		t.Fatalf("built-in OOM formatter shadow plan mismatch: %#v", result)
	}
	if len(result.Groups[0].Legacy.IncludedObjects) != 2 || !extensionsTestSameStringSet(result.Groups[0].Legacy.IncludedObjects, result.Groups[0].Shadow.IncludedObjects) {
		t.Fatalf("built-in OOM formatter changed the exact Job object set: %#v", result.Groups[0])
	}
}

func TestStorageQuotaNotificationShadowAcceptsFilesystemQuotaAndRejectsIncompleteEvidence(t *testing.T) {
	now := time.Date(2026, 9, 14, 10, 0, 0, 0, time.UTC)
	notify := true
	identity := extensions.ObjectIdentity{
		Key: extensions.StableObjectKey("cluster=25/filesystem=gpfsdev/fileset=home/user=alice"),
		Fields: models.JSONB{
			"cluster_id": uint(25), "cluster_code": "hanhai25", "filesystem": "gpfsdev",
			"fileset": "home", "object_type": "user", "object_name": "alice", "user": "alice",
		},
	}
	finding := extensions.Finding{
		ExtensionKey: builtin.StorageQuotaExtensionKey, RuleKey: "storage-quota-usage",
		Identity: extensions.FindingIdentity{
			ClusterID: 25, ObjectType: "gpfs_user_quota", ObjectKey: identity.Key,
			SubjectType: "user", SubjectKey: "alice",
		},
		DisplayID: "alice", State: "firing", Notify: &notify, Severity: "warning",
		DedupKey: "gpfs-storage-quota:test:1", ObservedAt: now,
		Evidence: models.JSONB{
			"cluster_code": "hanhai25", "filesystem": "gpfsdev", "fileset": "home",
			"object_type": "user", "object_name": "alice", "object_id": "1001",
			"block_usage_bytes": 81.0, "block_limit_bytes": 100.0, "block_usage_ratio": 0.81,
			"observed_at": now.Format(time.RFC3339Nano),
		},
	}
	condition := extensions.ShadowEvaluationResult{
		ExtensionKey: builtin.StorageQuotaExtensionKey, RuleKey: "storage-quota-usage", ComparedAt: now,
		Objects: []extensions.ShadowObjectComparison{{
			ObjectType: "gpfs_user_quota", ObjectIdentity: identity, LegacyObjectIdentity: identity,
			LegacyResult: true, RuleResult: true, LegacyState: "firing", LegacyFinding: &finding,
			LegacyEvidence: finding.Evidence, ComparedAt: now,
		}},
	}
	state := extensions.StateShadowEvaluationResult{
		ExtensionKey: builtin.StorageQuotaExtensionKey, RuleKey: "storage-quota-usage", ComparedAt: now,
		Objects: []extensions.StateShadowObjectComparison{{
			ObjectType: "gpfs_user_quota", ObjectIdentity: identity,
			PreviousState: "inactive", ShadowPreviousState: "inactive", LegacyNextState: "firing", ShadowNextState: "firing",
			LegacyShouldNotify: true, ShadowShouldNotify: true, TransitionReason: "legacy=condition_met;shadow=condition_met", ComparedAt: now,
		}},
	}
	request := extensions.EvaluationRequest{
		ExtensionKey: builtin.StorageQuotaExtensionKey, Now: now,
		Config: models.JSONB{
			"policy":       models.JSONB{"threshold_ratio": 0.8, "cooldown_seconds": 604800},
			"notification": models.JSONB{"channel_key": "feishu-webhook", "email_connector_key": "ustc-email-lookup", "subject": "GPFS 用户存储用量告警", "content_type": "text/plain"},
		},
		Runtime: extensions.Runtime{StorageQuotaNotifications: NewStorageQuotaAlertNotificationFormatter()},
	}
	result, err := extensions.NewNotificationShadowEngine(builtin.NewProviderRegistry()).Evaluate(context.Background(), request, condition, state)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Groups) != 1 || result.Groups[0].Mismatch || result.Stats["mismatches"] != 0 {
		t.Fatalf("complete GPFS evidence should produce equivalent plans: %#v", result)
	}
	if len(result.Groups[0].Legacy.IncludedObjects) != 1 || len(result.Groups[0].Shadow.IncludedObjects) != 1 {
		t.Fatalf("complete GPFS evidence was not included on both plans: %#v", result.Groups[0])
	}

	filesystemLevel := finding
	filesystemLevel.Evidence = models.JSONB{}
	for key, value := range finding.Evidence {
		filesystemLevel.Evidence[key] = value
	}
	filesystemLevel.Evidence["fileset"] = ""
	if requests, err := NewStorageQuotaAlertNotificationFormatter().Format(context.Background(), request, []extensions.Finding{filesystemLevel}); err != nil || len(requests) != 1 {
		t.Fatalf("filesystem-level GPFS evidence should be accepted: requests=%#v err=%v", requests, err)
	}

	incomplete := finding
	incomplete.Evidence = models.JSONB{}
	_, err = NewStorageQuotaAlertNotificationFormatter().Format(context.Background(), request, []extensions.Finding{incomplete})
	if err == nil || !strings.Contains(err.Error(), "incomplete evidence") {
		t.Fatalf("incomplete GPFS evidence must be rejected without a fabricated fileset: %v", err)
	}
}

func TestStorageQuotaSampleHasUnboundedBlockLimit(t *testing.T) {
	zero := float64(0)
	positive := float64(100)

	if !storageQuotaSampleHasUnboundedBlockLimit(models.StorageQuotaSample{BlockLimitBytes: &zero}) {
		t.Fatal("zero block limit must be classified as an unbounded quota")
	}
	if storageQuotaSampleHasUnboundedBlockLimit(models.StorageQuotaSample{BlockLimitBytes: &positive}) {
		t.Fatal("positive block limit must remain eligible for ratio validation")
	}
	if storageQuotaSampleHasUnboundedBlockLimit(models.StorageQuotaSample{}) {
		t.Fatal("missing block limit must remain distinguishable from an unbounded quota")
	}
}

func TestStorageQuotaPartialQualityIsScopedPerCluster(t *testing.T) {
	qualities := storageQuotaPartialQualities(map[uint]storageQuotaPartialQuality{
		2: {ClusterID: 2, ClusterCode: "hanhai22", PartialCount: 1, ScopeInvalidCount: 1},
		3: {ClusterID: 3, ClusterCode: "hanhai25", PartialCount: 2, StaleCount: 2},
	}, storageQuotaPartialQuality{}, 15*time.Minute)
	if len(qualities) != 2 {
		t.Fatalf("quality should be emitted per affected cluster, got %d: %#v", len(qualities), qualities)
	}
	if qualities[0].Scope["cluster_id"] != uint(2) || qualities[1].Scope["cluster_id"] != uint(3) {
		t.Fatalf("quality scopes are not localized: %#v", qualities)
	}
	for _, quality := range qualities {
		if quality.Status != extensions.DataQualityPartial || quality.Code != "storage_quota_sample_invalid_or_stale" {
			t.Fatalf("unexpected storage quality: %#v", quality)
		}
		if _, unlocalized := quality.Scope["unlocalized"]; unlocalized {
			t.Fatalf("cluster-scoped quality must not be marked unlocalized: %#v", quality)
		}
	}
}

func TestStorageQuotaPartialQualityWithoutClusterIsUnlocalized(t *testing.T) {
	qualities := storageQuotaPartialQualities(nil, storageQuotaPartialQuality{
		PartialCount:      1,
		InvalidRatioCount: 1,
	}, 15*time.Minute)
	if len(qualities) != 1 {
		t.Fatalf("unlocalized partial quality should produce one quality record, got %d", len(qualities))
	}
	if qualities[0].Scope["unlocalized"] != true {
		t.Fatalf("unlocalized partial quality lost its fail-closed marker: %#v", qualities[0])
	}
	if _, ok := qualities[0].Scope["cluster_id"]; ok {
		t.Fatalf("unlocalized quality must not claim a cluster: %#v", qualities[0])
	}
}

func extensionsTestSameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	seen := map[string]struct{}{}
	for _, value := range left {
		seen[value] = struct{}{}
	}
	for _, value := range right {
		if _, ok := seen[value]; !ok {
			return false
		}
	}
	return true
}

func testOOMFinding(jobID, user string, clusterID uint, clusterCode, jobName, partition, node string) extensions.Finding {
	return extensions.Finding{
		ExtensionKey: "slurm-oom-risk", RuleKey: "slurm-oom-risk",
		Identity:  extensions.FindingIdentity{ClusterID: clusterID, ObjectType: "slurm_job", ObjectKey: jobID, SubjectType: "user", SubjectKey: user},
		DisplayID: jobID, State: "firing", Severity: "warning", DedupKey: "finding:" + jobID, ObservedAt: time.Now().UTC(),
		Evidence: models.JSONB{
			"cluster_code": clusterCode, "job_id": jobID, "job_name": jobName, "partition": partition,
			"risk_nodes": []any{models.JSONB{"node": node, "predicted_growth_bytes": float64(1024), "current_memory_bytes": float64(2048), "node_memory_usage_ratio": 0.8, "node_memory_available_bytes": float64(512)}},
		},
	}
}
