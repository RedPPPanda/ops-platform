package api

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

type fakeNodeDetailMetricClient struct {
	mutex      sync.Mutex
	queries    []string
	observedAt *time.Time
	responses  map[string]PrometheusQueryResponse
	errors     map[string]error
}

func (client *fakeNodeDetailMetricClient) QueryAt(_ context.Context, _ models.DataSource, query string, observedAt *time.Time) (PrometheusQueryResponse, error) {
	client.mutex.Lock()
	defer client.mutex.Unlock()
	client.queries = append(client.queries, query)
	client.observedAt = observedAt
	return client.responses[query], client.errors[query]
}

func TestExecuteJobNodeDetailQueryPlanUsesInjectedClient(t *testing.T) {
	observedAt := time.Now().UTC()
	client := &fakeNodeDetailMetricClient{
		responses: map[string]PrometheusQueryResponse{"cpu_query": prometheusNodeDetailResponse("node-1", "5")},
		errors:    map[string]error{"failed_query": errors.New("query failed")},
	}
	plan := []jobNodeDetailQueryResult{
		{Query: JobMonitoringNodeDetailQuery{Key: "cpu"}, Rendered: "cpu_query"},
		{Query: JobMonitoringNodeDetailQuery{Key: "empty"}},
		{Query: JobMonitoringNodeDetailQuery{Key: "failed"}, Rendered: "failed_query"},
	}

	results := executeJobNodeDetailQueryPlan(context.Background(), client, models.DataSource{}, &observedAt, plan)

	if len(client.queries) != 2 {
		t.Fatalf("expected two executable queries, got %v", client.queries)
	}
	if client.observedAt == nil || !client.observedAt.Equal(observedAt) {
		t.Fatalf("observed_at was not passed to client: %#v", client.observedAt)
	}
	if results[0].Err != nil || len(results[0].Response.Data.Result) != 1 {
		t.Fatalf("successful result was not retained: %#v", results[0])
	}
	if results[2].Err == nil {
		t.Fatal("query error was not retained")
	}
}

func TestPrepareJobNodeDetailQueryPlanSkipsPrometheusForCompletePreferredCache(t *testing.T) {
	value := 8.0
	store := &fakeNodeDetailStore{variableSamples: []models.PlatformVariableSample{{
		NodeID:      uintPointer(7),
		ValueNumber: &value,
		ObservedAt:  time.Now().UTC(),
		Status:      "normal",
	}}}
	config := jobMetricConfig{}
	config.View.NodeDetail.Queries = []JobMonitoringNodeDetailQuery{{
		Key:              "cpu",
		Query:            "should_not_execute",
		CacheVariableKey: "node.cpu",
		CacheMode:        "prefer_cache",
	}}
	rows := []JobNodeDetailRow{{Name: "node-7", Node: models.Node{ID: 7, Hostname: "node-7"}, Values: map[string]JobNodeDetailValue{}}}

	plan := prepareJobNodeDetailQueryPlan(store, models.Cluster{ID: 3}, config, "123", rows, nil)

	if len(plan) != 1 || plan[0].Rendered != "" {
		t.Fatalf("complete preferred cache should skip Prometheus: %#v", plan)
	}
	if got := rows[0].Values["cpu"].Value; got == nil || *got != value {
		t.Fatalf("cached value was not projected before execution: %#v", got)
	}
}

func TestPrepareJobNodeDetailQueryPlanBypassesLatestCacheForHistoricalQuery(t *testing.T) {
	value := 8.0
	store := &fakeNodeDetailStore{variableSamples: []models.PlatformVariableSample{{
		NodeID: uintPointer(7), ValueNumber: &value, ObservedAt: time.Now().UTC(),
	}}}
	config := jobMetricConfig{RateWindow: "5m"}
	config.View.NodeDetail.Queries = []JobMonitoringNodeDetailQuery{{
		Key: "cpu", Query: "node_cpu{node=~\"$node_regex\"}", CacheVariableKey: "node.cpu", CacheMode: "prefer_cache",
	}}
	rows := []JobNodeDetailRow{{Name: "node-7", Node: models.Node{ID: 7, Hostname: "node-7"}, Values: map[string]JobNodeDetailValue{}}}
	observedAt := time.Now().UTC().Add(-time.Hour)

	plan := prepareJobNodeDetailQueryPlan(store, models.Cluster{ID: 3, Code: "cluster-a"}, config, "123", rows, &observedAt)

	if len(plan) != 1 || plan[0].Rendered == "" {
		t.Fatalf("historical query must execute Prometheus at observed_at: %#v", plan)
	}
	if len(rows[0].Values) != 0 {
		t.Fatalf("latest cache leaked into historical response: %#v", rows[0].Values)
	}
}

func TestApplyJobNodeDetailQueryResultsProjectsNumbersAndLabels(t *testing.T) {
	config := jobMetricConfig{}
	config.View.NodeDetail.NodeLabel = "node"
	rows := []JobNodeDetailRow{{Name: "node-1", Node: models.Node{Hostname: "node-1"}, Values: map[string]JobNodeDetailValue{}}}
	textResponse := prometheusNodeDetailResponse("node-1", "1")
	textResponse.Data.Result[0].Metric["program"] = "alpha"
	secondTextResponse := prometheusNodeDetailResponse("node-1", "1")
	secondTextResponse.Data.Result[0].Metric["program"] = "beta"
	results := []jobNodeDetailQueryResult{
		{Query: JobMonitoringNodeDetailQuery{Key: "cpu"}, Rendered: "cpu", Response: prometheusNodeDetailResponse("node-1", "12.5")},
		{Query: JobMonitoringNodeDetailQuery{Key: "programs", ValueLabel: "program"}, Rendered: "program_a", Response: textResponse},
		{Query: JobMonitoringNodeDetailQuery{Key: "programs", ValueLabel: "program"}, Rendered: "program_b", Response: secondTextResponse},
		{Query: JobMonitoringNodeDetailQuery{Key: "ignored"}, Rendered: "ignored", Err: errors.New("unavailable"), Response: prometheusNodeDetailResponse("node-1", "99")},
	}

	applyJobNodeDetailQueryResults(config, rows, results)

	if got := rows[0].Values["cpu"].Value; got == nil || *got != 12.5 {
		t.Fatalf("unexpected numeric projection: %#v", got)
	}
	if got := rows[0].Values["programs"].Text; got != "alpha, beta" {
		t.Fatalf("unexpected label projection: %q", got)
	}
	if _, exists := rows[0].Values["ignored"]; exists {
		t.Fatal("failed query should not be projected")
	}
}

func prometheusNodeDetailResponse(node string, value string) PrometheusQueryResponse {
	response := PrometheusQueryResponse{Status: "success"}
	response.Data.Result = []PrometheusQueryResult{{
		Metric: map[string]string{"node": node},
		Value:  []any{float64(1), value},
	}}
	return response
}
