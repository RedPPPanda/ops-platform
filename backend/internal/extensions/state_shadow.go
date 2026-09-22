package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

// StateShadowExtensionKey is deliberately separate from both the active
// extension state and the condition-comparison state. The state shadow keeps a
// virtual notification timestamp so repeated evaluations can be projected
// without claiming or mutating an active notification row.
func StateShadowExtensionKey(extensionKey string) string {
	return strings.TrimSpace(extensionKey) + ".state-shadow"
}

// StateDecisionSnapshot is the state decision at one well-defined evaluation
// phase. It intentionally contains no delivery side effect.
type StateDecisionSnapshot struct {
	PreviousState string     `json:"previous_state"`
	NextState     string     `json:"next_state"`
	ShouldNotify  bool       `json:"should_notify"`
	CooldownUntil *time.Time `json:"cooldown_until,omitempty"`
	DedupKey      string     `json:"dedup_key,omitempty"`
}

// StateShadowPreSendState is the only state snapshot used for equivalence
// mismatches. Both sides describe the state immediately before live delivery.
type StateShadowPreSendState struct {
	Legacy StateDecisionSnapshot `json:"legacy"`
	Shadow StateDecisionSnapshot `json:"shadow"`
}

// StateShadowProjectedPostSendState is diagnostic only. It describes the
// virtual state that the Shadow model would reach if the current notification
// succeeded; it must never be compared with a legacy pre-send state.
type StateShadowProjectedPostSendState struct {
	NextState          string     `json:"next_state"`
	ShouldNotify       bool       `json:"should_notify"`
	CooldownUntil      *time.Time `json:"cooldown_until,omitempty"`
	Armed              bool       `json:"armed"`
	LastNotificationAt *time.Time `json:"last_notification_at,omitempty"`
	TransitionReason   string     `json:"transition_reason"`
}

type StateShadowObjectComparison struct {
	RuleKey                         string                            `json:"rule_key"`
	ObjectType                      string                            `json:"object_type"`
	ObjectIdentity                  ObjectIdentity                    `json:"object_identity"`
	ComparisonPhase                 string                            `json:"comparison_phase"`
	PreSendState                    StateShadowPreSendState           `json:"pre_send_state"`
	ProjectedPostSendState          StateShadowProjectedPostSendState `json:"projected_post_send_state"`
	PreviousState                   string                            `json:"previous_state"`
	ShadowPreviousState             string                            `json:"shadow_previous_state"`
	LegacyNextState                 string                            `json:"legacy_next_state"`
	ShadowNextState                 string                            `json:"shadow_next_state"`
	LegacyShouldNotify              bool                              `json:"legacy_should_notify"`
	ShadowShouldNotify              bool                              `json:"shadow_should_notify"`
	LegacyCooldownUntil             *time.Time                        `json:"legacy_cooldown_until,omitempty"`
	ShadowCooldownUntil             *time.Time                        `json:"shadow_cooldown_until,omitempty"`
	LegacyDedupKey                  string                            `json:"legacy_dedup_key,omitempty"`
	ShadowDedupKey                  string                            `json:"shadow_dedup_key,omitempty"`
	TransitionReason                string                            `json:"transition_reason"`
	Mismatch                        bool                              `json:"mismatch"`
	MismatchCategories              []string                          `json:"mismatch_categories,omitempty"`
	MismatchReasons                 []string                          `json:"mismatch_reasons,omitempty"`
	NotificationEligibilityMismatch bool                              `json:"notification_eligibility_mismatch,omitempty"`
	ComparedAt                      time.Time                         `json:"compared_at"`
	shadowLastNotifyAt              *time.Time
	shadowArmed                     bool
	LegacyStateKey                  StateKey `json:"-"`
}

type StateShadowEvaluationResult struct {
	ExtensionKey    string                        `json:"extension_key"`
	RuleKey         string                        `json:"rule_key"`
	ComparisonPhase string                        `json:"comparison_phase"`
	ComparedAt      time.Time                     `json:"compared_at"`
	EvaluationID    string                        `json:"evaluation_id,omitempty"`
	EvaluatedAt     time.Time                     `json:"evaluated_at,omitempty"`
	SnapshotCutoff  time.Time                     `json:"snapshot_cutoff,omitempty"`
	Objects         []StateShadowObjectComparison `json:"objects,omitempty"`
	Stats           models.JSONB                  `json:"stats,omitempty"`
	Rules           []RuleDefinition              `json:"rules,omitempty"`
}

func (result StateShadowEvaluationResult) Validate() error {
	if strings.TrimSpace(result.ExtensionKey) == "" || strings.TrimSpace(result.RuleKey) == "" {
		return fmt.Errorf("state shadow extension_key and rule_key are required")
	}
	if result.ComparedAt.IsZero() {
		return fmt.Errorf("state shadow compared_at is required")
	}
	if result.ComparisonPhase != "" && normalizeShadowComparisonPhase(result.ComparisonPhase) == "" {
		return fmt.Errorf("unsupported state shadow comparison phase: %s", result.ComparisonPhase)
	}
	seen := map[string]struct{}{}
	for _, comparison := range result.Objects {
		if err := comparison.ObjectIdentity.Validate(); err != nil {
			return err
		}
		if comparison.ObjectType == "" || comparison.ComparedAt.IsZero() {
			return fmt.Errorf("state shadow object identity and compared_at are required")
		}
		if strings.TrimSpace(comparison.RuleKey) == "" && len(result.Rules) > 1 {
			return fmt.Errorf("state shadow rule key is required for %s", comparison.ObjectIdentity.Key)
		}
		comparisonKey := shadowRuleObjectKey(comparison.RuleKey, comparison.ObjectIdentity.Key)
		if _, exists := seen[comparisonKey]; exists {
			return fmt.Errorf("duplicate state shadow object identity: %s", comparisonKey)
		}
		seen[comparisonKey] = struct{}{}
		if strings.TrimSpace(comparison.PreviousState) == "" || strings.TrimSpace(comparison.LegacyNextState) == "" || strings.TrimSpace(comparison.ShadowNextState) == "" {
			return fmt.Errorf("state shadow states are required for %s", comparison.ObjectIdentity.Key)
		}
		seenCategories := map[string]struct{}{}
		for _, category := range comparison.MismatchCategories {
			if strings.TrimSpace(category) == "" {
				return fmt.Errorf("state shadow mismatch category cannot be empty")
			}
			if _, exists := seenCategories[category]; exists {
				return fmt.Errorf("duplicate state shadow mismatch category: %s", category)
			}
			seenCategories[category] = struct{}{}
		}
	}
	return nil
}

type StateShadowEngine struct{}

func NewStateShadowEngine() *StateShadowEngine { return &StateShadowEngine{} }

// Evaluate compares the current legacy state/claim decision with a virtual
// state machine driven by the common RuleDefinition. It reads active state but
// writes only through PersistStateShadowResult, which uses a separate key
// namespace and never calls ClaimNotification.
func (engine *StateShadowEngine) Evaluate(ctx context.Context, request EvaluationRequest, condition ShadowEvaluationResult) (StateShadowEvaluationResult, error) {
	if engine == nil {
		return StateShadowEvaluationResult{}, fmt.Errorf("state shadow engine is required")
	}
	if err := request.Validate(); err != nil {
		return StateShadowEvaluationResult{}, err
	}
	if request.Runtime.State == nil {
		return StateShadowEvaluationResult{}, fmt.Errorf("state shadow state store is required")
	}
	if err := condition.Validate(); err != nil {
		return StateShadowEvaluationResult{}, err
	}
	if err := condition.Rule.Validate(); err != nil {
		return StateShadowEvaluationResult{}, err
	}
	ruleDefinitions := append([]RuleDefinition(nil), condition.Rules...)
	if len(ruleDefinitions) == 0 {
		ruleDefinitions = []RuleDefinition{condition.Rule}
	}
	rulesByKey := make(map[string]RuleDefinition, len(ruleDefinitions))
	for _, rule := range ruleDefinitions {
		if err := rule.Validate(); err != nil {
			return StateShadowEvaluationResult{}, err
		}
		rulesByKey[rule.Key] = rule
	}

	result := StateShadowEvaluationResult{
		ExtensionKey:    request.ExtensionKey,
		RuleKey:         condition.RuleKey,
		ComparisonPhase: normalizedShadowResultPhase(condition.ComparisonPhase),
		ComparedAt:      request.Now.UTC(),
		EvaluationID:    request.Snapshot.ID,
		EvaluatedAt:     request.Snapshot.EvaluatedAt.UTC(),
		SnapshotCutoff:  request.Snapshot.SnapshotCutoff.UTC(),
		Stats: models.JSONB{
			"objects":    0,
			"mismatches": 0,
		},
		Rules: ruleDefinitions,
	}
	objects, scanStats, err := stateShadowObjects(ctx, request, condition)
	if err != nil {
		return result, err
	}
	for key, value := range scanStats {
		result.Stats[key] = value
	}
	categoryCounts := map[string]int{}
	for _, object := range objects {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		ruleKey := object.RuleKey
		if strings.TrimSpace(ruleKey) == "" {
			ruleKey = condition.RuleKey
		}
		rule, exists := rulesByKey[ruleKey]
		if !exists {
			rule = condition.Rule
		}
		cooldown := time.Duration(rule.CooldownSeconds) * time.Second
		if cooldown <= 0 {
			cooldown = NotificationPolicyFromConfig(request.Config).Cooldown
		}
		activeState, activeFound, err := activeStateForFinding(ctx, request.Runtime.State, object.LegacyFinding)
		if err != nil {
			return result, err
		}
		shadowKey, err := shadowStateKey(object, rule.Key, request.ExtensionKey)
		if err != nil {
			return result, err
		}
		shadowState, shadowFound, err := request.Runtime.State.Get(ctx, shadowKey)
		if err != nil {
			return result, err
		}

		previousState := stateName(activeState, activeFound, "inactive")
		legacyNextState := strings.TrimSpace(object.LegacyState)
		if legacyNextState == "" {
			legacyNextState = stateNameForCondition(object.LegacyResult, rule)
		}
		legacyCooldownUntil := cooldownUntil(activeState.LastNotificationAt, cooldown)
		legacyShouldNotify := legacyNotificationAllowed(object, activeState, activeFound, request.Now, cooldown)

		// Pre-send comparison deliberately uses the active legacy state as the
		// common state boundary. The persisted shadow state may contain a
		// projected-success timestamp from an earlier cycle; using that value for
		// this comparison would compare legacy pre-send with shadow post-send.
		preSendLastNotifyAt, preSendArmed := shadowLifecycleSeed(StateRecord{}, false, activeState, activeFound, rule)
		preSendNextState, preSendShouldNotify, preSendTransitionReason := evaluateShadowPreSendLifecycle(
			object.RuleResult, rule, request.Now, cooldown, preSendLastNotifyAt, preSendArmed,
		)
		if preSendShouldNotify && activeFound {
			if object.LegacyFinding != nil && object.LegacyFinding.Notify != nil && !*object.LegacyFinding.Notify {
				preSendShouldNotify = false
				preSendTransitionReason = "legacy_notification_policy"
			} else if activeState.PendingClaimID != "" && activeState.PendingClaimExpiresAt != nil && activeState.PendingClaimExpiresAt.After(request.Now) {
				preSendShouldNotify = false
				preSendTransitionReason = "pending_claim"
			} else if activeState.NextRetryAt != nil && activeState.NextRetryAt.After(request.Now) {
				preSendShouldNotify = false
				preSendTransitionReason = "retry_interval"
			}
		}
		preSendCooldownUntil := cooldownUntil(preSendLastNotifyAt, cooldown)

		// Keep the independent virtual lifecycle projection for diagnostics. It
		// is never used to create this cycle's equivalence mismatch.
		projectedLastNotifyAt, projectedArmed := shadowLifecycleSeed(shadowState, shadowFound, activeState, activeFound, rule)
		projectedNextState, projectedShouldNotify, projectedArmed, projectedLastNotifyAt, projectedTransitionReason := evaluateShadowLifecycle(
			object.RuleResult, rule, request.Now, cooldown, projectedLastNotifyAt, projectedArmed,
		)
		projectedCooldownUntil := cooldownUntil(projectedLastNotifyAt, cooldown)

		legacyDedupKey := ""
		legacyStateKey := object.LegacyStateKey
		if object.LegacyFinding != nil {
			legacyDedupKey = object.LegacyFinding.DedupKey
			if legacyStateKey.ObjectKey == "" {
				legacyStateKey = StateKey{
					ExtensionKey: object.LegacyFinding.ExtensionKey,
					RuleKey:      object.LegacyFinding.RuleKey,
					ClusterID:    object.LegacyFinding.Identity.ClusterID,
					ObjectType:   object.LegacyFinding.Identity.ObjectType,
					ObjectKey:    object.LegacyFinding.Identity.ObjectKey,
				}
			}
		}
		shadowDedupKey, dedupErr := shadowDedupDimensionKey(object.ObjectIdentity, rule.DedupBy)
		if dedupErr != nil {
			return result, dedupErr
		}
		comparison := StateShadowObjectComparison{
			RuleKey:             ruleKey,
			ObjectType:          object.ObjectType,
			ObjectIdentity:      object.ObjectIdentity,
			ComparisonPhase:     normalizedShadowResultPhase(condition.ComparisonPhase),
			PreviousState:       previousState,
			ShadowPreviousState: previousState,
			LegacyNextState:     legacyNextState,
			ShadowNextState:     preSendNextState,
			LegacyShouldNotify:  legacyShouldNotify,
			ShadowShouldNotify:  preSendShouldNotify,
			LegacyCooldownUntil: legacyCooldownUntil,
			ShadowCooldownUntil: preSendCooldownUntil,
			LegacyDedupKey:      legacyDedupKey,
			LegacyStateKey:      legacyStateKey,
			ShadowDedupKey:      shadowDedupKey,
			PreSendState: StateShadowPreSendState{
				Legacy: StateDecisionSnapshot{
					PreviousState: previousState, NextState: legacyNextState,
					ShouldNotify: legacyShouldNotify, CooldownUntil: legacyCooldownUntil,
					DedupKey: legacyDedupKey,
				},
				Shadow: StateDecisionSnapshot{
					PreviousState: previousState, NextState: preSendNextState,
					ShouldNotify: preSendShouldNotify, CooldownUntil: preSendCooldownUntil,
					DedupKey: shadowDedupKey,
				},
			},
			ProjectedPostSendState: StateShadowProjectedPostSendState{
				NextState:          projectedNextState,
				ShouldNotify:       projectedShouldNotify,
				CooldownUntil:      projectedCooldownUntil,
				Armed:              projectedArmed,
				LastNotificationAt: projectedLastNotifyAt,
				TransitionReason:   projectedTransitionReason,
			},
			TransitionReason:   fmt.Sprintf("legacy=%s;shadow_pre_send=%s;shadow_projected_post_send=%s", legacyTransitionReason(object, legacyShouldNotify), preSendTransitionReason, projectedTransitionReason),
			ComparedAt:         request.Now.UTC(),
			shadowLastNotifyAt: projectedLastNotifyAt,
			shadowArmed:        projectedArmed,
		}
		if !stateTransitionEquivalent(legacyNextState, preSendNextState, rule, legacyShouldNotify, preSendShouldNotify, legacyCooldownUntil, preSendCooldownUntil) {
			addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchStateTransition)
			comparison.MismatchReasons = append(comparison.MismatchReasons, fmt.Sprintf("pre_send_state_diff:legacy=%s shadow=%s", legacyNextState, preSendNextState))
		}
		if legacyShouldNotify != preSendShouldNotify {
			// Notification eligibility is intentionally not a State mismatch. The
			// Notification Shadow compares this same pre-send decision against the
			// legacy plan; cutover safety must not alter the State lifecycle merely
			// because historical delivery provenance is uncertain.
			comparison.NotificationEligibilityMismatch = true
			comparison.MismatchReasons = append(comparison.MismatchReasons, fmt.Sprintf("pre_send_notification_eligibility_diff:legacy=%t shadow=%t", legacyShouldNotify, preSendShouldNotify))
		}
		if !sameTime(legacyCooldownUntil, preSendCooldownUntil) {
			addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchCooldown)
			comparison.MismatchReasons = append(comparison.MismatchReasons, "pre_send_cooldown_until_diff")
		}
		if object.LegacyObjectIdentity.Key != "" && object.RuleResult && object.LegacyResult {
			legacyDimensionKey, legacyErr := shadowDedupDimensionKey(object.LegacyObjectIdentity, rule.DedupBy)
			if legacyErr != nil {
				return result, legacyErr
			}
			if legacyDimensionKey != shadowDedupKey {
				addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchDedup)
				comparison.MismatchReasons = append(comparison.MismatchReasons, "dedup_dimension_diff")
			}
		}
		comparison.Mismatch = len(comparison.MismatchCategories) > 0
		if comparison.Mismatch {
			result.Stats["mismatches"] = result.Stats["mismatches"].(int) + 1
			for _, category := range comparison.MismatchCategories {
				categoryCounts[category]++
			}
		}
		result.Objects = append(result.Objects, comparison)
	}
	result.Stats["objects"] = len(result.Objects)
	if len(categoryCounts) > 0 {
		result.Stats["mismatch_categories"] = categoryCounts
	}
	if err := result.Validate(); err != nil {
		return StateShadowEvaluationResult{}, err
	}
	return result, nil
}

// stateShadowObjects adds previously observed OOM objects that are absent from
// this complete risk result. Providers with a Recovery condition already emit
// a below-threshold observation, so disappearance recovery is only inferred
// for rules without Recovery (currently OOM). When the Provider reports a
// partial/stale/incomplete result, absence is deliberately not interpreted as
// recovery.
func stateShadowObjects(ctx context.Context, request EvaluationRequest, condition ShadowEvaluationResult) ([]ShadowObjectComparison, models.JSONB, error) {
	objects := append([]ShadowObjectComparison(nil), condition.Objects...)
	stats := models.JSONB{}
	if len(condition.Rules) > 1 {
		stats["missing_object_scan"] = "disabled_for_multiple_rule_set"
		return objects, stats, nil
	}
	scanner, ok := request.Runtime.State.(StateScanner)
	if !ok {
		stats["missing_object_scan"] = "unavailable"
		return objects, stats, nil
	}
	if condition.Rule.Recovery != nil {
		stats["missing_object_scan"] = "not_required_for_recovery_rule"
		return objects, stats, nil
	}
	if !shadowDataSetAuthoritative(condition) {
		stats["missing_object_scan"] = "skipped_non_authoritative_data"
		return objects, stats, nil
	}
	records, err := scanner.List(ctx, StateQuery{
		ExtensionKey: StateShadowExtensionKey(request.ExtensionKey),
		RuleKey:      condition.RuleKey,
		ObjectType:   condition.Rule.ObjectType,
	})
	if err != nil {
		return objects, stats, fmt.Errorf("list state shadow objects: %w", err)
	}
	current := make(map[string]struct{}, len(objects))
	for _, object := range objects {
		current[object.ObjectIdentity.Key] = struct{}{}
	}
	added := 0
	for _, record := range records {
		identity, identityErr := persistedShadowIdentity(record)
		if identityErr != nil {
			return objects, stats, identityErr
		}
		if !stateShadowObjectInScope(identity, request.Config) {
			stats["missing_objects_scope_skipped"] = extensionJSONInt(stats["missing_objects_scope_skipped"]) + 1
			continue
		}
		if _, exists := current[identity.Key]; exists {
			continue
		}
		previousShadowState := shadowStateName(record, true, "inactive")
		if previousShadowState == "resolved" {
			continue
		}
		legacyKey, keyErr := persistedLegacyStateKey(record, request.ExtensionKey, condition.RuleKey, identity)
		if keyErr != nil {
			return objects, stats, keyErr
		}
		finding := findingFromPersistedState(record, legacyKey, identity)
		object := ShadowObjectComparison{
			ObjectType:           record.Key.ObjectType,
			ObjectIdentity:       identity,
			LegacyObjectIdentity: identity,
			LegacyResult:         false,
			RuleResult:           false,
			LegacyState:          "resolved",
			LegacyEvidence:       jsonObject(record.Data["legacy_evidence"]),
			LegacyQuality:        append([]DataQuality(nil), condition.LegacyQuality...),
			DataQuality:          append([]DataQuality(nil), condition.ObservationQuality...),
			LegacyFinding:        &finding,
			LegacyStateKey:       legacyKey,
			ComparedAt:           request.Now.UTC(),
		}
		objects = append(objects, object)
		current[identity.Key] = struct{}{}
		added++
	}
	stats["missing_object_scan"] = "complete"
	stats["missing_objects_added"] = added
	sort.Slice(objects, func(i, j int) bool {
		return objects[i].ObjectIdentity.Key < objects[j].ObjectIdentity.Key
	})
	return objects, stats, nil
}

func stateShadowObjectInScope(identity ObjectIdentity, config models.JSONB) bool {
	source := jsonObject(config["source"])
	rawCodes := source["cluster_codes"]
	codes := make(map[string]struct{})
	appendCode := func(raw any) {
		code := strings.TrimSpace(fmt.Sprint(raw))
		if code != "" && code != "<nil>" {
			codes[code] = struct{}{}
		}
	}
	switch typed := rawCodes.(type) {
	case []string:
		for _, code := range typed {
			appendCode(code)
		}
	case []any:
		for _, code := range typed {
			appendCode(code)
		}
	}
	if len(codes) == 0 {
		return true
	}
	clusterCode := strings.TrimSpace(fmt.Sprint(identity.Fields["cluster_code"]))
	if clusterCode == "" || clusterCode == "<nil>" {
		return false
	}
	_, ok := codes[clusterCode]
	return ok
}

func extensionJSONInt(raw any) int {
	switch value := raw.(type) {
	case int:
		return value
	case int64:
		return int(value)
	case float64:
		return int(value)
	default:
		return 0
	}
}

func shadowDataSetAuthoritative(condition ShadowEvaluationResult) bool {
	qualities := append([]DataQuality(nil), condition.LegacyQuality...)
	qualities = append(qualities, condition.ObservationQuality...)
	for _, quality := range qualities {
		status := strings.ToLower(strings.TrimSpace(quality.Status))
		if status != "" && status != DataQualityOK {
			return false
		}
	}
	return true
}

func persistedShadowIdentity(record StateRecord) (ObjectIdentity, error) {
	identity := ObjectIdentity{}
	if raw := record.Data["object_identity"]; raw != nil {
		payload, err := json.Marshal(raw)
		if err != nil {
			return ObjectIdentity{}, fmt.Errorf("marshal persisted shadow identity %s: %w", record.Key.ObjectKey, err)
		}
		if err := json.Unmarshal(payload, &identity); err != nil {
			return ObjectIdentity{}, fmt.Errorf("decode persisted shadow identity %s: %w", record.Key.ObjectKey, err)
		}
	}
	if strings.TrimSpace(identity.Key) == "" {
		identity.Key = record.Key.ObjectKey
	}
	if identity.Fields == nil {
		identity.Fields = models.JSONB{}
	}
	if _, exists := identity.Fields["cluster_id"]; !exists {
		identity.Fields["cluster_id"] = record.Key.ClusterID
	}
	if err := identity.Validate(); err != nil {
		return ObjectIdentity{}, fmt.Errorf("persisted shadow identity %s: %w", record.Key.ObjectKey, err)
	}
	return identity, nil
}

func persistedLegacyStateKey(record StateRecord, extensionKey, ruleKey string, identity ObjectIdentity) (StateKey, error) {
	key := StateKey{ExtensionKey: extensionKey, RuleKey: ruleKey, ClusterID: record.Key.ClusterID, ObjectType: record.Key.ObjectType, ObjectKey: identity.Key}
	if raw := record.Data["legacy_state_key"]; raw != nil {
		payload, err := json.Marshal(raw)
		if err != nil {
			return StateKey{}, fmt.Errorf("marshal persisted legacy state key %s: %w", identity.Key, err)
		}
		var decoded struct {
			ExtensionKey string `json:"extension_key"`
			RuleKey      string `json:"rule_key"`
			ClusterID    uint   `json:"cluster_id"`
			ObjectType   string `json:"object_type"`
			ObjectKey    string `json:"object_key"`
		}
		if err := json.Unmarshal(payload, &decoded); err != nil {
			return StateKey{}, fmt.Errorf("decode persisted legacy state key %s: %w", identity.Key, err)
		}
		if decoded.ExtensionKey != "" {
			key.ExtensionKey = decoded.ExtensionKey
		}
		if decoded.RuleKey != "" {
			key.RuleKey = decoded.RuleKey
		}
		if decoded.ClusterID != 0 {
			key.ClusterID = decoded.ClusterID
		}
		if decoded.ObjectType != "" {
			key.ObjectType = decoded.ObjectType
		}
		if decoded.ObjectKey != "" {
			key.ObjectKey = decoded.ObjectKey
		}
	}
	if err := key.Validate(); err != nil {
		return StateKey{}, fmt.Errorf("persisted legacy state key %s: %w", identity.Key, err)
	}
	return key, nil
}

func findingFromPersistedState(record StateRecord, key StateKey, identity ObjectIdentity) Finding {
	observedAt := time.Now().UTC()
	if record.LastObservedAt != nil && !record.LastObservedAt.IsZero() {
		observedAt = record.LastObservedAt.UTC()
	}
	dedupKey := strings.TrimSpace(fmt.Sprint(record.Data["legacy_dedup_key"]))
	if dedupKey == "" || dedupKey == "<nil>" {
		dedupKey = "shadow-resolved:" + identity.Key
	}
	return Finding{
		ExtensionKey: key.ExtensionKey,
		RuleKey:      key.RuleKey,
		Identity: FindingIdentity{
			ClusterID: key.ClusterID, ObjectType: key.ObjectType, ObjectKey: key.ObjectKey,
		},
		State: "resolved", DedupKey: dedupKey, ObservedAt: observedAt,
		Evidence: jsonObject(record.Data["legacy_evidence"]),
	}
}

// The current OOM implementation exposes a firing Finding on every risk
// sample and lets the active notification claim enforce its 12-hour cooldown.
// The common state model represents the same interval explicitly as cooldown.
// Treat that pair as equivalent when the notification decision and cooldown
// boundary are equal; the concrete states remain persisted for diagnostics.
func stateTransitionEquivalent(legacyNext, shadowNext string, rule RuleDefinition, _ bool, _ bool, legacyCooldown, shadowCooldown *time.Time) bool {
	if legacyNext == shadowNext {
		return true
	}
	if legacyNext == "firing" && shadowNext == "cooldown" && sameTime(legacyCooldown, shadowCooldown) {
		return true
	}
	// Legacy AlertEvent remains in firing while the common recovery-aware
	// projection represents the same continuously matched, already-notified
	// interval as active. Notification eligibility is compared separately from
	// the State lifecycle and must not turn a firing/active identity match into
	// a STATE_TRANSITION_MISMATCH.
	if rule.Recovery != nil && ((legacyNext == "firing" && shadowNext == "active") || (legacyNext == "active" && shadowNext == "firing")) && sameTime(legacyCooldown, shadowCooldown) {
		return true
	}
	return false
}

func activeStateForFinding(ctx context.Context, state StateStore, finding *Finding) (StateRecord, bool, error) {
	if finding == nil {
		return StateRecord{}, false, nil
	}
	key := StateKey{
		ExtensionKey: finding.ExtensionKey,
		RuleKey:      finding.RuleKey,
		ClusterID:    finding.Identity.ClusterID,
		ObjectType:   finding.Identity.ObjectType,
		ObjectKey:    finding.Identity.ObjectKey,
	}
	return state.Get(ctx, key)
}

func shadowStateKey(object ShadowObjectComparison, ruleKey, extensionKey string) (StateKey, error) {
	clusterID, err := shadowClusterID(object.ObjectIdentity.Fields["cluster_id"])
	if err != nil {
		return StateKey{}, fmt.Errorf("shadow state object %s has invalid cluster_id: %w", object.ObjectIdentity.Key, err)
	}
	return StateKey{
		ExtensionKey: StateShadowExtensionKey(extensionKey),
		RuleKey:      ruleKey,
		ClusterID:    clusterID,
		ObjectType:   object.ObjectType,
		ObjectKey:    object.ObjectIdentity.Key,
	}, nil
}

func stateName(state StateRecord, found bool, fallback string) string {
	if !found {
		return fallback
	}
	if value := strings.TrimSpace(fmt.Sprint(state.Data["state"])); value != "" && value != "<nil>" {
		return value
	}
	return fallback
}

func shadowStateName(state StateRecord, found bool, fallback string) string {
	if !found {
		return fallback
	}
	if value := strings.TrimSpace(fmt.Sprint(state.Data["shadow_next_state"])); value != "" && value != "<nil>" {
		return value
	}
	if value := strings.TrimSpace(fmt.Sprint(state.Data["state"])); value != "" && value != "<nil>" {
		return value
	}
	return fallback
}

func legacyNotificationAllowed(object ShadowObjectComparison, state StateRecord, found bool, now time.Time, cooldown time.Duration) bool {
	if !object.LegacyResult || object.LegacyFinding == nil {
		return false
	}
	if object.LegacyFinding.Notify != nil && !*object.LegacyFinding.Notify {
		return false
	}
	if found {
		if state.PendingClaimID != "" && state.PendingClaimExpiresAt != nil && state.PendingClaimExpiresAt.After(now) {
			return false
		}
		if state.NextRetryAt != nil && state.NextRetryAt.After(now) {
			return false
		}
		if until := cooldownUntil(state.LastNotificationAt, cooldown); until != nil && until.After(now) {
			return false
		}
	}
	return true
}

func stateNameForCondition(condition bool, rule RuleDefinition) string {
	if condition {
		return "firing"
	}
	if rule.Recovery != nil {
		return "rearmed"
	}
	return "resolved"
}

func legacyTransitionReason(object ShadowObjectComparison, shouldNotify bool) string {
	if !object.LegacyResult {
		return "condition_not_met"
	}
	if !shouldNotify {
		return "suppressed_by_legacy_state_or_policy"
	}
	return "condition_met"
}

func shadowLifecycleSeed(shadow StateRecord, shadowFound bool, active StateRecord, activeFound bool, rule RuleDefinition) (*time.Time, bool) {
	if shadowFound {
		return shadowTime(shadow.Data["shadow_last_notification_at"]), shadowBool(shadow.Data["shadow_armed"], true)
	}
	last := active.LastNotificationAt
	armed := true
	if rule.Recovery != nil && activeFound {
		armed = stateName(active, true, "inactive") == "rearmed" || last == nil
		if belowAt := shadowBelowThresholdAt(active); belowAt != nil && (last == nil || belowAt.After(last.UTC())) {
			armed = true
		}
		if raw, exists := active.Data["armed"]; exists {
			candidateArmed := shadowBool(raw, armed)
			// A bootstrap row may have been created before notification
			// provenance was separated from State. An active object with no
			// confirmed notification timestamp must remain eligible; armed=false
			// cannot be used as evidence that a notification was delivered.
			if last == nil && !candidateArmed {
				armed = true
			} else {
				armed = candidateArmed
			}
		}
	}
	return last, armed
}

func shadowBelowThresholdAt(state StateRecord) *time.Time {
	if raw, exists := state.Data["last_below_threshold_at"]; exists {
		if parsed := shadowTime(raw); parsed != nil {
			return parsed
		}
	}
	evidence := jsonObject(state.Data["evidence"])
	if raw, exists := evidence["last_below_threshold_at"]; exists {
		return shadowTime(raw)
	}
	return nil
}

func evaluateShadowLifecycle(condition bool, rule RuleDefinition, now time.Time, cooldown time.Duration, lastNotificationAt *time.Time, armed bool) (string, bool, bool, *time.Time, string) {
	if !condition {
		if rule.Recovery != nil {
			return "rearmed", false, true, lastNotificationAt, "condition_not_met_rearm"
		}
		return "resolved", false, true, lastNotificationAt, "condition_not_met"
	}
	if rule.Recovery != nil && !armed {
		return "active", false, armed, lastNotificationAt, "awaiting_rearm"
	}
	if until := cooldownUntil(lastNotificationAt, cooldown); until != nil && until.After(now) {
		return "cooldown", false, armed, lastNotificationAt, "cooldown"
	}
	if cooldown > 0 {
		lastNotificationAt = timePointer(now)
	}
	if rule.Recovery != nil {
		armed = false
	}
	return "firing", true, armed, lastNotificationAt, "condition_met"
}

// evaluateShadowPreSendLifecycle previews the rule decision at the same
// boundary at which the legacy State engine is read, without applying the
// notification-success side effect. In particular, a firing condition does
// not manufacture a new notification timestamp here. That timestamp belongs
// to the delivery outcome and is only part of projectedPostSendState.
func evaluateShadowPreSendLifecycle(condition bool, rule RuleDefinition, now time.Time, cooldown time.Duration, lastNotificationAt *time.Time, armed bool) (string, bool, string) {
	if !condition {
		if rule.Recovery != nil {
			return "rearmed", false, "condition_not_met_rearm"
		}
		return "resolved", false, "condition_not_met"
	}
	if rule.Recovery != nil && !armed {
		return "active", false, "awaiting_rearm"
	}
	if until := cooldownUntil(lastNotificationAt, cooldown); until != nil && until.After(now) {
		return "cooldown", false, "cooldown"
	}
	return "firing", true, "condition_met"
}

func cooldownUntil(last *time.Time, cooldown time.Duration) *time.Time {
	if last == nil || cooldown <= 0 {
		return nil
	}
	return timePointer(last.UTC().Add(cooldown))
}

func sameTime(left, right *time.Time) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return left.UTC().Equal(right.UTC())
}

func shadowTime(raw any) *time.Time {
	switch typed := raw.(type) {
	case time.Time:
		return timePointer(typed)
	case *time.Time:
		if typed != nil {
			return timePointer(*typed)
		}
	case string:
		if parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(typed)); err == nil {
			return timePointer(parsed)
		}
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return timePointer(time.Unix(parsed, 0).UTC())
		}
	}
	return nil
}

func shadowBool(raw any, fallback bool) bool {
	switch typed := raw.(type) {
	case bool:
		return typed
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "true", "1", "yes", "on":
			return true
		case "false", "0", "no", "off":
			return false
		}
	}
	return fallback
}

func shadowDedupDimensionKey(identity ObjectIdentity, fields []string) (string, error) {
	if len(fields) == 0 {
		return identity.Key, nil
	}
	type fieldValue struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	}
	values := make([]fieldValue, 0, len(fields))
	for _, field := range fields {
		raw, ok := identity.Fields[field]
		if !ok || raw == nil {
			return "", fmt.Errorf("object %s dedup field %s is missing", identity.Key, field)
		}
		value, err := canonicalIdentityValue(raw)
		if err != nil {
			return "", fmt.Errorf("object %s dedup field %s: %w", identity.Key, field, err)
		}
		values = append(values, fieldValue{Name: field, Value: value})
	}
	payload, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	return StableObjectKey(string(payload)), nil
}

// PersistStateShadowResult stores only the virtual state snapshot. It never
// calls ClaimNotification or any notification sender.
func PersistStateShadowResult(ctx context.Context, state StateStore, result StateShadowEvaluationResult) error {
	if state == nil {
		return fmt.Errorf("state shadow state store is required")
	}
	if err := result.Validate(); err != nil {
		return err
	}
	for _, comparison := range result.Objects {
		clusterID, err := shadowClusterID(comparison.ObjectIdentity.Fields["cluster_id"])
		if err != nil {
			return fmt.Errorf("state shadow object %s has invalid cluster_id: %w", comparison.ObjectIdentity.Key, err)
		}
		data := models.JSONB{
			"shadow":                      true,
			"state_shadow":                true,
			"extension_key":               result.ExtensionKey,
			"rule_key":                    firstNonEmptyShadowRuleKey(comparison.RuleKey, result.RuleKey),
			"result_rule_key":             result.RuleKey,
			"comparison_phase":            normalizedShadowResultPhase(result.ComparisonPhase),
			"object_identity":             comparison.ObjectIdentity,
			"pre_send_state":              comparison.PreSendState,
			"projected_post_send_state":   comparison.ProjectedPostSendState,
			"previous_state":              comparison.PreviousState,
			"shadow_previous_state":       comparison.ShadowPreviousState,
			"legacy_next_state":           comparison.LegacyNextState,
			"shadow_next_state":           comparison.ShadowNextState,
			"legacy_should_notify":        comparison.LegacyShouldNotify,
			"shadow_should_notify":        comparison.ShadowShouldNotify,
			"legacy_cooldown_until":       comparison.LegacyCooldownUntil,
			"shadow_cooldown_until":       comparison.ShadowCooldownUntil,
			"legacy_dedup_key":            comparison.LegacyDedupKey,
			"legacy_state_key":            stateKeyJSON(comparison.LegacyStateKey),
			"shadow_dedup_key":            comparison.ShadowDedupKey,
			"transition_reason":           comparison.TransitionReason,
			"mismatch":                    comparison.Mismatch,
			"mismatch_categories":         comparison.MismatchCategories,
			"mismatch_reasons":            comparison.MismatchReasons,
			"compared_at":                 comparison.ComparedAt.UTC(),
			"evaluation_id":               result.EvaluationID,
			"evaluated_at":                result.EvaluatedAt.UTC(),
			"snapshot_cutoff":             result.SnapshotCutoff.UTC(),
			"shadow_armed":                comparison.shadowArmed,
			"shadow_last_notification_at": comparison.shadowLastNotifyAt,
			"state":                       comparison.ShadowNextState,
		}
		key := StateKey{
			ExtensionKey: StateShadowExtensionKey(result.ExtensionKey),
			RuleKey:      firstNonEmptyShadowRuleKey(comparison.RuleKey, result.RuleKey),
			ClusterID:    clusterID,
			ObjectType:   comparison.ObjectType,
			ObjectKey:    comparison.ObjectIdentity.Key,
		}
		if err := state.Observe(ctx, key, StateObservation{ObservedAt: timePointer(result.ComparedAt), Data: data}); err != nil {
			return err
		}
	}
	return nil
}

func stateKeyJSON(key StateKey) models.JSONB {
	if key.ObjectKey == "" {
		return models.JSONB{}
	}
	return models.JSONB{
		"extension_key": key.ExtensionKey,
		"rule_key":      key.RuleKey,
		"cluster_id":    key.ClusterID,
		"object_type":   key.ObjectType,
		"object_key":    key.ObjectKey,
	}
}
