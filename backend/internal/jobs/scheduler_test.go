package jobs

import (
	"testing"

	"ops-platform/backend/internal/models"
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
