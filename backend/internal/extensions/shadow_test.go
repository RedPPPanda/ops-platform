package extensions

import (
	"context"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

type shadowComparisonProvider struct{}

type shadowStateRecorder struct {
	keys []StateKey
	data []models.JSONB
}

func (store *shadowStateRecorder) Get(context.Context, StateKey) (StateRecord, bool, error) {
	return StateRecord{}, false, nil
}

func (store *shadowStateRecorder) Observe(_ context.Context, key StateKey, observation StateObservation) error {
	store.keys = append(store.keys, key)
	store.data = append(store.data, observation.Data)
	return nil
}

func (store *shadowStateRecorder) ClaimNotification(context.Context, StateKey, NotificationClaimRequest) (NotificationClaim, bool, error) {
	return NotificationClaim{}, false, nil
}

func (store *shadowStateRecorder) MarkNotificationSucceeded(context.Context, StateKey, string, uint, time.Time) error {
	return nil
}

func (store *shadowStateRecorder) MarkNotificationFailed(context.Context, StateKey, string, time.Time, string) error {
	return nil
}

func (shadowComparisonProvider) Manifest() Manifest {
	return Manifest{ContractVersion: ContractVersion, Key: "shadow-test", Version: "1.0.0", Name: "Shadow test", Runtime: RuntimeBuiltin, Provider: "test"}
}

func (shadowComparisonProvider) Evaluate(context.Context, EvaluationRequest) (EvaluationResult, error) {
	return EvaluationResult{
		// This is evaluation-level quality for an unrelated object. It must be
		// retained as diagnostic context without turning the compared object into
		// a DATA_QUALITY_MISMATCH.
		Quality: []DataQuality{{Status: DataQualityPartial, Code: "unrelated_object_partial", Scope: models.JSONB{"object_key": "other-key"}}},
		Findings: []Finding{{
			ExtensionKey: "shadow-test", RuleKey: "shadow-rule",
			Identity: FindingIdentity{ClusterID: 25, ObjectType: "test_object", ObjectKey: "legacy-key"},
			State:    "firing", DedupKey: "shadow:1", ObservedAt: time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC),
			Evidence: models.JSONB{"actual": 1},
		}},
	}, nil
}

func (shadowComparisonProvider) Observe(context.Context, ObservationRequest) (ObservationResult, error) {
	now := time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	return ObservationResult{Observations: []Observation{{
		ObjectType: "test_object", ObjectIdentity: ObjectIdentity{Key: "canonical-key"}, MetricKey: "actual", Value: false,
		SourceTimestamp: now, ObservedAt: now, DataQuality: DataQuality{Status: DataQualityOK},
	}}}, nil
}

func (shadowComparisonProvider) BuildRuleDefinition(models.JSONB) (RuleDefinition, error) {
	return RuleDefinition{
		ContractVersion: ContractVersion, Key: "shadow-rule", Name: "Shadow test", ExtensionKey: "shadow-test", ObjectType: "test_object", Enabled: true,
		Condition: RuleCondition{MetricKey: "actual", Operator: "==", Value: true},
	}, nil
}

func (shadowComparisonProvider) ShadowObjectIdentity(Finding) (ObjectIdentity, error) {
	return ObjectIdentity{Key: "canonical-key", Fields: models.JSONB{"cluster_id": uint(25)}}, nil
}

func (shadowComparisonProvider) ShadowLegacyResult(Finding, RuleDefinition) (bool, models.JSONB, error) {
	return true, models.JSONB{"actual": 1}, nil
}

func TestShadowEnginePersistsConcreteMismatchDetailsInResult(t *testing.T) {
	registry := NewProviderRegistry()
	if err := registry.Register(shadowComparisonProvider{}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	result, err := NewShadowEngine(registry).Evaluate(context.Background(), EvaluationRequest{
		ExtensionKey: "shadow-test", Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Objects) != 1 || result.Stats["mismatches"] != 1 {
		t.Fatalf("unexpected mismatch result: %#v", result)
	}
	if len(result.ClusterStats) != 1 || result.ClusterStats[0].ClusterID != 25 || result.ClusterStats[0].EvaluationCount != 1 || result.ClusterStats[0].ObjectCount != 1 || result.ClusterStats[0].RuleMatchCount != 0 {
		t.Fatalf("cluster shadow statistics are incomplete: %#v", result.ClusterStats)
	}
	if result.Stats["candidate_object_count"] != 1 || result.Stats["evaluated_object_count"] != 1 || result.Stats["matched_object_count"] != 0 || result.Stats["firing_object_count"] != 1 {
		t.Fatalf("object statistics are incomplete: %#v", result.Stats)
	}
	comparison := result.Objects[0]
	if !comparison.Mismatch || !comparison.LegacyResult || comparison.RuleResult {
		t.Fatalf("mismatch flags are wrong: %#v", comparison)
	}
	if len(comparison.MismatchReasons) == 0 || comparison.LegacyEvidence["actual"] != 1 {
		t.Fatalf("mismatch detail is incomplete: %#v", comparison)
	}
	qualityMismatch := false
	for _, category := range comparison.MismatchCategories {
		qualityMismatch = qualityMismatch || category == ShadowMismatchDataQuality
	}
	if len(comparison.EvaluationQuality) != 0 || qualityMismatch || len(result.LegacyQuality) != 1 {
		t.Fatalf("evaluation-level quality leaked into object comparison: %#v", comparison)
	}
	if len(comparison.RuleObservations) != 1 || comparison.RuleObservations[0].Value != false || len(comparison.DataQuality) != 1 || len(comparison.LegacyQuality) != 0 || comparison.RuleSourceTimestamp == nil || comparison.RuleObservedAt == nil {
		t.Fatalf("mismatch observation detail is incomplete: %#v", comparison)
	}
	store := &shadowStateRecorder{}
	if err := PersistShadowResult(context.Background(), store, result); err != nil {
		t.Fatal(err)
	}
	if len(store.keys) != 1 || store.keys[0].ExtensionKey != "shadow-test.shadow" || store.keys[0].RuleKey != "shadow-rule" {
		t.Fatalf("shadow state was not isolated from active state: %#v", store.keys)
	}
	if store.data[0]["legacy_result"] != true || store.data[0]["rule_result"] != false || store.data[0]["mismatch"] != true {
		t.Fatalf("persisted mismatch detail is incomplete: %#v", store.data[0])
	}
}

func TestBuildShadowValidationSummaryMergesConditionStateAndNotificationCategories(t *testing.T) {
	now := time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	identity := ObjectIdentity{Key: "job-1", Fields: models.JSONB{"cluster_id": uint(25)}}
	rule := RuleDefinition{
		ContractVersion: ContractVersion, Key: "oom-risk", Name: "OOM risk", ExtensionKey: "shadow-test", ObjectType: "slurm_job", Enabled: true,
		Condition: RuleCondition{MetricKey: "risk", Operator: "==", Value: true},
	}
	condition := ShadowEvaluationResult{
		ExtensionKey: "shadow-test", RuleKey: rule.Key, ComparedAt: now, Rule: rule,
		ClusterStats: []ShadowClusterStats{{ClusterID: 25, EvaluationCount: 1, ObjectCount: 1, RuleMatchCount: 1, MismatchCounts: map[string]int64{ShadowMismatchRuleResult: 1}}},
		Objects:      []ShadowObjectComparison{{ObjectType: "slurm_job", ObjectIdentity: identity, ComparedAt: now}},
	}
	state := StateShadowEvaluationResult{
		ExtensionKey: "shadow-test", RuleKey: rule.Key, ComparedAt: now,
		Objects: []StateShadowObjectComparison{{ObjectType: "slurm_job", ObjectIdentity: identity, PreviousState: "inactive", ShadowPreviousState: "inactive", LegacyNextState: "firing", ShadowNextState: "cooldown", ComparedAt: now, MismatchCategories: []string{ShadowMismatchStateTransition, ShadowMismatchCooldown}}},
	}
	notification := NotificationShadowResult{
		ExtensionKey: "shadow-test", RuleKey: rule.Key, ComparedAt: now,
		Groups: []NotificationPlanComparison{{GroupKey: "25:alice", Legacy: NotificationPlanItem{ClusterID: 25, GroupKey: "25:alice"}, Shadow: NotificationPlanItem{ClusterID: 25, GroupKey: "25:alice"}, Mismatch: true, MismatchCategories: []string{ShadowMismatchGrouping, ShadowMismatchRecipient}}},
	}
	summary, err := BuildShadowValidationSummary(condition, &state, &notification)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Clusters) != 1 {
		t.Fatalf("summary cluster count = %d, want one: %#v", len(summary.Clusters), summary)
	}
	cluster := summary.Clusters[0]
	for category, want := range map[string]int64{
		ShadowMismatchRuleResult: 1, ShadowMismatchStateTransition: 1, ShadowMismatchCooldown: 1,
		ShadowMismatchGrouping: 1, ShadowMismatchRecipient: 1,
	} {
		if cluster.MismatchCounts[category] != want {
			t.Fatalf("summary mismatch %s = %d, want %d: %#v", category, cluster.MismatchCounts[category], want, cluster.MismatchCounts)
		}
	}
	if cluster.HardMismatchCounts[ShadowMismatchRuleResult] != 1 ||
		cluster.HardMismatchCounts[ShadowMismatchStateTransition] != 1 ||
		cluster.HardMismatchCounts[ShadowMismatchCooldown] != 1 ||
		cluster.HardMismatchCounts[ShadowMismatchGrouping] != 1 ||
		cluster.HardMismatchCounts[ShadowMismatchRecipient] != 1 {
		t.Fatalf("hard mismatch classification is incomplete: %#v", cluster.HardMismatchCounts)
	}
	summary.AddError(25, ShadowErrorShadow)
	if summary.Clusters[0].ShadowErrorCount != 1 {
		t.Fatalf("shadow error count = %d, want one", summary.Clusters[0].ShadowErrorCount)
	}
}

func TestShadowClusterStatsKeepScopedQueryFailuresOnTheirCluster(t *testing.T) {
	result := ShadowEvaluationResult{
		Objects: []ShadowObjectComparison{{
			ObjectType: "slurm_job", ObjectIdentity: ObjectIdentity{Key: "job-1", Fields: models.JSONB{"cluster_id": uint(25)}}, ComparedAt: time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC),
		}},
		LegacyQuality:      []DataQuality{{Status: DataQualityPartial, Code: "prometheus_query_failed", Scope: models.JSONB{"cluster_id": uint(25)}}},
		ObservationQuality: []DataQuality{{Status: DataQualityPartial, Code: "prometheus_query_failed", Scope: models.JSONB{"cluster_id": uint(25)}}},
	}
	clusters := buildShadowClusterStats(result, models.JSONB{"cluster_ids": []uint{25, 26}}, models.JSONB{"cluster_ids": []uint{25, 26}}, nil)
	byID := map[uint]ShadowClusterStats{}
	for _, cluster := range clusters {
		byID[cluster.ClusterID] = cluster
	}
	if byID[25].PartialDataCount != 1 || byID[25].QueryFailureCount != 1 {
		t.Fatalf("failed cluster quality was not counted once: %#v", byID[25])
	}
	if byID[26].PartialDataCount != 0 || byID[26].QueryFailureCount != 0 {
		t.Fatalf("scoped failure leaked to another cluster: %#v", byID[26])
	}
}

func TestShadowClusterStatsKeepObjectQualityLocal(t *testing.T) {
	result := ShadowEvaluationResult{
		Objects: []ShadowObjectComparison{{
			ObjectType: "slurm_job", ObjectIdentity: ObjectIdentity{Key: "job-1", Fields: models.JSONB{"cluster_id": uint(25)}}, ComparedAt: time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC),
		}},
		ObservationQuality: []DataQuality{{
			Status: DataQualityPartial,
			Code:   "job_health_observation_partial",
			Scope:  models.JSONB{"cluster_id": uint(25), "job_id": "job-1"},
		}},
	}
	clusters := buildShadowClusterStats(result, models.JSONB{"cluster_ids": []uint{25, 26}}, nil, nil)
	byID := map[uint]ShadowClusterStats{}
	for _, cluster := range clusters {
		byID[cluster.ClusterID] = cluster
	}
	if byID[25].PartialDataCount != 1 || byID[25].ObjectPartialDataCount != 1 || byID[25].ClusterDegradedCount != 1 || byID[25].ClusterFatalDataCount != 0 {
		t.Fatalf("object quality was not classified as local degraded data: %#v", byID[25])
	}
	if byID[25].HasFatalQuality() {
		t.Fatalf("object-scoped quality must not be fatal for its cluster: %#v", byID[25])
	}
	if byID[26].PartialDataCount != 0 || byID[26].ClusterFatalDataCount != 0 {
		t.Fatalf("object quality leaked to another cluster: %#v", byID[26])
	}
}

func TestShadowClusterStatsKeepUnscopedQualityFatal(t *testing.T) {
	result := ShadowEvaluationResult{
		ObservationQuality: []DataQuality{{Status: DataQualityPartial, Code: "prometheus_query_failed", Scope: models.JSONB{"cluster_id": uint(25)}}},
	}
	clusters := buildShadowClusterStats(result, models.JSONB{"cluster_ids": []uint{25, 26}}, nil, nil)
	byID := map[uint]ShadowClusterStats{}
	for _, cluster := range clusters {
		byID[cluster.ClusterID] = cluster
	}
	if !byID[25].HasFatalQuality() || byID[25].ClusterFatalDataCount != 1 {
		t.Fatalf("unscoped quality must remain fatal: %#v", byID[25])
	}
	if byID[26].PartialDataCount != 0 {
		t.Fatalf("scoped cluster quality leaked to another cluster: %#v", byID[26])
	}
}
