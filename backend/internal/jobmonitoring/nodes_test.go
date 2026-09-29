package jobmonitoring

import (
	"reflect"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestNodeRolesNormalizesAndSkipsIncompleteNodes(t *testing.T) {
	nodes := []models.Node{
		{Hostname: " node01 ", Role: " compute "},
		{Hostname: "node02", Role: "gpu"},
		{Hostname: "node03", Role: ""},
		{Hostname: "", Role: "login"},
	}
	want := map[string]string{"node01": "compute", "node02": "gpu"}
	if got := NodeRoles(nodes); !reflect.DeepEqual(got, want) {
		t.Fatalf("NodeRoles() = %#v, want %#v", got, want)
	}
}
