package extensions

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

// EvaluationReport is intentionally transport-neutral. Scheduled tasks can
// expose it as a concise run message while API or administrative tools can use
// the counters to diagnose data-quality and delivery issues.
type EvaluationReport struct {
	Findings             int
	Eligible             int
	CooldownSkipped      int
	RetrySkipped         int
	Sent                 int
	Failed               int
	WouldSend            int
	DryRun               bool
	Quality              []DataQuality
	NotificationOutcomes []NotificationOutcome
}

type NotificationPolicy struct {
	Enabled bool
	// DryRun keeps the common State/Cooldown/Dedup path active while replacing
	// the external sender side effect with a projected successful delivery. It
	// is used by the cutover Stage A state-owner canary; legacy dry-run tasks
	// may still use their existing plan-only path.
	DryRun        bool
	Cooldown      time.Duration
	RetryInterval time.Duration
	ClaimLease    time.Duration
}

type claimedFinding struct {
	finding Finding
	key     StateKey
	claim   NotificationClaim
}

// NotificationPolicyFromConfig reads the common policy keys used by provider
// tasks. Providers may add domain-specific policy keys, but cooldown, retry,
// and claim lease semantics are kept here so they do not diverge between
// extensions.
func NotificationPolicyFromConfig(config models.JSONB) NotificationPolicy {
	raw := jsonObject(config["policy"])
	policy := NotificationPolicy{
		// `enabled` keeps its historical provider-evaluation meaning. The
		// optional notification_enabled switch lets the Extension Platform
		// observe findings while suppressing delivery.
		Enabled:       boolWithDefault(raw["notification_enabled"], boolWithDefault(raw["enabled"], true)),
		DryRun:        boolWithDefault(raw["dry_run"], false),
		Cooldown:      durationSeconds(raw["cooldown_seconds"], 0),
		RetryInterval: durationSeconds(raw["retry_interval_seconds"], 5*time.Minute/time.Second),
		ClaimLease:    durationSeconds(raw["claim_lease_seconds"], 10*time.Minute/time.Second),
	}
	if policy.RetryInterval <= 0 {
		policy.RetryInterval = 5 * time.Minute
	}
	if policy.ClaimLease <= 0 {
		policy.ClaimLease = 10 * time.Minute
	}
	return policy
}

// Engine is the common provider execution runtime. It deliberately does not
// know GORM, SMTP, Prometheus, or a particular alert domain. Those concerns
// are supplied as capabilities and adapters by the platform bootstrap/task.
type Engine struct {
	Providers *ProviderRegistry
	Runtime   Runtime
	Now       func() time.Time
}

func NewEngine(providers *ProviderRegistry, runtime Runtime) *Engine {
	return &Engine{Providers: providers, Runtime: runtime, Now: time.Now}
}

func (engine *Engine) EvaluateAndNotify(ctx context.Context, request EvaluationRequest) (EvaluationReport, error) {
	prepared, err := engine.PrepareRequest(request)
	if err != nil {
		return EvaluationReport{}, err
	}
	result, err := engine.Providers.Evaluate(ctx, prepared)
	if err != nil {
		return EvaluationReport{}, err
	}
	return engine.notifyResult(ctx, prepared, result)
}

// PrepareRequest fills the platform capability bundle and evaluation time.
// Shadow mode uses the same preparation but evaluates the legacy result before
// handing that result to NotifyResult, so the live notification path is not
// evaluated twice.
func (engine *Engine) PrepareRequest(request EvaluationRequest) (EvaluationRequest, error) {
	if engine == nil || engine.Providers == nil {
		return EvaluationRequest{}, fmt.Errorf("extension provider registry is required")
	}
	if request.Now.IsZero() {
		if engine.Now != nil {
			request.Now = engine.Now()
		} else {
			request.Now = time.Now()
		}
	}
	request = request.WithSnapshot()
	runtime := engine.Runtime
	if request.Runtime.Metrics != nil {
		runtime.Metrics = request.Runtime.Metrics
	}
	if request.Runtime.JobHealth != nil {
		runtime.JobHealth = request.Runtime.JobHealth
	}
	if request.Runtime.JobHealthObservations != nil {
		runtime.JobHealthObservations = request.Runtime.JobHealthObservations
	}
	if request.Runtime.JobHealthNotifications != nil {
		runtime.JobHealthNotifications = request.Runtime.JobHealthNotifications
	}
	if request.Runtime.StorageQuota != nil {
		runtime.StorageQuota = request.Runtime.StorageQuota
	}
	if request.Runtime.StorageQuotaNotifications != nil {
		runtime.StorageQuotaNotifications = request.Runtime.StorageQuotaNotifications
	}
	if request.Runtime.SlurmOOMRisk != nil {
		runtime.SlurmOOMRisk = request.Runtime.SlurmOOMRisk
	}
	if request.Runtime.SlurmOOMRiskNotifications != nil {
		runtime.SlurmOOMRiskNotifications = request.Runtime.SlurmOOMRiskNotifications
	}
	if request.Runtime.State != nil {
		runtime.State = request.Runtime.State
	}
	if request.Runtime.ShadowValidation != nil {
		runtime.ShadowValidation = request.Runtime.ShadowValidation
	}
	if request.Runtime.NotificationOutcomes != nil {
		runtime.NotificationOutcomes = request.Runtime.NotificationOutcomes
	}
	if request.Runtime.Notifications != nil {
		runtime.Notifications = request.Runtime.Notifications
	}
	if request.Runtime.Logger != nil {
		runtime.Logger = request.Runtime.Logger
	}
	request.Runtime = runtime
	if err := request.Validate(); err != nil {
		return EvaluationRequest{}, err
	}
	return request, nil
}

func (engine *Engine) NotifyResult(ctx context.Context, request EvaluationRequest, result EvaluationResult) (EvaluationReport, error) {
	prepared, err := engine.PrepareRequest(request)
	if err != nil {
		return EvaluationReport{}, err
	}
	return engine.notifyResult(ctx, prepared, result)
}

func (engine *Engine) notifyResult(ctx context.Context, request EvaluationRequest, result EvaluationResult) (EvaluationReport, error) {
	if engine == nil || engine.Providers == nil {
		return EvaluationReport{}, fmt.Errorf("extension provider registry is required")
	}
	provider, ok := engine.Providers.Get(request.ExtensionKey)
	if !ok {
		return EvaluationReport{}, fmt.Errorf("extension provider not found: %s", request.ExtensionKey)
	}
	if err := result.ValidateFor(request.ExtensionKey); err != nil {
		return EvaluationReport{}, err
	}
	policy := NotificationPolicyFromConfig(request.Config)
	// Preserve the delivery mode in the report even when this evaluation has
	// no findings.  Stage A relies on this field as an operational safety
	// signal; returning the zero value on an empty cycle made an active
	// dry-run look like a live notification run even though the sender path
	// was correctly bypassed below.
	report := EvaluationReport{Findings: len(result.Findings), Quality: result.Quality, DryRun: policy.DryRun}
	if !policy.Enabled || len(result.Findings) == 0 {
		return report, nil
	}
	formatter, ok := provider.(NotificationFormatter)
	if !ok {
		return report, fmt.Errorf("extension %s produces findings but has no notification formatter", request.ExtensionKey)
	}
	if request.Runtime.State == nil {
		return report, fmt.Errorf("extension %s requires a state store", request.ExtensionKey)
	}
	if request.Runtime.Notifications == nil && !policy.DryRun {
		return report, fmt.Errorf("extension %s requires a notification sender", request.ExtensionKey)
	}

	claimed := make([]claimedFinding, 0, len(result.Findings))
	claimedByDedup := map[string]claimedFinding{}
	for _, finding := range result.Findings {
		if err := finding.Validate(); err != nil {
			return report, fmt.Errorf("extension %s returned invalid finding: %w", request.ExtensionKey, err)
		}
		if _, exists := claimedByDedup[finding.DedupKey]; exists {
			return report, fmt.Errorf("extension %s returned duplicate finding dedup_key: %s", request.ExtensionKey, finding.DedupKey)
		}
		key := StateKey{
			ExtensionKey: finding.ExtensionKey,
			RuleKey:      finding.RuleKey,
			ClusterID:    finding.Identity.ClusterID,
			ObjectType:   finding.Identity.ObjectType,
			ObjectKey:    finding.Identity.ObjectKey,
		}
		if err := key.Validate(); err != nil {
			return report, err
		}
		observedAt := finding.ObservedAt
		stateData := findingStateData(finding)
		if policy.Cooldown > 0 {
			stateData["cooldown_seconds"] = int64(policy.Cooldown / time.Second)
		}
		if err := request.Runtime.State.Observe(ctx, key, StateObservation{
			ObservedAt: &observedAt,
			Data:       stateData,
		}); err != nil {
			return report, fmt.Errorf("observe extension %s finding %s: %w", request.ExtensionKey, finding.DedupKey, err)
		}
		if finding.Notify != nil && !*finding.Notify {
			continue
		}
		claim, acquired, claimErr := request.Runtime.State.ClaimNotification(ctx, key, NotificationClaimRequest{
			ClaimKey:       finding.DedupKey,
			Now:            request.Now,
			Lease:          policy.ClaimLease,
			Cooldown:       policy.Cooldown,
			IdempotencyKey: finding.DedupKey,
		})
		if claimErr != nil {
			return report, fmt.Errorf("claim extension %s finding %s: %w", request.ExtensionKey, finding.DedupKey, claimErr)
		}
		if !acquired {
			if state, found, getErr := request.Runtime.State.Get(ctx, key); getErr == nil && found && state.NextRetryAt != nil && state.NextRetryAt.After(request.Now) {
				report.RetrySkipped++
			} else {
				report.CooldownSkipped++
			}
			continue
		}
		report.Eligible++
		item := claimedFinding{finding: finding, key: key, claim: claim}
		claimed = append(claimed, item)
		claimedByDedup[finding.DedupKey] = item
	}
	if len(claimed) == 0 {
		return report, nil
	}

	findings := make([]Finding, 0, len(claimed))
	for _, item := range claimed {
		findings = append(findings, item.finding)
	}
	requests, err := formatter.FormatNotifications(ctx, request, findings)
	if err != nil {
		retryAt := request.Now.Add(policy.RetryInterval)
		if failErr := engine.failClaims(ctx, request.Runtime.State, claimed, retryAt, err); failErr != nil {
			return report, failErr
		}
		report.NotificationOutcomes = append(report.NotificationOutcomes, buildNotificationOutcome(ctx, request, request.Runtime.State, claimed, NotificationOutcome{
			RuleKey:           notificationOutcomeRuleKey(claimed),
			GroupKey:          "formatter",
			FindingKeys:       notificationOutcomeFindingKeys(claimed),
			PreparationStatus: "failed",
			DeliveryStatus:    "not_attempted",
			LastError:         err.Error(),
			NextRetryAt:       &retryAt,
		}))
		return report, nil
	}
	used := map[string]struct{}{}
	for index := range requests {
		notification := &requests[index]
		if strings.TrimSpace(notification.ExtensionKey) == "" {
			notification.ExtensionKey = request.ExtensionKey
		}
		if strings.TrimSpace(notification.IdempotencyKey) == "" {
			keys := append([]string(nil), notification.FindingKeys...)
			sort.Strings(keys)
			notification.IdempotencyKey = fmt.Sprintf("extension:%s:%s:%s", request.ExtensionKey, notification.GroupKey, strings.Join(keys, ","))
		}
		if notification.RepeatIntervalSeconds <= 0 && policy.Cooldown > 0 {
			notification.RepeatIntervalSeconds = int(policy.Cooldown / time.Second)
		}
		if len(notification.FindingKeys) == 0 {
			reason := fmt.Errorf("extension notification %s has no finding keys", notification.IdempotencyKey)
			retryAt := request.Now.Add(policy.RetryInterval)
			if failErr := engine.failClaims(ctx, request.Runtime.State, claimed, retryAt, reason); failErr != nil {
				return report, failErr
			}
			report.NotificationOutcomes = append(report.NotificationOutcomes, buildNotificationOutcome(ctx, request, request.Runtime.State, claimed, NotificationOutcome{
				RuleKey:           notification.RuleKey,
				GroupKey:          notification.GroupKey,
				IdempotencyKey:    notification.IdempotencyKey,
				FindingKeys:       notificationOutcomeFindingKeys(claimed),
				PreparationStatus: "failed",
				DeliveryStatus:    "not_attempted",
				LastError:         reason.Error(),
				NextRetryAt:       &retryAt,
			}))
			return report, nil
		}
		selected := make([]claimedFinding, 0, len(notification.FindingKeys))
		for _, key := range notification.FindingKeys {
			item, exists := claimedByDedup[key]
			if !exists {
				reason := fmt.Errorf("extension notification references an unclaimed finding: %s", key)
				retryAt := request.Now.Add(policy.RetryInterval)
				if failErr := engine.failClaims(ctx, request.Runtime.State, claimed, retryAt, reason); failErr != nil {
					return report, failErr
				}
				report.NotificationOutcomes = append(report.NotificationOutcomes, buildNotificationOutcome(ctx, request, request.Runtime.State, claimed, NotificationOutcome{
					RuleKey:           notification.RuleKey,
					GroupKey:          notification.GroupKey,
					IdempotencyKey:    notification.IdempotencyKey,
					FindingKeys:       notificationOutcomeFindingKeys(claimed),
					PreparationStatus: "failed",
					DeliveryStatus:    "not_attempted",
					LastError:         reason.Error(),
					NextRetryAt:       &retryAt,
				}))
				return report, nil
			}
			if _, exists := used[key]; exists {
				reason := fmt.Errorf("extension finding included in multiple notifications: %s", key)
				retryAt := request.Now.Add(policy.RetryInterval)
				if failErr := engine.failClaims(ctx, request.Runtime.State, claimed, retryAt, reason); failErr != nil {
					return report, failErr
				}
				report.NotificationOutcomes = append(report.NotificationOutcomes, buildNotificationOutcome(ctx, request, request.Runtime.State, claimed, NotificationOutcome{
					RuleKey:           notification.RuleKey,
					GroupKey:          notification.GroupKey,
					IdempotencyKey:    notification.IdempotencyKey,
					FindingKeys:       notificationOutcomeFindingKeys(claimed),
					PreparationStatus: "failed",
					DeliveryStatus:    "not_attempted",
					LastError:         reason.Error(),
					NextRetryAt:       &retryAt,
				}))
				return report, nil
			}
			used[key] = struct{}{}
			selected = append(selected, item)
		}
		if len(notification.Recipients) == 0 {
			reason := fmt.Errorf("extension notification %s has no logical recipient", notification.IdempotencyKey)
			retryAt := request.Now.Add(policy.RetryInterval)
			if failErr := engine.failClaims(ctx, request.Runtime.State, selected, retryAt, reason); failErr != nil {
				return report, failErr
			}
			report.NotificationOutcomes = append(report.NotificationOutcomes, buildNotificationOutcome(ctx, request, request.Runtime.State, selected, NotificationOutcome{
				RuleKey:           notification.RuleKey,
				ClusterID:         notificationRequestClusterID(*notification),
				GroupKey:          notification.GroupKey,
				IdempotencyKey:    notification.IdempotencyKey,
				FindingKeys:       append([]string(nil), notification.FindingKeys...),
				PreparationStatus: "failed",
				DeliveryStatus:    "not_attempted",
				LastError:         reason.Error(),
				NextRetryAt:       &retryAt,
			}))
			return report, nil
		}
		if policy.DryRun {
			// Stage A owns the real extension state, so record the same durable
			// success boundary that a sender success would create. No sender,
			// HTTP request, delivery row, or retry is created.
			sentAt := request.Now
			for _, item := range selected {
				if markErr := request.Runtime.State.MarkNotificationSucceeded(ctx, item.key, item.claim.ClaimID, 0, sentAt); markErr != nil {
					return report, markErr
				}
			}
			outcome := NotificationOutcome{
				RuleKey: notification.RuleKey, ClusterID: notificationRequestClusterID(*notification),
				GroupKey: notification.GroupKey, IdempotencyKey: notification.IdempotencyKey,
				FindingKeys: append([]string(nil), notification.FindingKeys...), PreparationStatus: "success",
				SenderCalled: false, DeliveryStatus: "dry_run", LastNotificationAt: &sentAt,
				NotificationSequence: selected[0].claim.State.NotificationSequence,
			}
			report.WouldSend++
			report.DryRun = true
			report.NotificationOutcomes = append(report.NotificationOutcomes, buildNotificationOutcome(ctx, request, request.Runtime.State, selected, outcome))
			continue
		}
		sendResult, sendErr := request.Runtime.Notifications.Send(ctx, *notification)
		if sendErr == nil && !strings.EqualFold(strings.TrimSpace(sendResult.Status), "success") {
			sendErr = fmt.Errorf("notification sender returned status %q", sendResult.Status)
		}
		retryAt := request.Now.Add(policy.RetryInterval)
		outcome := NotificationOutcome{
			RuleKey:           notification.RuleKey,
			ClusterID:         notificationRequestClusterID(*notification),
			GroupKey:          notification.GroupKey,
			IdempotencyKey:    notification.IdempotencyKey,
			FindingKeys:       append([]string(nil), notification.FindingKeys...),
			PreparationStatus: "success",
			SenderCalled:      true,
			DeliveryID:        sendResult.DeliveryID,
			DeliveryStatus:    "success",
			ProviderStatus:    sendResult.ProviderStatus,
			ResponseBody:      sendResult.ResponseBody,
			ProviderError:     sendResult.ProviderError,
		}
		if sendErr != nil {
			report.Failed++
			outcome.DeliveryStatus = "failed"
			outcome.LastError = sendErr.Error()
			if outcome.ProviderError == "" {
				outcome.ProviderError = sendErr.Error()
			}
			outcome.NextRetryAt = &retryAt
			if failErr := engine.failClaims(ctx, request.Runtime.State, selected, retryAt, sendErr); failErr != nil {
				return report, failErr
			}
			report.NotificationOutcomes = append(report.NotificationOutcomes, buildNotificationOutcome(ctx, request, request.Runtime.State, selected, outcome))
			engine.log(request.Runtime.Logger, ctx, "EXTENSION_NOTIFICATION_FAILED", sendErr.Error(), *notification)
			continue
		}
		sentAt := request.Now
		if sendResult.SentAt != nil && !sendResult.SentAt.IsZero() {
			sentAt = *sendResult.SentAt
		}
		for _, item := range selected {
			if markErr := request.Runtime.State.MarkNotificationSucceeded(ctx, item.key, item.claim.ClaimID, sendResult.DeliveryID, sentAt); markErr != nil {
				return report, markErr
			}
		}
		outcome.LastNotificationAt = &sentAt
		outcome.NotificationSequence = selected[0].claim.State.NotificationSequence
		report.NotificationOutcomes = append(report.NotificationOutcomes, buildNotificationOutcome(ctx, request, request.Runtime.State, selected, outcome))
		report.Sent++
		engine.log(request.Runtime.Logger, ctx, "EXTENSION_NOTIFICATION_SENT", "extension notification sent", *notification)
	}
	if len(used) != len(claimed) {
		remaining := make([]claimedFinding, 0, len(claimed)-len(used))
		for _, item := range claimed {
			if _, exists := used[item.finding.DedupKey]; !exists {
				remaining = append(remaining, item)
			}
		}
		if err := engine.failClaims(ctx, request.Runtime.State, remaining, request.Now.Add(policy.RetryInterval), fmt.Errorf("extension formatter omitted claimed findings")); err != nil {
			return report, err
		}
		retryAt := request.Now.Add(policy.RetryInterval)
		report.NotificationOutcomes = append(report.NotificationOutcomes, buildNotificationOutcome(ctx, request, request.Runtime.State, remaining, NotificationOutcome{
			RuleKey:           notificationOutcomeRuleKey(remaining),
			GroupKey:          "formatter",
			FindingKeys:       notificationOutcomeFindingKeys(remaining),
			PreparationStatus: "failed",
			DeliveryStatus:    "not_attempted",
			LastError:         "extension formatter omitted claimed findings",
			NextRetryAt:       &retryAt,
		}))
	}
	return report, nil
}

func (engine *Engine) failClaims(ctx context.Context, state StateStore, claims []claimedFinding, retryAt time.Time, reason error) error {
	for _, item := range claims {
		if err := state.MarkNotificationFailed(ctx, item.key, item.claim.ClaimID, retryAt, reason.Error()); err != nil {
			return err
		}
	}
	return nil
}

func buildNotificationOutcome(ctx context.Context, request EvaluationRequest, state StateStore, claims []claimedFinding, outcome NotificationOutcome) NotificationOutcome {
	outcome.ExtensionKey = request.ExtensionKey
	if outcome.RuleKey == "" {
		outcome.RuleKey = notificationOutcomeRuleKey(claims)
	}
	if outcome.ClusterID == 0 && len(claims) > 0 {
		outcome.ClusterID = claims[0].key.ClusterID
	}
	if len(outcome.FindingKeys) == 0 {
		outcome.FindingKeys = notificationOutcomeFindingKeys(claims)
	}
	if outcome.ComparedAt.IsZero() {
		outcome.ComparedAt = request.Now.UTC()
	}
	if outcome.OutcomeAt.IsZero() {
		outcome.OutcomeAt = time.Now().UTC()
	}
	if state != nil && len(claims) > 0 {
		current, found, err := state.Get(ctx, claims[0].key)
		if err != nil {
			if outcome.LastError == "" {
				outcome.LastError = "read notification state for outcome: " + err.Error()
			} else {
				outcome.LastError += "; read notification state for outcome: " + err.Error()
			}
		} else if found {
			outcome.NextRetryAt = current.NextRetryAt
			outcome.LastNotificationAt = current.LastNotificationAt
			outcome.NotificationSequence = current.NotificationSequence
			if outcome.LastError == "" {
				outcome.LastError = current.LastError
			}
		}
	}
	return outcome
}

func notificationOutcomeRuleKey(claims []claimedFinding) string {
	if len(claims) == 0 {
		return ""
	}
	return claims[0].finding.RuleKey
}

func notificationOutcomeFindingKeys(claims []claimedFinding) []string {
	keys := make([]string, 0, len(claims))
	for _, item := range claims {
		keys = append(keys, item.finding.DedupKey)
	}
	return keys
}

func (engine *Engine) log(logger EventLogger, ctx context.Context, code, message string, notification NotificationRequest) {
	if logger == nil {
		return
	}
	logger.Event(ctx, code, message, models.JSONB{
		"extension_key":   notification.ExtensionKey,
		"rule_key":        notification.RuleKey,
		"group_key":       notification.GroupKey,
		"idempotency_key": notification.IdempotencyKey,
		"finding_keys":    notification.FindingKeys,
		"recipients":      notification.Recipients,
		"metadata":        notification.Metadata,
	})
}

func findingStateData(finding Finding) models.JSONB {
	return models.JSONB{
		"extension_key": finding.ExtensionKey,
		"rule_key":      finding.RuleKey,
		"display_id":    finding.DisplayID,
		"state":         finding.State,
		"severity":      finding.Severity,
		"dedup_key":     finding.DedupKey,
		"observed_at":   finding.ObservedAt,
		"evidence":      finding.Evidence,
		"message":       finding.Message,
	}
}

func jsonObject(raw any) models.JSONB {
	switch typed := raw.(type) {
	case models.JSONB:
		return typed
	case map[string]any:
		return models.JSONB(typed)
	default:
		return models.JSONB{}
	}
}

func boolWithDefault(raw any, fallback bool) bool {
	if raw == nil {
		return fallback
	}
	switch typed := raw.(type) {
	case bool:
		return typed
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "1", "true", "yes", "y", "on", "enabled":
			return true
		case "0", "false", "no", "n", "off", "disabled":
			return false
		}
	}
	return fallback
}

func durationSeconds(raw any, fallback any) time.Duration {
	seconds := 0.0
	switch typed := raw.(type) {
	case int:
		seconds = float64(typed)
	case int64:
		seconds = float64(typed)
	case float64:
		seconds = typed
	case string:
		var parsed float64
		if _, err := fmt.Sscanf(strings.TrimSpace(typed), "%f", &parsed); err == nil {
			seconds = parsed
		}
	}
	if seconds <= 0 {
		switch typed := fallback.(type) {
		case int:
			seconds = float64(typed)
		case int64:
			seconds = float64(typed)
		case time.Duration:
			return typed
		}
	}
	if seconds <= 0 {
		return 0
	}
	return time.Duration(seconds * float64(time.Second))
}
