package jobs

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestClassifyJobHealthNotificationOutcomeSafetyIgnoresRecoveredHistory(t *testing.T) {
	now := time.Date(2026, 9, 21, 2, 0, 0, 0, time.UTC)
	rows := []models.ExtensionNotificationOutcome{
		{
			ID:             2,
			IdempotencyKey: "job-health:key-1",
			OutcomeAt:      now.Add(-time.Minute),
			SenderCalled:   true,
			DeliveryStatus: "success",
		},
		{
			ID:             1,
			IdempotencyKey: "job-health:key-1",
			OutcomeAt:      now.Add(-2 * time.Minute),
			SenderCalled:   true,
			DeliveryStatus: "failed",
		},
	}
	result := classifyJobHealthNotificationOutcomeSafety(rows, now)
	if len(result.Blockers) != 0 || result.UnresolvedFailureCount != 0 {
		t.Fatalf("recovered notification history remained a blocker: %#v", result)
	}
}

func TestClassifyJobHealthNotificationOutcomeSafetyKeepsDryRunNonDeliverySafe(t *testing.T) {
	now := time.Date(2026, 9, 21, 2, 0, 0, 0, time.UTC)
	result := classifyJobHealthNotificationOutcomeSafety([]models.ExtensionNotificationOutcome{{
		ID:                1,
		IdempotencyKey:    "job-health:dry-run",
		OutcomeAt:         now.Add(-time.Minute),
		PreparationStatus: "success",
		DeliveryStatus:    "dry_run",
		SenderCalled:      false,
	}}, now)
	if len(result.Blockers) != 0 {
		t.Fatalf("dry-run outcome blocked cutover: %#v", result)
	}
}

func TestClassifyJobHealthNotificationOutcomeSafetyTreatsTerminalDeliveryFailureAsHistorical(t *testing.T) {
	now := time.Date(2026, 9, 21, 2, 0, 0, 0, time.UTC)
	result := classifyJobHealthNotificationOutcomeSafety([]models.ExtensionNotificationOutcome{{
		ID:             1,
		IdempotencyKey: "job-health:failed",
		OutcomeAt:      now.Add(-time.Minute),
		SenderCalled:   true,
		DeliveryStatus: "failed",
	}}, now)
	if result.TerminalFailureCount != 1 || len(result.TerminalFailureKeys) != 1 || len(result.Blockers) != 0 {
		t.Fatalf("terminal sender failure remained a cutover blocker: %#v", result)
	}
}

func TestClassifyJobHealthNotificationOutcomeSafetyTreatsExpiredRetryAsTerminal(t *testing.T) {
	now := time.Date(2026, 9, 21, 2, 0, 0, 0, time.UTC)
	retryAt := now.Add(-time.Minute)
	result := classifyJobHealthNotificationOutcomeSafety([]models.ExtensionNotificationOutcome{{
		ID:             1,
		IdempotencyKey: "job-health:expired-retry",
		OutcomeAt:      now.Add(-2 * time.Minute),
		SenderCalled:   true,
		DeliveryStatus: "failed",
		NextRetryAt:    &retryAt,
	}}, now)
	if result.PendingRetryCount != 0 || result.TerminalFailureCount != 1 || len(result.Blockers) != 0 {
		t.Fatalf("expired retry was incorrectly treated as active: %#v", result)
	}
}

func TestClassifyJobHealthNotificationOutcomeSafetyBlocksPendingRetry(t *testing.T) {
	now := time.Date(2026, 9, 21, 2, 0, 0, 0, time.UTC)
	retryAt := now.Add(time.Minute)
	result := classifyJobHealthNotificationOutcomeSafety([]models.ExtensionNotificationOutcome{{
		ID:             1,
		IdempotencyKey: "job-health:retry",
		OutcomeAt:      now.Add(-time.Minute),
		SenderCalled:   true,
		DeliveryStatus: "failed",
		NextRetryAt:    &retryAt,
	}}, now)
	if result.PendingRetryCount != 1 || len(result.Blockers) != 1 {
		t.Fatalf("pending retry was not blocked: %#v", result)
	}
}

func TestClassifyJobHealthNotificationOutcomeSafetyTreatsMissingStatusAsUnknown(t *testing.T) {
	now := time.Date(2026, 9, 21, 2, 0, 0, 0, time.UTC)
	result := classifyJobHealthNotificationOutcomeSafety([]models.ExtensionNotificationOutcome{{
		ID:             1,
		IdempotencyKey: "job-health:unknown",
		OutcomeAt:      now.Add(-time.Minute),
		SenderCalled:   true,
		DeliveryStatus: "",
	}}, now)
	if result.UnknownDeliveryResultCount != 1 || len(result.Blockers) != 1 {
		t.Fatalf("missing delivery status was not treated as unknown: %#v", result)
	}
}
