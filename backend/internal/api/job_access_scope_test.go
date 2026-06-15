package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"ops-platform/backend/internal/database"

	"github.com/gin-gonic/gin"
)

func TestEnforceJobAccessScopeSelfIgnoresRequestedUser(t *testing.T) {
	withNilDatabase(t)
	c := testGinContext("GET", "/api/v1/jobs/archive/current?user=bob", "user", "alice")

	got, ok := enforceJobAccessScope(c, "job_read_archive_current", c.Query("user"))
	if !ok {
		t.Fatalf("expected self-scoped user to be allowed, response=%d", c.Writer.Status())
	}
	if got != "alice" {
		t.Fatalf("expected requested user to be forced to current user, got %q", got)
	}
}

func TestEnforceJobAccessScopeFullPermissionUsesRequestedUser(t *testing.T) {
	withNilDatabase(t)
	c := testGinContext("GET", "/api/v1/jobs/archive/current?user=bob", "operator", "ops")

	got, ok := enforceJobAccessScope(c, "job_read_archive_current", c.Query("user"))
	if !ok {
		t.Fatalf("expected operator to be allowed, response=%d", c.Writer.Status())
	}
	if got != "bob" {
		t.Fatalf("expected operator requested user to be preserved, got %q", got)
	}
}

func TestResolveJobAccessScopeDeniesRoleWithoutJobPermission(t *testing.T) {
	withNilDatabase(t)
	c := testGinContext("GET", "/api/v1/jobs/archive/current", "readonly", "viewer")

	if _, ok := resolveJobAccessScope(c, "job_read_archive_current"); ok {
		t.Fatal("expected readonly role without job permission to be denied")
	}
	if c.Writer.Status() != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", c.Writer.Status())
	}
}

func TestJobArchiveUserFilterSelfScopeForcesCurrentUser(t *testing.T) {
	c := testGinContext("GET", "/api/v1/jobs/archive/current?cluster_id=7&user=bob&partition=GPU", "user", "alice")

	username, exact := jobArchiveUserFilter(c, jobAccessScope{Username: "alice", SelfOnly: true})
	if username != "alice" || !exact {
		t.Fatalf("expected exact current-user filter, got username=%q exact=%v", username, exact)
	}
}

func TestJobArchiveUserFilterFullScopeUsesRequestedUser(t *testing.T) {
	c := testGinContext("GET", "/api/v1/jobs/archive/current?cluster_id=7&user=bob", "operator", "ops")

	username, exact := jobArchiveUserFilter(c, jobAccessScope{})
	if username != "bob" || exact {
		t.Fatalf("expected requested-user fuzzy filter, got username=%q exact=%v", username, exact)
	}
}

func TestJobArchiveUserFilterSelfScopeIgnoresEventRequestedUser(t *testing.T) {
	c := testGinContext("GET", "/api/v1/jobs/archive/events?user=bob", "user", "alice")

	username, exact := jobArchiveUserFilter(c, jobAccessScope{Username: "alice", SelfOnly: true})
	if username != "alice" || !exact {
		t.Fatalf("expected exact current-user filter, got username=%q exact=%v", username, exact)
	}
}

func testGinContext(method string, target string, role string, username string) *gin.Context {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, target, nil)
	c.Set("role", role)
	c.Set("username", username)
	return c
}

func withNilDatabase(t *testing.T) {
	t.Helper()
	previous := database.DB
	database.DB = nil
	t.Cleanup(func() {
		database.DB = previous
	})
}
