package runtime

import (
	"context"
	"fmt"
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

func TestJobHealthBaselineGenerationIgnoresEvaluatorBookkeepingTimestamps(t *testing.T) {
	now := time.Date(2026, 9, 21, 12, 0, 0, 0, time.UTC)
	mapping := JobHealthLegacyStateMapping{
		ExtensionKey: JobHealthCutoverExtensionKey, RuleKey: "job-health-idle-window-ratio",
		ClusterID: 1, ClusterCode: "hanhai22", ObjectType: jobHealthObjectType,
		DisplayJobID: "1185147", ObjectKey: "1185147", LegacyState: "firing", ProjectedState: "firing",
		LegacyAlertEventID: 42, LegacyAlertRuleStateID: 84, LegacyStateReference: "event:42",
		LegacyEventStatus: "firing", LegacyFingerprint: "fingerprint", LegacyDedupKey: "dedup",
		LastNotificationAt: timePointer(now.Add(-time.Hour)), CooldownUntil: timePointer(now.Add(6 * time.Hour)),
		CooldownSeconds: int64(7 * 24 * time.Hour / time.Second), NotificationSequence: 1,
		NotificationProvenance: JobHealthNotificationProvenanceConfirmedSent,
		LegacyLastFiredAt:      timePointer(now), LegacyLastEvaluatedAt: timePointer(now),
		LegacyFirstMatchedAt: timePointer(now.Add(-time.Hour)), LegacyResolvedAt: timePointer(now.Add(-30 * time.Minute)),
	}
	firstHash, firstGeneration := jobHealthBaselineGeneration([]JobHealthLegacyStateMapping{mapping})

	changedTimestamps := mapping
	changedTimestamps.LegacyLastFiredAt = timePointer(now.Add(time.Minute))
	changedTimestamps.LegacyLastEvaluatedAt = timePointer(now.Add(time.Minute))
	changedTimestamps.LegacyFirstMatchedAt = timePointer(now.Add(time.Minute))
	changedTimestamps.LegacyResolvedAt = timePointer(now.Add(time.Minute))
	secondHash, secondGeneration := jobHealthBaselineGeneration([]JobHealthLegacyStateMapping{changedTimestamps})
	if firstHash != secondHash || firstGeneration != secondGeneration {
		t.Fatalf("bookkeeping timestamps changed baseline: %s/%s vs %s/%s", firstHash, firstGeneration, secondHash, secondGeneration)
	}

	changedState := mapping
	changedState.ProjectedState = "rearmed"
	thirdHash, thirdGeneration := jobHealthBaselineGeneration([]JobHealthLegacyStateMapping{changedState})
	if firstHash == thirdHash || firstGeneration == thirdGeneration {
		t.Fatal("lifecycle state change did not create a new baseline generation")
	}
}

func TestPostgresJobHealthBootstrapPersistsArrayBaselineIdempotently(t *testing.T) {
	db := openExtensionIntegrationDB(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("begin integration transaction: %v", tx.Error)
	}
	defer tx.Rollback()

	now := time.Now().UTC().Truncate(time.Microsecond)
	jobID := fmt.Sprintf("cutover-it-%d_4", now.UnixNano())
	lastNotification := now.Add(-2 * time.Hour)
	cooldownUntil := lastNotification.Add(7 * 24 * time.Hour)
	dedup := "automation:cooldown:job-health-email:v1:hanhai22:" + jobID + ":job-health-idle-window-ratio"
	report := JobHealthBootstrapReport{
		ExtensionKey:      JobHealthCutoverExtensionKey,
		BootstrapVersion:  JobHealthBootstrapVersion,
		GeneratedAt:       now,
		CutoverID:         "cutover-integration-test",
		MappedObjectCount: 1,
		Mappings: []JobHealthLegacyStateMapping{{
			ExtensionKey:         JobHealthCutoverExtensionKey,
			RuleKey:              "job-health-idle-window-ratio",
			ClusterID:            1,
			ClusterCode:          "hanhai22",
			ObjectType:           jobHealthObjectType,
			DisplayJobID:         jobID,
			InternalJobID:        "internal-" + jobID,
			ObjectKey:            jobID,
			LegacyState:          "firing",
			ProjectedState:       "firing",
			LegacyStateReference: "event:integration-test",
			LegacyFingerprint:    "integration-fingerprint-" + jobID,
			LegacyDedupKey:       dedup,
			LastNotificationAt:   &lastNotification,
			CooldownUntil:        &cooldownUntil,
			CooldownSeconds:      int64((7 * 24 * time.Hour) / time.Second),
			NotificationSequence: 7,
			ExtensionStateKey: canonicalStateKey(extensions.StateKey{
				ExtensionKey: JobHealthCutoverExtensionKey,
				RuleKey:      "job-health-idle-window-ratio", ClusterID: 1,
				ObjectType: jobHealthObjectType, ObjectKey: jobID,
			}),
		}},
	}

	first, err := ApplyJobHealthBootstrap(context.Background(), tx, report, now)
	if err != nil {
		t.Fatalf("first bootstrap apply: %v", err)
	}
	if first.AppliedObjectCount != 1 || first.IdempotentObjectCount != 0 {
		t.Fatalf("unexpected first apply counts: %#v", first)
	}

	var row models.ExtensionState
	if err := tx.Where("state_key = ?", report.Mappings[0].ExtensionStateKey).First(&row).Error; err != nil {
		t.Fatalf("load bootstrapped state: %v", err)
	}
	if row.ObjectKey != jobID || row.LastNotificationAt == nil || !row.LastNotificationAt.Equal(lastNotification) || row.NotificationSequence != 7 {
		t.Fatalf("bootstrap baseline was not preserved: %#v", row)
	}
	if got := fmt.Sprint(row.Data["legacy_dedup_key"]); got != dedup {
		t.Fatalf("dedup baseline = %q, want %q", got, dedup)
	}
	if got := persistedBootstrapCooldownUntil(row.Data); got == nil || !got.Equal(cooldownUntil) {
		t.Fatalf("cooldown boundary = %v, want %v", got, cooldownUntil)
	}

	second, err := ApplyJobHealthBootstrap(context.Background(), tx, report, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("idempotent bootstrap apply: %v", err)
	}
	if second.AppliedObjectCount != 0 || second.IdempotentObjectCount != 1 {
		t.Fatalf("unexpected idempotent apply counts: %#v", second)
	}

	conflict := report
	conflict.Mappings = append([]JobHealthLegacyStateMapping(nil), report.Mappings...)
	conflict.Mappings[0].LegacyStateReference = "event:changed-baseline"
	if _, err := ApplyJobHealthBootstrap(context.Background(), tx, conflict, now.Add(2*time.Minute)); err == nil {
		t.Fatal("baseline change was accepted by repeated bootstrap apply")
	}
}

func TestPostgresJobHealthRollbackResolvesRuleStateOnlyReferencesAndFreezes(t *testing.T) {
	db := openExtensionIntegrationDB(t)
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatalf("begin integration transaction: %v", tx.Error)
	}
	defer tx.Rollback()

	report, err := ReconcileJobHealthExtensionToLegacy(context.Background(), tx, time.Now().UTC())
	if err != nil {
		t.Fatalf("reconcile extension state: %v", err)
	}
	if len(report.Unreconciled) != 0 {
		t.Fatalf("reconcile left objects unresolved: %d", len(report.Unreconciled))
	}
	if report.Examined == 0 || report.ExtensionStatesFrozen != report.Examined {
		t.Fatalf("freeze count=%d examined=%d", report.ExtensionStatesFrozen, report.Examined)
	}
	var frozen int64
	if err := tx.Model(&models.ExtensionState{}).
		Where("extension_key = ? AND data->>'cutover_state_frozen' = ?", JobHealthCutoverExtensionKey, "true").Count(&frozen).Error; err != nil {
		t.Fatalf("count frozen extension states: %v", err)
	}
	if frozen != int64(report.Examined) {
		t.Fatalf("frozen rows=%d examined=%d", frozen, report.Examined)
	}
}

func TestJobHealthBootstrapMappingPreservesLegacyStateAndCooldown(t *testing.T) {
	now := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
	lastNotification := now.Add(-8 * time.Hour)
	cooldownUntil := now.Add(4 * time.Hour)
	candidate := &jobHealthLegacyCandidate{
		rule: models.AlertRule{Key: "job-health-idle-window-ratio", DefinitionKey: "job-health-idle-window-ratio"},
		event: &models.AlertEvent{
			ID: 41, ClusterID: 22, Status: "firing", Fingerprint: "legacy-event-fingerprint",
			Labels:      models.JSONB{"job_id": "internal-1184371-4", "array_display_id": "1184371_4"},
			LastFiredAt: now.Add(-2 * time.Hour),
			UpdatedAt:   now.Add(-time.Minute),
		},
		state: &models.AlertRuleState{
			ID: 52, ClusterID: uintPtr(22), Fingerprint: "legacy-rule-state-fingerprint", ConditionMet: true,
			Labels:         models.JSONB{"job_id": "internal-1184371-4", "array_display_id": "1184371_4"},
			FirstMatchedAt: timePtr(now.Add(-3 * time.Hour)), LastMatchedAt: timePtr(now.Add(-2 * time.Hour)),
			FiredAt: timePtr(now.Add(-2 * time.Hour)), UpdatedAt: now.Add(-time.Minute),
		},
	}
	deliveryAt := lastNotification
	mapping := buildJobHealthStateMapping(
		candidate,
		map[uint]string{22: "hanhai22"},
		map[string]models.AutomationNotificationCooldown{
			jobHealthLegacyDedupKey("hanhai22", "1184371_4", "job-health-idle-window-ratio"): {
				CooldownKey: jobHealthLegacyDedupKey("hanhai22", "1184371_4", "job-health-idle-window-ratio"),
				ExpiresAt:   cooldownUntil,
			},
		},
		map[string][]models.AlertNotificationDelivery{
			jobHealthLegacyDedupKey("hanhai22", "1184371_4", "job-health-idle-window-ratio"): {{
				Fingerprint: jobHealthLegacyDedupKey("hanhai22", "1184371_4", "job-health-idle-window-ratio"),
				Status:      "success", SentAt: &deliveryAt,
			}},
		},
		nil,
		now,
		12*time.Hour,
	)

	if mapping.DisplayJobID != "1184371_4" || mapping.InternalJobID != "internal-1184371-4" {
		t.Fatalf("array identity was not preserved: %#v", mapping)
	}
	if mapping.LegacyState != "firing" || mapping.ProjectedState != "firing" {
		t.Fatalf("firing state was not bootstrapped as active: %#v", mapping)
	}
	if mapping.CooldownUntil == nil || !mapping.CooldownUntil.Equal(cooldownUntil) {
		t.Fatalf("cooldown boundary changed: got=%v want=%v", mapping.CooldownUntil, cooldownUntil)
	}
	if mapping.LastNotificationAt == nil || !mapping.LastNotificationAt.Equal(lastNotification) {
		t.Fatalf("last notification was not preserved: %v", mapping.LastNotificationAt)
	}
	if mapping.LegacyNotificationAllowed || mapping.ProjectedNotificationOK {
		t.Fatalf("cooldown decision was not carried into projected state: %#v", mapping)
	}
	if mapping.CooldownSeconds != int64((12*time.Hour)/time.Second) {
		t.Fatalf("cooldown duration was not recorded: %d", mapping.CooldownSeconds)
	}

	data := bootstrapStateData(mapping, "cutover-test", now)
	if got := data["state"]; got != "firing" {
		t.Fatalf("bootstrap state = %#v, want firing", got)
	}
	if got := data["cooldown_seconds"]; got != mapping.CooldownSeconds {
		t.Fatalf("bootstrap cooldown seconds = %#v, want %d", got, mapping.CooldownSeconds)
	}
	if !bootstrapStateMatches(models.ExtensionState{
		ExtensionKey: JobHealthCutoverExtensionKey, RuleKey: mapping.RuleKey, ClusterID: mapping.ClusterID,
		ObjectKey: mapping.DisplayJobID, Data: data, NotificationSequence: mapping.NotificationSequence,
		LastNotificationAt: mapping.LastNotificationAt,
	}, mapping) {
		t.Fatal("same bootstrap baseline was not recognized as idempotent")
	}
}

func TestJobHealthBootstrapResolvedStateIsRearmed(t *testing.T) {
	now := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
	candidate := &jobHealthLegacyCandidate{
		rule: models.AlertRule{Key: "job-health-overloaded-sustained", DefinitionKey: "job-health-overloaded-sustained"},
		state: &models.AlertRuleState{
			ID: 7, ClusterID: uintPtr(25), Fingerprint: "resolved-rule-state", ConditionMet: false,
			SubjectKey: "job-7", ResolvedAt: timePtr(now.Add(-time.Hour)), UpdatedAt: now.Add(-time.Minute),
		},
	}
	mapping := buildJobHealthStateMapping(candidate, map[uint]string{25: "hanhai25"}, nil, nil, nil, now, 7*24*time.Hour)
	if mapping.LegacyState != "resolved" || mapping.ProjectedState != "rearmed" {
		t.Fatalf("resolved legacy state was not mapped to inactive/rearmed: %#v", mapping)
	}
	if mapping.LegacyStateReference != "rule_state:7" {
		t.Fatalf("resolved state reference = %q", mapping.LegacyStateReference)
	}
}

func TestJobHealthBootstrapUsesLegacyEventAsLifecycleBoundary(t *testing.T) {
	now := time.Date(2026, 9, 21, 2, 0, 0, 0, time.UTC)
	candidate := &jobHealthLegacyCandidate{
		rule: models.AlertRule{Key: "job-health-idle-window-ratio", DefinitionKey: "job-health-idle-window-ratio"},
		event: &models.AlertEvent{
			ID: 41, ClusterID: 22, Status: "resolved", Fingerprint: "event-41",
			Labels: models.JSONB{"job_id": "1184371_4"}, UpdatedAt: now,
		},
		state: &models.AlertRuleState{
			ID: 52, ClusterID: uintPtr(22), Fingerprint: "state-52", ConditionMet: true,
			Labels: models.JSONB{"job_id": "1184371_4"}, UpdatedAt: now,
		},
	}
	mapping := buildJobHealthStateMapping(candidate, map[uint]string{22: "hanhai22"}, nil, nil, nil, now, 7*24*time.Hour)
	if mapping.LegacyState != "resolved" || mapping.ProjectedState != "rearmed" {
		t.Fatalf("resolved legacy event was revived by stale rule state: %#v", mapping)
	}
	if mapping.LegacyStateEvidenceConflict != "rule_state_condition_met_but_event_not_firing" {
		t.Fatalf("state evidence conflict = %q", mapping.LegacyStateEvidenceConflict)
	}
	if len(mapping.Ambiguities) != 0 {
		t.Fatalf("stale rule-state evidence became a state ambiguity: %#v", mapping.Ambiguities)
	}
}

func TestJobHealthLegacyReferenceFallbackUsesUniqueIdentityAndFingerprint(t *testing.T) {
	rule := models.AlertRule{ID: 11, Key: "job-health-overloaded-sustained", DefinitionKey: "job-health-overloaded-sustained"}
	event := models.AlertEvent{
		ID: 2807, AlertRuleID: rule.ID, ClusterID: 3, Fingerprint: "3:3:job:261745:job-health-overloaded-sustained",
		Status: "resolved", Labels: models.JSONB{"job_id": "261745"},
	}
	ruleState := models.AlertRuleState{
		ID: 98460, AlertRuleID: rule.ID, ClusterID: uintPtr(3), Fingerprint: event.Fingerprint,
		SubjectKey: "261745", Labels: models.JSONB{"job_id": "261745"}, ConditionMet: false,
	}
	index := buildJobHealthLegacyReferenceIndex([]models.AlertRule{rule}, []models.AlertEvent{event}, []models.AlertRuleState{ruleState})
	extensionState := models.ExtensionState{
		ClusterID: 3, RuleKey: rule.DefinitionKey, ObjectKey: "261745",
		Data: models.JSONB{
			"state":              "rearmed",
			"legacy_fingerprint": event.Fingerprint,
			"evidence":           models.JSONB{"job_id": "261745"},
		},
	}
	match, reason, ambiguous := index.resolveJobHealthLegacyReference(extensionState)
	if ambiguous || reason != "" || match.event == nil || match.state == nil {
		t.Fatalf("unique legacy fallback failed: match=%#v reason=%q ambiguous=%v", match, reason, ambiguous)
	}
	if match.event.ID != event.ID || match.state.ID != ruleState.ID {
		t.Fatalf("resolved legacy rows = event %d/state %d, want event %d/state %d", match.event.ID, match.state.ID, event.ID, ruleState.ID)
	}
	if fallbackLegacyStateActive(extensionState, match) {
		t.Fatal("rearmed state with resolved legacy rows was treated as active")
	}
}

func TestJobHealthLegacyReferenceFallbackRejectsUnresolvedAndAmbiguousMatches(t *testing.T) {
	rule := models.AlertRule{ID: 12, Key: "job-health-overloaded-sustained", DefinitionKey: "job-health-overloaded-sustained"}
	state := models.ExtensionState{ClusterID: 3, RuleKey: rule.DefinitionKey, ObjectKey: "261745", Data: models.JSONB{"evidence": models.JSONB{"job_id": "261745"}}}
	index := buildJobHealthLegacyReferenceIndex([]models.AlertRule{rule}, nil, nil)
	match, reason, ambiguous := index.resolveJobHealthLegacyReference(state)
	if match.event != nil || match.state != nil || reason == "" || ambiguous {
		t.Fatalf("unresolved fallback was not reported deterministically: match=%#v reason=%q ambiguous=%v", match, reason, ambiguous)
	}
	eventOne := models.AlertEvent{ID: 1, AlertRuleID: rule.ID, ClusterID: 3, Fingerprint: "fp-1", Labels: models.JSONB{"job_id": "261745"}}
	eventTwo := eventOne
	eventTwo.ID = 2
	index = buildJobHealthLegacyReferenceIndex([]models.AlertRule{rule}, []models.AlertEvent{eventOne, eventTwo}, nil)
	match, reason, ambiguous = index.resolveJobHealthLegacyReference(state)
	if match.event != nil || !ambiguous || reason == "" {
		t.Fatalf("ambiguous fallback was not rejected: match=%#v reason=%q ambiguous=%v", match, reason, ambiguous)
	}
	// Retention may remove the event while the rule state and its fingerprint
	// remain. The resolver must still return that one state, without inventing
	// an event or a notification.
	retainedState := models.AlertRuleState{ID: 99, AlertRuleID: rule.ID, ClusterID: uintPtr(3), Fingerprint: "retained-fingerprint", SubjectKey: "261745", Labels: models.JSONB{"job_id": "261745"}}
	index = buildJobHealthLegacyReferenceIndex([]models.AlertRule{rule}, nil, []models.AlertRuleState{retainedState})
	stateWithFingerprint := state
	stateWithFingerprint.Data = models.JSONB{"legacy_fingerprint": retainedState.Fingerprint, "evidence": models.JSONB{"job_id": "261745"}}
	match, reason, ambiguous = index.resolveJobHealthLegacyReference(stateWithFingerprint)
	if ambiguous || reason != "" || match.event != nil || match.state == nil || match.state.ID != retainedState.ID {
		t.Fatalf("retained rule state was not resolved safely: match=%#v reason=%q ambiguous=%v", match, reason, ambiguous)
	}
}

func TestFallbackLegacyStateActiveNeverRearmsResolvedRowsIntoFiring(t *testing.T) {
	state := models.ExtensionState{Data: models.JSONB{"state": "firing"}}
	resolvedEvent := models.AlertEvent{Status: "resolved"}
	if fallbackLegacyStateActive(state, jobHealthLegacyReferenceMatch{event: &resolvedEvent}) {
		t.Fatal("resolved legacy event was revived as firing")
	}
	activeEvent := models.AlertEvent{Status: "firing"}
	if !fallbackLegacyStateActive(state, jobHealthLegacyReferenceMatch{event: &activeEvent}) {
		t.Fatal("active legacy event was not preserved")
	}
}

func TestAdoptablePreBootstrapStateAllowsSafeRebaseAfterPreviousCutover(t *testing.T) {
	mapping := JobHealthLegacyStateMapping{
		ExtensionKey: JobHealthCutoverExtensionKey, RuleKey: "job-health-idle-window-ratio",
		ClusterID: 22, ObjectType: jobHealthObjectType, DisplayJobID: "1184371_4",
		LegacyAlertEventID: 41, LegacyDedupKey: "production-key",
	}
	row := models.ExtensionState{
		ExtensionKey: JobHealthCutoverExtensionKey, RuleKey: mapping.RuleKey, ClusterID: mapping.ClusterID,
		ObjectType: mapping.ObjectType, ObjectKey: mapping.DisplayJobID,
		Data: models.JSONB{
			"bootstrap_version": JobHealthBootstrapVersion,
			"cutover_id":        "previous-cutover",
			"evidence":          models.JSONB{"event_id": 41},
		},
	}
	if !adoptablePreBootstrapState(row, mapping, "new-cutover") {
		t.Fatal("safe stale bootstrap state was not eligible for rebase")
	}
	row.Data["cutover_id"] = "new-cutover"
	if adoptablePreBootstrapState(row, mapping, "new-cutover") {
		t.Fatal("current-cutover state was incorrectly treated as stale")
	}
}

func TestJobHealthBootstrapPendingRetryBlocksApplyReport(t *testing.T) {
	now := time.Date(2026, 9, 20, 10, 0, 0, 0, time.UTC)
	waiting := now.Add(15 * time.Minute)
	mapping := JobHealthLegacyStateMapping{
		ExtensionKey: JobHealthCutoverExtensionKey, RuleKey: "job-health-idle-window-ratio", ClusterID: 22,
		ObjectType: jobHealthObjectType, DisplayJobID: "1184371_4", ObjectKey: "1184371_4",
		LegacyState: "firing", ProjectedState: "firing", LegacyStateReference: "event:41",
		PendingRetry: true, PendingRetryAt: &waiting, LegacyDedupKey: "automation:cooldown:job-health-email:v1:hanhai22:1184371_4:job-health-idle-window-ratio",
	}
	report := JobHealthBootstrapReport{
		ExtensionKey: JobHealthCutoverExtensionKey, BootstrapVersion: JobHealthBootstrapVersion,
		GeneratedAt: now, CutoverID: "cutover-test", MappedObjectCount: 1,
		LegacyPendingRetryCount: 1, Mappings: []JobHealthLegacyStateMapping{mapping},
	}
	result, err := ApplyJobHealthBootstrap(nil, nil, report, now)
	if err == nil || !result.ApplyBlocked || result.ApplyError == "" {
		t.Fatalf("pending retry did not block bootstrap: result=%#v err=%v", result, err)
	}
}

func TestJobHealthNotificationProvenanceDoesNotInferFromMissingTimestamp(t *testing.T) {
	now := time.Date(2026, 9, 21, 1, 0, 0, 0, time.UTC)
	if got, reason, _ := classifyJobHealthNotificationProvenance(nil, false, false); got != JobHealthNotificationProvenanceUnknown || reason == "" {
		t.Fatalf("missing notification evidence = %q/%q, want unknown with reason", got, reason)
	}
	failed := []models.AlertNotificationDelivery{{Status: "failed", CreatedAt: now}}
	if got, _, evidence := classifyJobHealthNotificationProvenance(failed, false, false); got != JobHealthNotificationProvenanceConfirmedNotSent || evidence["terminal_failure_count"] != 1 {
		t.Fatalf("terminal failed delivery provenance = %q evidence=%#v", got, evidence)
	}
	success := []models.AlertNotificationDelivery{{Status: "success", SentAt: timePtr(now)}}
	if got, _, evidence := classifyJobHealthNotificationProvenance(success, false, false); got != JobHealthNotificationProvenanceConfirmedSent || evidence["successful_delivery_count"] != 1 {
		t.Fatalf("successful delivery provenance = %q evidence=%#v", got, evidence)
	}
	if got, _, _ := classifyJobHealthNotificationProvenance(nil, true, false); got != JobHealthNotificationProvenanceConfirmedSent {
		t.Fatalf("durable cooldown provenance = %q, want confirmed_sent", got)
	}
}

func TestCutoverOwnershipFenceBlocksWrongOwnerAndStageBSender(t *testing.T) {
	if err := validateCutoverOwnershipRecord(models.ExtensionCutover{}, false, extensions.ExecutionModeActive, false, JobHealthCutoverExtensionKey); err == nil {
		t.Fatal("active execution was allowed without a durable cutover record")
	}
	control := models.ExtensionCutover{
		ExtensionKey: JobHealthCutoverExtensionKey,
		Phase:        extensions.CutoverPhaseExtensionStateActiveNotificationDry,
		StateOwner:   extensions.CutoverOwnerExtension,
	}
	if err := validateCutoverOwnershipRecord(control, true, extensions.ExecutionModeLegacy, false, JobHealthCutoverExtensionKey); err == nil {
		t.Fatal("legacy execution was allowed while extension owned state")
	}
	if err := validateCutoverOwnershipRecord(control, true, extensions.ExecutionModeActive, false, JobHealthCutoverExtensionKey); err == nil {
		t.Fatal("live notification was allowed during Stage A dry-run")
	}
	if err := validateCutoverOwnershipRecord(control, true, extensions.ExecutionModeActive, true, JobHealthCutoverExtensionKey); err != nil {
		t.Fatalf("Stage A dry-run was blocked: %v", err)
	}
	control.Phase = extensions.CutoverPhaseExtensionFullActive
	if err := validateCutoverOwnershipRecord(control, true, extensions.ExecutionModeActive, false, JobHealthCutoverExtensionKey); err != nil {
		t.Fatalf("full active execution was blocked: %v", err)
	}
}

func TestPersistedBootstrapCooldownUntil(t *testing.T) {
	want := time.Date(2026, 9, 20, 14, 0, 0, 0, time.UTC)
	for _, raw := range []any{want.Format(time.RFC3339Nano), want, &want} {
		got := persistedBootstrapCooldownUntil(models.JSONB{"bootstrap_cooldown_until": raw})
		if got == nil || !got.Equal(want) {
			t.Fatalf("raw=%T parsed cooldown=%v want=%v", raw, got, want)
		}
	}
}

func TestObserveMetadataPreservationKeepsCutoverBaseline(t *testing.T) {
	existing := models.JSONB{
		"bootstrap_version":        JobHealthBootstrapVersion,
		"bootstrap_cooldown_until": "2026-09-20T14:00:00Z",
		"cooldown_seconds":         int64(604800),
		"legacy_dedup_key":         "automation:cooldown:job-health-email:v1:hanhai22:1184371_4:job-health-idle-window-ratio",
	}
	next := models.JSONB{"state": "firing", "dedup_key": "same-production-key"}
	preserveCutoverStateMetadata(existing, next)
	for key, want := range map[string]any{
		"bootstrap_version":        JobHealthBootstrapVersion,
		"bootstrap_cooldown_until": "2026-09-20T14:00:00Z",
		"cooldown_seconds":         int64(604800),
		"legacy_dedup_key":         "automation:cooldown:job-health-email:v1:hanhai22:1184371_4:job-health-idle-window-ratio",
	} {
		if next[key] != want {
			t.Fatalf("metadata %s = %#v, want %#v", key, next[key], want)
		}
	}
}

func uintPtr(value uint) *uint { return &value }
