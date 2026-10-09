package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"ops-platform/backend/internal/models"
)

func TestReconcileLegacyJobHealthConfig(t *testing.T) {
	items := []PlatformVariableRequest{
		{
			Key: "job.health",
			Config: models.JSONB{
				"sample_policy": models.JSONB{
					"cache_only":               true,
					"history_enabled":          false,
					"history_interval_seconds": 300,
					"custom_policy":            "keep",
				},
			},
		},
		{Key: "job.cpu_usage_percent", Config: models.JSONB{"sample_policy": models.JSONB{"cache_only": true}}},
	}

	reconciledItems, changed := reconcileLegacyJobHealthConfig(items)
	if !changed {
		t.Fatal("expected legacy job.health config to be reconciled")
	}
	policy, ok := configMap(reconciledItems[0].Config, "sample_policy")
	if !ok {
		t.Fatal("expected job.health sample policy")
	}
	if configBool(policy, "cache_only", true) || !configBool(policy, "history_enabled", false) {
		t.Fatalf("expected cache_only=false and history_enabled=true, got %#v", policy)
	}
	if got := configInt(policy, "history_interval_seconds", 0); got != 300 {
		t.Fatalf("expected custom sampling interval to be preserved, got %d", got)
	}
	if policy["custom_policy"] != "keep" {
		t.Fatalf("expected custom policy to be preserved, got %#v", policy)
	}
	if !reflect.DeepEqual(reconciledItems[1], items[1]) {
		t.Fatal("expected non-job.health variable to remain unchanged")
	}

	secondPass, changed := reconcileLegacyJobHealthConfig(reconciledItems)
	if changed {
		t.Fatal("expected reconciliation to be idempotent")
	}
	if !reflect.DeepEqual(secondPass, reconciledItems) {
		t.Fatal("expected idempotent reconciliation output")
	}
}

func TestReconcileLegacyJobHealthConfigAddsDefaultInterval(t *testing.T) {
	items := []PlatformVariableRequest{{
		Key: "job.health",
		Config: models.JSONB{
			"sample_policy": models.JSONB{
				"cache_only":      true,
				"history_enabled": false,
			},
		},
	}}

	items, changed := reconcileLegacyJobHealthConfig(items)
	if !changed {
		t.Fatal("expected legacy config to change")
	}
	policy, _ := configMap(items[0].Config, "sample_policy")
	if got := configInt(policy, "history_interval_seconds", 0); got != 60 {
		t.Fatalf("expected default 60 second interval, got %d", got)
	}
}

func TestReconcileLegacySchedulerPendingJobsSampling(t *testing.T) {
	items := []PlatformVariableRequest{{
		Key: "scheduler.pending_jobs",
		Config: models.JSONB{
			"query": "sum by (site) (cluster_ext_slurm_jobs{state=\"pending\"})",
			"sample_policy": models.JSONB{
				"cache_only":      true,
				"history_enabled": false,
			},
			"custom_config": "preserve",
		},
		RefreshSeconds: 60,
	}}
	original := items[0]

	items, changed := reconcileLegacySchedulerPendingJobsSampling(items)
	if !changed {
		t.Fatal("expected exact legacy pending-jobs policy to be reconciled")
	}
	policy, ok := configMap(items[0].Config, "sample_policy")
	if !ok || !configBool(policy, "latest_enabled", false) {
		t.Fatalf("expected latest sampling enabled, got %#v", policy)
	}
	if configBool(policy, "history_enabled", true) || !configBool(policy, "cache_only", false) {
		t.Fatalf("expected history disabled and cache-only preserved, got %#v", policy)
	}
	if items[0].Config["query"] != original.Config["query"] || items[0].Config["custom_config"] != original.Config["custom_config"] || items[0].RefreshSeconds != 60 {
		t.Fatal("reconciliation changed query, unrelated config, or refresh interval")
	}

	secondPass, changed := reconcileLegacySchedulerPendingJobsSampling(items)
	if changed || !reflect.DeepEqual(secondPass, items) {
		t.Fatal("expected reconciliation to be idempotent")
	}
}

func TestReconcileLegacySchedulerPendingJobsSamplingPreservesCustomPolicy(t *testing.T) {
	cases := []models.JSONB{
		{"cache_only": false, "history_enabled": true},
		{"cache_only": true, "history_enabled": false, "latest_interval_seconds": 120},
		{"cache_only": true, "history_enabled": false, "latest_enabled": false},
		{"cache_only": "true", "history_enabled": false},
	}
	for _, samplePolicy := range cases {
		items := []PlatformVariableRequest{{Key: "scheduler.pending_jobs", Config: models.JSONB{"sample_policy": samplePolicy}}}
		before := items[0]
		got, changed := reconcileLegacySchedulerPendingJobsSampling(items)
		if changed || !reflect.DeepEqual(got[0], before) {
			t.Fatalf("custom sample policy was changed: before=%#v after=%#v", before.Config, got[0].Config)
		}
	}
}

func TestFreshPendingJobsDefaultEnablesLatestOnly(t *testing.T) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	configPath := filepath.Join(filepath.Dir(currentFile), "..", "..", "..", "configs", "platform-variables", "variable-patches.json")
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	var items []PlatformVariableRequest
	if err := json.Unmarshal(data, &items); err != nil {
		t.Fatalf("parse default variable patches: %v", err)
	}
	for _, item := range items {
		if item.Key != "scheduler.pending_jobs" {
			continue
		}
		policy, ok := configMap(item.Config, "sample_policy")
		if !ok || !configBool(policy, "latest_enabled", false) {
			t.Fatalf("fresh default must enable latest sampling: %#v", policy)
		}
		if configBool(policy, "history_enabled", true) || configInt(policy, "latest_interval_seconds", item.RefreshSeconds) > 60 || item.RefreshSeconds != 60 {
			t.Fatalf("fresh default must remain latest-only at 60 seconds: refresh=%d policy=%#v", item.RefreshSeconds, policy)
		}
		return
	}
	t.Fatal("scheduler.pending_jobs default not found")
}
