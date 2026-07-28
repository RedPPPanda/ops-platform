package api

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestCollectVariableReferenceKeysFindsJSONBAndInputKeys(t *testing.T) {
	refs := collectVariableReferenceKeys(models.JSONB{
		"inputs": []any{
			map[string]any{"key": "job.cpu_usage_cores"},
		},
		"generated_by": models.JSONB{
			"actions": []any{
				map[string]any{"target_variable": "job.cpu_usage_percent"},
			},
		},
	})
	if len(refs) != 2 {
		t.Fatalf("expected two refs, got %#v", refs)
	}
	if refs[0] != "job.cpu_usage_cores" || refs[1] != "job.cpu_usage_percent" {
		t.Fatalf("unexpected refs: %#v", refs)
	}
}

func TestValidateJobMonitoringVariablesWarnsMissingPlatformAggregationRule(t *testing.T) {
	variables := []models.PlatformVariable{
		{
			Key:     "job.id",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "object_identity",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"field":          "job_id",
			},
		},
		{
			Key:     "job.query.cpu",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "metric_query",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"kind":           "cpu",
				"identity": models.JSONB{
					"target_variable": "job.id",
					"value_from":      "labels",
					"labels":          []any{"job_id"},
				},
			},
		},
	}
	builder := &configDiagnosticsBuilder{}
	builder.validateJobMonitoringVariables(variables, nil, map[string]struct{}{"job.id": {}, "job.query.cpu": {}}, map[string]models.PlatformVariable{"job.id": variables[0], "job.query.cpu": variables[1]})
	if len(builder.errors) != 0 || len(builder.warnings) != 1 {
		t.Fatalf("expected one diagnostic warning, got errors=%#v warnings=%#v", builder.errors, builder.warnings)
	}
	if builder.warnings[0].Message != "job_monitoring metric_query kind has no platform-variable aggregation_rule" {
		t.Fatalf("unexpected diagnostic: %#v", builder.warnings[0])
	}
	if builder.warnings[0].Category != "platform_parameter" {
		t.Fatalf("expected platform_parameter category, got %q", builder.warnings[0].Category)
	}
	if builder.warnings[0].Code != "platform_parameter.job_monitoring_metric_query_kind_has_no_platform_variable_aggregation_rule" {
		t.Fatalf("unexpected diagnostic code: %q", builder.warnings[0].Code)
	}
	if builder.warnings[0].Path != "config.kind" {
		t.Fatalf("expected config.kind path, got %q", builder.warnings[0].Path)
	}
	if builder.warnings[0].Suggestion == "" {
		t.Fatalf("expected non-empty suggestion")
	}
}

func TestValidatePlatformVariablesWarnsMissingDiagnosticSchemaField(t *testing.T) {
	variables := []models.PlatformVariable{
		{
			DefinitionKey: "platform.variable.job.id",
			Key:           "job.id",
			Name:          "Job ID",
			Enabled:       true,
			SourceType:    "variable",
			ValueType:     "string",
			Config: models.JSONB{
				"parameter_kind": "object_identity",
				"parameter_role": "identity",
				"source_kind":    "variable",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"field":          "job_id",
				"availability": models.JSONB{
					"scope":      "subject",
					"visibility": "advanced",
					"callable":   true,
					"contexts":   []any{"job_monitoring"},
				},
			},
		},
	}
	builder := &configDiagnosticsBuilder{}
	builder.validatePlatformVariables(variables, nil, nil, map[string]struct{}{"job.id": {}})

	if len(builder.errors) != 0 {
		t.Fatalf("expected no errors, got %#v", builder.errors)
	}
	if len(builder.warnings) != 1 {
		t.Fatalf("expected one warning, got %#v", builder.warnings)
	}
	warning := builder.warnings[0]
	if warning.Message != "platform parameter diagnostic field is missing" {
		t.Fatalf("unexpected warning: %#v", warning)
	}
	if warning.Path != "config.generated_by" {
		t.Fatalf("expected config.generated_by path, got %q", warning.Path)
	}
	if warning.Detail["validation_level"] != "diagnostic" {
		t.Fatalf("expected diagnostic validation level, got %#v", warning.Detail)
	}
	if warning.Suggestion == "" {
		t.Fatalf("expected non-empty suggestion")
	}
}

func TestValidateJobMonitoringVariablesAcceptsTemplateAggregationRule(t *testing.T) {
	variables := []models.PlatformVariable{
		{
			Key:     "job.id",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "object_identity",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"field":          "job_id",
			},
		},
		{
			Key:     "job.query.node_allocation_info",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "metric_query",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"kind":           "node_allocation_info",
				"identity": models.JSONB{
					"target_variable": "job.id",
					"value_from":      "labels",
					"labels":          []any{"job_id"},
				},
			},
		},
	}
	templates := []models.MetricTemplate{
		{
			Enabled: true,
			Config: models.JSONB{
				"job_monitoring": models.JSONB{
					"aggregation_rules": []any{
						map[string]any{
							"input_variable": "job.query.node_allocation_info",
							"target_kind":    "node_allocation_info",
							"actions": []any{
								map[string]any{"op": "touch"},
							},
						},
					},
				},
			},
		},
	}
	builder := &configDiagnosticsBuilder{}
	builder.validateJobMonitoringVariables(variables, templates, map[string]struct{}{"job.id": {}, "job.query.node_allocation_info": {}}, map[string]models.PlatformVariable{"job.id": variables[0], "job.query.node_allocation_info": variables[1]})
	if len(builder.errors) != 0 || len(builder.warnings) != 0 {
		t.Fatalf("expected no diagnostics, got errors=%#v warnings=%#v", builder.errors, builder.warnings)
	}
}

func TestValidateJobMonitoringVariablesReportsMissingMetricQueryIdentity(t *testing.T) {
	variables := []models.PlatformVariable{
		{
			Key:     "job.query.cpu",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "metric_query",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"kind":           "cpu",
			},
		},
		{
			Key:     "job.rule.cpu",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "aggregation_rule",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"kind":           "cpu",
				"actions": []any{
					map[string]any{"op": "touch"},
				},
			},
		},
	}
	builder := &configDiagnosticsBuilder{}
	builder.validateJobMonitoringVariables(variables, nil, map[string]struct{}{"job.query.cpu": {}, "job.rule.cpu": {}}, map[string]models.PlatformVariable{"job.query.cpu": variables[0], "job.rule.cpu": variables[1]})
	if len(builder.errors) != 1 {
		t.Fatalf("expected one diagnostic error, got %#v", builder.errors)
	}
	if builder.errors[0].Message != "job_monitoring metric_query requires identity" {
		t.Fatalf("unexpected diagnostic: %#v", builder.errors[0])
	}
	if builder.errors[0].Path != "config.identity" {
		t.Fatalf("expected config.identity path, got %q", builder.errors[0].Path)
	}
}

func TestValidateJobMonitoringVariablesReportsMissingActionRequiredField(t *testing.T) {
	variables := []models.PlatformVariable{
		{
			Key:     "job.id",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "object_identity",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"field":          "job_id",
			},
		},
		{
			Key:     "job.query.cpu",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "metric_query",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"kind":           "cpu",
				"identity": models.JSONB{
					"target_variable": "job.id",
					"value_from":      "labels",
					"labels":          []any{"job_id"},
				},
			},
		},
		{
			Key:     "job.rule.cpu",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "aggregation_rule",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"kind":           "cpu",
				"actions": []any{
					map[string]any{"op": "set_field", "target": "cpu"},
				},
			},
		},
	}
	variableKeys := map[string]struct{}{"job.id": {}, "job.query.cpu": {}, "job.rule.cpu": {}}
	variablesByKey := map[string]models.PlatformVariable{"job.id": variables[0], "job.query.cpu": variables[1], "job.rule.cpu": variables[2]}
	builder := &configDiagnosticsBuilder{}
	builder.validateJobMonitoringVariables(variables, nil, variableKeys, variablesByKey)
	if len(builder.errors) != 1 {
		t.Fatalf("expected one diagnostic error, got %#v", builder.errors)
	}
	if builder.errors[0].Message != "aggregation action required field is missing" {
		t.Fatalf("unexpected diagnostic: %#v", builder.errors[0])
	}
	if builder.errors[0].Path != "config.actions[].target_variable" {
		t.Fatalf("expected target_variable path, got %q", builder.errors[0].Path)
	}
}

func TestValidateJobMonitoringVariablesAcceptsQueryAggregationClosure(t *testing.T) {
	variables := []models.PlatformVariable{
		{
			Key:     "job.id",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "object_identity",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"field":          "job_id",
			},
		},
		{
			Key:     "job.query.cpu",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "metric_query",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"kind":           "cpu",
				"identity": models.JSONB{
					"target_variable": "job.id",
					"value_from":      "labels",
					"labels":          []any{"job_id"},
				},
			},
		},
		{
			Key:     "job.rule.cpu",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "aggregation_rule",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"kind":           "cpu",
				"actions": []any{
					map[string]any{"op": "set_field", "target": "cpu", "target_variable": "job.cpu"},
				},
			},
		},
		{
			Key:     "job.cpu",
			Enabled: true,
			Config: models.JSONB{
				"parameter_kind": "object_field",
				"runtime_type":   "job_monitoring",
				"subject_type":   "job",
				"field":          "cpu",
				"generated_by": models.JSONB{
					"actions": []any{map[string]any{"variable_key": "job.rule.cpu"}},
				},
			},
		},
	}
	variableKeys := map[string]struct{}{"job.id": {}, "job.query.cpu": {}, "job.rule.cpu": {}, "job.cpu": {}}
	variablesByKey := map[string]models.PlatformVariable{}
	for _, variable := range variables {
		variablesByKey[variable.Key] = variable
	}
	builder := &configDiagnosticsBuilder{}
	builder.validateJobMonitoringVariables(variables, nil, variableKeys, variablesByKey)
	if len(builder.errors) != 0 || len(builder.warnings) != 0 {
		t.Fatalf("expected no diagnostics, got errors=%#v warnings=%#v", builder.errors, builder.warnings)
	}
}

func TestBuildConfigDiagnosticItemAllowsStructuredOverrides(t *testing.T) {
	item := buildConfigDiagnosticItem("error", "platform-variables", "job.cpu", "custom message", map[string]any{
		"category":   "custom_category",
		"code":       "custom.code",
		"path":       "config.field",
		"suggestion": "Fix it.",
		"field":      "cpu",
	})
	if item.Category != "custom_category" || item.Code != "custom.code" || item.Path != "config.field" || item.Suggestion != "Fix it." {
		t.Fatalf("structured overrides not applied: %#v", item)
	}
	if item.Detail["field"] != "cpu" {
		t.Fatalf("expected remaining detail to be preserved, got %#v", item.Detail)
	}
	if _, ok := item.Detail["path"]; ok {
		t.Fatalf("expected structural path to be removed from detail")
	}
}

func TestValidateAlertRulesAcceptsJobIdleWindowWithoutQuery(t *testing.T) {
	builder := &configDiagnosticsBuilder{}
	builder.validateAlertRules([]models.AlertRule{{
		DefinitionKey: "job-health-idle-window-ratio",
		RuleType:      "job_idle_window",
		Enabled:       true,
	}}, nil, nil, nil, nil)

	if len(builder.errors) != 0 || len(builder.warnings) != 0 {
		t.Fatalf("expected no diagnostics, got errors=%#v warnings=%#v", builder.errors, builder.warnings)
	}
}

func TestValidateAlertRulesWarnsForQueryRuleWithoutInput(t *testing.T) {
	builder := &configDiagnosticsBuilder{}
	builder.validateAlertRules([]models.AlertRule{{
		DefinitionKey: "missing-input",
		RuleType:      "promql",
		Enabled:       true,
	}}, nil, nil, nil, nil)

	if len(builder.warnings) != 1 || builder.warnings[0].Message != "enabled alert rule has neither query nor variable reference" {
		t.Fatalf("expected missing input warning, got %#v", builder.warnings)
	}
}

func TestValidateConfigModuleDependenciesWarnsNeverSyncedDependency(t *testing.T) {
	restore := withConfigProjectionTestRegistry()
	defer restore()

	configProjectionRegistry["source"] = configProjectionProjector{Key: "source", Title: "Source", Visible: true}
	configProjectionRegistry["consumer"] = configProjectionProjector{
		Key:           "consumer",
		Title:         "Consumer",
		Visible:       true,
		DiagnosticKey: "consumer",
		Dependencies:  []string{"source"},
	}
	configProjectionVisibleOrder = []string{"source", "consumer"}
	configProjectionStatusEntries["source"] = configProjectionStatusEntry{Key: "source", Title: "Source"}

	builder := &configDiagnosticsBuilder{}
	validateConfigModuleDependencies(builder)

	if len(builder.errors) != 0 || len(builder.warnings) != 1 {
		t.Fatalf("expected one warning, got errors=%#v warnings=%#v", builder.errors, builder.warnings)
	}
	item := builder.warnings[0]
	if item.Code != "config_dependency.never_synced" {
		t.Fatalf("unexpected code: %#v", item)
	}
	if item.Module != "consumer" {
		t.Fatalf("expected consumer module, got %q", item.Module)
	}
	if item.Detail["dependency_key"] != "source" {
		t.Fatalf("expected dependency detail, got %#v", item.Detail)
	}
}

func TestValidateConfigModuleDependenciesErrorsUnhealthyDependency(t *testing.T) {
	restore := withConfigProjectionTestRegistry()
	defer restore()

	now := time.Now()
	configProjectionRegistry["source"] = configProjectionProjector{Key: "source", Title: "Source", Visible: true}
	configProjectionRegistry["consumer"] = configProjectionProjector{
		Key:           "consumer",
		Title:         "Consumer",
		Visible:       true,
		DiagnosticKey: "consumer",
		Dependencies:  []string{"source"},
	}
	configProjectionVisibleOrder = []string{"source", "consumer"}
	configProjectionStatusEntries["source"] = configProjectionStatusEntry{
		Key:           "source",
		Title:         "Source",
		LastAttemptAt: &now,
		LastError:     "broken config",
	}

	builder := &configDiagnosticsBuilder{}
	validateConfigModuleDependencies(builder)

	if len(builder.errors) != 1 || len(builder.warnings) != 0 {
		t.Fatalf("expected one error, got errors=%#v warnings=%#v", builder.errors, builder.warnings)
	}
	item := builder.errors[0]
	if item.Code != "config_dependency.unhealthy" {
		t.Fatalf("unexpected code: %#v", item)
	}
	if item.Detail["dependency_error"] != "broken config" {
		t.Fatalf("expected dependency error detail, got %#v", item.Detail)
	}
}

func withConfigProjectionTestRegistry() func() {
	oldRegistry := configProjectionRegistry
	oldStatusEntries := configProjectionStatusEntries
	oldVisibleOrder := configProjectionVisibleOrder
	oldSyncAllOrder := configProjectionSyncAllOrder
	oldDiagnosticOrder := configProjectionDiagnosticOrder

	configProjectionRegistry = map[string]configProjectionProjector{}
	configProjectionStatusEntries = map[string]configProjectionStatusEntry{}
	configProjectionVisibleOrder = nil
	configProjectionSyncAllOrder = nil
	configProjectionDiagnosticOrder = nil

	return func() {
		configProjectionRegistry = oldRegistry
		configProjectionStatusEntries = oldStatusEntries
		configProjectionVisibleOrder = oldVisibleOrder
		configProjectionSyncAllOrder = oldSyncAllOrder
		configProjectionDiagnosticOrder = oldDiagnosticOrder
	}
}
