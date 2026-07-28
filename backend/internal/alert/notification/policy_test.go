package notification

import (
	"reflect"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestPolicyMatchesAllConfiguredSelectors(t *testing.T) {
	event := models.AlertEvent{
		Severity:  "critical",
		Status:    "firing",
		MetricKey: "job_idle_ratio",
		Hostname:  "compute-01",
		AlertRule: models.AlertRule{Key: "job-idle", DefinitionKey: "job-idle-default"},
		Cluster:   models.Cluster{Code: "hanhai"},
	}
	policy := models.AlertNotificationPolicy{Match: models.JSONB{
		"severity":     []any{"critical"},
		"status":       []any{"firing"},
		"rule_key":     []any{"job-idle-default"},
		"cluster_code": []any{"hanhai"},
		"hostname":     []any{"compute-01"},
	}}

	if !PolicyMatches(policy, event) {
		t.Fatal("expected event to match every selector")
	}
	policy.Match["severity"] = []any{"warning"}
	if PolicyMatches(policy, event) {
		t.Fatal("expected mismatched severity to reject event")
	}
}

func TestPolicyMatchesTreatsMissingAndEmptySelectorsAsWildcards(t *testing.T) {
	event := models.AlertEvent{Severity: "warning"}
	for _, match := range []models.JSONB{nil, {}, {"severity": []any{}}} {
		if !PolicyMatches(models.AlertNotificationPolicy{Match: match}, event) {
			t.Fatalf("expected wildcard match for %#v", match)
		}
	}
}

func TestActionAllowedDefaultsToFiring(t *testing.T) {
	if !ActionAllowed("email", nil, "firing") {
		t.Fatal("expected default route to allow firing")
	}
	if ActionAllowed("email", nil, "resolved") {
		t.Fatal("expected default route to reject resolved")
	}
	if !ActionAllowed("email", map[string]struct{}{"resolved": {}}, "resolved") {
		t.Fatal("expected explicit resolved action to be allowed")
	}
	if ActionAllowed("", map[string]struct{}{"firing": {}}, "firing") {
		t.Fatal("expected route without channel to be rejected")
	}
}

func TestParseAggregationDefaultsAndRuleFiltering(t *testing.T) {
	config := ParseAggregation(models.JSONB{"enabled": "true"})
	if !config.Enabled || config.DelaySeconds != 300 {
		t.Fatalf("unexpected defaults: %#v", config)
	}
	if !reflect.DeepEqual(config.GroupBy, []string{"cluster", "user", "rule_key"}) {
		t.Fatalf("group_by = %#v", config.GroupBy)
	}

	config = ParseAggregation(models.JSONB{
		"enabled":       true,
		"delay_seconds": "60",
		"group_by":      "cluster, severity",
		"rule_keys":     []any{"job-idle"},
	})
	if config.DelaySeconds != 60 || !reflect.DeepEqual(config.GroupBy, []string{"cluster", "severity"}) {
		t.Fatalf("unexpected parsed config: %#v", config)
	}
	if !AggregationApplies(config, models.AlertEvent{AlertRule: models.AlertRule{Key: "job-idle"}}) {
		t.Fatal("expected configured rule to use aggregation")
	}
	if AggregationApplies(config, models.AlertEvent{AlertRule: models.AlertRule{Key: "other"}}) {
		t.Fatal("expected other rule to skip aggregation")
	}
}

func TestDigestReadyUsesFirstAvailableEventTime(t *testing.T) {
	now := time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC)
	config := Aggregation{Enabled: true, DelaySeconds: 300}
	if !DigestReady(models.AlertEvent{FirstFiredAt: now.Add(-5 * time.Minute)}, config, now) {
		t.Fatal("expected digest to be ready at delay boundary")
	}
	if DigestReady(models.AlertEvent{CreatedAt: now.Add(-4 * time.Minute)}, config, now) {
		t.Fatal("expected digest to wait for configured delay")
	}
}
