package jobmonitoring

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestRepositoryEmptyLookupsDoNotRequireDatabase(t *testing.T) {
	repository := NewRepository(nil)
	currents, err := repository.FindCurrents(1, nil)
	if err != nil || len(currents) != 0 {
		t.Fatalf("FindCurrents() = (%#v, %v)", currents, err)
	}
	historyTimes, err := repository.LatestHistorySampleTimes(1, nil)
	if err != nil || len(historyTimes) != 0 {
		t.Fatalf("LatestHistorySampleTimes() = (%#v, %v)", historyTimes, err)
	}
	nodeTimes, err := repository.LatestNodeHistorySampleTimes(1, nil)
	if err != nil || len(nodeTimes) != 0 {
		t.Fatalf("LatestNodeHistorySampleTimes() = (%#v, %v)", nodeTimes, err)
	}
	if err := repository.UpsertCurrents(nil); err != nil {
		t.Fatalf("UpsertCurrents(nil) error = %v", err)
	}
	if err := repository.SaveBackfillSamples(nil, nil); err != nil {
		t.Fatalf("SaveBackfillSamples(nil, nil) error = %v", err)
	}
	evidence, err := repository.FindIdleWindowEvidence(1, nil, time.Now(), IdleWindowRule{})
	if err != nil || len(evidence) != 0 {
		t.Fatalf("FindIdleWindowEvidence() = (%#v, %v)", evidence, err)
	}
	current, err := repository.FindJobCurrent(1, "")
	if err != nil || current != nil {
		t.Fatalf("FindJobCurrent(empty) = (%#v, %v)", current, err)
	}
	history, err := repository.FindJobHistory(1, "")
	if err != nil || history != nil {
		t.Fatalf("FindJobHistory(empty) = (%#v, %v)", history, err)
	}
	nodeNames, err := repository.FindRecentJobNodeNames(1, "", 500)
	if err != nil || len(nodeNames) != 0 {
		t.Fatalf("FindRecentJobNodeNames(empty) = (%#v, %v)", nodeNames, err)
	}
	nodeHistory, err := repository.FindJobNodeHistorySamples(JobNodeHistorySampleQuery{ClusterID: 1, Limit: 20})
	if err != nil || len(nodeHistory) != 0 {
		t.Fatalf("FindJobNodeHistorySamples(empty) = (%#v, %v)", nodeHistory, err)
	}
	cluster, err := repository.FindCluster(0)
	if err != nil || cluster != nil {
		t.Fatalf("FindCluster(0) = (%#v, %v)", cluster, err)
	}
	dataSource, err := repository.FindPrometheusDataSource(0)
	if err != nil || dataSource != nil {
		t.Fatalf("FindPrometheusDataSource(0) = (%#v, %v)", dataSource, err)
	}
}

func TestNodeSampleKeySeparatesJobAndNode(t *testing.T) {
	if NodeSampleKey("12", "node-3") == NodeSampleKey("1", "2node-3") {
		t.Fatal("expected composite sample keys to remain distinct")
	}
}

func TestIsSyntheticMissingTerminalRequiresMissingSourceProvenance(t *testing.T) {
	for _, test := range []struct {
		name   string
		state  string
		values models.JSONB
		want   bool
	}{
		{name: "explicit marker", state: "ENDED", values: models.JSONB{"archive.synthetic_terminal_source": "missing_current_snapshot"}, want: true},
		{name: "legacy unmarked ended", state: "ENDED", values: models.JSONB{}, want: true},
		{name: "accounting final is authoritative", state: "ENDED", values: models.JSONB{"accounting.final_state": "COMPLETED"}},
		{name: "different marker", state: "ENDED", values: models.JSONB{"archive.synthetic_terminal_source": "accounting"}},
		{name: "real terminal state", state: "COMPLETED", values: models.JSONB{"archive.synthetic_terminal_source": "missing_current_snapshot"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := IsSyntheticMissingTerminal(test.state, test.values); got != test.want {
				t.Fatalf("IsSyntheticMissingTerminal() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestHistoriesEqualComparesPersistedBusinessFields(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	base := models.JobHistory{
		ClusterID: 1, JobID: "42", User: "alice", FinalState: "COMPLETED",
		EndObservedAt: now, FirstObservedAt: now.Add(-time.Hour), LastSeenAt: now,
		Labels: models.JSONB{"partition": "compute"}, Values: models.JSONB{"cpu": 80.0},
	}
	same := base
	same.ID = 99
	same.CreatedAt = now.Add(time.Minute)
	if !historiesEqual(base, same) {
		t.Fatal("database identity fields should not force a history update")
	}
	changed := base
	changed.Values = models.JSONB{"cpu": 81.0}
	if historiesEqual(base, changed) {
		t.Fatal("changed archived values must force a history update")
	}
}

func TestPreserveSyntheticTerminalAuditValuesOnLaterRealHistory(t *testing.T) {
	existing := models.JobHistory{Values: models.JSONB{
		"archive.synthetic_terminal_source":          "missing_current_snapshot",
		"archive.synthetic_terminal_superseded":      true,
		"archive.synthetic_terminal_recovered_state": "RUNNING",
		"unrelated": "old",
	}}
	next := models.JobHistory{FinalState: "COMPLETED", Values: models.JSONB{"cpu": 12.0}}
	preserveSyntheticTerminalAuditValues(&next, existing)
	if next.Values["archive.synthetic_terminal_superseded"] != true || next.Values["archive.synthetic_terminal_recovered_state"] != "RUNNING" {
		t.Fatalf("synthetic terminal audit was not retained: %#v", next.Values)
	}
	if _, copied := next.Values["unrelated"]; copied {
		t.Fatalf("unrelated previous values should not be copied: %#v", next.Values)
	}
}
