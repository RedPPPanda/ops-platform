package api

import (
	"context"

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
