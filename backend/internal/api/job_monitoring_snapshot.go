package api

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

// The Slurm exporter refreshes the aggregate and per-job snapshots on a
// five-minute cadence in production. Allow one refresh interval plus one
// minute of scrape/scheduling jitter, while still failing closed if either
// source stops advancing for longer than six minutes.
const jobMonitoringArchiveSourceMaxAge = 6 * time.Minute
const jobMonitoringArchiveCountTolerance = 0.20

var jobMonitoringArchiveStates = []string{"pending", "running"}

// validateJobMonitoringArchiveSource is a destructive-write guard for the
// missing-job archival path. Prometheus can answer successfully while the
// Slurm exporter target is down, and its lookback window can still return old
// job samples. We therefore check freshness of both the aggregate job counts
// and per-job source, then compare their active-state cardinalities before a
// snapshot is allowed to deactivate or terminalize missing jobs.
func validateJobMonitoringArchiveSource(
	ctx context.Context,
	client jobmonitoring.PrometheusClient,
	dataSource models.DataSource,
	clusterCode string,
	evaluationTime time.Time,
) error {
	clusterCode = strings.TrimSpace(clusterCode)
	if clusterCode == "" {
		return fmt.Errorf("job archive source validation failed: cluster identity is empty")
	}
	if evaluationTime.IsZero() {
		return fmt.Errorf("job archive source validation failed: evaluation time is unavailable")
	}
	quotedSite := strconv.Quote(clusterCode)
	selector := fmt.Sprintf(`site=%s,state=~"pending|running"`, quotedSite)
	aggregateSelector := fmt.Sprintf(`cluster_ext_slurm_jobs{%s}`, selector)
	jobInfoSelector := fmt.Sprintf(`cluster_ext_slurm_job_info{%s}`, selector)

	aggregateCounts, err := queryJobArchiveStateCounts(ctx, client, dataSource,
		fmt.Sprintf(`sum by(state) (%s)`, aggregateSelector), clusterCode, "aggregate")
	if err != nil {
		return err
	}
	jobInfoCounts, err := queryJobArchiveStateCounts(ctx, client, dataSource,
		fmt.Sprintf(`count by(state) (count by(state,job_id) (%s))`, jobInfoSelector), clusterCode, "per-job")
	if err != nil {
		return err
	}
	if err := validateJobArchiveMetricFreshness(ctx, client, dataSource, clusterCode, "cluster_ext_slurm_jobs", selector, aggregateCounts, "aggregate"); err != nil {
		return err
	}
	if err := validateJobArchiveMetricFreshness(ctx, client, dataSource, clusterCode, "cluster_ext_slurm_job_info", selector, aggregateCounts, "per-job"); err != nil {
		return err
	}
	for _, state := range jobMonitoringArchiveStates {
		expected := aggregateCounts[state]
		observed := jobInfoCounts[state]
		// The aggregate metric counts scheduler tasks, while job_info can expose
		// both concrete array tasks and a range-summary identity. Consequently,
		// the detailed identity count may legitimately exceed the aggregate.
		// Only a material undercount means the per-job source may be incomplete
		// enough to make missing-job archival destructive.
		difference := expected - observed
		if difference <= 0 {
			continue
		}
		denominator := expected
		if denominator < 1 {
			denominator = 1
		}
		if difference/denominator > jobMonitoringArchiveCountTolerance {
			return fmt.Errorf("job archive source incomplete: cluster %s %s per-job count differs from aggregate by more than %.0f%%", clusterCode, state, jobMonitoringArchiveCountTolerance*100)
		}
	}
	return nil
}

func queryJobArchiveStateCounts(ctx context.Context, client jobmonitoring.PrometheusClient, dataSource models.DataSource, query, clusterCode, source string) (map[string]float64, error) {
	response, err := client.Query(ctx, dataSource, query)
	if err != nil {
		return nil, fmt.Errorf("job archive source validation failed: %s count query failed: %w", source, err)
	}
	if response.Status != "success" {
		return nil, fmt.Errorf("job archive source unavailable: %s count query returned no successful response for cluster %s", source, clusterCode)
	}
	counts := make(map[string]float64, len(jobMonitoringArchiveStates))
	for _, result := range response.Data.Result {
		state := strings.ToLower(strings.TrimSpace(result.Metric["state"]))
		if state != "pending" && state != "running" {
			continue
		}
		value, ok := archivePrometheusNumber(result)
		if !ok || value < 0 || value > 1e12 {
			return nil, fmt.Errorf("job archive source invalid: %s count for cluster %s state %s is not usable", source, clusterCode, state)
		}
		counts[state] = value
	}
	if source == "aggregate" {
		for _, state := range jobMonitoringArchiveStates {
			if _, ok := counts[state]; !ok {
				return nil, fmt.Errorf("job archive source incomplete: aggregate count for cluster %s state %s is missing", clusterCode, state)
			}
		}
	}
	return counts, nil
}

func validateJobArchiveMetricFreshness(ctx context.Context, client jobmonitoring.PrometheusClient, dataSource models.DataSource, clusterCode, metric, selector string, counts map[string]float64, source string) error {
	query := fmt.Sprintf(`max by(state) (time() - timestamp(%s{%s}))`, metric, selector)
	response, err := client.Query(ctx, dataSource, query)
	if err != nil {
		return fmt.Errorf("job archive source validation failed: %s freshness query failed: %w", source, err)
	}
	if response.Status != "success" {
		return fmt.Errorf("job archive source unavailable: %s freshness query failed for cluster %s", source, clusterCode)
	}
	ages := make(map[string]float64, len(response.Data.Result))
	for _, result := range response.Data.Result {
		state := strings.ToLower(strings.TrimSpace(result.Metric["state"]))
		if state != "pending" && state != "running" {
			continue
		}
		age, ok := archivePrometheusNumber(result)
		if !ok {
			return fmt.Errorf("job archive source invalid: %s freshness for cluster %s state %s is not numeric", source, clusterCode, state)
		}
		ages[state] = age
	}
	for _, state := range jobMonitoringArchiveStates {
		if source == "per-job" && counts[state] == 0 {
			continue
		}
		age, ok := ages[state]
		if !ok || age < 0 || age > jobMonitoringArchiveSourceMaxAge.Seconds() {
			return fmt.Errorf("job archive source stale: cluster %s %s metric state %s is missing or older than %s", clusterCode, source, state, jobMonitoringArchiveSourceMaxAge)
		}
	}
	return nil
}

func archivePrometheusNumber(result jobmonitoring.PrometheusResult) (float64, bool) {
	if len(result.Value) < 2 {
		return 0, false
	}
	var value float64
	switch raw := result.Value[1].(type) {
	case float64:
		value = raw
	case string:
		parsed, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return 0, false
		}
		value = parsed
	default:
		return 0, false
	}
	return value, !math.IsNaN(value) && !math.IsInf(value, 0)
}
