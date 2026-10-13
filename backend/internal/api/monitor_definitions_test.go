package api

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestBuildMonitorDefinitionIdentityAliases(t *testing.T) {
	aliases, err := buildMonitorDefinitionIdentityAliases([]map[string]string{
		{"cluster.code": "hanhai25", "job.id": "211106", "job.array_job_id": "211068", "job.array_task_id": "2"},
		{"cluster.code": "hanhai25", "job.id": "211107", "job.array_job_id": "211068", "job.array_task_id": "3"},
	})
	if err != nil {
		t.Fatalf("build aliases: %v", err)
	}
	if got := aliases[monitorDefinitionIdentityKey("hanhai25", "211068_2")]; got != "211106" {
		t.Fatalf("array display alias = %q, want 211106", got)
	}
	if got := aliases[monitorDefinitionIdentityKey("hanhai25", "211106")]; got != "211106" {
		t.Fatalf("stable alias = %q, want 211106", got)
	}
}

func TestBuildMonitorDefinitionIdentityAliasesRejectsConflict(t *testing.T) {
	_, err := buildMonitorDefinitionIdentityAliases([]map[string]string{
		{"cluster.code": "hanhai25", "job.id": "211106", "job.array_job_id": "211068", "job.array_task_id": "2"},
		{"cluster.code": "hanhai25", "job.id": "211108", "job.array_job_id": "211068", "job.array_task_id": "2"},
	})
	if err == nil {
		t.Fatal("expected conflicting array display alias to fail")
	}
}

func TestBuildMonitorDefinitionIdentityAliasesIgnoresAggregateArraySummary(t *testing.T) {
	aliases, err := buildMonitorDefinitionIdentityAliases([]map[string]string{
		{"cluster.code": "hanhai22", "job.id": "1252544_[24]", "job.array_job_id": "1252544", "job.array_task_id": "24"},
		{"cluster.code": "hanhai22", "job.id": "1252544_24", "job.array_job_id": "1252544", "job.array_task_id": "24"},
	})
	if err != nil {
		t.Fatalf("aggregate summary must not conflict with concrete task: %v", err)
	}
	if got := aliases[monitorDefinitionIdentityKey("hanhai22", "1252544_24")]; got != "1252544_24" {
		t.Fatalf("concrete task alias = %q, want 1252544_24", got)
	}
	if _, exists := aliases[monitorDefinitionIdentityKey("hanhai22", "1252544_[24]")]; exists {
		t.Fatal("aggregate summary must not be registered as an identity alias")
	}
}

func TestBuildMonitorDefinitionIdentityAliasesPrefersExplicitInternalID(t *testing.T) {
	aliases, err := buildMonitorDefinitionIdentityAliases([]map[string]string{{
		"cluster.code": "hanhai22", "job.id": "1133731_20", "job.internal_id": "1133671",
		"job.array_job_id": "1133731", "job.array_task_id": "20",
	}})
	if err != nil {
		t.Fatalf("build aliases: %v", err)
	}
	for _, candidate := range []string{"1133731_20", "1133671"} {
		if got := aliases[monitorDefinitionIdentityKey("hanhai22", candidate)]; got != "1133671" {
			t.Fatalf("alias %s = %q, want internal id", candidate, got)
		}
	}
}

func TestBuildMonitorDefinitionIdentityAliasesDoesNotMergeParentOnlyTasks(t *testing.T) {
	aliases, err := buildMonitorDefinitionIdentityAliases([]map[string]string{
		{"cluster.code": "hanhai22", "job.id": "1131557", "job.array_job_id": "1131557", "job.array_task_id": "1155"},
		{"cluster.code": "hanhai22", "job.id": "1131557", "job.array_job_id": "1131557", "job.array_task_id": "1157"},
	})
	if err != nil {
		t.Fatalf("build aliases: %v", err)
	}
	for _, task := range []string{"1155", "1157"} {
		displayID := "1131557_" + task
		if got := aliases[monitorDefinitionIdentityKey("hanhai22", displayID)]; got != displayID {
			t.Fatalf("parent-only task alias = %q, want %q", got, displayID)
		}
	}
}

func TestMonitorDefinitionFieldsEqual(t *testing.T) {
	if !monitorDefinitionFieldsEqual(map[string]string{"job.id": "1", "value": "2"}, map[string]string{"value": "2", "job.id": "1"}) {
		t.Fatal("same mapped fields should compare equal")
	}
	if monitorDefinitionFieldsEqual(map[string]string{"job.id": "1", "value": "2"}, map[string]string{"job.id": "1", "value": "3"}) {
		t.Fatal("different mapped values should not compare equal")
	}
}

func TestNormalizeMonitorDefinitionArraySource(t *testing.T) {
	fields := map[string]string{"job.id": "1131557", "job.array_job_id": "1131557", "job.array_task_id": "1155"}
	if !normalizeMonitorDefinitionArraySource(fields) || fields["job.id"] != "1131557_1155" {
		t.Fatalf("array parent identity was not expanded: %#v", fields)
	}
	stable := map[string]string{"job.id": "1131558", "job.array_job_id": "1131557", "job.array_task_id": "1155"}
	if normalizeMonitorDefinitionArraySource(stable) || stable["job.id"] != "1131558" {
		t.Fatalf("real child identity should remain unchanged: %#v", stable)
	}
}

func TestMonitorDefinitionInternalJobIDIsComparable(t *testing.T) {
	mappings := []models.MonitorFieldMapping{
		{FieldKey: "cluster.code"},
		{FieldKey: "job.id"},
		{FieldKey: "job.internal_id"},
	}
	compared, unsupported := monitorDefinitionComparableMappedFields(mappings)
	if len(unsupported) != 0 || len(compared) != 1 || compared[0] != "job.internal_id" {
		t.Fatalf("internal ID comparison fields = %#v, unsupported = %#v", compared, unsupported)
	}
	current := models.JobCurrent{Values: models.JSONB{"job.internal_id": "1133419"}}
	if got := monitorDefinitionCurrentComparableValue(current, "job.internal_id"); got != "1133419" {
		t.Fatalf("internal ID = %q, want 1133419", got)
	}
}

func TestMonitorDefinitionJobDetailsAreComparable(t *testing.T) {
	mappings := []models.MonitorFieldMapping{
		{FieldKey: "job.id"},
		{FieldKey: "job.account"},
		{FieldKey: "job.command"},
		{FieldKey: "job.workdir"},
		{FieldKey: "job.stdout"},
		{FieldKey: "job.stderr"},
	}
	compared, unsupported := monitorDefinitionComparableMappedFields(mappings)
	want := []string{"job.account", "job.command", "job.workdir", "job.stdout", "job.stderr"}
	if len(unsupported) != 0 || strings.Join(compared, ",") != strings.Join(want, ",") {
		t.Fatalf("detail fields = %#v, unsupported = %#v", compared, unsupported)
	}
	current := models.JobCurrent{Values: models.JSONB{
		"account": "research", "command": "python train.py", "workdir": "/work/job",
		"stdout": "slurm.out", "stderr": "slurm.err",
	}}
	for field, wantValue := range map[string]string{
		"job.account": "research", "job.command": "python train.py", "job.workdir": "/work/job",
		"job.stdout": "slurm.out", "job.stderr": "slurm.err",
	} {
		if got := monitorDefinitionCurrentComparableValue(current, field); got != wantValue {
			t.Fatalf("%s current value = %q, want %q", field, got, wantValue)
		}
	}
}

func TestMonitorDefinitionRuntimeNumbersAreComparable(t *testing.T) {
	mappings := []models.MonitorFieldMapping{
		{FieldKey: "job.id"}, {FieldKey: "job.cpu_usage_cores"}, {FieldKey: "job.memory_bytes"},
		{FieldKey: "job.read_bps"}, {FieldKey: "job.write_bps"}, {FieldKey: "job.processes"},
		{FieldKey: "job.gpu_memory_bytes"}, {FieldKey: "job.gpu_processes"},
	}
	compared, unsupported := monitorDefinitionComparableMappedFields(mappings)
	if len(unsupported) != 0 || len(compared) != 7 {
		t.Fatalf("runtime fields = %#v, unsupported = %#v", compared, unsupported)
	}
	current := models.JobCurrent{CPU: 1, Memory: 2, ReadBPS: 3, WriteBPS: 4, Processes: 5, GPUMemory: 6, GPUProcesses: 7}
	for field, want := range map[string]string{
		"job.cpu_usage_cores": "1", "job.memory_bytes": "2", "job.read_bps": "3", "job.write_bps": "4",
		"job.processes": "5", "job.gpu_memory_bytes": "6", "job.gpu_processes": "7",
	} {
		if got := monitorDefinitionCurrentComparableValue(current, field); got != want {
			t.Fatalf("%s = %q, want %q", field, got, want)
		}
	}
	if !monitorDefinitionRuntimeFieldsOnly(compared) {
		t.Fatalf("runtime fields rejected by time-aligned comparison: %#v", compared)
	}
	if monitorDefinitionRuntimeFieldsOnly(append(compared, "job.state")) {
		t.Fatal("time-aligned runtime comparison accepted a non-runtime field")
	}
	if got := monitorDefinitionComparisonBaseline(""); got != "platform_archive" {
		t.Fatalf("default baseline = %q", got)
	}
	if got := monitorDefinitionComparisonBaseline("legacy_query"); got != "legacy_query" {
		t.Fatalf("explicit baseline = %q", got)
	}
}

func TestMonitorDefinitionNodeMembershipIsComparedAsSet(t *testing.T) {
	mappings := []models.MonitorFieldMapping{
		{FieldKey: "cluster.code"},
		{FieldKey: "job.id"},
		{FieldKey: "job.node", SourceKind: "label", SourceKey: "node"},
	}
	compared, unsupported := monitorDefinitionComparableMappedFields(mappings)
	if len(unsupported) != 0 || len(compared) != 1 || compared[0] != "job.nodes" {
		t.Fatalf("node comparison fields = %#v, unsupported = %#v", compared, unsupported)
	}
	samples := []monitorDefinitionJobSample{
		{JobID: "42", Fields: map[string]string{"job.node": "node-b"}},
		{JobID: "42", Fields: map[string]string{"job.node": "node-a"}},
		{JobID: "42", Fields: map[string]string{"job.node": "node-a"}},
	}
	if monitorDefinitionRawSamplesConflict(samples, compared) {
		t.Fatal("different node rows must be aggregated instead of reported as conflicts")
	}
	if got := monitorDefinitionRawComparableValue(samples, "job.nodes"); got != "node-a,node-b" {
		t.Fatalf("raw node set = %q, want node-a,node-b", got)
	}
	current := models.JobCurrent{Values: models.JSONB{"nodes": []any{"node-b", "node-a", "node-a"}}}
	if got := monitorDefinitionCurrentComparableValue(current, "job.nodes"); got != "node-a,node-b" {
		t.Fatalf("platform node set = %q, want node-a,node-b", got)
	}
}

func TestMonitorDefinitionNodeReverseGapClassification(t *testing.T) {
	tests := []struct {
		name              string
		rawCovered        bool
		legacyWriterCount int
		want              string
	}{
		{name: "retired writer and no live source is sticky", legacyWriterCount: 0, want: "legacy_sticky_node_value"},
		{name: "live source without materialization is actionable", rawCovered: true, legacyWriterCount: 0, want: "missing_in_definition"},
		{name: "active legacy writer keeps gap actionable", legacyWriterCount: 1, want: "missing_in_definition"},
		{name: "unknown writer state keeps gap actionable", legacyWriterCount: -1, want: "missing_in_definition"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := monitorDefinitionNodeReverseGapStatus(test.rawCovered, test.legacyWriterCount); got != test.want {
				t.Fatalf("status = %q, want %q", got, test.want)
			}
		})
	}
}

func TestMonitorDefinitionComparisonJobIDUsesNormalizedStableID(t *testing.T) {
	fields := map[string]string{"job.id": "1133404", "job.array_job_id": "1133403", "job.array_task_id": "2"}
	if got := monitorDefinitionComparisonJobID(fields); got != "1133404" {
		t.Fatalf("comparison job ID = %q, want 1133404", got)
	}
	if got := monitorDefinitionComparisonJobID(map[string]string{"job.id": "1137162_[86]", "job.array_job_id": "1137162", "job.array_task_id": "86"}); got != "1137162_[86]" {
		t.Fatalf("pending summary comparison ID = %q, want scheduler identity", got)
	}
}

func TestMonitorDefinitionArrayTaskDisplayID(t *testing.T) {
	if got := monitorDefinitionArrayTaskDisplayID(map[string]string{
		"job.id": "231343", "job.array_job_id": "231343", "job.array_task_id": "37",
	}); got != "231343_37" {
		t.Fatalf("display ID = %q, want 231343_37", got)
	}
	if got := monitorDefinitionArrayTaskDisplayID(map[string]string{
		"job.id": "231343_37", "job.array_job_id": "231343", "job.array_task_id": "37",
	}); got != "" {
		t.Fatalf("already normalized job unexpectedly produced %q", got)
	}
}

func TestMonitorDefinitionRuntimeIdentityUsesConfiguredUniqueFields(t *testing.T) {
	mappings := []models.MonitorFieldMapping{
		{FieldKey: "cluster.code", UniqueKeyPart: true},
		{FieldKey: "job.id", UniqueKeyPart: true},
		{FieldKey: "job.node", UniqueKeyPart: true},
	}
	identity := monitorDefinitionRuntimeIdentity(map[string]string{"cluster.code": "hanhai25", "job.id": "211106", "job.node": "cnode01"}, mappings)
	if identity != "cluster.code=hanhai25|job.id=211106|job.node=cnode01" {
		t.Fatalf("unexpected configured identity: %s", identity)
	}
}

func TestMonitorDefinitionRuntimeIdentityDoesNotRequireJobFields(t *testing.T) {
	mappings := []models.MonitorFieldMapping{{FieldKey: "host.name", UniqueKeyPart: true}, {FieldKey: "user.name", UniqueKeyPart: true}}
	identity := monitorDefinitionRuntimeIdentity(map[string]string{"host.name": "login01", "user.name": "alice"}, mappings)
	if identity != "host.name=login01|user.name=alice" {
		t.Fatalf("unexpected generic identity: %s", identity)
	}
}

func TestMonitorFieldRulesConvertDefaultAndReject(t *testing.T) {
	mappings := []models.MonitorFieldMapping{
		{FieldKey: "host.name", SourceKind: "label", SourceKey: "host", ValueType: "string", UniqueKeyPart: true, MissingPolicy: "reject", Priority: 10},
		{FieldKey: "process.count", SourceKind: "label", SourceKey: "count", ValueType: "integer", Required: true, MissingPolicy: "reject", Priority: 20},
		{FieldKey: "audit.enabled", SourceKind: "label", SourceKey: "enabled", ValueType: "boolean", MissingPolicy: "default", DefaultValue: "true", Priority: 30},
	}
	mapped := mapMonitorDefinitionSampleWithRules(PrometheusQueryResult{Metric: map[string]string{"host": "login01", "count": "3"}}, mappings)
	if mapped.Rejected || mapped.DefaultedFields != 1 {
		t.Fatalf("unexpected mapping diagnostics: %#v", mapped)
	}
	if mapped.Fields["process.count"] != int64(3) || mapped.Fields["audit.enabled"] != true {
		t.Fatalf("typed values were not preserved: %#v", mapped.Fields)
	}

	invalid := mapMonitorDefinitionSampleWithRules(PrometheusQueryResult{Metric: map[string]string{"host": "login01", "count": "three"}}, mappings)
	if !invalid.Rejected || invalid.ConversionErrors != 1 {
		t.Fatalf("invalid integer must reject the sample: %#v", invalid)
	}
}

func TestConvertMonitorFieldBooleanUsesPositiveNumberSemantics(t *testing.T) {
	for raw, expected := range map[string]bool{"1024": true, "0": false, "-1": false} {
		value, text, err := convertMonitorFieldValue(raw, "boolean")
		if err != nil || value != expected || text != strconv.FormatBool(expected) {
			t.Fatalf("convert boolean %q = (%#v, %q, %v), want %t", raw, value, text, err, expected)
		}
	}
}

func TestMonitorFieldRulesIgnoreConfiguredValues(t *testing.T) {
	mappings := []models.MonitorFieldMapping{
		{FieldKey: "job.id", SourceKind: "label", SourceKey: "job_id", ValueType: "string", UniqueKeyPart: true, MissingPolicy: "reject"},
		{FieldKey: "job.name", SourceKind: "label", SourceKey: "job_name", ValueType: "string", MissingPolicy: "skip_field", IgnoredValues: models.StringList{"job_name", "unknown"}},
	}
	mapped := mapMonitorDefinitionSampleWithRules(PrometheusQueryResult{Metric: map[string]string{"job_id": "42", "job_name": " job_name "}}, mappings)
	if mapped.Rejected || mapped.IgnoredFields != 1 {
		t.Fatalf("ignored attribute should not reject the sample: %#v", mapped)
	}
	if _, exists := mapped.Fields["job.name"]; exists {
		t.Fatalf("ignored value must not be emitted: %#v", mapped.Fields)
	}

	required := []models.MonitorFieldMapping{{FieldKey: "job.id", SourceKind: "label", SourceKey: "job_id", ValueType: "string", UniqueKeyPart: true, MissingPolicy: "reject", IgnoredValues: models.StringList{"unknown"}}}
	rejected := mapMonitorDefinitionSampleWithRules(PrometheusQueryResult{Metric: map[string]string{"job_id": "unknown"}}, required)
	if !rejected.Rejected || rejected.IgnoredFields != 1 {
		t.Fatalf("ignored identity must follow missing-field rejection: %#v", rejected)
	}
}

func TestMonitorFieldRulesIgnoreWhenAllConditionsMatch(t *testing.T) {
	mappings := []models.MonitorFieldMapping{
		{FieldKey: "job.id", SourceKind: "label", SourceKey: "job_id", ValueType: "string", UniqueKeyPart: true, MissingPolicy: "reject", Priority: 10},
		{FieldKey: "job.state", SourceKind: "label", SourceKey: "state", ValueType: "string", MissingPolicy: "skip_field", Priority: 20},
		{FieldKey: "job.reason", SourceKind: "label", SourceKey: "reason", ValueType: "string", MissingPolicy: "skip_field", Priority: 30, IgnoreWhen: models.MonitorFieldConditions{
			{FieldKey: "job.state", Operator: "equals_ci", Value: "running"},
			{FieldKey: "$value", Operator: "slurm_node_list"},
		}},
	}
	running := mapMonitorDefinitionSampleWithRules(PrometheusQueryResult{Metric: map[string]string{"job_id": "42", "state": "RUNNING", "reason": "cnode[01-02]"}}, mappings)
	if running.Rejected || running.IgnoredFields != 1 {
		t.Fatalf("running node-list reason should be ignored: %#v", running)
	}
	if _, exists := running.Fields["job.reason"]; exists {
		t.Fatalf("ignored reason must not be emitted: %#v", running.Fields)
	}
	pending := mapMonitorDefinitionSampleWithRules(PrometheusQueryResult{Metric: map[string]string{"job_id": "43", "state": "pending", "reason": "(Priority)"}}, mappings)
	if pending.Fields["job.reason"] != "(Priority)" || pending.IgnoredFields != 0 {
		t.Fatalf("scheduler reason should be preserved: %#v", pending)
	}
}

func TestValidateMonitorFieldConditionsRequiresEarlierField(t *testing.T) {
	mappings := []models.MonitorFieldMapping{
		{FieldKey: "job.reason", Priority: 10, IgnoreWhen: models.MonitorFieldConditions{{FieldKey: "job.state", Operator: "equals_ci", Value: "running"}}},
		{FieldKey: "job.state", Priority: 20},
	}
	if err := validateMonitorFieldConditions(mappings); err == nil {
		t.Fatal("condition reference must be mapped before the target field")
	}
	mappings[0].Priority = 30
	if err := validateMonitorFieldConditions(mappings); err != nil {
		t.Fatalf("earlier condition reference should be accepted: %v", err)
	}
}

func TestMonitorFieldConflictPolicies(t *testing.T) {
	current := map[string]any{"job.id": "42", "job.cpu": float64(10), "job.owner": "alice", "job.users": []string{"alice"}}
	incoming := map[string]any{"job.id": "42", "job.cpu": float64(20), "job.owner": "bob", "job.users": []string{"bob", "alice"}}
	rejected, conflicts := mergeMonitorDefinitionFields(current, incoming, []models.MonitorFieldMapping{
		{FieldKey: "job.id", ConflictPolicy: "reject", Priority: 10},
		{FieldKey: "job.cpu", ConflictPolicy: "replace", Priority: 20},
		{FieldKey: "job.owner", ConflictPolicy: "keep_first", Priority: 30},
		{FieldKey: "job.users", ValueType: "string_list", ConflictPolicy: "union", Priority: 40},
	})
	users, _ := current["job.users"].([]string)
	if rejected || conflicts != 3 || current["job.cpu"] != float64(20) || current["job.owner"] != "alice" || len(users) != 2 || users[0] != "alice" || users[1] != "bob" {
		t.Fatalf("conflict policies were not applied: rejected=%v conflicts=%d fields=%#v", rejected, conflicts, current)
	}

	rejected, _ = mergeMonitorDefinitionFields(current, map[string]any{"job.id": "43"}, []models.MonitorFieldMapping{{FieldKey: "job.id", ConflictPolicy: "reject"}})
	if !rejected {
		t.Fatal("reject policy must reject a conflicting field")
	}
}

func TestConvertMonitorFieldStringList(t *testing.T) {
	value, text, err := convertMonitorFieldValue(" alice ", "string_list")
	items, ok := value.([]string)
	if err != nil || !ok || text != "alice" || len(items) != 1 || items[0] != "alice" {
		t.Fatalf("string list conversion = %#v, %q, %v", value, text, err)
	}
	if fieldType, reusable := monitorFieldTypeFromPlatformVariable("table"); !reusable || fieldType != "string_list" {
		t.Fatalf("table field contract = %q, reusable=%v", fieldType, reusable)
	}
}

func TestMonitorDefinitionRequestValidatesFieldRules(t *testing.T) {
	_, mappings, err := monitorDefinitionFromRequest(monitorDefinitionRequest{
		Key: "job.cpu", Name: "CPU", DataSourceID: 1, MetricName: "job_cpu",
		FieldMappings: []monitorFieldMappingRequest{{FieldKey: "job.id", DisplayName: "作业", SourceKind: "label", SourceKey: "id", ValueType: "integer", UniqueKeyPart: true, MissingPolicy: "skip_field"}},
	})
	if err != nil {
		t.Fatalf("unexpected request error: %v", err)
	}
	if !mappings[0].Required || mappings[0].MissingPolicy != "reject" {
		t.Fatalf("unique field must be required and rejecting: %#v", mappings[0])
	}
	_, _, err = monitorDefinitionFromRequest(monitorDefinitionRequest{
		Key: "job.cpu", Name: "CPU", DataSourceID: 1, MetricName: "job_cpu",
		FieldMappings: []monitorFieldMappingRequest{{FieldKey: "job.cpu", DisplayName: "CPU", SourceKind: "value", ValueType: "number", MissingPolicy: "default", DefaultValue: "not-a-number"}},
	})
	if err == nil {
		t.Fatal("invalid typed default should be rejected")
	}
}

func TestMonitorDefinitionRequestNormalizesLegacyDirectIdentity(t *testing.T) {
	item, _, err := monitorDefinitionFromRequest(monitorDefinitionRequest{Key: "generic.metric", Name: "通用指标", DataSourceID: 1, MetricName: "generic_metric", IdentityStrategy: "raw_job_id", FieldMappings: []monitorFieldMappingRequest{{FieldKey: "subject.id", DisplayName: "对象", SourceKind: "label", SourceKey: "id", UniqueKeyPart: true}}})
	if err != nil {
		t.Fatalf("unexpected request error: %v", err)
	}
	if item.IdentityStrategy != "direct" {
		t.Fatalf("legacy strategy was not normalized: %s", item.IdentityStrategy)
	}
}

func TestMonitorDefinitionQueryMetricName(t *testing.T) {
	query, err := monitorDefinitionQuery(models.MonitorDefinition{
		SourceMode: "metric_name",
		MetricName: "cluster_ext_login_node_audit_user_violation",
		Selector:   models.JSONB{"job": "node-metrics-fast-hanhai22"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if query != `cluster_ext_login_node_audit_user_violation{job="node-metrics-fast-hanhai22"}` {
		t.Fatalf("unexpected query: %s", query)
	}
}

func TestMonitorDefinitionQueryRejectsInvalidMetricName(t *testing.T) {
	_, err := monitorDefinitionQuery(models.MonitorDefinition{SourceMode: "metric_name", MetricName: "metric name"})
	if err == nil {
		t.Fatal("expected invalid metric name error")
	}
}

func TestMonitorDefinitionQueryRejectsInvalidSelectorLabel(t *testing.T) {
	_, err := monitorDefinitionQuery(models.MonitorDefinition{SourceMode: "metric_name", MetricName: "valid_metric", Selector: models.JSONB{"job-name": "x"}})
	if err == nil {
		t.Fatal("expected invalid selector label error")
	}
}

func TestMonitorDefinitionRequestRequiresLabelSource(t *testing.T) {
	_, _, err := monitorDefinitionFromRequest(monitorDefinitionRequest{
		Key:           "job.array_job_id",
		Name:          "数组作业 ID",
		DataSourceID:  1,
		MetricName:    "cluster_ext_slurm_job_node_info",
		FieldMappings: []monitorFieldMappingRequest{{FieldKey: "job.array_job_id", DisplayName: "数组作业 ID", SourceKind: "label"}},
	})
	if err == nil {
		t.Fatal("expected missing label source error")
	}
}

func TestMonitorDefinitionRequestDefaultsStaleWindow(t *testing.T) {
	item, _, err := monitorDefinitionFromRequest(monitorDefinitionRequest{
		Key: "node.temperature", Name: "节点温度", DataSourceID: 1,
		MetricName: "node_temperature_celsius", SampleInterval: 60,
		FieldMappings: []monitorFieldMappingRequest{{FieldKey: "node.name", DisplayName: "节点", SourceKind: "label", SourceKey: "instance", UniqueKeyPart: true}},
	})
	if err != nil {
		t.Fatalf("unexpected request error: %v", err)
	}
	if item.StaleAfterSeconds != 180 {
		t.Fatalf("stale window = %d, want 180", item.StaleAfterSeconds)
	}
}

func TestMonitorDefinitionSnapshotLegacySourceFallback(t *testing.T) {
	base := models.MonitorDefinition{ID: 7, Key: "job.cpu", Name: "作业 CPU", Description: "legacy", DataSourceID: 3}
	snapshot := models.JSONB{
		"source_mode": "metric_name", "metric_name": "cluster_ext_job_cpu", "sample_interval_seconds": 60,
		"field_mappings": []any{map[string]any{"field_key": "job.id", "display_name": "作业 ID", "source_kind": "label", "source_key": "id", "unique_key_part": true}},
	}
	item, _, err := monitorDefinitionFromSnapshot(base, snapshot)
	if err != nil {
		t.Fatalf("legacy snapshot should load: %v", err)
	}
	if item.ID != 7 || item.Key != "job.cpu" || item.DataSourceID != 3 || item.StaleAfterSeconds != 180 {
		t.Fatalf("legacy fallback was not applied: %#v", item)
	}
}

func TestMonitorDefinitionSensitiveFields(t *testing.T) {
	fields := monitorDefinitionSensitiveFields([]models.MonitorFieldMapping{
		{FieldKey: "job.id", SourceKey: "id"},
		{FieldKey: "process.command", SourceKey: "cmdline"},
		{FieldKey: "user.email", SourceKey: "mail"},
	})
	if len(fields) != 2 || fields[0] != "process.command" || fields[1] != "user.email" {
		t.Fatalf("unexpected sensitive fields: %#v", fields)
	}
}

func TestBuildMonitorFieldCatalogIncludesExistingFields(t *testing.T) {
	items := buildMonitorFieldCatalog(
		[]models.MonitorFieldMapping{
			{MonitorDefinitionID: 7, FieldKey: "job.state", DisplayName: "作业状态", ValueType: "string", Role: "attribute"},
			{MonitorDefinitionID: 7, FieldKey: "job.cpu", DisplayName: "CPU", ValueType: "number", Unit: "cores", Role: "value"},
		},
		map[uint]string{7: "job.current"},
		[]models.PlatformVariable{
			{Key: "job.state", Name: "状态", ValueType: "enum", Config: models.JSONB{"parameter_kind": "object_field", "parameter_role": "field"}},
			{Key: "job.cpu", Name: "CPU", ValueType: "number", Unit: "cores", Config: models.JSONB{"parameter_kind": "object_field", "parameter_role": "field"}},
			{Key: "job.nodes", Name: "节点", ValueType: "table", Config: models.JSONB{"parameter_kind": "object_field", "parameter_role": "field"}},
		},
	)
	if len(items) != 3 {
		t.Fatalf("catalog size = %d, want 3: %#v", len(items), items)
	}
	byKey := map[string]monitorFieldCatalogItem{}
	for _, item := range items {
		byKey[item.FieldKey] = item
	}
	if item := byKey["job.state"]; item.ValueType != "string" || !item.AvailableForMapping || item.Inconsistent || item.PlatformVariableKey != "job.state" {
		t.Fatalf("unexpected job.state catalog item: %#v", item)
	}
	if item := byKey["job.cpu"]; item.Unit != "cores" || item.Role != "value" || len(item.DefinitionKeys) != 1 || item.DefinitionKeys[0] != "job.current" {
		t.Fatalf("unexpected job.cpu catalog item: %#v", item)
	}
	if item := byKey["job.nodes"]; !item.AvailableForMapping || item.ValueType != "string_list" {
		t.Fatalf("list-backed table field should be reusable as a string list: %#v", item)
	}
}

func TestBuildMonitorFieldCatalogDetectsUnitAndIdentityConflicts(t *testing.T) {
	items := buildMonitorFieldCatalog(
		[]models.MonitorFieldMapping{
			{MonitorDefinitionID: 1, FieldKey: "job.id", DisplayName: "Job ID", ValueType: "string", Role: "attribute"},
			{MonitorDefinitionID: 1, FieldKey: "job.memory", DisplayName: "Memory", ValueType: "number", Unit: "MiB", Role: "value"},
		},
		map[uint]string{1: "job.current"},
		[]models.PlatformVariable{
			{Key: "job.id", Name: "Job ID", ValueType: "string", Config: models.JSONB{"parameter_kind": "object_identity", "parameter_role": "identity"}},
			{Key: "job.memory", Name: "Memory", ValueType: "number", Unit: "bytes", Config: models.JSONB{"parameter_kind": "object_field", "parameter_role": "field"}},
		},
	)
	for _, item := range items {
		if !item.Inconsistent {
			t.Fatalf("expected %s to be inconsistent: %#v", item.FieldKey, item)
		}
	}
}

func TestBuildMonitorSourceCatalogIncludesDefinitionsAndQueryRules(t *testing.T) {
	publishedID := uint(8)
	items := buildMonitorSourceCatalog(
		[]models.MonitorDefinition{{
			ID: 3, Key: "node.cpu", Name: "Node CPU", SourceMode: "metric_name", MetricName: "node_cpu_usage",
			Selector: models.JSONB{"site": "dc1"}, SampleInterval: 60, RetentionSeconds: 3600, Enabled: true,
			PublishedVersionID: &publishedID, FieldMappings: []models.MonitorFieldMapping{{FieldKey: "node.name"}, {FieldKey: "node.cpu"}},
		}},
		[]models.PlatformVariable{
			{ID: 4, Key: "job.query.cpu", Name: "Job CPU Query", SourceType: "config", ValueType: "number", RefreshSeconds: 120, Enabled: true, Config: models.JSONB{"parameter_kind": "metric_query", "runtime_type": "job_monitoring", "query": "sum(job_cpu)"}},
			{ID: 5, Key: "job.name", Name: "Job Name", SourceType: "config", Config: models.JSONB{"parameter_kind": "object_field", "field": "name"}},
		},
		nil,
	)
	if len(items) != 2 {
		t.Fatalf("source catalog size = %d, want 2: %#v", len(items), items)
	}
	if items[0].Origin != "monitor_definition" || items[0].Query != `node_cpu_usage{site="dc1"}` || len(items[0].OutputFields) != 2 || !items[0].Published {
		t.Fatalf("unexpected monitor definition source: %#v", items[0])
	}
	if items[1].Origin != "platform_variable" || items[1].Query != "sum(job_cpu)" || items[1].RuntimeType != "job_monitoring" {
		t.Fatalf("unexpected existing query source: %#v", items[1])
	}
}

func TestAnnotateMonitorSourceCatalogDuplicatesIgnoresWhitespace(t *testing.T) {
	items := []monitorSourceCatalogItem{
		{Key: "a", Query: "sum(  metric_a )"},
		{Key: "b", Query: "sum( metric_a )"},
		{Key: "c", Query: "sum(metric_b)"},
	}
	annotateMonitorSourceCatalogDuplicates(items)
	if !items[0].DuplicateQuery || len(items[0].EquivalentKeys) != 1 || items[0].EquivalentKeys[0] != "b" {
		t.Fatalf("first duplicate was not annotated: %#v", items[0])
	}
	if !items[1].DuplicateQuery || items[1].EquivalentKeys[0] != "a" {
		t.Fatalf("second duplicate was not annotated: %#v", items[1])
	}
	if items[2].DuplicateQuery || countMonitorSourceCatalogDuplicateGroups(items) != 1 {
		t.Fatalf("unexpected duplicate grouping: %#v", items)
	}
}

func TestAnnotateMonitorSourceCatalogDuplicatesSkipsSharedVariableAlias(t *testing.T) {
	items := []monitorSourceCatalogItem{
		{Key: "source", SourceMode: "promql", Query: "sum(metric_a)"},
		{Key: "history", SourceMode: "shared_variable", SourceVariableKey: "source", Query: "sum(metric_a)"},
	}
	annotateMonitorSourceCatalogDuplicates(items)
	if items[0].DuplicateQuery || items[1].DuplicateQuery || countMonitorSourceCatalogDuplicateGroups(items) != 0 {
		t.Fatalf("shared variable alias must not be reported as an independent duplicate: %#v", items)
	}
}

func TestAnnotateMonitorSourceCatalogDuplicatesSkipsInactiveRuntimeSource(t *testing.T) {
	items := []monitorSourceCatalogItem{
		{Key: "active", Origin: "platform_variable", SourceMode: "promql", Query: "sum(metric_a)", Enabled: true, Published: true},
		{Key: "disabled", Origin: "platform_variable", SourceMode: "promql", Query: "sum(metric_a)", Enabled: false, Published: false},
	}
	annotateMonitorSourceCatalogDuplicates(items)
	if items[0].DuplicateQuery || items[1].DuplicateQuery || countMonitorSourceCatalogDuplicateGroups(items) != 0 {
		t.Fatalf("inactive source must not be reported as a runtime duplicate: %#v", items)
	}
}

func TestMonitorSourceCatalogVariableOutputs(t *testing.T) {
	variable := models.PlatformVariable{Key: "job.query.info", Config: models.JSONB{"runtime_type": "job_monitoring"}}
	views := []JobMonitoringViewConfig{{AggregationRules: []JobMonitoringAggregationRule{{
		InputVariable: "job.query.info",
		Actions:       []JobMonitoringAggregationAction{{TargetVariable: "job.user"}, {TargetVariable: "job.state"}, {TargetVariable: "job.user"}},
	}}}}
	fields := monitorSourceCatalogVariableOutputs(variable, views)
	if len(fields) != 2 || fields[0] != "job.state" || fields[1] != "job.user" {
		t.Fatalf("unexpected job query output fields: %#v", fields)
	}
	direct := monitorSourceCatalogVariableOutputs(models.PlatformVariable{Key: "cluster.cpu", Config: models.JSONB{"runtime_type": "promql"}}, nil)
	if len(direct) != 1 || direct[0] != "cluster.cpu" {
		t.Fatalf("unexpected direct PromQL output fields: %#v", direct)
	}
}

func TestMonitorDefinitionPortableSnapshotOmitsDatabaseIdentity(t *testing.T) {
	snapshot := monitorDefinitionPortableSnapshot(
		models.MonitorDefinition{ID: 9, Key: "job.cpu", Name: "CPU", DataSourceID: 4, SampleInterval: 60, StaleAfterSeconds: 180, RetentionSeconds: 3600, MaxSeries: 100, MaxRetentionSamples: 1000, StoragePolicy: "current", IdentityStrategy: "raw_job_id"},
		[]models.MonitorFieldMapping{{ID: 12, MonitorDefinitionID: 9, FieldKey: "job.id", DisplayName: "作业", SourceKind: "label", SourceKey: "id", Unit: "count"}},
		models.DataSource{ID: 4, DefinitionKey: "prometheus-main", Name: "Prometheus", Type: "prometheus"},
	)
	raw, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	encoded := string(raw)
	if strings.Contains(encoded, `"data_source_id"`) || strings.Contains(encoded, `"monitor_definition_id"`) || strings.Contains(encoded, `"created_at"`) {
		t.Fatalf("portable snapshot leaked database identity: %s", encoded)
	}
	if !strings.Contains(encoded, `"definition_key":"prometheus-main"`) {
		t.Fatalf("portable snapshot is missing stable data source key: %s", encoded)
	}
	if !strings.Contains(encoded, `"unit":"count"`) {
		t.Fatalf("portable snapshot lost field unit: %s", encoded)
	}
}

func TestMonitorDefinitionPortableReferenceCycle(t *testing.T) {
	items := []monitorDefinitionExportItem{
		{Key: "a", Definition: monitorDefinitionPortableDefinition{Key: "a", IdentityReferenceDefinitionKey: "b"}},
		{Key: "b", Definition: monitorDefinitionPortableDefinition{Key: "b", IdentityReferenceDefinitionKey: "a"}},
	}
	if !monitorDefinitionPortableReferenceCycle(items) {
		t.Fatal("expected portable definition cycle")
	}
	items[1].Definition.IdentityReferenceDefinitionKey = ""
	if monitorDefinitionPortableReferenceCycle(items) {
		t.Fatal("acyclic portable definitions were rejected")
	}
}

func TestMonitorDefinitionRawSamplesConflict(t *testing.T) {
	fields := []string{"job.array_job_id", "job.array_task_id"}
	base := monitorDefinitionJobSample{JobID: "42", Fields: map[string]string{"job.array_job_id": "40", "job.array_task_id": "2"}}
	if monitorDefinitionRawSamplesConflict([]monitorDefinitionJobSample{base, base}, fields) {
		t.Fatal("identical raw samples must not be reported as a conflict")
	}
	other := monitorDefinitionJobSample{JobID: "42", Fields: map[string]string{"job.array_job_id": "40", "job.array_task_id": "3"}}
	if !monitorDefinitionRawSamplesConflict([]monitorDefinitionJobSample{base, other}, fields) {
		t.Fatal("different task IDs must be reported as a conflict")
	}
}

func TestMonitorDefinitionRawCollectionSamplesFormASet(t *testing.T) {
	samples := []monitorDefinitionJobSample{
		{JobID: "42", Fields: map[string]string{"job.users": "bob"}},
		{JobID: "42", Fields: map[string]string{"job.users": "alice"}},
	}
	if monitorDefinitionRawSamplesConflict(samples, []string{"job.users"}) {
		t.Fatal("collection members must be merged instead of reported as conflicts")
	}
	if got := monitorDefinitionRawComparableValue(samples, "job.users"); got != "alice,bob" {
		t.Fatalf("canonical users = %q", got)
	}
	processSamples := []monitorDefinitionJobSample{
		{JobID: "42", Fields: map[string]string{"job.gpu_process_names": "python"}},
		{JobID: "42", Fields: map[string]string{"job.gpu_process_names": "lammps"}},
	}
	if monitorDefinitionRawSamplesConflict(processSamples, []string{"job.gpu_process_names"}) {
		t.Fatal("GPU process names must be merged instead of reported as conflicts")
	}
	if got := monitorDefinitionRawComparableValue(processSamples, "job.gpu_process_names"); got != "lammps,python" {
		t.Fatalf("canonical GPU process names = %q", got)
	}
	current := models.JobCurrent{Values: models.JSONB{"gpu_process_names": []any{"python", "lammps"}}}
	if got := monitorDefinitionCurrentComparableValue(current, "job.gpu_process_names"); got != "lammps,python" {
		t.Fatalf("current GPU process names = %q", got)
	}
	gpuCurrent := models.JobCurrent{Values: models.JSONB{"gpu_indexes": []any{"1", "0"}, "gpu_uuids": []any{"GPU-b", "GPU-a"}}}
	if got := monitorDefinitionCurrentComparableValue(gpuCurrent, "job.gpu_indexes"); got != "0,1" {
		t.Fatalf("current GPU indexes = %q", got)
	}
	if got := monitorDefinitionCurrentComparableValue(gpuCurrent, "job.gpu_uuids"); got != "GPU-a,GPU-b" {
		t.Fatalf("current GPU UUIDs = %q", got)
	}
}

func TestAppendMonitorDefinitionCurrentJobMatchUsesLegacyInternalID(t *testing.T) {
	index := map[string][]monitorDefinitionCurrentJobMatch{}
	current := models.JobCurrent{ID: 7, JobID: "100_2", Values: models.JSONB{"job.internal_id": "106"}}
	appendMonitorDefinitionCurrentJobMatch(index, current.JobID, current, "platform_job_id")
	appendMonitorDefinitionCurrentJobMatch(index, jobArrayCurrentValue(current, "job.internal_id"), current, "job.internal_id")
	if len(index["100_2"]) != 1 || len(index["106"]) != 1 {
		t.Fatalf("expected both display and internal IDs indexed, got %#v", index)
	}
	if index["106"][0].MatchedBy != "job.internal_id" {
		t.Fatalf("unexpected internal match source: %s", index["106"][0].MatchedBy)
	}
}

func TestMonitorDefinitionRawSamplesForCurrentMergesDisplayAndInternalIDs(t *testing.T) {
	raw := map[string][]monitorDefinitionJobSample{
		monitorDefinitionIdentityKey("alpha", "100_2"): {{JobID: "100_2", ClusterCode: "alpha", Fields: map[string]string{"job.programs": "lammps"}}},
		monitorDefinitionIdentityKey("alpha", "106"):   {{JobID: "106", ClusterCode: "alpha", Fields: map[string]string{"job.roles": "anode"}}},
	}
	current := models.JobCurrent{JobID: "100_2", Values: models.JSONB{"job.internal_id": "106"}}
	samples := monitorDefinitionRawSamplesForCurrent(raw, raw[monitorDefinitionIdentityKey("alpha", "106")], current, true)
	if len(samples) != 2 {
		t.Fatalf("expected display and internal samples, got %#v", samples)
	}
	if got := monitorDefinitionRawComparableValue(samples, "job.roles"); got != "anode" {
		t.Fatalf("roles = %q", got)
	}
	if got := monitorDefinitionRawComparableValue(samples, "job.programs"); got != "lammps" {
		t.Fatalf("programs = %q", got)
	}
}

func TestMonitorDefinitionAggregateArrayJobID(t *testing.T) {
	for _, jobID := range []string{"212594_[21]", "212595_[0]", "42_[1-9%2]"} {
		if !monitorDefinitionAggregateArrayJobID(jobID) {
			t.Fatalf("expected %q to be treated as an aggregate array summary", jobID)
		}
	}
	for _, jobID := range []string{"212594_21", "212595", "name_[0]suffix", "_[0]"} {
		if monitorDefinitionAggregateArrayJobID(jobID) {
			t.Fatalf("did not expect %q to be treated as an aggregate array summary", jobID)
		}
	}
}
