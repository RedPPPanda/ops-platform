package api

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func TestParseJobMonitoringRequestRejectsUnsupportedSort(t *testing.T) {
	gin.SetMode(gin.TestMode)
	context, _ := gin.CreateTestContext(httptest.NewRecorder())
	context.Request = httptest.NewRequest("GET", "/api/v1/jobs/metrics?sort=unknown", nil)

	_, err := parseJobMonitoringRequest(context, jobMetricConfig{
		View: JobMonitoringViewConfig{
			SortOptions: []JobMonitoringSortOption{{Label: "CPU", Value: "cpu"}},
		},
	})
	if err == nil {
		t.Fatal("expected unsupported sort error")
	}
}

func TestParseJobMonitoringRequestNormalizesPagingAndSortOrder(t *testing.T) {
	gin.SetMode(gin.TestMode)
	context, _ := gin.CreateTestContext(httptest.NewRecorder())
	context.Request = httptest.NewRequest("GET", "/api/v1/jobs/metrics?page=-2&page_size=999&sort=cpu&sort_order=sideways", nil)

	req, err := parseJobMonitoringRequest(context, jobMetricConfig{
		View: JobMonitoringViewConfig{
			SortOptions: []JobMonitoringSortOption{{Label: "CPU", Value: "cpu"}},
		},
	})
	if err != nil {
		t.Fatalf("unexpected request parse error: %v", err)
	}
	if req.Page != 1 {
		t.Fatalf("expected page 1, got %d", req.Page)
	}
	if req.PageSize != 500 {
		t.Fatalf("expected capped page size 500, got %d", req.PageSize)
	}
	if req.SortOrder != "desc" {
		t.Fatalf("expected normalized desc sort order, got %q", req.SortOrder)
	}
}

func TestEscapePrometheusRegexValueQuotesRegexInput(t *testing.T) {
	value := escapePrometheusRegexValue(`node-01.*"`)
	if value != `node-01\\.\\*\"` {
		t.Fatalf("unexpected escaped regex value: %q", value)
	}
}

func TestJobMonitoringSampleIdentityUsesConfiguredLabels(t *testing.T) {
	config := jobMetricConfig{
		LabelAliases: map[string]string{"$job_id_label": "slurm_job_id"},
		QueryIdentities: map[string]JobMonitoringIdentityConfig{
			"cpu": {
				ValueFrom: "labels",
				Labels:    []string{"$job_id_label", "job_id"},
			},
		},
	}
	sample := PrometheusQueryResult{Metric: map[string]string{"job_id": "fallback", "slurm_job_id": "configured"}}
	if got := jobMonitoringSampleIdentity(config, "cpu", sample); got != "configured" {
		t.Fatalf("expected configured label identity, got %q", got)
	}
}

func TestJobMonitoringSampleIdentityRequiresConfig(t *testing.T) {
	config := jobMetricConfig{LabelAliases: map[string]string{"$job_id_label": "job_id"}}
	sample := PrometheusQueryResult{Metric: map[string]string{"job_id": "123"}}
	if got := jobMonitoringSampleIdentity(config, "cpu", sample); got != "" {
		t.Fatalf("expected no identity without query config, got %q", got)
	}
}

func TestParseJobMonitoringAggregationActionsKeepsTargetVariable(t *testing.T) {
	actions := parseJobMonitoringAggregationActions([]any{
		map[string]any{
			"op":                  "set_from_label_candidates_if_empty",
			"target":              "job_name",
			"target_variable":     "job.name",
			"labels":              []any{"job_name", "jobname"},
			"ignore_values":       []any{"job_name"},
			"require_valid_state": true,
		},
	})
	if len(actions) != 1 {
		t.Fatalf("expected one action, got %d", len(actions))
	}
	if actions[0].TargetVariable != "job.name" {
		t.Fatalf("expected target variable to be parsed, got %q", actions[0].TargetVariable)
	}
	if len(actions[0].Labels) != 2 || actions[0].Labels[1] != "jobname" {
		t.Fatalf("expected label candidates to be parsed, got %#v", actions[0].Labels)
	}
	if len(actions[0].IgnoreValues) != 1 || actions[0].IgnoreValues[0] != "job_name" {
		t.Fatalf("expected ignore values to be parsed, got %#v", actions[0].IgnoreValues)
	}
	if !actions[0].RequireValidState {
		t.Fatal("expected require_valid_state to be parsed")
	}
}

func TestApplyJobAggregationActionWritesTargetVariableValue(t *testing.T) {
	group := &jobAggregation{
		item:           JobMonitoringItem{},
		variableValues: models.JSONB{},
	}
	action := JobMonitoringAggregationAction{
		Op:             "set_field",
		Target:         "cpu",
		TargetVariable: "job.cpu_usage_cores",
	}
	applyJobAggregationAction(group, jobMetricConfig{}, "cpu", PrometheusQueryResult{}, 2.5, nil, action)
	if got := group.variableValues["job.cpu_usage_cores"]; got != 2.5 {
		t.Fatalf("expected target variable value 2.5, got %#v", got)
	}
}

func TestApplyJobAggregationActionCollectsTargetVariableSet(t *testing.T) {
	group := &jobAggregation{
		item:           JobMonitoringItem{},
		variableValues: models.JSONB{},
		variableSets:   map[string]map[string]struct{}{},
		sets:           map[string]map[string]struct{}{},
		nodes:          map[string]struct{}{},
	}
	action := JobMonitoringAggregationAction{
		Op:             "collect_from_label",
		Target:         "nodes",
		TargetVariable: "job.nodes",
		Label:          "node",
	}
	sample := PrometheusQueryResult{Metric: map[string]string{"node": "node-a"}}
	applyJobAggregationAction(group, jobMetricConfig{}, "cluster_info", sample, 0, nil, action)
	values, ok := group.variableValues["job.nodes"].([]string)
	if !ok || len(values) != 1 || values[0] != "node-a" {
		t.Fatalf("expected collected target variable set, got %#v", group.variableValues["job.nodes"])
	}
}

func TestApplyJobAggregationActionSetsStaticField(t *testing.T) {
	group := &jobAggregation{
		item:           JobMonitoringItem{},
		variableValues: models.JSONB{},
	}
	action := JobMonitoringAggregationAction{
		Op:     "set_static_field",
		Target: "allocation_accuracy",
		Value:  "job",
	}
	applyJobAggregationAction(group, jobMetricConfig{}, "allocated_cpu", PrometheusQueryResult{}, 0, nil, action)
	if group.item.AllocationAccuracy != "job" {
		t.Fatalf("expected allocation accuracy to be set, got %q", group.item.AllocationAccuracy)
	}
}

func TestApplyJobAggregationActionSetsBoolFromNumber(t *testing.T) {
	group := &jobAggregation{
		item:           JobMonitoringItem{},
		variableValues: models.JSONB{},
	}
	action := JobMonitoringAggregationAction{
		Op:       "set_bool_from_number",
		Target:   "memory_limit_set",
		Operator: ">",
		Value:    "0",
	}
	applyJobAggregationAction(group, jobMetricConfig{}, "allocated_memory", PrometheusQueryResult{}, 1024, nil, action)
	if !group.item.MemoryLimitSet {
		t.Fatal("expected memory_limit_set to be true")
	}
}

func TestApplyJobAggregationActionSetsFromLabelCandidatesIfEmpty(t *testing.T) {
	group := &jobAggregation{
		item:           JobMonitoringItem{},
		variableValues: models.JSONB{},
	}
	action := JobMonitoringAggregationAction{
		Op:             "set_from_label_candidates_if_empty",
		Target:         "job_name",
		TargetVariable: "job.name",
		Labels:         []string{"job_name", "jobname"},
		IgnoreValues:   []string{"job_name"},
	}
	sample := PrometheusQueryResult{Metric: map[string]string{"job_name": "job_name", "jobname": "train.py"}}
	applyJobAggregationAction(group, jobMetricConfig{}, "program_info", sample, 0, nil, action)
	if group.item.JobName != "train.py" {
		t.Fatalf("expected fallback job name, got %q", group.item.JobName)
	}
	if got := group.variableValues["job.name"]; got != "train.py" {
		t.Fatalf("expected job.name variable, got %#v", got)
	}
}

func TestApplyJobAggregationActionCanRequireValidState(t *testing.T) {
	group := &jobAggregation{
		item:           JobMonitoringItem{},
		variableValues: models.JSONB{},
	}
	config := jobMetricConfig{
		ValidJobStates: map[string]struct{}{"RUNNING": {}},
	}
	action := JobMonitoringAggregationAction{
		Op:                "set_from_label",
		Target:            "state",
		TargetVariable:    "job.state",
		Label:             "state",
		RequireValidState: true,
	}
	applyJobAggregationAction(group, config, "cluster_info", PrometheusQueryResult{Metric: map[string]string{"state": "COMPLETED"}}, 0, nil, action)
	if group.item.State != "" {
		t.Fatalf("expected invalid state sample to be ignored, got %q", group.item.State)
	}
	applyJobAggregationAction(group, config, "cluster_info", PrometheusQueryResult{Metric: map[string]string{"state": "RUNNING"}}, 0, nil, action)
	if group.item.State != "RUNNING" {
		t.Fatalf("expected valid state to be set, got %q", group.item.State)
	}
}

func TestApplyJobAggregationActionCollectsDeviceIdentityFromMapping(t *testing.T) {
	group := &jobAggregation{
		item:    JobMonitoringItem{},
		gpuIdx:  map[string]struct{}{},
		gpus:    map[string]struct{}{},
		gpuUtil: map[string]float64{},
	}
	config := jobMetricConfig{
		DeviceMappings: map[string]JobMonitoringDeviceMapping{
			"gpu": {
				Key:                 "gpu",
				IdentityLabel:       "uuid",
				FallbackIndexLabels: []string{"gpu", "gpu_index", "index"},
			},
		},
	}
	action := JobMonitoringAggregationAction{
		Op:             "collect_device_identity",
		DeviceMapping:  "gpu",
		TargetVariable: "job.gpu_identity",
	}
	sample := PrometheusQueryResult{Metric: map[string]string{"uuid": "GPU-a", "gpu": "3"}}
	devices := map[string]map[string]deviceSnapshot{"gpu": {"GPU-a": {index: "1", utilization: 72.5}}}
	applyJobAggregationAction(group, config, "gpu_info", sample, 0, devices, action)
	if _, ok := group.gpus["GPU-a"]; !ok {
		t.Fatalf("expected uuid to be collected")
	}
	if _, ok := group.gpuIdx["1"]; !ok {
		t.Fatalf("expected mapped index to be collected, got %#v", group.gpuIdx)
	}
	if got := group.gpuUtil["GPU-a"]; got != 72.5 {
		t.Fatalf("expected utilization to be collected, got %#v", got)
	}
}

func TestSetJobAggregationFinalVariableValuesUsesConfigRules(t *testing.T) {
	group := &jobAggregation{
		item: JobMonitoringItem{
			Users:     []string{"alice"},
			GPUMemory: 2048,
		},
		variableValues: models.JSONB{},
	}
	config := jobMetricConfig{
		FinalizeRules: []JobMonitoringFinalizeRule{
			{TargetVariable: "job.users", SourceField: "users"},
			{TargetVariable: "job.gpu_memory_bytes", SourceField: "gpu_memory"},
			{TargetVariable: "job.gpu_usage_percent", SourceField: "gpu_usage_percent", SkipEmpty: true},
		},
	}
	setJobAggregationFinalVariableValues(group, config)
	users, ok := group.variableValues["job.users"].([]string)
	if !ok || len(users) != 1 || users[0] != "alice" {
		t.Fatalf("expected users finalized, got %#v", group.variableValues["job.users"])
	}
	if got := group.variableValues["job.gpu_memory_bytes"]; got != 2048.0 {
		t.Fatalf("expected gpu memory finalized, got %#v", got)
	}
	if _, ok := group.variableValues["job.gpu_usage_percent"]; ok {
		t.Fatalf("expected empty pointer field to be skipped")
	}
}

func TestSortJobsUsesVariableValues(t *testing.T) {
	items := []JobMonitoringItem{
		{JobID: "b", Values: models.JSONB{"job.cpu_usage_cores": 1.0}},
		{JobID: "a", Values: models.JSONB{"job.cpu_usage_cores": 4.0}},
	}
	config := jobMetricConfig{
		Fields: map[string]JobMonitoringFieldDefinition{
			"job.cpu_usage_cores": {Key: "job.cpu_usage_cores", Field: "cpu"},
		},
	}
	got := sortJobs(items, "job.cpu_usage_cores", "desc", config)
	if got[0].JobID != "a" {
		t.Fatalf("expected variable value sort to put job a first, got %q", got[0].JobID)
	}
}

func TestJobMonitoringValueResolvesFieldVariableAliases(t *testing.T) {
	item := JobMonitoringItem{JobID: "a", Values: models.JSONB{"job.cpu_usage_cores": 4.0}}
	config := jobMetricConfig{
		Fields: map[string]JobMonitoringFieldDefinition{
			"cpu":                 {Key: "cpu", VariableKey: "job.cpu_usage_cores", Field: "cpu"},
			"job.cpu_usage_cores": {Key: "job.cpu_usage_cores", VariableKey: "job.cpu_usage_cores", Field: "cpu"},
		},
	}
	if got, ok := jobMonitoringNumericValue(item, config, "cpu"); !ok || got != 4.0 {
		t.Fatalf("expected cpu alias to resolve variable value 4.0, got %#v ok=%v", got, ok)
	}
	if got, ok := jobMonitoringNumericValue(item, config, "job.cpu_usage_cores"); !ok || got != 4.0 {
		t.Fatalf("expected variable key to resolve value 4.0, got %#v ok=%v", got, ok)
	}
}

func TestSortJobsUsesFieldAliasVariableValues(t *testing.T) {
	items := []JobMonitoringItem{
		{JobID: "b", Values: models.JSONB{"job.cpu_usage_cores": 1.0}},
		{JobID: "a", Values: models.JSONB{"job.cpu_usage_cores": 4.0}},
	}
	config := jobMetricConfig{
		Fields: map[string]JobMonitoringFieldDefinition{
			"cpu": {Key: "cpu", VariableKey: "job.cpu_usage_cores", Field: "cpu"},
		},
	}
	got := sortJobs(items, "cpu", "desc", config)
	if got[0].JobID != "a" {
		t.Fatalf("expected field alias sort to put job a first, got %q", got[0].JobID)
	}
}

func TestSortJobsUsesConfiguredTextAndListValues(t *testing.T) {
	items := []JobMonitoringItem{
		{JobID: "2", Programs: []string{"python"}},
		{JobID: "1", Programs: []string{"bash"}},
	}
	config := jobMetricConfig{
		Fields: map[string]JobMonitoringFieldDefinition{
			"programs": {Key: "programs", Field: "programs"},
		},
	}
	got := sortJobs(items, "programs", "asc", config)
	if got[0].JobID != "1" {
		t.Fatalf("expected program text sort to put bash first, got %q", got[0].JobID)
	}
	got = sortJobs(items, "programs", "desc", config)
	if got[0].JobID != "2" {
		t.Fatalf("expected program desc sort to put python first, got %q", got[0].JobID)
	}
}

func TestEvaluateJobSummaryValueUsesVariableValues(t *testing.T) {
	items := []JobMonitoringItem{
		{JobID: "a", Values: models.JSONB{"job.cpu_usage_cores": 2.0}},
		{JobID: "b", Values: models.JSONB{"job.cpu_usage_cores": 3.0}},
	}
	config := jobMetricConfig{
		Fields: map[string]JobMonitoringFieldDefinition{
			"job.cpu_usage_cores": {Key: "job.cpu_usage_cores", Field: "cpu"},
		},
	}
	got := evaluateJobSummaryValue(items, JobMonitoringSummaryConfig{Op: "sum", Field: "job.cpu_usage_cores"}, config)
	if got != 5.0 {
		t.Fatalf("expected summary to sum variable values, got %v", got)
	}
}

func TestEvaluateJobSummaryValueUsesFieldAliasVariableValues(t *testing.T) {
	items := []JobMonitoringItem{
		{JobID: "a", Values: models.JSONB{"job.cpu_usage_cores": 2.0}},
		{JobID: "b", Values: models.JSONB{"job.cpu_usage_cores": 3.0}},
	}
	config := jobMetricConfig{
		Fields: map[string]JobMonitoringFieldDefinition{
			"cpu": {Key: "cpu", VariableKey: "job.cpu_usage_cores", Field: "cpu"},
		},
	}
	got := evaluateJobSummaryValue(items, JobMonitoringSummaryConfig{Op: "sum", Field: "cpu"}, config)
	if got != 5.0 {
		t.Fatalf("expected summary to sum field alias variable values, got %v", got)
	}
}

func TestJobMonitoringSummaryValuesUsesConfigTargets(t *testing.T) {
	items := []JobMonitoringItem{
		{JobID: "a", Values: models.JSONB{"job.custom_score": 2.0}},
		{JobID: "b", Values: models.JSONB{"job.custom_score": 3.0}},
	}
	config := jobMetricConfig{
		Fields: map[string]JobMonitoringFieldDefinition{
			"job.custom_score": {Key: "job.custom_score", Field: "custom_score"},
		},
		SummaryConfigs: []JobMonitoringSummaryConfig{
			{Key: "job.summary.custom_score", VariableKey: "job.summary.custom_score", Target: "custom_score", Op: "sum", Field: "job.custom_score", Enabled: true},
		},
	}
	got := jobMonitoringSummaryValues(items, config)
	if got["custom_score"] != 5.0 || got["job.summary.custom_score"] != 5.0 {
		t.Fatalf("expected dynamic summary values to be keyed by target and variable, got %#v", got)
	}
}

func TestApplyJobDerivedFieldsUsesVariableValues(t *testing.T) {
	item := JobMonitoringItem{
		JobID: "a",
		Values: models.JSONB{
			"job.cpu_usage_cores":     2.0,
			"job.allocated_cpu_cores": 4.0,
		},
	}
	config := jobMetricConfig{
		View: JobMonitoringViewConfig{
			DerivedFields: []JobMonitoringDerivedField{
				{Key: "cpu_usage_percent", Type: "expression", Expression: "job.cpu_usage_cores / job.allocated_cpu_cores * 100"},
			},
		},
		Fields: map[string]JobMonitoringFieldDefinition{
			"cpu_usage_percent": {Key: "cpu_usage_percent", VariableKey: "job.cpu_usage_percent", Field: "cpu_usage_percent"},
		},
	}
	applyJobDerivedFields(&item, config)
	if item.CPUUsagePercent == nil || *item.CPUUsagePercent != 50.0 {
		t.Fatalf("expected derived CPU percent 50, got %#v", item.CPUUsagePercent)
	}
	if got := item.Values["job.cpu_usage_percent"]; got != 50.0 {
		t.Fatalf("expected derived variable value 50, got %#v", got)
	}
}

func TestApplyJobDerivedFieldsCanDefaultMissingAllocationConfig(t *testing.T) {
	item := JobMonitoringItem{}
	config := jobMetricConfig{
		View: JobMonitoringViewConfig{
			DerivedFields: []JobMonitoringDerivedField{
				{
					Key:          "allocation_accuracy",
					VariableKey:  "job.allocation_accuracy",
					Type:         "condition",
					DefaultValue: "none",
					Rules: []JobMonitoringDerivedRule{
						{Field: "allocation_accuracy", Operator: "present", Skip: true},
					},
				},
				{
					Key:          "allocation_help",
					VariableKey:  "job.allocation_help",
					Type:         "template",
					Template:     "来自 Job 级 Slurm 申请 CPU 指标。",
					DefaultValue: "来自 Job 级 Slurm 申请 CPU 指标。",
					Rules: []JobMonitoringDerivedRule{
						{Field: "allocation_accuracy", Operator: "missing", Template: "缺少 Slurm 申请量指标。"},
						{Field: "allocation_accuracy", Operator: "eq", Value: "none", Template: "缺少 Slurm 申请量指标。"},
					},
				},
			},
		},
		Fields: map[string]JobMonitoringFieldDefinition{
			"allocation_accuracy": {Key: "allocation_accuracy", VariableKey: "job.allocation_accuracy", Field: "allocation_accuracy"},
			"allocation_help":     {Key: "allocation_help", VariableKey: "job.allocation_help", Field: "allocation_help"},
		},
	}
	applyJobDerivedFields(&item, config)
	if item.AllocationAccuracy != "none" {
		t.Fatalf("expected missing allocation accuracy to default to none, got %q", item.AllocationAccuracy)
	}
	if item.AllocationHelp != "缺少 Slurm 申请量指标。" {
		t.Fatalf("expected missing allocation help, got %q", item.AllocationHelp)
	}
}

func TestApplyJobDerivedFieldsUsesGPUHealthBeforeCPUHealth(t *testing.T) {
	allocatedCPU := 64.0
	cpuUsagePercent := 2.0
	allocatedGPU := 4.0
	gpuUsagePercent := 80.0
	item := JobMonitoringItem{
		State:           "running",
		AllocatedCPU:    &allocatedCPU,
		CPUUsagePercent: &cpuUsagePercent,
		AllocatedGPU:    &allocatedGPU,
		GPUUsagePercent: &gpuUsagePercent,
	}
	config := jobMetricConfig{
		View: JobMonitoringViewConfig{
			IdleCPUUsagePercent: 10,
			IdleGPUUsagePercent: 10,
			DerivedFields: []JobMonitoringDerivedField{
				{
					Key:          "health",
					Type:         "condition",
					DefaultValue: "normal",
					Rules: []JobMonitoringDerivedRule{
						{
							Field:    "gpu_usage_percent",
							Operator: "lt",
							Value:    "$idle_gpu_usage_percent",
							Result:   "idle",
							Conditions: []JobMonitoringDerivedCondition{
								{Field: "allocated_gpu", Operator: "gt", Value: "0"},
								{Field: "cpu_usage_percent", Operator: "lt", Value: "$idle_cpu_usage_percent"},
							},
						},
						{
							Field:    "gpu_usage_percent",
							Operator: "lt",
							Value:    "$idle_gpu_usage_percent",
							Result:   "gpu_low",
							Conditions: []JobMonitoringDerivedCondition{
								{Field: "allocated_gpu", Operator: "gt", Value: "0"},
							},
						},
						{
							Field:    "cpu_usage_percent",
							Operator: "lt",
							Value:    "$idle_cpu_usage_percent",
							Result:   "idle",
							Conditions: []JobMonitoringDerivedCondition{
								{Field: "allocated_gpu", Operator: "missing"},
							},
						},
						{
							Field:    "cpu_usage_percent",
							Operator: "lt",
							Value:    "$idle_cpu_usage_percent",
							Result:   "idle",
							Conditions: []JobMonitoringDerivedCondition{
								{Field: "allocated_gpu", Operator: "lte", Value: "0"},
							},
						},
					},
				},
			},
		},
	}
	applyJobDerivedFields(&item, config)
	if item.Health != "normal" {
		t.Fatalf("expected GPU job with active GPU to stay normal even if CPU is low, got %q", item.Health)
	}

	gpuUsagePercent = 1.0
	cpuUsagePercent = 50.0
	applyJobDerivedFields(&item, config)
	if item.Health != "gpu_low" {
		t.Fatalf("expected GPU job with low GPU utilization but active CPU to be gpu_low, got %q", item.Health)
	}

	cpuUsagePercent = 2.0
	applyJobDerivedFields(&item, config)
	if item.Health != "idle" {
		t.Fatalf("expected GPU job with low GPU and low CPU utilization to be idle, got %q", item.Health)
	}
}

func TestApplyJobDerivedFieldsTreatsNilGPUAllocationAsMissing(t *testing.T) {
	allocatedCPU := 80.0
	cpuUsagePercent := 1.25
	item := JobMonitoringItem{
		State:           "running",
		AllocatedCPU:    &allocatedCPU,
		CPUUsagePercent: &cpuUsagePercent,
		Values: models.JSONB{
			"allocated_gpu":           nil,
			"job.allocated_gpu_count": nil,
		},
	}
	config := jobMetricConfig{
		View: JobMonitoringViewConfig{
			IdleCPUUsagePercent: 10,
			IdleGPUUsagePercent: 10,
			DerivedFields: []JobMonitoringDerivedField{
				{
					Key:          "health",
					Type:         "condition",
					DefaultValue: "normal",
					Rules: []JobMonitoringDerivedRule{
						{
							Field:    "cpu_usage_percent",
							Operator: "lt",
							Value:    "$idle_cpu_usage_percent",
							Result:   "idle",
							Conditions: []JobMonitoringDerivedCondition{
								{Field: "allocated_gpu", Operator: "missing"},
							},
						},
					},
				},
			},
		},
		Fields: map[string]JobMonitoringFieldDefinition{
			"allocated_gpu":     {Key: "allocated_gpu", VariableKey: "job.allocated_gpu_count", Field: "allocated_gpu"},
			"cpu_usage_percent": {Key: "cpu_usage_percent", VariableKey: "job.cpu_usage_percent", Field: "cpu_usage_percent"},
			"health":            {Key: "health", VariableKey: "job.health", Field: "health"},
		},
	}
	config.FieldCandidates = jobMonitoringFieldCandidateMap(config.Fields)

	applyJobDerivedFields(&item, config)
	if item.Health != "idle" {
		t.Fatalf("expected CPU-only job with nil GPU allocation to be idle, got %q", item.Health)
	}
}

func TestDeduplicateJobMonitoringItemsUsesLatestObservation(t *testing.T) {
	firstObservedAt := time.Date(2026, 9, 29, 8, 0, 0, 0, time.UTC)
	latestObservedAt := firstObservedAt.Add(time.Minute)
	items := deduplicateJobMonitoringItems([]JobMonitoringItem{
		{JobID: " 12345_1 ", State: "running", ObservedAt: &firstObservedAt},
		{JobID: "12345_1", State: "completed", ObservedAt: &latestObservedAt},
		{JobID: "12346", State: "running"},
		{JobID: ""},
	})
	if len(items) != 2 {
		t.Fatalf("expected one item per job plus one distinct job, got %d", len(items))
	}
	if items[0].JobID != "12345_1" || items[0].State != "completed" {
		t.Fatalf("expected latest normalized item for 12345_1, got %#v", items[0])
	}
}

func TestApplyJobDerivedFieldsDoesNotClassifyMissingCPUAllocationAsOverloaded(t *testing.T) {
	allocatedCPU := 0.0
	cpuUsagePercent := 250.0
	item := JobMonitoringItem{
		JobID:           "12345",
		State:           "running",
		CPUUsagePercent: &cpuUsagePercent,
		AllocatedCPU:    &allocatedCPU,
		AllocatedGPU:    nil,
	}
	config := jobMetricConfig{
		View: JobMonitoringViewConfig{
			OverloadedCPUUsagePercent: 120,
			DerivedFields: []JobMonitoringDerivedField{{
				Key:          "health",
				Type:         "condition",
				DefaultValue: "normal",
				Rules: []JobMonitoringDerivedRule{
					{Field: "allocated_cpu", Operator: "missing", Result: "unknown", Conditions: []JobMonitoringDerivedCondition{{Field: "allocated_gpu", Operator: "missing"}}},
					{Field: "allocated_cpu", Operator: "missing", Result: "unknown", Conditions: []JobMonitoringDerivedCondition{{Field: "allocated_gpu", Operator: "lte", Value: "0"}}},
					{Field: "allocated_cpu", Operator: "lte", Value: "0", Result: "unknown", Conditions: []JobMonitoringDerivedCondition{{Field: "allocated_gpu", Operator: "missing"}}},
					{Field: "cpu_usage_percent", Operator: "gt", Value: "$overloaded_cpu_usage_percent", Result: "overloaded", Conditions: []JobMonitoringDerivedCondition{{Field: "allocated_gpu", Operator: "missing"}}},
				},
			}},
		},
		Fields: map[string]JobMonitoringFieldDefinition{
			"allocated_cpu":     {Key: "allocated_cpu", VariableKey: "job.allocated_cpu_cores", Field: "allocated_cpu"},
			"allocated_gpu":     {Key: "allocated_gpu", VariableKey: "job.allocated_gpu_count", Field: "allocated_gpu"},
			"cpu_usage_percent": {Key: "cpu_usage_percent", VariableKey: "job.cpu_usage_percent", Field: "cpu_usage_percent"},
			"health":            {Key: "health", VariableKey: "job.health", Field: "health"},
		},
	}
	config.FieldCandidates = jobMonitoringFieldCandidateMap(config.Fields)

	applyJobDerivedFields(&item, config)
	if item.Health != "unknown" {
		t.Fatalf("expected missing allocation to be unknown, got %q", item.Health)
	}

	allocatedGPU := 0.0
	item = JobMonitoringItem{
		JobID:           "12346",
		State:           "running",
		CPUUsagePercent: &cpuUsagePercent,
		AllocatedGPU:    &allocatedGPU,
	}
	applyJobDerivedFields(&item, config)
	if item.Health != "unknown" {
		t.Fatalf("expected missing CPU allocation with zero GPU allocation to be unknown, got %q", item.Health)
	}

	allocatedCPU = 10
	item = JobMonitoringItem{
		JobID:           "12347",
		State:           "running",
		CPUUsagePercent: &cpuUsagePercent,
		AllocatedCPU:    &allocatedCPU,
	}
	applyJobDerivedFields(&item, config)
	if item.Health != "overloaded" {
		t.Fatalf("expected valid allocation above threshold to remain overloaded, got %q", item.Health)
	}
}

func TestJobIdleWindowJobIDsFiltersNonRunningAndOverloadedJobs(t *testing.T) {
	items := []JobMonitoringItem{
		{JobID: "1001", State: "running", Health: "normal"},
		{JobID: "1001", State: "RUNNING", Health: "idle"},
		{JobID: "1002", State: "pending", Health: "normal"},
		{JobID: "1003", State: "completing", Health: "overloaded"},
		{JobID: "1004", State: "COMPLETING", Health: "gpu_low"},
		{JobID: "", State: "running", Health: "normal"},
	}
	got := jobIdleWindowJobIDs(items)
	want := []string{"1001", "1004"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected idle window job ids: got %#v want %#v", got, want)
	}
}

func TestJobIdleWindowMinimumElapsedSecondsUsesConfiguredRuntimeGate(t *testing.T) {
	if got := jobIdleWindowMinimumElapsedSeconds(models.JSONB{"min_elapsed_seconds": 21600}, 10800); got != 21600 {
		t.Fatalf("minimum elapsed seconds = %d, want configured 21600", got)
	}
	if got := jobIdleWindowMinimumElapsedSeconds(models.JSONB{}, 10800); got != 10800 {
		t.Fatalf("minimum elapsed seconds = %d, want window fallback 10800", got)
	}
	if got := jobIdleWindowMinimumElapsedSeconds(models.JSONB{"min_elapsed_seconds": -1}, 10800); got != 0 {
		t.Fatalf("negative minimum elapsed seconds = %d, want 0", got)
	}
}

func TestJobCurrentFromItemFallsBackToPersistedStateLabel(t *testing.T) {
	current := jobCurrentFromItem(7, JobMonitoringItem{JobID: "1001"}, JobMonitoringRecord{
		Labels: models.JSONB{"state": "running"},
	}, time.Now(), time.Now())
	if current.State != "RUNNING" {
		t.Fatalf("state = %q, want RUNNING", current.State)
	}
	if current.Terminal {
		t.Fatal("running fallback state must not be terminal")
	}
}

func TestApplyJobIdleWindowHealthRowUpdatesHealthAndValues(t *testing.T) {
	first := time.Date(2026, 7, 7, 14, 0, 0, 0, time.UTC)
	last := first.Add(time.Hour)
	item := JobMonitoringItem{
		JobID:         "1001",
		State:         "running",
		Health:        "normal",
		HealthMessage: "ok",
		Values:        models.JSONB{"job_id": "1001"},
	}
	applyJobIdleWindowHealthRow(&item, jobIdleWindowHealthRow{
		JobID:           "1001",
		Samples:         10,
		IdleSamples:     6,
		IdleRatio:       0.6,
		FirstObservedAt: first,
		LastObservedAt:  last,
	})
	if item.Health != "idle" {
		t.Fatalf("expected health to be idle, got %q", item.Health)
	}
	if item.Values["job.health"] != "idle" || item.Values["health"] != "idle" {
		t.Fatalf("expected health values to be synced, got %#v", item.Values)
	}
	if item.Values["job.idle_window_samples"] != 10 || item.Values["job.idle_window_idle_samples"] != 6 {
		t.Fatalf("expected idle window samples in values, got %#v", item.Values)
	}
	if !strings.Contains(item.HealthMessage, "60.0%") {
		t.Fatalf("expected health message to include idle ratio, got %q", item.HealthMessage)
	}
}

func TestJobMonitoringAttentionFilterRequiresThirtyMinutesRuntime(t *testing.T) {
	filter := JobMonitoringAttentionFilter{HealthValues: []string{"idle", "gpu_low", "overloaded", "unknown"}}
	shortRuntime := 29.0 * 60
	item := JobMonitoringItem{State: "running", Health: "idle", ElapsedSeconds: &shortRuntime}
	if jobMonitoringAttentionFilterMatches(item, filter) {
		t.Fatal("expected short-runtime idle job to be excluded from attention filter")
	}

	longRuntime := 30.0 * 60
	item.ElapsedSeconds = &longRuntime
	if !jobMonitoringAttentionFilterMatches(item, filter) {
		t.Fatal("expected 30-minute idle job to match attention filter")
	}
}

func TestJobMonitoringAttentionFilterUsesStartTimeWhenElapsedMissing(t *testing.T) {
	filter := JobMonitoringAttentionFilter{HealthValues: []string{"idle"}}
	startedRecently := time.Now().Add(-29 * time.Minute)
	if jobMonitoringAttentionFilterMatches(JobMonitoringItem{State: "running", Health: "idle", StartTime: &startedRecently}, filter) {
		t.Fatal("expected recently started job to be excluded from attention filter")
	}

	startedEarlier := time.Now().Add(-31 * time.Minute)
	if !jobMonitoringAttentionFilterMatches(JobMonitoringItem{State: "running", Health: "idle", StartTime: &startedEarlier}, filter) {
		t.Fatal("expected job started over 30 minutes ago to match attention filter")
	}
}

func TestApplyJobDerivedFieldsPreservesConfiguredAllocationConfig(t *testing.T) {
	item := JobMonitoringItem{
		AllocationAccuracy: "job",
		AllocationSource:   "cluster_ext_slurm_job_cpus_requested",
	}
	config := jobMetricConfig{
		View: JobMonitoringViewConfig{
			DerivedFields: []JobMonitoringDerivedField{
				{
					Key:          "allocation_accuracy",
					Type:         "condition",
					DefaultValue: "none",
					Rules: []JobMonitoringDerivedRule{
						{Field: "allocation_accuracy", Operator: "present", Skip: true},
					},
				},
				{
					Key:          "allocation_source",
					Type:         "condition",
					DefaultValue: "none",
					Rules: []JobMonitoringDerivedRule{
						{Field: "allocation_source", Operator: "present", Skip: true},
					},
				},
			},
		},
	}
	applyJobDerivedFields(&item, config)
	if item.AllocationAccuracy != "job" {
		t.Fatalf("expected configured allocation accuracy to be preserved, got %q", item.AllocationAccuracy)
	}
	if item.AllocationSource != "cluster_ext_slurm_job_cpus_requested" {
		t.Fatalf("expected configured allocation source to be preserved, got %q", item.AllocationSource)
	}
}

func TestJobMonitoringResidualNodeProgramItemFiltersCgroupResidue(t *testing.T) {
	item := JobMonitoringItem{
		JobID:            "1030628",
		State:            "RUNNING",
		Health:           "unknown",
		AllocationSource: "none",
		Sources:          []string{"node_ext_slurm_program", "process:exact"},
		Programs:         []string{"julia"},
		Nodes:            []string{"anode32"},
		Values: models.JSONB{
			"sources": []any{"node_ext_slurm_program", "process:exact"},
		},
	}
	if !jobMonitoringResidualNodeProgramItem(item) {
		t.Fatal("expected node-side program residue to be filtered")
	}
}

func TestJobMonitoringResidualNodeProgramItemKeepsSchedulerJobs(t *testing.T) {
	allocatedCPU := 4.0
	item := JobMonitoringItem{
		JobID:            "1030628",
		User:             "user-a",
		State:            "RUNNING",
		Health:           "unknown",
		AllocationSource: "cluster_ext_slurm_job_cpus_requested_or_node_allocation",
		AllocatedCPU:     &allocatedCPU,
		Sources:          []string{"cluster_ext_slurm", "node_ext_slurm_program"},
		Values: models.JSONB{
			"sources": []any{"cluster_ext_slurm", "node_ext_slurm_program"},
		},
	}
	if jobMonitoringResidualNodeProgramItem(item) {
		t.Fatal("expected scheduler-backed job to be kept")
	}
}

func TestValidateJobMonitoringTemplateConfigRejectsBadColumnKey(t *testing.T) {
	err := validateJobMonitoringTemplateConfig(map[string]any{
		"job_monitoring": map[string]any{
			"columns": []any{
				map[string]any{"key": "bad key", "title": "Bad"},
			},
		},
	})
	if err == nil {
		t.Fatal("expected invalid column key error")
	}
}

func TestValidateJobMonitoringTemplateConfigRejectsInvalidAggregationActionShape(t *testing.T) {
	err := validateJobMonitoringTemplateConfig(minimalJobMonitoringTemplateConfig(map[string]any{
		"aggregation_rules": []any{
			map[string]any{
				"input_variable": "job.query.cpu",
				"target_kind":    "cpu",
				"actions": []any{
					map[string]any{"op": "set_field", "target_variable": "job.cpu"},
				},
			},
		},
	}))
	if err == nil {
		t.Fatal("expected missing target error")
	}
}

func TestValidateJobMonitoringTemplateConfigRejectsUnsupportedAggregationActionField(t *testing.T) {
	err := validateJobMonitoringTemplateConfig(minimalJobMonitoringTemplateConfig(map[string]any{
		"aggregation_rules": []any{
			map[string]any{
				"input_variable": "job.query.cpu",
				"target_kind":    "cpu",
				"actions": []any{
					map[string]any{"op": "touch", "target_variable": "job.cpu"},
				},
			},
		},
	}))
	if err == nil {
		t.Fatal("expected unsupported action field error")
	}
}

func TestValidateJobMonitoringTemplateConfigRejectsUnsupportedBoolOperator(t *testing.T) {
	err := validateJobMonitoringTemplateConfig(minimalJobMonitoringTemplateConfig(map[string]any{
		"aggregation_rules": []any{
			map[string]any{
				"input_variable": "job.query.cpu",
				"target_kind":    "cpu",
				"actions": []any{
					map[string]any{"op": "set_bool_from_number", "target": "memory_limit_set", "operator": "roughly", "value": "0"},
				},
			},
		},
	}))
	if err == nil {
		t.Fatal("expected unsupported bool operator error")
	}
}

func TestValidateJobMonitoringTemplateConfigAcceptsNewShape(t *testing.T) {
	err := validateJobMonitoringTemplateConfig(minimalJobMonitoringTemplateConfig(nil))
	if err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
}

func minimalJobMonitoringTemplateConfig(overrides map[string]any) map[string]any {
	config := map[string]any{
		"label_aliases": map[string]any{
			"$job_id_label": "jobid",
			"$node_label":   "node",
			"$role_label":   "role",
			"$user_label":   "user",
		},
		"columns": []any{
			map[string]any{
				"key":       "cpu",
				"title":     "CPU",
				"formatter": "cores",
				"tooltip_variables": []any{
					map[string]any{"name": "cpu", "source": "cpu", "format": "cores"},
				},
			},
		},
		"execution_plan": map[string]any{
			"subject_type":      "job",
			"identity_variable": "job.id",
			"merge":             map[string]any{"strategy": "merge_by_identity"},
			"queries": []any{
				map[string]any{"variable_key": "job.query.cpu", "required": true, "enabled": true, "order": 10},
			},
		},
		"identity_rules": []any{
			map[string]any{
				"target_variable": "job.id",
				"target_field":    "job_id",
				"inputs": []any{
					map[string]any{"variable_key": "job.query.cpu", "value_from": "labels", "label_candidates": []any{"jobid"}},
				},
			},
		},
		"aggregation_rules": []any{
			map[string]any{
				"input_variable": "job.query.cpu",
				"target_kind":    "cpu",
				"actions": []any{
					map[string]any{"op": "set_field", "target": "cpu", "target_variable": "job.cpu"},
				},
			},
		},
		"finalize_rules": []any{
			map[string]any{"target_variable": "job.users", "source_field": "users"},
		},
		"summary_configs": []any{
			map[string]any{"key": "running_jobs", "target": "running_jobs", "op": "count", "formatter": "integer"},
		},
		"top_configs": []any{
			map[string]any{"key": "cpu", "sort_by": "cpu", "formatter": "cores", "limit": 5},
		},
		"record": map[string]any{
			"id_field": "job_id",
			"labels": []any{
				map[string]any{"key": "job_id", "field": "job_id"},
			},
		},
		"sort_options": []any{
			map[string]any{"label": "CPU", "value": "cpu"},
		},
		"health_labels": []any{
			map[string]any{"value": "normal", "label": "正常", "type": "success"},
		},
		"allocation_accuracy_labels": []any{
			map[string]any{"value": "job", "label": "来自 Job 级 Slurm 申请 CPU 指标。"},
		},
		"valid_job_states": []any{"RUNNING", "PENDING"},
	}
	for key, value := range overrides {
		config[key] = value
	}
	return map[string]any{"job_monitoring": config}
}

func TestValidateRepositoryJobMonitoringTemplateConfig(t *testing.T) {
	path := filepath.Join("..", "..", "..", "configs", "metric-templates", "job-monitoring-default.json")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read template config: %v", err)
	}
	var config models.JSONB
	if err := json.Unmarshal(content, &config); err != nil {
		t.Fatalf("decode template config: %v", err)
	}
	templateConfig, ok := config["config"].(map[string]any)
	if !ok {
		t.Fatal("template config payload is missing config object")
	}
	if err := validateJobMonitoringTemplateConfig(templateConfig); err != nil {
		t.Fatalf("template config is invalid: %v", err)
	}
}
