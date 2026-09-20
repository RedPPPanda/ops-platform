package main

import (
	"testing"
	"time"
)

func TestDetectNodeOOMIncidentsCoalescesSameNode(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	values := []sample{
		{At: base, Value: 10},
		{At: base.Add(time.Minute), Value: 11},
		{At: base.Add(2 * time.Minute), Value: 13},
		{At: base.Add(40 * time.Minute), Value: 14},
	}
	incidents := detectNodeOOMIncidents(seriesIndex{seriesKey("hanhai22", "cnode01:9108"): values}, base, base.Add(time.Hour))
	if len(incidents) != 2 {
		t.Fatalf("got %d incidents, want 2", len(incidents))
	}
	if incidents[0].CounterDelta != 3 || len(incidents[0].CounterIncrementTimes) != 2 {
		t.Fatalf("first incident = %+v, want coalesced delta 3", incidents[0])
	}
}

func TestWindowMinWithQualityRejectsIncompleteWindow(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	values := []sample{
		{At: base, Value: 0.9},
		{At: base.Add(5 * time.Minute), Value: 0.5},
		{At: base.Add(10 * time.Minute), Value: 0.4},
	}
	minimum, complete := windowMinWithQuality(values, base, base.Add(10*time.Minute), time.Minute, 6*time.Minute)
	if !complete || minimum != 0.4 {
		t.Fatalf("complete window = (%v, %t), want (0.4, true)", minimum, complete)
	}
	_, complete = windowMinWithQuality(values, base, base.Add(12*time.Minute), time.Minute, 6*time.Minute)
	if complete {
		t.Fatal("window with missing endpoint was marked complete")
	}
}

func TestAssociateNodeOOMJobsMergesArrayEvidence(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	record := jobRecord{
		Cluster: "hanhai22", JobID: "123_4", User: "alice",
		Start: base.Add(-time.Minute), End: base.Add(time.Hour), FinalState: "COMPLETED", NodesSpec: "cnode01",
	}
	series := cgroupSeries{
		Cluster: "hanhai22", Instance: "cnode01:9108", InternalJobID: "456", ArrayDisplayID: "123_4", User: "alice",
		Values: []sample{
			{At: base, Value: 100},
			{At: base.Add(5 * time.Minute), Value: 80},
			{At: base.Add(10 * time.Minute), Value: 50},
			{At: base.Add(15 * time.Minute), Value: 40},
			{At: base.Add(20 * time.Minute), Value: 30},
			{At: base.Add(25 * time.Minute), Value: 20},
			{At: base.Add(30 * time.Minute), Value: 10},
		},
	}
	incident := nodeOOMIncident{Cluster: "hanhai22", Instance: "cnode01:9108", Node: "cnode01", At: base, StrongNodeEvidence: true}
	items := associateNodeOOMJobs(incident, cgroupSeriesIndex{
		replayMetricKey("hanhai22", "cnode01:9108", "alice"): []cgroupSeries{series},
	}, map[string]jobRecord{jobIdentity("hanhai22", "123_4"): record}, base.Add(time.Hour))
	if len(items) != 1 {
		t.Fatalf("got %d associated jobs, want one merged array JobID", len(items))
	}
	if items[0].JobID != "123_4" || items[0].InternalJobID != "456" || !items[0].ProbableNodeOOM {
		t.Fatalf("unexpected evidence: %+v", items[0])
	}
	if !items[0].CgroupDropEvidence || !items[0].NormalCompleted || !items[0].StrongAttribution || items[0].AttributionClass != "cgroup_drop" {
		t.Fatalf("unexpected attribution: %+v", items[0])
	}
}

func TestPredictedGrowthBypassRequiresExistingRiskPointAndUsesNodePressure(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	spec := variantSpec{Kind: "predicted_growth_or_node_usage", Threshold: 0.90, GrowthThreshold: 5 * float64(1<<30)}
	point := riskPoint{At: base, Cluster: "hanhai22", Instance: "cnode01:9108", JobID: "123", User: "alice", PredictedBytes: 1 * float64(1<<30)}
	usageKey := seriesKey(point.Cluster, point.Instance)

	allowed, reason := variantPointAllowed(point, spec, nil, seriesIndex{usageKey: {{At: base, Value: 0.90}}}, nil)
	if !allowed || reason != "" {
		t.Fatalf("90%% pressure should bypass growth threshold: allowed=%t reason=%q", allowed, reason)
	}

	allowed, reason = variantPointAllowed(point, spec, nil, seriesIndex{usageKey: {{At: base, Value: 0.899}}}, nil)
	if allowed || reason != "predicted_growth_below_threshold_and_node_usage_below_threshold" {
		t.Fatalf("below-pressure point should remain filtered: allowed=%t reason=%q", allowed, reason)
	}

	point.PredictedBytes = 5 * float64(1<<30)
	allowed, reason = variantPointAllowed(point, spec, nil, seriesIndex{usageKey: {{At: base, Value: 0.61}}}, nil)
	if !allowed || reason != "" {
		t.Fatalf("growth threshold should allow a lower-pressure existing risk point: allowed=%t reason=%q", allowed, reason)
	}
}

func TestNotificationOOMCoverageKeepsDistinctPercentiles(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	records := make(map[string]jobRecord)
	messages := make([]notificationMessage, 0, 4)
	for index, lead := range []time.Duration{time.Minute, 2 * time.Minute, 3 * time.Minute, 2 * time.Hour} {
		jobID := string(rune('1' + index))
		end := base.Add(10 * time.Hour)
		records[jobIdentity("hanhai22", jobID)] = jobRecord{Cluster: "hanhai22", JobID: jobID, User: "alice", End: end, FinalState: "OUT_OF_MEMORY"}
		messages = append(messages, notificationMessage{At: end.Add(-lead), Cluster: "hanhai22", User: "alice", JobIDs: []string{jobID}})
	}
	_, reminded, _, _, _, _, median, p90 := notificationOOMCoverage(messages, messages, records, base, base.Add(24*time.Hour))
	if reminded != 4 || median == nil || p90 == nil {
		t.Fatalf("coverage = reminded=%d median=%v p90=%v, want four reminders with percentiles", reminded, median, p90)
	}
	if *median >= *p90 {
		t.Fatalf("median=%v p90=%v should preserve distinct percentile values", *median, *p90)
	}
}

func TestNotificationStrategiesAggregateSameUserNodeRiskEvent(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	points := []riskPoint{
		{At: base, Cluster: "hanhai22", Instance: "cnode01:9108", Node: "cnode01", JobID: "101", User: "alice", PredictedBytes: 6 * float64(1<<30)},
		{At: base, Cluster: "hanhai22", Instance: "cnode01:9108", Node: "cnode01", JobID: "102", User: "alice", PredictedBytes: 6 * float64(1<<30)},
	}
	records := map[string]jobRecord{
		jobIdentity("hanhai22", "101"): {Cluster: "hanhai22", JobID: "101", User: "alice", Start: base.Add(-time.Minute), End: base.Add(time.Hour), FinalState: "COMPLETED"},
		jobIdentity("hanhai22", "102"): {Cluster: "hanhai22", JobID: "102", User: "alice", Start: base.Add(-time.Minute), End: base.Add(time.Hour), FinalState: "COMPLETED"},
	}
	usage := seriesIndex{seriesKey("hanhai22", "cnode01:9108"): {
		{At: base, Value: 0.95},
		{At: base.Add(5 * time.Minute), Value: 0.96},
	}}
	report := analyzeNotificationStrategies(points, usage, records, base.Add(-time.Minute), base.Add(10*time.Minute))
	if report.CurrentA.NotificationCount != 1 || report.Strategies[1].NotificationCount != 1 || report.Strategies[1].MessagesWithMultipleJobs != 1 {
		t.Fatalf("unexpected aggregation report: current=%+v strategyB=%+v", report.CurrentA, report.Strategies[1])
	}
}

func TestIncidentSuppressionPreservesCurrentGlobalBatch(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	decisions := []notificationDecision{
		{At: base, Cluster: "hanhai22", Instance: "cnode01:9108", Node: "cnode01", User: "alice", JobID: "101"},
		{At: base, Cluster: "hanhai22", Instance: "cnode01:9108", Node: "cnode01", User: "alice", JobID: "102"},
		{At: base.Add(12 * time.Hour), Cluster: "hanhai22", Instance: "cnode01:9108", Node: "cnode01", User: "alice", JobID: "101"},
	}
	incidentByPoint := make(map[string]string)
	for _, decision := range decisions {
		incidentByPoint[notificationDecisionPointKey(decision)] = "incident:usage_recovered:hanhai22\x00cnode01:9108\x00cnode01:1"
	}
	filtered := suppressNotificationDecisionsByIncident(decisions, incidentByPoint)
	if len(filtered) != 2 {
		t.Fatalf("got %d decisions after suppression, want the two decisions in the first global batch", len(filtered))
	}
	batches := notificationBatchesFromDecisions(filtered)
	if len(batches) != 1 || batches[0].JobCount != 2 {
		t.Fatalf("batches = %+v, want one two-job global user batch", batches)
	}
}

func TestNotificationRecoveryPoliciesUseDistinctRecoveryBoundaries(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	points := []riskPoint{
		{At: base, Cluster: "hanhai22", Instance: "cnode01:9108", Node: "cnode01", JobID: "101", User: "alice"},
		{At: base.Add(15 * time.Minute), Cluster: "hanhai22", Instance: "cnode01:9108", Node: "cnode01", JobID: "102", User: "alice"},
	}
	usage := seriesIndex{seriesKey("hanhai22", "cnode01:9108"): {
		{At: base.Add(10 * time.Minute), Value: 0.80},
	}}
	records := map[string]jobRecord{
		jobIdentity("hanhai22", "101"): {Cluster: "hanhai22", JobID: "101", End: base.Add(10 * time.Minute), FinalState: "COMPLETED"},
		jobIdentity("hanhai22", "102"): {Cluster: "hanhai22", JobID: "102", End: base.Add(30 * time.Minute), FinalState: "COMPLETED"},
	}
	usagePolicy := notificationRecoveryPolicy{Kind: "usage_recovered"}
	usageIncidents, _ := buildNotificationIncidentsForRecovery(points, usage, records, usagePolicy, base, base.Add(20*time.Minute))
	if len(usageIncidents) != 2 {
		t.Fatalf("usage-recovered incidents = %d, want 2", len(usageIncidents))
	}
	riskPolicy := notificationRecoveryPolicy{Kind: "risk_absent", MissingCycles: 2}
	riskIncidents, _ := buildNotificationIncidentsForRecovery(points, nil, records, riskPolicy, base, base.Add(20*time.Minute))
	if len(riskIncidents) != 2 {
		t.Fatalf("risk-absent incidents = %d, want 2 after two missing cycles", len(riskIncidents))
	}
	terminalPolicy := notificationRecoveryPolicy{Kind: "all_jobs_terminal"}
	terminalIncidents, _ := buildNotificationIncidentsForRecovery(points, nil, records, terminalPolicy, base, base.Add(20*time.Minute))
	if len(terminalIncidents) != 2 {
		t.Fatalf("terminal incidents = %d, want 2 after the first Job ended", len(terminalIncidents))
	}
}

func TestUserFixedAndLeadingWindowsPreserveSameTimeAggregation(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	decisions := []notificationDecision{
		{At: base, Cluster: "hanhai22", Instance: "cnode01:9108", Node: "cnode01", User: "alice", JobID: "101"},
		{At: base.Add(5 * time.Minute), Cluster: "hanhai22", Instance: "cnode02:9108", Node: "cnode02", User: "alice", JobID: "102"},
		{At: base.Add(10 * time.Minute), Cluster: "hanhai22", Instance: "cnode03:9108", Node: "cnode03", User: "alice", JobID: "103"},
		{At: base.Add(31 * time.Minute), Cluster: "hanhai22", Instance: "cnode04:9108", Node: "cnode04", User: "alice", JobID: "104"},
	}
	riskEvents := make(map[string]string)
	incidents := make(map[string]string)
	for _, decision := range decisions {
		riskEvents[notificationDecisionPointKey(decision)] = "risk:event"
		incidents[notificationDecisionPointKey(decision)] = "incident:node"
	}
	fixed := simulateUserFixedWindowAggregation(decisions, 30*time.Minute, riskEvents, incidents)
	if len(fixed) != 2 || len(fixed[0].JobIDs) != 3 || !fixed[0].At.Equal(base.Add(30*time.Minute)) {
		t.Fatalf("fixed messages = %+v, want first 30m three-job batch and second window", fixed)
	}
	leading := simulateUserLeadingWindowAggregation(decisions, 30*time.Minute, riskEvents, incidents)
	if len(leading) != 3 || !leading[0].At.Equal(base) || len(leading[1].JobIDs) != 2 || !leading[1].At.Equal(base.Add(30*time.Minute)) {
		t.Fatalf("leading messages = %+v, want immediate first batch, two-job summary, and next immediate batch", leading)
	}
}

func TestUserEmergencyBypassKeepsOrdinarySummarySeparate(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	emergencyRatio := 0.96
	decisions := []notificationDecision{
		{At: base, Cluster: "hanhai22", Instance: "cnode01:9108", Node: "cnode01", User: "alice", JobID: "101"},
		{At: base.Add(5 * time.Minute), Cluster: "hanhai22", Instance: "cnode02:9108", Node: "cnode02", User: "alice", JobID: "102", NodeMemoryUsageRatio: &emergencyRatio},
		{At: base.Add(10 * time.Minute), Cluster: "hanhai22", Instance: "cnode03:9108", Node: "cnode03", User: "alice", JobID: "103"},
	}
	riskEvents := make(map[string]string)
	incidents := make(map[string]string)
	for _, decision := range decisions {
		riskEvents[notificationDecisionPointKey(decision)] = "risk:event"
		incidents[notificationDecisionPointKey(decision)] = "incident:node"
	}
	messages := simulateUserEmergencyBypassAggregation(decisions, 30*time.Minute, riskEvents, incidents)
	if len(messages) != 2 {
		t.Fatalf("messages = %+v, want one immediate emergency and one ordinary summary", messages)
	}
	if !messages[0].Emergency || len(messages[0].JobIDs) != 1 || messages[0].JobIDs[0] != "102" {
		t.Fatalf("immediate message = %+v, want only emergency Job 102", messages[0])
	}
	if messages[1].Emergency || len(messages[1].JobIDs) != 2 || messages[1].At != base.Add(30*time.Minute) {
		t.Fatalf("summary message = %+v, want ordinary Jobs 101/103 at window end", messages[1])
	}
}
