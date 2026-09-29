package extensions

import (
	"context"
	"fmt"
	"testing"
	"time"

	"ops-platform/backend/internal/models"
)

type engineTestProvider struct {
	finding Finding
	empty   bool
}

func (provider engineTestProvider) Manifest() Manifest {
	return Manifest{
		ContractVersion: ContractVersion,
		Key:             "test.extension",
		Version:         "1.0.0",
		Name:            "test",
		Runtime:         RuntimeBuiltin,
		Provider:        "test",
		Capabilities:    []string{"state.store", "notification.send"},
	}
}

func (provider engineTestProvider) Evaluate(context.Context, EvaluationRequest) (EvaluationResult, error) {
	if provider.empty {
		return EvaluationResult{}, nil
	}
	return EvaluationResult{Findings: []Finding{provider.finding}}, nil
}

func (provider engineTestProvider) FormatNotifications(_ context.Context, _ EvaluationRequest, findings []Finding) ([]NotificationRequest, error) {
	keys := make([]string, 0, len(findings))
	for _, finding := range findings {
		keys = append(keys, finding.DedupKey)
	}
	return []NotificationRequest{{
		GroupKey:    "user-a",
		FindingKeys: keys,
		Recipients:  []RecipientRef{{Type: "user", Key: "user-a"}},
		Subject:     "test",
		Content:     "content",
	}}, nil
}

type engineTestStateStore struct {
	records map[string]StateRecord
	claims  int
}

func newEngineTestStateStore() *engineTestStateStore {
	return &engineTestStateStore{records: map[string]StateRecord{}}
}

func engineStateMapKey(key StateKey) string {
	return fmt.Sprintf("%s|%s|%d|%s|%s", key.ExtensionKey, key.RuleKey, key.ClusterID, key.ObjectType, key.ObjectKey)
}

func (store *engineTestStateStore) Get(_ context.Context, key StateKey) (StateRecord, bool, error) {
	record, ok := store.records[engineStateMapKey(key)]
	return record, ok, nil
}

func (store *engineTestStateStore) Observe(_ context.Context, key StateKey, observation StateObservation) error {
	record := store.records[engineStateMapKey(key)]
	record.Key = key
	record.Data = observation.Data
	record.LastObservedAt = observation.ObservedAt
	store.records[engineStateMapKey(key)] = record
	return nil
}

func (store *engineTestStateStore) ClaimNotification(_ context.Context, key StateKey, request NotificationClaimRequest) (NotificationClaim, bool, error) {
	mapKey := engineStateMapKey(key)
	record := store.records[mapKey]
	if record.PendingClaimID != "" || record.NextRetryAt != nil && record.NextRetryAt.After(request.Now) || record.LastNotificationAt != nil && record.LastNotificationAt.Add(request.Cooldown).After(request.Now) {
		return NotificationClaim{}, false, nil
	}
	store.claims++
	claimID := fmt.Sprintf("claim-%d", store.claims)
	record.PendingClaimID = claimID
	record.NotificationSequence++
	if request.IdempotencyKey != "" {
		if record.Data == nil {
			record.Data = models.JSONB{}
		}
		record.Data[PendingNotificationIdempotencyKey] = request.IdempotencyKey
	}
	store.records[mapKey] = record
	return NotificationClaim{ClaimID: claimID, ClaimKey: request.ClaimKey, ExpiresAt: request.Now.Add(request.Lease), State: record}, true, nil
}

func (store *engineTestStateStore) MarkNotificationSucceeded(_ context.Context, key StateKey, claimID string, _ uint, sentAt time.Time) error {
	mapKey := engineStateMapKey(key)
	record := store.records[mapKey]
	if record.PendingClaimID == claimID {
		record.PendingClaimID = ""
		record.LastNotificationAt = &sentAt
		record.NextRetryAt = nil
		record.LastError = ""
		delete(record.Data, PendingNotificationIdempotencyKey)
		store.records[mapKey] = record
	}
	return nil
}

func (store *engineTestStateStore) MarkNotificationFailed(_ context.Context, key StateKey, claimID string, retryAt time.Time, message string) error {
	mapKey := engineStateMapKey(key)
	record := store.records[mapKey]
	if record.PendingClaimID == claimID {
		record.PendingClaimID = ""
		record.NextRetryAt = &retryAt
		record.LastError = message
		store.records[mapKey] = record
	}
	return nil
}

type engineTestSender struct {
	sent   int
	sentAt time.Time
	err    error
}

func (sender *engineTestSender) Send(context.Context, NotificationRequest) (NotificationResult, error) {
	sender.sent++
	if sender.err != nil {
		return NotificationResult{}, sender.err
	}
	now := sender.sentAt
	if now.IsZero() {
		now = time.Now()
	}
	return NotificationResult{Status: "success", DeliveryID: uint(sender.sent), SentAt: &now}, nil
}

func TestEnginePersistsCooldownThroughStateCapability(t *testing.T) {
	now := time.Date(2026, 9, 14, 10, 0, 0, 0, time.UTC)
	provider := engineTestProvider{finding: Finding{
		ExtensionKey: "test.extension", RuleKey: "rule-a",
		Identity: FindingIdentity{ClusterID: 1, ObjectType: "job", ObjectKey: "42", SubjectType: "user", SubjectKey: "user-a"},
		State:    "firing", Severity: "warning", DedupKey: "finding-42", ObservedAt: now,
	}}
	registry := NewProviderRegistry()
	if err := registry.Register(provider); err != nil {
		t.Fatal(err)
	}
	state := newEngineTestStateStore()
	sender := &engineTestSender{sentAt: now}
	engine := NewEngine(registry, Runtime{State: state, Notifications: sender})
	config := models.JSONB{"policy": models.JSONB{"enabled": true, "cooldown_seconds": 3600, "retry_interval_seconds": 60, "claim_lease_seconds": 120}}
	request := EvaluationRequest{ExtensionKey: "test.extension", Config: config, Now: now}
	first, err := engine.EvaluateAndNotify(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if first.Eligible != 1 || first.Sent != 1 || sender.sent != 1 {
		t.Fatalf("unexpected first evaluation: %+v sent=%d", first, sender.sent)
	}
	second, err := engine.EvaluateAndNotify(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if second.Eligible != 0 || second.CooldownSkipped != 1 || sender.sent != 1 {
		t.Fatalf("cooldown was not enforced: %+v sent=%d", second, sender.sent)
	}
	thirdRequest := request
	thirdRequest.Now = now.Add(time.Hour)
	third, err := engine.EvaluateAndNotify(context.Background(), thirdRequest)
	if err != nil {
		t.Fatal(err)
	}
	if third.Eligible != 1 || third.Sent != 1 || sender.sent != 2 {
		t.Fatalf("cooldown did not expire: %+v sent=%d", third, sender.sent)
	}
}

func TestEngineDryRunUsesCommonStateWithoutCallingSender(t *testing.T) {
	now := time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC)
	provider := engineTestProvider{finding: Finding{
		ExtensionKey: "test.extension", RuleKey: "dry-run",
		Identity: FindingIdentity{ClusterID: 1, ObjectType: "job", ObjectKey: "dry-run-42", SubjectType: "user", SubjectKey: "user-a"},
		State:    "firing", Severity: "warning", DedupKey: "dry-run-finding-42", ObservedAt: now,
	}}
	registry := NewProviderRegistry()
	if err := registry.Register(provider); err != nil {
		t.Fatal(err)
	}
	state := newEngineTestStateStore()
	engine := NewEngine(registry, Runtime{State: state})
	request := EvaluationRequest{
		ExtensionKey: "test.extension",
		Config:       models.JSONB{"policy": models.JSONB{"dry_run": true, "cooldown_seconds": 3600, "claim_lease_seconds": 120}},
		Now:          now,
	}
	first, err := engine.EvaluateAndNotify(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if first.WouldSend != 1 || first.Sent != 0 || first.Failed != 0 || !first.DryRun || len(first.NotificationOutcomes) != 1 {
		t.Fatalf("unexpected dry-run report: %#v", first)
	}
	outcome := first.NotificationOutcomes[0]
	if outcome.SenderCalled || outcome.DeliveryStatus != "dry_run" || outcome.LastNotificationAt == nil || outcome.NextRetryAt != nil {
		t.Fatalf("dry-run outcome indicates delivery side effect: %#v", outcome)
	}
	record, found, err := state.Get(context.Background(), StateKey{ExtensionKey: "test.extension", RuleKey: "dry-run", ClusterID: 1, ObjectType: "job", ObjectKey: "dry-run-42"})
	if err != nil || !found {
		t.Fatalf("dry-run did not persist common state boundary: found=%v err=%v", found, err)
	}
	if record.LastNotificationAt == nil || record.NextRetryAt != nil || record.PendingClaimID != "" {
		t.Fatalf("dry-run did not close projected claim: %#v", record)
	}
	second, err := engine.EvaluateAndNotify(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if second.WouldSend != 0 || second.CooldownSkipped != 1 {
		t.Fatalf("dry-run did not preserve cooldown: %#v", second)
	}
}

func TestEngineDryRunReportRemainsMarkedDryRunWithoutFindings(t *testing.T) {
	registry := NewProviderRegistry()
	if err := registry.Register(engineTestProvider{empty: true}); err != nil {
		t.Fatal(err)
	}
	engine := NewEngine(registry, Runtime{State: newEngineTestStateStore()})
	report, err := engine.EvaluateAndNotify(context.Background(), EvaluationRequest{
		ExtensionKey: "test.extension",
		Config:       models.JSONB{"policy": models.JSONB{"dry_run": true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !report.DryRun || report.Findings != 0 || report.WouldSend != 0 {
		t.Fatalf("empty dry-run report lost its delivery mode: %#v", report)
	}
}

func TestEnginePersistsRetryAfterDeliveryFailure(t *testing.T) {
	now := time.Date(2026, 9, 14, 10, 0, 0, 0, time.UTC)
	provider := engineTestProvider{finding: Finding{
		ExtensionKey: "test.extension", RuleKey: "rule-retry",
		Identity: FindingIdentity{ClusterID: 1, ObjectType: "job", ObjectKey: "retry-42", SubjectType: "user", SubjectKey: "user-a"},
		State:    "firing", Severity: "warning", DedupKey: "finding-retry-42", ObservedAt: now,
	}}
	registry := NewProviderRegistry()
	if err := registry.Register(provider); err != nil {
		t.Fatal(err)
	}
	state := newEngineTestStateStore()
	sender := &engineTestSender{sentAt: now, err: fmt.Errorf("temporary delivery failure")}
	engine := NewEngine(registry, Runtime{State: state, Notifications: sender})
	config := models.JSONB{"policy": models.JSONB{"enabled": true, "retry_interval_seconds": 60, "claim_lease_seconds": 120}}
	request := EvaluationRequest{ExtensionKey: "test.extension", Config: config, Now: now}

	first, err := engine.EvaluateAndNotify(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if first.Eligible != 1 || first.Failed != 1 || sender.sent != 1 {
		t.Fatalf("unexpected failed evaluation: %+v sent=%d", first, sender.sent)
	}
	retryState, found, err := state.Get(context.Background(), StateKey{
		ExtensionKey: "test.extension", RuleKey: "rule-retry", ClusterID: 1,
		ObjectType: "job", ObjectKey: "retry-42",
	})
	if err != nil || !found || PendingNotificationKey(retryState) != "finding-retry-42" {
		t.Fatalf("failed attempt did not persist its notification key: found=%v err=%v state=%#v", found, err, retryState)
	}

	retryBeforeDue := request
	retryBeforeDue.Now = now.Add(30 * time.Second)
	second, err := engine.EvaluateAndNotify(context.Background(), retryBeforeDue)
	if err != nil {
		t.Fatal(err)
	}
	if second.Eligible != 0 || second.RetrySkipped != 1 || sender.sent != 1 {
		t.Fatalf("retry interval was not enforced: %+v sent=%d", second, sender.sent)
	}

	sender.err = nil
	retryAfterDue := request
	retryAfterDue.Now = now.Add(time.Minute)
	third, err := engine.EvaluateAndNotify(context.Background(), retryAfterDue)
	if err != nil {
		t.Fatal(err)
	}
	if third.Eligible != 1 || third.Sent != 1 || sender.sent != 2 {
		t.Fatalf("failed delivery was not retried after the durable interval: %+v sent=%d", third, sender.sent)
	}
	record, found, err := state.Get(context.Background(), StateKey{
		ExtensionKey: "test.extension", RuleKey: "rule-retry", ClusterID: 1,
		ObjectType: "job", ObjectKey: "retry-42",
	})
	if err != nil || !found {
		t.Fatalf("expected persisted retry state, found=%v err=%v", found, err)
	}
	if record.LastNotificationAt == nil || record.NextRetryAt != nil || record.LastError != "" {
		t.Fatalf("unexpected final retry state: %#v", record)
	}
	if pending := PendingNotificationKey(record); pending != "" {
		t.Fatalf("pending notification key was not cleared after success: %q", pending)
	}
}

func TestEngineBuildsSeparateNotificationDeliveryOutcomes(t *testing.T) {
	now := time.Date(2026, 9, 14, 10, 0, 0, 0, time.UTC)
	provider := engineTestProvider{finding: Finding{
		ExtensionKey: "test.extension", RuleKey: "rule-outcome",
		Identity: FindingIdentity{ClusterID: 1, ObjectType: "job", ObjectKey: "outcome-42", SubjectType: "user", SubjectKey: "user-a"},
		State:    "firing", Severity: "warning", DedupKey: "finding-outcome-42", ObservedAt: now,
	}}
	registry := NewProviderRegistry()
	if err := registry.Register(provider); err != nil {
		t.Fatal(err)
	}
	state := newEngineTestStateStore()
	sender := &engineTestSender{sentAt: now, err: fmt.Errorf("temporary sender failure")}
	engine := NewEngine(registry, Runtime{State: state, Notifications: sender})
	config := models.JSONB{"policy": models.JSONB{"enabled": true, "retry_interval_seconds": 60, "claim_lease_seconds": 120}}
	request := EvaluationRequest{ExtensionKey: "test.extension", Config: config, Now: now}

	failed, err := engine.EvaluateAndNotify(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(failed.NotificationOutcomes) != 1 {
		t.Fatalf("failed delivery outcome count = %d, want one", len(failed.NotificationOutcomes))
	}
	failure := failed.NotificationOutcomes[0]
	if failure.PreparationStatus != "success" || !failure.SenderCalled || failure.DeliveryStatus != "failed" || failure.NextRetryAt == nil || failure.LastNotificationAt != nil {
		t.Fatalf("unexpected failure outcome: %#v", failure)
	}

	sender.err = nil
	retry := request
	retry.Now = now.Add(time.Minute)
	succeeded, err := engine.EvaluateAndNotify(context.Background(), retry)
	if err != nil {
		t.Fatal(err)
	}
	if len(succeeded.NotificationOutcomes) != 1 {
		t.Fatalf("successful delivery outcome count = %d, want one", len(succeeded.NotificationOutcomes))
	}
	success := succeeded.NotificationOutcomes[0]
	if success.PreparationStatus != "success" || !success.SenderCalled || success.DeliveryStatus != "success" || success.DeliveryID == 0 || success.LastNotificationAt == nil || success.NextRetryAt != nil {
		t.Fatalf("unexpected success outcome: %#v", success)
	}
}

func TestEngineObservesNonNotificationFindingWithoutClaiming(t *testing.T) {
	now := time.Date(2026, 9, 14, 11, 0, 0, 0, time.UTC)
	notify := false
	provider := engineTestProvider{finding: Finding{
		ExtensionKey: "test.extension", RuleKey: "rearm",
		Identity: FindingIdentity{ClusterID: 1, ObjectType: "quota", ObjectKey: "alice"},
		State:    "rearmed", Notify: &notify, Severity: "info", DedupKey: "quota-alice-observation", ObservedAt: now,
	}}
	registry := NewProviderRegistry()
	if err := registry.Register(provider); err != nil {
		t.Fatal(err)
	}
	state := newEngineTestStateStore()
	sender := &engineTestSender{sentAt: now}
	engine := NewEngine(registry, Runtime{State: state, Notifications: sender})
	report, err := engine.EvaluateAndNotify(context.Background(), EvaluationRequest{
		ExtensionKey: "test.extension", Config: models.JSONB{"policy": models.JSONB{"enabled": true}}, Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if report.Findings != 1 || report.Eligible != 0 || report.Sent != 0 || sender.sent != 0 {
		t.Fatalf("non-notification finding was claimed or sent: %+v sent=%d", report, sender.sent)
	}
	if _, found, err := state.Get(context.Background(), StateKey{ExtensionKey: "test.extension", RuleKey: "rearm", ClusterID: 1, ObjectType: "quota", ObjectKey: "alice"}); err != nil || !found {
		t.Fatalf("non-notification finding was not observed: found=%v err=%v", found, err)
	}
}
