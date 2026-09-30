package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

// RuleDefinitionProvider maps an existing provider configuration to the
// common rule model. It is a migration bridge; the frontend does not need to
// know or render this provider-side mapping.
type RuleDefinitionProvider interface {
	BuildRuleDefinition(models.JSONB) (RuleDefinition, error)
}

// RuleDefinitionsProvider is the minimal migration bridge for an extension
// whose existing policy contains several independent rules. It does not add
// a general boolean DSL: each returned definition is still evaluated by the
// same flat public Rule Engine.
type RuleDefinitionsProvider interface {
	BuildRuleDefinitions(models.JSONB) ([]RuleDefinition, error)
}

// ShadowProvider supplies the provider-specific parts needed to compare an
// existing finding path with the common Observation/Rule path. It never
// participates in notification delivery.
type ShadowProvider interface {
	ObservationSource
	RuleDefinitionProvider
	ShadowObjectIdentity(Finding) (ObjectIdentity, error)
	ShadowLegacyResult(Finding, RuleDefinition) (bool, models.JSONB, error)
}

// PureLegacyShadowProvider is an optional compatibility hook for providers
// whose historical evaluator normally reads persisted findings/events.  A
// shadow comparison must be able to calculate that side from the same current
// observations without writing legacy state, events, cooldowns, or
// notifications.  Providers that do not implement this interface retain the
// existing read-only persisted-finding comparison.
type PureLegacyShadowProvider interface {
	EvaluateLegacyFromObservations(context.Context, EvaluationRequest, ObservationResult, []RuleDefinition, EvaluationResult) (EvaluationResult, error)
}

const (
	// ShadowComparisonPhasePreSend is the only phase that can contribute to a
	// Rule/State/Notification equivalence gate. It is captured before the live
	// legacy notification engine claims or sends anything.
	ShadowComparisonPhasePreSend = "pre_send"
	// ShadowComparisonPhaseLegacyMixed identifies historical records written
	// before the pre-send/projected split existed. They remain visible for
	// diagnostics and cannot be treated as a clean pre-send baseline.
	ShadowComparisonPhaseLegacyMixed = "legacy_mixed"
)

func normalizeShadowComparisonPhase(phase string) string {
	switch strings.ToLower(strings.TrimSpace(phase)) {
	case ShadowComparisonPhasePreSend:
		return ShadowComparisonPhasePreSend
	case ShadowComparisonPhaseLegacyMixed:
		return ShadowComparisonPhaseLegacyMixed
	default:
		return ""
	}
}

func normalizedShadowResultPhase(phase string) string {
	if normalized := normalizeShadowComparisonPhase(phase); normalized != "" {
		return normalized
	}
	return ShadowComparisonPhasePreSend
}

// Structured mismatch categories are shared by condition, state and
// notification shadow comparisons. Their values are stable for logs,
// persisted diagnostics, and later dashboards.
const (
	ShadowMismatchRuleResult      = "RULE_RESULT_MISMATCH"
	ShadowMismatchObjectSet       = "OBJECT_SET_MISMATCH"
	ShadowMismatchStateTransition = "STATE_TRANSITION_MISMATCH"
	ShadowMismatchCooldown        = "COOLDOWN_MISMATCH"
	ShadowMismatchDedup           = "DEDUP_MISMATCH"
	ShadowMismatchQuotaScope      = "QUOTA_SCOPE_MISMATCH"
	ShadowMismatchGrouping        = "GROUPING_MISMATCH"
	ShadowMismatchRecipient       = "RECIPIENT_MISMATCH"
	ShadowMismatchDataQuality     = "DATA_QUALITY_MISMATCH"
	// Timestamp categories are intentionally semantic. Resource sample time,
	// evaluation snapshot time, state/event time, and delivery time must never
	// be compared as if they were the same clock.
	ShadowMismatchObservationTimestamp  = "OBSERVATION_TIMESTAMP_MISMATCH"
	ShadowMismatchEvaluationSnapshot    = "EVALUATION_SNAPSHOT_MISMATCH"
	ShadowMismatchStateTimestamp        = "STATE_TIMESTAMP_MISMATCH"
	ShadowMismatchNotificationTimestamp = "NOTIFICATION_TIMESTAMP_MISMATCH"
	// TIMESTAMP_MISMATCH is retained for historical rows written before the
	// semantic timestamp categories existed.
	ShadowMismatchTimestamp   = "TIMESTAMP_MISMATCH"
	ShadowMismatchTemplate    = "TEMPLATE_MISMATCH"
	ShadowMismatchSuppression = "SUPPRESSION_MISMATCH"
)

// ShadowMismatchTypes is the stable category order used by persisted
// validation summaries and the diagnostics API. The template/suppression
// categories are included because notification shadow already reports them;
// callers that only need the activity cutover gate can use the gate list.
var ShadowMismatchTypes = []string{
	ShadowMismatchRuleResult,
	ShadowMismatchObjectSet,
	ShadowMismatchStateTransition,
	ShadowMismatchCooldown,
	ShadowMismatchDedup,
	ShadowMismatchQuotaScope,
	ShadowMismatchGrouping,
	ShadowMismatchRecipient,
	ShadowMismatchDataQuality,
	ShadowMismatchObservationTimestamp,
	ShadowMismatchEvaluationSnapshot,
	ShadowMismatchStateTimestamp,
	ShadowMismatchNotificationTimestamp,
	ShadowMismatchTimestamp,
	ShadowMismatchTemplate,
	ShadowMismatchSuppression,
}

// The first group is the strict equivalence gate for a future cutover. The
// second group describes differences in input quality or time semantics; it
// must remain visible, but is not the same kind of business-logic mismatch.
var ShadowHardMismatchTypes = []string{
	ShadowMismatchRuleResult,
	ShadowMismatchObjectSet,
	ShadowMismatchStateTransition,
	ShadowMismatchCooldown,
	ShadowMismatchDedup,
	ShadowMismatchGrouping,
	ShadowMismatchRecipient,
}

var ShadowQualityMismatchTypes = []string{
	ShadowMismatchDataQuality,
	ShadowMismatchObservationTimestamp,
	ShadowMismatchEvaluationSnapshot,
	ShadowMismatchStateTimestamp,
	ShadowMismatchNotificationTimestamp,
	ShadowMismatchTimestamp,
}

var ShadowOtherMismatchTypes = []string{
	ShadowMismatchTemplate,
	ShadowMismatchSuppression,
}

const (
	ShadowMismatchClassHardLogic = "hard_logic"
	ShadowMismatchClassQuality   = "runtime_quality"
	ShadowMismatchClassOther     = "other"
)

// ShadowMismatchClass keeps the persisted/API classification in one place.
// Unknown categories remain visible as "other" instead of being silently
// treated as a cutover-safe hard-equivalence result.
func ShadowMismatchClass(category string) string {
	category = strings.TrimSpace(category)
	for _, known := range ShadowHardMismatchTypes {
		if category == known {
			return ShadowMismatchClassHardLogic
		}
	}
	for _, known := range ShadowQualityMismatchTypes {
		if category == known {
			return ShadowMismatchClassQuality
		}
	}
	return ShadowMismatchClassOther
}

type ShadowErrorSide string

const (
	ShadowErrorLegacy ShadowErrorSide = "legacy"
	ShadowErrorShadow ShadowErrorSide = "shadow"
)

// ShadowEvaluationError keeps a failed comparison attributable to the side
// that failed. This is diagnostics metadata only; a shadow error must still
// fall back to the existing live evaluation path.
type ShadowEvaluationError struct {
	Side ShadowErrorSide
	Err  error
}

func (err *ShadowEvaluationError) Error() string {
	if err == nil || err.Err == nil {
		return "shadow evaluation failed"
	}
	return err.Err.Error()
}

func (err *ShadowEvaluationError) Unwrap() error {
	if err == nil {
		return nil
	}
	return err.Err
}

type ShadowObjectComparison struct {
	RuleKey              string         `json:"rule_key"`
	ObjectType           string         `json:"object_type"`
	ObjectIdentity       ObjectIdentity `json:"object_identity"`
	LegacyObjectIdentity ObjectIdentity `json:"legacy_object_identity,omitempty"`
	LegacyResult         bool           `json:"legacy_result"`
	RuleResult           bool           `json:"rule_result"`
	LegacyState          string         `json:"legacy_state,omitempty"`
	LegacyEvidence       models.JSONB   `json:"legacy_evidence,omitempty"`
	LegacyQuality        []DataQuality  `json:"legacy_quality,omitempty"`
	EvaluationQuality    []DataQuality  `json:"evaluation_quality,omitempty"`
	RuleObservations     []Observation  `json:"rule_observations,omitempty"`
	LegacyObservedAt     *time.Time     `json:"legacy_observed_at,omitempty"`
	RuleSourceTimestamp  *time.Time     `json:"rule_source_timestamp,omitempty"`
	RuleObservedAt       *time.Time     `json:"rule_observed_at,omitempty"`
	DataQuality          []DataQuality  `json:"data_quality,omitempty"`
	Mismatch             bool           `json:"mismatch"`
	MismatchCategories   []string       `json:"mismatch_categories,omitempty"`
	MismatchReasons      []string       `json:"mismatch_reasons,omitempty"`
	ComparedAt           time.Time      `json:"compared_at"`
	LegacyFinding        *Finding       `json:"-"`
	LegacyStateKey       StateKey       `json:"-"`
}

type ShadowEvaluationResult struct {
	ExtensionKey       string                   `json:"extension_key"`
	RuleKey            string                   `json:"rule_key"`
	ComparisonPhase    string                   `json:"comparison_phase"`
	ComparedAt         time.Time                `json:"compared_at"`
	EvaluationID       string                   `json:"evaluation_id,omitempty"`
	EvaluatedAt        time.Time                `json:"evaluated_at,omitempty"`
	SnapshotCutoff     time.Time                `json:"snapshot_cutoff,omitempty"`
	Objects            []ShadowObjectComparison `json:"objects,omitempty"`
	Supplements        []ShadowSupplementResult `json:"supplements,omitempty"`
	ClusterStats       []ShadowClusterStats     `json:"cluster_stats,omitempty"`
	LegacyQuality      []DataQuality            `json:"legacy_quality,omitempty"`
	ObservationQuality []DataQuality            `json:"observation_quality,omitempty"`
	Stats              models.JSONB             `json:"stats,omitempty"`
	LegacyResult       EvaluationResult         `json:"-"`
	RuleResult         RuleEvaluationResult     `json:"-"`
	Rule               RuleDefinition           `json:"-"`
	Rules              []RuleDefinition         `json:"rules,omitempty"`
	RuleResults        []RuleEvaluationResult   `json:"rule_results,omitempty"`
}

// ShadowClusterStats is one evaluation's contribution to the durable
// validation rollup. ClusterID=0 means the provider could not attribute the
// evaluation to a concrete cluster; it is intentionally retained instead of
// silently dropping the sample.
type ShadowClusterStats struct {
	ClusterID               uint             `json:"cluster_id"`
	EvaluationCount         int64            `json:"evaluation_count"`
	ObjectCount             int64            `json:"object_count"`
	CandidateObjectCount    int64            `json:"candidate_object_count"`
	EvaluatedObjectCount    int64            `json:"evaluated_object_count"`
	NotEvaluableObjectCount int64            `json:"not_evaluable_object_count"`
	MatchedObjectCount      int64            `json:"matched_object_count"`
	FiringObjectCount       int64            `json:"firing_object_count"`
	RuleMatchCount          int64            `json:"rule_match_count"`
	MismatchCounts          map[string]int64 `json:"mismatch_counts,omitempty"`
	HardMismatchCounts      map[string]int64 `json:"hard_mismatch_counts,omitempty"`
	QualityMismatchCounts   map[string]int64 `json:"quality_mismatch_counts,omitempty"`
	OtherMismatchCounts     map[string]int64 `json:"other_mismatch_counts,omitempty"`
	PartialDataCount        int64            `json:"partial_data_count"`
	ObjectPartialDataCount  int64            `json:"object_partial_data_count"`
	ClusterDegradedCount    int64            `json:"cluster_degraded_count"`
	ClusterFatalDataCount   int64            `json:"cluster_fatal_data_count"`
	QueryFailureCount       int64            `json:"query_failure_count"`
	ObjectQueryFailureCount int64            `json:"object_query_failure_count"`
	ClusterFatalQueryCount  int64            `json:"cluster_fatal_query_count"`
	ShadowErrorCount        int64            `json:"shadow_error_count"`
	LegacyErrorCount        int64            `json:"legacy_error_count"`
}

// HasFatalQuality reports whether the cluster has a source-wide quality or
// query failure. Rows written before the scoped-quality fields existed remain
// conservative: a partial/query count without an object-scoped count cannot
// be proven safe and therefore remains fatal.
func (stats ShadowClusterStats) HasFatalQuality() bool {
	if stats.ClusterFatalDataCount > 0 || stats.ClusterFatalQueryCount > 0 {
		return true
	}
	if stats.PartialDataCount > 0 && stats.ObjectPartialDataCount == 0 && stats.ClusterDegradedCount == 0 {
		return true
	}
	if stats.QueryFailureCount > 0 && stats.ObjectQueryFailureCount == 0 {
		return true
	}
	return false
}

func (result ShadowEvaluationResult) Validate() error {
	if strings.TrimSpace(result.ExtensionKey) == "" || strings.TrimSpace(result.RuleKey) == "" {
		return fmt.Errorf("shadow result extension_key and rule_key are required")
	}
	if result.ComparedAt.IsZero() {
		return fmt.Errorf("shadow result compared_at is required")
	}
	if result.ComparisonPhase != "" && normalizeShadowComparisonPhase(result.ComparisonPhase) == "" {
		return fmt.Errorf("unsupported shadow comparison phase: %s", result.ComparisonPhase)
	}
	seen := map[string]struct{}{}
	for _, comparison := range result.Objects {
		if err := comparison.ObjectIdentity.Validate(); err != nil {
			return err
		}
		if comparison.LegacyObjectIdentity.Key != "" {
			if err := comparison.LegacyObjectIdentity.Validate(); err != nil {
				return err
			}
		}
		if comparison.ObjectType == "" || comparison.ComparedAt.IsZero() {
			return fmt.Errorf("shadow comparison identity and compared_at are required")
		}
		ruleKey := comparison.RuleKey
		if ruleKey == "" && len(result.Rules) > 1 {
			return fmt.Errorf("shadow comparison rule key is required for %s", comparison.ObjectIdentity.Key)
		}
		comparisonKey := shadowRuleObjectKey(ruleKey, comparison.ObjectIdentity.Key)
		if _, exists := seen[comparisonKey]; exists {
			return fmt.Errorf("duplicate shadow object identity: %s", comparisonKey)
		}
		seen[comparisonKey] = struct{}{}
		for _, observation := range comparison.RuleObservations {
			if err := observation.Validate(); err != nil {
				return err
			}
		}
		for _, quality := range comparison.DataQuality {
			if err := quality.Validate(); err != nil {
				return err
			}
		}
		for _, quality := range comparison.LegacyQuality {
			if err := quality.Validate(); err != nil {
				return err
			}
		}
		for _, quality := range comparison.EvaluationQuality {
			if err := quality.Validate(); err != nil {
				return err
			}
		}
		seenCategories := map[string]struct{}{}
		for _, category := range comparison.MismatchCategories {
			if strings.TrimSpace(category) == "" {
				return fmt.Errorf("shadow mismatch category cannot be empty")
			}
			if _, exists := seenCategories[category]; exists {
				return fmt.Errorf("duplicate shadow mismatch category: %s", category)
			}
			seenCategories[category] = struct{}{}
		}
	}
	for _, quality := range result.LegacyQuality {
		if err := quality.Validate(); err != nil {
			return err
		}
	}
	for _, quality := range result.ObservationQuality {
		if err := quality.Validate(); err != nil {
			return err
		}
	}
	for _, supplement := range result.Supplements {
		if err := supplement.Validate(); err != nil {
			return err
		}
	}
	seenClusters := map[uint]struct{}{}
	for _, cluster := range result.ClusterStats {
		if _, exists := seenClusters[cluster.ClusterID]; exists {
			return fmt.Errorf("duplicate shadow cluster stats: %d", cluster.ClusterID)
		}
		seenClusters[cluster.ClusterID] = struct{}{}
		if cluster.EvaluationCount < 0 || cluster.ObjectCount < 0 || cluster.CandidateObjectCount < 0 || cluster.EvaluatedObjectCount < 0 || cluster.NotEvaluableObjectCount < 0 || cluster.MatchedObjectCount < 0 || cluster.FiringObjectCount < 0 || cluster.RuleMatchCount < 0 || cluster.PartialDataCount < 0 || cluster.ObjectPartialDataCount < 0 || cluster.ClusterDegradedCount < 0 || cluster.ClusterFatalDataCount < 0 || cluster.QueryFailureCount < 0 || cluster.ObjectQueryFailureCount < 0 || cluster.ClusterFatalQueryCount < 0 || cluster.ShadowErrorCount < 0 || cluster.LegacyErrorCount < 0 {
			return fmt.Errorf("shadow cluster stats cannot contain negative counts")
		}
		for _, counts := range []map[string]int64{
			cluster.MismatchCounts,
			cluster.HardMismatchCounts,
			cluster.QualityMismatchCounts,
			cluster.OtherMismatchCounts,
		} {
			for category, count := range counts {
				if strings.TrimSpace(category) == "" || count < 0 {
					return fmt.Errorf("shadow cluster mismatch count is invalid")
				}
			}
		}
		for category, count := range cluster.HardMismatchCounts {
			if ShadowMismatchClass(category) != ShadowMismatchClassHardLogic && count > 0 {
				return fmt.Errorf("shadow cluster hard mismatch category is invalid: %s", category)
			}
		}
		for category, count := range cluster.QualityMismatchCounts {
			if ShadowMismatchClass(category) != ShadowMismatchClassQuality && count > 0 {
				return fmt.Errorf("shadow cluster quality mismatch category is invalid: %s", category)
			}
		}
	}
	return nil
}

type ShadowEngine struct {
	Providers  *ProviderRegistry
	RuleEngine *RuleEngine
}

func NewShadowEngine(providers *ProviderRegistry) *ShadowEngine {
	return &ShadowEngine{Providers: providers, RuleEngine: NewRuleEngine()}
}

// Evaluate executes the existing Provider evaluation and the common rule
// evaluation against one cached data-source result. It does not claim,
// notify, or mutate active finding state. The returned LegacyResult can be
// handed to the normal notification engine so enabling shadow mode does not
// create a second live alert path.
func (engine *ShadowEngine) Evaluate(ctx context.Context, request EvaluationRequest) (ShadowEvaluationResult, error) {
	if engine == nil || engine.Providers == nil {
		return ShadowEvaluationResult{}, fmt.Errorf("shadow provider registry is required")
	}
	request = request.WithSnapshot()
	if err := request.Validate(); err != nil {
		return ShadowEvaluationResult{}, err
	}
	provider, ok := engine.Providers.Get(request.ExtensionKey)
	if !ok {
		return ShadowEvaluationResult{}, fmt.Errorf("extension provider not found: %s", request.ExtensionKey)
	}
	shadowProvider, ok := provider.(ShadowProvider)
	if !ok {
		return ShadowEvaluationResult{}, fmt.Errorf("extension provider does not support shadow evaluation: %s", request.ExtensionKey)
	}
	rules := []RuleDefinition{}
	var err error
	if definitionsProvider, supportsMultiple := provider.(RuleDefinitionsProvider); supportsMultiple {
		rules, err = definitionsProvider.BuildRuleDefinitions(request.Config)
	} else {
		var rule RuleDefinition
		rule, err = shadowProvider.BuildRuleDefinition(request.Config)
		rules = []RuleDefinition{rule}
	}
	if err != nil {
		return ShadowEvaluationResult{}, err
	}
	if len(rules) == 0 {
		return ShadowEvaluationResult{}, fmt.Errorf("shadow provider returned no rule definitions")
	}
	for _, rule := range rules {
		if rule.ExtensionKey != request.ExtensionKey {
			return ShadowEvaluationResult{}, fmt.Errorf("shadow rule extension_key %q does not match request %q", rule.ExtensionKey, request.ExtensionKey)
		}
		if err := rule.Validate(); err != nil {
			return ShadowEvaluationResult{}, err
		}
	}
	primaryRule := rules[0]

	cachedRuntime := cacheShadowRuntime(request.Runtime)
	legacyRequest := request
	legacyRequest.Runtime = cachedRuntime
	legacyResult, err := provider.Evaluate(ctx, legacyRequest)
	if err != nil {
		return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorLegacy, Err: err}
	}
	if err := legacyResult.ValidateFor(request.ExtensionKey); err != nil {
		return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorLegacy, Err: err}
	}
	observationResult, err := shadowProvider.Observe(ctx, ObservationRequest{
		ExtensionKey: request.ExtensionKey,
		Config:       request.Config,
		Scope:        request.Scope,
		Now:          request.Now,
		Snapshot:     request.Snapshot,
		Runtime:      cachedRuntime,
	})
	if err != nil {
		return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorShadow, Err: err}
	}
	if err := observationResult.Validate(); err != nil {
		return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorShadow, Err: err}
	}
	ruleEngine := engine.RuleEngine
	if ruleEngine == nil {
		ruleEngine = NewRuleEngine()
	}
	ruleResults := make([]RuleEvaluationResult, 0, len(rules))
	for _, rule := range rules {
		ruleResult, ruleErr := ruleEngine.Evaluate(ctx, RuleEvaluationRequest{
			Rule:         rule,
			Observations: observationResult.Observations,
			Now:          request.Now,
		})
		if ruleErr != nil {
			return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorShadow, Err: ruleErr}
		}
		ruleResults = append(ruleResults, ruleResult)
	}
	if pureProvider, supportsPureLegacy := provider.(PureLegacyShadowProvider); supportsPureLegacy {
		pureLegacyResult, pureErr := pureProvider.EvaluateLegacyFromObservations(ctx, legacyRequest, observationResult, rules, legacyResult)
		if pureErr != nil {
			return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorLegacy, Err: pureErr}
		}
		if err := pureLegacyResult.ValidateFor(request.ExtensionKey); err != nil {
			return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorLegacy, Err: err}
		}
		legacyResult = pureLegacyResult
	}

	var supplements []ShadowSupplementResult
	if supplementProvider, ok := provider.(ShadowSupplementProvider); ok {
		supplement, supplementErr := supplementProvider.BuildShadowSupplement(ctx, legacyRequest)
		if supplementErr != nil {
			return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorShadow, Err: supplementErr}
		}
		if err := supplement.Validate(); err != nil {
			return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorShadow, Err: err}
		}
		supplements = append(supplements, supplement)
	}

	ruleByKey := make(map[string]RuleDefinition, len(rules))
	for _, rule := range rules {
		ruleByKey[rule.Key] = rule
	}
	legacyByObject := map[string]shadowLegacyObject{}
	for _, finding := range legacyResult.Findings {
		identity, identityErr := shadowProvider.ShadowObjectIdentity(finding)
		if identityErr != nil {
			return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorLegacy, Err: identityErr}
		}
		rule, exists := ruleByKey[finding.RuleKey]
		if !exists {
			continue
		}
		legacyValue, evidence, valueErr := shadowProvider.ShadowLegacyResult(finding, rule)
		if valueErr != nil {
			return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorLegacy, Err: valueErr}
		}
		comparisonKey := shadowRuleObjectKey(rule.Key, identity.Key)
		if _, exists := legacyByObject[comparisonKey]; exists {
			return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorLegacy, Err: fmt.Errorf("duplicate legacy shadow object identity: %s", comparisonKey)}
		}
		observedAt := finding.ObservedAt.UTC()
		legacyByObject[comparisonKey] = shadowLegacyObject{
			ruleKey:  rule.Key,
			identity: identity, result: legacyValue, state: finding.State,
			evidence: evidence, observedAt: &observedAt, finding: finding,
			quality: findingObjectQuality(finding),
		}
	}
	ruleByObject := map[string]RuleMatch{}
	for _, ruleResult := range ruleResults {
		for _, match := range ruleResult.Matches {
			comparisonKey := shadowRuleObjectKey(match.RuleKey, match.ObjectIdentity.Key)
			if _, exists := ruleByObject[comparisonKey]; exists {
				return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorShadow, Err: fmt.Errorf("duplicate rule shadow object identity: %s", comparisonKey)}
			}
			ruleByObject[comparisonKey] = match
		}
	}
	observationsByObject := map[string][]Observation{}
	for _, observation := range observationResult.Observations {
		if strings.TrimSpace(observation.ObjectType) == "" {
			continue
		}
		observationsByObject[observation.ObjectIdentity.Key] = append(observationsByObject[observation.ObjectIdentity.Key], observation)
	}

	keys := make([]string, 0, len(legacyByObject)+len(ruleByObject))
	seenKeys := map[string]struct{}{}
	for key := range legacyByObject {
		seenKeys[key] = struct{}{}
		keys = append(keys, key)
	}
	for key := range ruleByObject {
		if _, exists := seenKeys[key]; !exists {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)

	result := ShadowEvaluationResult{
		ExtensionKey:       request.ExtensionKey,
		RuleKey:            shadowResultRuleKey(request.ExtensionKey, rules),
		ComparisonPhase:    ShadowComparisonPhasePreSend,
		ComparedAt:         request.Now.UTC(),
		EvaluationID:       request.Snapshot.ID,
		EvaluatedAt:        request.Snapshot.EvaluatedAt.UTC(),
		SnapshotCutoff:     request.Snapshot.SnapshotCutoff.UTC(),
		LegacyQuality:      legacyResult.Quality,
		ObservationQuality: observationResult.Quality,
		Stats: models.JSONB{
			"legacy_findings":            len(legacyResult.Findings),
			"observations":               len(observationResult.Observations),
			"rule_matches":               shadowRuleMatchCount(ruleResults),
			"objects":                    len(keys),
			"candidate_object_count":     0,
			"evaluated_object_count":     0,
			"not_evaluable_object_count": 0,
			"matched_object_count":       0,
			"firing_object_count":        0,
			"mismatches":                 0,
		},
		Supplements:  supplements,
		LegacyResult: legacyResult,
		RuleResult:   ruleResults[0],
		Rule:         primaryRule,
		Rules:        append([]RuleDefinition(nil), rules...),
		RuleResults:  append([]RuleEvaluationResult(nil), ruleResults...),
	}
	// RuleEngine returns only matched objects. Keep the historical comparison
	// object set stable while exposing candidate/evaluable counts separately;
	// this avoids turning a normal observation into a synthetic firing/state
	// object before the lifecycle replay phase explicitly opts into it.
	candidateObjects := map[string]ObjectIdentity{}
	for _, observation := range observationResult.Observations {
		if observation.ObjectIdentity.Key != "" {
			candidateObjects[observation.ObjectIdentity.Key] = observation.ObjectIdentity
		}
	}
	result.Stats["candidate_object_count"] = len(candidateObjects)
	evaluableObjects := map[string]struct{}{}
	for objectKey, observations := range observationsByObject {
		if observationsObjectQualityOK(observations) {
			evaluableObjects[objectKey] = struct{}{}
		}
	}
	result.Stats["evaluated_object_count"] = len(evaluableObjects)
	result.Stats["not_evaluable_object_count"] = len(candidateObjects) - len(evaluableObjects)
	mismatchCategoryCounts := map[string]int{}
	for _, key := range keys {
		ruleKey, objectKey := splitShadowRuleObjectKey(key)
		rule := ruleByKey[ruleKey]
		legacyObject, legacyExists := legacyByObject[key]
		ruleMatch, ruleExists := ruleByObject[key]
		ruleObservations := observationsByObject[objectKey]
		if len(ruleObservations) == 0 && ruleExists {
			ruleObservations = ruleMatch.Observations
		}
		comparison := ShadowObjectComparison{
			RuleKey:        ruleKey,
			ObjectType:     rule.ObjectType,
			ComparedAt:     request.Now.UTC(),
			LegacyResult:   legacyExists && legacyObject.result,
			RuleResult:     ruleExists,
			LegacyEvidence: models.JSONB{},
			LegacyQuality:  nil,
			DataQuality:    nil,
			// Source/cluster-level quality belongs on the evaluation. Object-
			// scoped quality is attached to the matching object's DataQuality;
			// carrying it into every comparison makes one partial Job appear to
			// affect all other Jobs in the same evaluation.
			EvaluationQuality: mergeDataQualities(evaluationLevelQualities(legacyResult.Quality), evaluationLevelQualities(observationResult.Quality)),
		}
		if legacyExists {
			comparison.ObjectIdentity = legacyObject.identity
			comparison.LegacyObjectIdentity = legacyObject.identity
			comparison.LegacyState = legacyObject.state
			comparison.LegacyEvidence = legacyObject.evidence
			comparison.LegacyObservedAt = legacyObject.observedAt
			comparison.LegacyFinding = &legacyObject.finding
			comparison.LegacyStateKey = StateKey{
				ExtensionKey: legacyObject.finding.ExtensionKey,
				RuleKey:      legacyObject.finding.RuleKey,
				ClusterID:    legacyObject.finding.Identity.ClusterID,
				ObjectType:   legacyObject.finding.Identity.ObjectType,
				ObjectKey:    legacyObject.finding.Identity.ObjectKey,
			}
		}
		if ruleExists {
			comparison.ObjectIdentity = ruleMatch.ObjectIdentity
		}
		if len(ruleObservations) > 0 {
			if comparison.ObjectIdentity.Key == "" {
				comparison.ObjectIdentity = ruleObservations[0].ObjectIdentity
			}
			comparison.RuleObservations = ruleObservations
			sourceTimestamp, observedAt := observationTimes(ruleObservations)
			comparison.RuleSourceTimestamp = timePointer(sourceTimestamp)
			comparison.RuleObservedAt = timePointer(observedAt)
			comparison.DataQuality = mergeDataQualities(comparison.DataQuality, observationQualities(ruleObservations))
		}
		if legacyExists {
			comparison.LegacyQuality = append([]DataQuality(nil), legacyObject.quality...)
		}
		if !legacyExists && ruleExists {
			addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchObjectSet)
			comparison.MismatchReasons = append(comparison.MismatchReasons, "legacy_object_missing")
		}
		if !ruleExists && legacyExists && legacyObject.result {
			addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchObjectSet)
			comparison.MismatchReasons = append(comparison.MismatchReasons, "rule_match_missing")
		}
		if comparison.LegacyResult != comparison.RuleResult {
			addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchRuleResult)
			comparison.MismatchReasons = append(comparison.MismatchReasons, fmt.Sprintf("result_diff:legacy=%t rule=%t", comparison.LegacyResult, comparison.RuleResult))
		}
		if legacyExists && ruleExists {
			if shadowIdentityField(legacyObject.identity, "quota_scope") != shadowIdentityField(ruleMatch.ObjectIdentity, "quota_scope") {
				addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchQuotaScope)
				comparison.MismatchReasons = append(comparison.MismatchReasons, "quota_scope_diff")
			}
			legacyQualities := comparison.LegacyQuality
			shadowQualities := observationQualities(ruleObservations)
			if len(legacyQualities) == 0 {
				legacyQualities = []DataQuality{{Status: DataQualityOK}}
			}
			if len(shadowQualities) == 0 {
				shadowQualities = []DataQuality{{Status: DataQualityOK}}
			}
			if qualitySignaturesDiffer(legacyQualities, shadowQualities) {
				addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchDataQuality)
				comparison.MismatchReasons = append(comparison.MismatchReasons, "object_data_quality_diff")
			}
			// AlertEvent.LastFiredAt is an event timestamp, while
			// RuleSourceTimestamp is a metric/window timestamp. They are retained
			// as evidence but are not semantically comparable. The evaluation
			// snapshot is the comparable time boundary.
		}
		comparison.Mismatch = len(comparison.MismatchReasons) > 0
		if comparison.Mismatch {
			result.Stats["mismatches"] = result.Stats["mismatches"].(int) + 1
			for _, category := range comparison.MismatchCategories {
				mismatchCategoryCounts[category]++
			}
		}
		result.Objects = append(result.Objects, comparison)
	}
	matchedObjects := map[string]struct{}{}
	firingObjects := map[string]struct{}{}
	for _, object := range result.Objects {
		if object.RuleResult {
			matchedObjects[object.ObjectIdentity.Key] = struct{}{}
		}
		if object.LegacyResult {
			firingObjects[object.ObjectIdentity.Key] = struct{}{}
		}
	}
	result.Stats["matched_object_count"] = len(matchedObjects)
	result.Stats["firing_object_count"] = len(firingObjects)
	if len(mismatchCategoryCounts) > 0 {
		result.Stats["mismatch_categories"] = mismatchCategoryCounts
	}
	result.ClusterStats = buildShadowClusterStats(result, legacyResult.Stats, observationResult.Stats, observationResult.Observations)
	result.Stats["cluster_stats"] = result.ClusterStats
	if err := result.Validate(); err != nil {
		return ShadowEvaluationResult{}, err
	}
	return result, nil
}

func qualitySignaturesDiffer(left, right []DataQuality) bool {
	leftSignature := qualitySignature(left)
	rightSignature := qualitySignature(right)
	if len(leftSignature) != len(rightSignature) {
		return true
	}
	for index := range leftSignature {
		if leftSignature[index] != rightSignature[index] {
			return true
		}
	}
	return false
}

func qualitySignature(qualities []DataQuality) []string {
	values := make([]string, 0, len(qualities))
	seen := map[string]struct{}{}
	for _, quality := range qualities {
		status := strings.ToLower(strings.TrimSpace(quality.Status))
		if status == "" {
			continue
		}
		value := status + "\x00" + strings.TrimSpace(quality.Code)
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	sort.Strings(values)
	return values
}

func buildShadowClusterStats(result ShadowEvaluationResult, legacyStats, observationStats models.JSONB, observations []Observation) []ShadowClusterStats {
	byCluster := map[uint]*ShadowClusterStats{}
	ensure := func(clusterID uint) *ShadowClusterStats {
		stats := byCluster[clusterID]
		if stats == nil {
			stats = newShadowClusterStats(clusterID)
			byCluster[clusterID] = stats
		}
		return stats
	}
	for _, clusterID := range shadowClusterIDsFromStats(legacyStats, observationStats) {
		ensure(clusterID)
	}
	candidateByObject := map[string]ObjectIdentity{}
	evaluableByObject := map[string]struct{}{}
	for _, observation := range observations {
		if observation.ObjectIdentity.Key == "" {
			continue
		}
		candidateByObject[observation.ObjectIdentity.Key] = observation.ObjectIdentity
	}
	observationsByObject := map[string][]Observation{}
	for _, observation := range observations {
		observationsByObject[observation.ObjectIdentity.Key] = append(observationsByObject[observation.ObjectIdentity.Key], observation)
	}
	for objectKey, objectObservations := range observationsByObject {
		if observationsObjectQualityOK(objectObservations) {
			evaluableByObject[objectKey] = struct{}{}
		}
	}
	for objectKey, identity := range candidateByObject {
		clusterID, err := shadowClusterID(identity.Fields["cluster_id"])
		if err != nil || clusterID == 0 {
			clusterID = 0
			// Some provider test/compatibility observations carry only the
			// canonical object key. If the same object is present in the rule
			// comparison, use its declared cluster for the rollup instead of
			// manufacturing an unrelated cluster-0 contribution.
			for _, object := range result.Objects {
				if object.ObjectIdentity.Key != objectKey {
					continue
				}
				if resolved, resolveErr := shadowClusterID(object.ObjectIdentity.Fields["cluster_id"]); resolveErr == nil && resolved != 0 {
					clusterID = resolved
				}
				break
			}
		}
		stats := ensure(clusterID)
		stats.CandidateObjectCount++
		if _, ok := evaluableByObject[objectKey]; ok {
			stats.EvaluatedObjectCount++
		} else {
			stats.NotEvaluableObjectCount++
		}
	}
	matchedByCluster := map[uint]map[string]struct{}{}
	firingByCluster := map[uint]map[string]struct{}{}
	for _, object := range result.Objects {
		clusterID, err := shadowClusterID(object.ObjectIdentity.Fields["cluster_id"])
		if err != nil {
			clusterID = 0
		}
		stats := ensure(clusterID)
		stats.ObjectCount++
		if object.RuleResult {
			stats.RuleMatchCount++
			if matchedByCluster[clusterID] == nil {
				matchedByCluster[clusterID] = map[string]struct{}{}
			}
			matchedByCluster[clusterID][object.ObjectIdentity.Key] = struct{}{}
		}
		if object.LegacyResult {
			if firingByCluster[clusterID] == nil {
				firingByCluster[clusterID] = map[string]struct{}{}
			}
			firingByCluster[clusterID][object.ObjectIdentity.Key] = struct{}{}
		}
		for _, category := range object.MismatchCategories {
			addShadowClusterMismatch(stats, category)
		}
	}
	for clusterID, objects := range matchedByCluster {
		ensure(clusterID).MatchedObjectCount = int64(len(objects))
	}
	for clusterID, objects := range firingByCluster {
		ensure(clusterID).FiringObjectCount = int64(len(objects))
	}
	applyQualityStats(byCluster, legacyStats, observationStats, result.LegacyQuality, result.ObservationQuality)
	if len(byCluster) == 0 {
		ensure(0)
	}
	clusters := make([]ShadowClusterStats, 0, len(byCluster))
	for _, stats := range byCluster {
		nilEmptyShadowMismatchMaps(stats)
		clusters = append(clusters, *stats)
	}
	sort.Slice(clusters, func(i, j int) bool { return clusters[i].ClusterID < clusters[j].ClusterID })
	return clusters
}

func observationsObjectQualityOK(observations []Observation) bool {
	if len(observations) == 0 {
		return false
	}
	for _, observation := range observations {
		if strings.TrimSpace(observation.DataQuality.Status) != "" && !strings.EqualFold(strings.TrimSpace(observation.DataQuality.Status), DataQualityOK) {
			return false
		}
	}
	return true
}

func shadowClusterIDsFromStats(groups ...models.JSONB) []uint {
	seen := map[uint]struct{}{}
	for _, stats := range groups {
		if stats == nil {
			continue
		}
		raw := stats["cluster_ids"]
		for _, clusterID := range shadowClusterIDs(raw) {
			seen[clusterID] = struct{}{}
		}
	}
	result := make([]uint, 0, len(seen))
	for clusterID := range seen {
		result = append(result, clusterID)
	}
	sort.Slice(result, func(i, j int) bool { return result[i] < result[j] })
	return result
}

func shadowClusterIDs(raw any) []uint {
	values := []any{raw}
	if typed, ok := raw.([]any); ok {
		values = typed
	}
	if typed, ok := raw.([]uint); ok {
		result := make([]uint, 0, len(typed))
		for _, value := range typed {
			result = append(result, value)
		}
		return result
	}
	result := make([]uint, 0, len(values))
	for _, value := range values {
		if value == nil {
			continue
		}
		clusterID, err := shadowClusterID(value)
		if err == nil {
			result = append(result, clusterID)
		}
	}
	return result
}

// shadowQualityScopeIsObject distinguishes an object-scoped quality problem
// from a source/cluster-wide problem. A scope containing a stable object
// identity may make that object not evaluable, but must not fail-close every
// other object in the cluster.
func IsObjectScopedQuality(scope models.JSONB) bool {
	for _, key := range []string{"object_key", "job_id", "display_job_id", "node", "instance"} {
		value, ok := scope[key]
		if !ok || value == nil {
			continue
		}
		text := strings.TrimSpace(fmt.Sprint(value))
		if text != "" && text != "<nil>" && text != "null" {
			return true
		}
	}
	return false
}

func applyQualityStats(byCluster map[uint]*ShadowClusterStats, legacyStats, observationStats models.JSONB, legacyQuality, observationQuality []DataQuality) {
	clusterIDs := shadowClusterIDsFromStats(legacyStats, observationStats)
	if len(clusterIDs) == 0 {
		for clusterID := range byCluster {
			clusterIDs = append(clusterIDs, clusterID)
		}
		if len(clusterIDs) == 0 {
			clusterIDs = []uint{0}
		}
	}
	qualities := append(append([]DataQuality(nil), legacyQuality...), observationQuality...)
	qualitySeen := map[string]struct{}{}
	type qualityFlags struct {
		partial                  int64
		objectPartial            int64
		clusterFatalData         int64
		objectQueryFailure       int64
		clusterFatalQueryFailure int64
		queryFailure             int64
		clusterDegraded          bool
	}
	flagsByCluster := map[uint]qualityFlags{}
	hasScopedQueryFailure := false
	applyObjectFlags := func(flags *qualityFlags, partial, queryFailure bool) {
		if partial {
			flags.partial++
			flags.objectPartial++
			flags.clusterDegraded = true
		}
		if queryFailure {
			flags.queryFailure++
			flags.objectQueryFailure++
			flags.clusterDegraded = true
		}
	}
	applyClusterFlags := func(flags *qualityFlags, partial, queryFailure bool) {
		if partial {
			flags.partial++
			flags.clusterFatalData++
		}
		if queryFailure {
			flags.queryFailure++
			flags.clusterFatalQueryFailure++
		}
	}
	applyFlags := func(clusterID uint, partial, queryFailure bool, objectScoped bool) {
		flags := flagsByCluster[clusterID]
		if objectScoped {
			applyObjectFlags(&flags, partial, queryFailure)
		} else {
			applyClusterFlags(&flags, partial, queryFailure)
		}
		flagsByCluster[clusterID] = flags
	}
	for _, quality := range qualities {
		status := strings.ToLower(strings.TrimSpace(quality.Status))
		partial := status != "" && status != DataQualityOK
		code := strings.ToLower(strings.TrimSpace(quality.Code))
		queryFailure := strings.Contains(code, "query_failed") || strings.Contains(code, "query_failure")
		scopeBytes, _ := json.Marshal(quality.Scope)
		qualityKey := status + "|" + code + "|" + string(scopeBytes)
		if _, seen := qualitySeen[qualityKey]; seen {
			continue
		}
		qualitySeen[qualityKey] = struct{}{}
		if queryFailure {
			hasScopedQueryFailure = true
		}
		objectScoped := IsObjectScopedQuality(quality.Scope)
		qualityClusterRaw := quality.Scope["cluster_id"]
		qualityClusterID, qualityClusterErr := shadowClusterID(qualityClusterRaw)
		if qualityClusterRaw == nil {
			qualityClusterErr = fmt.Errorf("quality scope has no cluster_id")
		}
		if qualityClusterErr == nil {
			applyFlags(qualityClusterID, partial, queryFailure, objectScoped)
		} else {
			for _, clusterID := range clusterIDs {
				applyFlags(clusterID, partial, queryFailure, false)
			}
		}
	}
	if !hasScopedQueryFailure {
		if raw := legacyStats["query_failed"]; raw != nil && shadowJSONInt(raw) > 0 {
			for _, clusterID := range clusterIDs {
				applyFlags(clusterID, false, true, false)
			}
		}
	}
	if !hasScopedQueryFailure {
		if raw := observationStats["query_failed"]; raw != nil && shadowJSONInt(raw) > 0 {
			for _, clusterID := range clusterIDs {
				applyFlags(clusterID, false, true, false)
			}
		}
	}
	for clusterID, flags := range flagsByCluster {
		stats := byCluster[clusterID]
		if stats == nil {
			stats = newShadowClusterStats(clusterID)
			byCluster[clusterID] = stats
		}
		stats.PartialDataCount += flags.partial
		stats.ObjectPartialDataCount += flags.objectPartial
		if flags.clusterDegraded {
			stats.ClusterDegradedCount = 1
		}
		stats.ClusterFatalDataCount += flags.clusterFatalData
		stats.QueryFailureCount += flags.queryFailure
		stats.ObjectQueryFailureCount += flags.objectQueryFailure
		stats.ClusterFatalQueryCount += flags.clusterFatalQueryFailure
	}
}

func shadowJSONInt(raw any) int {
	switch value := raw.(type) {
	case int:
		return value
	case int8:
		return int(value)
	case int16:
		return int(value)
	case int32:
		return int(value)
	case int64:
		return int(value)
	case uint:
		return int(value)
	case uint64:
		return int(value)
	case float64:
		return int(value)
	case float32:
		return int(value)
	default:
		return 0
	}
}

type shadowLegacyObject struct {
	ruleKey    string
	identity   ObjectIdentity
	result     bool
	state      string
	evidence   models.JSONB
	observedAt *time.Time
	finding    Finding
	quality    []DataQuality
}

func shadowRuleObjectKey(ruleKey, objectKey string) string {
	return strings.TrimSpace(ruleKey) + "\x00" + objectKey
}

func shadowResultRuleKey(extensionKey string, rules []RuleDefinition) string {
	if len(rules) == 1 {
		return rules[0].Key
	}
	return strings.TrimSpace(extensionKey) + ":rules"
}

func shadowRuleMatchCount(results []RuleEvaluationResult) int {
	count := 0
	for _, result := range results {
		count += len(result.Matches)
	}
	return count
}

func splitShadowRuleObjectKey(value string) (string, string) {
	parts := strings.SplitN(value, "\x00", 2)
	if len(parts) != 2 {
		return "", value
	}
	return parts[0], parts[1]
}

func firstNonEmptyShadowRuleKey(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func observationQualities(observations []Observation) []DataQuality {
	result := make([]DataQuality, 0, len(observations))
	seen := map[string]struct{}{}
	for _, observation := range observations {
		key := observation.DataQuality.Status + "\x00" + observation.DataQuality.Code
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, observation.DataQuality)
	}
	return result
}

func findingObjectQuality(finding Finding) []DataQuality {
	if strings.TrimSpace(finding.DataQuality.Status) == "" {
		return nil
	}
	return []DataQuality{finding.DataQuality}
}

func addShadowMismatchCategory(categories *[]string, category string) {
	if categories == nil || strings.TrimSpace(category) == "" {
		return
	}
	for _, existing := range *categories {
		if existing == category {
			return
		}
	}
	*categories = append(*categories, category)
}

func shadowIdentityField(identity ObjectIdentity, field string) string {
	if identity.Fields == nil {
		return ""
	}
	raw, exists := identity.Fields[field]
	if !exists || raw == nil {
		return ""
	}
	value := strings.TrimSpace(fmt.Sprint(raw))
	if value == "<nil>" {
		return ""
	}
	return value
}

func newShadowClusterStats(clusterID uint) *ShadowClusterStats {
	return &ShadowClusterStats{
		ClusterID:             clusterID,
		EvaluationCount:       1,
		MismatchCounts:        map[string]int64{},
		HardMismatchCounts:    map[string]int64{},
		QualityMismatchCounts: map[string]int64{},
		OtherMismatchCounts:   map[string]int64{},
	}
}

func addShadowClusterMismatch(stats *ShadowClusterStats, category string) {
	if stats == nil || strings.TrimSpace(category) == "" {
		return
	}
	if stats.MismatchCounts == nil {
		stats.MismatchCounts = map[string]int64{}
	}
	stats.MismatchCounts[category]++
	switch ShadowMismatchClass(category) {
	case ShadowMismatchClassHardLogic:
		if stats.HardMismatchCounts == nil {
			stats.HardMismatchCounts = map[string]int64{}
		}
		stats.HardMismatchCounts[category]++
	case ShadowMismatchClassQuality:
		if stats.QualityMismatchCounts == nil {
			stats.QualityMismatchCounts = map[string]int64{}
		}
		stats.QualityMismatchCounts[category]++
	default:
		if stats.OtherMismatchCounts == nil {
			stats.OtherMismatchCounts = map[string]int64{}
		}
		stats.OtherMismatchCounts[category]++
	}
}

func nilEmptyShadowMismatchMaps(stats *ShadowClusterStats) {
	if stats == nil {
		return
	}
	if len(stats.MismatchCounts) == 0 {
		stats.MismatchCounts = nil
	}
	if len(stats.HardMismatchCounts) == 0 {
		stats.HardMismatchCounts = nil
	}
	if len(stats.QualityMismatchCounts) == 0 {
		stats.QualityMismatchCounts = nil
	}
	if len(stats.OtherMismatchCounts) == 0 {
		stats.OtherMismatchCounts = nil
	}
}

func mergeDataQualities(groups ...[]DataQuality) []DataQuality {
	result := make([]DataQuality, 0)
	seen := map[string]struct{}{}
	for _, group := range groups {
		for _, quality := range group {
			key := quality.Status + "\x00" + quality.Code + "\x00" + quality.Message
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			result = append(result, quality)
		}
	}
	return result
}

func evaluationLevelQualities(qualities []DataQuality) []DataQuality {
	result := make([]DataQuality, 0, len(qualities))
	for _, quality := range qualities {
		if IsObjectScopedQuality(quality.Scope) {
			continue
		}
		result = append(result, quality)
	}
	return result
}

func observationTimes(observations []Observation) (time.Time, time.Time) {
	var sourceTimestamp time.Time
	var observedAt time.Time
	for _, observation := range observations {
		if observation.SourceTimestamp.After(sourceTimestamp) {
			sourceTimestamp = observation.SourceTimestamp
		}
		if observation.ObservedAt.After(observedAt) {
			observedAt = observation.ObservedAt
		}
	}
	return sourceTimestamp, observedAt
}

func timePointer(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	value = value.UTC()
	return &value
}

// PersistShadowResult uses the existing durable extension-state table through
// StateStore. Shadow keys are separated from active alert keys and never call
// ClaimNotification, so persistence cannot affect firing, cooldown, or mail.
func PersistShadowResult(ctx context.Context, state StateStore, result ShadowEvaluationResult) error {
	if state == nil {
		return fmt.Errorf("shadow state store is required")
	}
	if err := result.Validate(); err != nil {
		return err
	}
	for _, comparison := range result.Objects {
		clusterID, clusterErr := shadowClusterID(comparison.ObjectIdentity.Fields["cluster_id"])
		if clusterErr != nil {
			return fmt.Errorf("shadow object %s has invalid cluster_id: %w", comparison.ObjectIdentity.Key, clusterErr)
		}
		data := models.JSONB{
			"shadow":                 true,
			"extension_key":          result.ExtensionKey,
			"rule_key":               comparison.RuleKey,
			"result_rule_key":        result.RuleKey,
			"object_identity":        comparison.ObjectIdentity,
			"legacy_object_identity": comparison.LegacyObjectIdentity,
			"legacy_result":          comparison.LegacyResult,
			"rule_result":            comparison.RuleResult,
			"legacy_state":           comparison.LegacyState,
			"legacy_state_key":       stateKeyJSON(comparison.LegacyStateKey),
			"legacy_evidence":        comparison.LegacyEvidence,
			"legacy_quality":         comparison.LegacyQuality,
			"evaluation_quality":     comparison.EvaluationQuality,
			"rule_observations":      comparison.RuleObservations,
			"data_quality":           comparison.DataQuality,
			"mismatch":               comparison.Mismatch,
			"mismatch_categories":    comparison.MismatchCategories,
			"mismatch_reasons":       comparison.MismatchReasons,
			"compared_at":            comparison.ComparedAt.UTC(),
			"evaluation_id":          result.EvaluationID,
			"evaluated_at":           result.EvaluatedAt.UTC(),
			"snapshot_cutoff":        result.SnapshotCutoff.UTC(),
		}
		if comparison.LegacyObservedAt != nil {
			data["legacy_observed_at"] = comparison.LegacyObservedAt.UTC()
		}
		if comparison.RuleSourceTimestamp != nil {
			data["rule_source_timestamp"] = comparison.RuleSourceTimestamp.UTC()
		}
		if comparison.RuleObservedAt != nil {
			data["rule_observed_at"] = comparison.RuleObservedAt.UTC()
		}
		key := StateKey{
			ExtensionKey: ShadowExtensionKey(result.ExtensionKey),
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

func ShadowExtensionKey(extensionKey string) string {
	return strings.TrimSpace(extensionKey) + ".shadow"
}

func shadowClusterID(raw any) (uint, error) {
	if raw == nil {
		return 0, nil
	}
	positive := func(value uint64) (uint, error) {
		if uint64(uint(value)) != value {
			return 0, fmt.Errorf("cluster_id is out of range")
		}
		return uint(value), nil
	}
	switch typed := raw.(type) {
	case uint:
		return typed, nil
	case uint8:
		return uint(typed), nil
	case uint16:
		return uint(typed), nil
	case uint32:
		return uint(typed), nil
	case uint64:
		return positive(typed)
	case int8:
		if typed >= 0 {
			return uint(typed), nil
		}
	case int16:
		if typed >= 0 {
			return uint(typed), nil
		}
	case int32:
		if typed >= 0 {
			return uint(typed), nil
		}
	case int:
		if typed >= 0 {
			return uint(typed), nil
		}
	case int64:
		if typed >= 0 {
			return positive(uint64(typed))
		}
	case float32:
		return shadowFloatClusterID(float64(typed))
	case float64:
		return shadowFloatClusterID(typed)
	case json.Number:
		if parsed, err := strconv.ParseUint(string(typed), 10, 64); err == nil {
			return positive(parsed)
		}
		if parsed, err := typed.Float64(); err == nil {
			return shadowFloatClusterID(parsed)
		}
	case string:
		if parsed, err := strconv.ParseUint(strings.TrimSpace(typed), 10, 64); err == nil {
			return positive(parsed)
		}
	}
	return 0, fmt.Errorf("cluster_id must be a non-negative integer")
}

func shadowFloatClusterID(value float64) (uint, error) {
	if value < 0 || value != math.Trunc(value) || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("cluster_id must be a non-negative integer")
	}
	if uint64(uint(value)) != uint64(value) {
		return 0, fmt.Errorf("cluster_id is out of range")
	}
	return uint(value), nil
}

type cachedStorageQuotaSource struct {
	source extensionsStorageQuotaSource
	loaded bool
	result StorageQuotaAlertQueryResult
	err    error
}

// These aliases make the cache wrappers readable while keeping their public
// behavior exactly equal to the platform capability interfaces.
type extensionsStorageQuotaSource = StorageQuotaAlertDataSource

func (source *cachedStorageQuotaSource) Query(ctx context.Context, query StorageQuotaAlertQuery) (StorageQuotaAlertQueryResult, error) {
	if !source.loaded {
		source.result, source.err = source.source.Query(ctx, query)
		source.loaded = true
	}
	return source.result, source.err
}

type cachedSlurmOOMRiskSource struct {
	source SlurmOOMRiskDataSource
	loaded bool
	result SlurmOOMRiskQueryResult
	err    error
}

func (source *cachedSlurmOOMRiskSource) Query(ctx context.Context, query SlurmOOMRiskQuery) (SlurmOOMRiskQueryResult, error) {
	if !source.loaded {
		source.result, source.err = source.source.Query(ctx, query)
		source.loaded = true
	}
	return source.result, source.err
}

func cacheShadowRuntime(runtime Runtime) Runtime {
	if runtime.StorageQuota != nil {
		runtime.StorageQuota = &cachedStorageQuotaSource{source: runtime.StorageQuota}
	}
	if runtime.SlurmOOMRisk != nil {
		runtime.SlurmOOMRisk = &cachedSlurmOOMRiskSource{source: runtime.SlurmOOMRisk}
	}
	return runtime
}
