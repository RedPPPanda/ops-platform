package api

import (
	"context"

	"ops-platform/backend/internal/models"
)

func fillMonitoringInstantResponse(ctx context.Context, dataSource models.DataSource, renderedQuery string, unit string, response *MonitoringInstantResponse) error {
	result, err := queryPrometheus(ctx, dataSource, renderedQuery)
	response.ResultType = result.Data.ResultType
	response.Samples = []MonitoringInstantSample{}
	if err != nil {
		return err
	}
	for _, item := range result.Data.Result {
		value := normalizeMetricValue(unit, prometheusSampleValue(item))
		response.Samples = append(response.Samples, MonitoringInstantSample{
			Metric:     item.Metric,
			Value:      value,
			ObservedAt: prometheusSampleTimestamp(item),
		})
	}
	return nil
}

func fillMonitoringRangeResponse(ctx context.Context, dataSource models.DataSource, renderedQuery string, start string, end string, step string, unit string, response *MonitoringRangeResponse) error {
	result, err := queryPrometheusRange(ctx, dataSource, renderedQuery, start, end, step)
	response.ResultType = result.Data.ResultType
	response.Series = []MonitoringRangeSeries{}
	if err != nil {
		return err
	}

	for _, item := range result.Data.Result {
		series := MonitoringRangeSeries{
			Metric: item.Metric,
			Points: []MonitoringRangePoint{},
		}
		for _, rawPoint := range item.Values {
			if len(rawPoint) < 2 {
				continue
			}
			timestamp, ok := prometheusRangeTimestamp(rawPoint[0])
			if !ok {
				continue
			}
			value, ok := prometheusRangeValue(rawPoint[1])
			if !ok {
				continue
			}
			value = normalizeMetricValue(unit, value)
			series.Points = append(series.Points, MonitoringRangePoint{Timestamp: timestamp, Value: value})
		}
		response.Series = append(response.Series, series)
	}

	return nil
}
