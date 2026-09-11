package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

type recordingPrometheusClient struct {
	queries        []string
	queryResponses []jobmonitoring.PrometheusResponse
	err            error
}

func (client *recordingPrometheusClient) Query(_ context.Context, _ models.DataSource, query string) (jobmonitoring.PrometheusResponse, error) {
	client.queries = append(client.queries, query)
	if client.err != nil {
		return jobmonitoring.PrometheusResponse{}, client.err
	}
	if len(client.queryResponses) == 0 {
		return jobmonitoring.PrometheusResponse{}, nil
	}
	response := client.queryResponses[0]
	client.queryResponses = client.queryResponses[1:]
	return response, nil
}

func (*recordingPrometheusClient) QueryRange(context.Context, models.DataSource, string, string, string, string) (jobmonitoring.PrometheusResponse, error) {
	return jobmonitoring.PrometheusResponse{}, nil
}

func TestAccountingCurrentUpdatesPreservesMergedValues(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	current := models.JobCurrent{
		ID:     7,
		Labels: models.JSONB{"source": "live"},
		Values: models.JSONB{"cpu": 60.0, "existing": true},
	}
	history := models.JobHistory{
		FinalState:    "COMPLETED",
		Health:        "normal",
		User:          "alice",
		EndObservedAt: now,
		LastSeenAt:    now,
		Labels:        models.JSONB{"accounting": "slurm"},
		Values:        models.JSONB{"allocated_cpu": 8.0, "elapsed_seconds": 120.0},
	}

	updates := accountingCurrentUpdates(current, history)
	values := updates["values"].(models.JSONB)
	labels := updates["labels"].(models.JSONB)
	if values["existing"] != true || values["allocated_cpu"] != 8.0 || labels["source"] != "live" || labels["accounting"] != "slurm" {
		t.Fatalf("unexpected merged accounting update: values=%#v labels=%#v", values, labels)
	}
	if updates["state"] != "COMPLETED" || updates["active"] != false || updates["terminal"] != true {
		t.Fatalf("unexpected terminal update: %#v", updates)
	}
	if pointer, ok := updates["allocated_cpu"].(*float64); !ok || *pointer != 8 {
		t.Fatalf("allocated_cpu update = %#v", updates["allocated_cpu"])
	}
}

func TestAccountingHistoryFromPreloadedStatePreservesExistingFields(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	existing := models.JobHistory{
		ClusterID:       1,
		JobID:           "42",
		User:            "alice",
		JobName:         "training",
		FinalState:      "COMPLETED",
		FirstObservedAt: now.Add(-time.Hour),
		EndObservedAt:   now,
		LastSeenAt:      now,
		Health:          "normal",
		Labels:          models.JSONB{"state": "COMPLETED", "user": "alice"},
		Values:          models.JSONB{"accounting.source": "cluster_ext_slurm_acct", "accounting.final_state": "COMPLETED", "accounting.exit_code": "", "accounting.reason": ""},
	}
	record := &jobAccountingRecord{
		JobID:      "42",
		Labels:     map[string]string{"state": "COMPLETED", "user": "alice"},
		Values:     models.JSONB{"accounting.info": 1.0},
		ObservedAt: now,
	}
	history, _, hasCurrent := accountingHistoryFromState(jobmonitoring.AccountingState{History: &existing}, 1, record, "COMPLETED")
	if hasCurrent || history.User != "alice" || history.JobName != "training" || !history.EndObservedAt.Equal(now) {
		t.Fatalf("unexpected history from preloaded state: %#v", history)
	}
}

func TestQueryAccountingInfoFallsBackAcrossSelectorLabels(t *testing.T) {
	withResult := jobmonitoring.PrometheusResponse{}
	withResult.Data.Result = []jobmonitoring.PrometheusResult{{Metric: map[string]string{"job_id": "42"}}}
	client := &recordingPrometheusClient{queryResponses: []jobmonitoring.PrometheusResponse{{}, withResult}}

	response, label, err := queryAccountingInfo(client, context.Background(), models.DataSource{}, "alpha", "acct_info", "acct_end", []string{"site", "cluster"}, 0, nil)
	if err != nil {
		t.Fatalf("queryAccountingInfo() error = %v", err)
	}
	if label != "cluster" || len(response.Data.Result) != 1 {
		t.Fatalf("queryAccountingInfo() label=%q response=%#v", label, response)
	}
	if len(client.queries) != 2 || client.queries[0] != `acct_info{site="alpha"}` || client.queries[1] != `acct_info{cluster="alpha"}` {
		t.Fatalf("queries = %#v", client.queries)
	}
}

func TestQueryAccountingInfoPropagatesClientError(t *testing.T) {
	wantErr := errors.New("prometheus unavailable")
	client := &recordingPrometheusClient{err: wantErr}
	_, _, err := queryAccountingInfo(client, context.Background(), models.DataSource{}, "alpha", "acct_info", "acct_end", []string{"site"}, 0, nil)
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
}

func TestAccountingSourceHasSeriesUsesSmallCountProbe(t *testing.T) {
	response := jobmonitoring.PrometheusResponse{}
	response.Data.Result = []jobmonitoring.PrometheusResult{{}}
	client := &recordingPrometheusClient{queryResponses: []jobmonitoring.PrometheusResponse{{}, response}}
	available, err := accountingSourceHasSeries(client, context.Background(), models.DataSource{}, "alpha", "acct_info", []string{"site", "cluster"})
	if err != nil || !available {
		t.Fatalf("available=%v err=%v", available, err)
	}
	want := []string{`count(acct_info{site="alpha"})`, `count(acct_info{cluster="alpha"})`}
	if len(client.queries) != len(want) || client.queries[0] != want[0] || client.queries[1] != want[1] {
		t.Fatalf("queries=%#v want=%#v", client.queries, want)
	}
}

func TestAccountingLookbackQueryRecoversStaleSeries(t *testing.T) {
	got := accountingLookbackQuery("acct_info", "acct_end", "site", "alpha", 7200, nil)
	want := `last_over_time(acct_info{site="alpha"}[7200s]) and on(job_id) (last_over_time(acct_end{site="alpha"}[7200s]) >= time()-7200)`
	if got != want {
		t.Fatalf("accountingLookbackQuery() = %q, want %q", got, want)
	}
	if got := accountingLookbackQuery("acct_info", "acct_end", "site", "alpha", 0, nil); got != `acct_info{site="alpha"}` {
		t.Fatalf("legacy accounting query = %q", got)
	}
}

func TestAccountingLookbackQuerySupportsHistoricalEvaluation(t *testing.T) {
	evaluationAt := time.Unix(20000, 0).UTC()
	got := accountingLookbackQuery("acct_info", "acct_end", "site", "alpha", 7200, &evaluationAt)
	want := `last_over_time(acct_info{site="alpha"}[7200s] @ 20000) and on(job_id) (last_over_time(acct_end{site="alpha"}[7200s] @ 20000) >= 12800)`
	if got != want {
		t.Fatalf("historical accounting query = %q, want %q", got, want)
	}
}

func TestRetryableAccountingWindowError(t *testing.T) {
	for _, err := range []error{
		context.DeadlineExceeded,
		errors.New("query timed out in expression evaluation"),
		errors.New("request timeout"),
	} {
		if !retryableAccountingWindowError(err) {
			t.Fatalf("retryableAccountingWindowError(%q) = false", err)
		}
	}
	if retryableAccountingWindowError(errors.New("prometheus unavailable")) {
		t.Fatal("non-timeout error must not trigger progressively smaller historical queries")
	}
}
