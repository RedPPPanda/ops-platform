package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestMergeJobArrayAliasGroups(t *testing.T) {
	start := time.Date(2026, 6, 9, 12, 19, 43, 0, time.UTC)
	groups := map[string]*jobAggregation{
		"152900_32": {
			item: JobMonitoringItem{
				JobID:     "152900_32",
				StartTime: &start,
			},
			variableValues: models.JSONB{
				"job.id":         "152900_32",
				"job.start_time": start,
			},
			users:        map[string]struct{}{},
			nodes:        map[string]struct{}{},
			roles:        map[string]struct{}{},
			programs:     map[string]struct{}{},
			sources:      map[string]struct{}{},
			gpuIdx:       map[string]struct{}{},
			gpus:         map[string]struct{}{},
			gpuProcs:     map[string]struct{}{},
			gpuUtil:      map[string]float64{},
			sets:         map[string]map[string]struct{}{},
			variableSets: map[string]map[string]struct{}{},
			touched:      true,
		},
		"153718": {
			item: JobMonitoringItem{
				JobID:  "153718",
				Nodes:  []string{"anode053"},
				User:   "zhoulongdi0703",
				Health: "normal",
			},
			variableValues: models.JSONB{
				"job.id":            "153718",
				"job.array_job_id":  "152900",
				"job.array_task_id": "32",
				"job.user":          "zhoulongdi0703",
			},
			users:        map[string]struct{}{"zhoulongdi0703": {}},
			nodes:        map[string]struct{}{"anode053": {}},
			roles:        map[string]struct{}{},
			programs:     map[string]struct{}{},
			sources:      map[string]struct{}{"cluster_ext_slurm_job_detail": {}},
			gpuIdx:       map[string]struct{}{},
			gpus:         map[string]struct{}{},
			gpuProcs:     map[string]struct{}{},
			gpuUtil:      map[string]float64{},
			sets:         map[string]map[string]struct{}{},
			variableSets: map[string]map[string]struct{}{},
			touched:      true,
		},
	}

	mergeJobArrayAliasGroups(groups)

	if _, ok := groups["153718"]; ok {
		t.Fatalf("expected internal job id group to be merged")
	}
	group := groups["152900_32"]
	if group == nil {
		t.Fatalf("expected array display id group to remain")
	}
	if group.item.JobID != "152900_32" {
		t.Fatalf("job id = %q, want 152900_32", group.item.JobID)
	}
	if group.item.StartTime == nil || !group.item.StartTime.Equal(start) {
		t.Fatalf("start time was not preserved: %#v", group.item.StartTime)
	}
	if _, ok := group.nodes["anode053"]; !ok {
		t.Fatalf("expected node from internal job id group to be merged")
	}
	if got := group.variableValues["job.internal_id"]; got != "153718" {
		t.Fatalf("internal id = %#v, want 153718", got)
	}
	if got := group.variableValues["job.record_type"]; got != "array_task_alias" {
		t.Fatalf("record type = %#v, want array_task_alias", got)
	}
}

func TestDefinitionProjectionProvidesArrayAliasBeforeMerge(t *testing.T) {
	groups := map[string]*jobAggregation{
		"211291_29": {
			item:           JobMonitoringItem{JobID: "211291_29"},
			variableValues: models.JSONB{"job.id": "211291_29"},
			nodes:          map[string]struct{}{},
			touched:        true,
		},
		"211735": {
			item:           JobMonitoringItem{JobID: "211735", User: "alice"},
			variableValues: models.JSONB{"job.id": "211735"},
			nodes:          map[string]struct{}{"node01": {}},
			touched:        true,
		},
	}
	projection := map[string]models.JSONB{
		monitorDefinitionIdentityKey("hanhai25", "211735"): {
			"job.array_job_id":  "211291",
			"job.array_task_id": "29",
		},
	}

	for _, group := range groups {
		mergeJobMonitoringGroupCandidateProjections(group, "hanhai25", jobMonitoringGroupDefinitionCandidateIDs(group), projection)
	}
	mergeJobArrayAliasGroups(groups)

	if groups["211735"] != nil {
		t.Fatal("internal array job group was not merged")
	}
	merged := groups["211291_29"]
	if merged == nil || merged.item.User != "alice" {
		t.Fatalf("definition-backed alias merge lost source item: %#v", merged)
	}
	if merged.variableValues["job.internal_id"] != "211735" {
		t.Fatalf("internal id = %#v, want 211735", merged.variableValues["job.internal_id"])
	}
}

func TestDefinitionProjectionRenamesInternalGroupWhenDisplayGroupIsMissing(t *testing.T) {
	group := &jobAggregation{
		item:           JobMonitoringItem{JobID: "211735", User: "alice"},
		variableValues: models.JSONB{"job.id": "211735"},
		nodes:          map[string]struct{}{"node01": {}},
		touched:        true,
	}
	groups := map[string]*jobAggregation{"211735": group}
	projection := map[string]models.JSONB{
		monitorDefinitionIdentityKey("hanhai25", "211735"): {
			"job.array_job_id":  "211291",
			"job.array_task_id": "29",
		},
	}

	mergeJobMonitoringGroupCandidateProjections(group, "hanhai25", jobMonitoringGroupDefinitionCandidateIDs(group), projection)
	mergeJobArrayAliasGroups(groups)

	if groups["211735"] != nil {
		t.Fatal("internal group key was not removed")
	}
	merged := groups["211291_29"]
	if merged == nil || merged.item.JobID != "211291_29" {
		t.Fatalf("group was not renamed to array display id: %#v", merged)
	}
	if merged.variableValues["job.internal_id"] != "211735" || merged.variableValues["job.id"] != "211291_29" {
		t.Fatalf("alias metadata = %#v", merged.variableValues)
	}
}

func TestMergeJobArrayAliasGroupsDoesNotInferFromStdout(t *testing.T) {
	groups := map[string]*jobAggregation{
		"152900_32": {
			item:           JobMonitoringItem{JobID: "152900_32"},
			variableValues: models.JSONB{"job.id": "152900_32"},
			users:          map[string]struct{}{},
			nodes:          map[string]struct{}{},
			roles:          map[string]struct{}{},
			programs:       map[string]struct{}{},
			sources:        map[string]struct{}{},
			gpuIdx:         map[string]struct{}{},
			gpus:           map[string]struct{}{},
			gpuProcs:       map[string]struct{}{},
			gpuUtil:        map[string]float64{},
			sets:           map[string]map[string]struct{}{},
			variableSets:   map[string]map[string]struct{}{},
			touched:        true,
		},
		"153718": {
			item: JobMonitoringItem{JobID: "153718"},
			variableValues: models.JSONB{
				"job.id":     "153718",
				"job.stdout": "/home/wxpgroup/job/logs/slurm_152900_32.out",
			},
			users:        map[string]struct{}{},
			nodes:        map[string]struct{}{},
			roles:        map[string]struct{}{},
			programs:     map[string]struct{}{},
			sources:      map[string]struct{}{},
			gpuIdx:       map[string]struct{}{},
			gpus:         map[string]struct{}{},
			gpuProcs:     map[string]struct{}{},
			gpuUtil:      map[string]float64{},
			sets:         map[string]map[string]struct{}{},
			variableSets: map[string]map[string]struct{}{},
			touched:      true,
		},
	}

	mergeJobArrayAliasGroups(groups)

	if _, ok := groups["153718"]; !ok {
		t.Fatalf("expected internal job id group to remain without explicit array labels")
	}
}
