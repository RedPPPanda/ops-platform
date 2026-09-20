package main

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestDuplicateSuccessfulFingerprintsAcrossCycles(t *testing.T) {
	history := []models.ExtensionNotificationOutcome{
		{ID: 1, DeliveryStatus: "success", IdempotencyKey: "production:fingerprint"},
	}
	current := []models.ExtensionNotificationOutcome{
		{ID: 2, DeliveryStatus: "success", IdempotencyKey: "production:fingerprint"},
	}

	if got := duplicateSuccessfulFingerprints(current, append(history, current...)); got != 1 {
		t.Fatalf("duplicate count = %d, want 1", got)
	}
}

func TestFailedRetryWithSameFingerprintIsNotDuplicate(t *testing.T) {
	history := []models.ExtensionNotificationOutcome{
		{ID: 1, DeliveryStatus: "failed", IdempotencyKey: "production:fingerprint"},
	}
	current := []models.ExtensionNotificationOutcome{
		{ID: 2, DeliveryStatus: "success", IdempotencyKey: "production:fingerprint"},
	}

	if got := duplicateSuccessfulFingerprints(current, append(history, current...)); got != 0 {
		t.Fatalf("duplicate count = %d, want 0", got)
	}
}
