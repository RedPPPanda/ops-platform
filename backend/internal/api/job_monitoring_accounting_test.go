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

func TestQueryAccountingInfoFallsBackAcrossSelectorLabels(t *testing.T) {
	withResult := jobmonitoring.PrometheusResponse{}
	withResult.Data.Result = []jobmonitoring.PrometheusResult{{Metric: map[string]string{"job_id": "42"}}}
	client := &recordingPrometheusClient{queryResponses: []jobmonitoring.PrometheusResponse{{}, withResult}}

	response, label, err := queryAccountingInfo(client, context.Background(), models.DataSource{}, "alpha", "acct_info", []string{"site", "cluster"})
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
	_, _, err := queryAccountingInfo(client, context.Background(), models.DataSource{}, "alpha", "acct_info", []string{"site"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
}
