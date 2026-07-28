package jobmonitoring

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestParseCleanupPolicyUsesIndependentRetentions(t *testing.T) {
	policy := ParseCleanupPolicy(models.JSONB{
		"retention_seconds":             3600,
		"sample_retention_seconds":      7200,
		"node_sample_retention_seconds": 10800,
	})

	if !policy.Enabled || policy.ArchiveRetention != time.Hour || policy.SampleRetention != 2*time.Hour || policy.NodeSampleRetention != 3*time.Hour {
		t.Fatalf("unexpected policy: %#v", policy)
	}
}

func TestParseCleanupPolicyFallsBackThroughRetentionHierarchy(t *testing.T) {
	policy := ParseCleanupPolicy(models.JSONB{
		"retention_seconds":        float64(1800),
		"sample_retention_seconds": 0,
	})

	if policy.ArchiveRetention != 30*time.Minute || policy.SampleRetention != 30*time.Minute || policy.NodeSampleRetention != 30*time.Minute {
		t.Fatalf("unexpected fallback policy: %#v", policy)
	}
}

func TestParseCleanupPolicyCanDisableCleanup(t *testing.T) {
	policy := ParseCleanupPolicy(models.JSONB{"cleanup_expired": false})
	if policy.Enabled {
		t.Fatal("expected cleanup to be disabled")
	}
}
