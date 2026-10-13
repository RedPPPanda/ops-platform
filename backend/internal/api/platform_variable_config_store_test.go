package api

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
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

func TestPlatformVariableConfigLoaderReportsDuplicateProvenance(t *testing.T) {
	for _, test := range []struct {
		name      string
		files     map[string][]PlatformVariableRequest
		wantError bool
	}{
		{
			name: "clean config",
			files: map[string][]PlatformVariableRequest{
				"a.json": {{Key: "scheduler.pending_jobs"}},
				"b.json": {{Key: "gpfs.pdisk.ok.alert"}},
			},
		},
		{
			name: "duplicate independent files",
			files: map[string][]PlatformVariableRequest{
				"a.json": {{Key: "gpfs.pdisk.ok.alert"}},
				"b.json": {{Key: "gpfs.pdisk.ok.alert"}},
			},
			wantError: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("CONFIG_ROOT", root)
			writePlatformVariableFixtureFiles(t, filepath.Join(root, "platform-variables"), test.files)
			sources, err := loadPlatformVariableConfigSources()
			if err != nil {
				t.Fatal(err)
			}
			err = validateUniquePlatformVariableConfigSources(sources)
			if !test.wantError {
				if err != nil {
					t.Fatalf("clean definitions rejected: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expected duplicate definition error")
			}
			for _, expected := range []string{"gpfs.pdisk.ok.alert", "platform-variables/a.json", "platform-variables/b.json"} {
				if !strings.Contains(err.Error(), expected) {
					t.Fatalf("duplicate error %q does not include %q", err, expected)
				}
			}
		})
	}
}

func TestRepositoryPlatformVariableDefinitionsHaveUniqueKeys(t *testing.T) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	configRoot := filepath.Join(filepath.Dir(currentFile), "..", "..", "..", "configs")
	t.Setenv("CONFIG_ROOT", configRoot)
	sources, err := loadPlatformVariableConfigSources()
	if err != nil {
		t.Fatal(err)
	}
	if err := validateUniquePlatformVariableConfigSources(sources); err != nil {
		t.Fatalf("repository platform variable defaults must be unique: %v", err)
	}
}

func TestPendingJobsReconciliationWritesOnlyAuthoritativeSource(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CONFIG_ROOT", root)
	dir := filepath.Join(root, "platform-variables")
	scheduler := PlatformVariableRequest{
		Key:            "scheduler.pending_jobs",
		SourceType:     "prometheus",
		ScopeType:      "cluster",
		RefreshSeconds: 60,
		Config: models.JSONB{
			"query":         "sum by (site) (cluster_ext_slurm_jobs{state=\"pending\"})",
			"sample_policy": models.JSONB{"cache_only": true, "history_enabled": false},
		},
	}
	gpfs := PlatformVariableRequest{Key: "gpfs.pdisk.ok.alert", SourceType: "prometheus", Config: models.JSONB{"query": "gpfs_metric"}}
	other := PlatformVariableRequest{Key: "other.variable", SourceType: "variable", Config: models.JSONB{"custom": "keep"}}
	patch := PlatformVariableRequest{Key: "custom.patch.variable", SourceType: "variable", Config: models.JSONB{"custom": "patch"}}
	writePlatformVariableFixtureFiles(t, dir, map[string][]PlatformVariableRequest{
		"scheduler-pending.json":   {scheduler},
		"gpfs-pdisk-ok-alert.json": {gpfs},
		"other.json":               {other},
		"variable-patches.json":    {patch},
	})

	untouchedBefore := map[string][32]byte{}
	for _, name := range []string{"gpfs-pdisk-ok-alert.json", "other.json"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		untouchedBefore[name] = sha256.Sum256(data)
	}

	sources, err := loadPlatformVariableConfigSources()
	if err != nil {
		t.Fatal(err)
	}
	prepared, items, changed, _, _, pendingChanged, err := preparePlatformVariableConfigSources(sources)
	if err != nil {
		t.Fatal(err)
	}
	if !changed || !pendingChanged {
		t.Fatal("expected only the legacy pending-jobs sampling policy to be reconciled")
	}
	if err := persistChangedPlatformVariableConfigSources(prepared); err != nil {
		t.Fatal(err)
	}
	if err := validateUniquePlatformVariableConfigSources(prepared); err != nil {
		t.Fatal(err)
	}
	for name, beforeHash := range untouchedBefore {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if got := sha256.Sum256(data); got != beforeHash {
			t.Fatalf("unrelated source file %s changed", name)
		}
	}

	patchData, err := os.ReadFile(filepath.Join(dir, "variable-patches.json"))
	if err != nil {
		t.Fatal(err)
	}
	var patchItems []PlatformVariableRequest
	if err := json.Unmarshal(patchData, &patchItems); err != nil {
		t.Fatal(err)
	}
	for _, item := range patchItems {
		if item.Key == "gpfs.pdisk.ok.alert" || item.Key == "other.variable" {
			t.Fatalf("unrelated independent definition %q was materialized into variable-patches.json", item.Key)
		}
	}
	if len(items) != 4 {
		t.Fatalf("expected four original definitions, got %d", len(items))
	}
	var reconciled PlatformVariableRequest
	for _, item := range flattenPlatformVariableConfigSources(prepared) {
		if item.Key == "scheduler.pending_jobs" {
			reconciled = item
		}
	}
	policy, ok := configMap(reconciled.Config, "sample_policy")
	if !ok || !configBool(policy, "latest_enabled", false) || configBool(policy, "history_enabled", true) || configInt(policy, "latest_interval_seconds", 60) != 60 {
		t.Fatalf("unexpected migrated sampling policy: %#v", policy)
	}
	if reconciled.Config["query"] != scheduler.Config["query"] || reconciled.ScopeType != scheduler.ScopeType || reconciled.RefreshSeconds != 60 {
		t.Fatal("reconciliation changed query, scope, or refresh interval")
	}

	secondSources, err := loadPlatformVariableConfigSources()
	if err != nil {
		t.Fatal(err)
	}
	second, _, secondChanged, _, _, _, err := preparePlatformVariableConfigSources(secondSources)
	if err != nil {
		t.Fatal(err)
	}
	if secondChanged {
		t.Fatal("second reconciliation was not idempotent")
	}
	if !platformVariableRequestsSemanticallyEqual(flattenPlatformVariableConfigSources(prepared), flattenPlatformVariableConfigSources(second)) {
		t.Fatal("second reconciliation changed effective definitions")
	}
}

func platformVariableRequestsSemanticallyEqual(left, right []PlatformVariableRequest) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(leftJSON) == string(rightJSON)
}

func TestReconcilesOnlyExactV112MaterializedDuplicates(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CONFIG_ROOT", root)
	dir := filepath.Join(root, "platform-variables")
	gpfs := PlatformVariableRequest{Key: "gpfs.pdisk.ok.alert", SourceType: "prometheus", Config: models.JSONB{"query": "gpfs_metric"}}
	slurm := PlatformVariableRequest{Key: "slurm.node.abnormal.alert", SourceType: "prometheus", Config: models.JSONB{"query": "slurm_metric"}}
	loginGovernance := PlatformVariableRequest{Key: "login_node.governance_metrics", SourceType: "prometheus", Config: models.JSONB{"query": "login_metric"}}
	scheduler := PlatformVariableRequest{Key: "scheduler.pending_jobs", Config: models.JSONB{"sample_policy": models.JSONB{"cache_only": true, "history_enabled": false}}}
	writePlatformVariableFixtureFiles(t, dir, map[string][]PlatformVariableRequest{
		"gpfs-pdisk-ok-alert.json":       {gpfs},
		"login-node-governance.json":     {loginGovernance},
		"slurm-node-abnormal-alert.json": {slurm},
		"variable-patches.json":          {scheduler, gpfs, loginGovernance, slurm},
	})

	sources, err := loadPlatformVariableConfigSources()
	if err != nil {
		t.Fatal(err)
	}
	prepared, _, changed, _, _, pendingChanged, err := preparePlatformVariableConfigSources(sources)
	if err != nil {
		t.Fatal(err)
	}
	if !changed || !pendingChanged {
		t.Fatal("expected generated duplicates and old pending policy to be reconciled")
	}
	if err := validateUniquePlatformVariableConfigSources(prepared); err != nil {
		t.Fatal(err)
	}
	if err := persistChangedPlatformVariableConfigSources(prepared); err != nil {
		t.Fatal(err)
	}
	patchData, err := os.ReadFile(filepath.Join(dir, "variable-patches.json"))
	if err != nil {
		t.Fatal(err)
	}
	var patchItems []PlatformVariableRequest
	if err := json.Unmarshal(patchData, &patchItems); err != nil {
		t.Fatal(err)
	}
	if len(patchItems) != 1 || patchItems[0].Key != "scheduler.pending_jobs" {
		t.Fatalf("only the patch-owned scheduler definition should remain: %#v", patchItems)
	}
	loginCanonical, err := os.ReadFile(filepath.Join(dir, "login-node-governance.json"))
	if err != nil {
		t.Fatal(err)
	}
	var loginItems []PlatformVariableRequest
	if err := json.Unmarshal(loginCanonical, &loginItems); err != nil || len(loginItems) != 1 || loginItems[0].Key != loginGovernance.Key {
		t.Fatalf("authoritative login-governance definition was not preserved: items=%#v err=%v", loginItems, err)
	}
	secondSources, err := loadPlatformVariableConfigSources()
	if err != nil {
		t.Fatal(err)
	}
	if err := validateUniquePlatformVariableConfigSources(secondSources); err != nil {
		t.Fatalf("cleaned v1.1.12 topology still duplicates keys: %v", err)
	}
	second, _, secondChanged, _, _, _, err := preparePlatformVariableConfigSources(secondSources)
	if err != nil || secondChanged {
		t.Fatalf("historical duplicate reconciliation should be idempotent, changed=%v err=%v", secondChanged, err)
	}
	_ = second
}

func TestCustomizedDuplicateIsNotAutomaticallyRemoved(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CONFIG_ROOT", root)
	dir := filepath.Join(root, "platform-variables")
	canonical := PlatformVariableRequest{Key: "gpfs.pdisk.ok.alert", Description: "platform default"}
	custom := canonical
	custom.Description = "user-authored description"
	writePlatformVariableFixtureFiles(t, dir, map[string][]PlatformVariableRequest{
		"gpfs-pdisk-ok-alert.json": {canonical},
		"variable-patches.json":    {custom},
	})
	sources, err := loadPlatformVariableConfigSources()
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, _, _, _, err = preparePlatformVariableConfigSources(sources)
	if err == nil || !strings.Contains(err.Error(), "platform-variables/gpfs-pdisk-ok-alert.json") || !strings.Contains(err.Error(), "platform-variables/variable-patches.json") {
		t.Fatalf("expected provenance-rich error that preserves user customization, got %v", err)
	}
}

func TestPlatformVariableMutationPreservesDefinitionOwnership(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CONFIG_ROOT", root)
	dir := filepath.Join(root, "platform-variables")
	gpfs := PlatformVariableRequest{Key: "gpfs.pdisk.ok.alert", Description: "old"}
	other := PlatformVariableRequest{Key: "other.variable", Description: "keep"}
	patch := PlatformVariableRequest{Key: "custom.variable", Description: "custom"}
	writePlatformVariableFixtureFiles(t, dir, map[string][]PlatformVariableRequest{
		"gpfs-pdisk-ok-alert.json": {gpfs},
		"other.json":               {other},
		"variable-patches.json":    {patch},
	})

	untouchedBefore, err := os.ReadFile(filepath.Join(dir, "other.json"))
	if err != nil {
		t.Fatal(err)
	}
	sources, err := loadPlatformVariableConfigSources()
	if err != nil {
		t.Fatal(err)
	}
	next := flattenPlatformVariableConfigSources(sources)
	for index := range next {
		if next[index].Key == gpfs.Key {
			next[index].Description = "user-updated description"
		}
	}
	sources, err = applyPlatformVariableConfigMutation(sources, next)
	if err != nil {
		t.Fatal(err)
	}
	if err := persistChangedPlatformVariableConfigSources(sources); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(dir, "other.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(untouchedBefore) {
		t.Fatal("updating one variable rewrote an unrelated source file")
	}
	var patchItems []PlatformVariableRequest
	patchData, err := os.ReadFile(filepath.Join(dir, "variable-patches.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(patchData, &patchItems); err != nil {
		t.Fatal(err)
	}
	if len(patchItems) != 1 || patchItems[0].Key != patch.Key {
		t.Fatalf("existing independent definitions were copied into patches: %#v", patchItems)
	}
	var updatedItems []PlatformVariableRequest
	updatedData, err := os.ReadFile(filepath.Join(dir, "gpfs-pdisk-ok-alert.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(updatedData, &updatedItems); err != nil {
		t.Fatal(err)
	}
	if len(updatedItems) != 1 || updatedItems[0].Description != "user-updated description" {
		t.Fatalf("authoritative source was not updated: %#v", updatedItems)
	}
}

func writePlatformVariableFixtureFiles(t *testing.T, dir string, files map[string][]PlatformVariableRequest) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, items := range files {
		data, err := json.MarshalIndent(items, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestV112WholeEffectiveSetWriteReproducesDuplicate(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CONFIG_ROOT", root)
	dir := filepath.Join(root, "platform-variables")
	writePlatformVariableFixtureFiles(t, dir, map[string][]PlatformVariableRequest{
		"scheduler-pending.json":   {{Key: "scheduler.pending_jobs", Config: models.JSONB{"sample_policy": models.JSONB{"cache_only": true, "history_enabled": false}}}},
		"gpfs-pdisk-ok-alert.json": {{Key: "gpfs.pdisk.ok.alert"}},
		"variable-patches.json":    {{Key: "other.patch"}},
	})
	sources, err := loadPlatformVariableConfigSources()
	if err != nil {
		t.Fatal(err)
	}
	items := flattenPlatformVariableConfigSources(sources)
	items, changed := reconcileLegacySchedulerPendingJobsSampling(items)
	if !changed {
		t.Fatal("fixture did not match v1.1.12 migration condition")
	}
	data, err := json.MarshalIndent(items, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "variable-patches.json"), append(data, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	after, err := loadPlatformVariableConfigSources()
	if err != nil {
		t.Fatal(err)
	}
	err = validateUniquePlatformVariableConfigSources(after)
	if err == nil || !strings.Contains(err.Error(), "key=\"gpfs.pdisk.ok.alert\"") {
		t.Fatalf("expected v1.1.12 effective-set write to create a provenance-visible duplicate, got %v", err)
	}
}
