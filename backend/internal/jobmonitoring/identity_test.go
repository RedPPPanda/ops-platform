package jobmonitoring

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestCanonicalJobIdentityPrefersArrayDisplayID(t *testing.T) {
	identity := CanonicalJobIdentity("1184462", models.JSONB{
		"job_id": "1184462", "array_display_id": "1184371_4",
	})
	if identity.DisplayJobID != "1184371_4" {
		t.Fatalf("display job id = %q, want 1184371_4", identity.DisplayJobID)
	}
	if identity.InternalJobID != "1184462" {
		t.Fatalf("internal job id = %q, want 1184462", identity.InternalJobID)
	}
}

func TestCanonicalJobIdentityReconstructsArrayTaskWithoutMergingSiblings(t *testing.T) {
	first := CanonicalJobIdentity("1184400", models.JSONB{"array_job_id": "1184371", "array_task_id": "1"})
	second := CanonicalJobIdentity("1184462", models.JSONB{"array_job_id": "1184371", "array_task_id": "4"})
	if first.DisplayJobID != "1184371_1" || second.DisplayJobID != "1184371_4" {
		t.Fatalf("array identities = %q, %q", first.DisplayJobID, second.DisplayJobID)
	}
	if first.DisplayJobID == second.DisplayJobID {
		t.Fatal("different array tasks were merged")
	}
}
