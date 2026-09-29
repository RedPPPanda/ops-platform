package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

func TestEvaluateExtensionShadowValidationGateRequiresAllCutoverChecks(t *testing.T) {
	items := []extensionShadowValidationAggregate{{
		ExtensionKey: "slurm-oom-risk", ClusterID: 25, EvaluationCount: 12,
		MismatchCounts: map[string]int64{
			extensions.ShadowMismatchRuleResult:  0,
			extensions.ShadowMismatchDataQuality: 1,
			extensions.ShadowMismatchTimestamp:   1,
			extensions.ShadowMismatchSuppression: 1,
		},
		PartialDataCount: 2,
	}}
	gate := evaluateExtensionShadowValidationGate(items)
	if gate.HardGatePassed != true {
		t.Fatalf("the six core gates should be clear: %#v", gate)
	}
	if gate.Eligible {
		t.Fatalf("data quality/timestamp and extra mismatch must prevent eligibility: %#v", gate)
	}
	if len(gate.DataReviewRequired) != 2 || len(gate.BlockingMismatchTypes) != 3 {
		t.Fatalf("gate review categories are incomplete: %#v", gate)
	}
}

func TestEvaluateExtensionShadowValidationGateDoesNotPassWithoutData(t *testing.T) {
	gate := evaluateExtensionShadowValidationGate(nil)
	if gate.Eligible || !gate.NoData || len(gate.OperationalReviewReasons) != 1 || gate.OperationalReviewReasons[0] != "NO_SHADOW_DATA" {
		t.Fatalf("empty shadow data must not be eligible: %#v", gate)
	}
}

func TestEvaluateExtensionShadowValidationGateUsesOnlyPreSendPhase(t *testing.T) {
	items := []extensionShadowValidationAggregate{
		{
			ExtensionKey:    "gpfs-storage-quota",
			ComparisonPhase: extensions.ShadowComparisonPhaseLegacyMixed,
			ClusterID:       25,
			MismatchCounts:  map[string]int64{extensions.ShadowMismatchStateTransition: 203},
			HardMismatchCounts: map[string]int64{
				extensions.ShadowMismatchStateTransition: 203,
			},
		},
		{
			ExtensionKey:    "gpfs-storage-quota",
			ComparisonPhase: extensions.ShadowComparisonPhasePreSend,
			ClusterID:       25,
			MismatchCounts:  map[string]int64{extensions.ShadowMismatchStateTransition: 0},
			HardMismatchCounts: map[string]int64{
				extensions.ShadowMismatchStateTransition: 0,
			},
		},
	}
	gate := evaluateExtensionShadowValidationGate(items)
	if !gate.HardGatePassed || !gate.Eligible || gate.ExcludedNonComparableRows != 1 || len(gate.BlockingMismatchTypes) != 0 {
		t.Fatalf("legacy mixed rows must stay visible without contaminating pre-send gate: %#v", gate)
	}
}

func TestEvaluateExtensionShadowValidationGateSeparatesDeliveryFailures(t *testing.T) {
	items := []extensionShadowValidationAggregate{{
		ExtensionKey:    "slurm-oom-risk",
		ComparisonPhase: extensions.ShadowComparisonPhasePreSend,
		ClusterID:       25,
		MismatchCounts:  map[string]int64{},
	}}
	outcomes := []extensionNotificationOutcomeAggregate{{
		ExtensionKey:            "slurm-oom-risk",
		ComparisonPhase:         extensions.ShadowComparisonPhasePreSend,
		ClusterID:               25,
		SenderFailureCount:      1,
		PreparationFailureCount: 0,
	}}
	gate := evaluateExtensionShadowValidationGateWithOutcomes(items, outcomes)
	if gate.BlockingMismatchTypes != nil || gate.NotificationSenderFailures != 1 || gate.Eligible || gate.HardGatePassed != true {
		t.Fatalf("sender failure must be a separate blocking gate: %#v", gate)
	}
}

func TestBuildShadowGateSelectionUsesLatestThreeCycles(t *testing.T) {
	now := time.Date(2026, 9, 16, 9, 0, 0, 0, time.UTC)
	rows := []models.ExtensionShadowValidation{
		shadowGateTestValidation(now.Add(-20 * time.Minute)),
		shadowGateTestValidation(now.Add(-15 * time.Minute)),
		shadowGateTestValidation(now.Add(-10 * time.Minute)),
		shadowGateTestValidation(now.Add(-5 * time.Minute)),
	}
	rows[0].PartialDataCount = 1
	rows[0].QueryFailureCount = 1

	selection := buildShadowGateSelection(rows, now)
	if !selection.Window.Complete || selection.Window.InsufficientCycles || selection.Window.StaleData {
		t.Fatalf("latest healthy cycles should form a complete window: %#v", selection.Window)
	}
	if len(selection.Items) != 1 || selection.Items[0].PartialDataCount != 0 || selection.Items[0].QueryFailureCount != 0 {
		t.Fatalf("historical failed cycle leaked into current gate selection: %#v", selection.Items)
	}
	if selection.Window.Groups[0].ObservedCycles != 3 || selection.Window.Groups[0].HealthyCycles != 3 {
		t.Fatalf("unexpected current cycle counts: %#v", selection.Window.Groups[0])
	}

	gate := evaluateExtensionShadowValidationGateWithHealthWindow(selection.Items, nil, &selection.Window)
	if !gate.Eligible || gate.CurrentPartialDataCount != 0 || gate.CurrentQueryFailureCount != 0 {
		t.Fatalf("historical partial/query failure must not block a healthy current window: %#v", gate)
	}
}

func TestShadowGateBlocksInsufficientOrStaleHealthWindow(t *testing.T) {
	now := time.Date(2026, 9, 16, 9, 0, 0, 0, time.UTC)
	insufficient := buildShadowGateSelection([]models.ExtensionShadowValidation{
		shadowGateTestValidation(now.Add(-10 * time.Minute)),
		shadowGateTestValidation(now.Add(-5 * time.Minute)),
	}, now)
	insufficientGate := evaluateExtensionShadowValidationGateWithHealthWindow(insufficient.Items, nil, &insufficient.Window)
	if insufficient.Window.Complete || insufficientGate.Eligible || !containsShadowString(insufficientGate.OperationalReviewReasons, "INSUFFICIENT_HEALTHY_WINDOW") {
		t.Fatalf("fewer than three cycles must block the gate: %#v %#v", insufficient.Window, insufficientGate)
	}

	stale := buildShadowGateSelection([]models.ExtensionShadowValidation{
		shadowGateTestValidation(now.Add(-30 * time.Minute)),
		shadowGateTestValidation(now.Add(-25 * time.Minute)),
		shadowGateTestValidation(now.Add(-20 * time.Minute)),
	}, now)
	staleGate := evaluateExtensionShadowValidationGateWithHealthWindow(stale.Items, nil, &stale.Window)
	if stale.Window.Complete || !stale.Window.StaleData || staleGate.Eligible || !containsShadowString(staleGate.OperationalReviewReasons, "STALE_SHADOW_DATA") {
		t.Fatalf("stale latest cycle must block the gate: %#v %#v", stale.Window, staleGate)
	}
}

func TestShadowGateCurrentMismatchBlocksAfterHistoricalRecovery(t *testing.T) {
	now := time.Date(2026, 9, 16, 9, 0, 0, 0, time.UTC)
	rows := []models.ExtensionShadowValidation{
		shadowGateTestValidation(now.Add(-20 * time.Minute)),
		shadowGateTestValidation(now.Add(-15 * time.Minute)),
		shadowGateTestValidation(now.Add(-10 * time.Minute)),
		shadowGateTestValidation(now.Add(-5 * time.Minute)),
	}
	rows[0].MismatchCounts[extensions.ShadowMismatchRuleResult] = int64(1)
	selection := buildShadowGateSelection(rows, now)
	cleanGate := evaluateExtensionShadowValidationGateWithHealthWindow(selection.Items, nil, &selection.Window)
	if !cleanGate.Eligible {
		t.Fatalf("historical rule mismatch should not block current clean window: %#v", cleanGate)
	}

	rows[len(rows)-1].MismatchCounts[extensions.ShadowMismatchRuleResult] = int64(1)
	selection = buildShadowGateSelection(rows, now)
	currentGate := evaluateExtensionShadowValidationGateWithHealthWindow(selection.Items, nil, &selection.Window)
	if currentGate.Eligible || currentGate.CurrentMismatchCounts[extensions.ShadowMismatchRuleResult] != 1 || !containsShadowString(currentGate.BlockingMismatchTypes, extensions.ShadowMismatchRuleResult) {
		t.Fatalf("current rule mismatch must immediately block the gate: %#v", currentGate)
	}

	rows[len(rows)-1].MismatchCounts[extensions.ShadowMismatchRuleResult] = 0
	rows[len(rows)-1].QueryFailureCount = 1
	selection = buildShadowGateSelection(rows, now)
	currentGate = evaluateExtensionShadowValidationGateWithHealthWindow(selection.Items, nil, &selection.Window)
	if currentGate.Eligible || currentGate.CurrentQueryFailureCount != 1 || !containsShadowString(currentGate.OperationalReviewReasons, "QUERY_FAILURE") {
		t.Fatalf("current query failure must immediately block the gate: %#v", currentGate)
	}
}

func TestCurrentGateOutcomeUsesLatestRetryResult(t *testing.T) {
	now := time.Date(2026, 9, 16, 9, 0, 0, 0, time.UTC)
	rows := []models.ExtensionShadowValidation{
		shadowGateTestValidation(now.Add(-15 * time.Minute)),
		shadowGateTestValidation(now.Add(-10 * time.Minute)),
		shadowGateTestValidation(now.Add(-5 * time.Minute)),
	}
	selection := buildShadowGateSelection(rows, now)
	failedAt := now.Add(-4 * time.Minute)
	failed := models.ExtensionNotificationOutcome{
		ID: 1, ExtensionKey: "slurm-oom-risk", RuleKey: "oom-risk", ComparisonPhase: extensions.ShadowComparisonPhasePreSend,
		ComparedAt: now.Add(-5 * time.Minute), OutcomeAt: failedAt, ClusterID: 25, IdempotencyKey: "fingerprint-1",
		PreparationStatus: "success", SenderCalled: true, DeliveryStatus: "failed", NextRetryAt: timePointer(now.Add(-time.Minute)),
	}
	succeeded := failed
	succeeded.ID = 2
	succeeded.OutcomeAt = now.Add(-3 * time.Minute)
	succeeded.DeliveryStatus = "success"
	succeeded.DeliveryID = 100
	succeeded.NextRetryAt = nil
	selected := selectShadowGateOutcomeRows([]models.ExtensionNotificationOutcome{failed, succeeded})
	currentOutcomes := aggregateCurrentGateNotificationOutcomes(selected, now, selection)
	gate := evaluateExtensionShadowValidationGateWithHealthWindow(selection.Items, currentOutcomes, &selection.Window)
	if !gate.Eligible || gate.NotificationSenderFailures != 0 || gate.RetryUnresolvedCount != 0 {
		t.Fatalf("successful retry should converge current notification gate: %#v", gate)
	}

	pending := failed
	pending.ID = 3
	pending.OutcomeAt = now.Add(-2 * time.Minute)
	pending.NextRetryAt = timePointer(now.Add(5 * time.Minute))
	selected = selectShadowGateOutcomeRows([]models.ExtensionNotificationOutcome{pending})
	currentOutcomes = aggregateCurrentGateNotificationOutcomes(selected, now, selection)
	gate = evaluateExtensionShadowValidationGateWithHealthWindow(selection.Items, currentOutcomes, &selection.Window)
	if gate.Eligible || gate.RetryPendingCount != 1 || !containsShadowString(gate.OperationalReviewReasons, "RETRY_PENDING") {
		t.Fatalf("pending retry must block current notification gate: %#v", gate)
	}

	oldPending := pending
	oldPending.ID = 4
	oldPending.ComparedAt = now.Add(-2 * time.Hour)
	oldPending.OutcomeAt = now.Add(-time.Minute)
	selected = selectShadowGateOutcomeRows([]models.ExtensionNotificationOutcome{oldPending})
	currentOutcomes = aggregateCurrentGateNotificationOutcomes(selected, now, selection)
	gate = evaluateExtensionShadowValidationGateWithHealthWindow(selection.Items, currentOutcomes, &selection.Window)
	if gate.Eligible || gate.RetryPendingCount != 1 {
		t.Fatalf("outstanding retry must block even when its validation cycle is older: %#v", gate)
	}
}

func shadowGateTestValidation(comparedAt time.Time) models.ExtensionShadowValidation {
	return models.ExtensionShadowValidation{
		ExtensionKey: "slurm-oom-risk", RuleKey: "oom-risk", ComparisonPhase: extensions.ShadowComparisonPhasePreSend,
		ClusterID: 25, ComparedAt: comparedAt, EvaluationCount: 1, ObjectCount: 1, RuleMatchCount: 1,
		MismatchCounts: models.JSONB{}, HardMismatchCounts: models.JSONB{}, QualityMismatchCounts: models.JSONB{}, OtherMismatchCounts: models.JSONB{},
	}
}

func containsShadowString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
