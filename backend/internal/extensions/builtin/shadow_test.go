package builtin

import (
	"context"
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

type countingStorageQuotaSource struct {
	record extensions.StorageQuotaAlertRecord
	calls  int
}

func (source *countingStorageQuotaSource) Query(context.Context, extensions.StorageQuotaAlertQuery) (extensions.StorageQuotaAlertQueryResult, error) {
	source.calls++
	return extensions.StorageQuotaAlertQueryResult{Records: []extensions.StorageQuotaAlertRecord{source.record}}, nil
}

type countingOOMSource struct {
	result extensions.SlurmOOMRiskQueryResult
	calls  int
}

func (source *countingOOMSource) Query(context.Context, extensions.SlurmOOMRiskQuery) (extensions.SlurmOOMRiskQueryResult, error) {
	source.calls++
	return source.result, nil
}

func TestGPFSShadowComparisonUsesOneSourceSnapshotAndMatchesThreshold(t *testing.T) {
	now := time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	source := &countingStorageQuotaSource{record: extensions.StorageQuotaAlertRecord{
		Sample: models.StorageQuotaSample{
			ClusterID: 25, Cluster: models.Cluster{ID: 25, Code: "hanhai25"},
			Filesystem: "gpfs", Fileset: "home", QuotaScope: models.StorageQuotaScopeFileset, ObjectType: "user", ObjectName: "alice",
		},
		Ratio: 0.8, ObservedAt: now,
		IdentityKey: "cluster=25/filesystem=gpfs/fileset=home/object_type=user/object_name=alice",
	}}
	result, err := extensions.NewShadowEngine(NewProviderRegistry()).Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: StorageQuotaExtensionKey,
		Now:          now,
		Runtime:      extensions.Runtime{StorageQuota: source, State: newProviderTestStateStore()},
		Config: models.JSONB{
			"policy": models.JSONB{"enabled": true, "threshold_ratio": 0.8, "sample_max_age_seconds": 900, "cooldown_seconds": 604800},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if source.calls != 1 {
		t.Fatalf("source query calls = %d, want one shared legacy/rule snapshot", source.calls)
	}
	if len(result.Objects) != 1 || result.Stats["mismatches"] != 0 {
		t.Fatalf("unexpected GPFS shadow result: %#v", result)
	}
	if len(result.ClusterStats) != 1 || result.ClusterStats[0].ClusterID != 25 || result.ClusterStats[0].EvaluationCount != 1 {
		t.Fatalf("unexpected GPFS cluster shadow statistics: %#v", result.ClusterStats)
	}
	object := result.Objects[0]
	if !object.LegacyResult || !object.RuleResult || object.Mismatch {
		t.Fatalf("GPFS threshold result is not equivalent: %#v", object)
	}
	if object.ObjectIdentity.Fields["user"] != "alice" {
		t.Fatalf("unexpected canonical GPFS identity: %#v", object.ObjectIdentity)
	}

	source.record.Ratio = 0.79
	below, err := extensions.NewShadowEngine(NewProviderRegistry()).Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: StorageQuotaExtensionKey,
		Now:          now,
		Runtime:      extensions.Runtime{StorageQuota: source, State: newProviderTestStateStore()},
		Config: models.JSONB{
			"policy": models.JSONB{"enabled": true, "threshold_ratio": 0.8, "sample_max_age_seconds": 900, "cooldown_seconds": 604800},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if source.calls != 2 || len(below.Objects) != 1 || below.Stats["mismatches"] != 0 || below.Objects[0].LegacyResult || below.Objects[0].RuleResult {
		t.Fatalf("below-threshold GPFS result is not equivalent: %#v", below)
	}
}

func TestOOMShadowComparisonUsesDerivedRiskAsMigrationBaseline(t *testing.T) {
	now := time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	current := 700.0
	usage := 0.95
	available := 100.0
	source := &countingOOMSource{result: extensions.SlurmOOMRiskQueryResult{Records: []extensions.SlurmOOMRiskRecord{{
		ClusterID: 25, ClusterCode: "hanhai25", JobID: "123456", User: "alice", JobName: "train", Partition: "gpu", ObservedAt: now,
		RunningStateObservedAt: now.Add(-time.Second),
		Nodes:                  []extensions.SlurmOOMRiskNode{{Node: "cnode01", PredictedGrowthBytes: 200, CurrentMemoryBytes: &current, NodeMemoryUsageRatio: &usage, NodeMemoryAvailableBytes: &available, ObservedAt: now}},
	}}, NodeRisks: []extensions.SlurmOOMNodeRiskRecord{
		nodeRiskTestRecord(now, 0.95, 0.89, true, nodeRiskTestJob("123456", "alice", current)),
	}}}
	result, err := extensions.NewShadowEngine(NewProviderRegistry()).Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: SlurmOOMRiskExtensionKey,
		Now:          now,
		Runtime:      extensions.Runtime{SlurmOOMRisk: source, State: newProviderTestStateStore()},
		Config:       models.JSONB{"policy": models.JSONB{"enabled": true, "max_sample_age_seconds": 180, "cooldown_seconds": 43200}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if source.calls != 1 || len(result.Objects) != 1 || result.Stats["mismatches"] != 0 {
		t.Fatalf("unexpected OOM shadow result: calls=%d result=%#v", source.calls, result)
	}
	if len(result.Supplements) != 1 || result.Supplements[0].Key != slurmNodeRiskSupplementKey || result.Supplements[0].Stats["critical_hits"] != 1 {
		t.Fatalf("node-risk shadow supplement was not evaluated beside OOM rule shadow: %#v", result.Supplements)
	}
	if len(result.ClusterStats) != 1 || result.ClusterStats[0].ClusterID != 25 || result.ClusterStats[0].RuleMatchCount != 1 {
		t.Fatalf("unexpected OOM cluster shadow statistics: %#v", result.ClusterStats)
	}
	if result.Objects[0].ObjectIdentity.Fields["cluster_id"] != uint(25) || result.Objects[0].ObjectIdentity.Fields["job_id"] != "123456" {
		t.Fatalf("unexpected OOM canonical identity: %#v", result.Objects[0].ObjectIdentity)
	}
}

func TestOOMShadowPartialQueryDoesNotInventRiskOrRecovery(t *testing.T) {
	now := time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	source := &countingOOMSource{result: extensions.SlurmOOMRiskQueryResult{
		Stats: models.JSONB{"cluster_ids": []any{float64(25)}},
		Quality: []extensions.DataQuality{{
			Status: extensions.DataQualityPartial, Code: "prometheus_query_failed",
			Scope: models.JSONB{"cluster_id": uint(25)},
		}},
	}}
	result, err := extensions.NewShadowEngine(NewProviderRegistry()).Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: SlurmOOMRiskExtensionKey,
		Now:          now,
		Runtime:      extensions.Runtime{SlurmOOMRisk: source, State: newProviderTestStateStore()},
		Config:       models.JSONB{"policy": models.JSONB{"enabled": true, "max_sample_age_seconds": 180, "cooldown_seconds": 43200}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Objects) != 0 || result.Stats["rule_matches"] != 0 {
		t.Fatalf("partial query data must not invent a risk or recovery object: %#v", result)
	}
	if len(result.ClusterStats) != 1 || result.ClusterStats[0].ClusterID != 25 || result.ClusterStats[0].PartialDataCount != 1 || result.ClusterStats[0].QueryFailureCount != 1 {
		t.Fatalf("partial/query failure was not scoped to hanhai25: %#v", result.ClusterStats)
	}
}

func TestJobHealthShadowUsesIndependentPublicRulesAndCanonicalArrayIdentity(t *testing.T) {
	now := time.Date(2026, 9, 20, 12, 0, 0, 0, time.UTC)
	idleRatio := 0.75
	duration := 0.0
	legacy := &fakeJobHealthDataSource{result: extensions.JobHealthQueryResult{Records: []extensions.JobHealthAlertRecord{{
		Rule: models.AlertRule{Key: "job-health-idle-window-ratio", DefinitionKey: "job-health-idle-window-ratio", Severity: "warning", Description: "作业窗口期疑似闲置"},
		Event: models.AlertEvent{ID: 7, ClusterID: 25, Status: "firing", Severity: "warning", Labels: models.JSONB{
			"job_id": "1184462", "array_display_id": "1184371_4", "internal_job_id": "1184462",
		}, FirstFiredAt: now, LastFiredAt: now, UpdatedAt: now},
		Job:   models.JobCurrent{ClusterID: 25, JobID: "1184371_4", User: "alice", JobName: "train", Partition: "gpu", State: "RUNNING", Cluster: models.Cluster{ID: 25, Code: "hanhai22"}},
		JobID: "1184371_4", ObservedAt: now,
	}}}}
	observations := &fakeJobHealthObservationSource{result: extensions.JobHealthObservationResult{Records: []extensions.JobHealthObservationRecord{{
		Job:         models.JobCurrent{ClusterID: 25, JobID: "1184371_4", User: "alice", JobName: "train", Partition: "gpu", State: "RUNNING", ElapsedSeconds: floatPointer(21600)},
		ClusterCode: "hanhai22", DisplayJobID: "1184371_4", InternalJobID: "1184462", JobState: "RUNNING",
		CPUUsageCores: 12, MemoryBytes: 8 * 1024 * 1024 * 1024, ProcessCount: 14, IdleRatio: &idleRatio, IdleSampleCount: 60, IdleCoverageSeconds: 21600,
		HealthStatus: "normal", OverloadedDurationSec: &duration, SourceTimestamp: now,
		ResourceQuality: extensions.DataQuality{Status: extensions.DataQualityOK}, StateQuality: extensions.DataQuality{Status: extensions.DataQualityOK}, Quality: extensions.DataQuality{Status: extensions.DataQualityOK}, IdleQuality: extensions.DataQuality{Status: extensions.DataQualityOK}, HealthQuality: extensions.DataQuality{Status: extensions.DataQualityOK},
	}}}}
	result, err := extensions.NewShadowEngine(NewProviderRegistry()).Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: JobHealthExtensionKey, Now: now,
		Runtime: extensions.Runtime{JobHealth: legacy, JobHealthObservations: observations, State: newProviderTestStateStore()},
		Config: models.JSONB{
			"query":  models.JSONB{"rule_keys": []any{jobHealthIdleRuleKey, jobHealthOverloadedRuleKey}},
			"policy": models.JSONB{"cooldown_seconds": 604800, "max_data_age_seconds": 300},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Rules) != 2 || len(result.RuleResults) != 2 {
		t.Fatalf("job health public rule set = %#v / %#v, want two independent rules", result.Rules, result.RuleResults)
	}
	if len(result.Objects) != 1 || result.Objects[0].RuleKey != jobHealthIdleRuleKey || result.Objects[0].ObjectIdentity.Fields["job_id"] != "1184371_4" {
		t.Fatalf("unexpected job health shadow object: %#v", result.Objects)
	}
	if result.Stats["mismatches"] != 0 || !result.Objects[0].LegacyResult || !result.Objects[0].RuleResult {
		t.Fatalf("job health legacy/public shadow mismatch: %#v", result)
	}
	if observations.query.IdleWindow != 6*time.Hour || observations.query.IdleMinSamples != 60 || observations.query.IdleCoverageRatio != 0.8 {
		t.Fatalf("legacy-compatible window query was not passed to observation source: %#v", observations.query)
	}
	if legacy.query.EvaluationID == "" || legacy.query.EvaluationID != observations.query.EvaluationID || !legacy.query.SnapshotCutoff.Equal(observations.query.SnapshotCutoff) || !legacy.query.SnapshotCutoff.Equal(now) {
		t.Fatalf("legacy and observation queries did not share the evaluation snapshot: legacy=%#v observation=%#v", legacy.query, observations.query)
	}
}

func TestJobHealthShadowReevaluatesStaleLegacyFiringFromCurrentObservations(t *testing.T) {
	now := time.Date(2026, 9, 30, 12, 0, 0, 0, time.UTC)
	duration := 0.0
	legacy := &fakeJobHealthDataSource{result: extensions.JobHealthQueryResult{Records: []extensions.JobHealthAlertRecord{{
		Rule: models.AlertRule{Key: jobHealthOverloadedRuleKey, DefinitionKey: jobHealthOverloadedRuleKey, Severity: "warning"},
		Event: models.AlertEvent{ID: 2808, ClusterID: 3, Status: "firing", Severity: "warning", Labels: models.JSONB{
			"job_id": "261729", "internal_job_id": "261729",
		}, FirstFiredAt: now.Add(-time.Hour), LastFiredAt: now.Add(-time.Minute), UpdatedAt: now.Add(-time.Minute)},
		Job:   models.JobCurrent{ClusterID: 3, JobID: "261729", User: "alice", JobName: "video_compress", Partition: "compute", State: "RUNNING", Cluster: models.Cluster{ID: 3, Code: "hanhai25"}},
		JobID: "261729", ObservedAt: now.Add(-time.Minute),
	}}}}
	observations := &fakeJobHealthObservationSource{result: extensions.JobHealthObservationResult{Records: []extensions.JobHealthObservationRecord{{
		Job:         models.JobCurrent{ClusterID: 3, JobID: "261729", User: "alice", JobName: "video_compress", Partition: "compute", State: "RUNNING", ElapsedSeconds: floatPointer(3600)},
		ClusterCode: "hanhai25", DisplayJobID: "261729", InternalJobID: "261729", JobState: "RUNNING",
		CPUUsageCores: 4, MemoryBytes: 1024, ProcessCount: 2, HealthStatus: "normal", OverloadedDurationSec: &duration, SourceTimestamp: now,
		ResourceQuality: extensions.DataQuality{Status: extensions.DataQualityOK}, StateQuality: extensions.DataQuality{Status: extensions.DataQualityOK}, Quality: extensions.DataQuality{Status: extensions.DataQualityOK}, HealthQuality: extensions.DataQuality{Status: extensions.DataQualityOK},
	}}}}
	result, err := extensions.NewShadowEngine(NewProviderRegistry()).Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: JobHealthExtensionKey, Now: now,
		Runtime: extensions.Runtime{JobHealth: legacy, JobHealthObservations: observations, State: newProviderTestStateStore()},
		Config:  models.JSONB{"query": models.JSONB{"rule_keys": []any{jobHealthOverloadedRuleKey}}, "policy": models.JSONB{"max_data_age_seconds": 300}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Stats["mismatches"] != 0 || len(result.Objects) != 1 {
		t.Fatalf("stale legacy firing must be re-evaluated from current observations: %#v", result)
	}
	if result.Objects[0].LegacyResult || result.Objects[0].RuleResult || result.Objects[0].LegacyFinding == nil || result.Objects[0].LegacyFinding.State != "rearmed" {
		t.Fatalf("expected a read-only rearmed legacy result: %#v", result.Objects[0])
	}
	if result.Objects[0].LegacyFinding.Notify == nil || *result.Objects[0].LegacyFinding.Notify {
		t.Fatalf("pure legacy recovery must be non-notifying: %#v", result.Objects[0].LegacyFinding)
	}
}

func TestJobHealthShadowProjectsCurrentMatchesWhenLegacyEventIsMissing(t *testing.T) {
	now := time.Date(2026, 9, 30, 13, 0, 0, 0, time.UTC)
	duration := 3600.0
	legacy := &fakeJobHealthDataSource{result: extensions.JobHealthQueryResult{}}
	observations := &fakeJobHealthObservationSource{result: extensions.JobHealthObservationResult{Records: []extensions.JobHealthObservationRecord{{
		Job:                   models.JobCurrent{ClusterID: 2, JobID: "261725", User: "alice", JobName: "train", Partition: "compute", State: "RUNNING", ElapsedSeconds: floatPointer(7200)},
		ClusterCode:           "cluster-2", DisplayJobID: "261725", InternalJobID: "261725", JobState: "RUNNING",
		CPUUsageCores:         8, MemoryBytes: 1024, ProcessCount: 2, HealthStatus: "overloaded", OverloadedDurationSec: &duration, SourceTimestamp: now,
		ResourceQuality:       extensions.DataQuality{Status: extensions.DataQualityOK}, StateQuality: extensions.DataQuality{Status: extensions.DataQualityOK}, Quality: extensions.DataQuality{Status: extensions.DataQualityOK}, HealthQuality: extensions.DataQuality{Status: extensions.DataQualityOK},
	}}}}
	result, err := extensions.NewShadowEngine(NewProviderRegistry()).Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: JobHealthExtensionKey, Now: now,
		Runtime:      extensions.Runtime{JobHealth: legacy, JobHealthObservations: observations, State: newProviderTestStateStore()},
		Config:       models.JSONB{"query": models.JSONB{"rule_keys": []any{jobHealthOverloadedRuleKey}}, "policy": models.JSONB{"max_data_age_seconds": 300}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Stats["mismatches"] != 0 || len(result.Objects) != 1 {
		t.Fatalf("missing legacy event must not create an object-set mismatch: %#v", result)
	}
	object := result.Objects[0]
	if !object.LegacyResult || !object.RuleResult || object.LegacyFinding == nil {
		t.Fatalf("current observation match was not projected to the read-only legacy side: %#v", object)
	}
	if object.LegacyFinding.Notify != nil && !*object.LegacyFinding.Notify {
		t.Fatalf("synthetic legacy projection must retain the pre-send notification decision: %#v", object.LegacyFinding)
	}
}
