package api

import (
	"strings"
	"testing"
	"time"
)

func TestSlurmOOMDisplayedJobIDPrefersArrayDisplayID(t *testing.T) {
	tests := []struct {
		name   string
		labels map[string]string
		want   string
	}{
		{
			name:   "array display id",
			labels: map[string]string{"job_id": "235707", "array_display_id": "235696_10"},
			want:   "235696_10",
		},
		{
			name:   "array display fallback",
			labels: map[string]string{"job_id": "235707", "array_job_id": "235696", "array_task_id": "10"},
			want:   "235696_10",
		},
		{
			name:   "normal job",
			labels: map[string]string{"job_id": "235707"},
			want:   "235707",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := slurmOOMDisplayedJobID(test.labels); got != test.want {
				t.Fatalf("displayed job id = %q, want %q", got, test.want)
			}
		})
	}
}

func TestSlurmOOMHistorySufficient(t *testing.T) {
	now := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
	window := 10 * time.Minute
	tolerance := time.Minute
	if !slurmOOMHistorySufficient(now.Add(-9*time.Minute-10*time.Second), now, window, tolerance) {
		t.Fatal("expected a sample covering the 10-minute window within tolerance to be accepted")
	}
	if slurmOOMHistorySufficient(now.Add(-8*time.Minute), now, window, tolerance) {
		t.Fatal("expected insufficient history to be rejected")
	}
}

func TestSlurmOOMRunningStateUsesNewestMetadata(t *testing.T) {
	now := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
	state := map[string]slurmOOMRunningJob{}
	updateSlurmOOMRunningState(state, slurmOOMSample("235696_10", "zyj", "old-name", "cpu", now.Add(-2*time.Minute)), now, 3*time.Minute)
	updateSlurmOOMRunningState(state, slurmOOMSample("235696_10", "zyj", "new-name", "gpu", now.Add(-30*time.Second)), now, 3*time.Minute)
	got, ok := state[slurmOOMStateKey("235696_10", "zyj")]
	if !ok || got.JobName != "new-name" || got.Partition != "gpu" || got.Ambiguous {
		t.Fatalf("newest running metadata was not selected: %#v", got)
	}

	updateSlurmOOMRunningState(state, slurmOOMSample("235696_10", "zyj", "conflicting", "cpu", now.Add(-30*time.Second)), now, 3*time.Minute)
	if !state[slurmOOMStateKey("235696_10", "zyj")].Ambiguous {
		t.Fatal("equal-timestamp conflicting metadata should be rejected as ambiguous")
	}
}

func TestSlurmOOMAllocatedNodesExpandsSlurmHostlist(t *testing.T) {
	nodes, ok := slurmOOMAllocatedNodes("anode[010,040,046-047]")
	if !ok {
		t.Fatal("expected Slurm hostlist to parse")
	}
	for _, node := range []string{"anode010", "anode040", "anode046", "anode047"} {
		if _, exists := nodes[node]; !exists {
			t.Fatalf("allocated node %q was not expanded: %#v", node, nodes)
		}
	}
	if len(nodes) != 4 {
		t.Fatalf("expanded %d nodes, want 4: %#v", len(nodes), nodes)
	}
}

func TestSlurmOOMCgroupMatchesAllocationBeforeUserLabel(t *testing.T) {
	now := time.Date(2026, 9, 18, 12, 0, 0, 0, time.UTC)
	running := map[string]slurmOOMRunningJob{}
	updateSlurmOOMRunningState(running, slurmOOMSample("240070", "zsustc", "train", "gpu", now), now, time.Minute)
	allocations, invalid := slurmOOMJobAllocations([]PrometheusQueryResult{{
		Metric: map[string]string{
			"job_id": "240070", "user": "zsustc",
			"job_name": "train", "partition": "gpu",
			"reason": "anode[010,040,046-047]",
		},
		Value: []any{float64(now.Unix()), "1"},
	}}, now, time.Minute)
	if invalid != 0 || len(allocations) != 1 {
		t.Fatalf("allocation parsing result = invalid %d, allocations %#v", invalid, allocations)
	}
	mergeSlurmOOMJobAllocations(running, allocations)
	state, matched, userMismatch := slurmOOMFindRunningJob(running, "240070", "240070", "anode046", "root")
	if !matched || !userMismatch || state.User != "zsustc" {
		t.Fatalf("cgroup user was not diagnosed while preserving scheduler identity: state=%#v matched=%v mismatch=%v", state, matched, userMismatch)
	}
	if _, matched, _ := slurmOOMFindRunningJob(running, "240070", "240070", "anode099", "root"); matched {
		t.Fatal("job matched a node outside its Slurm allocation")
	}
}

func TestRenderSlurmOOMQuery(t *testing.T) {
	config := slurmOOMRiskConfig{TrendWindow: 10 * time.Minute, Forecast: 40 * time.Minute}
	query := renderSlurmOOMQuery(`metric{cluster="$cluster"}[${trend_window}] + $forecast_seconds`, "hanhai25", config)
	if !strings.Contains(query, `cluster="hanhai25"`) || !strings.Contains(query, "600s") || !strings.Contains(query, "2400s") {
		t.Fatalf("query was not rendered correctly: %s", query)
	}
	if strings.Contains(query, "$cluster") || strings.Contains(query, "${trend_window}") || strings.Contains(query, "$forecast_seconds") {
		t.Fatalf("query still contains an unresolved placeholder: %s", query)
	}
}

func TestSlurmOOMBatchKeyIsStable(t *testing.T) {
	first := slurmOOMBatchKey(25, "zyj", map[string]int64{"235696_10": 1, "235697": 2})
	second := slurmOOMBatchKey(25, "zyj", map[string]int64{"235697": 2, "235696_10": 1})
	third := slurmOOMBatchKey(25, "zyj", map[string]int64{"235696_10": 2, "235697": 2})
	if first != second {
		t.Fatalf("batch key is order-dependent: %q != %q", first, second)
	}
	if first == third {
		t.Fatal("different notification sequence should produce a different batch key")
	}
}

func TestSlurmOOMRiskContentUsesDisplayedJobIDAndClarifiesRisk(t *testing.T) {
	claim := &slurmOOMClaim{
		ClusterCode: "hanhai25",
		User:        "zyj",
		Jobs: []*slurmOOMRiskJob{{
			JobID:     "235696_10",
			JobName:   "train",
			Partition: "gpu",
			Nodes: map[string]slurmOOMRiskNode{
				"cnode01": {Node: "cnode01", PredictedGrowthBytes: 2 * 1024 * 1024 * 1024},
			},
		}},
	}
	content := slurmOOMRiskContent(claim, slurmOOMRiskConfig{TrendWindow: 10 * time.Minute, Forecast: 40 * time.Minute})
	for _, expected := range []string{"235696_10", "cnode01", "内存耗尽风险", "不是已经发生 OOM"} {
		if !strings.Contains(content, expected) {
			t.Fatalf("content does not contain %q: %s", expected, content)
		}
	}
}

func slurmOOMSample(jobID, user, jobName, partition string, observedAt time.Time) PrometheusQueryResult {
	return PrometheusQueryResult{
		Metric: map[string]string{"job_id": jobID, "user": user, "job_name": jobName, "partition": partition},
		Value:  []any{float64(observedAt.Unix()), "1"},
	}
}
