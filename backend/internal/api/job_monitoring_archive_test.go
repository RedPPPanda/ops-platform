package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

func TestDeduplicateJobMonitoringItemsKeepsNewestAndArraySiblings(t *testing.T) {
	older := time.Date(2026, 9, 29, 10, 0, 0, 0, time.UTC)
	newer := older.Add(time.Minute)
	items := []JobMonitoringItem{
		{JobID: " 101 ", ObservedAt: &older},
		{JobID: "101", ObservedAt: &newer},
		{JobID: "12345_1", ObservedAt: &newer},
		{JobID: "12345_2", ObservedAt: &newer},
		{JobID: "", ObservedAt: &newer},
	}

	result := deduplicateJobMonitoringItems(items)
	if len(result) != 3 {
		t.Fatalf("deduplicated item count = %d, want 3", len(result))
	}
	if result[0].JobID != "101" || result[0].ObservedAt == nil || !result[0].ObservedAt.Equal(newer) {
		t.Fatalf("duplicate job did not keep newest observation: %#v", result[0])
	}
	if result[1].JobID != "12345_1" || result[2].JobID != "12345_2" {
		t.Fatalf("array task identities were merged: %#v", result)
	}
}

func TestShouldReopenMissingSyntheticTerminalOnlyWithCorroboratedSourceIdentity(t *testing.T) {
	submit := time.Date(2026, 10, 9, 9, 17, 53, 0, time.UTC)
	start := submit.Add(15 * time.Second)
	observed := start.Add(30 * time.Second)
	stateObserved := observed.Add(-5 * time.Second)
	allocatedCPU := 32.0
	existing := models.JobCurrent{
		JobID: "278702_1", State: "ENDED", Terminal: true,
		SubmitTime: &submit, StartTime: &start,
	}
	base := JobMonitoringItem{
		JobID: "278702_1", State: "RUNNING", SubmitTime: &submit, StartTime: &start,
		AllocatedCPU: &allocatedCPU, Processes: 7, Nodes: []string{"anode019"},
		ObservedAt: &observed,
		Values:     models.JSONB{"data_quality.identity": "resolved"},
		SourceStateEvidence: map[string][]jobmonitoring.SourceStateObservation{
			"cluster_info":  {{State: "RUNNING", ObservedAt: stateObserved}},
			"cluster_state": {{State: "RUNNING", ObservedAt: stateObserved}},
		},
		ResourceSampleObservedAt: map[string]time.Time{"processes": stateObserved},
	}
	history := models.JobHistory{FinalState: "ENDED"}
	cloneBase := func() JobMonitoringItem {
		v := base
		v.SourceStateEvidence = map[string][]jobmonitoring.SourceStateObservation{}
		for kind, states := range base.SourceStateEvidence {
			v.SourceStateEvidence[kind] = append([]jobmonitoring.SourceStateObservation(nil), states...)
		}
		return v
	}
	pendingExisting := existing
	pendingExisting.StartTime = nil
	tests := []struct {
		name          string
		item          JobMonitoringItem
		existing      *models.JobCurrent
		history       models.JobHistory
		historyExists bool
		want          bool
	}{
		{name: "corroborated running array task", item: base, history: history, historyExists: true, want: true},
		{name: "scheduler sources disagree", item: func() JobMonitoringItem {
			v := cloneBase()
			v.SourceStateEvidence = map[string][]jobmonitoring.SourceStateObservation{"cluster_info": {{State: "RUNNING", ObservedAt: stateObserved}}, "cluster_state": {{State: "PENDING", ObservedAt: stateObserved}}}
			return v
		}(), history: history, historyExists: true},
		{name: "one scheduler source missing", item: func() JobMonitoringItem { v := cloneBase(); delete(v.SourceStateEvidence, "cluster_state"); return v }(), history: history, historyExists: true},
		{name: "ambiguous source state", item: func() JobMonitoringItem {
			v := cloneBase()
			v.SourceStateEvidence["cluster_info"] = []jobmonitoring.SourceStateObservation{{State: "RUNNING", ObservedAt: stateObserved}, {State: "PENDING", ObservedAt: stateObserved}}
			return v
		}(), history: history, historyExists: true},
		{name: "unresolved identity", item: func() JobMonitoringItem {
			v := cloneBase()
			v.Values = models.JSONB{"data_quality.identity": "identity_mismatch"}
			return v
		}(), history: history, historyExists: true},
		{name: "different array task", item: func() JobMonitoringItem { v := cloneBase(); v.JobID = "278702_2"; return v }(), history: history, historyExists: true},
		{name: "submit changed", item: func() JobMonitoringItem {
			v := cloneBase()
			changed := submit.Add(2 * time.Second)
			v.SubmitTime = &changed
			return v
		}(), history: history, historyExists: true},
		{name: "start changed", item: func() JobMonitoringItem {
			v := cloneBase()
			changed := start.Add(2 * time.Second)
			v.StartTime = &changed
			return v
		}(), history: history, historyExists: true},
		{name: "allocation missing", item: func() JobMonitoringItem { v := cloneBase(); v.AllocatedCPU = nil; return v }(), history: history, historyExists: true},
		{name: "node/process corroboration missing", item: func() JobMonitoringItem { v := cloneBase(); v.Nodes = nil; v.Processes = 0; return v }(), history: history, historyExists: true},
		{name: "real history terminal state", item: base, history: models.JobHistory{FinalState: "COMPLETED"}, historyExists: true},
		{name: "pending exact identity", item: func() JobMonitoringItem {
			v := cloneBase()
			v.State = "PENDING"
			v.StartTime = nil
			v.AllocatedCPU = nil
			v.Nodes = nil
			v.Processes = 0
			v.SourceStateEvidence = map[string][]jobmonitoring.SourceStateObservation{"cluster_info": {{State: "PENDING", ObservedAt: stateObserved}}, "cluster_state": {{State: "PENDING", ObservedAt: stateObserved}}}
			return v
		}(), existing: &pendingExisting, history: history, historyExists: true, want: true},
		{name: "pending with start time", item: func() JobMonitoringItem {
			v := cloneBase()
			v.State = "PENDING"
			v.SourceStateEvidence = map[string][]jobmonitoring.SourceStateObservation{"cluster_info": {{State: "PENDING", ObservedAt: stateObserved}}, "cluster_state": {{State: "PENDING", ObservedAt: stateObserved}}}
			return v
		}(), history: history, historyExists: true},
		{name: "unsupported source state", item: func() JobMonitoringItem {
			v := cloneBase()
			v.State = "SUSPENDED"
			v.SourceStateEvidence = map[string][]jobmonitoring.SourceStateObservation{"cluster_info": {{State: "SUSPENDED", ObservedAt: stateObserved}}, "cluster_state": {{State: "SUSPENDED", ObservedAt: stateObserved}}}
			return v
		}(), history: history, historyExists: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			current := existing
			if test.existing != nil {
				current = *test.existing
			}
			if got := shouldReopenMissingTerminalJob(current, test.item, test.history, test.historyExists); got != test.want {
				t.Fatalf("shouldReopenMissingTerminalJob() = %v, want %v", got, test.want)
			}
		})
	}
}
