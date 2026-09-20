package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestNodeTableMetricsSignatureIncludesVariableSource(t *testing.T) {
	nodes := []models.Node{{ID: 1, Hostname: "node01"}}
	base := metricPanelConfig{Key: "cpu", Title: "CPU", Type: "stat", Query: "cpu_metric"}
	variableBacked := base
	variableBacked.VariableKey = "node.cpu"
	if nodeTableMetricsSignature(nodes, []metricPanelConfig{base}) == nodeTableMetricsSignature(nodes, []metricPanelConfig{variableBacked}) {
		t.Fatal("variable source switch must invalidate the node table cache")
	}
}

func TestNodeTableLatestSampleFreshUsesVariableRefresh(t *testing.T) {
	now := time.Now().UTC()
	sample := models.PlatformVariableLatestSample{
		ObservedAt: now.Add(-2 * time.Minute),
		Variable:   models.PlatformVariable{RefreshSeconds: 60},
	}
	if !nodeTableLatestSampleFresh(sample, now) {
		t.Fatal("two-minute-old sample should remain usable for a one-minute collector")
	}
	sample.ObservedAt = now.Add(-16 * time.Minute)
	if nodeTableLatestSampleFresh(sample, now) {
		t.Fatal("sixteen-minute-old sample should be treated as stale")
	}
}

func TestNodeTableLatestSampleFreshUsesLegacyHistoryCadence(t *testing.T) {
	now := time.Now().UTC()
	sample := models.PlatformVariableLatestSample{
		ObservedAt: now.Add(-10 * time.Minute),
		Variable: models.PlatformVariable{
			RefreshSeconds: 60,
			Config: models.JSONB{"sample_policy": models.JSONB{
				"history_enabled":          true,
				"history_interval_seconds": 300,
			}},
		},
	}
	if !nodeTableLatestSampleFresh(sample, now) {
		t.Fatal("ten-minute-old sample should remain usable for a five-minute legacy collector")
	}
}

func TestNodeTableMetricsSignatureIncludesValueLabel(t *testing.T) {
	nodes := []models.Node{{ID: 1, Hostname: "node01"}}
	state := metricPanelConfig{Key: "state", Title: "State", Type: "label", Query: "state_metric", ValueLabel: "state"}
	flag := state
	flag.ValueLabel = "flag"
	if nodeTableMetricsSignature(nodes, []metricPanelConfig{state}) == nodeTableMetricsSignature(nodes, []metricPanelConfig{flag}) {
		t.Fatal("value label change must invalidate the node table cache")
	}
}

func TestFillTableColumnNoDataPreservesDatabaseValue(t *testing.T) {
	value := 42.0
	rows := []NodeTableMetricRow{
		{NodeID: 1, Values: map[string]NodeTableMetricValue{"cpu": {Value: &value, Status: "normal"}}},
		{NodeID: 2, Values: map[string]NodeTableMetricValue{}},
	}
	fillTableColumnNoData(rows, "cpu", "missing")
	if rows[0].Values["cpu"].Value == nil || *rows[0].Values["cpu"].Value != 42 {
		t.Fatalf("existing database value was replaced: %#v", rows[0].Values["cpu"])
	}
	if rows[1].Values["cpu"].Status != "no_data" || rows[1].Values["cpu"].Message != "missing" {
		t.Fatalf("missing database value was not made explicit: %#v", rows[1].Values["cpu"])
	}
}
