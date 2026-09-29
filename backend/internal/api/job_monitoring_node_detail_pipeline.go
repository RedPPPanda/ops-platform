package api

import (
	"context"
	"strings"
	"sync"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

type jobNodeDetailMetricClient interface {
	QueryAt(context.Context, models.DataSource, string, *time.Time) (PrometheusQueryResponse, error)
}

type jobNodeDetailPrometheusClient struct{}

func (jobNodeDetailPrometheusClient) QueryAt(ctx context.Context, dataSource models.DataSource, query string, observedAt *time.Time) (PrometheusQueryResponse, error) {
	return queryPrometheusAt(ctx, dataSource, query, observedAt)
}

type jobNodeDetailQueryResult struct {
	Query    JobMonitoringNodeDetailQuery
	Rendered string
	Response PrometheusQueryResponse
	Err      error
}

func fillJobNodeDetailValues(ctx context.Context, store jobmonitoring.NodeDetailStore, client jobNodeDetailMetricClient, dataSource models.DataSource, cluster models.Cluster, config jobMetricConfig, jobID string, rows []JobNodeDetailRow, observedAt *time.Time) {
	plan := prepareJobNodeDetailQueryPlan(store, cluster, config, jobID, rows, observedAt)
	results := executeJobNodeDetailQueryPlan(ctx, client, dataSource, observedAt, plan)
	applyJobNodeDetailQueryResults(config, rows, results)
}

func prepareJobNodeDetailQueryPlan(store jobmonitoring.NodeDetailStore, cluster models.Cluster, config jobMetricConfig, jobID string, rows []JobNodeDetailRow, observedAt *time.Time) []jobNodeDetailQueryResult {
	plan := make([]jobNodeDetailQueryResult, len(config.View.NodeDetail.Queries))
	for index, query := range config.View.NodeDetail.Queries {
		plan[index].Query = query
		if observedAt == nil && fillJobNodeDetailCachedValues(store, cluster.ID, query, rows, config.View.NodeRelation) && jobNodeDetailQueryCacheMode(query) == "prefer_cache" {
			continue
		}
		plan[index].Rendered = renderJobNodeDetailQuery(query.Query, cluster.Code, config, jobID, rows)
	}
	return plan
}

func executeJobNodeDetailQueryPlan(ctx context.Context, client jobNodeDetailMetricClient, dataSource models.DataSource, observedAt *time.Time, plan []jobNodeDetailQueryResult) []jobNodeDetailQueryResult {
	results := append([]jobNodeDetailQueryResult(nil), plan...)
	var wait sync.WaitGroup
	for index := range results {
		if strings.TrimSpace(results[index].Rendered) == "" {
			continue
		}
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			results[index].Response, results[index].Err = client.QueryAt(ctx, dataSource, results[index].Rendered, observedAt)
		}(index)
	}
	wait.Wait()
	return results
}

func applyJobNodeDetailQueryResults(config jobMetricConfig, rows []JobNodeDetailRow, results []jobNodeDetailQueryResult) {
	rowIndex := jobNodeDetailRowIndex(rows, config.View.NodeRelation)
	for _, item := range results {
		if strings.TrimSpace(item.Rendered) == "" || item.Err != nil {
			continue
		}
		query := item.Query
		for _, sample := range item.Response.Data.Result {
			nodeName := jobNodeDetailSampleNodeName(sample.Metric, query, config)
			row, ok := findJobNodeDetailRow(nodeName, config.View.NodeRelation, rowIndex)
			if !ok {
				continue
			}
			value := JobNodeDetailValue{Status: "normal", ObservedAt: prometheusSampleTimestamp(sample)}
			if label := strings.TrimSpace(query.ValueLabel); label != "" {
				value.Text = strings.TrimSpace(sample.Metric[label])
				if existing, ok := rows[row].Values[query.Key]; ok && existing.Text != "" && value.Text != "" {
					value.Text = existing.Text + ", " + value.Text
				}
			} else {
				number := normalizeMetricValue(query.Unit, prometheusSampleValue(sample))
				value.Value = &number
			}
			rows[row].Values[query.Key] = value
		}
	}
}
