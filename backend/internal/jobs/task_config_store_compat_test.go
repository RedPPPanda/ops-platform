package jobs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

func legacyJobArchiveCleanupFixture(t *testing.T) []byte {
	t.Helper()
	path := filepath.Join("..", "..", "..", "configs", "scheduled-tasks", "job_archive_cleanup.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.Unmarshal(data, &document); err != nil {
		t.Fatal(err)
	}
	config := document["config"].(map[string]any)
	policy := config["policy"].(map[string]any)
	for key := range legacyJobArchiveCleanupRetentionDefaults {
		delete(policy, key)
	}
	legacy, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(legacy, '\n')
}

func TestReconcileLegacyJobArchiveCleanupConfigAddsRetentionDefaultsIdempotently(t *testing.T) {
	legacy := legacyJobArchiveCleanupFixture(t)
	updated, changed, err := reconcileLegacyJobArchiveCleanupConfig(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Fatal("exact legacy platform default was not reconciled")
	}
	var document map[string]any
	if err := json.Unmarshal(updated, &document); err != nil {
		t.Fatal(err)
	}
	policy := document["config"].(map[string]any)["policy"].(map[string]any)
	if !reflect.DeepEqual(policy, func() map[string]any {
		var original map[string]any
		if err := json.Unmarshal(legacy, &original); err != nil {
			t.Fatal(err)
		}
		result := original["config"].(map[string]any)["policy"].(map[string]any)
		for key, value := range legacyJobArchiveCleanupRetentionDefaults {
			result[key] = value
		}
		return result
	}()) {
		t.Fatalf("migration changed policy beyond the intended retention defaults: %#v", policy)
	}
	if policy["retention_seconds"] != float64(604800) || policy["sample_retention_seconds"] != float64(604800) {
		t.Fatalf("existing retention fields changed: %#v", policy)
	}
	second, changed, err := reconcileLegacyJobArchiveCleanupConfig(updated)
	if err != nil {
		t.Fatal(err)
	}
	if changed || !reflect.DeepEqual(second, updated) {
		t.Fatal("second reconciliation was not byte-for-byte idempotent")
	}
}

func TestReconcileLegacyJobArchiveCleanupConfigPreservesCustomizedConfig(t *testing.T) {
	legacy := legacyJobArchiveCleanupFixture(t)
	var document map[string]any
	if err := json.Unmarshal(legacy, &document); err != nil {
		t.Fatal(err)
	}
	document["interval_seconds"] = float64(900)
	customized, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	updated, changed, err := reconcileLegacyJobArchiveCleanupConfig(customized)
	if err != nil {
		t.Fatal(err)
	}
	if changed || !reflect.DeepEqual(updated, customized) {
		t.Fatal("customized scheduled-task config must remain byte-for-byte unchanged")
	}
}

func TestReconciledJobArchiveCleanupRetentionKeepsAnalysisHistory(t *testing.T) {
	updated, changed, err := reconcileLegacyJobArchiveCleanupConfig(legacyJobArchiveCleanupFixture(t))
	if err != nil || !changed {
		t.Fatalf("migration changed=%v err=%v", changed, err)
	}
	var document struct {
		Config struct {
			Policy map[string]any `json:"policy"`
		} `json:"config"`
	}
	if err := json.Unmarshal(updated, &document); err != nil {
		t.Fatal(err)
	}
	policy := jobmonitoring.ParseCleanupPolicy(models.JSONB(document.Config.Policy))
	if policy.HistoryRetention != 2*365*24*time.Hour {
		t.Fatalf("history retention = %s, want 2 years", policy.HistoryRetention)
	}
	if policy.SampleRetention != 7*24*time.Hour || policy.NodeSampleRetention != 7*24*time.Hour {
		t.Fatalf("sample retention changed unexpectedly: samples=%s nodes=%s", policy.SampleRetention, policy.NodeSampleRetention)
	}
}
