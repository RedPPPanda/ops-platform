package api

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

func TestStorageQuotaAlertDecisionHysteresisAndCooldown(t *testing.T) {
	base := time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC)
	cooldown := 7 * 24 * time.Hour
	state := models.StorageQuotaAlertState{Armed: true}

	if decision := storageQuotaAlertDecisionForState(state, 0.79, 0.8, cooldown, base); decision.Action != storageQuotaAlertRearm {
		t.Fatalf("79%% should re-arm without sending, got %+v", decision)
	}
	state.Armed = true
	if decision := storageQuotaAlertDecisionForState(state, 0.8, 0.8, cooldown, base); decision.Action != storageQuotaAlertSend || decision.Sequence != 1 {
		t.Fatalf("first 80%% crossing should send sequence 1, got %+v", decision)
	}

	sentAt := base
	state = models.StorageQuotaAlertState{
		Armed:           false,
		AlertSequence:   1,
		LastAlertSentAt: &sentAt,
	}
	if decision := storageQuotaAlertDecisionForState(state, 0.9, 0.8, cooldown, base.Add(30*24*time.Hour)); decision.Action != storageQuotaAlertActive {
		t.Fatalf("continuous high usage must not repeat after 30 days, got %+v", decision)
	}

	state.Armed = true // valid value below 80% re-activated this cycle
	if decision := storageQuotaAlertDecisionForState(state, 0.82, 0.8, cooldown, base.Add(2*24*time.Hour)); decision.Action != storageQuotaAlertCooldown {
		t.Fatalf("re-armed crossing inside cooldown must not send, got %+v", decision)
	}
	if decision := storageQuotaAlertDecisionForState(state, 0.82, 0.8, cooldown, base.Add(8*24*time.Hour)); decision.Action != storageQuotaAlertSend || decision.Sequence != 2 {
		t.Fatalf("re-armed crossing after cooldown should send sequence 2, got %+v", decision)
	}
}

func TestValidStorageQuotaRatioAllowsUsageAboveLimit(t *testing.T) {
	for _, ratio := range []float64{1, 2.3528} {
		if !validStorageQuotaRatio(ratio) {
			t.Fatalf("finite non-negative quota ratio %v should remain valid, including usage above limit", ratio)
		}
	}
}

func TestStorageQuotaAlertOscillationDoesNotSendRepeatedly(t *testing.T) {
	base := time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC)
	sentAt := base
	state := models.StorageQuotaAlertState{Armed: false, AlertSequence: 1, LastAlertSentAt: &sentAt}

	state.Armed = true // 79.9% observation
	for _, ratio := range []float64{0.801, 0.799, 0.801} {
		decision := storageQuotaAlertDecisionForState(state, ratio, 0.8, 7*24*time.Hour, base.Add(time.Hour))
		if ratio < 0.8 {
			if decision.Action != storageQuotaAlertRearm {
				t.Fatalf("a valid value below 80%% must re-arm, got %+v", decision)
			}
			state.Armed = true
			continue
		}
		if decision.Action != storageQuotaAlertCooldown {
			t.Fatalf("79.9%%/80.1%% oscillation inside cooldown must stay suppressed, ratio=%v got %+v", ratio, decision)
		}
	}
}

func TestStorageQuotaAlertPendingDeliveryReusesSequence(t *testing.T) {
	pending := int64(3)
	state := models.StorageQuotaAlertState{Armed: true, AlertSequence: 2, PendingSequence: &pending}
	decision := storageQuotaAlertDecisionForState(state, 0.95, 0.8, 7*24*time.Hour, time.Now())
	if decision.Action != storageQuotaAlertSend || decision.Sequence != pending {
		t.Fatalf("pending delivery must reuse its durable sequence, got %+v", decision)
	}
}

func TestStorageQuotaAlertLoopbackEndpointRequiresFixedDevelopmentRecipient(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1:38080/portal/api/email_by_account",
		"http://localhost:38080/portal/api/email_by_account",
		"http://[::1]:38080/portal/api/email_by_account",
	} {
		endpoint, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if !storageQuotaAlertEndpointIsLoopback(endpoint) {
			t.Fatalf("expected loopback endpoint: %s", raw)
		}
	}
	endpoint, err := url.Parse("https://scc.ustc.edu.cn/portal/api/email_by_account")
	if err != nil {
		t.Fatal(err)
	}
	if storageQuotaAlertEndpointIsLoopback(endpoint) {
		t.Fatal("formal endpoint must not be treated as a development loopback endpoint")
	}
}

func TestStorageQuotaAlertContentUsesObservedValues(t *testing.T) {
	ratio := 0.81
	used := 81.0
	limit := 100.0
	sample := models.StorageQuotaSample{
		ClusterID:       2,
		Cluster:         models.Cluster{Code: "cluster-a"},
		Filesystem:      "gpfs-a",
		Fileset:         "fs-a",
		QuotaScope:      models.StorageQuotaScopeFileset,
		ObjectName:      "alice",
		BlockUsageBytes: &used,
		BlockLimitBytes: &limit,
		BlockUsageRatio: &ratio,
		LastCollectedAt: time.Date(2026, 9, 1, 9, 0, 0, 0, time.UTC),
	}
	content := storageQuotaAlertContent(sample, 0.8)
	for _, expected := range []string{"cluster-a", "gpfs-a", "fs-a", "alice", "81.00%", "80.00%", "81", "100"} {
		if !containsStorageQuotaAlertText(content, expected) {
			t.Fatalf("content missing %q: %s", expected, content)
		}
	}
}

func containsStorageQuotaAlertText(content string, expected string) bool {
	return len(expected) > 0 && len(content) >= len(expected) && strings.Contains(content, expected)
}
