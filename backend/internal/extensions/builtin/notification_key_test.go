package builtin

import (
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

func TestRetryAwareDedupKeyPrefersDurablePendingKey(t *testing.T) {
	retryAt := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	state := extensions.StateRecord{
		NextRetryAt: &retryAt,
		Data: models.JSONB{
			extensions.PendingNotificationIdempotencyKey: "original-attempt",
			"dedup_key": "observation-key",
		},
	}
	if got := retryAwareDedupKey(state, "new-key"); got != "original-attempt" {
		t.Fatalf("retry key = %q, want durable pending key", got)
	}
}

func TestRetryAwareDedupKeyUsesLegacyObservationDuringMigration(t *testing.T) {
	retryAt := time.Date(2026, 9, 15, 10, 0, 0, 0, time.UTC)
	state := extensions.StateRecord{
		NextRetryAt: &retryAt,
		Data:        models.JSONB{"dedup_key": "legacy-attempt"},
	}
	if got := retryAwareDedupKey(state, "new-key"); got != "legacy-attempt" {
		t.Fatalf("migration retry key = %q, want legacy observation key", got)
	}
}
