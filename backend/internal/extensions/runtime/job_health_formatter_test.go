package runtime

import (
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

func TestPureLegacyJobCurrentFromFindingUsesSnapshotContext(t *testing.T) {
	finding := extensions.Finding{
		Identity: extensions.FindingIdentity{
			ClusterID:  3,
			ObjectKey:  "261725",
			SubjectKey: "alice",
		},
		ObservedAt: time.Date(2026, 9, 30, 3, 0, 0, 0, time.UTC),
		Evidence: models.JSONB{
			"legacy_reference_source": "current_observations",
			"cluster_code":            "hanhai25",
			"display_job_id":          "261725",
			"user":                    "alice",
			"job_name":                "train",
			"partition":               "compute",
			"state":                   "RUNNING",
		},
	}

	job, ok := pureLegacyJobCurrentFromFinding(finding)
	if !ok {
		t.Fatal("pure legacy finding should provide a read-only notification context")
	}
	if job.ClusterID != 3 || job.JobID != "261725" || job.User != "alice" || job.Cluster.Code != "hanhai25" || !job.Active || job.Terminal {
		t.Fatalf("unexpected snapshot context: %#v", job)
	}
}

func TestPureLegacyJobCurrentFromFindingRejectsOrdinaryFinding(t *testing.T) {
	_, ok := pureLegacyJobCurrentFromFinding(extensions.Finding{Evidence: models.JSONB{"job_id": "261725"}})
	if ok {
		t.Fatal("ordinary finding must not use the pure-legacy fallback")
	}
}
