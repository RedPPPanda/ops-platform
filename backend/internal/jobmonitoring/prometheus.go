package jobmonitoring

import (
	"context"

	"ops-platform/backend/internal/models"
)

type PrometheusResponse struct {
	Status string `json:"status"`
	Data   struct {
		ResultType string             `json:"resultType"`
		Result     []PrometheusResult `json:"result"`
	} `json:"data"`
	Error string `json:"error"`
}

type PrometheusResult struct {
	Metric map[string]string `json:"metric"`
	Value  []any             `json:"value"`
	Values [][]any           `json:"values"`
}

type PrometheusClient interface {
	Query(context.Context, models.DataSource, string) (PrometheusResponse, error)
	QueryRange(context.Context, models.DataSource, string, string, string, string) (PrometheusResponse, error)
}
