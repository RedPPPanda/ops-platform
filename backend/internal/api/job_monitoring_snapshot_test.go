package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

func TestValidateJobMonitoringArchiveSourceRequiresFreshCompleteSnapshot(t *testing.T) {
	now := time.Date(2026, 10, 13, 9, 0, 0, 0, time.UTC)
	rows := func(status string, stateValues map[string]string) jobmonitoring.PrometheusResponse {
		response := jobmonitoring.PrometheusResponse{Status: status}
		for state, value := range stateValues {
			response.Data.Result = append(response.Data.Result, jobmonitoring.PrometheusResult{
				Metric: map[string]string{"state": state},
				Value:  []any{float64(now.Unix()), value},
			})
		}
		return response
	}
	goodResponses := func() []jobmonitoring.PrometheusResponse {
		return []jobmonitoring.PrometheusResponse{
			rows("success", map[string]string{"running": "284", "pending": "135"}),
			rows("success", map[string]string{"running": "289", "pending": "135"}),
			rows("success", map[string]string{"running": "90", "pending": "90"}),
			rows("success", map[string]string{"running": "300", "pending": "300"}),
		}
	}

	tests := []struct {
		name      string
		responses []jobmonitoring.PrometheusResponse
		err       error
		wantErr   bool
	}{
		{name: "fresh counts within observed tolerance", responses: goodResponses()},
		{
			name: "aggregate state missing",
			responses: []jobmonitoring.PrometheusResponse{
				rows("success", map[string]string{"running": "284"}),
			},
			wantErr: true,
		},
		{
			name: "per-job count materially incomplete",
			responses: []jobmonitoring.PrometheusResponse{
				rows("success", map[string]string{"running": "284", "pending": "135"}),
				rows("success", map[string]string{"running": "100", "pending": "135"}),
			},
			wantErr: true,
		},
		{
			name: "array summary identities may make per-job count exceed task aggregate",
			responses: []jobmonitoring.PrometheusResponse{
				rows("success", map[string]string{"running": "271", "pending": "36"}),
				rows("success", map[string]string{"running": "286", "pending": "46"}),
				rows("success", map[string]string{"running": "90", "pending": "90"}),
				rows("success", map[string]string{"running": "300", "pending": "300"}),
			},
		},
		{
			name:      "per-job source within observed five-minute refresh cadence",
			responses: goodResponses(),
		},
		{
			name: "stale aggregate source beyond one refresh plus jitter",
			responses: func() []jobmonitoring.PrometheusResponse {
				responses := goodResponses()
				responses[2] = rows("success", map[string]string{"running": "361", "pending": "361"})
				return responses
			}(),
			wantErr: true,
		},
		{
			name: "stale per-job source beyond one refresh plus jitter",
			responses: func() []jobmonitoring.PrometheusResponse {
				responses := goodResponses()
				responses[3] = rows("success", map[string]string{"running": "361", "pending": "361"})
				return responses
			}(),
			wantErr: true,
		},
		{name: "Prometheus query error", err: errors.New("query failed"), wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := &recordingPrometheusClient{queryResponses: test.responses, err: test.err}
			err := validateJobMonitoringArchiveSource(context.Background(), client, models.DataSource{}, "hanhai25", now)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateJobMonitoringArchiveSource() error = %v, wantErr %t", err, test.wantErr)
			}
			if !test.wantErr && len(client.queries) != 4 {
				t.Fatalf("health/count query calls = %d, want 4", len(client.queries))
			}
			if !test.wantErr {
				querySet := strings.Join(client.queries, "\n")
				for _, required := range []string{`site="hanhai25"`, "cluster_ext_slurm_jobs", "cluster_ext_slurm_job_info", "timestamp("} {
					if !strings.Contains(querySet, required) {
						t.Fatalf("queries do not contain %q: %s", required, querySet)
					}
				}
			}
		})
	}
}

func TestValidateJobMonitoringArchiveSourceRequiresEvaluationTime(t *testing.T) {
	client := &recordingPrometheusClient{}
	if err := validateJobMonitoringArchiveSource(context.Background(), client, models.DataSource{}, "hanhai25", time.Time{}); err == nil {
		t.Fatal("expected missing evaluation time to fail closed")
	}
	if len(client.queries) != 0 {
		t.Fatalf("queries issued without evaluation time: %d", len(client.queries))
	}
}
