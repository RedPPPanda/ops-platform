package api

import (
	"testing"

	"ops-platform/backend/internal/models"
)

func TestFillJobMonitoringTypedDefinitionFieldsDoesNotOverrideLegacyValue(t *testing.T) {
	legacyCPU := 8.0
	item := JobMonitoringItem{User: "legacy-user", State: "running", AllocatedCPU: &legacyCPU}
	fillJobMonitoringTypedDefinitionFields(&item, models.JSONB{"job.user": "definition-user", "job.state": "pending", "job.name": "new-name", "job.partition": "new-partition", "job.reason": "new-reason", "job.allocated_cpu_cores": "16", "job.allocated_memory_bytes": "1024", "job.allocated_gpu_count": "2"})
	if item.User != "legacy-user" || item.State != "running" {
		t.Fatalf("legacy core fields should remain primary: user=%q state=%q", item.User, item.State)
	}
	if item.JobName != "new-name" || item.Partition != "new-partition" || item.Reason != "new-reason" {
		t.Fatalf("missing core fields were not filled: %#v", item)
	}
	if item.AllocatedCPU == nil || *item.AllocatedCPU != 8 {
		t.Fatalf("legacy CPU should remain primary: %#v", item.AllocatedCPU)
	}
	if item.AllocatedMemory == nil || *item.AllocatedMemory != 1024 {
		t.Fatalf("memory projection was not filled: %#v", item.AllocatedMemory)
	}
	if item.AllocatedGPU == nil || *item.AllocatedGPU != 2 {
		t.Fatalf("GPU projection was not filled: %#v", item.AllocatedGPU)
	}
}

func TestFillJobMonitoringTypedDefinitionRuntimeFields(t *testing.T) {
	item := JobMonitoringItem{CPU: 2}
	fillJobMonitoringTypedDefinitionFields(&item, models.JSONB{
		"job.cpu_usage_cores": 9.0, "job.memory_bytes": "1024", "job.read_bps": 11.0,
		"job.write_bps": 12.0, "job.processes": 13.0, "job.gpu_memory_bytes": 14.0,
		"job.gpu_processes": 15.0,
	})
	if item.CPU != 2 {
		t.Fatalf("legacy runtime CPU should remain primary: %v", item.CPU)
	}
	if item.Memory != 1024 || item.ReadBPS != 11 || item.WriteBPS != 12 || item.Processes != 13 || item.GPUMemory != 14 || item.GPUProcesses != 15 {
		t.Fatalf("runtime definition fields were not projected: %#v", item)
	}
}

func TestMergeJobMonitoringGroupProjectionDoesNotOverrideLiveValue(t *testing.T) {
	group := &jobAggregation{
		item:           JobMonitoringItem{JobID: "42", CPU: 2},
		variableValues: models.JSONB{"job.cpu_usage_cores": 2.0},
		variableSets:   map[string]map[string]struct{}{},
		nodes:          map[string]struct{}{},
	}
	mergeJobMonitoringGroupCandidateProjections(group, "cluster-a", []string{"42"}, map[string]models.JSONB{
		monitorDefinitionIdentityKey("cluster-a", "42"): {"job.cpu_usage_cores": 999.0, "job.memory_bytes": 1024.0},
	})
	if group.variableValues["job.cpu_usage_cores"] != 2.0 || group.item.CPU != 2 {
		t.Fatalf("materialized projection overrode live CPU: values=%#v item=%#v", group.variableValues, group.item)
	}
	if group.variableValues["job.memory_bytes"] != 1024.0 || group.item.Memory != 1024 {
		t.Fatalf("materialized projection did not fill missing memory: values=%#v item=%#v", group.variableValues, group.item)
	}
}

func TestMergeJobMonitoringDefinitionFieldsDoesNotOverrideExistingValue(t *testing.T) {
	item := JobMonitoringItem{CPU: 2, Values: models.JSONB{"job.cpu_usage_cores": 2.0}}
	mergeJobMonitoringDefinitionFields(&item, models.JSONB{"job.cpu_usage_cores": 999.0, "job.memory_bytes": 1024.0})
	if item.Values["job.cpu_usage_cores"] != 2.0 || item.CPU != 2 {
		t.Fatalf("definition projection overrode current CPU: %#v", item)
	}
	if item.Values["job.memory_bytes"] != 1024.0 || item.Memory != 1024 {
		t.Fatalf("definition projection did not fill missing memory: %#v", item)
	}
}

func TestMergeJobMonitoringDefinitionFieldsFillsMissingNodes(t *testing.T) {
	item := JobMonitoringItem{Values: models.JSONB{}}
	mergeJobMonitoringDefinitionFields(&item, models.JSONB{"job.nodes": []string{"node02", "node01"}})
	if len(item.Nodes) != 2 || item.Nodes[0] != "node02" || item.Nodes[1] != "node01" {
		t.Fatalf("definition nodes were not projected: %#v", item.Nodes)
	}
	if nodes := splitNodeNamesFromAny(item.Values["job.nodes"]); len(nodes) != 2 {
		t.Fatalf("stable node values were not exposed: %#v", item.Values)
	}
}

func TestMergeJobMonitoringDefinitionFieldsPreservesLegacyNodes(t *testing.T) {
	item := JobMonitoringItem{Nodes: []string{"legacy-node"}, Values: models.JSONB{"job.nodes": []string{"legacy-node"}}}
	mergeJobMonitoringDefinitionFields(&item, models.JSONB{"job.nodes": []string{"definition-node"}})
	if len(item.Nodes) != 1 || item.Nodes[0] != "legacy-node" {
		t.Fatalf("legacy nodes must remain primary: %#v", item.Nodes)
	}
	if nodes := splitNodeNamesFromAny(item.Values["job.nodes"]); len(nodes) != 1 || nodes[0] != "legacy-node" {
		t.Fatalf("legacy stable values must remain primary: %#v", item.Values)
	}
}

func TestMergeJobMonitoringDefinitionFieldsMergesCollections(t *testing.T) {
	item := JobMonitoringItem{Users: []string{"legacy"}, Values: models.JSONB{"job.users": []any{"legacy"}}}
	mergeJobMonitoringDefinitionFields(&item, models.JSONB{"job.users": []any{"definition", "legacy"}})
	if len(item.Users) != 2 || item.Users[0] != "definition" || item.Users[1] != "legacy" {
		t.Fatalf("typed users were not merged: %#v", item.Users)
	}
	users := mergeMonitorDefinitionStringLists(item.Values["job.users"])
	if len(users) != 2 || users[0] != "definition" || users[1] != "legacy" {
		t.Fatalf("stable users were not merged: %#v", item.Values)
	}
}

func TestMergeJobMonitoringGroupDefinitionCollectionFeedsFinalizeState(t *testing.T) {
	group := &jobAggregation{
		item: JobMonitoringItem{JobID: "42"}, variableValues: models.JSONB{}, variableSets: map[string]map[string]struct{}{},
		users: map[string]struct{}{}, nodes: map[string]struct{}{}, roles: map[string]struct{}{}, programs: map[string]struct{}{},
		sources: map[string]struct{}{}, gpuIdx: map[string]struct{}{}, gpus: map[string]struct{}{}, gpuProcs: map[string]struct{}{},
		sets: map[string]map[string]struct{}{},
	}
	mergeJobMonitoringGroupDefinitionCollection(group, "job.users", []any{"bob", "alice", "bob"})
	populateJobMonitoringGroupCollections(group, nil)
	if len(group.item.Users) != 2 || group.item.Users[0] != "alice" || group.item.Users[1] != "bob" {
		t.Fatalf("group users were not populated: %#v", group.item.Users)
	}
}

func TestMergeJobMonitoringDefinitionGPUIdentityCollections(t *testing.T) {
	group := &jobAggregation{
		item: JobMonitoringItem{JobID: "42"}, variableValues: models.JSONB{}, variableSets: map[string]map[string]struct{}{},
		users: map[string]struct{}{}, nodes: map[string]struct{}{}, roles: map[string]struct{}{}, programs: map[string]struct{}{},
		sources: map[string]struct{}{}, gpuIdx: map[string]struct{}{}, gpus: map[string]struct{}{}, gpuProcs: map[string]struct{}{},
		sets: map[string]map[string]struct{}{},
	}
	mergeJobMonitoringGroupDefinitionCollection(group, "job.gpu_indexes", []any{"1", "0"})
	mergeJobMonitoringGroupDefinitionCollection(group, "job.gpu_uuids", []any{"GPU-b", "GPU-a"})
	populateJobMonitoringGroupCollections(group, nil)
	if len(group.item.GPUIndexes) != 2 || group.item.GPUIndexes[0] != "0" || group.item.GPUIndexes[1] != "1" {
		t.Fatalf("GPU indexes were not projected: %#v", group.item.GPUIndexes)
	}
	if len(group.item.GPUUUIDs) != 2 || group.item.GPUUUIDs[0] != "GPU-a" || group.item.GPUUUIDs[1] != "GPU-b" {
		t.Fatalf("GPU UUIDs were not projected: %#v", group.item.GPUUUIDs)
	}

	item := JobMonitoringItem{Values: models.JSONB{}}
	mergeJobMonitoringDefinitionFields(&item, models.JSONB{"job.gpu_indexes": []any{"2"}, "job.gpu_uuids": []any{"GPU-c"}})
	if len(item.GPUIndexes) != 1 || item.GPUIndexes[0] != "2" || len(item.GPUUUIDs) != 1 || item.GPUUUIDs[0] != "GPU-c" {
		t.Fatalf("item GPU identity fields were not projected: %#v", item)
	}
}

func TestSyncJobGPUIdentityValuesKeepsNamespacesSeparate(t *testing.T) {
	item := JobMonitoringItem{
		GPUIndexes: []string{"1", "0", "GPU-polluted"},
		GPUUUIDs:   []string{"GPU-b", "GPU-a"},
		Values:     models.JSONB{"job.gpu_identity": []any{"0", "GPU-old"}, "job.gpu_indexes": []any{"1", "0"}},
	}
	syncJobGPUIdentityValues(&item)
	if got := mergeMonitorDefinitionStringLists(item.Values["job.gpu_identity"]); len(got) != 2 || got[0] != "0" || got[1] != "1" {
		t.Fatalf("compatibility identity must contain indexes only: %#v", got)
	}
	if got := mergeMonitorDefinitionStringLists(item.Values["job.gpu_uuids"]); len(got) != 2 || got[0] != "GPU-a" || got[1] != "GPU-b" {
		t.Fatalf("UUID values were not kept separate: %#v", got)
	}
}

func TestMergeJobMonitoringDefinitionFieldsDoesNotOverwriteWithNull(t *testing.T) {
	item := JobMonitoringItem{Values: models.JSONB{
		"job.cpu_usage_percent": 25.0,
		"job.memory_limit_set":  false,
	}}
	mergeJobMonitoringDefinitionFields(&item, models.JSONB{
		"job.cpu_usage_percent": nil,
		"job.memory_limit_set":  nil,
	})
	if item.Values["job.cpu_usage_percent"] != 25.0 || item.Values["job.memory_limit_set"] != false {
		t.Fatalf("null definition values overwrote existing values: %#v", item.Values)
	}
}

func TestFillJobMonitoringTypedDefinitionTimeFields(t *testing.T) {
	item := JobMonitoringItem{}
	fillJobMonitoringTypedDefinitionFields(&item, models.JSONB{
		"job.submit_time":        1700000000.0,
		"job.start_time":         "1700000060",
		"job.elapsed_seconds":    120.0,
		"job.queue_seconds":      "60",
		"job.time_limit_seconds": 3600.0,
		"job.time_left_seconds":  3480.0,
	})
	if item.SubmitTime == nil || item.SubmitTime.Unix() != 1700000000 || item.StartTime == nil || item.StartTime.Unix() != 1700000060 {
		t.Fatalf("definition timestamps were not projected: submit=%v start=%v", item.SubmitTime, item.StartTime)
	}
	if item.ElapsedSeconds == nil || *item.ElapsedSeconds != 120 || item.QueueSeconds == nil || *item.QueueSeconds != 60 {
		t.Fatalf("definition durations were not projected: elapsed=%v queue=%v", item.ElapsedSeconds, item.QueueSeconds)
	}
	if item.TimeLimitSeconds == nil || *item.TimeLimitSeconds != 3600 || item.TimeLeftSeconds == nil || *item.TimeLeftSeconds != 3480 {
		t.Fatalf("definition limits were not projected: limit=%v left=%v", item.TimeLimitSeconds, item.TimeLeftSeconds)
	}
}

func TestDefinitionProjectionCandidateIDsIncludeLiveInternalID(t *testing.T) {
	item := JobMonitoringItem{JobID: "123_4", Values: models.JSONB{"job.internal_id": "456"}}
	candidates := jobMonitoringDefinitionCandidateIDs(item, models.JobCurrent{})
	if len(candidates) != 2 || candidates[0] != "123_4" || candidates[1] != "456" {
		t.Fatalf("unexpected live candidate IDs: %#v", candidates)
	}
}

func TestMonitorDefinitionProjectionJobIDsIncludesArrayDisplayAlias(t *testing.T) {
	ids := monitorDefinitionProjectionJobIDs(models.JSONB{
		"job.id":            "1133419",
		"job.array_job_id":  "1133403",
		"job.array_task_id": "17",
	})
	if len(ids) != 2 || ids[0] != "1133419" || ids[1] != "1133403_17" {
		t.Fatalf("projection identities = %#v", ids)
	}
}

func TestMergeJobMonitoringCandidateProjectionsCombinesDisplayAndInternalIdentity(t *testing.T) {
	item := JobMonitoringItem{JobID: "1129263_6", Values: models.JSONB{"job.internal_id": "1132469"}}
	projection := map[string]models.JSONB{
		monitorDefinitionIdentityKey("hanhai22", "1129263_6"): {"job.array_job_id": "1129263", "job.array_task_id": "6"},
		monitorDefinitionIdentityKey("hanhai22", "1132469"):   {"job.submit_time": 1787456941.0, "job.time_limit_seconds": 172800.0},
	}
	mergeJobMonitoringCandidateProjections(&item, "hanhai22", jobMonitoringDefinitionCandidateIDs(item, models.JobCurrent{}), projection)
	if item.SubmitTime == nil || item.SubmitTime.Unix() != 1787456941 {
		t.Fatalf("internal identity time projection was not merged: %#v", item)
	}
	if item.TimeLimitSeconds == nil || *item.TimeLimitSeconds != 172800 {
		t.Fatalf("internal identity limit projection was not merged: %#v", item)
	}
	if item.Values["job.array_job_id"] != "1129263" {
		t.Fatalf("display identity projection was not retained: %#v", item.Values)
	}
	if item.Values["job.id"] != "1129263_6" || item.Values["job_id"] != "1129263_6" {
		t.Fatalf("internal candidate overwrote display identity: %#v", item.Values)
	}
}

func TestFillJobMonitoringTypedDefinitionFieldsDoesNotStringifyMissingValues(t *testing.T) {
	item := JobMonitoringItem{}
	fillJobMonitoringTypedDefinitionFields(&item, models.JSONB{"job.id": "42"})
	if item.User != "" || item.JobName != "" || item.Partition != "" || item.State != "" || item.Reason != "" {
		t.Fatalf("missing text fields must remain empty: %#v", item)
	}
}

func TestFillJobMonitoringTypedDefinitionAuxiliaryFields(t *testing.T) {
	item := JobMonitoringItem{}
	fillJobMonitoringTypedDefinitionFields(&item, models.JSONB{
		"job.allocation_source":   "cluster_ext_slurm_job_cpus_requested_or_node_allocation",
		"job.allocation_accuracy": "job_or_node",
		"job.memory_limit_set":    true,
	})
	if item.AllocationSource != "cluster_ext_slurm_job_cpus_requested_or_node_allocation" || item.AllocationAccuracy != "job_or_node" || !item.MemoryLimitSet {
		t.Fatalf("definition auxiliary fields were not projected: %#v", item)
	}
}
