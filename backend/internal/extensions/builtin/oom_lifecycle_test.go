package builtin_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/extensions/builtin"
	"ops-platform/backend/internal/models"
)

type oomLifecycleSource struct {
	result extensions.SlurmOOMRiskQueryResult
	err    error
}

func (source *oomLifecycleSource) Query(context.Context, extensions.SlurmOOMRiskQuery) (extensions.SlurmOOMRiskQueryResult, error) {
	if source.err != nil {
		return extensions.SlurmOOMRiskQueryResult{}, source.err
	}
	return source.result, nil
}

type oomLifecycleStateStore struct {
	records map[string]extensions.StateRecord
	claims  int
}

func newOOMLifecycleStateStore() *oomLifecycleStateStore {
	return &oomLifecycleStateStore{records: map[string]extensions.StateRecord{}}
}

func oomLifecycleStateKey(key extensions.StateKey) string {
	return fmt.Sprintf("%s:%s:%d:%s:%s", key.ExtensionKey, key.RuleKey, key.ClusterID, key.ObjectType, key.ObjectKey)
}

func (store *oomLifecycleStateStore) Get(_ context.Context, key extensions.StateKey) (extensions.StateRecord, bool, error) {
	record, ok := store.records[oomLifecycleStateKey(key)]
	return record, ok, nil
}

func (store *oomLifecycleStateStore) List(_ context.Context, query extensions.StateQuery) ([]extensions.StateRecord, error) {
	result := make([]extensions.StateRecord, 0)
	for _, record := range store.records {
		if record.Key.ExtensionKey == query.ExtensionKey && record.Key.RuleKey == query.RuleKey && record.Key.ObjectType == query.ObjectType {
			result = append(result, record)
		}
	}
	return result, nil
}

func (store *oomLifecycleStateStore) Observe(_ context.Context, key extensions.StateKey, observation extensions.StateObservation) error {
	record := store.records[oomLifecycleStateKey(key)]
	record.Key = key
	record.SchemaVersion = 1
	record.Data = observation.Data
	record.LastObservedAt = observation.ObservedAt
	store.records[oomLifecycleStateKey(key)] = record
	return nil
}

func (store *oomLifecycleStateStore) ClaimNotification(_ context.Context, key extensions.StateKey, request extensions.NotificationClaimRequest) (extensions.NotificationClaim, bool, error) {
	mapKey := oomLifecycleStateKey(key)
	record := store.records[mapKey]
	if record.PendingClaimID != "" && (record.PendingClaimExpiresAt == nil || record.PendingClaimExpiresAt.After(request.Now)) {
		return extensions.NotificationClaim{}, false, nil
	}
	if record.NextRetryAt != nil && record.NextRetryAt.After(request.Now) {
		return extensions.NotificationClaim{}, false, nil
	}
	if record.LastNotificationAt != nil && request.Cooldown > 0 && record.LastNotificationAt.Add(request.Cooldown).After(request.Now) {
		return extensions.NotificationClaim{}, false, nil
	}
	store.claims++
	claimID := fmt.Sprintf("oom-claim-%d", store.claims)
	expiresAt := request.Now.Add(request.Lease)
	record.Key = key
	record.PendingClaimID = claimID
	record.PendingClaimExpiresAt = &expiresAt
	record.NotificationSequence++
	if record.Data == nil {
		record.Data = models.JSONB{}
	}
	record.Data[extensions.PendingNotificationIdempotencyKey] = request.IdempotencyKey
	store.records[mapKey] = record
	return extensions.NotificationClaim{ClaimID: claimID, ClaimKey: request.ClaimKey, ExpiresAt: expiresAt, State: record}, true, nil
}

func (store *oomLifecycleStateStore) MarkNotificationSucceeded(_ context.Context, key extensions.StateKey, claimID string, _ uint, sentAt time.Time) error {
	mapKey := oomLifecycleStateKey(key)
	record := store.records[mapKey]
	if record.PendingClaimID != claimID {
		return nil
	}
	record.PendingClaimID = ""
	record.PendingClaimExpiresAt = nil
	record.LastNotificationAt = &sentAt
	record.NextRetryAt = nil
	record.LastError = ""
	delete(record.Data, extensions.PendingNotificationIdempotencyKey)
	store.records[mapKey] = record
	return nil
}

func (store *oomLifecycleStateStore) MarkNotificationFailed(_ context.Context, key extensions.StateKey, claimID string, retryAt time.Time, message string) error {
	mapKey := oomLifecycleStateKey(key)
	record := store.records[mapKey]
	if record.PendingClaimID != claimID {
		return nil
	}
	record.PendingClaimID = ""
	record.PendingClaimExpiresAt = nil
	record.NextRetryAt = &retryAt
	record.LastError = message
	store.records[mapKey] = record
	return nil
}

type oomLifecycleSender struct {
	requests []extensions.NotificationRequest
	err      error
	sentAt   time.Time
}

func (sender *oomLifecycleSender) Send(_ context.Context, request extensions.NotificationRequest) (extensions.NotificationResult, error) {
	sender.requests = append(sender.requests, request)
	if sender.err != nil {
		return extensions.NotificationResult{}, sender.err
	}
	sentAt := sender.sentAt
	if sentAt.IsZero() {
		sentAt = time.Now().UTC()
	}
	return extensions.NotificationResult{DeliveryID: uint(len(sender.requests)), Status: "success", SentAt: &sentAt}, nil
}

func oomLifecycleConfig(withNotification bool) models.JSONB {
	config := models.JSONB{
		"policy": models.JSONB{
			"enabled": true, "notification_enabled": true,
			"cooldown_seconds": 12 * 60 * 60, "retry_interval_seconds": 60, "claim_lease_seconds": 120,
			"trend_window_seconds": 600, "forecast_seconds": 2400,
		},
	}
	if withNotification {
		config["notification"] = models.JSONB{
			"channel_key": "feishu-webhook", "email_connector_key": "loopback",
			"subject": "OOM risk", "content_type": "text/plain; charset=UTF-8",
		}
	}
	return config
}

func newOOMLifecycleEngine(source *oomLifecycleSource, state *oomLifecycleStateStore, sender *oomLifecycleSender) *extensions.Engine {
	registry := extensions.NewProviderRegistry()
	if err := registry.Register(builtin.NewSlurmOOMRiskProvider()); err != nil {
		panic(err)
	}
	return extensions.NewEngine(registry, extensions.Runtime{
		SlurmOOMRisk:              source,
		SlurmOOMRiskNotifications: api.NewSlurmOOMRiskNotificationFormatter(),
		State:                     state,
		Notifications:             sender,
	})
}

func oomRiskRecord(now time.Time, jobID, user string, nodes ...string) extensions.SlurmOOMRiskRecord {
	current := 700.0
	usage := 0.95
	available := 100.0
	riskNodes := make([]extensions.SlurmOOMRiskNode, 0, len(nodes))
	for _, node := range nodes {
		riskNodes = append(riskNodes, extensions.SlurmOOMRiskNode{
			Node: node, Instance: "instance-" + node, InternalJobID: jobID,
			PredictedGrowthBytes: 200, CurrentMemoryBytes: &current,
			NodeMemoryUsageRatio: &usage, NodeMemoryAvailableBytes: &available,
			ObservedAt: now,
		})
	}
	return extensions.SlurmOOMRiskRecord{
		ClusterID: 25, ClusterCode: "hanhai25", JobID: jobID, User: user,
		InternalJobIDs: []string{jobID}, JobName: "train", Partition: "gpu",
		Nodes: riskNodes, ObservedAt: now, RunningStateObservedAt: now,
	}
}

func oomLifecycleRequest(now time.Time, config models.JSONB, engine *extensions.Engine) extensions.EvaluationRequest {
	return extensions.EvaluationRequest{
		ExtensionKey: builtin.SlurmOOMRiskExtensionKey,
		Config:       config,
		Now:          now,
		Runtime:      engine.Runtime,
	}
}

func oomLifecycleState(store *oomLifecycleStateStore, jobID string) extensions.StateRecord {
	key := extensions.StateKey{ExtensionKey: builtin.SlurmOOMRiskExtensionKey, RuleKey: "slurm-oom-risk", ClusterID: 25, ObjectType: "slurm_job", ObjectKey: jobID}
	record, found, err := store.Get(context.Background(), key)
	if err != nil || !found {
		panic(fmt.Sprintf("OOM state %s not found: found=%t err=%v", jobID, found, err))
	}
	return record
}

func TestSlurmOOMRiskEngineLifecycleAndAggregation(t *testing.T) {
	now := time.Date(2026, 9, 16, 8, 0, 0, 0, time.UTC)
	t.Run("no risk does not notify or create state", func(t *testing.T) {
		source := &oomLifecycleSource{result: extensions.SlurmOOMRiskQueryResult{Quality: []extensions.DataQuality{{Status: extensions.DataQualityOK}}}}
		state := newOOMLifecycleStateStore()
		sender := &oomLifecycleSender{}
		engine := newOOMLifecycleEngine(source, state, sender)
		report, err := engine.EvaluateAndNotify(context.Background(), oomLifecycleRequest(now, oomLifecycleConfig(true), engine))
		if err != nil {
			t.Fatal(err)
		}
		if report.Findings != 0 || report.Sent != 0 || len(sender.requests) != 0 || len(state.records) != 0 {
			t.Fatalf("no-risk OOM evaluation was not inert: report=%#v state=%d requests=%d", report, len(state.records), len(sender.requests))
		}
	})

	t.Run("first risk continuous risk and cooldown", func(t *testing.T) {
		source := &oomLifecycleSource{result: extensions.SlurmOOMRiskQueryResult{Records: []extensions.SlurmOOMRiskRecord{oomRiskRecord(now, "123456", "alice", "cnode01")}}}
		state := newOOMLifecycleStateStore()
		sender := &oomLifecycleSender{sentAt: now}
		engine := newOOMLifecycleEngine(source, state, sender)
		config := oomLifecycleConfig(true)

		first, err := engine.EvaluateAndNotify(context.Background(), oomLifecycleRequest(now, config, engine))
		if err != nil || first.Eligible != 1 || first.Sent != 1 || len(sender.requests) != 1 {
			t.Fatalf("first OOM risk did not notify once: report=%#v requests=%d err=%v", first, len(sender.requests), err)
		}
		firstState := oomLifecycleState(state, "123456")
		if firstState.LastNotificationAt == nil || firstState.NextRetryAt != nil || firstState.LastError != "" {
			t.Fatalf("first OOM notification state is not successful: %#v", firstState)
		}

		continuousAt := now.Add(5 * time.Minute)
		continuous, err := engine.EvaluateAndNotify(context.Background(), oomLifecycleRequest(continuousAt, config, engine))
		if err != nil || continuous.Sent != 0 || continuous.CooldownSkipped != 1 || len(sender.requests) != 1 {
			t.Fatalf("continuous OOM risk escaped cooldown: report=%#v requests=%d err=%v", continuous, len(sender.requests), err)
		}
		continuousState := oomLifecycleState(state, "123456")
		if continuousState.LastNotificationAt == nil || !continuousState.LastNotificationAt.Equal(firstState.LastNotificationAt.UTC()) {
			t.Fatalf("continuous risk changed last successful notification time: first=%v current=%v", firstState.LastNotificationAt, continuousState.LastNotificationAt)
		}

		afterCooldown, err := engine.EvaluateAndNotify(context.Background(), oomLifecycleRequest(now.Add(13*time.Hour), config, engine))
		if err != nil || afterCooldown.Eligible != 1 || afterCooldown.Sent != 1 || len(sender.requests) != 2 {
			t.Fatalf("risk after cooldown did not notify: report=%#v requests=%d err=%v", afterCooldown, len(sender.requests), err)
		}
	})

	t.Run("multi-node job is one finding and contains all nodes", func(t *testing.T) {
		source := &oomLifecycleSource{result: extensions.SlurmOOMRiskQueryResult{Records: []extensions.SlurmOOMRiskRecord{oomRiskRecord(now, "multi-1", "alice", "cnode01", "cnode02")}}}
		state := newOOMLifecycleStateStore()
		sender := &oomLifecycleSender{}
		engine := newOOMLifecycleEngine(source, state, sender)
		report, err := engine.EvaluateAndNotify(context.Background(), oomLifecycleRequest(now, oomLifecycleConfig(true), engine))
		if err != nil || report.Findings != 1 || report.Sent != 1 || len(sender.requests) != 1 {
			t.Fatalf("multi-node job was not deduplicated: report=%#v requests=%d err=%v", report, len(sender.requests), err)
		}
		if !strings.Contains(sender.requests[0].Content, "cnode01") || !strings.Contains(sender.requests[0].Content, "cnode02") {
			t.Fatalf("multi-node notification omitted a risk node: %s", sender.requests[0].Content)
		}
	})

	t.Run("same user jobs are one notification group", func(t *testing.T) {
		source := &oomLifecycleSource{result: extensions.SlurmOOMRiskQueryResult{Records: []extensions.SlurmOOMRiskRecord{
			oomRiskRecord(now, "123456", "alice", "cnode01"),
			oomRiskRecord(now, "123457", "alice", "cnode02"),
		}}}
		state := newOOMLifecycleStateStore()
		sender := &oomLifecycleSender{}
		engine := newOOMLifecycleEngine(source, state, sender)
		report, err := engine.EvaluateAndNotify(context.Background(), oomLifecycleRequest(now, oomLifecycleConfig(true), engine))
		if err != nil || report.Eligible != 2 || report.Sent != 1 || len(sender.requests) != 1 {
			t.Fatalf("same-user OOM jobs were not grouped: report=%#v requests=%d err=%v", report, len(sender.requests), err)
		}
		request := sender.requests[0]
		if request.GroupKey != "25:alice" || len(request.FindingKeys) != 2 || !strings.Contains(request.Content, "123456") || !strings.Contains(request.Content, "123457") {
			t.Fatalf("same-user notification group is incomplete: %#v", request)
		}
	})

	t.Run("array display id is the alert identity", func(t *testing.T) {
		source := &oomLifecycleSource{result: extensions.SlurmOOMRiskQueryResult{Records: []extensions.SlurmOOMRiskRecord{{
			ClusterID: 25, ClusterCode: "hanhai25", JobID: "235696_10", User: "alice", InternalJobIDs: []string{"235707"},
			JobName: "train", Partition: "gpu", Nodes: []extensions.SlurmOOMRiskNode{{Node: "cnode01", PredictedGrowthBytes: 200, ObservedAt: now}}, ObservedAt: now, RunningStateObservedAt: now,
		}}}}
		state := newOOMLifecycleStateStore()
		provider := builtin.NewSlurmOOMRiskProvider()
		result, err := provider.Evaluate(context.Background(), extensions.EvaluationRequest{ExtensionKey: builtin.SlurmOOMRiskExtensionKey, Config: oomLifecycleConfig(false), Now: now, Runtime: extensions.Runtime{SlurmOOMRisk: source, State: state}})
		if err != nil || len(result.Findings) != 1 {
			t.Fatalf("array OOM finding was not produced: findings=%d err=%v", len(result.Findings), err)
		}
		if result.Findings[0].DisplayID != "235696_10" || result.Findings[0].Identity.ObjectKey != "235696_10" || result.Findings[0].Identity.ObjectKey == "235707" {
			t.Fatalf("array display identity was not preserved: %#v", result.Findings[0].Identity)
		}
	})
}

func TestSlurmOOMRiskFailureRetryAndQueryProtection(t *testing.T) {
	now := time.Date(2026, 9, 16, 9, 0, 0, 0, time.UTC)

	t.Run("sender failure retries with same fingerprint and converges", func(t *testing.T) {
		source := &oomLifecycleSource{result: extensions.SlurmOOMRiskQueryResult{Records: []extensions.SlurmOOMRiskRecord{oomRiskRecord(now, "retry-1", "alice", "cnode01")}}}
		state := newOOMLifecycleStateStore()
		sender := &oomLifecycleSender{err: errors.New("HTTP 429 too many requests")}
		engine := newOOMLifecycleEngine(source, state, sender)
		config := oomLifecycleConfig(true)

		failed, err := engine.EvaluateAndNotify(context.Background(), oomLifecycleRequest(now, config, engine))
		if err != nil || failed.Failed != 1 || len(sender.requests) != 1 || len(failed.NotificationOutcomes) != 1 {
			t.Fatalf("sender failure was not recorded: report=%#v requests=%d err=%v", failed, len(sender.requests), err)
		}
		failedState := oomLifecycleState(state, "retry-1")
		if failedState.NextRetryAt == nil || failedState.LastError == "" || failedState.LastNotificationAt != nil {
			t.Fatalf("sender failure advanced success state: %#v", failedState)
		}
		firstFingerprint := sender.requests[0].IdempotencyKey

		beforeDue, err := engine.EvaluateAndNotify(context.Background(), oomLifecycleRequest(now.Add(30*time.Second), config, engine))
		if err != nil || beforeDue.RetrySkipped != 1 || len(sender.requests) != 1 {
			t.Fatalf("retry interval was not enforced: report=%#v requests=%d err=%v", beforeDue, len(sender.requests), err)
		}

		sender.err = nil
		succeeded, err := engine.EvaluateAndNotify(context.Background(), oomLifecycleRequest(now.Add(time.Minute), config, engine))
		if err != nil || succeeded.Sent != 1 || len(sender.requests) != 2 {
			t.Fatalf("failed OOM notification did not converge: report=%#v requests=%d err=%v", succeeded, len(sender.requests), err)
		}
		if sender.requests[1].IdempotencyKey != firstFingerprint {
			t.Fatalf("retry changed notification fingerprint: first=%q retry=%q", firstFingerprint, sender.requests[1].IdempotencyKey)
		}
		finalState := oomLifecycleState(state, "retry-1")
		if finalState.LastNotificationAt == nil || finalState.NextRetryAt != nil || finalState.LastError != "" || extensions.PendingNotificationKey(finalState) != "" {
			t.Fatalf("successful retry did not clean up state: %#v", finalState)
		}
	})

	t.Run("formatter failure retries without sender call", func(t *testing.T) {
		source := &oomLifecycleSource{result: extensions.SlurmOOMRiskQueryResult{Records: []extensions.SlurmOOMRiskRecord{oomRiskRecord(now, "prep-1", "alice", "cnode01")}}}
		state := newOOMLifecycleStateStore()
		sender := &oomLifecycleSender{}
		engine := newOOMLifecycleEngine(source, state, sender)
		invalidConfig := oomLifecycleConfig(false)
		failed, err := engine.EvaluateAndNotify(context.Background(), oomLifecycleRequest(now, invalidConfig, engine))
		if err != nil || len(sender.requests) != 0 || len(failed.NotificationOutcomes) != 1 || failed.NotificationOutcomes[0].PreparationStatus != "failed" {
			t.Fatalf("formatter failure was not isolated before sender: report=%#v requests=%d err=%v", failed, len(sender.requests), err)
		}
		failedState := oomLifecycleState(state, "prep-1")
		if failedState.NextRetryAt == nil || failedState.LastNotificationAt != nil {
			t.Fatalf("formatter failure advanced success state: %#v", failedState)
		}

		retryConfig := oomLifecycleConfig(true)
		succeeded, err := engine.EvaluateAndNotify(context.Background(), oomLifecycleRequest(now.Add(time.Minute), retryConfig, engine))
		if err != nil || succeeded.Sent != 1 || len(sender.requests) != 1 {
			t.Fatalf("formatter failure did not recover on retry: report=%#v requests=%d err=%v", succeeded, len(sender.requests), err)
		}
	})

	t.Run("query failure does not create findings or state", func(t *testing.T) {
		source := &oomLifecycleSource{err: errors.New("prometheus query failed")}
		state := newOOMLifecycleStateStore()
		sender := &oomLifecycleSender{}
		engine := newOOMLifecycleEngine(source, state, sender)
		_, err := engine.EvaluateAndNotify(context.Background(), oomLifecycleRequest(now, oomLifecycleConfig(true), engine))
		if err == nil || !strings.Contains(err.Error(), "prometheus query failed") || len(state.records) != 0 || len(sender.requests) != 0 {
			t.Fatalf("query failure polluted OOM state or sender: err=%v state=%d requests=%d", err, len(state.records), len(sender.requests))
		}
	})
}

func TestSlurmOOMRiskShadowResolvesAndSkipsNonAuthoritativeData(t *testing.T) {
	now := time.Date(2026, 9, 16, 10, 0, 0, 0, time.UTC)
	source := &oomLifecycleSource{result: extensions.SlurmOOMRiskQueryResult{
		Records: []extensions.SlurmOOMRiskRecord{oomRiskRecord(now, "shadow-1", "alice", "cnode01")},
		Quality: []extensions.DataQuality{{Status: extensions.DataQualityOK}},
	}}
	state := newOOMLifecycleStateStore()
	registry := extensions.NewProviderRegistry()
	if err := registry.Register(builtin.NewSlurmOOMRiskProvider()); err != nil {
		t.Fatal(err)
	}
	config := oomLifecycleConfig(false)
	request := extensions.EvaluationRequest{ExtensionKey: builtin.SlurmOOMRiskExtensionKey, Config: config, Now: now, Runtime: extensions.Runtime{SlurmOOMRisk: source, State: state}}
	shadow := extensions.NewShadowEngine(registry)
	condition, err := shadow.Evaluate(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(condition.Objects) != 1 || condition.Stats["mismatches"] != 0 {
		t.Fatalf("first OOM shadow result is not equivalent: %#v", condition)
	}
	stateResult, err := extensions.NewStateShadowEngine().Evaluate(context.Background(), request, condition)
	if err != nil {
		t.Fatal(err)
	}
	if len(stateResult.Objects) != 1 || stateResult.Stats["mismatches"] != 0 || !stateResult.Objects[0].LegacyShouldNotify || !stateResult.Objects[0].ShadowShouldNotify {
		t.Fatalf("first OOM shadow state did not enter notify path: %#v", stateResult)
	}
	if err := extensions.PersistStateShadowResult(context.Background(), state, stateResult); err != nil {
		t.Fatal(err)
	}

	source.result = extensions.SlurmOOMRiskQueryResult{Quality: []extensions.DataQuality{{Status: extensions.DataQualityOK}}}
	request.Now = now.Add(5 * time.Minute)
	resolvedCondition, err := shadow.Evaluate(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	resolvedState, err := extensions.NewStateShadowEngine().Evaluate(context.Background(), request, resolvedCondition)
	if err != nil {
		t.Fatal(err)
	}
	if len(resolvedState.Objects) != 1 || resolvedState.Stats["mismatches"] != 0 {
		t.Fatalf("OOM disappearance did not resolve equivalently: %#v", resolvedState)
	}
	resolved := resolvedState.Objects[0]
	if resolved.LegacyNextState != "resolved" || resolved.ShadowNextState != "resolved" || resolved.LegacyShouldNotify || resolved.ShadowShouldNotify {
		t.Fatalf("OOM disappearance did not produce a quiet resolved state: %#v", resolved)
	}

	source.result = extensions.SlurmOOMRiskQueryResult{
		Quality: []extensions.DataQuality{{Status: extensions.DataQualityPartial, Code: "prometheus_query_failed", Scope: models.JSONB{"cluster_id": uint(25)}}},
	}
	request.Now = now.Add(10 * time.Minute)
	partialCondition, err := shadow.Evaluate(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	partialState, err := extensions.NewStateShadowEngine().Evaluate(context.Background(), request, partialCondition)
	if err != nil {
		t.Fatal(err)
	}
	if len(partialState.Objects) != 0 || partialState.Stats["missing_object_scan"] != "skipped_non_authoritative_data" {
		t.Fatalf("partial OOM data inferred a state transition: %#v", partialState)
	}
}
