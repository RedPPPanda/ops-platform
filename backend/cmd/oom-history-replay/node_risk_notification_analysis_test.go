package main

import (
	"testing"
	"time"
)

func TestNodeRiskPredictiveThrottleUsesReplayTime(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	strategy := nodeRiskNotificationStrategy{Name: "test", PredictiveMode: "throttled", Throttle: 6 * time.Hour}
	last := map[string]time.Time{"hanhai22\x00alice": base}
	if nodeRiskPredictiveAllowed(strategy, base.Add(5*time.Hour), "hanhai22", "alice", false, last) {
		t.Fatal("predictive throttle opened before six hours")
	}
	if !nodeRiskPredictiveAllowed(strategy, base.Add(6*time.Hour), "hanhai22", "alice", false, last) {
		t.Fatal("predictive throttle did not open at six hours")
	}
}

func TestNodeRiskCriticalSignalsUseNodeMetrics(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	point := riskPoint{At: base, Cluster: "hanhai22", Instance: "node01:9100", Node: "node01"}
	usage := seriesIndex{seriesKey(point.Cluster, point.Instance): {
		{At: base.Add(-10 * time.Minute), Value: 0.84},
		{At: base, Value: 0.91},
	}}
	available := seriesIndex{seriesKey(point.Cluster, point.Instance): {
		{At: base.Add(-10 * time.Minute), Value: 100},
		{At: base, Value: 80},
	}}
	history := cgroupSeriesIndex{
		replayMetricKey(point.Cluster, point.Instance, "alice"): {{
			Cluster: point.Cluster, Instance: point.Instance, InternalJobID: "100", User: "alice",
			Values: []sample{
				{At: base.Add(-10 * time.Minute), Value: 0},
				{At: base.Add(-5 * time.Minute), Value: 500},
				{At: base, Value: 1000},
			},
		}},
	}
	candidates := nodeRiskCriticalCandidates()
	if !candidates[1].Match(point, usage, available, history) {
		t.Fatal("90% + five-point growth candidate did not match")
	}
	if !candidates[2].Match(point, usage, available, history) {
		t.Fatal("90% + available drop candidate did not match")
	}
	if !candidates[3].Match(point, usage, available, history) {
		t.Fatal("node exhaustion candidate did not match")
	}
}

func TestMergeNodeRiskNotificationsKeepsCriticalImmediate(t *testing.T) {
	base := time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC)
	events := []nodeAudienceUserNotification{
		{At: base, Cluster: "hanhai22", Node: "node01", User: "alice", Kind: "predictive"},
		{At: base.Add(3 * time.Minute), Cluster: "hanhai22", Node: "node02", User: "alice", Kind: "predictive"},
		{At: base.Add(4 * time.Minute), Cluster: "hanhai22", Node: "node03", User: "alice", Kind: "critical", Critical: true},
	}
	messages := mergeNodeRiskUserNotifications(events, 10*time.Minute)
	if len(messages) != 3 {
		t.Fatalf("message count = %d, want first + predictive summary + critical", len(messages))
	}
	if !messages[0].At.Equal(base) || messages[1].Kind != "predictive" || !messages[2].At.Equal(base.Add(4*time.Minute)) || messages[2].Kind != "critical" {
		t.Fatalf("unexpected leading/critical ordering: %#v", messages)
	}
}
