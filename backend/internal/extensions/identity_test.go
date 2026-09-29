package extensions

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestNewObjectIdentityUsesDeclaredFieldsAndStableOrdering(t *testing.T) {
	descriptor := ObjectDescriptor{
		Key: "slurm_job", DisplayName: "Slurm job", IdentityFields: []string{"cluster_id", "job_id"},
	}
	first, err := NewObjectIdentity(descriptor, models.JSONB{"cluster_id": uint(25), "job_id": "123", "user": "alice"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := NewObjectIdentity(descriptor, models.JSONB{"user": "different", "job_id": "123", "cluster_id": float64(25)})
	if err != nil {
		t.Fatal(err)
	}
	if first.Key != second.Key {
		t.Fatalf("identity changed because of map order/type representation: %q != %q", first.Key, second.Key)
	}
	third, err := NewObjectIdentity(descriptor, models.JSONB{"cluster_id": uint(26), "job_id": "123"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Key == third.Key {
		t.Fatal("different declared identity fields must produce different keys")
	}
}

func TestNewObjectIdentityRequiresEveryDeclaredField(t *testing.T) {
	_, err := NewObjectIdentity(ObjectDescriptor{
		Key: "gpfs_user_quota", DisplayName: "GPFS quota", IdentityFields: []string{"cluster_id", "filesystem", "fileset", "user"},
	}, models.JSONB{"cluster_id": 25, "filesystem": "gpfs", "fileset": "home"})
	if err == nil {
		t.Fatal("expected missing declared identity field to be rejected")
	}
}
