package api

import (
	"reflect"
	"testing"

	"ops-platform/backend/internal/models"
)

type fakeJobNodeSourceStore struct {
	current      *models.JobCurrent
	history      *models.JobHistory
	samples      []string
	currentCalls int
	historyCalls int
	sampleCalls  int
}

func (store *fakeJobNodeSourceStore) FindJobCurrent(uint, string) (*models.JobCurrent, error) {
	store.currentCalls++
	return store.current, nil
}

func (store *fakeJobNodeSourceStore) FindJobHistory(uint, string) (*models.JobHistory, error) {
	store.historyCalls++
	return store.history, nil
}

func (store *fakeJobNodeSourceStore) FindRecentJobNodeNames(uint, string, int) ([]string, error) {
	store.sampleCalls++
	return store.samples, nil
}

func TestExpandSlurmNodeList(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{name: "single", in: "fnode02", want: []string{"fnode02"}},
		{name: "bracket list", in: "cnode[19,27,56,77]", want: []string{"cnode19", "cnode27", "cnode56", "cnode77"}},
		{name: "range preserves padding", in: "gnode[01-03]", want: []string{"gnode01", "gnode02", "gnode03"}},
		{name: "bracket list preserves padding", in: "cnode[03,07]", want: []string{"cnode03", "cnode07"}},
		{name: "mixed range preserves widest padding", in: "cnode[003-007]", want: []string{"cnode003", "cnode004", "cnode005", "cnode006", "cnode007"}},
		{name: "pending reason", in: "(JobHeldUser)", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := expandSlurmNodeList(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("expandSlurmNodeList(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

func TestSplitNodeNamesExpandsSlurmNodeLists(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{name: "range", in: "cnode[03-07]", want: []string{"cnode03", "cnode04", "cnode05", "cnode06", "cnode07"}},
		{name: "top level comma", in: "cnode[03,07],fnode02", want: []string{"cnode03", "cnode07", "fnode02"}},
		{name: "whitespace", in: "cnode03 cnode04", want: []string{"cnode03", "cnode04"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := splitNodeNames(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("splitNodeNames(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

func TestUniqueJobNodeStringsByRelationNormalizesInstancePorts(t *testing.T) {
	relation := JobMonitoringNodeRelationConfig{Normalizers: []string{"trim_instance_port", "short_hostname", "lowercase"}}
	got := uniqueJobNodeStringsByRelation([]string{"gnode12", "gnode12:9108", "GNODE12"}, relation)
	want := []string{"gnode12"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("uniqueJobNodeStringsByRelation() = %#v, want %#v", got, want)
	}
}

func TestUniqueJobNodeStringsFiltersBlankSentinels(t *testing.T) {
	got := uniqueJobNodeStrings([]string{"", "<nil>", "null", "anode35", "NONE", "anode35"})
	want := []string{"anode35"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("uniqueJobNodeStrings() = %#v, want %#v", got, want)
	}

	if got := toJobNodeString(nil); got != "" {
		t.Fatalf("toJobNodeString(nil) = %q, want empty", got)
	}
	if got := toJobNodeString("<nil>"); got != "" {
		t.Fatalf("toJobNodeString(<nil>) = %q, want empty", got)
	}
}

func TestNormalizeJobNodeCandidatesPreservesLowercaseMatchCandidate(t *testing.T) {
	candidates := normalizeJobNodeCandidates("NODE-1.EXAMPLE:9100", []string{"trim_instance_port", "short_hostname", "lowercase"})
	wanted := map[string]bool{
		"NODE-1.EXAMPLE:9100": true,
		"NODE-1.EXAMPLE":      true,
		"NODE-1":              true,
		"node-1.example:9100": true,
		"node-1.example":      true,
		"node-1":              true,
	}
	for _, candidate := range candidates {
		delete(wanted, candidate)
	}
	if len(wanted) != 0 {
		t.Fatalf("missing normalized candidates: %#v (all=%#v)", wanted, candidates)
	}
}

func TestJobNodeNamesFromStorePrefersCurrentValues(t *testing.T) {
	store := &fakeJobNodeSourceStore{
		current: &models.JobCurrent{Values: models.JSONB{"nodes": []any{"node-current"}}},
		history: &models.JobHistory{Values: models.JSONB{"nodes": []any{"node-history"}}},
		samples: []string{"node-sample"},
	}

	got := jobNodeNamesFromStore(store, 3, "123", JobMonitoringNodeRelationConfig{})

	if !reflect.DeepEqual(got, []string{"node-current"}) {
		t.Fatalf("unexpected current nodes: %#v", got)
	}
	if store.currentCalls != 1 || store.historyCalls != 0 || store.sampleCalls != 0 {
		t.Fatalf("fallback continued after current hit: %#v", store)
	}
}

func TestJobNodeNamesFromStoreFallsBackToHistory(t *testing.T) {
	store := &fakeJobNodeSourceStore{
		current: &models.JobCurrent{},
		history: &models.JobHistory{Labels: models.JSONB{"job.nodes": []any{"node-history"}}},
		samples: []string{"node-sample"},
	}

	got := jobNodeNamesFromStore(store, 3, "123", JobMonitoringNodeRelationConfig{})

	if !reflect.DeepEqual(got, []string{"node-history"}) {
		t.Fatalf("unexpected history nodes: %#v", got)
	}
	if store.currentCalls != 1 || store.historyCalls != 1 || store.sampleCalls != 0 {
		t.Fatalf("unexpected history fallback calls: %#v", store)
	}
}

func TestJobNodeNamesFromStoreFallsBackToUniqueSamples(t *testing.T) {
	store := &fakeJobNodeSourceStore{samples: []string{"node-2", "node-1", "node-2"}}

	got := jobNodeNamesFromStore(store, 3, "123", JobMonitoringNodeRelationConfig{})

	if !reflect.DeepEqual(got, []string{"node-2", "node-1"}) {
		t.Fatalf("unexpected sampled nodes: %#v", got)
	}
	if store.currentCalls != 1 || store.historyCalls != 1 || store.sampleCalls != 1 {
		t.Fatalf("unexpected sample fallback calls: %#v", store)
	}
}

func TestJobNodeNamesFromArchiveValuesOnlyUsesReasonForRunningJob(t *testing.T) {
	relation := JobMonitoringNodeRelationConfig{FallbackFields: []string{"reason"}}
	values := models.JSONB{"reason": "node[01-02]"}

	if got := jobNodeNamesFromArchiveValues(values, nil, "RUNNING", "", relation); !reflect.DeepEqual(got, []string{"node01", "node02"}) {
		t.Fatalf("unexpected running reason nodes: %#v", got)
	}
	if got := jobNodeNamesFromArchiveValues(values, nil, "COMPLETED", "", relation); len(got) != 0 {
		t.Fatalf("terminal job reason must not be treated as nodes: %#v", got)
	}
}

func TestClearJobReasonIfItIsNodeList(t *testing.T) {
	config := jobMetricConfig{View: JobMonitoringViewConfig{NodeRelation: JobMonitoringNodeRelationConfig{Normalizers: []string{"trim_instance_port", "short_hostname", "lowercase"}}}}
	item := JobMonitoringItem{State: "running", Reason: "gnode12:9108", Nodes: []string{"gnode12"}}
	clearJobReasonIfItIsNodeList(&item, config)
	if item.Reason != "" {
		t.Fatalf("expected node-list reason cleared, got %q", item.Reason)
	}

	pending := JobMonitoringItem{State: "pending", Reason: "(JobHeldUser)", Nodes: []string{"gnode12"}}
	clearJobReasonIfItIsNodeList(&pending, config)
	if pending.Reason != "(JobHeldUser)" {
		t.Fatalf("expected pending reason preserved, got %q", pending.Reason)
	}

	withoutNodes := JobMonitoringItem{State: "RUNNING", Reason: "gnode21", Values: map[string]any{"reason": "gnode21", "job.reason": "gnode21"}}
	clearJobReasonIfItIsNodeList(&withoutNodes, config)
	if withoutNodes.Reason != "" {
		t.Fatalf("expected running node-list reason cleared without nodes, got %q", withoutNodes.Reason)
	}
	if !reflect.DeepEqual(withoutNodes.Nodes, []string{"gnode21"}) {
		t.Fatalf("expected node-list reason moved into nodes, got %#v", withoutNodes.Nodes)
	}
	if !reflect.DeepEqual(withoutNodes.Values["nodes"], []string{"gnode21"}) {
		t.Fatalf("expected values.nodes filled, got %#v", withoutNodes.Values["nodes"])
	}
	if _, ok := withoutNodes.Values["reason"]; ok {
		t.Fatal("expected values.reason removed")
	}
}

func TestNormalizeJobItemNodes(t *testing.T) {
	relation := JobMonitoringNodeRelationConfig{Normalizers: []string{"trim_instance_port", "short_hostname", "lowercase"}}
	item := JobMonitoringItem{
		Nodes:  []string{"gnode12", "gnode12:9108", "GNODE12"},
		Values: map[string]any{"nodes": []any{"gnode12", "gnode12:9108"}, "job.nodes": []any{"gnode12", "GNODE12"}},
	}
	normalizeJobItemNodes(&item, relation)
	want := []string{"gnode12"}
	if !reflect.DeepEqual(item.Nodes, want) {
		t.Fatalf("expected item nodes normalized, got %#v", item.Nodes)
	}
	if !reflect.DeepEqual(item.Values["nodes"], want) {
		t.Fatalf("expected values nodes normalized, got %#v", item.Values["nodes"])
	}
}
