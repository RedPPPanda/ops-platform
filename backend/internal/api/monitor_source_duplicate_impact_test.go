package api

import "testing"

func TestAssessMonitorSourceDuplicateGroupShareableOutputs(t *testing.T) {
	group := monitorSourceDuplicateGroup{Members: []monitorSourceDuplicateMember{
		{Key: "a", ValueType: "number", Unit: "B/s", IdentitySignature: "cluster|site", TransformationSignature: "same", OutputFields: []string{"a"}},
		{Key: "b", ValueType: "number", Unit: "B/s", IdentitySignature: "cluster|site", TransformationSignature: "same", OutputFields: []string{"b"}},
	}}
	assessMonitorSourceDuplicateGroup(&group)
	if group.Assessment != "shared_query_candidate_keep_outputs" || !group.SourceSharingCandidate || group.SameOutputFields {
		t.Fatalf("unexpected assessment: %+v", group)
	}
}

func TestAssessMonitorSourceDuplicateGroupRejectsIdentityMismatch(t *testing.T) {
	group := monitorSourceDuplicateGroup{Members: []monitorSourceDuplicateMember{
		{Key: "a", IdentitySignature: "cluster|site", TransformationSignature: "same"},
		{Key: "b", IdentitySignature: "pdisk|site/pdisk", TransformationSignature: "same"},
	}}
	assessMonitorSourceDuplicateGroup(&group)
	if group.Assessment != "keep_separate_identity" || group.SourceSharingCandidate || group.ConsumerMigrationRequired {
		t.Fatalf("unexpected assessment: %+v", group)
	}
}

func TestAssessMonitorSourceDuplicateGroupDefinitionCandidate(t *testing.T) {
	group := monitorSourceDuplicateGroup{Members: []monitorSourceDuplicateMember{
		{Key: "a", Origin: "monitor_definition", IdentitySignature: "job.id", TransformationSignature: "same", OutputFields: []string{"job.id"}},
		{Key: "b", Origin: "monitor_definition", IdentitySignature: "job.id", TransformationSignature: "same", OutputFields: []string{"job.id"}},
	}}
	assessMonitorSourceDuplicateGroup(&group)
	if group.Assessment != "duplicate_definition_candidate" || !group.SourceSharingCandidate {
		t.Fatalf("unexpected assessment: %+v", group)
	}
}
