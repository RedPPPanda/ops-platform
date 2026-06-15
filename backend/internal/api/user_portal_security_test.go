package api

import (
	"strings"
	"testing"

	"ops-platform/backend/internal/cache"
)

func TestUserMessageRecipientScopeRestrictsSelfMessages(t *testing.T) {
	recipientID, scoped := userMessageRecipientScope(42, false)
	if !scoped || recipientID != 42 {
		t.Fatalf("expected self message query to be scoped to recipient 42, got id=%d scoped=%v", recipientID, scoped)
	}
}

func TestUserMessageRecipientScopeLeavesGlobalMessagesUnscoped(t *testing.T) {
	recipientID, scoped := userMessageRecipientScope(42, true)
	if scoped || recipientID != 0 {
		t.Fatalf("expected global message query to be unscoped, got id=%d scoped=%v", recipientID, scoped)
	}
}

func TestCurrentUserIDAcceptsNumericTypes(t *testing.T) {
	tests := []struct {
		name  string
		value any
		want  uint
		ok    bool
	}{
		{name: "uint", value: uint(7), want: 7, ok: true},
		{name: "int", value: int(8), want: 8, ok: true},
		{name: "int64", value: int64(9), want: 9, ok: true},
		{name: "zero", value: uint(0), want: 0, ok: false},
		{name: "string rejected", value: "7", want: 0, ok: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := testGinContext("GET", "/api/v1/messages/my", "user", "alice")
			c.Set("user_id", tt.value)
			got, ok := currentUserID(c)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("currentUserID() = %d,%v want %d,%v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestUserStorageQuotaCacheKeyIncludesUsernameAndCluster(t *testing.T) {
	alice := cache.UserStorageQuotaKey("alice", 7)
	bob := cache.UserStorageQuotaKey("bob", 7)
	allClusters := cache.UserStorageQuotaKey("alice", 0)
	if alice == bob {
		t.Fatalf("expected quota cache keys to differ by username, got %q", alice)
	}
	if alice == allClusters {
		t.Fatalf("expected quota cache keys to differ by cluster scope, got %q", alice)
	}
	if !strings.Contains(alice, "alice") || !strings.HasSuffix(alice, ":7") {
		t.Fatalf("unexpected user quota cache key format: %q", alice)
	}
}

func TestRequestBoolOnlyEnablesExplicitTruthValues(t *testing.T) {
	for _, value := range []string{"1", "true", "yes", "y", "on", " TRUE "} {
		if !requestBool(value) {
			t.Fatalf("expected %q to be true", value)
		}
	}
	for _, value := range []string{"", "0", "false", "no", "off", "random"} {
		if requestBool(value) {
			t.Fatalf("expected %q to be false", value)
		}
	}
}
