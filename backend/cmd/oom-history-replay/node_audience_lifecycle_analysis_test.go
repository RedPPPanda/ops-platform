package main

import (
	"testing"
	"time"
)

func TestNodeAudienceLifecycleNotifiesNewUserOnce(t *testing.T) {
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	records := map[string]jobRecord{
		jobIdentity("hanhai22", "100"): {Cluster: "hanhai22", JobID: "100", User: "alice", Start: base.Add(-time.Hour), End: base.Add(time.Hour)},
		jobIdentity("hanhai22", "101"): {Cluster: "hanhai22", JobID: "101", User: "bob", Start: base.Add(5 * time.Minute), End: base.Add(time.Hour)},
	}
	values := func(start time.Time) []sample {
		return []sample{{At: start, Value: 10}, {At: start.Add(5 * time.Minute), Value: 20}}
	}
	history := cgroupSeriesIndex{
		replayMetricKey("hanhai22", "node01:9100", "alice"): {{Cluster: "hanhai22", Instance: "node01:9100", InternalJobID: "100", User: "alice", Values: values(base)}},
		replayMetricKey("hanhai22", "node01:9100", "bob"):   {{Cluster: "hanhai22", Instance: "node01:9100", InternalJobID: "101", User: "bob", Values: []sample{{At: base.Add(5 * time.Minute), Value: 20}}}},
	}
	points := []riskPoint{
		{At: base, Cluster: "hanhai22", Instance: "node01:9100", Node: "node01", JobID: "100", InternalJobID: "100", User: "alice", PredictedBytes: 10},
		{At: base.Add(5 * time.Minute), Cluster: "hanhai22", Instance: "node01:9100", Node: "node01", JobID: "100", InternalJobID: "100", User: "alice", PredictedBytes: 10},
	}
	result := simulateNodeAudienceLifecyclePolicy("test", points, nil, history, records, oomGroundTruthReport{}, nodeAudienceLifecyclePolicy{Name: "A_gap_gt_5m", MissingCycles: 1}, 0, base, base.Add(time.Hour))
	if result.TheoreticalUserNotificationCount != 2 {
		t.Fatalf("notification count = %d, want initial alice plus one late bob", result.TheoreticalUserNotificationCount)
	}
	if result.LateAffectedUserEntryCount != 1 || result.LateUserEntryNotificationCount != 1 || result.LateUserEntryNotNotifiedCount != 0 {
		t.Fatalf("late user accounting = entries %d notified %d missed %d", result.LateAffectedUserEntryCount, result.LateUserEntryNotificationCount, result.LateUserEntryNotNotifiedCount)
	}
	if result.FocusUserNotificationCount != 0 {
		t.Fatalf("unexpected focus-user notification count = %d", result.FocusUserNotificationCount)
	}
}

func TestNodeAudienceLifecycleRecoverySeparatesIncident(t *testing.T) {
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	points := []riskPoint{
		{At: base, Cluster: "hanhai22", Instance: "node01:9100", Node: "node01", JobID: "100", User: "alice"},
		{At: base.Add(15 * time.Minute), Cluster: "hanhai22", Instance: "node01:9100", Node: "node01", JobID: "100", User: "alice"},
	}
	usage := seriesIndex{seriesKey("hanhai22", "node01:9100"): {
		{At: base.Add(5 * time.Minute), Value: 0.70},
		{At: base.Add(10 * time.Minute), Value: 0.70},
	}}
	policy := nodeAudienceLifecyclePolicy{Name: "D_2cycles_node_usage_lt_80pct", MissingCycles: 2, RequireNodeRecovery: true, RecoveryThreshold: 0.80}
	incidents := buildNodeAudienceLifecycleIncidents(points, usage, policy)
	if len(incidents) != 2 {
		t.Fatalf("incident count = %d, want recovery to close the first incident", len(incidents))
	}
}

func TestNodeAudienceCrossNodeLeadingWindowKeepsFirstImmediate(t *testing.T) {
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	events := []nodeAudienceUserNotification{
		{At: base, Cluster: "hanhai22", Node: "node01", User: "alice", JobIDs: []string{"100"}},
		{At: base.Add(3 * time.Minute), Cluster: "hanhai22", Node: "node02", User: "alice", JobIDs: []string{"101"}},
		{At: base.Add(10 * time.Minute), Cluster: "hanhai22", Node: "node03", User: "alice", JobIDs: []string{"102"}},
	}
	result := simulateNodeAudienceCrossNodeWindow(events, 5*time.Minute, oomGroundTruthReport{}, "hanhai22/alice")
	if result.MergedMessageCount != 3 || result.MessagesReduced != 0 {
		t.Fatalf("merged result = %d messages/reduced %d, want immediate + summary + next event", result.MergedMessageCount, result.MessagesReduced)
	}
	if result.FirstNotificationDelaySeconds != 0 || result.DelayedFirstCriticalNotificationCount != 0 {
		t.Fatalf("first notification was delayed: %#v", result)
	}
}

func TestNodeAudienceCrossNodeCriticalBypassesSummary(t *testing.T) {
	base := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	events := []nodeAudienceUserNotification{
		{At: base, Cluster: "hanhai22", Node: "node01", User: "alice", JobIDs: []string{"100"}},
		{At: base.Add(3 * time.Minute), Cluster: "hanhai22", Node: "node02", User: "alice", JobIDs: []string{"101"}, Critical: true},
	}
	result := simulateNodeAudienceCrossNodeWindow(events, 10*time.Minute, oomGroundTruthReport{}, "hanhai22/alice")
	if result.MergedMessageCount != 2 || result.MessagesReduced != 0 {
		t.Fatalf("critical event was summarized: %#v", result)
	}
	if result.DelayedFirstCriticalNotificationCount != 0 || result.FirstNotificationDelaySeconds != 0 {
		t.Fatalf("critical event timing = %#v", result)
	}
}
