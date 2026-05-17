package services

import "testing"

func TestPermissionMatches(t *testing.T) {
	tests := []struct {
		name       string
		grant      string
		permission string
		want       bool
	}{
		{name: "exact", grant: "user_read_list", permission: "user_read_list", want: true},
		{name: "resource action wildcard", grant: "user_read_*", permission: "user_read_detail", want: true},
		{name: "resource wildcard", grant: "user_*", permission: "user_delete_item", want: true},
		{name: "all keyword", grant: "ALL", permission: "audit_read_log", want: true},
		{name: "star", grant: "*", permission: "audit_read_log", want: true},
		{name: "different resource", grant: "user_read_*", permission: "audit_read_log", want: false},
		{name: "different action", grant: "user_read_*", permission: "user_write_item", want: false},
		{name: "empty grant", grant: "", permission: "user_read_list", want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := PermissionMatches(tt.grant, tt.permission)
			if got != tt.want {
				t.Fatalf("PermissionMatches(%q, %q) = %v, want %v", tt.grant, tt.permission, got, tt.want)
			}
		})
	}
}
