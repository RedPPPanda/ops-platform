package jobs

import (
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

func TestBuildNodeRiskDiagnosticSummarySeparatesCriticalBatchesAndQuality(t *testing.T) {
	now := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)
	incident := func(at time.Time, incidentID, node, transition string, users, notified []string) models.ExtensionShadowSupplementObservation {
		return models.ExtensionShadowSupplementObservation{
			ClusterID:  25,
			IncidentID: incidentID,
			ObservedAt: at,
			Data: models.JSONB{
				"incident_state": models.JSONB{"incident_id": incidentID, "state": "active"},
				"node_risk": models.JSONB{
					"critical": true, "affected_users": users, "new_notification_users": notified, "transition": transition,
				},
				"notification_batches": []any{
					models.JSONB{"group_key": "25:alice", "users": []any{"alice"}},
					models.JSONB{"group_key": "25:bob", "users": []any{"bob"}},
				},
			},
		}
	}
	rows := []models.ExtensionShadowSupplementObservation{
		incident(now.Add(-10*time.Minute), "i-1", "cnode01", "created", []string{"alice", "bob"}, []string{"alice", "bob"}),
		incident(now.Add(-5*time.Minute), "i-1", "cnode01", "continued", []string{"alice", "bob"}, nil),
	}
	delete(rows[1].Data, "notification_batches")
	executions := []models.ExtensionShadowSupplementObservation{{
		ClusterID: 25, ObservedAt: now.Add(-5 * time.Minute), Data: models.JSONB{
			"stats": models.JSONB{"partial_data": 0, "query_failed": 0},
		}}, {
		ClusterID: 25, ObservedAt: now.Add(-10 * time.Minute), Data: models.JSONB{
			"stats": models.JSONB{"partial_data": 1, "query_failed": 1},
		},
	}}

	result := buildNodeRiskDiagnosticSummary(now.Add(-time.Hour), now, rows, executions, nil)
	if got := result["critical_incident_count"]; got != 1 {
		t.Fatalf("critical incident count = %v, want 1", got)
	}
	if got := result["theoretical_notification_batches"]; got != 2 {
		t.Fatalf("notification batches = %v, want 2", got)
	}
	if got := result["unique_affected_users"]; got != 2 {
		t.Fatalf("affected users = %v, want 2", got)
	}
	if got := result["partial_data_count"]; got != 1 {
		t.Fatalf("partial count = %v, want 1", got)
	}
	if got := result["query_failure_count"]; got != 1 {
		t.Fatalf("query failure count = %v, want 1", got)
	}
}

func TestSupplementQualityFlagsDoNotTreatHealthyQualityAsPartial(t *testing.T) {
	result := extensions.ShadowSupplementResult{Stats: models.JSONB{"partial_data": 0, "data_quality_blocked": 0}}
	if supplementHasPartialData(result) {
		t.Fatal("healthy supplement must not be marked partial")
	}
	result.Stats["query_failed"] = 1
	if !supplementHasQueryFailure(result) {
		t.Fatal("query failure statistic was not detected")
	}
}

func TestDiagnosticStatsRecognizePrefixedQueryCounters(t *testing.T) {
	stats := models.JSONB{
		"query_query_failed":              1,
		"query_oom_evidence_query_failed": 0,
		"data_quality_blocked":            0,
	}
	if !diagnosticStatsPositive(stats, "query_failed") {
		t.Fatal("prefixed query failure statistic was not detected")
	}
	if diagnosticStatsPositive(stats, "oom_evidence_query_failed") {
		t.Fatal("zero prefixed auxiliary query failure must not be detected")
	}
}

func TestNodeRiskDiagnosticUsesNodeQualityForPartialFlag(t *testing.T) {
	record := extensions.ShadowSupplementRecord{
		ClusterID:  25,
		ObjectType: "slurm_node",
		ObjectIdentity: extensions.ObjectIdentity{Key: "node-key", Fields: models.JSONB{
			"cluster_id": 25, "node": "cnode01", "instance": "instance-cnode01",
		}},
		Data: models.JSONB{"node_risk": models.JSONB{
			"node_quality_usable": true, "audience_quality_usable": false,
			"contributor_quality_usable": false, "audience_incomplete": true,
			"contributor_incomplete": true, "query_failure": false,
		}},
	}
	supplement := extensions.ShadowSupplementResult{
		Key: "slurm-node-risk", ComparisonPhase: extensions.ShadowComparisonPhasePreSend,
		ComparedAt: time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC),
		Stats:      models.JSONB{"partial_data": 1, "query_failed": 1},
	}
	data := diagnosticRecordData(record, supplement, "success", nil)
	if boolFromDiagnostic(data["partial_data"]) || boolFromDiagnostic(data["query_failure"]) {
		t.Fatalf("audience/contributor partial contaminated node telemetry: %#v", data)
	}
	if !boolFromDiagnostic(data["audience_incomplete"]) || !boolFromDiagnostic(data["contributor_incomplete"]) {
		t.Fatalf("layered quality flags were not preserved: %#v", data)
	}
}
