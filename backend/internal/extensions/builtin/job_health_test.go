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
