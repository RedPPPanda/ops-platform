package jobs

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

func TestExtensionEvaluationConfigDefaultsAndPersistsMode(t *testing.T) {
	legacy, err := normalizeTaskConfig(TaskExtensionEvaluation, models.JSONB{"extension_key": "test.extension"})
	if err != nil {
		t.Fatal(err)
	}
	if legacy["execution_mode"] != string(extensions.ExecutionModeLegacy) {
		t.Fatalf("default execution mode = %#v, want legacy", legacy["execution_mode"])
	}

	active, err := normalizeTaskConfig(TaskExtensionEvaluation, models.JSONB{"extension_key": "test.extension", "execution_mode": "active"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(active)
	if err != nil {
		t.Fatal(err)
	}
	var reloaded models.JSONB
	if err := json.Unmarshal(data, &reloaded); err != nil {
		t.Fatal(err)
	}
	normalized, err := normalizeTaskConfig(TaskExtensionEvaluation, reloaded)
	if err != nil {
		t.Fatal(err)
	}
	if normalized["execution_mode"] != string(extensions.ExecutionModeActive) {
		t.Fatalf("reloaded mode = %#v, want active", normalized["execution_mode"])
	}
}

func TestExtensionModeChangeBlocksRuntimeClaimsAndRetries(t *testing.T) {
	task := ScheduledTaskView{Key: "extension-task", Status: "idle"}
	if reason := extensionModeRuntimeBlockReason(task, true, 0, 0); !strings.Contains(reason, "scheduler claim") {
		t.Fatalf("active scheduler claim reason = %q", reason)
	}
	if reason := extensionModeRuntimeBlockReason(task, false, 1, 0); !strings.Contains(reason, "notification claim") {
		t.Fatalf("active notification claim reason = %q", reason)
	}
	if reason := extensionModeRuntimeBlockReason(task, false, 0, 1); !strings.Contains(reason, "retry") {
		t.Fatalf("pending retry reason = %q", reason)
	}
	if reason := extensionModeRuntimeBlockReason(task, false, 0, 0); reason != "" {
		t.Fatalf("quiescent task was blocked: %q", reason)
	}
}

func TestBuildActiveEvaluationResultKeepsProductionFingerprintAndUsesShadowDecision(t *testing.T) {
	now := time.Date(2026, 9, 16, 10, 0, 0, 0, time.UTC)
	identity := extensions.ObjectIdentity{Key: "descriptor-job-cluster-22-123", Fields: models.JSONB{"cluster_id": 22}}
	legacyFinding := extensions.Finding{
		ExtensionKey: "test.extension", RuleKey: "test.rule",
		Identity: extensions.FindingIdentity{ClusterID: 22, ObjectType: "job", ObjectKey: "123"},
		State:    "firing", Severity: "warning", DedupKey: "production:fingerprint:123",
		ObservedAt: now, Message: "compatibility evidence",
	}
	condition := extensions.ShadowEvaluationResult{
		ExtensionKey: "test.extension", RuleKey: "test.rule", ComparisonPhase: extensions.ShadowComparisonPhasePreSend,
		ComparedAt: now,
		Objects: []extensions.ShadowObjectComparison{{
			ObjectType: "job", ObjectIdentity: identity, LegacyObjectIdentity: identity,
			LegacyResult: true, RuleResult: true, LegacyFinding: &legacyFinding,
			LegacyStateKey: extensions.StateKey{ExtensionKey: "test.extension", RuleKey: "test.rule", ClusterID: 22, ObjectType: "job", ObjectKey: "123"},
		}},
		RuleResult: extensions.RuleEvaluationResult{Matches: []extensions.RuleMatch{{
			RuleKey: "test.rule", ObjectType: "job", ObjectIdentity: identity,
			ObservedAt: now, SourceTimestamp: now,
		}}},
		ObservationQuality: []extensions.DataQuality{{Status: extensions.DataQualityOK}},
	}
	state := &extensions.StateShadowEvaluationResult{
		ExtensionKey: "test.extension", RuleKey: "test.rule", ComparisonPhase: extensions.ShadowComparisonPhasePreSend,
		ComparedAt: now,
		Objects: []extensions.StateShadowObjectComparison{{
			ObjectType: "job", ObjectIdentity: identity, ShadowNextState: "cooldown",
			ShadowShouldNotify: false,
			LegacyStateKey:     extensions.StateKey{ExtensionKey: "test.extension", RuleKey: "test.rule", ClusterID: 22, ObjectType: "job", ObjectKey: "123"},
		}},
	}
	result, err := buildActiveEvaluationResult(condition, state)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 {
		t.Fatalf("active findings = %d, want one", len(result.Findings))
	}
	finding := result.Findings[0]
	if finding.DedupKey != "production:fingerprint:123" || strings.HasPrefix(finding.DedupKey, "shadow:") {
		t.Fatalf("active fingerprint = %q", finding.DedupKey)
	}
	if finding.Notify == nil || *finding.Notify {
		t.Fatalf("active state decision did not suppress notification: %#v", finding.Notify)
	}
	if finding.State != "cooldown" {
		t.Fatalf("active state = %q, want cooldown", finding.State)
	}
}

func TestBuildActiveEvaluationResultPreservesGPFSRecoveryObservation(t *testing.T) {
	now := time.Date(2026, 9, 16, 11, 0, 0, 0, time.UTC)
	identity := extensions.ObjectIdentity{Key: "descriptor-quota-cluster-25-user-a", Fields: models.JSONB{"cluster_id": 25}}
	notify := false
	finding := extensions.Finding{
		ExtensionKey: "gpfs-storage-quota", RuleKey: "gpfs-usage",
		Identity: extensions.FindingIdentity{ClusterID: 25, ObjectType: "quota", ObjectKey: "legacy-quota-user-a"},
		State:    "rearmed", Notify: &notify, Severity: "info", DedupKey: "production:quota:user-a",
		ObservedAt: now,
	}
	result, err := buildActiveEvaluationResult(extensions.ShadowEvaluationResult{
		ExtensionKey: "gpfs-storage-quota", RuleKey: "gpfs-usage", ComparedAt: now,
		Objects: []extensions.ShadowObjectComparison{{
			ObjectType: "quota", ObjectIdentity: identity, LegacyObjectIdentity: identity,
			LegacyResult: false, RuleResult: false, LegacyFinding: &finding,
			LegacyStateKey: extensions.StateKey{ExtensionKey: "gpfs-storage-quota", RuleKey: "gpfs-usage", ClusterID: 25, ObjectType: "quota", ObjectKey: "legacy-quota-user-a"},
		}},
	}, &extensions.StateShadowEvaluationResult{
		ExtensionKey: "gpfs-storage-quota", RuleKey: "gpfs-usage", ComparedAt: now,
		Objects: []extensions.StateShadowObjectComparison{{
			ObjectType: "quota", ObjectIdentity: identity, ShadowNextState: "rearmed",
			LegacyStateKey: extensions.StateKey{ExtensionKey: "gpfs-storage-quota", RuleKey: "gpfs-usage", ClusterID: 25, ObjectType: "quota", ObjectKey: "legacy-quota-user-a"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 || result.Findings[0].State != "rearmed" || result.Findings[0].Notify == nil || *result.Findings[0].Notify {
		t.Fatalf("recovery observation was not preserved: %#v", result.Findings)
	}
}

func TestSingleSchedulerReservationPreventsDuplicateRun(t *testing.T) {
	key := "test-single-scheduler-reservation"
	runningTasks.Delete(key)
	defer runningTasks.Delete(key)
	if !reserveScheduledTask(key) {
		t.Fatal("first scheduler reservation failed")
	}
	if reserveScheduledTask(key) {
		t.Fatal("second scheduler reservation succeeded")
	}
}
