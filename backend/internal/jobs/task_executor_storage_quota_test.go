package jobs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestCollectStorageQuotaSamplesUsesExplicitQuotaScope(t *testing.T) {
	tests := []struct {
		name          string
		scope         string
		fileset       string
		includeScope  bool
		wantScope     string
		wantFileset   string
		wantErrorPart string
	}{
		{name: "filesystem quota", scope: models.StorageQuotaScopeFilesystem, includeScope: true, wantScope: models.StorageQuotaScopeFilesystem, wantFileset: ""},
		{name: "fileset quota", scope: models.StorageQuotaScopeFileset, fileset: "home", includeScope: true, wantScope: models.StorageQuotaScopeFileset, wantFileset: "home"},
		{name: "legacy series without scope", includeScope: false, wantErrorPart: "quota_scope"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newStorageQuotaPrometheusTestServer(t, tt.scope, tt.fileset, tt.includeScope)
			defer server.Close()

			items, err := collectStorageQuotaSamples(context.Background(), models.DataSource{
				URL:            server.URL,
				TimeoutSeconds: 5,
			}, models.Cluster{ID: 25, Code: "hanhai25"}, models.JSONB{}, time.Date(2026, 9, 15, 3, 0, 0, 0, time.UTC))
			if tt.wantErrorPart != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErrorPart) {
					t.Fatalf("expected explicit scope validation error, got items=%#v err=%v", items, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(items) != 1 {
				t.Fatalf("collected items=%d, want one: %#v", len(items), items)
			}
			if items[0].QuotaScope != tt.wantScope || items[0].Fileset != tt.wantFileset {
				t.Fatalf("scope/fileset = %q/%q, want %q/%q", items[0].QuotaScope, items[0].Fileset, tt.wantScope, tt.wantFileset)
			}
			if items[0].BlockUsageRatio == nil || *items[0].BlockUsageRatio != 0.5 {
				t.Fatalf("unexpected block usage ratio: %#v", items[0].BlockUsageRatio)
			}
		})
	}
}

func newStorageQuotaPrometheusTestServer(t *testing.T, scope, fileset string, includeScope bool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		labels := map[string]string{
			"site":        "hanhai25",
			"filesystem":  "gpfsdev",
			"fileset":     fileset,
			"object_type": "user",
			"object_name": "alice",
			"object_id":   "1001",
		}
		if includeScope {
			labels["quota_scope"] = scope
		}
		value := "50"
		if strings.Contains(request.URL.Query().Get("query"), "block_limit") {
			value = "100"
		}
		response := prometheusQueryResponse{Status: "success"}
		response.Data.Result = []prometheusQueryResult{{Metric: labels, Value: []any{float64(time.Date(2026, 9, 15, 3, 0, 0, 0, time.UTC).Unix()), value}}}
		writer.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(writer).Encode(response); err != nil {
			t.Errorf("encode test response: %v", err)
		}
	}))
}
