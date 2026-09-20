package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestQueryPrometheusAtAddsTimeParameter(t *testing.T) {
	var gotQuery string
	var gotTime string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query().Get("query")
		gotTime = r.URL.Query().Get("time")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
	}))
	defer server.Close()

	at := time.Date(2026, 7, 14, 9, 28, 50, 123456789, time.FixedZone("CST", 8*60*60))
	_, err := queryPrometheusAt(context.Background(), models.DataSource{
		URL:            server.URL,
		TimeoutSeconds: 5,
	}, `sum(rate(metric[5m]))`, &at)
	if err != nil {
		t.Fatalf("queryPrometheusAt returned error: %v", err)
	}
	if gotQuery != `sum(rate(metric[5m]))` {
		t.Fatalf("query = %q, want original query", gotQuery)
	}
	if gotTime != at.Format(time.RFC3339Nano) {
		t.Fatalf("time = %q, want %q", gotTime, at.Format(time.RFC3339Nano))
	}
}
