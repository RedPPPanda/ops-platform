package builtin

import (
	"context"
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

type observationTestOOMSource struct {
	result extensions.SlurmOOMRiskQueryResult
}

func (source observationTestOOMSource) Query(context.Context, extensions.SlurmOOMRiskQuery) (extensions.SlurmOOMRiskQueryResult, error) {
	return source.result, nil
}

func TestBuiltinProviderRegistryCapabilities(t *testing.T) {
	items, err := NewProviderRegistry().Capabilities()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 {
		t.Fatalf("capability catalogs = %d, want GPFS, Job Health, and OOM catalogs", len(items))
	}
	if items[0].ProviderKey != StorageQuotaExtensionKey || items[1].ProviderKey != JobHealthExtensionKey || items[2].ProviderKey != SlurmOOMRiskExtensionKey {
		t.Fatalf("unexpected capability order: %#v", items)
	}
}

func TestStorageQuotaProviderEmitsStandardObservations(t *testing.T) {
	sourceTimestamp := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
	observedAt := sourceTimestamp.Add(2 * time.Minute)
	quota := 100.0
	limit := 120.0
	used := 97.0
	provider := NewStorageQuotaProvider()
	dataSource := &providerTestStorageSource{record: extensions.StorageQuotaAlertRecord{
		Sample: models.StorageQuotaSample{
			ClusterID: 25, Cluster: models.Cluster{ID: 25, Code: "hanhai25"},
			Filesystem: "gpfs", Fileset: "home", QuotaScope: models.StorageQuotaScopeFileset, ObjectType: "user", ObjectName: "alice",
			BlockUsageBytes: &used, BlockQuotaBytes: &quota, BlockLimitBytes: &limit,
		},
		Ratio: 0.81, ObservedAt: sourceTimestamp,
		IdentityKey: "cluster=25/filesystem=gpfs/fileset=home/object_type=user/object_name=alice",
	}}
	result, err := provider.Observe(context.Background(), extensions.ObservationRequest{
		ExtensionKey: StorageQuotaExtensionKey, Now: observedAt,
		Runtime: extensions.Runtime{StorageQuota: dataSource},
		Config:  models.JSONB{"policy": models.JSONB{"sample_max_age_seconds": 900}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Observations) != 5 {
		t.Fatalf("observation count = %d, want 5", len(result.Observations))
	}
	for _, observation := range result.Observations {
		if observation.ObjectType != gpfsUserQuotaObject || observation.ObjectIdentity.Fields["user"] != "alice" {
			t.Fatalf("unexpected GPFS observation identity: %#v", observation)
		}
		if !observation.SourceTimestamp.Equal(sourceTimestamp) || !observation.ObservedAt.Equal(observedAt) {
			t.Fatalf("observation time semantics were not preserved: %#v", observation)
		}
	}
}

func TestGPFSFilesystemLevelQuotaKeepsEmptyFilesetAsIdentityValue(t *testing.T) {
	filesystemLevel, err := extensions.NewObjectIdentity(gpfsUserQuotaObjectDescriptor(), models.JSONB{
		"cluster_id": uint(25), "filesystem": "gpfsdev", "fileset": "", "user": "xunyingsun",
	})
	if err != nil {
		t.Fatal(err)
	}
	namedFileset, err := extensions.NewObjectIdentity(gpfsUserQuotaObjectDescriptor(), models.JSONB{
		"cluster_id": uint(25), "filesystem": "gpfsdev", "fileset": "root", "user": "xunyingsun",
	})
	if err != nil {
		t.Fatal(err)
	}
	if filesystemLevel.Key == namedFileset.Key {
		t.Fatal("filesystem-level and named-fileset quota identities must remain distinct")
	}
	if value := filesystemLevel.Fields["fileset"]; value != "" {
		t.Fatalf("filesystem-level identity changed the source fileset value: %#v", filesystemLevel.Fields)
	}
}

func TestSlurmOOMProviderEmitsRiskAndRunningObservations(t *testing.T) {
	sourceTimestamp := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
	observedAt := sourceTimestamp.Add(90 * time.Second)
	current := 700.0
	usageRatio := 0.95
	available := 100.0
	result, err := NewSlurmOOMRiskProvider().Observe(context.Background(), extensions.ObservationRequest{
		ExtensionKey: SlurmOOMRiskExtensionKey, Now: observedAt,
		Runtime: extensions.Runtime{SlurmOOMRisk: observationTestOOMSource{result: extensions.SlurmOOMRiskQueryResult{
			Records: []extensions.SlurmOOMRiskRecord{{
				ClusterID: 25, ClusterCode: "hanhai25", JobID: "123456", User: "alice",
				JobName: "train", Partition: "gpu", ObservedAt: sourceTimestamp,
				RunningStateObservedAt: sourceTimestamp.Add(-15 * time.Second),
				Nodes: []extensions.SlurmOOMRiskNode{{
					Node: "cnode01", Instance: "10.0.0.1", InternalJobID: "123456",
					PredictedGrowthBytes: 200, CurrentMemoryBytes: &current,
					NodeMemoryUsageRatio: &usageRatio, NodeMemoryAvailableBytes: &available,
					ObservedAt: sourceTimestamp,
				}},
			}},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Observations) != 9 {
		t.Fatalf("observation count = %d, want baseline/state plus seven factual/derived metrics", len(result.Observations))
	}
	seen := map[string]bool{}
	for _, observation := range result.Observations {
		seen[observation.MetricKey] = true
		if observation.ObjectIdentity.Fields["cluster_id"] != uint(25) || observation.ObjectIdentity.Fields["job_id"] != "123456" {
			t.Fatalf("unexpected Slurm identity: %#v", observation.ObjectIdentity)
		}
	}
	for _, key := range []string{"oom_risk_detected", "job_state", "oom_job_memory_growth_positive", "oom_node_forecast_exceeds_available", "memory_current_bytes", "memory_predicted_growth_bytes", "memory_predicted_bytes", "node_memory_usage_percent", "node_memory_available_bytes"} {
		if !seen[key] {
			t.Fatalf("missing standard OOM metric %q", key)
		}
	}
}

func TestSlurmOOMObservationIdentityUsesArrayDisplayJobID(t *testing.T) {
	now := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
	current := 700.0
	usageRatio := 0.95
	available := 100.0
	result, err := NewSlurmOOMRiskProvider().Observe(context.Background(), extensions.ObservationRequest{
		ExtensionKey: SlurmOOMRiskExtensionKey, Now: now,
		Runtime: extensions.Runtime{SlurmOOMRisk: observationTestOOMSource{result: extensions.SlurmOOMRiskQueryResult{Records: []extensions.SlurmOOMRiskRecord{{
			ClusterID: 25, ClusterCode: "hanhai25", JobID: "123_7", InternalJobIDs: []string{"internal-123"}, User: "alice", JobName: "train", Partition: "gpu",
			ObservedAt: now, RunningStateObservedAt: now,
			Nodes: []extensions.SlurmOOMRiskNode{{Node: "cnode01", PredictedGrowthBytes: 200, CurrentMemoryBytes: &current, NodeMemoryUsageRatio: &usageRatio, NodeMemoryAvailableBytes: &available, ObservedAt: now}},
		}}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Observations) == 0 {
		t.Fatal("expected observations")
	}
	identity := result.Observations[0].ObjectIdentity
	if identity.Fields["job_id"] != "123_7" || identity.Fields["job_id"] == "internal-123" {
		t.Fatalf("array display JobID was not used as object identity: %#v", identity)
	}
}
