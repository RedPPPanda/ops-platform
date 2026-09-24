package api

import "testing"

func TestHardwareHealthFromCachedPanelsPreservesNoData(t *testing.T) {
	summary := hardwareHealthFromCachedPanels([]NodeMetricPanel{
		{Key: "ipmi_temperature", Title: "温度", Status: "no_data", Message: "暂无监控数据"},
	})

	if summary.Status != "no_data" {
		t.Fatalf("hardware health status = %q, want no_data", summary.Status)
	}
	if summary.Categories["thermal_power"].Status != "no_data" {
		t.Fatalf("thermal power status = %q, want no_data", summary.Categories["thermal_power"].Status)
	}
	if len(summary.Reasons) != 0 {
		t.Fatalf("no-data hardware health should not claim an unknown-health reason: %#v", summary.Reasons)
	}
}

func TestHardwareHealthFromNodeTableRowUsesBackendSummaryShape(t *testing.T) {
	value := 1.0
	summary := hardwareHealthFromNodeTableRow(NodeTableMetricRow{
		NodeID: 1,
		Values: map[string]NodeTableMetricValue{
			"ipmi_temperature": {Value: &value, Status: "normal"},
		},
	}, []metricPanelConfig{{Key: "ipmi_temperature", VariableKey: "node.ipmi.temperature"}}, nil)

	if summary.Status != "unknown" {
		t.Fatalf("numeric hardware data without a health rule = %q, want unknown", summary.Status)
	}
	if summary.Categories["thermal_power"].Status != "unknown" {
		t.Fatalf("thermal power status = %q, want unknown", summary.Categories["thermal_power"].Status)
	}
}

func TestHardwareHealthFromNodeTableRowPreservesNoData(t *testing.T) {
	summary := hardwareHealthFromNodeTableRow(NodeTableMetricRow{
		NodeID: 1,
		Values: map[string]NodeTableMetricValue{
			"ipmi_temperature": {Status: "no_data", Message: "暂无监控数据"},
		},
	}, []metricPanelConfig{{Key: "ipmi_temperature", VariableKey: "node.ipmi.temperature"}}, nil)

	if summary.Status != "no_data" {
		t.Fatalf("empty hardware sample = %q, want no_data", summary.Status)
	}
}
