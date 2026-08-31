package api

import (
	"testing"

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

func TestNodeTableMetricsSignatureIncludesValueLabel(t *testing.T) {
	nodes := []models.Node{{ID: 1, Hostname: "node01"}}
	state := metricPanelConfig{Key: "state", Title: "State", Type: "label", Query: "state_metric", ValueLabel: "state"}
	flag := state
	flag.ValueLabel = "flag"
	if nodeTableMetricsSignature(nodes, []metricPanelConfig{state}) == nodeTableMetricsSignature(nodes, []metricPanelConfig{flag}) {
		t.Fatal("value label change must invalidate the node table cache")
	}
}
