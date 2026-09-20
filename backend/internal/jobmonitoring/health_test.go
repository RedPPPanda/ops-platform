package jobmonitoring

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

type fakeIdleWindowStore struct {
	rules         []models.AlertRule
	ruleErr       error
	evidence      [][]IdleWindowEvidence
	evidenceErrs  []error
	cutoffs       []time.Time
	observedRules []IdleWindowRule
}

func (store *fakeIdleWindowStore) FindIdleWindowRules(uint) ([]models.AlertRule, error) {
	return store.rules, store.ruleErr
}

func (store *fakeIdleWindowStore) FindIdleWindowEvidence(_ uint, _ []string, cutoff time.Time, rule IdleWindowRule) ([]IdleWindowEvidence, error) {
	index := len(store.cutoffs)
	store.cutoffs = append(store.cutoffs, cutoff)
	store.observedRules = append(store.observedRules, rule)
	if index < len(store.evidenceErrs) && store.evidenceErrs[index] != nil {
		return nil, store.evidenceErrs[index]
	}
	if index < len(store.evidence) {
		return store.evidence[index], nil
	}
	return nil, nil
}

func TestIdleWindowJobIDsSelectsEligibleRunningJobs(t *testing.T) {
	items := []Item{
		{JobID: "1001", State: "running", Health: "normal"},
		{JobID: "1001", State: "RUNNING", Health: "idle"},
		{JobID: "1002", State: "pending", Health: "normal"},
		{JobID: "1003", State: "completing", Health: "overloaded"},
		{JobID: "1004", State: "COMPLETING", Health: "gpu_low"},
		{JobID: "", State: "running", Health: "normal"},
	}

	want := []string{"1001", "1004"}
	if got := IdleWindowJobIDs(items); !reflect.DeepEqual(got, want) {
		t.Fatalf("job IDs = %#v, want %#v", got, want)
	}
}

func TestApplyIdleWindowHealthProjectsEvidence(t *testing.T) {
	first := time.Date(2026, 7, 7, 14, 0, 0, 0, time.UTC)
	last := first.Add(time.Hour)
	item := Item{JobID: "1001", State: "running", Health: "normal", Values: models.JSONB{"job_id": "1001"}}
	evidence := IdleWindowEvidence{
		JobID:           "1001",
		Samples:         10,
		IdleSamples:     6,
		IdleRatio:       0.6,
		CoverageSeconds: 3600,
		FirstObservedAt: first,
		LastObservedAt:  last,
		Rule:            IdleWindowRule{WindowSeconds: 3600, MinSamples: 6, RatioThreshold: 0.6},
	}

	ApplyIdleWindowHealth(&item, evidence)

	if item.Health != "idle" || item.Values["job.health"] != "idle" {
		t.Fatalf("health was not synchronized: %#v", item)
	}
	if item.Values["job.idle_window_samples"] != 10 || item.Values["job.idle_window_coverage_seconds"] != float64(3600) {
		t.Fatalf("evidence was not projected: %#v", item.Values)
	}
	if !strings.Contains(item.HealthMessage, "60.0%") || !strings.Contains(item.HealthMessage, "采样范围") {
		t.Fatalf("unexpected health message: %q", item.HealthMessage)
	}
}

func TestApplyIdleWindowHealthAcceptsNilItem(t *testing.T) {
	ApplyIdleWindowHealth(nil, IdleWindowEvidence{})
}

func TestIdleWindowHealthServiceUsesFirstMatchingRule(t *testing.T) {
	now := time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC)
	store := &fakeIdleWindowStore{
		rules: []models.AlertRule{
			{Selector: models.JSONB{"window_seconds": 1800, "min_samples": 3, "idle_ratio_threshold": 70}},
			{Selector: models.JSONB{"window_seconds": 3600, "min_samples": 6, "idle_ratio_threshold": 80}},
		},
		evidence: [][]IdleWindowEvidence{
			{{JobID: "42", Samples: 4, IdleSamples: 3, IdleRatio: 0.75}},
			{{JobID: "42", Samples: 8, IdleSamples: 7, IdleRatio: 0.875}},
		},
	}
	service := NewIdleWindowHealthService(store)
	service.now = func() time.Time { return now }
	items := []Item{{JobID: "42", State: "RUNNING", Health: "normal"}}

	if err := service.Apply(7, items); err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if items[0].Values["job.idle_window_seconds"] != 1800 {
		t.Fatalf("first matching rule did not win: %#v", items[0].Values)
	}
	if len(store.cutoffs) != 2 || !store.cutoffs[0].Equal(now.Add(-30*time.Minute)) || !store.cutoffs[1].Equal(now.Add(-time.Hour)) {
		t.Fatalf("unexpected rule cutoffs: %#v", store.cutoffs)
	}
}

func TestIdleWindowHealthServiceContinuesAfterRuleQueryError(t *testing.T) {
	store := &fakeIdleWindowStore{
		rules:        []models.AlertRule{{}, {}},
		evidenceErrs: []error{errors.New("history unavailable")},
		evidence:     [][]IdleWindowEvidence{nil, {{JobID: "42", Samples: 6, IdleSamples: 5, IdleRatio: 0.83}}},
	}
	items := []Item{{JobID: "42", State: "RUNNING"}}

	if err := NewIdleWindowHealthService(store).Apply(7, items); err != nil {
		t.Fatalf("Apply() error = %v", err)
	}
	if items[0].Health != "idle" {
		t.Fatalf("later rule did not provide fallback evidence: %#v", items[0])
	}
}

func TestIdleWindowRuleFromAlertRuleNormalizesPercentages(t *testing.T) {
	rule := IdleWindowRuleFromAlertRule(models.AlertRule{Selector: models.JSONB{
		"window_seconds":       "1800",
		"min_samples":          float64(4),
		"idle_ratio_threshold": 75,
		"min_coverage_ratio":   50,
	}})
	if rule.WindowSeconds != 1800 || rule.MinSamples != 4 || rule.RatioThreshold != 0.75 || rule.MinCoverageRatio != 0.5 || rule.MinCoverageSecs != 900 {
		t.Fatalf("normalized rule = %#v", rule)
	}
}
