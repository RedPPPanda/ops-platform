package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestMonitoringRangeBucketTimeAnchorsAtRequestedStart(t *testing.T) {
	start := time.Date(2026, 9, 9, 11, 2, 0, 0, time.UTC)
	observed := start.Add(7*time.Minute + 12*time.Second)
	got := monitoringRangeBucketTime(observed, start, 5*time.Minute)
	want := start.Add(5 * time.Minute)
	if !got.Equal(want) {
		t.Fatalf("bucket = %s, want %s", got, want)
	}
}

func TestPlatformVariableFreshnessUsesPersistedCadence(t *testing.T) {
	variable := models.PlatformVariable{RefreshSeconds: 60, Config: models.JSONB{
		"sample_policy": map[string]any{"history_interval_seconds": float64(300)},
	}}
	if got, want := platformVariableFreshness(variable, "history"), 15*time.Minute; got != want {
		t.Fatalf("freshness = %s, want %s", got, want)
	}
}
