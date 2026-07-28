package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestHealthReportsUninitializedDependencies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	registerHealthRoutes(r, nil)

	response := httptest.NewRecorder()
	r.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}

	var body map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body["status"] != "degraded" {
		t.Fatalf("status = %v, want degraded", body["status"])
	}
	assertHealthDependencyStatus(t, body, "postgres", "not_initialized")
	assertHealthDependencyStatus(t, body, "redis", "not_initialized")
}

func assertHealthDependencyStatus(t *testing.T, body map[string]any, dependency string, want string) {
	t.Helper()
	value, ok := body[dependency].(map[string]any)
	if !ok {
		t.Fatalf("%s response = %#v", dependency, body[dependency])
	}
	if value["status"] != want {
		t.Fatalf("%s status = %v, want %s", dependency, value["status"], want)
	}
}
