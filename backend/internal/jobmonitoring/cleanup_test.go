package jobmonitoring

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestParseCleanupPolicyUsesIndependentRetentions(t *testing.T) {
	policy := ParseCleanupPolicy(models.JSONB{
		"retention_seconds":                    3600,
		"current_retention_seconds":            1800,
		"unarchived_current_retention_seconds": 28800,
		"history_retention_seconds":            14400,
		"event_retention_seconds":              10800,
		"sample_retention_seconds":             7200,
		"node_sample_retention_seconds":        10800,
		"hourly_rollup_retention_seconds":      63072000,
	})

	if !policy.Enabled || policy.ArchiveRetention != time.Hour || policy.CurrentRetention != 30*time.Minute || policy.UnarchivedRetention != 8*time.Hour || policy.HistoryRetention != 4*time.Hour || policy.EventRetention != 3*time.Hour || policy.SampleRetention != 2*time.Hour || policy.NodeSampleRetention != 3*time.Hour || policy.HourlyRollupRetention != 2*365*24*time.Hour {
		t.Fatalf("unexpected policy: %#v", policy)
	}
}

func TestParseCleanupPolicyFallsBackThroughRetentionHierarchy(t *testing.T) {
	policy := ParseCleanupPolicy(models.JSONB{
		"retention_seconds":        float64(1800),
		"sample_retention_seconds": 0,
	})

	if policy.ArchiveRetention != 30*time.Minute || policy.CurrentRetention != 30*time.Minute || policy.UnarchivedRetention != 30*time.Minute || policy.HistoryRetention != 30*time.Minute || policy.EventRetention != 30*time.Minute || policy.SampleRetention != 30*time.Minute || policy.NodeSampleRetention != 30*time.Minute || policy.HourlyRollupRetention != 30*time.Minute {
		t.Fatalf("unexpected fallback policy: %#v", policy)
	}
}

func TestParseCleanupPolicyCanDisableCleanup(t *testing.T) {
	policy := ParseCleanupPolicy(models.JSONB{"cleanup_expired": false})
	if policy.Enabled {
		t.Fatal("expected cleanup to be disabled")
	}
}
