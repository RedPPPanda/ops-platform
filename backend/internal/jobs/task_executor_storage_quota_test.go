package jobs

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestStorageQuotaSampleForMetricAcceptsUserLabelFallback(t *testing.T) {
	row := storageQuotaSampleForMetric(map[string]*models.StorageQuotaSample{}, models.Cluster{ID: 7}, prometheusQueryResult{
		Metric: map[string]string{
			"filesystem":  "gpfsdev",
			"quota_scope": "fileset",
			"fileset":     "home",
			"object_type": "user",
			"user":        "alice",
			"uid":         "1001",
		},
	}, time.Unix(100, 0))
	if row.ObjectName != "alice" || row.ObjectID != "1001" || row.QuotaScope != models.StorageQuotaScopeFileset {
		t.Fatalf("expected user/uid labels to form the quota identity, got %#v", row)
	}
}

func TestStorageQuotaSampleForMetricFillsScopeFromLaterSeries(t *testing.T) {
	rows := map[string]*models.StorageQuotaSample{}
	cluster := models.Cluster{ID: 7}
	collectedAt := time.Unix(100, 0)
	row := storageQuotaSampleForMetric(rows, cluster, prometheusQueryResult{Metric: map[string]string{
		"filesystem": "gpfsdev", "fileset": "", "object_type": "user", "object_name": "alice",
	}}, collectedAt)
	if row.QuotaScope != "" {
		t.Fatalf("scope must not be inferred from an empty fileset: got %q", row.QuotaScope)
	}
	got := storageQuotaSampleForMetric(rows, cluster, prometheusQueryResult{Metric: map[string]string{
		"filesystem": "gpfsdev", "fileset": "", "quota_scope": "filesystem", "object_type": "user", "object_name": "alice",
	}}, collectedAt)
	if got != row || got.QuotaScope != models.StorageQuotaScopeFilesystem {
		t.Fatalf("later explicit scope label should fill the existing row: row=%#v got=%#v", row, got)
	}
}

func TestStorageQuotaSampleForMetricDoesNotInferScopeFromFileset(t *testing.T) {
	row := storageQuotaSampleForMetric(map[string]*models.StorageQuotaSample{}, models.Cluster{ID: 7}, prometheusQueryResult{Metric: map[string]string{
		"filesystem": "gpfsdev", "fileset": "home", "object_type": "user", "object_name": "alice",
	}}, time.Unix(100, 0))
	if row.QuotaScope != "" {
		t.Fatalf("missing source scope must stay unknown, got %q", row.QuotaScope)
	}
}

func TestCollectStorageQuotaSamplesKeepsExplicitScopeAcrossMetricSeries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		metric := map[string]string{
			"filesystem": "gpfsdev", "fileset": "", "object_type": "user", "object_name": "alice",
		}
		if r.URL.Query().Get("query") == "cluster_ext_gpfs_api_quota_info{site=\"hanhai25\"}" {
			metric["quota_scope"] = models.StorageQuotaScopeFilesystem
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "success",
			"data": map[string]any{
				"result": []any{map[string]any{
					"metric": metric,
					"value":  []any{float64(1), "1"},
				}},
			},
		})
	}))
	defer server.Close()

	rows, err := collectStorageQuotaSamples(context.Background(), models.DataSource{URL: server.URL, TimeoutSeconds: 5}, models.Cluster{ID: 7, Code: "hanhai25"}, nil, time.Unix(100, 0))
	if err != nil {
		t.Fatalf("collect quota samples: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected one aggregated quota row, got %d", len(rows))
	}
	if rows[0].QuotaScope != models.StorageQuotaScopeFilesystem {
		t.Fatalf("explicit info-series scope was not retained across metric queries: %#v", rows[0])
	}
}
