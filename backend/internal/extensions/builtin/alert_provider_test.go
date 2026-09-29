package builtin

import (
	"context"
	"fmt"
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

type providerTestStateStore struct {
	records map[string]extensions.StateRecord
}

func newProviderTestStateStore() *providerTestStateStore {
	return &providerTestStateStore{records: map[string]extensions.StateRecord{}}
}

func providerStateKey(key extensions.StateKey) string {
	return fmt.Sprintf("%s:%s:%d:%s:%s", key.ExtensionKey, key.RuleKey, key.ClusterID, key.ObjectType, key.ObjectKey)
}

func (store *providerTestStateStore) Get(_ context.Context, key extensions.StateKey) (extensions.StateRecord, bool, error) {
	record, ok := store.records[providerStateKey(key)]
	return record, ok, nil
}

func (store *providerTestStateStore) Observe(_ context.Context, key extensions.StateKey, observation extensions.StateObservation) error {
	record := store.records[providerStateKey(key)]
	record.Key = key
	record.Data = observation.Data
	record.LastObservedAt = observation.ObservedAt
	store.records[providerStateKey(key)] = record
	return nil
}

func (store *providerTestStateStore) List(_ context.Context, query extensions.StateQuery) ([]extensions.StateRecord, error) {
	result := make([]extensions.StateRecord, 0)
	for _, record := range store.records {
		if record.Key.ExtensionKey == query.ExtensionKey && record.Key.RuleKey == query.RuleKey && record.Key.ObjectType == query.ObjectType {
			result = append(result, record)
		}
	}
	return result, nil
}

func (store *providerTestStateStore) ClaimNotification(context.Context, extensions.StateKey, extensions.NotificationClaimRequest) (extensions.NotificationClaim, bool, error) {
	return extensions.NotificationClaim{}, false, nil
}
func (store *providerTestStateStore) MarkNotificationSucceeded(context.Context, extensions.StateKey, string, uint, time.Time) error {
	return nil
}
func (store *providerTestStateStore) MarkNotificationFailed(context.Context, extensions.StateKey, string, time.Time, string) error {
	return nil
}

type providerTestStorageSource struct {
	record extensions.StorageQuotaAlertRecord
}

func (source *providerTestStorageSource) Query(context.Context, extensions.StorageQuotaAlertQuery) (extensions.StorageQuotaAlertQueryResult, error) {
	return extensions.StorageQuotaAlertQueryResult{Records: []extensions.StorageQuotaAlertRecord{source.record}}, nil
}

func TestStorageQuotaProviderKeepsHysteresisInExtensionState(t *testing.T) {
	now := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
	ratio := 0.79
	source := &providerTestStorageSource{record: extensions.StorageQuotaAlertRecord{
		Sample: models.StorageQuotaSample{ClusterID: 25, Filesystem: "gpfs", Fileset: "home", QuotaScope: models.StorageQuotaScopeFileset, ObjectType: "user", ObjectName: "alice", Cluster: models.Cluster{ID: 25, Code: "hanhai25"}},
		Ratio:  ratio, ObservedAt: now, IdentityKey: "cluster=25/filesystem=gpfs/fileset=home/object_type=user/object_name=alice",
	}}
	state := newProviderTestStateStore()
	provider := NewStorageQuotaProvider()
	request := extensions.EvaluationRequest{
		ExtensionKey: StorageQuotaExtensionKey, Now: now, Runtime: extensions.Runtime{StorageQuota: source, State: state},
		Config: models.JSONB{
			"source": models.JSONB{"cluster_codes": []any{"hanhai25"}},
			"query":  models.JSONB{"usage_field": "block_usage_ratio"},
			"policy": models.JSONB{"threshold_ratio": 0.8, "cooldown_seconds": 604800, "sample_max_age_seconds": 900},
		},
	}
	first, err := provider.Evaluate(context.Background(), request)
	if err != nil || len(first.Findings) != 1 {
		t.Fatalf("first evaluation: findings=%d err=%v", len(first.Findings), err)
	}
	if first.Findings[0].State != "rearmed" || first.Findings[0].Notify == nil || *first.Findings[0].Notify {
		t.Fatalf("below threshold should rearm without notifying: %#v", first.Findings[0])
	}
	if err := state.Observe(context.Background(), firstStateKey(first.Findings[0]), extensions.StateObservation{ObservedAt: &now, Data: models.JSONB{"evidence": first.Findings[0].Evidence}}); err != nil {
		t.Fatal(err)
	}

	source.record.Ratio = 0.82
	request.Now = now.Add(time.Hour)
	second, err := provider.Evaluate(context.Background(), request)
	if err != nil || len(second.Findings) != 1 {
		t.Fatalf("second evaluation: findings=%d err=%v", len(second.Findings), err)
	}
	if second.Findings[0].State != "firing" || second.Findings[0].Notify == nil || !*second.Findings[0].Notify {
		t.Fatalf("rearmed threshold crossing should notify: %#v", second.Findings[0])
	}
	if err := state.Observe(context.Background(), firstStateKey(second.Findings[0]), extensions.StateObservation{ObservedAt: &request.Now, Data: models.JSONB{"evidence": second.Findings[0].Evidence}}); err != nil {
		t.Fatal(err)
	}
	stateRecord, _, _ := state.Get(context.Background(), firstStateKey(second.Findings[0]))
	stateRecord.LastNotificationAt = &request.Now
	state.records[providerStateKey(firstStateKey(second.Findings[0]))] = stateRecord

	third, err := provider.Evaluate(context.Background(), request)
	if err != nil || len(third.Findings) != 1 {
		t.Fatalf("third evaluation: findings=%d err=%v", len(third.Findings), err)
	}
	if third.Findings[0].State != "active" || third.Findings[0].Notify == nil || *third.Findings[0].Notify {
		t.Fatalf("continuous high usage must not notify again: %#v", third.Findings[0])
	}
}

func TestStorageQuotaProviderTreatsUsageAboveLimitAsBusinessRisk(t *testing.T) {
	now := time.Date(2026, 9, 22, 8, 0, 0, 0, time.UTC)
	usage := 235.28
	limit := 100.0
	source := &providerTestStorageSource{record: extensions.StorageQuotaAlertRecord{
		Sample: models.StorageQuotaSample{
			ClusterID: 25, Filesystem: "gpfs", Fileset: "home", QuotaScope: models.StorageQuotaScopeFileset,
			ObjectType: "user", ObjectName: "saa22013036", Cluster: models.Cluster{ID: 25, Code: "hanhai25"},
			BlockUsageBytes: &usage, BlockLimitBytes: &limit,
		},
		Ratio: 2.3528, ObservedAt: now,
		IdentityKey: "cluster=25/filesystem=gpfs/fileset=home/object_type=user/object_name=saa22013036",
	}}
	result, err := NewStorageQuotaProvider().Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: StorageQuotaExtensionKey,
		Now:          now,
		Runtime:      extensions.Runtime{StorageQuota: source, State: newProviderTestStateStore()},
		Config: models.JSONB{
			"policy": models.JSONB{"enabled": true, "threshold_ratio": 0.8, "sample_max_age_seconds": 900},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Quality) != 0 {
		t.Fatalf("usage above quota limit must not be classified as data quality failure: %#v", result.Quality)
	}
	if len(result.Findings) != 1 || result.Findings[0].State != "firing" || result.Findings[0].Notify == nil || !*result.Findings[0].Notify {
		t.Fatalf("usage above quota limit should remain a business-risk finding: %#v", result.Findings)
	}
}

func TestStorageQuotaProviderReusesPendingNotificationKeyOnRetry(t *testing.T) {
	now := time.Date(2026, 9, 15, 8, 0, 0, 0, time.UTC)
	identity := "cluster=25/filesystem=gpfs/fileset=home/object_type=user/object_name=alice"
	source := &providerTestStorageSource{record: extensions.StorageQuotaAlertRecord{
		Sample: models.StorageQuotaSample{
			ClusterID: 25, Filesystem: "gpfs", Fileset: "home", QuotaScope: models.StorageQuotaScopeFileset,
			ObjectType: "user", ObjectName: "alice", Cluster: models.Cluster{ID: 25, Code: "hanhai25"},
		},
		Ratio: 0.82, ObservedAt: now, IdentityKey: identity,
	}}
	state := newProviderTestStateStore()
	key := extensions.StateKey{
		ExtensionKey: StorageQuotaExtensionKey, RuleKey: "storage-quota-usage", ClusterID: 25,
		ObjectType: "gpfs_user_quota", ObjectKey: extensions.StableObjectKey(identity),
	}
	retryAt := now.Add(-time.Minute)
	state.records[providerStateKey(key)] = extensions.StateRecord{
		Key:                  key,
		NextRetryAt:          &retryAt,
		Data:                 models.JSONB{extensions.PendingNotificationIdempotencyKey: "gpfs-original-attempt"},
		NotificationSequence: 4,
	}
	result, err := NewStorageQuotaProvider().Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: StorageQuotaExtensionKey, Now: now,
		Runtime: extensions.Runtime{StorageQuota: source, State: state},
		Config:  models.JSONB{"policy": models.JSONB{"enabled": true, "threshold_ratio": 0.8, "sample_max_age_seconds": 900}},
	})
	if err != nil || len(result.Findings) != 1 {
		t.Fatalf("retry evaluation: findings=%d err=%v", len(result.Findings), err)
	}
	if result.Findings[0].DedupKey != "gpfs-original-attempt" {
		t.Fatalf("GPFS retry key = %q, want original attempt key", result.Findings[0].DedupKey)
	}
}

func TestSlurmOOMProviderReusesPendingNotificationKeyOnRetry(t *testing.T) {
	now := time.Date(2026, 9, 15, 8, 0, 0, 0, time.UTC)
	current := 700.0
	usage := 0.95
	available := 100.0
	state := newProviderTestStateStore()
	key := extensions.StateKey{
		ExtensionKey: SlurmOOMRiskExtensionKey, RuleKey: "slurm-oom-risk", ClusterID: 25,
		ObjectType: "slurm_job", ObjectKey: "123456",
	}
	retryAt := now.Add(-time.Minute)
	state.records[providerStateKey(key)] = extensions.StateRecord{
		Key:                  key,
		NextRetryAt:          &retryAt,
		Data:                 models.JSONB{extensions.PendingNotificationIdempotencyKey: "oom-original-attempt"},
		NotificationSequence: 2,
	}
	source := &countingOOMSource{result: extensions.SlurmOOMRiskQueryResult{Records: []extensions.SlurmOOMRiskRecord{{
		ClusterID: 25, ClusterCode: "hanhai25", JobID: "123456", User: "alice", JobName: "train", Partition: "gpu", ObservedAt: now,
		Nodes: []extensions.SlurmOOMRiskNode{{Node: "cnode01", PredictedGrowthBytes: 200, CurrentMemoryBytes: &current, NodeMemoryUsageRatio: &usage, NodeMemoryAvailableBytes: &available, ObservedAt: now}},
	}}}}
	result, err := NewSlurmOOMRiskProvider().Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: SlurmOOMRiskExtensionKey, Now: now,
		Runtime: extensions.Runtime{SlurmOOMRisk: source, State: state},
		Config:  models.JSONB{"policy": models.JSONB{"enabled": true}},
	})
	if err != nil || len(result.Findings) != 1 {
		t.Fatalf("OOM retry evaluation: findings=%d err=%v", len(result.Findings), err)
	}
	if result.Findings[0].DedupKey != "oom-original-attempt" {
		t.Fatalf("OOM retry key = %q, want original attempt key", result.Findings[0].DedupKey)
	}
}

func firstStateKey(finding extensions.Finding) extensions.StateKey {
	return extensions.StateKey{ExtensionKey: finding.ExtensionKey, RuleKey: finding.RuleKey, ClusterID: finding.Identity.ClusterID, ObjectType: finding.Identity.ObjectType, ObjectKey: finding.Identity.ObjectKey}
}
