package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestApplyJobNodeDetailCachedSamplesRequiresEveryRow(t *testing.T) {
	now := time.Now().UTC()
	first := 10.0
	newerDuplicate := 99.0
	second := 20.0
	rows := nodeDetailTestRows("node-1", "node-2")
	samples := []models.PlatformVariableSample{
		{NodeID: uintPointer(1), ValueNumber: &first, ObservedAt: now},
		{NodeID: uintPointer(1), ValueNumber: &newerDuplicate, ObservedAt: now.Add(-time.Minute)},
		{SubjectKey: "node-2", ValueNumber: &second, ObservedAt: now},
		{SubjectKey: "node-2", Status: "error", ValueNumber: &newerDuplicate, ObservedAt: now},
	}

	complete := applyJobNodeDetailCachedSamples(JobMonitoringNodeDetailQuery{Key: "cpu"}, rows, JobMonitoringNodeRelationConfig{}, samples)

	if !complete {
		t.Fatal("expected all rows to receive a cached value")
	}
	if got := rows[0].Values["cpu"].Value; got == nil || *got != first {
		t.Fatalf("first ordered sample should win: %#v", got)
	}
	if got := rows[1].Values["cpu"].Value; got == nil || *got != second {
		t.Fatalf("subject-key sample was not matched: %#v", got)
	}
}

func TestApplyJobNodeDetailCachedSamplesReportsIncompleteRows(t *testing.T) {
	value := 10.0
	rows := nodeDetailTestRows("node-1", "node-2")
	samples := []models.PlatformVariableSample{{NodeID: uintPointer(1), ValueNumber: &value, ObservedAt: time.Now().UTC()}}

	if applyJobNodeDetailCachedSamples(JobMonitoringNodeDetailQuery{Key: "cpu"}, rows, JobMonitoringNodeRelationConfig{}, samples) {
		t.Fatal("partial cache must not suppress the Prometheus fallback")
	}
}

func TestApplyJobNodeDetailHistorySamplesUsesLatestSamplePerNode(t *testing.T) {
	now := time.Now().UTC()
	older := now.Add(-time.Hour)
	latestCPU := 64.0
	olderCPU := 32.0
	rows := nodeDetailTestRows("node-1", "node-2")
	samples := []models.JobNodeHistorySample{
		{Node: "node-1", CPU: latestCPU, GRES: "gpu:4", ObservedAt: now},
		{Node: "node-1", CPU: olderCPU, GRES: "gpu:1", ObservedAt: older},
		{Node: "node-2", CPU: olderCPU, ObservedAt: older},
	}

	applyJobNodeDetailHistorySamples(rows, JobMonitoringNodeRelationConfig{}, samples)

	if got := rows[0].Values["job_node_cpu_cores"].Value; got == nil || *got != latestCPU {
		t.Fatalf("latest node sample should win: %#v", got)
	}
	if got := rows[0].Values["job_node_gres"].Text; got != "gpu:4" {
		t.Fatalf("latest GRES should win: %q", got)
	}
	if got := rows[1].Values["job_node_cpu_cores"].Value; got == nil || *got != olderCPU {
		t.Fatalf("second node was not filled: %#v", got)
	}
}

func TestApplyJobNodeDetailDerivedFieldsSupportsChainedFieldsPerNode(t *testing.T) {
	rows := nodeDetailTestRows("node-1", "node-2")
	usage := 8.0
	rows[0].Values["usage"] = JobNodeDetailValue{Value: &usage, Status: "normal"}
	config := jobMetricConfig{}
	config.View.NodeDetail.DerivedFields = []JobMonitoringNodeDetailField{
		{Key: "per_node", Expression: "usage / node_count"},
		{Key: "doubled", Expression: "per_node * 2"},
	}

	applyJobNodeDetailDerivedFields(config, rows)

	if got := rows[0].Values["per_node"].Value; got == nil || *got != 4 {
		t.Fatalf("unexpected first derived value: %#v", got)
	}
	if got := rows[0].Values["doubled"].Value; got == nil || *got != 8 {
		t.Fatalf("chained derived field was not evaluated: %#v", got)
	}
	if _, exists := rows[1].Values["per_node"]; exists {
		t.Fatal("missing input must not create a derived field")
	}
}

func nodeDetailTestRows(names ...string) []JobNodeDetailRow {
	rows := make([]JobNodeDetailRow, 0, len(names))
	for index, name := range names {
		rows = append(rows, JobNodeDetailRow{
			Name:   name,
			Node:   models.Node{ID: uint(index + 1), Hostname: name},
			Values: map[string]JobNodeDetailValue{},
		})
	}
	return rows
}
