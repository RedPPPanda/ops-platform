package api

import (
	"context"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

type jobMonitoringPrometheusClient struct{}

func (jobMonitoringPrometheusClient) Query(ctx context.Context, dataSource models.DataSource, query string) (jobmonitoring.PrometheusResponse, error) {
	return queryPrometheus(ctx, dataSource, query)
}

func (jobMonitoringPrometheusClient) QueryRange(ctx context.Context, dataSource models.DataSource, query, start, end, step string) (jobmonitoring.PrometheusResponse, error) {
	return queryPrometheusRange(ctx, dataSource, query, start, end, step)
}

// fixedTimeJobMonitoringPrometheusClient evaluates every instant query in one
// collection pass at the same Prometheus timestamp. Without this contract a
// short-lived job can appear in the identity query and disappear before the
// resource queries complete, producing a partial current snapshot.
type fixedTimeJobMonitoringPrometheusClient struct {
	at time.Time
}

func newFixedTimeJobMonitoringPrometheusClient(at time.Time) fixedTimeJobMonitoringPrometheusClient {
	return fixedTimeJobMonitoringPrometheusClient{at: at}
}

func (client fixedTimeJobMonitoringPrometheusClient) Query(ctx context.Context, dataSource models.DataSource, query string) (jobmonitoring.PrometheusResponse, error) {
	return queryPrometheusAt(ctx, dataSource, query, &client.at)
}

func (client fixedTimeJobMonitoringPrometheusClient) QueryRange(ctx context.Context, dataSource models.DataSource, query, start, end, step string) (jobmonitoring.PrometheusResponse, error) {
	return queryPrometheusRange(ctx, dataSource, query, start, end, step)
}
