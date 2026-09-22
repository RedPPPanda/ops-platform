package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

func TestJobHistorySampleValuesDistinguishesObservedZeroFromMissing(t *testing.T) {
	values := jobHistorySampleValues(models.JSONB{
		"job.cpu_usage_cores": 0.0,
		"job.memory_bytes":    "0",
		"job.processes":       0,
	})
	if values["data_quality"] != "ok" || values["data_quality.cpu"] != "observed_zero" || values["data_quality.memory"] != "observed_zero" || values["data_quality.processes"] != "observed_zero" {
		t.Fatalf("observed zero quality = %#v", values)
	}

	missing := jobHistorySampleValues(models.JSONB{"job.cpu_usage_cores": 2.0})
	if missing["data_quality"] != "partial" || missing["data_quality.memory"] != "missing" || missing["data_quality.processes"] != "missing" {
		t.Fatalf("missing quality = %#v", missing)
	}
}

func TestBuildBackfillSamplesDoesNotTurnMissingMetricsIntoZeroUsage(t *testing.T) {
	start := time.Date(2026, 9, 20, 1, 0, 0, 0, time.UTC)
	history := models.JobHistory{ClusterID: 1, JobID: "1184371_4", User: "user", StartTime: &start, Values: models.JSONB{}}
	point := &jobBackfillPoint{
		timestamp:      start.Add(5 * time.Minute),
		values:         map[string]float64{"cpu": 0},
		metricStatus:   map[string]string{"cpu": backfillMetricObservedZero},
		missingMetrics: map[string]struct{}{"memory": {}, "processes": {}},
		failedMetrics:  map[string]struct{}{},
		nodes:          map[string]*jobBackfillNodePoint{},
	}
	samples, _ := buildBackfillSamples(history, map[int64]*jobBackfillPoint{point.timestamp.Unix(): point})
	if len(samples) != 1 {
		t.Fatalf("samples = %d, want 1", len(samples))
	}
	if samples[0].CPU != 0 || samples[0].Values["data_quality"] != "partial" || samples[0].Values["data_quality.memory"] != "missing" {
		t.Fatalf("sample = %#v; missing metrics must remain non-evaluable", samples[0])
	}
}

func TestBuildBackfillSamplesUseRunningStateForTerminalHistory(t *testing.T) {
	start := time.Date(2026, 9, 20, 1, 0, 0, 0, time.UTC)
	history := models.JobHistory{ClusterID: 1, JobID: "123456", FinalState: "COMPLETED", StartTime: &start, Values: models.JSONB{
		"job.cpu_usage_cores": 0.0,
		"job.memory_bytes":    0.0,
		"job.processes":       0.0,
	}}
	point := &jobBackfillPoint{
		timestamp:      start.Add(5 * time.Minute),
		values:         map[string]float64{"cpu": 1, "memory": 2, "processes": 3},
		metricStatus:   map[string]string{"cpu": backfillMetricObserved, "memory": backfillMetricObserved, "processes": backfillMetricObserved},
		missingMetrics: map[string]struct{}{},
		failedMetrics:  map[string]struct{}{},
		nodes:          map[string]*jobBackfillNodePoint{},
	}
	samples, _ := buildBackfillSamples(history, map[int64]*jobBackfillPoint{point.timestamp.Unix(): point})
	if len(samples) != 1 || samples[0].State != "RUNNING" {
		t.Fatalf("sample state = %#v, want RUNNING", samples)
	}
	if samples[0].Values["backfill.final_state"] != "COMPLETED" {
		t.Fatalf("sample final-state evidence = %#v, want COMPLETED", samples[0].Values["backfill.final_state"])
	}
	if samples[0].Values["job.cpu_usage_cores"] != 1.0 || samples[0].Values["job.memory_bytes"] != 2.0 || samples[0].Values["job.processes"] != 3.0 {
		t.Fatalf("backfill resource evidence = %#v, want Prometheus values instead of inherited accounting zeroes", samples[0].Values)
	}
}

func TestBuildBackfillSamplesRemovesInheritedResourceValuesWhenMissing(t *testing.T) {
	start := time.Date(2026, 9, 20, 1, 0, 0, 0, time.UTC)
	history := models.JobHistory{ClusterID: 1, JobID: "123456", StartTime: &start, Values: models.JSONB{
		"job.cpu_usage_cores": 0.0,
		"job.memory_bytes":    0.0,
		"job.processes":       0.0,
	}}
	point := &jobBackfillPoint{
		timestamp:      start.Add(5 * time.Minute),
		values:         map[string]float64{"cpu": 1},
		metricStatus:   map[string]string{"cpu": backfillMetricObserved},
		missingMetrics: map[string]struct{}{"memory": {}, "processes": {}},
		failedMetrics:  map[string]struct{}{},
		nodes:          map[string]*jobBackfillNodePoint{},
	}
	samples, _ := buildBackfillSamples(history, map[int64]*jobBackfillPoint{point.timestamp.Unix(): point})
	if len(samples) != 1 {
		t.Fatalf("samples = %d, want 1", len(samples))
	}
	if _, ok := samples[0].Values["job.memory_bytes"]; ok {
		t.Fatalf("missing memory retained inherited value: %#v", samples[0].Values)
	}
	if _, ok := samples[0].Values["job.processes"]; ok {
		t.Fatalf("missing process count retained inherited value: %#v", samples[0].Values)
	}
	if samples[0].Values["data_quality"] != "partial" {
		t.Fatalf("quality = %#v, want partial", samples[0].Values)
	}
}

func TestBuildBackfillSamplesPreservesNodeQueryFailure(t *testing.T) {
	start := time.Date(2026, 9, 20, 1, 0, 0, 0, time.UTC)
	history := models.JobHistory{ClusterID: 1, JobID: "123456", User: "user", StartTime: &start}
	point := &jobBackfillPoint{
		timestamp:      start.Add(5 * time.Minute),
		values:         map[string]float64{},
		metricStatus:   map[string]string{},
		missingMetrics: map[string]struct{}{},
		failedMetrics:  map[string]struct{}{"node.cpu": {}, "node.memory": {}},
		nodes: map[string]*jobBackfillNodePoint{
			"cnode01": {node: "cnode01", values: map[string]float64{}, metricStatus: map[string]string{}, text: map[string]string{}},
		},
	}
	_, nodeSamples := buildBackfillSamples(history, map[int64]*jobBackfillPoint{point.timestamp.Unix(): point})
	if len(nodeSamples) != 1 {
		t.Fatalf("node samples = %d, want 1", len(nodeSamples))
	}
	if nodeSamples[0].Values["data_quality"] != "query_failure" || nodeSamples[0].Values["data_quality.cpu"] != "query_failure" {
		t.Fatalf("node sample quality = %#v, want query_failure", nodeSamples[0].Values)
	}
}

func TestEnsureBackfillWindowCoverageMarksSparseMetricsMissing(t *testing.T) {
	start := time.Date(2026, 9, 20, 1, 0, 0, 0, time.UTC)
	point := &jobBackfillPoint{
		timestamp:      start,
		values:         map[string]float64{"cpu": 2},
		metricStatus:   map[string]string{"cpu": backfillMetricObserved},
		missingMetrics: map[string]struct{}{},
		failedMetrics:  map[string]struct{}{},
		nodes:          map[string]*jobBackfillNodePoint{},
	}
	points := map[int64]*jobBackfillPoint{start.Unix(): point}
	ensureBackfillWindowCoverage(points, start, start.Add(5*time.Minute), 300, []jobBackfillMetric{{Key: "cpu"}, {Key: "memory"}, {Key: "processes"}})
	finalizeBackfillPointQuality(points, []jobBackfillMetric{{Key: "cpu"}, {Key: "memory"}, {Key: "processes"}})
	if points[start.Unix()].metricStatus["memory"] != backfillMetricMissing || points[start.Unix()].metricStatus["processes"] != backfillMetricMissing {
		t.Fatalf("sparse metric statuses = %#v, want missing statuses", points[start.Unix()].metricStatus)
	}
	if _, ok := points[start.Add(5*time.Minute).Unix()]; !ok {
		t.Fatal("expected the missing window timestamp to be represented")
	}
}

func TestBackfillRejectsIdentityMismatchedSeries(t *testing.T) {
	identity := jobmonitoring.JobIdentity{DisplayJobID: "1184371_4", InternalJobID: "1184462", ArrayDisplayID: "1184371_4"}
	if backfillJobSeriesMatchesIdentity(map[string]string{"job_id": "1184463"}, identity) {
		t.Fatal("sibling internal job must not match the requested array task")
	}
	if backfillJobSeriesMatchesIdentity(map[string]string{"array_display_id": "1184371_5"}, identity) {
		t.Fatal("sibling array display id must not match the requested array task")
	}
	if !backfillJobSeriesMatchesIdentity(map[string]string{"job_id": "1184462", "array_display_id": "1184371_4"}, identity) {
		t.Fatal("matching internal/display identity should be accepted")
	}
	if !backfillNodeSeriesMatchesIdentity(map[string]string{"node": "cnode57"}, identity) {
		t.Fatal("selector-constrained node aggregate without job labels should be accepted")
	}
}

func TestCanonicalizeJobMonitoringArchiveItemUsesArrayDisplayIdentity(t *testing.T) {
	item := JobMonitoringItem{JobID: "1184462", Values: models.JSONB{
		"array_display_id": "1184371_4", "internal_job_id": "1184462",
		"job.cpu_usage_cores": 12.5, "job.memory_bytes": float64(8 << 30), "job.processes": 14,
	}}
	canonical := canonicalizeJobMonitoringArchiveItem(item)
	if canonical.JobID != "1184371_4" || canonical.Values["internal_job_id"] != "1184462" || canonical.Values["display_job_id"] != "1184371_4" {
		t.Fatalf("canonical archive item = %#v, want display/internal identity", canonical)
	}
	sample := jobHistorySampleFromCurrent(jobCurrentFromItem(25, canonical, JobMonitoringRecord{Values: canonical.Values}, time.Now().UTC(), time.Now().UTC()), time.Now().UTC())
	if sample.JobID != "1184371_4" || sample.Values["data_quality"] != "ok" {
		t.Fatalf("array archive sample = %#v, want canonical non-partial sample", sample)
	}
}

func TestJobMonitoringResourceAggregationPreservesObservedZeroAndMissing(t *testing.T) {
	config := jobMetricConfig{
		QueryIdentities: map[string]JobMonitoringIdentityConfig{
			"cluster_info": {Labels: []string{"job_id"}},
			"cpu":          {Labels: []string{"array_display_id", "job_id"}},
			"memory_rss":   {Labels: []string{"array_display_id", "job_id"}},
			"processes":    {Labels: []string{"array_display_id", "job_id"}},
		},
		AggregationRules: map[string]JobMonitoringAggregationRule{
			"cluster_info": {Actions: []JobMonitoringAggregationAction{{Op: "touch"}}},
			"cpu":          {Actions: []JobMonitoringAggregationAction{{Op: "set_field", Target: "cpu", TargetVariable: "job.cpu_usage_cores"}, {Op: "touch"}}},
			"memory_rss":   {Actions: []JobMonitoringAggregationAction{{Op: "set_field_if_zero", Target: "memory", TargetVariable: "job.memory_bytes"}, {Op: "touch"}}},
			"processes":    {Actions: []JobMonitoringAggregationAction{{Op: "set_field", Target: "processes", TargetVariable: "job.processes"}, {Op: "touch"}}},
		},
	}
	groups := map[string]*jobAggregation{}
	applyJobMetricSample(groups, config, "cluster_info", PrometheusQueryResult{Metric: map[string]string{"job_id": "1184371_4"}, Value: []any{float64(1), "1"}}, nil, config.AggregationRules["cluster_info"])
	applyJobMetricSample(groups, config, "cpu", PrometheusQueryResult{Metric: map[string]string{"array_display_id": "1184371_4"}, Value: []any{float64(1), "0"}}, nil, config.AggregationRules["cpu"])
	applyJobMetricSample(groups, config, "memory_rss", PrometheusQueryResult{Metric: map[string]string{"array_display_id": "1184371_4"}, Value: []any{float64(1), "123"}}, nil, config.AggregationRules["memory_rss"])
	applyJobMetricSample(groups, config, "processes", PrometheusQueryResult{Metric: map[string]string{"array_display_id": "1184371_4"}, Value: []any{float64(1), "14"}}, nil, config.AggregationRules["processes"])
	item := normalizeJobMonitoringGroup(groups["1184371_4"], nil, config)
	if item.CPU != 0 || item.Memory != 123 || item.Processes != 14 {
		t.Fatalf("aggregated values = cpu=%v memory=%v processes=%v", item.CPU, item.Memory, item.Processes)
	}
	if item.Values["data_quality"] != "ok" || item.Values["data_quality.cpu"] != "observed_zero" || item.Values["data_quality.memory"] != "observed" {
		t.Fatalf("observed resource quality = %#v", item.Values)
	}

	missingGroups := map[string]*jobAggregation{}
	applyJobMetricSample(missingGroups, config, "cluster_info", PrometheusQueryResult{Metric: map[string]string{"job_id": "missing"}, Value: []any{float64(1), "1"}}, nil, config.AggregationRules["cluster_info"])
	missing := normalizeJobMonitoringGroup(missingGroups["missing"], nil, config)
	if missing.Values["data_quality"] != "partial" || missing.Values["data_quality.memory"] != "missing" || missing.Values["data_quality.processes"] != "missing" {
		t.Fatalf("missing resource quality = %#v", missing.Values)
	}
}
