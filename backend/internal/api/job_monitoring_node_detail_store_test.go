package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

type fakeNodeDetailStore struct {
	variableQuery   jobmonitoring.NodeVariableSampleQuery
	variableSamples []models.PlatformVariableSample
	historyQuery    jobmonitoring.JobNodeHistorySampleQuery
	historySamples  []models.JobNodeHistorySample
}

func (*fakeNodeDetailStore) FindClusterNodes(uint) ([]models.Node, error) {
	return nil, nil
}

func (store *fakeNodeDetailStore) FindNodeVariableSamples(query jobmonitoring.NodeVariableSampleQuery) ([]models.PlatformVariableSample, error) {
	store.variableQuery = query
	return store.variableSamples, nil
}

func (store *fakeNodeDetailStore) FindJobNodeHistorySamples(query jobmonitoring.JobNodeHistorySampleQuery) ([]models.JobNodeHistorySample, error) {
	store.historyQuery = query
	return store.historySamples, nil
}

func TestFillJobNodeDetailCachedValuesUsesInjectedStore(t *testing.T) {
	observedAt := time.Now().UTC()
	value := 80.0
	store := &fakeNodeDetailStore{variableSamples: []models.PlatformVariableSample{{
		NodeID:      uintPointer(7),
		ValueNumber: &value,
		ObservedAt:  observedAt,
		Status:      "normal",
	}}}
	rows := []JobNodeDetailRow{{
		Name:   "node-7",
		Node:   models.Node{ID: 7, Hostname: "node-7"},
		Values: map[string]JobNodeDetailValue{},
	}}
	query := JobMonitoringNodeDetailQuery{
		Key:                "cpu_usage",
		CacheVariableKey:   "node.cpu.usage",
		CacheMaxAgeSeconds: 90,
	}

	if !fillJobNodeDetailCachedValues(store, 3, query, rows, JobMonitoringNodeRelationConfig{}) {
		t.Fatal("expected cached value to fill the row")
	}
	if store.variableQuery.ClusterID != 3 || store.variableQuery.VariableKey != "node.cpu.usage" {
		t.Fatalf("unexpected store query: %#v", store.variableQuery)
	}
	if store.variableQuery.Limit != 8 || store.variableQuery.MaxAge != 90*time.Second {
		t.Fatalf("query bounds were not preserved: %#v", store.variableQuery)
	}
	if got := rows[0].Values["cpu_usage"].Value; got == nil || *got != value {
		t.Fatalf("unexpected cached value: %#v", got)
	}
}

func TestFillJobNodeDetailArchiveFallbackPreservesExistingValues(t *testing.T) {
	observedAt := time.Now().UTC()
	existing := 42.0
	allocatedCPU := 16.0
	store := &fakeNodeDetailStore{historySamples: []models.JobNodeHistorySample{{
		Node:         "node-7",
		CPU:          64,
		AllocatedCPU: &allocatedCPU,
		GRES:         "gpu:2",
		ObservedAt:   observedAt,
	}}}
	rows := []JobNodeDetailRow{{
		Name: "node-7",
		Node: models.Node{ID: 7, Hostname: "node-7"},
		Values: map[string]JobNodeDetailValue{
			"job_node_cpu_cores": {Value: &existing, Status: "normal"},
		},
	}}

	fillJobNodeDetailArchiveFallback(store, 3, "123", rows, JobMonitoringNodeRelationConfig{}, nil)
	if store.historyQuery.NotAfter != nil {
		t.Fatalf("live fallback should query latest history: %#v", store.historyQuery.NotAfter)
	}

	if got := rows[0].Values["job_node_cpu_cores"].Value; got == nil || *got != existing {
		t.Fatalf("archive fallback overwrote existing value: %#v", got)
	}
	if got := rows[0].Values["job_node_cpus_allocated"].Value; got == nil || *got != allocatedCPU {
		t.Fatalf("archive fallback did not fill allocated CPU: %#v", got)
	}
	if got := rows[0].Values["job_node_gres"].Text; got != "gpu:2" {
		t.Fatalf("archive fallback did not fill GRES: %q", got)
	}
}

func TestFillJobNodeDetailArchiveFallbackPassesHistoricalCutoff(t *testing.T) {
	cutoff := time.Now().UTC().Add(-time.Hour)
	store := &fakeNodeDetailStore{}
	rows := []JobNodeDetailRow{{Name: "node-7", Node: models.Node{ID: 7, Hostname: "node-7"}, Values: map[string]JobNodeDetailValue{}}}

	fillJobNodeDetailArchiveFallback(store, 3, "123", rows, JobMonitoringNodeRelationConfig{}, &cutoff)

	if store.historyQuery.ClusterID != 3 || store.historyQuery.JobID != "123" || store.historyQuery.Limit != 20 {
		t.Fatalf("unexpected history query: %#v", store.historyQuery)
	}
	if store.historyQuery.NotAfter == nil || !store.historyQuery.NotAfter.Equal(cutoff) {
		t.Fatalf("historical cutoff was not forwarded: %#v", store.historyQuery.NotAfter)
	}
}

func uintPointer(value uint) *uint {
	return &value
}
