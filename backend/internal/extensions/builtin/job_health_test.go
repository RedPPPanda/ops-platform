package builtin

import (
	"context"
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

type fakeJobHealthDataSource struct {
	result extensions.JobHealthQueryResult
	query  extensions.JobHealthQuery
}

func (source *fakeJobHealthDataSource) Query(_ context.Context, query extensions.JobHealthQuery) (extensions.JobHealthQueryResult, error) {
	source.query = query
	return source.result, nil
}

type fakeJobHealthObservationSource struct {
	result extensions.JobHealthObservationResult
	query  extensions.JobHealthObservationQuery
}

func (source *fakeJobHealthObservationSource) ObserveJobs(_ context.Context, query extensions.JobHealthObservationQuery) (extensions.JobHealthObservationResult, error) {
	source.query = query
	return source.result, nil
}

func TestJobHealthProviderUsesStableDisplayJobIdentity(t *testing.T) {
	now := time.Date(2026, 9, 14, 3, 0, 0, 0, time.UTC)
	source := &fakeJobHealthDataSource{result: extensions.JobHealthQueryResult{
		Records: []extensions.JobHealthAlertRecord{
			{
				Rule: models.AlertRule{
					Key:           "job-health-overloaded-sustained",
					DefinitionKey: "job-health-overloaded-sustained",
					Severity:      "warning",
					Description:   "作业资源使用超额",
				},
				Event: models.AlertEvent{
					ID:        42,
					ClusterID: 25,
					Severity:  "warning",
					Message:   "作业持续超额",
					Labels:    models.JSONB{"job_id": "internal-123", "array_display_id": "123_7", "node": "cnode01"},
				},
				Job: models.JobCurrent{
					ClusterID: 25,
					JobID:     "123_7",
					User:      "alice",
					JobName:   "train",
					Partition: "gpu",
					Cluster:   models.Cluster{ID: 25, Code: "hanhai25"},
				},
				JobID:      "123_7",
				ObservedAt: now,
			},
		},
	}}
	provider := NewJobHealthProvider()
	request := extensions.EvaluationRequest{
		ExtensionKey: JobHealthExtensionKey,
		Now:          now,
		Config: models.JSONB{
			"query":  models.JSONB{"rule_keys": []any{"job-health-overloaded-sustained"}},
			"source": models.JSONB{"cluster_codes": []any{"hanhai25"}},
			"policy": models.JSONB{"max_data_age_seconds": 300},
		},
		Runtime: extensions.Runtime{JobHealth: source},
	}

	result, err := provider.Evaluate(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 {
		t.Fatalf("findings = %d, want 1", len(result.Findings))
	}
	finding := result.Findings[0]
	if finding.Identity.ClusterID != 25 || finding.Identity.ObjectKey != "123_7" {
		t.Fatalf("unexpected finding identity: %#v", finding.Identity)
	}
	if finding.DisplayID != "123_7" || finding.Identity.SubjectKey != "alice" {
		t.Fatalf("unexpected display or subject identity: %#v", finding)
	}
	if finding.Evidence["job_id"] != "123_7" || finding.Evidence["cluster_code"] != "hanhai25" {
		t.Fatalf("unexpected finding evidence: %#v", finding.Evidence)
	}
	if finding.DedupKey != "automation:cooldown:job-health-email:v1:hanhai25:123_7:job-health-overloaded-sustained" {
		t.Fatalf("unexpected legacy-compatible dedup key: %q", finding.DedupKey)
	}
	if len(source.query.RuleKeys) != 1 || source.query.RuleKeys[0] != "job-health-overloaded-sustained" {
		t.Fatalf("provider did not pass configured rule keys: %#v", source.query)
	}
	if len(source.query.ClusterCodes) != 1 || source.query.ClusterCodes[0] != "hanhai25" {
		t.Fatalf("provider did not pass configured cluster scope: %#v", source.query)
	}
}

func TestJobHealthProviderDropsIncompleteFindingContext(t *testing.T) {
	now := time.Date(2026, 9, 14, 3, 0, 0, 0, time.UTC)
	source := &fakeJobHealthDataSource{result: extensions.JobHealthQueryResult{
		Records: []extensions.JobHealthAlertRecord{
			{JobID: "123", Job: models.JobCurrent{ClusterID: 1, User: ""}, ObservedAt: now},
			{JobID: "", Job: models.JobCurrent{ClusterID: 1, User: "alice"}, ObservedAt: now},
		},
	}}
	result, err := NewJobHealthProvider().Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: JobHealthExtensionKey,
		Now:          now,
		Runtime:      extensions.Runtime{JobHealth: source},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 0 {
		t.Fatalf("incomplete records must not become findings: %#v", result.Findings)
	}
}

func TestJobHealthProviderRequiresDataSourceCapability(t *testing.T) {
	_, err := NewJobHealthProvider().Evaluate(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: JobHealthExtensionKey,
		Now:          time.Now().UTC(),
	})
	if err == nil {
		t.Fatal("expected missing job health data source capability to fail")
	}
}

func TestJobHealthProviderEmitsFactsAndBuildsIndependentRules(t *testing.T) {
	now := time.Date(2026, 9, 14, 3, 0, 0, 0, time.UTC)
	idleRatio := 0.75
	duration := 0.0
	source := &fakeJobHealthObservationSource{result: extensions.JobHealthObservationResult{Records: []extensions.JobHealthObservationRecord{{
		Job:         models.JobCurrent{ClusterID: 25, User: "alice", JobName: "train", Partition: "gpu", State: "RUNNING", ElapsedSeconds: floatPointer(21600)},
		ClusterCode: "hanhai25", DisplayJobID: "123_7", InternalJobID: "12400", JobState: "RUNNING",
		CPUUsageCores: 2, MemoryBytes: 1024, ProcessCount: 3, IdleRatio: &idleRatio, IdleSampleCount: 60, IdleCoverageSeconds: 21600,
		HealthStatus: "normal", OverloadedDurationSec: &duration, SourceTimestamp: now,
		Quality: extensions.DataQuality{Status: extensions.DataQualityOK}, IdleQuality: extensions.DataQuality{Status: extensions.DataQualityOK}, HealthQuality: extensions.DataQuality{Status: extensions.DataQualityOK},
	}}}}
	provider := NewJobHealthProvider()
	result, err := provider.Observe(context.Background(), extensions.ObservationRequest{
		ExtensionKey: JobHealthExtensionKey, Now: now, Runtime: extensions.Runtime{JobHealthObservations: source},
		Config: models.JSONB{"query": models.JSONB{"rule_keys": []any{jobHealthIdleRuleKey}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Observations) != 10 {
		t.Fatalf("observations = %d, want factual/derived observation set", len(result.Observations))
	}
	rules, err := provider.BuildRuleDefinitions(models.JSONB{})
	if err != nil || len(rules) != 2 {
		t.Fatalf("rules = %#v, err=%v", rules, err)
	}
	if rules[0].Key != jobHealthIdleRuleKey || len(rules[0].Conditions) < 4 || rules[1].Key != jobHealthOverloadedRuleKey {
		t.Fatalf("unexpected public Job Health rules: %#v", rules)
	}
	if rules[0].MaxAgeSeconds != 0 || rules[1].MaxAgeSeconds != 0 {
		t.Fatalf("historical-window rules must rely on observation quality/coverage rather than a uniform source max age: idle=%d overloaded=%d", rules[0].MaxAgeSeconds, rules[1].MaxAgeSeconds)
	}
	for _, observation := range result.Observations {
		if observation.ObjectIdentity.Fields["job_id"] != "123_7" || observation.ObjectIdentity.Fields["internal_job_id"] != "12400" {
			t.Fatalf("array identity was not preserved: %#v", observation.ObjectIdentity)
		}
	}
}

func floatPointer(value float64) *float64 { return &value }
