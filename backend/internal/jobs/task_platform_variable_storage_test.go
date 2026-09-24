package jobs

import (
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestPlatformVariableStoragePoliciesSeparateLatestFromHistory(t *testing.T) {
	tests := []struct {
		name    string
		policy  models.JSONB
		latest  bool
		history bool
		sample  bool
	}{
		{name: "legacy history", policy: models.JSONB{"history_enabled": true}, latest: true, history: true, sample: true},
		{name: "latest only", policy: models.JSONB{"latest_enabled": true, "history_enabled": false}, latest: true, history: false, sample: true},
		{name: "explicit latest off", policy: models.JSONB{"latest_enabled": false, "history_enabled": true}, latest: false, history: true, sample: true},
		{name: "legacy cache only", policy: models.JSONB{"cache_only": true, "history_enabled": false}, latest: false, history: false, sample: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			variable := models.PlatformVariable{Config: models.JSONB{"sample_policy": test.policy}}
			if got := platformVariableLatestEnabled(variable); got != test.latest {
				t.Fatalf("latest enabled = %v, want %v", got, test.latest)
			}
			if got := platformVariableHistoryEnabled(variable); got != test.history {
				t.Fatalf("history enabled = %v, want %v", got, test.history)
			}
			if got := platformVariableSamplingEnabled(variable); got != test.sample {
				t.Fatalf("sampling enabled = %v, want %v", got, test.sample)
			}
		})
	}
}

func TestPlatformVariableHistorySamplesKeepsOnlyHistoryVariables(t *testing.T) {
	variables := []models.PlatformVariable{
		{ID: 1, Config: models.JSONB{"sample_policy": models.JSONB{"latest_enabled": true, "history_enabled": false}}},
		{ID: 2, Config: models.JSONB{"sample_policy": models.JSONB{"history_enabled": true}}},
	}
	samples := []models.PlatformVariableSample{{VariableID: 1}, {VariableID: 2}, {VariableID: 2}}
	history, latestOnly := partitionPlatformVariableSamples(samples, variables, nil, time.Now(), map[platformVariableSampleScope]time.Time{})
	if len(history) != 2 || history[0].VariableID != 2 || history[1].VariableID != 2 {
		t.Fatalf("unexpected history samples: %#v", history)
	}
	if len(latestOnly) != 1 || latestOnly[0].VariableID != 1 {
		t.Fatalf("unexpected latest-only samples: %#v", latestOnly)
	}
	if countLatestPlatformVariableIdentities(samples) != 2 {
		t.Fatalf("latest identity count did not collapse repeated identities")
	}
}

func TestPlatformVariableCollectionUsesIndependentLatestAndHistoryIntervals(t *testing.T) {
	variable := models.PlatformVariable{
		RefreshSeconds: 60,
		Config: models.JSONB{"sample_policy": models.JSONB{
			"latest_enabled":           true,
			"history_enabled":          true,
			"latest_interval_seconds":  60,
			"history_interval_seconds": 300,
		}},
	}
	if got := platformVariableSampleIntervalSeconds(variable); got != 60 {
		t.Fatalf("collection interval = %d, want 60", got)
	}
	if got := platformVariableHistoryIntervalSeconds(variable); got != 300 {
		t.Fatalf("history interval = %d, want 300", got)
	}
	now := time.Now()
	if platformVariableHistoryDue(variable, nil, now, map[platformVariableSampleScope]time.Time{{VariableID: variable.ID}: now.Add(-time.Minute)}) {
		t.Fatal("history unexpectedly due after one minute")
	}
	if !platformVariableHistoryDue(variable, nil, now, map[platformVariableSampleScope]time.Time{{VariableID: variable.ID}: now.Add(-5 * time.Minute)}) {
		t.Fatal("history should be due after five minutes")
	}
}

func TestPlatformVariableDueIsolatedByCluster(t *testing.T) {
	variable := models.PlatformVariable{ID: 7, RefreshSeconds: 60}
	now := time.Now()
	clusterA := uint(101)
	clusterB := uint(202)
	latest := map[platformVariableSampleScope]time.Time{
		{VariableID: variable.ID, ClusterID: clusterA}: now.Add(-time.Second),
	}

	if platformVariableDue(variable, &clusterA, now, latest) {
		t.Fatal("cluster A should not be due after a recent sample")
	}
	if !platformVariableDue(variable, &clusterB, now, latest) {
		t.Fatal("cluster B should be due without its own sample")
	}
}

func TestPlatformVariableDueIsolatedByClusterWhenBothRecentlySampled(t *testing.T) {
	variable := models.PlatformVariable{ID: 7, RefreshSeconds: 60}
	now := time.Now()
	clusterA := uint(101)
	clusterB := uint(202)
	latest := map[platformVariableSampleScope]time.Time{
		{VariableID: variable.ID, ClusterID: clusterA}: now.Add(-time.Second),
		{VariableID: variable.ID, ClusterID: clusterB}: now.Add(-time.Second),
	}

	if platformVariableDue(variable, &clusterA, now, latest) || platformVariableDue(variable, &clusterB, now, latest) {
		t.Fatal("both clusters should be not due after recent samples")
	}
}

func TestPlatformVariableHistoryDueIsolatedByCluster(t *testing.T) {
	variable := models.PlatformVariable{
		ID:             7,
		RefreshSeconds: 60,
		Config: models.JSONB{"sample_policy": models.JSONB{
			"history_enabled":          true,
			"history_interval_seconds": 300,
		}},
	}
	now := time.Now()
	clusterA := uint(101)
	clusterB := uint(202)
	latest := map[platformVariableSampleScope]time.Time{
		{VariableID: variable.ID, ClusterID: clusterA}: now.Add(-time.Minute),
	}

	if platformVariableHistoryDue(variable, &clusterA, now, latest) {
		t.Fatal("cluster A history should not be due after a recent sample")
	}
	if !platformVariableHistoryDue(variable, &clusterB, now, latest) {
		t.Fatal("cluster B history should be due without its own sample")
	}
}

func TestPlatformVariableDueKeepsSingleClusterNilScopeCompatibility(t *testing.T) {
	variable := models.PlatformVariable{ID: 7, RefreshSeconds: 60}
	now := time.Now()
	latest := map[platformVariableSampleScope]time.Time{
		{VariableID: variable.ID}: now.Add(-time.Second),
	}

	if platformVariableDue(variable, nil, now, latest) {
		t.Fatal("legacy nil-cluster sample should keep the variable not due")
	}
	if !platformVariableDue(variable, nil, now, map[platformVariableSampleScope]time.Time{}) {
		t.Fatal("legacy nil-cluster variable without a sample should be due")
	}
}

func TestLegacyHistoryVariableKeepsHistoryCollectionCadence(t *testing.T) {
	variable := models.PlatformVariable{
		RefreshSeconds: 60,
		Config: models.JSONB{"sample_policy": models.JSONB{
			"history_enabled":          true,
			"history_interval_seconds": 300,
		}},
	}
	if got := platformVariableSampleIntervalSeconds(variable); got != 300 {
		t.Fatalf("legacy collection interval = %d, want 300", got)
	}
}

func TestPlatformVariableHistorySampleFingerprintIsStableAndContentAware(t *testing.T) {
	observedAt := time.Unix(1788860000, 123000000).UTC()
	value := 42.5
	left := models.PlatformVariableSample{
		VariableID: 7, SubjectType: "node", SubjectKey: "n01",
		Labels:      models.JSONB{"site": "alpha", "hostname": "n01"},
		ValueNumber: &value, Status: "normal", ObservedAt: observedAt,
	}
	right := left
	right.Labels = models.JSONB{"hostname": "n01", "site": "alpha"}
	if platformVariableHistorySampleFingerprint(left) != platformVariableHistorySampleFingerprint(right) {
		t.Fatal("equivalent JSON labels must produce the same fingerprint")
	}
	right.Labels["hostname"] = "n02"
	if platformVariableHistorySampleFingerprint(left) == platformVariableHistorySampleFingerprint(right) {
		t.Fatal("different labels must produce different fingerprints")
	}
}

func TestPlatformVariableHistorySampleFingerprintUsesDatabaseTimestampPrecision(t *testing.T) {
	value := 42.5
	left := models.PlatformVariableSample{VariableID: 7, ValueNumber: &value, ObservedAt: time.Unix(1788860000, 123456499).UTC()}
	right := left
	right.ObservedAt = time.Unix(1788860000, 123456000).UTC()
	if platformVariableHistorySampleFingerprint(left) != platformVariableHistorySampleFingerprint(right) {
		t.Fatal("sub-microsecond timestamp noise must not create a second history identity")
	}
}
