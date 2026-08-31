package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestCompareNodeHealthValuesExactAndMissing(t *testing.T) {
	one, two, three := 1.0, 2.0, 3.0
	baseline := map[string]nodeHealthComparisonValue{
		"node01": {Number: &one},
		"node02": {Number: &two},
		"node03": {Texts: []string{"drain", "idle"}},
	}
	candidate := map[string]nodeHealthComparisonValue{
		"node01": {Number: &one},
		"node02": {Number: &three},
		"node04": {Texts: []string{"idle"}},
	}

	matched, mismatched, missingCandidate, missingBaseline, samples := compareNodeHealthValues(baseline, candidate, 10)
	if matched != 1 || mismatched != 1 || missingCandidate != 1 || missingBaseline != 1 {
		t.Fatalf("unexpected counts: matched=%d mismatch=%d missing_candidate=%d missing_baseline=%d", matched, mismatched, missingCandidate, missingBaseline)
	}
	if len(samples) != 3 {
		t.Fatalf("unexpected mismatch samples: %#v", samples)
	}
}

func TestNodeHealthSchedulerCandidates(t *testing.T) {
	variables := []models.PlatformVariable{
		{Key: "node.other", Priority: 1, Config: models.JSONB{"runtime_type": "node_health"}},
		{Key: "node.scheduler.second", Priority: 20, Config: models.JSONB{"migration_group": nodeHealthSchedulerMigrationGroup}},
		{Key: "node.scheduler.first", Priority: 10, Config: models.JSONB{"migration_group": nodeHealthSchedulerMigrationGroup}},
	}
	result := nodeHealthSchedulerCandidates(variables)
	if len(result) != 2 || result[0].Key != "node.scheduler.first" || result[1].Key != "node.scheduler.second" {
		t.Fatalf("unexpected candidates: %#v", result)
	}
}

func TestCompareNodeHealthValuesTreatsTwoEmptySidesAsNoDifference(t *testing.T) {
	matched, mismatched, missingCandidate, missingBaseline, samples := compareNodeHealthValues(
		map[string]nodeHealthComparisonValue{}, map[string]nodeHealthComparisonValue{}, 10,
	)
	if matched != 0 || mismatched != 0 || missingCandidate != 0 || missingBaseline != 0 || len(samples) != 0 {
		t.Fatalf("empty comparison should have no row differences")
	}
}
