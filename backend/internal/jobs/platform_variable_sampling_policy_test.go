package jobs

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestPendingJobsPolicyEnablesLatestWithoutHistory(t *testing.T) {
	variable := models.PlatformVariable{
		ID:             7,
		Key:            "scheduler.pending_jobs",
		RefreshSeconds: 60,
		Config: models.JSONB{
			"sample_policy": models.JSONB{
				"cache_only":      true,
				"history_enabled": false,
				"latest_enabled":  true,
			},
		},
	}

	if !platformVariableLatestEnabled(variable) {
		t.Fatal("expected latest sampling to be enabled")
	}
	if platformVariableHistoryEnabled(variable) {
		t.Fatal("expected history sampling to remain disabled")
	}
	if !platformVariableSamplingEnabled(variable) {
		t.Fatal("expected the sampler to include the variable")
	}
	if got := platformVariableSampleIntervalSeconds(variable); got != 60 {
		t.Fatalf("sample interval = %d, want 60 seconds", got)
	}
	filtered := filterPlatformVariablesForSampling([]models.PlatformVariable{variable}, models.JSONB{})
	if len(filtered) != 1 || filtered[0].Key != variable.Key {
		t.Fatalf("latest-enabled variable was not selected by sampler: %#v", filtered)
	}
}
