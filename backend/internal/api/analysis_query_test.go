package api

import (
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestJobAnalysisIncludesPeriodEndedJobStates(t *testing.T) {
	configPath := filepath.Join("..", "..", "..", "configs", "analysis-templates", "job-analysis-default.json")
	content, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read job analysis template: %v", err)
	}
	var template AnalysisTemplate
	if err := json.Unmarshal(content, &template); err != nil {
		t.Fatalf("decode job analysis template: %v", err)
	}
	normalizeAnalysisTemplate(&template)

	var panel *AnalysisPanelConfig
	for i := range template.Panels {
		if template.Panels[i].Key == "ended_job_state_distribution" {
			panel = &template.Panels[i]
			break
		}
	}
	if panel == nil {
		t.Fatal("ended job state panel is missing")
	}
	if panel.Dataset != "job_history" || panel.GroupBy != "final_state" || panel.Metric != "job_id" || panel.Op != "count" {
		t.Fatalf("unexpected ended job panel query: %#v", panel)
	}

	dataset := analysisDatasets()[panel.Dataset]
	if dataset.TimeField != "end_observed_at" || dataset.GroupBy[panel.GroupBy] != "final_state" || dataset.Metrics[panel.Metric] != "job_id" {
		t.Fatalf("job history dataset is not period-filtered by final state: %#v", dataset)
	}
	expression, ok := analysisAggregateExpression(panel.Op, dataset.Metrics[panel.Metric])
	if !ok || expression != "COUNT(DISTINCT job_id)" {
		t.Fatalf("unexpected ended job count expression: %q (ok=%v)", expression, ok)
	}
}

func TestAlertEffectAnalysisIncludesCoverageReasonPanel(t *testing.T) {
	configPath := filepath.Join("..", "..", "..", "configs", "analysis-templates", "alert-effect-analysis.json")
	content, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read alert effect analysis template: %v", err)
	}
	var template AnalysisTemplate
	if err := json.Unmarshal(content, &template); err != nil {
		t.Fatalf("decode alert effect analysis template: %v", err)
	}
	normalizeAnalysisTemplate(&template)

	var panel *AnalysisPanelConfig
	for i := range template.Panels {
		if template.Panels[i].Key == "user_coverage_reasons" {
			panel = &template.Panels[i]
			break
		}
	}
	if panel == nil {
		t.Fatal("user coverage reason panel is missing")
	}
	if panel.Dataset != "alert_user_coverage_reasons" || panel.Section != "users" {
		t.Fatalf("unexpected coverage reason panel config: %#v", panel)
	}
	if _, ok := analysisDatasets()[panel.Dataset]; ok {
		t.Fatal("custom coverage diagnostics must not be routed through generic dataset SQL")
	}
}

func TestAnalysisTemplateSignatureVersionsCoverageDiagnosticsCache(t *testing.T) {
	template := AnalysisTemplate{Key: "alert-effect-analysis", Panels: []AnalysisPanelConfig{{Dataset: "alert_user_coverage_reasons"}}}
	content, err := json.Marshal(template)
	if err != nil {
		t.Fatalf("marshal template: %v", err)
	}
	legacyHash := sha1.Sum(content)
	if got, legacy := analysisTemplateSignature(template), fmt.Sprintf("%x", legacyHash); got == legacy {
		t.Fatalf("coverage diagnostics signature did not change its cache namespace: %s", got)
	}
	if got, again := analysisTemplateSignature(template), analysisTemplateSignature(template); got != again {
		t.Fatalf("coverage diagnostics signature is not deterministic: %s != %s", got, again)
	}
}

func TestClassifyAlertUserCoverageReasonPriority(t *testing.T) {
	tests := []struct {
		name string
		item alertUserCoverageEvidence
		want string
	}{
		{name: "missing user takes precedence", item: alertUserCoverageEvidence{Username: "-", CurrentRecord: true}, want: "user_identity_missing"},
		{name: "matching record outside window", item: alertUserCoverageEvidence{Username: "alice", CurrentUserMatch: true, HistoryRecord: true}, want: "record_outside_selected_window"},
		{name: "same job different user", item: alertUserCoverageEvidence{Username: "alice", CurrentRecord: true, JobSample: true}, want: "job_id_present_user_mismatch"},
		{name: "job sample before node sample", item: alertUserCoverageEvidence{Username: "alice", JobSample: true, NodeSample: true}, want: "job_sample_without_summary"},
		{name: "node sample before event", item: alertUserCoverageEvidence{Username: "alice", NodeSample: true, JobEvent: true}, want: "node_sample_without_job_summary"},
		{name: "event before array parent", item: alertUserCoverageEvidence{Username: "alice", JobEvent: true, ArrayParent: true}, want: "job_event_without_summary"},
		{name: "array parent candidate", item: alertUserCoverageEvidence{Username: "alice", ArrayParent: true}, want: "array_parent_identity_candidate"},
		{name: "recovery attempted without persistable record", item: alertUserCoverageEvidence{Username: "alice", AccountingRecoveryAttempted: true}, want: "accounting_recovery_no_persistable_record"},
		{name: "unknown when no retained evidence", item: alertUserCoverageEvidence{Username: "alice"}, want: "no_retained_record_unknown"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := classifyAlertUserCoverageReason(test.item); got != test.want {
				t.Fatalf("classifyAlertUserCoverageReason() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestAggregateAlertUserCoverageReasons(t *testing.T) {
	first := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	last := first.Add(2 * time.Hour)
	rows := []alertUserCoverageEvidence{
		{Period: "current", Username: "alice", JobID: "101", FirstAlertAt: &first, LastAlertAt: &first},
		{Period: "current", Username: "alice", JobID: "102", FirstAlertAt: &last, LastAlertAt: &last},
		{Period: "current", Username: "bob", JobID: "102", JobSample: true, FirstAlertAt: &first, LastAlertAt: &last},
		{Period: "previous", Username: "-", JobID: "103", FirstAlertAt: &first, LastAlertAt: &first},
	}

	got := aggregateAlertUserCoverageReasons(rows)
	if len(got) != 3 {
		t.Fatalf("aggregate returned %d buckets, want 3: %#v", len(got), got)
	}
	if got[0].Period != "current" || got[0].Reason != "no_retained_record_unknown" || got[0].Pairs != 2 || got[0].Jobs != 2 || got[0].Users != 1 || got[0].Percentage != 66.67 {
		t.Fatalf("unexpected current unknown bucket: %#v", got[0])
	}
	if got[1].Reason != "job_sample_without_summary" || got[1].Percentage != 33.33 {
		t.Fatalf("unexpected current sample bucket: %#v", got[1])
	}
	if got[2].Period != "previous" || got[2].Reason != "user_identity_missing" || got[2].Users != 0 || got[2].Percentage != 100 {
		t.Fatalf("unexpected previous bucket: %#v", got[2])
	}
	if got[0].FirstAlertAt == nil || !got[0].FirstAlertAt.Equal(first) || got[0].LastAlertAt == nil || !got[0].LastAlertAt.Equal(last) {
		t.Fatalf("unexpected alert time bounds: %#v", got[0])
	}
}

func TestAnalysisDashboardPanelErrorsAreNotKeptInLongCache(t *testing.T) {
	if !analysisDashboardHasPanelErrors(AnalysisDashboardResponse{Panels: []AnalysisPanelResult{{Status: " error "}}}) {
		t.Fatal("error panel should invalidate a long-lived cached dashboard")
	}
	if analysisDashboardHasPanelErrors(AnalysisDashboardResponse{Panels: []AnalysisPanelResult{{Status: "ok"}, {Status: "no_data"}}}) {
		t.Fatal("non-error panel statuses should remain cacheable")
	}
	if analysisPanelErrorCacheTTL >= analysisCacheTTL(AnalysisTemplate{Cache: AnalysisCacheConfig{TTLSeconds: 3600}}, "24h") {
		t.Fatal("error responses must have a shorter cache lifetime")
	}
}

func TestAlertTrendBucket(t *testing.T) {
	to := time.Date(2026, 9, 4, 10, 0, 0, 0, time.Local)
	tests := []struct {
		name      string
		duration  time.Duration
		wantUnit  string
		wantStep  string
		wantLabel string
	}{
		{name: "short range uses days", duration: 30 * 24 * time.Hour, wantUnit: "day", wantStep: "1 day", wantLabel: "MM-DD"},
		{name: "medium range uses weeks", duration: 180 * 24 * time.Hour, wantUnit: "week", wantStep: "1 week", wantLabel: "YYYY-MM-DD"},
		{name: "long range uses months", duration: 365 * 24 * time.Hour, wantUnit: "month", wantStep: "1 month", wantLabel: "YYYY-MM"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			unit, step, label := alertTrendBucket(to.Add(-test.duration), to)
			if unit != test.wantUnit || step != test.wantStep || label != test.wantLabel {
				t.Fatalf("alertTrendBucket() = (%q, %q, %q), want (%q, %q, %q)", unit, step, label, test.wantUnit, test.wantStep, test.wantLabel)
			}
		})
	}
}

func TestAnalysisRateAvailable(t *testing.T) {
	tests := []struct {
		name                          string
		numerator, denominator        float64
		sourceComplete, wantAvailable bool
	}{
		{name: "valid", numerator: 25, denominator: 100, sourceComplete: true, wantAvailable: true},
		{name: "equal counts", numerator: 1, denominator: 1, sourceComplete: true, wantAvailable: true},
		{name: "incomplete source", numerator: 25, denominator: 100, sourceComplete: false, wantAvailable: false},
		{name: "numerator exceeds denominator", numerator: 101, denominator: 100, sourceComplete: true, wantAvailable: false},
		{name: "missing denominator", numerator: 0, denominator: 0, sourceComplete: true, wantAvailable: false},
		{name: "negative numerator", numerator: -1, denominator: 100, sourceComplete: true, wantAvailable: false},
		{name: "nan", numerator: math.NaN(), denominator: 100, sourceComplete: true, wantAvailable: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := analysisRateAvailable(test.numerator, test.denominator, test.sourceComplete); got != test.wantAvailable {
				t.Fatalf("analysisRateAvailable() = %v, want %v", got, test.wantAvailable)
			}
		})
	}
}

func TestRateComparisonFieldsOmitsUnverifiableValues(t *testing.T) {
	fields := rateComparisonFields(78.3, 92.1, false, false, map[string]any{"coverage_complete": false})
	if _, exists := fields["delta"]; exists {
		t.Fatal("unverifiable rates must not produce a comparison delta")
	}
	if fields["previous_value"] != (*float64)(nil) {
		t.Fatalf("previous_value = %#v, want nil", fields["previous_value"])
	}

	fields = rateComparisonFields(10, 20, true, true, nil)
	if got := fields["delta"]; got != float64(-10) {
		t.Fatalf("delta = %#v, want -10", got)
	}
	if got, ok := fields["previous_value"].(*float64); !ok || got == nil || *got != 20 {
		t.Fatalf("previous_value = %#v, want pointer to 20", fields["previous_value"])
	}
}
