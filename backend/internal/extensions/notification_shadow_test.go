package extensions

import (
	"context"
	"sort"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

type notificationShadowTestProvider struct{}

func (notificationShadowTestProvider) Manifest() Manifest {
	return Manifest{ContractVersion: ContractVersion, Key: "notification-shadow-test", Version: "1.0.0", Name: "notification shadow test", Runtime: RuntimeBuiltin, Provider: "test"}
}

func (notificationShadowTestProvider) Evaluate(context.Context, EvaluationRequest) (EvaluationResult, error) {
	return EvaluationResult{}, nil
}

func (notificationShadowTestProvider) FormatNotifications(_ context.Context, request EvaluationRequest, findings []Finding) ([]NotificationRequest, error) {
	if len(findings) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(findings))
	for _, finding := range findings {
		keys = append(keys, finding.DedupKey)
	}
	sort.Strings(keys)
	return []NotificationRequest{{
		ExtensionKey: request.ExtensionKey,
		RuleKey:      "oom-risk",
		GroupKey:     "25:alice",
		FindingKeys:  keys,
		Recipients:   []RecipientRef{{Type: "user", Key: "alice"}},
		Subject:      "OOM risk",
		Content:      "test",
		Metadata:     models.JSONB{"cluster_id": uint(25), "template_key": "oom-risk-v1"},
	}}, nil
}

func TestNotificationShadowComparesExactOOMJobSetPerClusterUser(t *testing.T) {
	now := time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	registry := NewProviderRegistry()
	if err := registry.Register(notificationShadowTestProvider{}); err != nil {
		t.Fatal(err)
	}
	rule := RuleDefinition{
		ContractVersion: ContractVersion, Key: "oom-risk", Name: "OOM risk", ExtensionKey: "notification-shadow-test", ObjectType: "slurm_job", Enabled: true,
		Condition: RuleCondition{MetricKey: "risk", Operator: "==", Value: true},
	}
	objects := []ShadowObjectComparison{
		notificationShadowObject("123456", now, true, true),
		notificationShadowObject("123457", now, true, true),
	}
	condition := ShadowEvaluationResult{ExtensionKey: "notification-shadow-test", RuleKey: rule.Key, ComparedAt: now, Rule: rule, Objects: objects}
	state := notificationStateForObjects(objects, now, true, true)
	result, err := NewNotificationShadowEngine(registry).Evaluate(context.Background(), EvaluationRequest{ExtensionKey: "notification-shadow-test", Now: now}, condition, state)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Groups) != 1 {
		t.Fatalf("groups = %d, want one (cluster,user): %#v", len(result.Groups), result)
	}
	group := result.Groups[0]
	if group.Mismatch || result.Stats["mismatches"] != 0 {
		t.Fatalf("equivalent OOM notification plans mismatch: %#v", group)
	}
	if !sameStringSet(group.Legacy.IncludedObjects, []string{objects[0].ObjectIdentity.Key, objects[1].ObjectIdentity.Key}) || !sameStringSet(group.Shadow.IncludedObjects, group.Legacy.IncludedObjects) {
		t.Fatalf("notification plan did not preserve the exact Job object set: %#v", group)
	}
	if group.Legacy.GroupKey != "25:alice" || group.Legacy.TemplateKey != "oom-risk-v1" || len(group.Legacy.RecipientSet) != 1 {
		t.Fatalf("group metadata was not compared from the existing formatter: %#v", group)
	}
	store := newStateShadowTestStore()
	if err := PersistNotificationShadowResult(context.Background(), store, result); err != nil {
		t.Fatal(err)
	}
	persisted, ok, err := store.Get(context.Background(), StateKey{ExtensionKey: NotificationShadowExtensionKey("notification-shadow-test"), RuleKey: "oom-risk", ClusterID: 25, ObjectType: "notification_plan", ObjectKey: StableObjectKey("25:alice")})
	if err != nil || !ok {
		t.Fatalf("notification shadow plan was not persisted independently: ok=%t err=%v", ok, err)
	}
	if persisted.Data["notification_shadow"] != true {
		t.Fatalf("persisted notification shadow marker is missing: %#v", persisted.Data)
	}
}

func TestNotificationShadowClassifiesSuppressedJobObjectMismatch(t *testing.T) {
	now := time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	registry := NewProviderRegistry()
	if err := registry.Register(notificationShadowTestProvider{}); err != nil {
		t.Fatal(err)
	}
	first := notificationShadowObject("123456", now, true, true)
	second := notificationShadowObject("123457", now, true, true)
	condition := ShadowEvaluationResult{
		ExtensionKey: "notification-shadow-test", RuleKey: "oom-risk", ComparedAt: now,
		Rule:    RuleDefinition{ContractVersion: ContractVersion, Key: "oom-risk", Name: "OOM risk", ExtensionKey: "notification-shadow-test", ObjectType: "slurm_job", Enabled: true, Condition: RuleCondition{MetricKey: "risk", Operator: "==", Value: true}},
		Objects: []ShadowObjectComparison{first, second},
	}
	state := notificationStateForObjects([]ShadowObjectComparison{first, second}, now, true, true)
	state.Objects[1].ShadowShouldNotify = false
	state.Objects[1].TransitionReason = "legacy=condition_met;shadow=cooldown"
	result, err := NewNotificationShadowEngine(registry).Evaluate(context.Background(), EvaluationRequest{ExtensionKey: "notification-shadow-test", Now: now}, condition, state)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Groups) != 1 || !result.Groups[0].Mismatch {
		t.Fatalf("suppressed Job set should mismatch: %#v", result)
	}
	group := result.Groups[0]
	if !containsString(group.MismatchCategories, ShadowMismatchObjectSet) || !containsString(group.MismatchCategories, ShadowMismatchSuppression) {
		t.Fatalf("suppression mismatch categories are incomplete: %#v", group)
	}
	if len(group.Legacy.IncludedObjects) != 2 || len(group.Shadow.IncludedObjects) != 1 || len(group.Shadow.SuppressedObjects) != 1 {
		t.Fatalf("suppressed Job was not represented in the shadow plan: %#v", group)
	}
}

func TestNotificationShadowAggregatesThreeJobsAndExcludesCooldownJob(t *testing.T) {
	now := time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	registry := NewProviderRegistry()
	if err := registry.Register(notificationShadowTestProvider{}); err != nil {
		t.Fatal(err)
	}
	jobs := []ShadowObjectComparison{
		notificationShadowObject("123456", now, true, true),
		notificationShadowObject("123457", now, true, true),
		notificationShadowObject("123458", now, true, true),
	}
	rule := RuleDefinition{
		ContractVersion: ContractVersion, Key: "oom-risk", Name: "OOM risk", ExtensionKey: "notification-shadow-test", ObjectType: "slurm_job", Enabled: true,
		Condition: RuleCondition{MetricKey: "risk", Operator: "==", Value: true},
	}
	condition := ShadowEvaluationResult{ExtensionKey: "notification-shadow-test", RuleKey: rule.Key, ComparedAt: now, Rule: rule, Objects: jobs}
	state := notificationStateForObjects(jobs, now, true, true)
	state.Objects[2].LegacyShouldNotify = false
	state.Objects[2].ShadowShouldNotify = false
	state.Objects[2].LegacyNextState = "cooldown"
	state.Objects[2].ShadowNextState = "cooldown"
	state.Objects[2].TransitionReason = "legacy=cooldown;shadow=cooldown"
	result, err := NewNotificationShadowEngine(registry).Evaluate(context.Background(), EvaluationRequest{ExtensionKey: "notification-shadow-test", Now: now}, condition, state)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Groups) != 1 || result.Groups[0].Mismatch || result.Stats["mismatches"] != 0 {
		t.Fatalf("equivalent cooldown suppression should not mismatch: %#v", result)
	}
	group := result.Groups[0]
	if len(group.Legacy.IncludedObjects) != 2 || len(group.Shadow.IncludedObjects) != 2 || len(group.Legacy.SuppressedObjects) != 1 || len(group.Shadow.SuppressedObjects) != 1 {
		t.Fatalf("unexpected grouped object sets: %#v", group)
	}
	if !containsString(group.Legacy.SuppressedObjects, jobs[2].ObjectIdentity.Key) || !containsString(group.Shadow.SuppressedObjects, jobs[2].ObjectIdentity.Key) || containsString(group.Shadow.IncludedObjects, jobs[2].ObjectIdentity.Key) {
		t.Fatalf("cooldown Job was not excluded from the shadow notification: %#v", group)
	}
	if len(group.MismatchCategories) != 0 {
		t.Fatalf("equivalent cooldown plans should have no mismatch categories: %#v", group.MismatchCategories)
	}
}

func notificationShadowObject(jobID string, now time.Time, legacyResult, ruleResult bool) ShadowObjectComparison {
	identity := ObjectIdentity{Key: StableObjectKey("cluster=25/job=" + jobID), Fields: models.JSONB{"cluster_id": uint(25), "job_id": jobID, "user": "alice", "object_type": "slurm_job"}}
	finding := Finding{
		ExtensionKey: "notification-shadow-test", RuleKey: "oom-risk",
		Identity:  FindingIdentity{ClusterID: 25, ObjectType: "slurm_job", ObjectKey: identity.Key, SubjectType: "user", SubjectKey: "alice"},
		DisplayID: jobID, State: "firing", DedupKey: "legacy:" + jobID, ObservedAt: now,
		Evidence: models.JSONB{"cluster_code": "hanhai25", "job_id": jobID, "user": "alice", "job_name": "train", "partition": "gpu", "risk_nodes": []any{}},
	}
	return ShadowObjectComparison{
		ObjectType: "slurm_job", ObjectIdentity: identity, LegacyObjectIdentity: identity,
		LegacyResult: legacyResult, RuleResult: ruleResult, LegacyState: "firing", LegacyFinding: &finding,
		LegacyStateKey: StateKey{ExtensionKey: finding.ExtensionKey, RuleKey: finding.RuleKey, ClusterID: 25, ObjectType: "slurm_job", ObjectKey: identity.Key},
		LegacyEvidence: finding.Evidence, ComparedAt: now,
	}
}

func notificationStateForObjects(objects []ShadowObjectComparison, now time.Time, legacyNotify, shadowNotify bool) StateShadowEvaluationResult {
	result := StateShadowEvaluationResult{ExtensionKey: "notification-shadow-test", RuleKey: "oom-risk", ComparedAt: now}
	for _, object := range objects {
		result.Objects = append(result.Objects, StateShadowObjectComparison{
			ObjectType: object.ObjectType, ObjectIdentity: object.ObjectIdentity,
			PreviousState: "inactive", ShadowPreviousState: "inactive", LegacyNextState: "firing", ShadowNextState: "firing",
			LegacyShouldNotify: legacyNotify, ShadowShouldNotify: shadowNotify,
			TransitionReason: "legacy=condition_met;shadow=condition_met", ComparedAt: now,
		})
	}
	return result
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}
