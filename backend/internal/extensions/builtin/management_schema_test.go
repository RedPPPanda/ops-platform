package builtin

import "testing"

func TestBuiltInManagementSchemasExposeStableRuntimeFields(t *testing.T) {
	registry := NewManagementRegistry()
	checks := map[string][]string{
		"gpfs-storage-quota": {"enabled", "cluster", "filesystem", "quota_scope", "fileset", "usage_threshold", "check_interval_seconds", "cooldown_seconds", "notification_enabled"},
		"slurm-oom-risk":     {"enabled", "cluster", "memory_usage_threshold", "observation_window_seconds", "prediction_horizon_seconds", "check_interval_seconds", "cooldown_seconds", "notification_enabled"},
		"job-health-alert":   {"enabled", "cluster", "idle_ratio_threshold", "idle_window_seconds", "idle_min_samples", "idle_coverage_ratio", "idle_min_elapsed_seconds", "overloaded_duration_seconds", "check_interval_seconds", "cooldown_seconds", "notification_enabled"},
	}
	for key, expected := range checks {
		registration, ok := registry.Get(key)
		if !ok {
			t.Fatalf("missing built-in registration %s", key)
		}
		schema := registration.Management.ConfigSchema()
		if err := schema.Validate(); err != nil {
			t.Fatalf("schema %s is invalid: %v", key, err)
		}
		fields := make(map[string]bool, len(schema.Fields))
		for _, field := range schema.Fields {
			fields[field.Key] = true
		}
		for _, field := range expected {
			if !fields[field] {
				t.Fatalf("schema %s is missing runtime field %s", key, field)
			}
		}
	}

	oom, _ := registry.Get("slurm-oom-risk")
	defaults := oom.Management.Defaults()
	if defaults["observation_window_seconds"] != 600 || defaults["prediction_horizon_seconds"] != 2400 {
		t.Fatalf("OOM defaults changed: %#v", defaults)
	}
	jobHealth, _ := registry.Get("job-health-alert")
	jobDefaults := jobHealth.Management.Defaults()
	if jobDefaults["idle_window_seconds"] != 21600 || jobDefaults["idle_min_samples"] != 60 || jobDefaults["overloaded_duration_seconds"] != 1800 {
		t.Fatalf("Job Health defaults changed: %#v", jobDefaults)
	}
}
