package jobs

import (
	"strings"
	"testing"

	"ops-platform/backend/internal/extensions/builtin"
	"ops-platform/backend/internal/models"
)

func TestExtensionTaskConfigFromFormGPFSFilesystemScopeClearsFileset(t *testing.T) {
	existing := models.JSONB{
		"source": models.JSONB{"cluster_codes": []any{"hanhai25"}, "filesystem": "gpfsdev", "quota_scope": "fileset", "fileset": "home"},
		"policy": models.JSONB{"enabled": true, "notification_enabled": true, "threshold_ratio": 0.8, "cooldown_seconds": 604800},
	}
	form := models.JSONB{
		"enabled": true, "notification_enabled": true, "check_interval_seconds": 21600, "cooldown_seconds": 604800,
		"cluster": "hanhai25", "filesystem": "gpfsdev", "quota_scope": "filesystem", "fileset": "home", "usage_threshold": 80.0,
	}

	registration, ok := builtin.NewManagementRegistry().Get("gpfs-storage-quota")
	if !ok {
		t.Fatal("GPFS management registration is missing")
	}
	config, enabled, interval, err := registration.Management.ApplyConfig(existing, true, 21600, form)
	if err != nil {
		t.Fatalf("unexpected config error: %v", err)
	}
	if !enabled || interval != 21600 {
		t.Fatalf("unexpected task controls: enabled=%v interval=%d", enabled, interval)
	}
	source := taskSection(config, "source")
	if got := configString(source, "quota_scope", ""); got != "filesystem" {
		t.Fatalf("quota_scope = %q, want filesystem", got)
	}
	if got, ok := source["fileset"]; !ok || got != "" {
		t.Fatalf("fileset = %#v (present=%v), want an explicit empty value for filesystem scope", got, ok)
	}
	policy := taskSection(config, "policy")
	if got, ok := policy["threshold_ratio"].(float64); !ok || got != 0.8 {
		t.Fatalf("threshold_ratio = %#v, want 0.8", policy["threshold_ratio"])
	}
}

func TestExtensionTaskConfigFromFormGPFSFilesetRequiresValue(t *testing.T) {
	existing := models.JSONB{
		"source": models.JSONB{},
		"policy": models.JSONB{"enabled": true, "notification_enabled": true, "threshold_ratio": 0.8, "cooldown_seconds": 604800},
	}
	form := models.JSONB{
		"enabled": true, "notification_enabled": true, "check_interval_seconds": 21600, "cooldown_seconds": 604800,
		"quota_scope": "fileset", "fileset": "", "usage_threshold": 80.0,
	}

	registration, ok := builtin.NewManagementRegistry().Get("gpfs-storage-quota")
	if !ok {
		t.Fatal("GPFS management registration is missing")
	}
	_, _, _, err := registration.Management.ApplyConfig(existing, true, 21600, form)
	if err == nil || !strings.Contains(err.Error(), "fileset is required") {
		t.Fatalf("expected fileset validation error, got %v", err)
	}
}

func TestExtensionTaskConfigFromFormOOMUsesSafeThresholdPlaceholder(t *testing.T) {
	existing := models.JSONB{
		"source": models.JSONB{},
		"policy": models.JSONB{"enabled": true, "notification_enabled": true, "cooldown_seconds": 43200},
		"query":  models.JSONB{"risk_template": "node_memory_usage_ratio > 0.60"},
	}
	form := models.JSONB{
		"enabled": true, "notification_enabled": true, "check_interval_seconds": 300, "cooldown_seconds": 43200,
		"memory_usage_threshold": 60.0, "observation_window_seconds": 600, "prediction_horizon_seconds": 2400,
	}

	registration, ok := builtin.NewManagementRegistry().Get("slurm-oom-risk")
	if !ok {
		t.Fatal("OOM management registration is missing")
	}
	config, _, _, err := registration.Management.ApplyConfig(existing, true, 300, form)
	if err != nil {
		t.Fatalf("unexpected OOM config error: %v", err)
	}
	policy := taskSection(config, "policy")
	if got, ok := policy["memory_usage_threshold_ratio"].(float64); !ok || got != 0.6 {
		t.Fatalf("memory_usage_threshold_ratio = %#v, want 0.6", policy["memory_usage_threshold_ratio"])
	}
	query := taskSection(config, "query")
	if got := configString(query, "risk_template", ""); !strings.Contains(got, "${memory_usage_threshold_ratio}") {
		t.Fatalf("risk template did not use placeholder: %q", got)
	}
}
