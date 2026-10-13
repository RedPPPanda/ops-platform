package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

type fakeMonitoringStore struct {
	nodeRolesCalled bool
	nodeRolesErr    error
	activeCurrents  []models.JobCurrent
	activeErr       error
}

func (store *fakeMonitoringStore) FindNodeRoles(uint) (map[string]string, error) {
	store.nodeRolesCalled = true
	return nil, store.nodeRolesErr
}

func (*fakeMonitoringStore) FindIdleWindowRules(uint) ([]models.AlertRule, error) {
	return nil, nil
}

func (*fakeMonitoringStore) FindIdleWindowEvidence(uint, []string, time.Time, jobmonitoring.IdleWindowRule) ([]jobmonitoring.IdleWindowEvidence, error) {
	return nil, nil
}

func (store *fakeMonitoringStore) FindActiveCurrents(uint) ([]models.JobCurrent, error) {
	return store.activeCurrents, store.activeErr
}

func TestFilterJobMonitoringItemsByState(t *testing.T) {
	items := []JobMonitoringItem{
		{JobID: "1", State: "RUNNING"},
		{JobID: "2", State: "PENDING"},
		{JobID: "3", State: "COMPLETED"},
	}

	filtered := filterJobMonitoringItems(items, "running", jobMetricConfig{})
	if len(filtered) != 1 || filtered[0].JobID != "1" {
		t.Fatalf("filtered items = %#v, want running job 1", filtered)
	}
}

func TestProjectJobMonitoringResponseSortsAndPages(t *testing.T) {
	items := []JobMonitoringItem{
		{JobID: "3", State: "RUNNING"},
		{JobID: "1", State: "PENDING"},
		{JobID: "2", State: "RUNNING"},
	}
	response := JobMonitoringResponse{}

	projectJobMonitoringResponse(&response, items, "unknown", "asc", 2, 1, jobMetricConfig{})

	if response.Total != 3 {
		t.Fatalf("total = %d, want 3", response.Total)
	}
	if len(response.Items) != 1 || response.Items[0].JobID != "2" {
		t.Fatalf("paged items = %#v, want job 2", response.Items)
	}
	if len(response.Records) != 1 || response.Records[0].ID != "2" {
		t.Fatalf("records = %#v, want job 2", response.Records)
	}
}

func TestRecomputeJobMonitoringDerivedFieldsUsesProjectedAllocation(t *testing.T) {
	allocatedCPU := 4.0
	items := []JobMonitoringItem{{
		State:        "running",
		CPU:          1,
		AllocatedCPU: &allocatedCPU,
		Values:       models.JSONB{},
	}}
	config := jobMetricConfig{
		View: JobMonitoringViewConfig{DerivedFields: []JobMonitoringDerivedField{
			{Key: "cpu_usage_percent", Type: "expression", Expression: "cpu / allocated_cpu * 100"},
			{Key: "health", Type: "condition", DefaultValue: "normal"},
		}},
		Fields: map[string]JobMonitoringFieldDefinition{
			"cpu_usage_percent": {Key: "cpu_usage_percent", VariableKey: "job.cpu_usage_percent"},
			"health":            {Key: "health", VariableKey: "job.health"},
		},
	}

	recomputeJobMonitoringDerivedFields(items, config)

	if items[0].CPUUsagePercent == nil || *items[0].CPUUsagePercent != 25 {
		t.Fatalf("cpu usage percent = %#v, want 25", items[0].CPUUsagePercent)
	}
	if items[0].Health != "normal" {
		t.Fatalf("health = %q, want normal", items[0].Health)
	}
	if items[0].Values["job.cpu_usage_percent"] != 25.0 || items[0].Values["job.health"] != "normal" {
		t.Fatalf("derived values = %#v", items[0].Values)
	}
}

func TestJobMonitoringValueSkipsNullAliasForStableValue(t *testing.T) {
	item := JobMonitoringItem{Values: models.JSONB{
		"allocated_cpu":           nil,
		"job.allocated_cpu_cores": 8.0,
	}}
	config := jobMetricConfig{FieldCandidates: map[string][]string{
		"allocated_cpu": {"allocated_cpu", "job.allocated_cpu_cores"},
	}}

	value, ok := jobMonitoringValue(item, config, "allocated_cpu")
	if !ok || value != 8.0 {
		t.Fatalf("value = %#v, %t; want stable fallback 8", value, ok)
	}
}

func TestExecuteJobMonitoringQueryPlanKeepsLatestTimestamp(t *testing.T) {
	older := time.Date(2026, 7, 28, 1, 2, 3, 0, time.UTC)
	newer := older.Add(time.Minute)
	response := jobmonitoring.PrometheusResponse{}
	response.Data.Result = []jobmonitoring.PrometheusResult{
		{Metric: map[string]string{"job_id": "1"}, Value: []any{float64(newer.Unix()), "1"}},
		{Metric: map[string]string{"job_id": "2"}, Value: []any{float64(older.Unix()), "1"}},
	}
	client := &recordingPrometheusClient{queryResponses: []jobmonitoring.PrometheusResponse{response}}
	config := jobMetricConfig{Queries: []JobMonitoringQuery{{Kind: "state", Query: "job_state", Enabled: true}}}

	_, observedAt, err := executeJobMonitoringQueryPlan(context.Background(), client, models.DataSource{}, "alpha", "", "", config)
	if err != nil {
		t.Fatalf("executeJobMonitoringQueryPlan() error = %v", err)
	}
	if observedAt == nil || !observedAt.Equal(newer) {
		t.Fatalf("observedAt = %v, want %v", observedAt, newer)
	}
}

func TestNormalizeJobMonitoringGroupsDropsMetricOnlyGroupsWhenSchedulerDataExists(t *testing.T) {
	groups := map[string]*jobAggregation{
		"scheduled": {
			item:    JobMonitoringItem{JobID: "1", State: "RUNNING"},
			touched: true,
		},
		"metric-only": {
			item:    JobMonitoringItem{JobID: "2", Processes: 3},
			touched: true,
		},
	}

	items := normalizeJobMonitoringGroups(groups, nil, jobMetricConfig{}, "")
	if len(items) != 1 || items[0].JobID != "1" {
		t.Fatalf("normalized items = %#v, want only scheduled job 1", items)
	}
}

func TestNormalizeJobMonitoringGroupProjectsCollectionsAndClearsNodeReason(t *testing.T) {
	group := &jobAggregation{
		item:  JobMonitoringItem{JobID: "1", State: "RUNNING", Reason: "node[01-02]"},
		users: map[string]struct{}{"alice": {}},
		nodes: map[string]struct{}{"node01": {}, "node02": {}},
		roles: map[string]struct{}{"fallback": {}},
	}

	item := normalizeJobMonitoringGroup(group, map[string]string{"node01": "compute", "node02": "compute"}, jobMetricConfig{})
	if item.User != "alice" || len(item.Nodes) != 2 || len(item.Roles) != 1 || item.Roles[0] != "compute" {
		t.Fatalf("normalized item collections = %#v", item)
	}
	if item.Reason != "" || item.Values["reason"] != nil {
		t.Fatalf("node-list reason was not cleared: %#v", item)
	}
}

func TestFillJobMonitoringResponseUsesInjectedStoreAndToleratesRoleReadFailure(t *testing.T) {
	store := &fakeMonitoringStore{nodeRolesErr: errors.New("node roles unavailable")}
	response := JobMonitoringResponse{}

	err := fillJobMonitoringResponse(context.Background(), store, &recordingPrometheusClient{}, models.DataSource{}, models.Cluster{ID: 7}, jobMetricConfig{}, jobMonitoringRequest{Page: 1, PageSize: 50}, &response)
	if err != nil {
		t.Fatalf("fillJobMonitoringResponse() error = %v", err)
	}
	if !store.nodeRolesCalled {
		t.Fatal("expected the injected monitoring store to load node roles")
	}
}

func TestArchivedJobMonitoringItemsPreservesAccessAndTextFilters(t *testing.T) {
	rows := []models.JobCurrent{
		{JobID: "job-100", User: "alice", State: "RUNNING", Values: models.JSONB{"nodes": []any{"node01", "node02"}}},
		{JobID: "job-200", User: "bob", State: "PENDING", Values: models.JSONB{"nodes": []any{"node03"}}},
	}
	tests := []struct {
		name      string
		jobID     string
		user      string
		exactUser bool
		node      string
		state     string
		wantJobID string
	}{
		{name: "exact self scope", user: "alice", exactUser: true, wantJobID: "job-100"},
		{name: "admin fuzzy user", user: "ali", wantJobID: "job-100"},
		{name: "job id", jobID: "200", wantJobID: "job-200"},
		{name: "node", node: "node02", wantJobID: "job-100"},
		{name: "state", state: "pending", wantJobID: "job-200"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			req := jobMonitoringRequest{JobID: test.jobID, User: test.user, ExactUser: test.exactUser, Node: test.node, State: test.state}
			items := archivedJobMonitoringItems(rows, jobMetricConfig{}, req)
			if len(items) != 1 || items[0].JobID != test.wantJobID {
				t.Fatalf("items = %#v, want %s", items, test.wantJobID)
			}
		})
	}
}

func TestFillJobMonitoringResponseFromArchiveTreatsEmptyArchiveAsAuthoritative(t *testing.T) {
	store := &fakeMonitoringStore{}
	response := JobMonitoringResponse{}

	found, err := fillJobMonitoringResponseFromArchive(store, models.Cluster{ID: 7}, jobMetricConfig{}, jobMonitoringRequest{Page: 1, PageSize: 50}, &response)
	if err != nil || !found {
		t.Fatalf("fillJobMonitoringResponseFromArchive() = (%t, %v), want (true, nil)", found, err)
	}
}

func TestApplyJobMonitoringArchiveFreshness(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	freshAt := now.Add(-2 * time.Minute)
	response := JobMonitoringResponse{}
	applyJobMonitoringArchiveFreshness(&response, now, models.ScheduledTaskState{Status: "success", LastFinishedAt: &freshAt})
	if response.DataStatus != "fresh" || response.DataAgeSeconds != 120 || response.ObservedAt == nil {
		t.Fatalf("unexpected fresh response: %#v", response)
	}

	staleAt := now.Add(-jobMonitoringCurrentFreshness - time.Second)
	response = JobMonitoringResponse{ObservedAt: &staleAt}
	applyJobMonitoringArchiveFreshness(&response, now, models.ScheduledTaskState{Status: "success", LastFinishedAt: &freshAt})
	if response.DataStatus != "stale" || response.Message == "" {
		t.Fatalf("unexpected stale response: %#v", response)
	}

	response = JobMonitoringResponse{ObservedAt: &freshAt}
	applyJobMonitoringArchiveFreshness(&response, now, models.ScheduledTaskState{Status: "failed", LastFinishedAt: &now, LastError: "another cluster snapshot failed"})
	if response.DataStatus != "fresh" || response.Message != "" {
		t.Fatalf("fresh cluster snapshot was downgraded by global failure: %#v", response)
	}

	response = JobMonitoringResponse{}
	applyJobMonitoringArchiveFreshness(&response, now, models.ScheduledTaskState{Status: "failed", LastFinishedAt: &freshAt, LastError: "archive failed"})
	if response.DataStatus != "stale" {
		t.Fatalf("failed task without cluster snapshot was not fail-closed: %#v", response)
	}
}

func TestOldestJobMonitoringObservationRequiresCompleteTimestamps(t *testing.T) {
	older := time.Date(2026, 9, 8, 11, 58, 0, 0, time.UTC)
	newer := older.Add(time.Minute)
	got := oldestJobMonitoringObservation([]JobMonitoringItem{{ObservedAt: &newer}, {ObservedAt: &older}})
	if got == nil || !got.Equal(older) {
		t.Fatalf("oldest observation = %v, want %v", got, older)
	}
	if got := oldestJobMonitoringObservation([]JobMonitoringItem{{ObservedAt: &newer}, {}}); got != nil {
		t.Fatalf("observation with an unresolved timestamp = %v, want nil", got)
	}
}

func TestFillJobMonitoringResponseFromArchivePropagatesStoreError(t *testing.T) {
	wantErr := errors.New("archive unavailable")
	store := &fakeMonitoringStore{activeErr: wantErr}

	_, err := fillJobMonitoringResponseFromArchive(store, models.Cluster{ID: 7}, jobMetricConfig{}, jobMonitoringRequest{Page: 1, PageSize: 50}, &JobMonitoringResponse{})
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
}
