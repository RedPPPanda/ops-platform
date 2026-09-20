package main

import (
	"testing"
	"time"
)

func TestBuildNodeAudienceIncidentWorkGroupsRiskCycles(t *testing.T) {
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	points := []riskPoint{
		{At: base, Cluster: "hanhai22", Instance: "node01:9100", Node: "node01", JobID: "100", User: "alice"},
		{At: base, Cluster: "hanhai22", Instance: "node01:9100", Node: "node01", JobID: "101", User: "bob"},
		{At: base.Add(5 * time.Minute), Cluster: "hanhai22", Instance: "node01:9100", Node: "node01", JobID: "100", User: "alice"},
		{At: base.Add(15 * time.Minute), Cluster: "hanhai22", Instance: "node01:9100", Node: "node01", JobID: "102", User: "carol"},
	}

	incidents := buildNodeAudienceIncidentWork(points)
	if len(incidents) != 2 {
		t.Fatalf("incident count = %d, want 2", len(incidents))
	}
	if len(incidents[0].Points) != 3 || incidents[0].Start != base || incidents[0].End != base.Add(5*time.Minute) {
		t.Fatalf("first incident = %#v, want three points from base through +5m", incidents[0])
	}
	if len(incidents[1].Points) != 1 || incidents[1].Start != base.Add(15*time.Minute) {
		t.Fatalf("second incident = %#v, want one point at +15m", incidents[1])
	}
}

func TestNodeAudienceIncludesAffectedUsersNotOnlyContributors(t *testing.T) {
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	values := func(start, end int64) []sample {
		result := make([]sample, 0, 21)
		for minute := int64(0); minute <= 20; minute++ {
			result = append(result, sample{At: base.Add(time.Duration(minute-20) * time.Minute), Value: float64(start) + float64(end-start)*float64(minute)/20})
		}
		return result
	}
	points := []riskPoint{{
		At: base, Cluster: "hanhai22", Instance: "node01:9100", Node: "node01",
		JobID: "100", InternalJobID: "100", User: "alice", PredictedBytes: 8 * float64(1<<30),
	}}
	incidents := buildNodeAudienceIncidentWork(points)
	records := map[string]jobRecord{
		jobIdentity("hanhai22", "100"): {Cluster: "hanhai22", JobID: "100", User: "alice", Start: base.Add(-time.Hour), End: base.Add(time.Hour)},
		jobIdentity("hanhai22", "101"): {Cluster: "hanhai22", JobID: "101", User: "bob", Start: base.Add(-time.Hour), End: base.Add(time.Hour)},
	}
	history := cgroupSeriesIndex{
		replayMetricKey("hanhai22", "node01:9100", "alice"): {{Cluster: "hanhai22", Instance: "node01:9100", InternalJobID: "100", User: "alice", Values: values(1, 9)}},
		replayMetricKey("hanhai22", "node01:9100", "bob"):   {{Cluster: "hanhai22", Instance: "node01:9100", InternalJobID: "101", User: "bob", Values: values(4, 4)}},
	}
	report := buildNodeAudienceIncidentReport(incidents[0], history, records)
	if len(report.AffectedJobs) != 2 {
		t.Fatalf("affected jobs = %d, want 2", len(report.AffectedJobs))
	}
	if !sameSortedStrings(report.AffectedUsers, []string{"alice", "bob"}) {
		t.Fatalf("affected users = %v, want alice and bob", report.AffectedUsers)
	}
	if !sameSortedStrings(report.NotificationUsers, []string{"alice", "bob"}) || report.NotificationBatchCount != 2 {
		t.Fatalf("notification audience = %v / batches=%d, want both users and two batches", report.NotificationUsers, report.NotificationBatchCount)
	}
	if !sameSortedStrings(report.NonContributorUsers, []string{"bob"}) {
		t.Fatalf("non-contributor users = %v, want bob", report.NonContributorUsers)
	}
	if !report.AudienceSnapshotComplete {
		t.Fatalf("audience snapshot unexpectedly incomplete: %v", report.MissingAudienceDataReasons)
	}
}
