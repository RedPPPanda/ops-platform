package api

import (
	"reflect"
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
