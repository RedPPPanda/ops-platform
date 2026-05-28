package api

import (
	"net/http/httptest"
	"testing"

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
		JobIDLabel: "slurm_job_id",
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
	config := jobMetricConfig{JobIDLabel: "job_id"}
	sample := PrometheusQueryResult{Metric: map[string]string{"job_id": "123"}}
	if got := jobMonitoringSampleIdentity(config, "cpu", sample); got != "" {
		t.Fatalf("expected no identity without query config, got %q", got)
	}
}

func TestParseJobMonitoringAggregationActionsKeepsTargetVariable(t *testing.T) {
	actions := parseJobMonitoringAggregationActions([]any{
		map[string]any{"op": "set_field", "target": "cpu", "target_variable": "job.cpu_usage_cores"},
	})
	if len(actions) != 1 {
		t.Fatalf("expected one action, got %d", len(actions))
	}
	if actions[0].TargetVariable != "job.cpu_usage_cores" {
		t.Fatalf("expected target variable to be parsed, got %q", actions[0].TargetVariable)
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

func TestValidateJobMonitoringTemplateConfigAcceptsNewShape(t *testing.T) {
	err := validateJobMonitoringTemplateConfig(map[string]any{
		"job_monitoring": map[string]any{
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
			"queries": []any{
				map[string]any{"kind": "cpu", "query": "sum(rate(x[5m])) by (jobid)", "enabled": true},
			},
			"summary_configs": []any{
				map[string]any{"key": "running_jobs", "target": "running_jobs", "op": "count", "formatter": "integer"},
			},
			"top_configs": []any{
				map[string]any{"key": "cpu", "sort_by": "cpu", "formatter": "cores", "limit": 5},
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}
}
