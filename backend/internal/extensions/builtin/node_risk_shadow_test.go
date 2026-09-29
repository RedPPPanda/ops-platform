package builtin

import (
	"context"
	"testing"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

func nodeRiskTestRecord(now time.Time, usage, usage10mAgo float64, predictive bool, jobs ...extensions.SlurmOOMNodeRiskJob) extensions.SlurmOOMNodeRiskRecord {
	return extensions.SlurmOOMNodeRiskRecord{
		ClusterID:                  25,
		ClusterCode:                "hanhai25",
		Node:                       "cnode01",
		Instance:                   "instance-cnode01",
		CurrentUsageRatio:          float64Pointer(usage),
		UsageRatio10mAgo:           float64Pointer(usage10mAgo),
		CurrentUsageObservedAt:     now,
		UsageRatio10mAgoObservedAt: now.Add(-10 * time.Minute),
		Predictive:                 predictive,
		Reliable:                   true,
		Jobs:                       jobs,
	}
}

func nodeRiskTestJob(jobID, user string, memory float64) extensions.SlurmOOMNodeRiskJob {
	return extensions.SlurmOOMNodeRiskJob{
		ClusterID: 25, ClusterCode: "hanhai25", Node: "cnode01", Instance: "instance-cnode01",
		JobID: jobID, InternalJobID: jobID, User: user, JobName: "train", Partition: "gpu",
		CurrentMemoryBytes: memory, Growth5mBytes: 2, Growth10mBytes: 4, Growth10mPerSecond: 4 / 600,
	}
}

func float64Pointer(value float64) *float64 { return &value }

func evaluateNodeRiskSupplement(t *testing.T, provider *SlurmOOMRiskProvider, source *countingOOMSource, state *providerTestStateStore, now time.Time) extensions.ShadowSupplementResult {
	t.Helper()
	result, err := provider.BuildShadowSupplement(context.Background(), extensions.EvaluationRequest{
		ExtensionKey: SlurmOOMRiskExtensionKey,
		Config:       models.JSONB{"policy": models.JSONB{"enabled": true}},
		Now:          now,
		Runtime:      extensions.Runtime{SlurmOOMRisk: source, State: state},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := extensions.PersistShadowSupplementResult(context.Background(), state, SlurmOOMRiskExtensionKey, result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSlurmNodeRiskCriticalUsesNodeRuleAndAffectedAudience(t *testing.T) {
	now := time.Date(2026, 9, 18, 10, 0, 0, 0, time.UTC)
	source := &countingOOMSource{result: extensions.SlurmOOMRiskQueryResult{NodeRisks: []extensions.SlurmOOMNodeRiskRecord{
		nodeRiskTestRecord(now, 0.91, 0.85, true,
			nodeRiskTestJob("job-a", "alice", 10),
			nodeRiskTestJob("job-b", "alice", 8),
			nodeRiskTestJob("job-c", "bob", 1)),
	}}}
	state := newProviderTestStateStore()
	result := evaluateNodeRiskSupplement(t, NewSlurmOOMRiskProvider(), source, state, now)
	if got := result.Stats["critical_hits"]; got != 1 {
		t.Fatalf("critical node rule result = %v, want 1", got)
	}
	if got := result.Stats["theoretical_notification_batches"]; got != 2 {
		t.Fatalf("affected-user theoretical batches = %v, want 2", got)
	}
	if len(result.Records) != 1 {
		t.Fatalf("node incident records = %d, want 1", len(result.Records))
	}
	nodeRisk := jsonObject(result.Records[0].Data["node_risk"])
	if got := stringList(nodeRisk["new_notification_users"]); len(got) != 2 || got[0] != "alice" || got[1] != "bob" {
		t.Fatalf("critical audience does not include all affected users: %#v", got)
	}
	stateData := nodeIncidentState{}
	if err := jsonRoundTrip(result.Records[0].Data["incident_state"], &stateData); err != nil {
		t.Fatal(err)
	}
	if len(stateData.AffectedJobs) != 3 || len(stateData.AffectedUsers) != 2 || len(stateData.NotifiedUsers) != 2 {
		t.Fatalf("incident audience state is incomplete: %#v", stateData)
	}
}

func TestSlurmNodeRiskIncidentNotifiesOnlyNewAffectedUser(t *testing.T) {
	now := time.Date(2026, 9, 18, 10, 30, 0, 0, time.UTC)
	state := newProviderTestStateStore()
	provider := NewSlurmOOMRiskProvider()
	source := &countingOOMSource{result: extensions.SlurmOOMRiskQueryResult{NodeRisks: []extensions.SlurmOOMNodeRiskRecord{
		nodeRiskTestRecord(now, 0.91, 0.85, true, nodeRiskTestJob("job-a", "alice", 10)),
	}}}
	first := evaluateNodeRiskSupplement(t, provider, source, state, now)
	if first.Stats["theoretical_notification_batches"] != 1 {
		t.Fatalf("first user was not notified once: %#v", first.Stats)
	}

	secondAt := now.Add(5 * time.Minute)
	source.result = extensions.SlurmOOMRiskQueryResult{NodeRisks: []extensions.SlurmOOMNodeRiskRecord{
		nodeRiskTestRecord(secondAt, 0.92, 0.86, true,
			nodeRiskTestJob("job-a", "alice", 12),
			nodeRiskTestJob("job-b", "bob", 3)),
	}}
	second := evaluateNodeRiskSupplement(t, provider, source, state, secondAt)
	if second.Stats["theoretical_notification_batches"] != 1 {
		t.Fatalf("new affected user did not receive exactly one notification: %#v", second.Stats)
	}
	secondRisk := jsonObject(second.Records[0].Data["node_risk"])
	if got := stringList(secondRisk["new_notification_users"]); len(got) != 1 || got[0] != "bob" {
		t.Fatalf("existing user/job change was not suppressed: %#v", got)
	}

	thirdAt := now.Add(10 * time.Minute)
	source.result = extensions.SlurmOOMRiskQueryResult{NodeRisks: []extensions.SlurmOOMNodeRiskRecord{
		nodeRiskTestRecord(thirdAt, 0.93, 0.87, true,
			nodeRiskTestJob("job-a", "alice", 14),
			nodeRiskTestJob("job-b", "bob", 4)),
	}}
	third := evaluateNodeRiskSupplement(t, provider, source, state, thirdAt)
	if third.Stats["theoretical_notification_batches"] != 0 {
		t.Fatalf("incident contributor/job changes caused duplicate notification: %#v", third.Stats)
	}
}

func TestSlurmNodeRiskPredictiveIsRecordedWithoutUserNotification(t *testing.T) {
	now := time.Date(2026, 9, 18, 11, 0, 0, 0, time.UTC)
	source := &countingOOMSource{result: extensions.SlurmOOMRiskQueryResult{NodeRisks: []extensions.SlurmOOMNodeRiskRecord{
		nodeRiskTestRecord(now, 0.75, 0.74, true, nodeRiskTestJob("job-a", "alice", 10)),
	}}}
	result := evaluateNodeRiskSupplement(t, NewSlurmOOMRiskProvider(), source, newProviderTestStateStore(), now)
	if got := result.Stats["predictive_hits"]; got != 1 {
		t.Fatalf("predictive hit = %v, want 1", got)
	}
	if got := result.Stats["critical_hits"]; got != 0 {
		t.Fatalf("predictive-only record became critical: %v", got)
	}
	if got := result.Stats["theoretical_notification_batches"]; got != 0 {
		t.Fatalf("predictive record created user notification batches: %v", got)
	}
}

func TestSlurmNodeRiskAudiencePartialStillAdvancesNodeIncidentWithoutAudienceNotification(t *testing.T) {
	now := time.Date(2026, 9, 18, 11, 30, 0, 0, time.UTC)
	source := &countingOOMSource{result: extensions.SlurmOOMRiskQueryResult{
		NodeRisks: []extensions.SlurmOOMNodeRiskRecord{
			nodeRiskTestRecord(now, 0.96, 0.88, true, nodeRiskTestJob("job-a", "alice", 10)),
		},
		NodeRiskQuality: []extensions.DataQuality{{Status: extensions.DataQualityPartial, Code: "node_risk_running_state_incomplete"}},
	}}
	state := newProviderTestStateStore()
	result := evaluateNodeRiskSupplement(t, NewSlurmOOMRiskProvider(), source, state, now)
	if len(result.Records) != 1 || result.Stats["theoretical_notification_batches"] != 0 || len(state.records) != 1 {
		t.Fatalf("audience partial did not preserve node Incident or suppress audience: result=%#v state=%#v", result, state.records)
	}
	nodeRisk := jsonObject(result.Records[0].Data["node_risk"])
	if boolValue(nodeRisk["node_quality_usable"]) != true || boolValue(nodeRisk["audience_quality_usable"]) != false || boolValue(nodeRisk["audience_incomplete"]) != true {
		t.Fatalf("layered quality flags are incorrect: %#v", nodeRisk)
	}
}

func TestSlurmNodeRiskNodeQualityBlocksOnlyTheAffectedNode(t *testing.T) {
	now := time.Date(2026, 9, 18, 11, 45, 0, 0, time.UTC)
	blocked := nodeRiskTestRecord(now, 0.96, 0.88, true, nodeRiskTestJob("job-a", "alice", 10))
	blocked.Quality = &extensions.SlurmOOMNodeRiskQuality{
		NodeQualityUsable: true, AudienceQualityUsable: true, ContributorQualityUsable: true,
	}
	blocked.Quality.NodeQualityUsable = false
	blocked.Quality.NodeQualityReasons = []string{"node_usage_10m_sample_missing"}
	usable := nodeRiskTestRecord(now, 0.96, 0.88, true, nodeRiskTestJob("job-b", "bob", 10))
	usable.Node = "cnode02"
	usable.Instance = "instance-cnode02"
	state := newProviderTestStateStore()
	result := evaluateNodeRiskSupplement(t, NewSlurmOOMRiskProvider(), &countingOOMSource{result: extensions.SlurmOOMRiskQueryResult{
		NodeRisks: []extensions.SlurmOOMNodeRiskRecord{blocked, usable},
	}}, state, now)
	if len(result.Diagnostics) != 2 || len(result.Records) != 1 {
		t.Fatalf("node quality was not scoped to one node: diagnostics=%d records=%d", len(result.Diagnostics), len(result.Records))
	}
	if got := result.Stats["blocked_nodes"]; got != 1 {
		t.Fatalf("blocked node count = %v, want 1", got)
	}
	if fields := result.Records[0].ObjectIdentity.Fields; fields["node"] != "cnode02" {
		t.Fatalf("usable node was not evaluated: %#v", fields)
	}
}

func TestSlurmNodeRiskUnlocalizedAudienceQualityDoesNotBroadcast(t *testing.T) {
	now := time.Date(2026, 9, 18, 12, 15, 0, 0, time.UTC)
	first := nodeRiskTestRecord(now, 0.70, 0.69, false, nodeRiskTestJob("job-a", "alice", 10))
	second := nodeRiskTestRecord(now, 0.70, 0.69, false, nodeRiskTestJob("job-b", "bob", 10))
	second.Node = "cnode02"
	second.Instance = "instance-cnode02"
	result := evaluateNodeRiskSupplement(t, NewSlurmOOMRiskProvider(), &countingOOMSource{result: extensions.SlurmOOMRiskQueryResult{
		NodeRisks: []extensions.SlurmOOMNodeRiskRecord{first, second},
		NodeRiskQuality: []extensions.DataQuality{{
			Status: extensions.DataQualityPartial,
			Code:   "node_risk_running_job_allocation_missing",
			Scope:  models.JSONB{"cluster_id": uint(25), "unlocalized": true, "object_type": "audience"},
		}},
	}}, newProviderTestStateStore(), now)
	if len(result.Diagnostics) != 2 {
		t.Fatalf("diagnostics = %d, want 2", len(result.Diagnostics))
	}
	for _, diagnostic := range result.Diagnostics {
		nodeRisk := jsonObject(diagnostic.Data["node_risk"])
		if boolValue(nodeRisk["audience_incomplete"]) {
			t.Fatalf("unlocalized audience quality was broadcast to node: %#v", nodeRisk)
		}
	}
}

func TestSlurmNodeRiskD2CloseAndReopenPersistsIncidentLifecycle(t *testing.T) {
	now := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)
	state := newProviderTestStateStore()
	provider := NewSlurmOOMRiskProvider()
	source := &countingOOMSource{}

	source.result = extensions.SlurmOOMRiskQueryResult{NodeRisks: []extensions.SlurmOOMNodeRiskRecord{
		nodeRiskTestRecord(now, 0.91, 0.85, true, nodeRiskTestJob("job-a", "alice", 10)),
	}}
	first := evaluateNodeRiskSupplement(t, provider, source, state, now)
	firstState := nodeIncidentState{}
	if err := jsonRoundTrip(first.Records[0].Data["incident_state"], &firstState); err != nil {
		t.Fatal(err)
	}
	if firstState.State != "active" || firstState.IncidentID == "" || first.Stats["incident_created"] != 1 {
		t.Fatalf("first critical cycle did not create active incident: %#v", first)
	}

	secondAt := now.Add(5 * time.Minute)
	source.result = extensions.SlurmOOMRiskQueryResult{NodeRisks: []extensions.SlurmOOMNodeRiskRecord{
		nodeRiskTestRecord(secondAt, 0.92, 0.86, true, nodeRiskTestJob("job-a", "alice", 11)),
	}}
	second := evaluateNodeRiskSupplement(t, provider, source, state, secondAt)
	secondState := nodeIncidentState{}
	if err := jsonRoundTrip(second.Records[0].Data["incident_state"], &secondState); err != nil {
		t.Fatal(err)
	}
	if secondState.IncidentID != firstState.IncidentID || secondState.NoRiskCycles != 0 || second.Stats["theoretical_notification_batches"] != 0 {
		t.Fatalf("continuous critical cycle recreated or renotified incident: %#v", second)
	}

	thirdAt := now.Add(10 * time.Minute)
	source.result = extensions.SlurmOOMRiskQueryResult{NodeRisks: []extensions.SlurmOOMNodeRiskRecord{
		nodeRiskTestRecord(thirdAt, 0.79, 0.79, false),
	}}
	third := evaluateNodeRiskSupplement(t, provider, source, state, thirdAt)
	thirdState := nodeIncidentState{}
	if err := jsonRoundTrip(third.Records[0].Data["incident_state"], &thirdState); err != nil {
		t.Fatal(err)
	}
	if thirdState.State != "active" || thirdState.NoRiskCycles != 1 || !thirdState.RecoveredBelow80 {
		t.Fatalf("first no-risk/recovery cycle did not preserve active D2 state: %#v", thirdState)
	}

	fourthAt := now.Add(15 * time.Minute)
	source.result = extensions.SlurmOOMRiskQueryResult{NodeRisks: []extensions.SlurmOOMNodeRiskRecord{
		nodeRiskTestRecord(fourthAt, 0.75, 0.74, false),
	}}
	fourth := evaluateNodeRiskSupplement(t, provider, source, state, fourthAt)
	fourthState := nodeIncidentState{}
	if err := jsonRoundTrip(fourth.Records[0].Data["incident_state"], &fourthState); err != nil {
		t.Fatal(err)
	}
	if fourthState.State != "closed" || fourthState.NoRiskCycles != 2 || fourth.Stats["incident_closed"] != 1 {
		t.Fatalf("D2 did not close after two safe cycles below 80%%: %#v", fourth)
	}

	fifthAt := now.Add(20 * time.Minute)
	source.result = extensions.SlurmOOMRiskQueryResult{NodeRisks: []extensions.SlurmOOMNodeRiskRecord{
		nodeRiskTestRecord(fifthAt, 0.91, 0.84, true, nodeRiskTestJob("job-b", "bob", 9)),
	}}
	fifth := evaluateNodeRiskSupplement(t, provider, source, state, fifthAt)
	fifthState := nodeIncidentState{}
	if err := jsonRoundTrip(fifth.Records[0].Data["incident_state"], &fifthState); err != nil {
		t.Fatal(err)
	}
	if fifthState.State != "active" || fifthState.IncidentID == firstState.IncidentID || fifth.Stats["incident_reopened"] != 1 || fifth.Stats["theoretical_notification_batches"] != 1 {
		t.Fatalf("D2 did not reopen a new incident after closure: %#v", fifth)
	}
}
