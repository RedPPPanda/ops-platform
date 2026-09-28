package jobs

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func TestNormalizeTaskConfigRejectsMissingBusinessDefinition(t *testing.T) {
	tests := []struct {
		name     string
		taskType string
		config   models.JSONB
	}{
		{
			name:     "empty prometheus status sync",
			taskType: TaskPrometheusStatusSync,
			config:   models.JSONB{},
		},
		{
			name:     "empty monitoring cache warmup",
			taskType: TaskMonitoringCacheWarm,
			config:   models.JSONB{},
		},
		{
			name:     "empty platform variable sampling",
			taskType: TaskPlatformVariableSample,
			config:   models.JSONB{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := normalizeTaskConfig(tt.taskType, tt.config); err == nil {
				t.Fatalf("expected missing task config to fail")
			}
		})
	}
}

func TestNormalizePrometheusStatusSyncRequiresExplicitQuery(t *testing.T) {
	config := models.JSONB{
		"source": models.JSONB{
			"kind":             "prometheus",
			"data_source_keys": []any{},
			"cluster_codes":    []any{},
		},
		"query": models.JSONB{
			"mode": "status_sync",
		},
		"transform": models.JSONB{"mode": "none"},
		"sink": models.JSONB{
			"kind":        "cache",
			"target":      "cluster_summary",
			"ttl_seconds": 120,
		},
		"policy": models.JSONB{"sync_cluster_status": true},
	}

	if _, err := normalizeTaskConfig(TaskPrometheusStatusSync, config); err == nil {
		t.Fatalf("expected missing query template to fail")
	}
}

func TestNormalizeTaskConfigAcceptsExplicitDefinition(t *testing.T) {
	config := models.JSONB{
		"source": models.JSONB{
			"kind":             "prometheus",
			"data_source_keys": []any{},
			"cluster_codes":    []any{},
		},
		"query": models.JSONB{
			"mode":     "status_sync",
			"template": "up{${cluster_label}=\"$cluster\"}",
		},
		"transform": models.JSONB{"mode": "none"},
		"sink": models.JSONB{
			"kind":        "cache",
			"target":      "cluster_summary",
			"ttl_seconds": 120,
		},
		"policy": models.JSONB{"sync_cluster_status": true},
	}

	normalized, err := normalizeTaskConfig(TaskPrometheusStatusSync, config)
	if err != nil {
		t.Fatalf("expected explicit task config to pass: %v", err)
	}
	if normalized["source"] == nil || normalized["query"] == nil || normalized["sink"] == nil {
		t.Fatalf("expected normalized config to keep explicit sections: %#v", normalized)
	}
}

func TestTaskCatalogDefaultConfigsPassNormalization(t *testing.T) {
	for _, definition := range taskTypeDefinitions {
		t.Run(definition.Type, func(t *testing.T) {
			if definition.DefaultConfig == nil {
				t.Fatalf("expected default config for task type %s", definition.Type)
			}
			if _, err := normalizeTaskConfig(definition.Type, definition.DefaultConfig()); err != nil {
				t.Fatalf("expected task catalog default config to pass normalization: %v", err)
			}
		})
	}
}

func TestTaskCatalogPrefersConfigPackageDefaults(t *testing.T) {
	defaults := loadScheduledTaskTypeConfigDefaults()
	if len(defaults) == 0 {
		t.Skip("scheduled task config package is not available")
	}
	for _, definition := range taskTypeDefinitions {
		if _, ok := defaults[definition.Type]; !ok {
			continue
		}
		item := scheduledTaskTypeMetadata(definition, defaults)
		if item.DefaultSource != "config" {
			t.Fatalf("expected %s default source to be config, got %s", definition.Type, item.DefaultSource)
		}
		if item.DefaultConfig == nil {
			t.Fatalf("expected %s default config from package", definition.Type)
		}
		return
	}
	t.Skip("no matching scheduled task defaults in config package")
}

func TestExtensionEvaluationTaskDefinitionsAreSupported(t *testing.T) {
	items := []TaskUpdateRequest{
		{Key: "platform_variable_sampling", Type: TaskPlatformVariableSample},
		{Key: "public_extension_task", Type: TaskExtensionEvaluation, Config: models.JSONB{"extension_key": "job-health-alert", "execution_mode": "legacy"}},
	}

	filtered := supportedScheduledTaskItems(items)

	if len(filtered) != 2 || filtered[1].Key != "public_extension_task" {
		t.Fatalf("expected public extension task to be supported, got %#v", filtered)
	}
}

func TestNormalizeExtensionEvaluationRequiresPublicProviderKey(t *testing.T) {
	config, err := normalizeTaskConfig(TaskExtensionEvaluation, models.JSONB{
		"extension_key":  "job-health-alert",
		"execution_mode": "legacy",
	})
	if err != nil {
		t.Fatalf("expected public extension task to normalize: %v", err)
	}
	if config["execution_mode"] != "legacy" {
		t.Fatalf("expected normalized execution mode, got %#v", config["execution_mode"])
	}
}

func TestValidateTaskHandlerReturnsNormalizedConfig(t *testing.T) {
	gin.SetMode(gin.TestMode)
	req := TaskUpdateRequest{
		Key:             "prometheus_status_sync",
		Name:            "Prometheus 状态同步",
		Type:            TaskPrometheusStatusSync,
		Enabled:         true,
		IntervalSeconds: 60,
		Config: models.JSONB{
			"source":    models.JSONB{"kind": "prometheus", "data_source_keys": []any{}, "cluster_codes": []any{}},
			"query":     models.JSONB{"mode": "status_sync", "template": "up"},
			"transform": models.JSONB{"mode": "none"},
			"sink":      models.JSONB{"kind": "cache", "target": "cluster_summary", "ttl_seconds": 120},
			"policy":    models.JSONB{"sync_cluster_status": true},
		},
	}
	body, _ := json.Marshal(req)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/tasks/validate", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	ValidateTask(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", recorder.Code)
	}
	var res TaskValidationResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !res.Valid {
		t.Fatalf("expected valid response, got error %q", res.Error)
	}
	if res.NormalizedConfig == nil || res.NormalizedConfig["query"] == nil {
		t.Fatalf("expected normalized config in response: %#v", res)
	}
}

func TestValidateTaskHandlerReturnsValidationError(t *testing.T) {
	gin.SetMode(gin.TestMode)
	req := TaskUpdateRequest{
		Key:             "bad",
		Name:            "Bad",
		Type:            TaskPrometheusStatusSync,
		Enabled:         true,
		IntervalSeconds: 60,
		Config:          models.JSONB{},
	}
	body, _ := json.Marshal(req)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/tasks/validate", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	ValidateTask(ctx)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", recorder.Code)
	}
	var res TaskValidationResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &res); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if res.Valid || res.Error == "" {
		t.Fatalf("expected invalid response with error, got %#v", res)
	}
}
