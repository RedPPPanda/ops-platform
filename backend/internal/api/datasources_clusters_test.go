package api

import (
	"reflect"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestUniqueUintKeepsOnlyNonZeroUniqueIDs(t *testing.T) {
	got := uniqueUint([]uint{0, 2, 2, 5, 0, 5})
	want := []uint{2, 5}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected ids: want %#v, got %#v", want, got)
	}
}

func TestDataSourceClusterAddedDetectionUsesExistingBindings(t *testing.T) {
	existing := []models.DataSourceCluster{
		{DataSourceID: 1, ClusterID: 2},
		{DataSourceID: 1, ClusterID: 5},
	}
	added := addedDataSourceClusterIDs(existing, []uint{2, 5, 7, 7})
	if !reflect.DeepEqual(added, []uint{7}) {
		t.Fatalf("unexpected added cluster ids: %#v", added)
	}
}
