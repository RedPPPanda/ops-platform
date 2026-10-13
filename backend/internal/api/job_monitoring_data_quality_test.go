package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

func TestJobMonitoringCollectsIndependentSchedulerStateEvidence(t *testing.T) {
	config := jobMetricConfig{
		QueryIdentities: map[string]JobMonitoringIdentityConfig{
			"cluster_info":  {Labels: []string{"job_id"}},
			"cluster_state": {Labels: []string{"job_id"}},
		},
		ValidJobStates: map[string]struct{}{"RUNNING": {}},
	}
	rule := JobMonitoringAggregationRule{Actions: []JobMonitoringAggregationAction{{Op: "touch"}}}
	groups := map[string]*jobAggregation{}
	observedAt := time.Now().Add(-time.Second)
	for _, kind := range []string{"cluster_info", "cluster_state"} {
		applyJobMetricSample(groups, config, kind, PrometheusQueryResult{
			Metric: map[string]string{"job_id": "278702_1", "state": "RUNNING"},
			Value:  []any{float64(observedAt.Unix()), "1"},
		}, nil, rule)
	}
	group := groups["278702_1"]
	if group == nil {
		t.Fatal("scheduler query samples did not create the job aggregation")
	}
	evidence := jobMonitoringSourceStateEvidence(group)
	for _, kind := range []string{"cluster_info", "cluster_state"} {
		states := evidence[kind]
		if len(states) != 1 || states[0].State != "RUNNING" || states[0].ObservedAt.Unix() != observedAt.Unix() {
			t.Errorf("%s source state evidence = %#v, want [RUNNING]", kind, states)
		}
	}
}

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

func TestJobMonitoringArrayResourceIdentityKeepsTasksSeparate(t *testing.T) {
	config := jobMetricConfig{
		QueryIdentities: map[string]JobMonitoringIdentityConfig{
			"cluster_info": {Labels: []string{"array_display_id", "job_id"}},
			"cpu":          {Labels: []string{"array_display_id", "job_id"}},
			"memory_rss":   {Labels: []string{"array_display_id", "job_id"}},
			"processes":    {Labels: []string{"array_display_id", "job_id"}},
		},
		AggregationRules: map[string]JobMonitoringAggregationRule{
			"cluster_info": {Actions: []JobMonitoringAggregationAction{{Op: "set_from_label", Target: "state", TargetVariable: "job.state", Label: "state"}, {Op: "touch"}}},
			"cpu":          {Actions: []JobMonitoringAggregationAction{{Op: "set_field", Target: "cpu", TargetVariable: "job.cpu_usage_cores"}, {Op: "touch"}}},
			"memory_rss":   {Actions: []JobMonitoringAggregationAction{{Op: "set_field", Target: "memory", TargetVariable: "job.memory_bytes"}, {Op: "touch"}}},
			"processes":    {Actions: []JobMonitoringAggregationAction{{Op: "set_field", Target: "processes", TargetVariable: "job.processes"}, {Op: "touch"}}},
		},
		View: JobMonitoringViewConfig{NodeRelation: defaultJobMonitoringNodeRelationConfig()},
	}
	groups := map[string]*jobAggregation{}
	add := func(kind, internal, display, value string) {
		labels := map[string]string{"job_id": internal, "array_display_id": display, "state": "RUNNING"}
		if kind == "cluster_info" {
			delete(labels, "array_display_id")
		}
		var rule JobMonitoringAggregationRule
		switch kind {
		case "cluster_info":
			rule = config.AggregationRules["cluster_info"]
		case "cpu":
			rule = config.AggregationRules["cpu"]
		case "memory_rss":
			rule = config.AggregationRules["memory_rss"]
		case "processes":
			rule = config.AggregationRules["processes"]
		}
		applyJobMetricSample(groups, config, kind, PrometheusQueryResult{Metric: labels, Value: []any{float64(1), value}}, nil, rule)
	}
	add("cluster_info", "263168", "263167_0", "1")
	add("cpu", "263168", "263167_0", "27.7")
	add("memory_rss", "263168", "263167_0", "28000000000")
	add("processes", "263168", "263167_0", "41")
	add("cluster_info", "263169", "263167_1", "1")
	add("cpu", "263169", "263167_1", "30.8")
	add("memory_rss", "263169", "263167_1", "28400000000")
	add("processes", "263169", "263167_1", "41")

	if len(groups) != 2 || groups["263167_0"] == nil || groups["263167_1"] == nil {
		t.Fatalf("array tasks were not isolated: %#v", groups)
	}
	allocated := 32.0
	groups["263167_0"].item.AllocatedCPU = &allocated
	groups["263167_1"].item.AllocatedCPU = &allocated
	first := normalizeJobMonitoringGroup(groups["263167_0"], nil, config)
	second := normalizeJobMonitoringGroup(groups["263167_1"], nil, config)
	if first.CPU == 0 || second.CPU == 0 || first.Values["internal_job_id"] == second.Values["internal_job_id"] {
		t.Fatalf("array resources/identity were merged or zeroed: first=%#v second=%#v", first, second)
	}
	if first.Values["data_quality"] != "ok" || second.Values["data_quality"] != "ok" {
		t.Fatalf("array resource quality = %v/%v, want ok", first.Values["data_quality"], second.Values["data_quality"])
	}
}

func TestJobMonitoringArrayIdentityAcceptsInternalAliasesForOneTask(t *testing.T) {
	config := jobMetricConfig{
		QueryIdentities: map[string]JobMonitoringIdentityConfig{
			"cluster_info": {Labels: []string{"array_display_id", "job_id"}},
			"cpu":          {Labels: []string{"array_display_id", "job_id"}},
		},
		AggregationRules: map[string]JobMonitoringAggregationRule{
			"cluster_info": {Actions: []JobMonitoringAggregationAction{{Op: "touch"}}},
			"cpu":          {Actions: []JobMonitoringAggregationAction{{Op: "set_field", Target: "cpu", TargetVariable: "job.cpu_usage_cores"}, {Op: "touch"}}},
		},
	}
	groups := map[string]*jobAggregation{}
	applyJobMetricSample(groups, config, "cluster_info", PrometheusQueryResult{Metric: map[string]string{"job_id": "263168", "array_display_id": "263167_0"}, Value: []any{float64(1), "1"}}, nil, config.AggregationRules["cluster_info"])
	applyJobMetricSample(groups, config, "cpu", PrometheusQueryResult{Metric: map[string]string{"job_id": "263167_0", "array_display_id": "263167_0"}, Value: []any{float64(1), "27.7"}}, nil, config.AggregationRules["cpu"])
	if len(groups) != 1 || groups["263167_0"] == nil {
		t.Fatalf("internal/display aliases split one array task: %#v", groups)
	}
	allocated := 32.0
	groups["263167_0"].item.AllocatedCPU = &allocated
	item := normalizeJobMonitoringGroup(groups["263167_0"], nil, config)
	if item.CPU == 0 || item.Values["data_quality.identity"] != "resolved" {
		t.Fatalf("internal/display aliases were marked unsafe: %#v", item.Values)
	}
}

func TestNodeAllocationInfoPopulatesArrayTaskNodesWithoutClaimingResourceCoverage(t *testing.T) {
	config := jobMetricConfig{
		LabelAliases: map[string]string{"$node_label": "node"},
		QueryIdentities: map[string]JobMonitoringIdentityConfig{
			"node_allocation_info": {Labels: []string{"job_id"}},
		},
		AggregationRules: map[string]JobMonitoringAggregationRule{
			"node_allocation_info": {Actions: []JobMonitoringAggregationAction{
				{Op: "collect_variable_from_label", TargetVariable: "job.nodes", Label: "node"},
				{Op: "touch"},
			}},
		},
		View: JobMonitoringViewConfig{NodeRelation: defaultJobMonitoringNodeRelationConfig()},
	}
	groups := map[string]*jobAggregation{}
	for _, node := range []string{"anode005", "anode004"} {
		sample := PrometheusQueryResult{
			Metric: map[string]string{"job_id": "285734", "array_job_id": "285733", "array_task_id": "0", "node": node},
			Value:  []any{float64(1), "1"},
		}
		applyJobMetricSample(groups, config, "node_allocation_info", sample, nil, config.AggregationRules["node_allocation_info"])
	}
	// A sibling task must never inherit the first task's allocated nodes.
	sibling := PrometheusQueryResult{Metric: map[string]string{"job_id": "285735", "array_job_id": "285733", "array_task_id": "1", "node": "anode006"}, Value: []any{float64(1), "1"}}
	applyJobMetricSample(groups, config, "node_allocation_info", sibling, nil, config.AggregationRules["node_allocation_info"])
	if len(groups) != 2 || groups["285733_0"] == nil || groups["285733_1"] == nil {
		t.Fatalf("array node-allocation identity was not isolated: %#v", groups)
	}
	first := normalizeJobMonitoringGroup(groups["285733_0"], nil, config)
	second := normalizeJobMonitoringGroup(groups["285733_1"], nil, config)
	if got := splitNodeNamesFromAny(first.Values["job.nodes"]); len(got) != 2 || got[0] != "anode004" || got[1] != "anode005" {
		t.Fatalf("first task node set = %#v", first.Values["job.nodes"])
	}
	if got := splitNodeNamesFromAny(second.Values["job.nodes"]); len(got) != 1 || got[0] != "anode006" {
		t.Fatalf("sibling task inherited nodes: %#v", second.Values["job.nodes"])
	}
	if first.Values["data_quality.node_coverage"] != "partial" {
		t.Fatalf("allocation-only nodes must not be treated as observed resource coverage: %#v", first.Values)
	}
}

func TestJobMonitoringNodeSetUsesSchedulerAllocationAndFailsClosedOnPartialCoverage(t *testing.T) {
	allocated := 512.0
	group := &jobAggregation{
		item:           JobMonitoringItem{JobID: "1208869", State: "RUNNING", Reason: "cnode[59-66]", AllocatedCPU: &allocated},
		variableValues: models.JSONB{},
		metricStatus:   map[string]string{"cpu": "observed", "memory_rss": "observed", "processes": "observed"},
		nodes:          map[string]struct{}{"cnode59": {}, "cnode63": {}, "cnode64": {}},
		touched:        true,
	}
	item := normalizeJobMonitoringGroup(group, nil, jobMetricConfig{View: JobMonitoringViewConfig{NodeRelation: defaultJobMonitoringNodeRelationConfig()}})
	if len(item.Nodes) != 8 || item.Nodes[0] != "cnode59" || item.Nodes[7] != "cnode66" {
		t.Fatalf("scheduler node set = %#v, want cnode59..cnode66", item.Nodes)
	}
	if item.Values["data_quality.node_coverage"] != "partial" || item.Values["data_quality"] != "partial" {
		t.Fatalf("partial node coverage was not fail-closed: %#v", item.Values)
	}
}

func TestJobMonitoringInvalidAllocationIsUnknown(t *testing.T) {
	allocated := 0.0
	group := &jobAggregation{
		item:           JobMonitoringItem{JobID: "invalid-allocation", State: "RUNNING", AllocatedCPU: &allocated},
		variableValues: models.JSONB{},
		metricStatus:   map[string]string{"cpu": "observed", "memory_rss": "observed", "processes": "observed"},
		touched:        true,
	}
	item := normalizeJobMonitoringGroup(group, nil, jobMetricConfig{})
	if item.Values["data_quality.allocation"] != "unknown" || item.Values["data_quality"] != "partial" {
		t.Fatalf("invalid allocation quality = %#v", item.Values)
	}
}

func TestJobHistorySamplePreservesIdentityAndCoverageQuality(t *testing.T) {
	values := jobHistorySampleValues(models.JSONB{
		"job.cpu_usage_cores":        7.0,
		"job.memory_bytes":           10.0,
		"job.processes":              3.0,
		"data_quality.cpu":           "observed",
		"data_quality.memory":        "observed",
		"data_quality.processes":     "observed",
		"data_quality.identity":      "resolved",
		"data_quality.node_coverage": "partial",
		"data_quality":               "partial",
	})
	if values["data_quality.identity"] != "resolved" || values["data_quality.node_coverage"] != "partial" || values["data_quality"] != "partial" {
		t.Fatalf("history quality provenance was lost: %#v", values)
	}
}
