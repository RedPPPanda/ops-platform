package extensions

import (
	"context"
	"fmt"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

type stateShadowTestStore struct {
	records map[string]StateRecord
}

func newStateShadowTestStore() *stateShadowTestStore {
	return &stateShadowTestStore{records: map[string]StateRecord{}}
}

func stateShadowTestKey(key StateKey) string {
	return fmt.Sprintf("%s:%s:%d:%s:%s", key.ExtensionKey, key.RuleKey, key.ClusterID, key.ObjectType, key.ObjectKey)
}

func (store *stateShadowTestStore) Get(_ context.Context, key StateKey) (StateRecord, bool, error) {
	record, ok := store.records[stateShadowTestKey(key)]
	return record, ok, nil
}

func (store *stateShadowTestStore) List(_ context.Context, query StateQuery) ([]StateRecord, error) {
	result := make([]StateRecord, 0)
	for _, record := range store.records {
		if record.Key.ExtensionKey == query.ExtensionKey && record.Key.RuleKey == query.RuleKey && record.Key.ObjectType == query.ObjectType {
			result = append(result, record)
		}
	}
	return result, nil
}

func (store *stateShadowTestStore) Observe(_ context.Context, key StateKey, observation StateObservation) error {
	record := store.records[stateShadowTestKey(key)]
	record.Key = key
	record.SchemaVersion = 1
	record.Data = observation.Data
	record.LastObservedAt = observation.ObservedAt
	store.records[stateShadowTestKey(key)] = record
	return nil
}

func (store *stateShadowTestStore) ClaimNotification(context.Context, StateKey, NotificationClaimRequest) (NotificationClaim, bool, error) {
	return NotificationClaim{}, false, nil
}

func (store *stateShadowTestStore) MarkNotificationSucceeded(context.Context, StateKey, string, uint, time.Time) error {
	return nil
}

func (store *stateShadowTestStore) MarkNotificationFailed(context.Context, StateKey, string, time.Time, string) error {
	return nil
}

func stateShadowIdentity(objectType string, fields models.JSONB) ObjectIdentity {
	return ObjectIdentity{Key: StableObjectKey(fmt.Sprintf("%s:%v:%v", objectType, fields["cluster_id"], fields["job_id"])), Fields: fields}
}

func stateShadowFinding(ruleKey string, identity ObjectIdentity, state string, notify *bool, observedAt time.Time) Finding {
	return Finding{
		ExtensionKey: "shadow-state-test",
		RuleKey:      ruleKey,
		Identity: FindingIdentity{
			ClusterID: identity.Fields["cluster_id"].(uint), ObjectType: identity.Fields["object_type"].(string),
			ObjectKey: identity.Key, SubjectType: "user", SubjectKey: "alice",
		},
		State: state, Notify: notify, DedupKey: "finding:" + identity.Key, ObservedAt: observedAt,
	}
}

func TestStateShadowMatchesGPFSRearmAndCooldownLifecycle(t *testing.T) {
	now := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
	identity := stateShadowIdentity("gpfs_user_quota", models.JSONB{
		"cluster_id": uint(25), "object_type": "gpfs_user_quota", "filesystem": "gpfs", "fileset": "home", "user": "alice",
	})
	rule := RuleDefinition{
		ContractVersion: ContractVersion, Key: "storage-quota-usage", Name: "GPFS", ExtensionKey: "shadow-state-test", ObjectType: "gpfs_user_quota", Enabled: true,
		Condition:       RuleCondition{MetricKey: "gpfs_usage_ratio", Operator: ">=", Value: 0.8},
		Recovery:        &RuleCondition{MetricKey: "gpfs_usage_ratio", Operator: "<", Value: 0.8},
		CooldownSeconds: int((7 * 24 * time.Hour) / time.Second), DedupBy: []string{"cluster_id", "filesystem", "fileset", "user"},
	}
	store := newStateShadowTestStore()
	engine := NewStateShadowEngine()

	legacyNotify := true
	first := stateShadowCondition(rule, identity, true, true, stateShadowFinding(rule.Key, identity, "firing", &legacyNotify, now), now)
	firstResult := evaluateStateShadowTest(t, engine, store, now, first)
	assertStateShadowObject(t, firstResult, "firing", "firing", true, true)
	persistStateShadowTest(t, store, firstResult)

	activeKey := StateKey{ExtensionKey: firstResult.ExtensionKey, RuleKey: rule.Key, ClusterID: 25, ObjectType: identity.Fields["object_type"].(string), ObjectKey: identity.Key}
	store.records[stateShadowTestKey(activeKey)] = StateRecord{Key: activeKey, Data: models.JSONB{"state": "firing"}, LastNotificationAt: timePointer(now)}
	legacyNotify = false
	continuous := stateShadowCondition(rule, identity, true, true, stateShadowFinding(rule.Key, identity, "active", &legacyNotify, now.Add(24*time.Hour)), now.Add(24*time.Hour))
	continuousResult := evaluateStateShadowTest(t, engine, store, now.Add(24*time.Hour), continuous)
	assertStateShadowObject(t, continuousResult, "active", "active", false, false)
	persistStateShadowTest(t, store, continuousResult)

	rearmed := stateShadowCondition(rule, identity, false, false, stateShadowFinding(rule.Key, identity, "rearmed", &legacyNotify, now.Add(48*time.Hour)), now.Add(48*time.Hour))
	rearmedResult := evaluateStateShadowTest(t, engine, store, now.Add(48*time.Hour), rearmed)
	assertStateShadowObject(t, rearmedResult, "rearmed", "rearmed", false, false)
	persistStateShadowTest(t, store, rearmedResult)
	// The legacy engine observes the below-threshold finding before it skips
	// notification. Mirror that active-state transition so the next comparison
	// starts from the same pre-send boundary.
	store.records[stateShadowTestKey(activeKey)] = StateRecord{Key: activeKey, Data: models.JSONB{"state": "rearmed"}, LastNotificationAt: timePointer(now)}

	legacyNotify = false
	withinCooldown := stateShadowCondition(rule, identity, true, true, stateShadowFinding(rule.Key, identity, "cooldown", &legacyNotify, now.Add(3*24*time.Hour)), now.Add(3*24*time.Hour))
	withinCooldownResult := evaluateStateShadowTest(t, engine, store, now.Add(3*24*time.Hour), withinCooldown)
	assertStateShadowObject(t, withinCooldownResult, "cooldown", "cooldown", false, false)
	if withinCooldownResult.Objects[0].Mismatch {
		t.Fatalf("GPFS rearmed-but-cooling lifecycle should be equivalent: %#v", withinCooldownResult.Objects[0])
	}
	persistStateShadowTest(t, store, withinCooldownResult)

	legacyNotify = true
	retrigger := stateShadowCondition(rule, identity, true, true, stateShadowFinding(rule.Key, identity, "firing", &legacyNotify, now.Add(8*24*time.Hour)), now.Add(8*24*time.Hour))
	retriggerResult := evaluateStateShadowTest(t, engine, store, now.Add(8*24*time.Hour), retrigger)
	assertStateShadowObject(t, retriggerResult, "firing", "firing", true, true)
	if retriggerResult.Objects[0].Mismatch {
		t.Fatalf("GPFS lifecycle should be equivalent: %#v", retriggerResult.Objects[0])
	}
}

func TestStateShadowKeepsActiveUnnotifiedObjectEligible(t *testing.T) {
	now := time.Date(2026, 9, 21, 1, 0, 0, 0, time.UTC)
	identity := stateShadowIdentity("slurm_job", models.JSONB{
		"cluster_id": uint(1), "object_type": "slurm_job", "job_id": "unnotified-1", "user": "alice",
	})
	rule := RuleDefinition{
		ContractVersion: ContractVersion, Key: "job-health-idle-window-ratio", Name: "Job Health", ExtensionKey: "shadow-state-test", ObjectType: "slurm_job", Enabled: true,
		Condition: RuleCondition{MetricKey: "job_idle_ratio", Operator: ">=", Value: 0.6},
		Recovery:  &RuleCondition{MetricKey: "job_idle_ratio", Operator: "<", Value: 0.6}, CooldownSeconds: 7 * 24 * 60 * 60,
	}
	store := newStateShadowTestStore()
	activeKey := StateKey{ExtensionKey: "shadow-state-test", RuleKey: rule.Key, ClusterID: 1, ObjectType: "slurm_job", ObjectKey: identity.Key}
	// This is the shape of the historical bootstrap bug: active/firing with
	// armed=false, but no successful notification timestamp.
	store.records[stateShadowTestKey(activeKey)] = StateRecord{Key: activeKey, Data: models.JSONB{"state": "firing", "armed": false}}
	finding := stateShadowFinding(rule.Key, identity, "firing", nil, now)
	condition := stateShadowCondition(rule, identity, true, true, finding, now)
	result, err := NewStateShadowEngine().Evaluate(context.Background(), EvaluationRequest{ExtensionKey: "shadow-state-test", Now: now, Runtime: Runtime{State: store}}, condition)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Objects) != 1 {
		t.Fatalf("object count=%d, want one", len(result.Objects))
	}
	object := result.Objects[0]
	if !object.LegacyShouldNotify || !object.ShadowShouldNotify || object.Mismatch || object.NotificationEligibilityMismatch {
		t.Fatalf("active unnotified object was incorrectly suppressed/mismatched: %#v", object)
	}
}

func TestStateShadowMatchesOOMCooldownAndDisappearance(t *testing.T) {
	now := time.Date(2026, 9, 14, 8, 0, 0, 0, time.UTC)
	identity := stateShadowIdentity("slurm_job", models.JSONB{
		"cluster_id": uint(25), "object_type": "slurm_job", "job_id": "123456", "user": "alice",
	})
	rule := RuleDefinition{
		ContractVersion: ContractVersion, Key: "slurm-oom-risk", Name: "OOM risk", ExtensionKey: "shadow-state-test", ObjectType: "slurm_job", Enabled: true,
		Conditions: []RuleCondition{
			{MetricKey: "job_state", Operator: "==", Value: "RUNNING"},
			{MetricKey: "oom_node_forecast_exceeds_available", Operator: "==", Value: true},
		},
		CooldownSeconds: int((12 * time.Hour) / time.Second), DedupBy: []string{"cluster_id", "job_id"},
	}
	store := newStateShadowTestStore()
	engine := NewStateShadowEngine()

	first := stateShadowCondition(rule, identity, true, true, stateShadowFinding(rule.Key, identity, "firing", nil, now), now)
	firstResult := evaluateStateShadowTest(t, engine, store, now, first)
	assertStateShadowObject(t, firstResult, "firing", "firing", true, true)
	persistStateShadowTest(t, store, firstResult)

	activeKey := StateKey{ExtensionKey: firstResult.ExtensionKey, RuleKey: rule.Key, ClusterID: 25, ObjectType: "slurm_job", ObjectKey: identity.Key}
	store.records[stateShadowTestKey(activeKey)] = StateRecord{Key: activeKey, Data: models.JSONB{"state": "firing"}, LastNotificationAt: timePointer(now)}
	fiveHours := stateShadowCondition(rule, identity, true, true, stateShadowFinding(rule.Key, identity, "firing", nil, now.Add(5*time.Hour)), now.Add(5*time.Hour))
	fiveHourResult := evaluateStateShadowTest(t, engine, store, now.Add(5*time.Hour), fiveHours)
	assertStateShadowObject(t, fiveHourResult, "firing", "cooldown", false, false)
	if fiveHourResult.Objects[0].Mismatch {
		t.Fatalf("OOM cooldown representation should be equivalent: %#v", fiveHourResult.Objects[0])
	}
	persistStateShadowTest(t, store, fiveHourResult)

	thirteenHours := stateShadowCondition(rule, identity, true, true, stateShadowFinding(rule.Key, identity, "firing", nil, now.Add(13*time.Hour)), now.Add(13*time.Hour))
	thirteenHourResult := evaluateStateShadowTest(t, engine, store, now.Add(13*time.Hour), thirteenHours)
	assertStateShadowObject(t, thirteenHourResult, "firing", "firing", true, true)
	persistStateShadowTest(t, store, thirteenHourResult)

	store.records[stateShadowTestKey(activeKey)] = StateRecord{Key: activeKey, Data: models.JSONB{"state": "firing"}, LastNotificationAt: timePointer(now.Add(13 * time.Hour))}
	endedFinding := stateShadowFinding(rule.Key, identity, "resolved", nil, now.Add(13*time.Hour+time.Minute))
	endedFinding.Evidence = models.JSONB{"job_state": "COMPLETED", "job_id": "123456", "user": "alice"}
	ended := stateShadowCondition(rule, identity, false, false, endedFinding, now.Add(13*time.Hour+time.Minute))
	endedResult := evaluateStateShadowTest(t, engine, store, now.Add(13*time.Hour+time.Minute), ended)
	assertStateShadowObject(t, endedResult, "resolved", "resolved", false, false)
	if endedResult.Objects[0].Mismatch {
		t.Fatalf("RUNNING to completed-job recovery should be equivalent: %#v", endedResult.Objects[0])
	}

	partial := ShadowEvaluationResult{
		ExtensionKey: "shadow-state-test", RuleKey: rule.Key, ComparedAt: now.Add(14 * time.Hour), Rule: rule,
		LegacyQuality:      []DataQuality{{Status: DataQualityPartial, Code: "prometheus_query_failed"}},
		ObservationQuality: []DataQuality{{Status: DataQualityPartial, Code: "prometheus_query_failed"}},
	}
	partialResult := evaluateStateShadowTest(t, engine, store, now.Add(14*time.Hour), partial)
	if len(partialResult.Objects) != 0 || partialResult.Stats["missing_object_scan"] != "skipped_non_authoritative_data" {
		t.Fatalf("partial OOM data must not infer disappearance recovery: %#v", partialResult)
	}
	empty := ShadowEvaluationResult{
		ExtensionKey: "shadow-state-test", RuleKey: rule.Key, ComparedAt: now.Add(14 * time.Hour), Rule: rule,
		LegacyQuality: []DataQuality{{Status: DataQualityOK}}, ObservationQuality: []DataQuality{{Status: DataQualityOK}},
	}
	disappeared := evaluateStateShadowTest(t, engine, store, now.Add(14*time.Hour), empty)
	if len(disappeared.Objects) != 1 {
		t.Fatalf("complete OOM result should resolve the disappeared job: %#v", disappeared)
	}
	assertStateShadowObject(t, disappeared, "resolved", "resolved", false, false)
	if disappeared.Stats["missing_objects_added"] != 1 || disappeared.Objects[0].ObjectIdentity.Fields["job_id"] != "123456" {
		t.Fatalf("disappeared OOM object identity was not retained: %#v", disappeared)
	}
}

func TestStateShadowMatchesRecoveryRuleFiringAndCooldownRepresentation(t *testing.T) {
	now := time.Date(2026, 9, 21, 8, 0, 0, 0, time.UTC)
	identity := stateShadowIdentity("slurm_job", models.JSONB{
		"cluster_id": uint(1), "object_type": "slurm_job", "job_id": "job-health-cooldown", "user": "alice",
	})
	rule := RuleDefinition{
		ContractVersion: ContractVersion, Key: "job-health-idle-window-ratio", Name: "Job Health", ExtensionKey: "shadow-state-test", ObjectType: "slurm_job",
		Condition:       RuleCondition{MetricKey: "job_idle_ratio", Operator: ">=", Value: 0.6},
		Recovery:        &RuleCondition{MetricKey: "job_idle_ratio", Operator: "<", Value: 0.6},
		CooldownSeconds: int((7 * 24 * time.Hour) / time.Second), DedupBy: []string{"cluster_id", "job_id"},
	}
	store := newStateShadowTestStore()
	activeKey := StateKey{ExtensionKey: "shadow-state-test", RuleKey: rule.Key, ClusterID: 1, ObjectType: "slurm_job", ObjectKey: identity.Key}
	store.records[stateShadowTestKey(activeKey)] = StateRecord{
		Key: activeKey, Data: models.JSONB{"state": "rearmed", "armed": true}, LastNotificationAt: timePointer(now),
	}
	legacyNotify := false
	condition := stateShadowCondition(rule, identity, true, true, stateShadowFinding(rule.Key, identity, "firing", &legacyNotify, now.Add(time.Hour)), now.Add(time.Hour))
	result := evaluateStateShadowTest(t, NewStateShadowEngine(), store, now.Add(time.Hour), condition)
	object := result.Objects[0]
	if object.LegacyNextState != "firing" || object.ShadowNextState != "cooldown" || object.Mismatch {
		t.Fatalf("recovery-aware firing/cooldown representation should be equivalent: %#v", object)
	}
}

func stateShadowCondition(rule RuleDefinition, identity ObjectIdentity, legacyResult, ruleResult bool, finding Finding, comparedAt time.Time) ShadowEvaluationResult {
	return ShadowEvaluationResult{
		ExtensionKey: "shadow-state-test", RuleKey: rule.Key, ComparedAt: comparedAt, Rule: rule,
		Objects: []ShadowObjectComparison{{
			ObjectType: identity.Fields["object_type"].(string), ObjectIdentity: identity, LegacyObjectIdentity: identity,
			LegacyResult: legacyResult, RuleResult: ruleResult, LegacyState: finding.State, LegacyFinding: &finding,
			LegacyStateKey: StateKey{ExtensionKey: finding.ExtensionKey, RuleKey: finding.RuleKey, ClusterID: finding.Identity.ClusterID, ObjectType: finding.Identity.ObjectType, ObjectKey: finding.Identity.ObjectKey},
			ComparedAt:     comparedAt,
		}},
	}
}

func evaluateStateShadowTest(t *testing.T, engine *StateShadowEngine, store *stateShadowTestStore, now time.Time, condition ShadowEvaluationResult) StateShadowEvaluationResult {
	t.Helper()
	result, err := engine.Evaluate(context.Background(), EvaluationRequest{ExtensionKey: condition.ExtensionKey, Config: models.JSONB{}, Now: now, Runtime: Runtime{State: store}}, condition)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func persistStateShadowTest(t *testing.T, store *stateShadowTestStore, result StateShadowEvaluationResult) {
	t.Helper()
	if err := PersistStateShadowResult(context.Background(), store, result); err != nil {
		t.Fatal(err)
	}
}

func assertStateShadowObject(t *testing.T, result StateShadowEvaluationResult, legacyState, shadowState string, legacyNotify, shadowNotify bool) {
	t.Helper()
	if len(result.Objects) != 1 {
		t.Fatalf("state shadow object count = %d, want one: %#v", len(result.Objects), result)
	}
	object := result.Objects[0]
	if object.LegacyNextState != legacyState || object.ShadowNextState != shadowState || object.LegacyShouldNotify != legacyNotify || object.ShadowShouldNotify != shadowNotify {
		t.Fatalf("unexpected state shadow object: %#v", object)
	}
}
