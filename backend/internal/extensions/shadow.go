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

// ShadowProvider supplies the provider-specific parts needed to compare an
// existing finding path with the common Observation/Rule path. It never
// participates in notification delivery.
type ShadowProvider interface {
	ObservationSource
	RuleDefinitionProvider
	ShadowObjectIdentity(Finding) (ObjectIdentity, error)
	ShadowLegacyResult(Finding, RuleDefinition) (bool, models.JSONB, error)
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
	ShadowMismatchTimestamp       = "TIMESTAMP_MISMATCH"
	ShadowMismatchTemplate        = "TEMPLATE_MISMATCH"
	ShadowMismatchSuppression     = "SUPPRESSION_MISMATCH"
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
	ObjectType           string         `json:"object_type"`
	ObjectIdentity       ObjectIdentity `json:"object_identity"`
	LegacyObjectIdentity ObjectIdentity `json:"legacy_object_identity,omitempty"`
	LegacyResult         bool           `json:"legacy_result"`
	RuleResult           bool           `json:"rule_result"`
	LegacyState          string         `json:"legacy_state,omitempty"`
	LegacyEvidence       models.JSONB   `json:"legacy_evidence,omitempty"`
	LegacyQuality        []DataQuality  `json:"legacy_quality,omitempty"`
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
	Objects            []ShadowObjectComparison `json:"objects,omitempty"`
	Supplements        []ShadowSupplementResult `json:"supplements,omitempty"`
	ClusterStats       []ShadowClusterStats     `json:"cluster_stats,omitempty"`
	LegacyQuality      []DataQuality            `json:"legacy_quality,omitempty"`
	ObservationQuality []DataQuality            `json:"observation_quality,omitempty"`
	Stats              models.JSONB             `json:"stats,omitempty"`
	LegacyResult       EvaluationResult         `json:"-"`
	RuleResult         RuleEvaluationResult     `json:"-"`
	Rule               RuleDefinition           `json:"-"`
}

// ShadowClusterStats is one evaluation's contribution to the durable
// validation rollup. ClusterID=0 means the provider could not attribute the
// evaluation to a concrete cluster; it is intentionally retained instead of
// silently dropping the sample.
type ShadowClusterStats struct {
	ClusterID             uint             `json:"cluster_id"`
	EvaluationCount       int64            `json:"evaluation_count"`
	ObjectCount           int64            `json:"object_count"`
	RuleMatchCount        int64            `json:"rule_match_count"`
	MismatchCounts        map[string]int64 `json:"mismatch_counts,omitempty"`
	HardMismatchCounts    map[string]int64 `json:"hard_mismatch_counts,omitempty"`
	QualityMismatchCounts map[string]int64 `json:"quality_mismatch_counts,omitempty"`
	OtherMismatchCounts   map[string]int64 `json:"other_mismatch_counts,omitempty"`
	PartialDataCount      int64            `json:"partial_data_count"`
	QueryFailureCount     int64            `json:"query_failure_count"`
	ShadowErrorCount      int64            `json:"shadow_error_count"`
	LegacyErrorCount      int64            `json:"legacy_error_count"`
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
		if _, exists := seen[comparison.ObjectIdentity.Key]; exists {
			return fmt.Errorf("duplicate shadow object identity: %s", comparison.ObjectIdentity.Key)
		}
		seen[comparison.ObjectIdentity.Key] = struct{}{}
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
		if cluster.EvaluationCount < 0 || cluster.ObjectCount < 0 || cluster.RuleMatchCount < 0 || cluster.PartialDataCount < 0 || cluster.QueryFailureCount < 0 || cluster.ShadowErrorCount < 0 || cluster.LegacyErrorCount < 0 {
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
	rule, err := shadowProvider.BuildRuleDefinition(request.Config)
	if err != nil {
		return ShadowEvaluationResult{}, err
	}
	if rule.ExtensionKey != request.ExtensionKey {
		return ShadowEvaluationResult{}, fmt.Errorf("shadow rule extension_key %q does not match request %q", rule.ExtensionKey, request.ExtensionKey)
	}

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
	ruleResult, err := ruleEngine.Evaluate(ctx, RuleEvaluationRequest{
		Rule:         rule,
		Observations: observationResult.Observations,
		Now:          request.Now,
	})
	if err != nil {
		return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorShadow, Err: err}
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

	legacyByObject := map[string]shadowLegacyObject{}
	for _, finding := range legacyResult.Findings {
		identity, identityErr := shadowProvider.ShadowObjectIdentity(finding)
		if identityErr != nil {
			return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorLegacy, Err: identityErr}
		}
		legacyValue, evidence, valueErr := shadowProvider.ShadowLegacyResult(finding, rule)
		if valueErr != nil {
			return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorLegacy, Err: valueErr}
		}
		if _, exists := legacyByObject[identity.Key]; exists {
			return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorLegacy, Err: fmt.Errorf("duplicate legacy shadow object identity: %s", identity.Key)}
		}
		observedAt := finding.ObservedAt.UTC()
		legacyByObject[identity.Key] = shadowLegacyObject{
			identity: identity, result: legacyValue, state: finding.State,
			evidence: evidence, observedAt: &observedAt, finding: finding,
		}
	}
	ruleByObject := map[string]RuleMatch{}
	for _, match := range ruleResult.Matches {
		if _, exists := ruleByObject[match.ObjectIdentity.Key]; exists {
			return ShadowEvaluationResult{}, &ShadowEvaluationError{Side: ShadowErrorShadow, Err: fmt.Errorf("duplicate rule shadow object identity: %s", match.ObjectIdentity.Key)}
		}
		ruleByObject[match.ObjectIdentity.Key] = match
	}
	observationsByObject := map[string][]Observation{}
	for _, observation := range observationResult.Observations {
		if observation.ObjectType != rule.ObjectType {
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
		RuleKey:            rule.Key,
		ComparisonPhase:    ShadowComparisonPhasePreSend,
		ComparedAt:         request.Now.UTC(),
		LegacyQuality:      legacyResult.Quality,
		ObservationQuality: observationResult.Quality,
		Stats: models.JSONB{
			"legacy_findings": len(legacyResult.Findings),
			"observations":    len(observationResult.Observations),
			"rule_matches":    len(ruleResult.Matches),
			"objects":         len(keys),
			"mismatches":      0,
		},
		Supplements:  supplements,
		LegacyResult: legacyResult,
		RuleResult:   ruleResult,
		Rule:         rule,
	}
	mismatchCategoryCounts := map[string]int{}
	for _, key := range keys {
		legacyObject, legacyExists := legacyByObject[key]
		ruleMatch, ruleExists := ruleByObject[key]
		ruleObservations := observationsByObject[key]
		if len(ruleObservations) == 0 && ruleExists {
			ruleObservations = ruleMatch.Observations
		}
		comparison := ShadowObjectComparison{
			ObjectType:     rule.ObjectType,
			ComparedAt:     request.Now.UTC(),
			LegacyResult:   legacyExists && legacyObject.result,
			RuleResult:     ruleExists,
			LegacyEvidence: models.JSONB{},
			LegacyQuality:  append([]DataQuality(nil), legacyResult.Quality...),
			DataQuality:    append([]DataQuality(nil), observationResult.Quality...),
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
			comparison.RuleObservations = ruleObservations
			sourceTimestamp, observedAt := observationTimes(ruleObservations)
			comparison.RuleSourceTimestamp = timePointer(sourceTimestamp)
			comparison.RuleObservedAt = timePointer(observedAt)
			comparison.DataQuality = mergeDataQualities(comparison.DataQuality, observationQualities(ruleObservations))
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
			ruleQualities := observationResult.Quality
			// Some legacy providers expose quality only on individual
			// observations. Use those as the comparison side only when the
			// aggregate ObservationResult did not provide a quality summary;
			// otherwise an ordinary per-observation OK marker would look like a
			// new quality result and create a false mismatch for the migration
			// baseline.
			if len(legacyResult.Quality) > 0 && len(ruleQualities) == 0 {
				ruleQualities = observationQualities(ruleObservations)
			}
			if qualitySignaturesDiffer(legacyResult.Quality, ruleQualities) {
				addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchDataQuality)
				comparison.MismatchReasons = append(comparison.MismatchReasons, "legacy_observation_quality_diff")
			}
			if comparison.LegacyObservedAt != nil && comparison.RuleSourceTimestamp != nil && !comparison.LegacyObservedAt.Equal(*comparison.RuleSourceTimestamp) {
				addShadowMismatchCategory(&comparison.MismatchCategories, ShadowMismatchTimestamp)
				comparison.MismatchReasons = append(comparison.MismatchReasons, "legacy_source_timestamp_diff")
			}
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
	if len(mismatchCategoryCounts) > 0 {
		result.Stats["mismatch_categories"] = mismatchCategoryCounts
	}
	result.ClusterStats = buildShadowClusterStats(result, legacyResult.Stats, observationResult.Stats)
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

func buildShadowClusterStats(result ShadowEvaluationResult, legacyStats, observationStats models.JSONB) []ShadowClusterStats {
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
	for _, object := range result.Objects {
		clusterID, err := shadowClusterID(object.ObjectIdentity.Fields["cluster_id"])
		if err != nil {
			clusterID = 0
		}
		stats := ensure(clusterID)
		stats.ObjectCount++
		if object.RuleResult {
			stats.RuleMatchCount++
		}
		for _, category := range object.MismatchCategories {
			addShadowClusterMismatch(stats, category)
		}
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
	type qualityFlags struct {
		partial      bool
		queryFailure bool
	}
	flagsByCluster := map[uint]qualityFlags{}
	hasScopedQueryFailure := false
	applyFlags := func(clusterID uint, partial, queryFailure bool) {
		flags := flagsByCluster[clusterID]
		flags.partial = flags.partial || partial
		flags.queryFailure = flags.queryFailure || queryFailure
		flagsByCluster[clusterID] = flags
	}
	for _, quality := range qualities {
		status := strings.ToLower(strings.TrimSpace(quality.Status))
		partial := status != "" && status != DataQualityOK
		code := strings.ToLower(strings.TrimSpace(quality.Code))
		queryFailure := strings.Contains(code, "query_failed") || strings.Contains(code, "query_failure")
		if queryFailure {
			hasScopedQueryFailure = true
		}
		qualityClusterRaw := quality.Scope["cluster_id"]
		qualityClusterID, qualityClusterErr := shadowClusterID(qualityClusterRaw)
		if qualityClusterRaw == nil {
			qualityClusterErr = fmt.Errorf("quality scope has no cluster_id")
		}
		if qualityClusterErr == nil {
			applyFlags(qualityClusterID, partial, queryFailure)
		} else {
			for _, clusterID := range clusterIDs {
				applyFlags(clusterID, partial, queryFailure)
			}
		}
	}
	if !hasScopedQueryFailure {
		if raw := legacyStats["query_failed"]; raw != nil && shadowJSONInt(raw) > 0 {
			for _, clusterID := range clusterIDs {
				applyFlags(clusterID, false, true)
			}
		}
	}
	if !hasScopedQueryFailure {
		if raw := observationStats["query_failed"]; raw != nil && shadowJSONInt(raw) > 0 {
			for _, clusterID := range clusterIDs {
				applyFlags(clusterID, false, true)
			}
		}
	}
	for clusterID, flags := range flagsByCluster {
		stats := byCluster[clusterID]
		if stats == nil {
			stats = newShadowClusterStats(clusterID)
			byCluster[clusterID] = stats
		}
		if flags.partial {
			stats.PartialDataCount++
		}
		if flags.queryFailure {
			stats.QueryFailureCount++
		}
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
	identity   ObjectIdentity
	result     bool
	state      string
	evidence   models.JSONB
	observedAt *time.Time
	finding    Finding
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
			"rule_key":               result.RuleKey,
			"object_identity":        comparison.ObjectIdentity,
			"legacy_object_identity": comparison.LegacyObjectIdentity,
			"legacy_result":          comparison.LegacyResult,
			"rule_result":            comparison.RuleResult,
			"legacy_state":           comparison.LegacyState,
			"legacy_state_key":       stateKeyJSON(comparison.LegacyStateKey),
			"legacy_evidence":        comparison.LegacyEvidence,
			"legacy_quality":         comparison.LegacyQuality,
			"rule_observations":      comparison.RuleObservations,
			"data_quality":           comparison.DataQuality,
			"mismatch":               comparison.Mismatch,
			"mismatch_categories":    comparison.MismatchCategories,
			"mismatch_reasons":       comparison.MismatchReasons,
			"compared_at":            comparison.ComparedAt.UTC(),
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
			RuleKey:      result.RuleKey,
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
