package api

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/extensions/builtin"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type extensionShadowValidationAggregate struct {
	ExtensionKey            string           `json:"extension_key"`
	ComparisonPhase         string           `json:"comparison_phase"`
	ClusterID               uint             `json:"cluster_id"`
	EvaluationCount         int64            `json:"evaluation_count"`
	ObjectCount             int64            `json:"object_count"`
	CandidateObjectCount    int64            `json:"candidate_object_count"`
	EvaluatedObjectCount    int64            `json:"evaluated_object_count"`
	NotEvaluableObjectCount int64            `json:"not_evaluable_object_count"`
	MatchedObjectCount      int64            `json:"matched_object_count"`
	FiringObjectCount       int64            `json:"firing_object_count"`
	RuleMatchCount          int64            `json:"rule_match_count"`
	MismatchCounts          map[string]int64 `json:"mismatch_counts"`
	HardMismatchCounts      map[string]int64 `json:"hard_mismatch_counts"`
	QualityMismatchCounts   map[string]int64 `json:"quality_mismatch_counts"`
	OtherMismatchCounts     map[string]int64 `json:"other_mismatch_counts"`
	ShadowErrorCount        int64            `json:"shadow_error_count"`
	LegacyErrorCount        int64            `json:"legacy_error_count"`
	PartialDataCount        int64            `json:"partial_data_count"`
	ObjectPartialDataCount  int64            `json:"object_partial_data_count"`
	ClusterDegradedCount    int64            `json:"cluster_degraded_count"`
	ClusterFatalDataCount   int64            `json:"cluster_fatal_data_count"`
	QueryFailureCount       int64            `json:"query_failure_count"`
	ObjectQueryFailureCount int64            `json:"object_query_failure_count"`
	ClusterFatalQueryCount  int64            `json:"cluster_fatal_query_count"`
}

type extensionShadowValidationMismatch struct {
	ExtensionKey    string `json:"extension_key"`
	ComparisonPhase string `json:"comparison_phase"`
	ClusterID       uint   `json:"cluster_id"`
	MismatchType    string `json:"mismatch_type"`
	Class           string `json:"class"`
	Count           int64  `json:"count"`
}

type extensionShadowValidationGate struct {
	Eligible                        bool                                   `json:"eligible"`
	HardGatePassed                  bool                                   `json:"hard_gate_passed"`
	NoData                          bool                                   `json:"no_data"`
	ComparablePhase                 string                                 `json:"comparable_phase"`
	HealthWindow                    *extensionShadowValidationHealthWindow `json:"health_window,omitempty"`
	ExcludedNonComparableRows       int64                                  `json:"excluded_non_comparable_rows"`
	BlockingMismatchTypes           []string                               `json:"blocking_mismatch_types,omitempty"`
	DataReviewRequired              []string                               `json:"data_review_required,omitempty"`
	OperationalReviewReasons        []string                               `json:"operational_review_reasons,omitempty"`
	CurrentMismatchCounts           map[string]int64                       `json:"current_mismatch_counts,omitempty"`
	CurrentShadowErrorCount         int64                                  `json:"current_shadow_error_count"`
	CurrentLegacyErrorCount         int64                                  `json:"current_legacy_error_count"`
	CurrentPartialDataCount         int64                                  `json:"current_partial_data_count"`
	CurrentObjectPartialDataCount   int64                                  `json:"current_object_partial_data_count"`
	CurrentClusterDegradedCount     int64                                  `json:"current_cluster_degraded_count"`
	CurrentClusterFatalDataCount    int64                                  `json:"current_cluster_fatal_data_count"`
	CurrentQueryFailureCount        int64                                  `json:"current_query_failure_count"`
	CurrentObjectQueryFailureCount  int64                                  `json:"current_object_query_failure_count"`
	CurrentClusterFatalQueryCount   int64                                  `json:"current_cluster_fatal_query_count"`
	QualityWarnings                 []string                               `json:"quality_warnings,omitempty"`
	NotificationPreparationFailures int64                                  `json:"notification_preparation_failures"`
	NotificationSenderFailures      int64                                  `json:"notification_sender_failures"`
	DuplicateNotificationCount      int64                                  `json:"duplicate_notification_count"`
	RetryPendingCount               int64                                  `json:"retry_pending_count"`
	RetryUnresolvedCount            int64                                  `json:"retry_unresolved_count"`
}

const shadowGateRequiredCycles = 3

// extensionShadowValidationHealthWindow describes the bounded sample used by
// the current cutover gate. It is deliberately separate from the historical
// aggregates returned by this endpoint: historical rows remain queryable, but
// do not by themselves determine current health.
type extensionShadowValidationHealthWindow struct {
	Strategy           string                                 `json:"strategy"`
	RequiredCycles     int                                    `json:"required_cycles"`
	Complete           bool                                   `json:"complete"`
	InsufficientCycles bool                                   `json:"insufficient_cycles"`
	StaleData          bool                                   `json:"stale_data"`
	From               *time.Time                             `json:"from,omitempty"`
	To                 *time.Time                             `json:"to,omitempty"`
	Groups             []extensionShadowValidationHealthGroup `json:"groups"`
}

type extensionShadowValidationHealthGroup struct {
	ExtensionKey    string     `json:"extension_key"`
	ComparisonPhase string     `json:"comparison_phase"`
	ClusterID       uint       `json:"cluster_id"`
	RequiredCycles  int        `json:"required_cycles"`
	ObservedCycles  int        `json:"observed_cycles"`
	HealthyCycles   int        `json:"healthy_cycles"`
	Complete        bool       `json:"complete"`
	Stale           bool       `json:"stale"`
	From            *time.Time `json:"from,omitempty"`
	To              *time.Time `json:"to,omitempty"`
	MaxAgeSeconds   int64      `json:"max_age_seconds"`
}

type extensionShadowValidationGroupKey struct {
	extensionKey    string
	comparisonPhase string
	clusterID       uint
}

type extensionShadowValidationCycleKey struct {
	groupKey   extensionShadowValidationGroupKey
	comparedAt int64
}

type extensionShadowValidationCycle struct {
	ComparedAt time.Time
	Aggregate  extensionShadowValidationAggregate
}

type shadowGateSelection struct {
	Items      []extensionShadowValidationAggregate
	Window     extensionShadowValidationHealthWindow
	CycleTimes map[extensionShadowValidationGroupKey]map[int64]struct{}
}

type extensionNotificationOutcomeAggregate struct {
	ExtensionKey            string `json:"extension_key"`
	ComparisonPhase         string `json:"comparison_phase"`
	ClusterID               uint   `json:"cluster_id"`
	OutcomeCount            int64  `json:"outcome_count"`
	PreparationFailureCount int64  `json:"preparation_failure_count"`
	SenderFailureCount      int64  `json:"sender_failure_count"`
	DeliverySuccessCount    int64  `json:"delivery_success_count"`
	RetryPendingCount       int64  `json:"retry_pending_count"`
	RetryUnresolvedCount    int64  `json:"retry_unresolved_count"`
	DuplicateDeliveryCount  int64  `json:"duplicate_delivery_count"`
}

type extensionNotificationOutcomeGroupKey struct {
	extensionKey    string
	comparisonPhase string
	clusterID       uint
}

// ListExtensionShadowValidation returns historical, append-only shadow
// statistics. It is a diagnostics endpoint: it never reads or mutates active
// notification state and has no effect on the live Provider path.
func ListExtensionShadowValidation(c *gin.Context) {
	if database.DB == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database is not initialized"})
		return
	}
	now := time.Now().UTC()
	until, err := parseShadowValidationTime(c.Query("until"), now)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "until must be RFC3339"})
		return
	}
	since, err := parseShadowValidationTime(c.Query("since"), until.Add(-7*24*time.Hour))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "since must be RFC3339"})
		return
	}
	if since.After(until) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "since must not be after until"})
		return
	}

	query := database.DB.WithContext(c.Request.Context()).Model(&models.ExtensionShadowValidation{}).
		Where("compared_at >= ? AND compared_at <= ?", since.UTC(), until.UTC())
	if extensionKey := strings.TrimSpace(c.Query("extension_key")); extensionKey != "" {
		if _, ok := builtin.NewManagementRegistry().Get(extensionKey); !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "extension not found"})
			return
		}
		query = query.Where("extension_key = ?", extensionKey)
	}
	if ruleKey := strings.TrimSpace(c.Query("rule_key")); ruleKey != "" {
		query = query.Where("rule_key = ?", ruleKey)
	}
	if rawClusterID := strings.TrimSpace(c.Query("cluster_id")); rawClusterID != "" {
		clusterID, parseErr := strconv.ParseUint(rawClusterID, 10, 64)
		if parseErr != nil || uint64(uint(clusterID)) != clusterID {
			c.JSON(http.StatusBadRequest, gin.H{"error": "cluster_id must be a non-negative integer"})
			return
		}
		query = query.Where("cluster_id = ?", uint(clusterID))
	}
	var rows []models.ExtensionShadowValidation
	if err := query.Order("extension_key ASC, cluster_id ASC, comparison_phase ASC, compared_at ASC, id ASC").Find(&rows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load shadow validation statistics failed"})
		return
	}
	outcomeQuery := database.DB.WithContext(c.Request.Context()).Model(&models.ExtensionNotificationOutcome{}).
		Where("outcome_at >= ? AND outcome_at <= ?", since.UTC(), until.UTC())
	if extensionKey := strings.TrimSpace(c.Query("extension_key")); extensionKey != "" {
		outcomeQuery = outcomeQuery.Where("extension_key = ?", extensionKey)
	}
	if ruleKey := strings.TrimSpace(c.Query("rule_key")); ruleKey != "" {
		outcomeQuery = outcomeQuery.Where("rule_key = ?", ruleKey)
	}
	if rawClusterID := strings.TrimSpace(c.Query("cluster_id")); rawClusterID != "" {
		clusterID, parseErr := strconv.ParseUint(rawClusterID, 10, 64)
		if parseErr == nil && uint64(uint(clusterID)) == clusterID {
			outcomeQuery = outcomeQuery.Where("cluster_id = ?", uint(clusterID))
		}
	}
	var outcomeRows []models.ExtensionNotificationOutcome
	if err := outcomeQuery.Order("extension_key ASC, cluster_id ASC, comparison_phase ASC, outcome_at ASC, id ASC").Find(&outcomeRows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load notification outcomes failed"})
		return
	}

	groups := map[extensionShadowValidationGroupKey]*extensionShadowValidationAggregate{}
	for _, row := range rows {
		phase := strings.TrimSpace(row.ComparisonPhase)
		if phase == "" {
			phase = extensions.ShadowComparisonPhaseLegacyMixed
		}
		key := extensionShadowValidationGroupKey{extensionKey: row.ExtensionKey, comparisonPhase: phase, clusterID: row.ClusterID}
		item := groups[key]
		if item == nil {
			item = &extensionShadowValidationAggregate{
				ExtensionKey:          row.ExtensionKey,
				ComparisonPhase:       phase,
				ClusterID:             row.ClusterID,
				MismatchCounts:        makeShadowMismatchCountMap(extensions.ShadowMismatchTypes),
				HardMismatchCounts:    makeShadowMismatchCountMap(extensions.ShadowHardMismatchTypes),
				QualityMismatchCounts: makeShadowMismatchCountMap(extensions.ShadowQualityMismatchTypes),
				OtherMismatchCounts:   makeShadowMismatchCountMap(extensions.ShadowOtherMismatchTypes),
			}
			groups[key] = item
		}
		item.EvaluationCount += row.EvaluationCount
		item.ObjectCount += row.ObjectCount
		item.CandidateObjectCount += row.CandidateObjectCount
		item.EvaluatedObjectCount += row.EvaluatedObjectCount
		item.NotEvaluableObjectCount += row.NotEvaluableObjectCount
		item.MatchedObjectCount += row.MatchedObjectCount
		item.FiringObjectCount += row.FiringObjectCount
		item.RuleMatchCount += row.RuleMatchCount
		item.ShadowErrorCount += row.ShadowErrorCount
		item.LegacyErrorCount += row.LegacyErrorCount
		item.PartialDataCount += row.PartialDataCount
		item.ObjectPartialDataCount += row.ObjectPartialDataCount
		item.ClusterDegradedCount += row.ClusterDegradedCount
		item.ClusterFatalDataCount += row.ClusterFatalDataCount
		item.QueryFailureCount += row.QueryFailureCount
		item.ObjectQueryFailureCount += row.ObjectQueryFailureCount
		item.ClusterFatalQueryCount += row.ClusterFatalQueryCount
		for mismatchType, rawCount := range row.MismatchCounts {
			item.MismatchCounts[mismatchType] += shadowValidationCount(rawCount)
		}
		if len(row.HardMismatchCounts) > 0 || len(row.QualityMismatchCounts) > 0 || len(row.OtherMismatchCounts) > 0 {
			for mismatchType, rawCount := range row.HardMismatchCounts {
				item.HardMismatchCounts[mismatchType] += shadowValidationCount(rawCount)
			}
			for mismatchType, rawCount := range row.QualityMismatchCounts {
				item.QualityMismatchCounts[mismatchType] += shadowValidationCount(rawCount)
			}
			for mismatchType, rawCount := range row.OtherMismatchCounts {
				item.OtherMismatchCounts[mismatchType] += shadowValidationCount(rawCount)
			}
		} else {
			// Rows written before the split columns existed are classified from
			// the backwards-compatible aggregate map on read.
			for mismatchType, rawCount := range row.MismatchCounts {
				addShadowValidationClassCount(item, mismatchType, shadowValidationCount(rawCount))
			}
		}
	}

	items := make([]extensionShadowValidationAggregate, 0, len(groups))
	for _, item := range groups {
		items = append(items, *item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ExtensionKey != items[j].ExtensionKey {
			return items[i].ExtensionKey < items[j].ExtensionKey
		}
		if items[i].ClusterID != items[j].ClusterID {
			return items[i].ClusterID < items[j].ClusterID
		}
		return items[i].ComparisonPhase < items[j].ComparisonPhase
	})

	mismatches := make([]extensionShadowValidationMismatch, 0)
	for _, item := range items {
		keys := make([]string, 0, len(item.MismatchCounts))
		for mismatchType := range item.MismatchCounts {
			keys = append(keys, mismatchType)
		}
		sort.Strings(keys)
		for _, mismatchType := range keys {
			mismatches = append(mismatches, extensionShadowValidationMismatch{
				ExtensionKey: item.ExtensionKey, ComparisonPhase: item.ComparisonPhase, ClusterID: item.ClusterID,
				MismatchType: mismatchType, Class: extensions.ShadowMismatchClass(mismatchType), Count: item.MismatchCounts[mismatchType],
			})
		}
	}

	outcomeAggregates := aggregateExtensionNotificationOutcomes(outcomeRows, until.UTC())
	gateSelection := buildShadowGateSelection(rows, until.UTC())
	gateOutcomeRows := selectShadowGateOutcomeRows(outcomeRows)
	gateOutcomeAggregates := aggregateCurrentGateNotificationOutcomes(gateOutcomeRows, until.UTC(), gateSelection)
	gate := evaluateExtensionShadowValidationGateWithHealthWindow(
		gateSelection.Items,
		gateOutcomeAggregates,
		&gateSelection.Window,
	)
	c.JSON(http.StatusOK, gin.H{
		"from":                  since.UTC(),
		"to":                    until.UTC(),
		"items":                 items,
		"mismatches":            mismatches,
		"notification_outcomes": outcomeAggregates,
		"gate":                  gate,
	})
}

func buildShadowGateSelection(rows []models.ExtensionShadowValidation, until time.Time) shadowGateSelection {
	selection := shadowGateSelection{
		Items:      []extensionShadowValidationAggregate{},
		Window:     extensionShadowValidationHealthWindow{Strategy: "latest_consecutive_cycles", RequiredCycles: shadowGateRequiredCycles, Groups: []extensionShadowValidationHealthGroup{}},
		CycleTimes: map[extensionShadowValidationGroupKey]map[int64]struct{}{},
	}

	cyclesByKey := map[extensionShadowValidationCycleKey]*extensionShadowValidationCycle{}
	for _, row := range rows {
		phase := normalizeShadowValidationRowPhase(row.ComparisonPhase)
		if phase != extensions.ShadowComparisonPhasePreSend || row.ComparedAt.IsZero() {
			continue
		}
		comparedAt := row.ComparedAt.UTC()
		groupKey := extensionShadowValidationGroupKey{extensionKey: row.ExtensionKey, comparisonPhase: phase, clusterID: row.ClusterID}
		cycleKey := extensionShadowValidationCycleKey{groupKey: groupKey, comparedAt: comparedAt.UnixNano()}
		cycle := cyclesByKey[cycleKey]
		if cycle == nil {
			cycle = &extensionShadowValidationCycle{
				ComparedAt: comparedAt,
				Aggregate:  newShadowValidationAggregate(row.ExtensionKey, phase, row.ClusterID),
			}
			cyclesByKey[cycleKey] = cycle
		}
		addShadowValidationRow(&cycle.Aggregate, row)
	}

	cyclesByGroup := map[extensionShadowValidationGroupKey][]*extensionShadowValidationCycle{}
	for _, cycle := range cyclesByKey {
		cyclesByGroup[extensionShadowValidationGroupKey{
			extensionKey:    cycle.Aggregate.ExtensionKey,
			comparisonPhase: cycle.Aggregate.ComparisonPhase,
			clusterID:       cycle.Aggregate.ClusterID,
		}] = append(cyclesByGroup[extensionShadowValidationGroupKey{
			extensionKey:    cycle.Aggregate.ExtensionKey,
			comparisonPhase: cycle.Aggregate.ComparisonPhase,
			clusterID:       cycle.Aggregate.ClusterID,
		}], cycle)
	}

	groupKeys := make([]extensionShadowValidationGroupKey, 0, len(cyclesByGroup))
	for key := range cyclesByGroup {
		groupKeys = append(groupKeys, key)
	}
	sort.Slice(groupKeys, func(i, j int) bool {
		if groupKeys[i].extensionKey != groupKeys[j].extensionKey {
			return groupKeys[i].extensionKey < groupKeys[j].extensionKey
		}
		if groupKeys[i].clusterID != groupKeys[j].clusterID {
			return groupKeys[i].clusterID < groupKeys[j].clusterID
		}
		return groupKeys[i].comparisonPhase < groupKeys[j].comparisonPhase
	})

	for _, groupKey := range groupKeys {
		cycles := cyclesByGroup[groupKey]
		sort.Slice(cycles, func(i, j int) bool {
			return cycles[i].ComparedAt.After(cycles[j].ComparedAt)
		})
		selected := cycles
		if len(selected) > shadowGateRequiredCycles {
			selected = selected[:shadowGateRequiredCycles]
		}

		selection.CycleTimes[groupKey] = map[int64]struct{}{}
		current := newShadowValidationAggregate(groupKey.extensionKey, groupKey.comparisonPhase, groupKey.clusterID)
		healthyCycles := 0
		for _, cycle := range selected {
			selection.CycleTimes[groupKey][cycle.ComparedAt.UnixNano()] = struct{}{}
			mergeShadowValidationAggregate(&current, cycle.Aggregate)
			if shadowValidationCycleHealthy(cycle.Aggregate) {
				healthyCycles++
			}
		}

		group := extensionShadowValidationHealthGroup{
			ExtensionKey:    groupKey.extensionKey,
			ComparisonPhase: groupKey.comparisonPhase,
			ClusterID:       groupKey.clusterID,
			RequiredCycles:  shadowGateRequiredCycles,
			ObservedCycles:  len(selected),
			HealthyCycles:   healthyCycles,
			Complete:        len(selected) == shadowGateRequiredCycles,
		}
		if len(selected) > 0 {
			oldest := selected[len(selected)-1].ComparedAt.UTC()
			newest := selected[0].ComparedAt.UTC()
			group.From = timePointer(oldest)
			group.To = timePointer(newest)
			if maxAge := shadowGateMaxAge(selected); maxAge > 0 {
				group.MaxAgeSeconds = int64(maxAge / time.Second)
				if until.Sub(newest) > maxAge {
					group.Stale = true
					group.Complete = false
				}
			}
		}
		if len(selected) < shadowGateRequiredCycles {
			selection.Window.InsufficientCycles = true
		}
		if group.Stale {
			selection.Window.StaleData = true
		}
		if !group.Complete {
			selection.Window.Complete = false
		}
		selection.Window.Groups = append(selection.Window.Groups, group)
		selection.Items = append(selection.Items, current)
		updateShadowGateWindowBounds(&selection.Window, group.From, group.To)
	}

	if len(selection.Window.Groups) > 0 {
		selection.Window.Complete = !selection.Window.InsufficientCycles && !selection.Window.StaleData
	} else {
		selection.Window.Complete = false
		selection.Window.InsufficientCycles = true
	}
	return selection
}

func normalizeShadowValidationRowPhase(raw string) string {
	phase := strings.TrimSpace(raw)
	if phase == "" {
		return extensions.ShadowComparisonPhaseLegacyMixed
	}
	return phase
}

func newShadowValidationAggregate(extensionKey, comparisonPhase string, clusterID uint) extensionShadowValidationAggregate {
	return extensionShadowValidationAggregate{
		ExtensionKey:          extensionKey,
		ComparisonPhase:       comparisonPhase,
		ClusterID:             clusterID,
		MismatchCounts:        makeShadowMismatchCountMap(extensions.ShadowMismatchTypes),
		HardMismatchCounts:    makeShadowMismatchCountMap(extensions.ShadowHardMismatchTypes),
		QualityMismatchCounts: makeShadowMismatchCountMap(extensions.ShadowQualityMismatchTypes),
		OtherMismatchCounts:   makeShadowMismatchCountMap(extensions.ShadowOtherMismatchTypes),
	}
}

func addShadowValidationRow(item *extensionShadowValidationAggregate, row models.ExtensionShadowValidation) {
	if item == nil {
		return
	}
	item.EvaluationCount += row.EvaluationCount
	item.ObjectCount += row.ObjectCount
	item.CandidateObjectCount += row.CandidateObjectCount
	item.EvaluatedObjectCount += row.EvaluatedObjectCount
	item.NotEvaluableObjectCount += row.NotEvaluableObjectCount
	item.MatchedObjectCount += row.MatchedObjectCount
	item.FiringObjectCount += row.FiringObjectCount
	item.RuleMatchCount += row.RuleMatchCount
	item.ShadowErrorCount += row.ShadowErrorCount
	item.LegacyErrorCount += row.LegacyErrorCount
	item.PartialDataCount += row.PartialDataCount
	item.QueryFailureCount += row.QueryFailureCount
	for mismatchType, rawCount := range row.MismatchCounts {
		item.MismatchCounts[mismatchType] += shadowValidationCount(rawCount)
	}
	if len(row.HardMismatchCounts) > 0 || len(row.QualityMismatchCounts) > 0 || len(row.OtherMismatchCounts) > 0 {
		for mismatchType, rawCount := range row.HardMismatchCounts {
			item.HardMismatchCounts[mismatchType] += shadowValidationCount(rawCount)
		}
		for mismatchType, rawCount := range row.QualityMismatchCounts {
			item.QualityMismatchCounts[mismatchType] += shadowValidationCount(rawCount)
		}
		for mismatchType, rawCount := range row.OtherMismatchCounts {
			item.OtherMismatchCounts[mismatchType] += shadowValidationCount(rawCount)
		}
	} else {
		for mismatchType, rawCount := range row.MismatchCounts {
			addShadowValidationClassCount(item, mismatchType, shadowValidationCount(rawCount))
		}
	}
}

func mergeShadowValidationAggregate(dst *extensionShadowValidationAggregate, src extensionShadowValidationAggregate) {
	if dst == nil {
		return
	}
	dst.EvaluationCount += src.EvaluationCount
	dst.ObjectCount += src.ObjectCount
	dst.CandidateObjectCount += src.CandidateObjectCount
	dst.EvaluatedObjectCount += src.EvaluatedObjectCount
	dst.NotEvaluableObjectCount += src.NotEvaluableObjectCount
	dst.MatchedObjectCount += src.MatchedObjectCount
	dst.FiringObjectCount += src.FiringObjectCount
	dst.RuleMatchCount += src.RuleMatchCount
	dst.ShadowErrorCount += src.ShadowErrorCount
	dst.LegacyErrorCount += src.LegacyErrorCount
	dst.PartialDataCount += src.PartialDataCount
	dst.ObjectPartialDataCount += src.ObjectPartialDataCount
	dst.ClusterDegradedCount += src.ClusterDegradedCount
	dst.ClusterFatalDataCount += src.ClusterFatalDataCount
	dst.QueryFailureCount += src.QueryFailureCount
	dst.ObjectQueryFailureCount += src.ObjectQueryFailureCount
	dst.ClusterFatalQueryCount += src.ClusterFatalQueryCount
	mergeShadowCountMap(dst.MismatchCounts, src.MismatchCounts)
	mergeShadowCountMap(dst.HardMismatchCounts, src.HardMismatchCounts)
	mergeShadowCountMap(dst.QualityMismatchCounts, src.QualityMismatchCounts)
	mergeShadowCountMap(dst.OtherMismatchCounts, src.OtherMismatchCounts)
}

func mergeShadowCountMap(dst, src map[string]int64) {
	for key, value := range src {
		dst[key] += value
	}
}

func shadowValidationCycleHealthy(item extensionShadowValidationAggregate) bool {
	for _, count := range item.MismatchCounts {
		if count > 0 {
			return false
		}
	}
	return item.ShadowErrorCount == 0 && item.LegacyErrorCount == 0 && !shadowValidationQualityFatal(item)
}

func shadowValidationQualityFatal(item extensionShadowValidationAggregate) bool {
	if item.ClusterFatalDataCount > 0 || item.ClusterFatalQueryCount > 0 {
		return true
	}
	// Older rows do not have scoped-quality columns. Keep them fail-closed
	// until a newer row proves whether the partial/query result was local.
	if item.PartialDataCount > 0 && item.ObjectPartialDataCount == 0 && item.ClusterDegradedCount == 0 {
		return true
	}
	if item.QueryFailureCount > 0 && item.ObjectQueryFailureCount == 0 {
		return true
	}
	return false
}

func shadowGateMaxAge(cycles []*extensionShadowValidationCycle) time.Duration {
	if len(cycles) < 2 {
		return 0
	}
	maxInterval := time.Duration(0)
	for index := 1; index < len(cycles); index++ {
		interval := cycles[index-1].ComparedAt.Sub(cycles[index].ComparedAt)
		if interval > maxInterval {
			maxInterval = interval
		}
	}
	if maxInterval <= 0 {
		return 0
	}
	return maxInterval * shadowGateRequiredCycles
}

func updateShadowGateWindowBounds(window *extensionShadowValidationHealthWindow, from, to *time.Time) {
	if window == nil {
		return
	}
	if from != nil && (window.From == nil || from.Before(*window.From)) {
		value := from.UTC()
		window.From = &value
	}
	if to != nil && (window.To == nil || to.After(*window.To)) {
		value := to.UTC()
		window.To = &value
	}
}

func selectShadowGateOutcomeRows(rows []models.ExtensionNotificationOutcome) []models.ExtensionNotificationOutcome {
	selected := make([]models.ExtensionNotificationOutcome, 0)
	for _, row := range rows {
		if strings.TrimSpace(row.ComparisonPhase) != extensions.ShadowComparisonPhasePreSend {
			continue
		}
		// Keep all pre-send outcome attempts in the requested history range so
		// a later success can resolve an earlier failure. The current gate
		// aggregator decides whether the latest unresolved result is in the
		// health window or is an outstanding retry that must still block.
		selected = append(selected, row)
	}
	return selected
}

// aggregateCurrentGateNotificationOutcomes evaluates only the latest outcome
// for each idempotency key in the selected health cycles. A failed attempt that
// was followed by a successful retry remains in the historical aggregate, but
// is not a current delivery failure.
func aggregateCurrentGateNotificationOutcomes(rows []models.ExtensionNotificationOutcome, now time.Time, selection shadowGateSelection) []extensionNotificationOutcomeAggregate {
	type currentRollup struct {
		item       *extensionNotificationOutcomeAggregate
		latest     map[string]models.ExtensionNotificationOutcome
		successIDs map[string]map[uint]struct{}
	}
	groups := map[extensionNotificationOutcomeGroupKey]*currentRollup{}
	for _, row := range rows {
		phase := strings.TrimSpace(row.ComparisonPhase)
		if phase != extensions.ShadowComparisonPhasePreSend {
			continue
		}
		key := extensionNotificationOutcomeGroupKey{extensionKey: row.ExtensionKey, comparisonPhase: phase, clusterID: row.ClusterID}
		current := groups[key]
		if current == nil {
			current = &currentRollup{
				item:       &extensionNotificationOutcomeAggregate{ExtensionKey: row.ExtensionKey, ComparisonPhase: phase, ClusterID: row.ClusterID},
				latest:     map[string]models.ExtensionNotificationOutcome{},
				successIDs: map[string]map[uint]struct{}{},
			}
			groups[key] = current
		}
		item := current.item
		item.OutcomeCount++
		if strings.EqualFold(strings.TrimSpace(row.DeliveryStatus), "success") && shadowGateOutcomeInCurrentWindow(row, selection) {
			item.DeliverySuccessCount++
			if row.DeliveryID > 0 {
				if current.successIDs[row.IdempotencyKey] == nil {
					current.successIDs[row.IdempotencyKey] = map[uint]struct{}{}
				}
				current.successIDs[row.IdempotencyKey][row.DeliveryID] = struct{}{}
			}
		}
		identity := strings.TrimSpace(row.IdempotencyKey)
		if identity == "" {
			identity = fmt.Sprintf("outcome:%d", row.ID)
		}
		previous, exists := current.latest[identity]
		if !exists || previous.OutcomeAt.Before(row.OutcomeAt) || (previous.OutcomeAt.Equal(row.OutcomeAt) && previous.ID < row.ID) {
			current.latest[identity] = row
		}
	}

	for _, current := range groups {
		for _, latest := range current.latest {
			inCurrentWindow := shadowGateOutcomeInCurrentWindow(latest, selection)
			retryOutstanding := latest.NextRetryAt != nil && (strings.EqualFold(strings.TrimSpace(latest.DeliveryStatus), "failed") || !strings.EqualFold(strings.TrimSpace(latest.PreparationStatus), "success"))
			if !strings.EqualFold(strings.TrimSpace(latest.PreparationStatus), "success") && (inCurrentWindow || retryOutstanding) {
				current.item.PreparationFailureCount++
			}
			if latest.SenderCalled && strings.EqualFold(strings.TrimSpace(latest.DeliveryStatus), "failed") && (inCurrentWindow || retryOutstanding) {
				current.item.SenderFailureCount++
			}
			if retryOutstanding {
				if latest.NextRetryAt.After(now) {
					current.item.RetryPendingCount++
				} else {
					current.item.RetryUnresolvedCount++
				}
			}
		}
		for _, deliveryIDs := range current.successIDs {
			if len(deliveryIDs) > 1 {
				current.item.DuplicateDeliveryCount += int64(len(deliveryIDs) - 1)
			}
		}
	}

	items := make([]extensionNotificationOutcomeAggregate, 0, len(groups))
	for _, current := range groups {
		items = append(items, *current.item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ExtensionKey != items[j].ExtensionKey {
			return items[i].ExtensionKey < items[j].ExtensionKey
		}
		if items[i].ClusterID != items[j].ClusterID {
			return items[i].ClusterID < items[j].ClusterID
		}
		return items[i].ComparisonPhase < items[j].ComparisonPhase
	})
	return items
}

func shadowGateOutcomeInCurrentWindow(row models.ExtensionNotificationOutcome, selection shadowGateSelection) bool {
	groupKey := extensionShadowValidationGroupKey{extensionKey: row.ExtensionKey, comparisonPhase: row.ComparisonPhase, clusterID: row.ClusterID}
	cycleTimes := selection.CycleTimes[groupKey]
	if cycleTimes == nil {
		return false
	}
	_, ok := cycleTimes[row.ComparedAt.UTC().UnixNano()]
	return ok
}

func parseShadowValidationTime(raw string, fallback time.Time) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback.UTC(), nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

func shadowValidationCount(raw any) int64 {
	switch value := raw.(type) {
	case int:
		return int64(value)
	case int8:
		return int64(value)
	case int16:
		return int64(value)
	case int32:
		return int64(value)
	case int64:
		return value
	case uint:
		return int64(value)
	case uint8:
		return int64(value)
	case uint16:
		return int64(value)
	case uint32:
		return int64(value)
	case uint64:
		return int64(value)
	case float32:
		return int64(value)
	case float64:
		return int64(value)
	default:
		return 0
	}
}

func evaluateExtensionShadowValidationGate(items []extensionShadowValidationAggregate) extensionShadowValidationGate {
	return evaluateExtensionShadowValidationGateWithOutcomes(items, nil)
}

// evaluateExtensionShadowValidationGateWithOutcomes applies equivalence gates
// only to comparable pre-send snapshots. Historical legacy_mixed rows remain
// visible in the API, but their mixed-phase mismatch counts cannot be used to
// decide a current pre-send comparison gate.
func evaluateExtensionShadowValidationGateWithOutcomes(items []extensionShadowValidationAggregate, outcomes []extensionNotificationOutcomeAggregate) extensionShadowValidationGate {
	return evaluateExtensionShadowValidationGateWithHealthWindow(items, outcomes, nil)
}

func evaluateExtensionShadowValidationGateWithHealthWindow(items []extensionShadowValidationAggregate, outcomes []extensionNotificationOutcomeAggregate, healthWindow *extensionShadowValidationHealthWindow) extensionShadowValidationGate {
	gate := extensionShadowValidationGate{ComparablePhase: extensions.ShadowComparisonPhasePreSend}
	if healthWindow != nil {
		windowCopy := *healthWindow
		gate.HealthWindow = &windowCopy
		applyShadowHealthWindowGate(&gate, windowCopy)
	}
	if len(items) == 0 {
		gate.NoData = true
		gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "NO_SHADOW_DATA")
		applyNotificationOutcomeGate(&gate, outcomes)
		return gate
	}
	comparable := make([]extensionShadowValidationAggregate, 0, len(items))
	for index := range items {
		backfillShadowMismatchClasses(&items[index])
		if shadowValidationAggregatePhase(items[index]) == extensions.ShadowComparisonPhasePreSend {
			comparable = append(comparable, items[index])
		} else {
			gate.ExcludedNonComparableRows++
		}
	}
	if len(comparable) == 0 {
		gate.NoData = true
		gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "NO_PRE_SEND_SHADOW_DATA")
		applyNotificationOutcomeGate(&gate, outcomes)
		return gate
	}

	hardGateTypes := []string{
		extensions.ShadowMismatchRuleResult,
		extensions.ShadowMismatchObjectSet,
		extensions.ShadowMismatchStateTransition,
		extensions.ShadowMismatchCooldown,
		extensions.ShadowMismatchDedup,
		extensions.ShadowMismatchQuotaScope,
		extensions.ShadowMismatchGrouping,
		extensions.ShadowMismatchRecipient,
	}
	allMismatchTypes := append([]string(nil), extensions.ShadowMismatchTypes...)
	seenTypes := map[string]struct{}{}
	for _, mismatchType := range allMismatchTypes {
		seenTypes[mismatchType] = struct{}{}
	}
	hardPassed := true
	for _, item := range comparable {
		for mismatchType, count := range item.MismatchCounts {
			if count <= 0 {
				continue
			}
			if _, exists := seenTypes[mismatchType]; !exists {
				allMismatchTypes = append(allMismatchTypes, mismatchType)
				seenTypes[mismatchType] = struct{}{}
			}
		}
		for _, mismatchType := range hardGateTypes {
			if item.HardMismatchCounts[mismatchType] > 0 {
				hardPassed = false
			}
		}
	}
	for _, mismatchType := range allMismatchTypes {
		for _, item := range comparable {
			if item.MismatchCounts[mismatchType] > 0 {
				gate.BlockingMismatchTypes = appendUniqueShadowString(gate.BlockingMismatchTypes, mismatchType)
				break
			}
		}
	}
	for _, item := range comparable {
		if item.QualityMismatchCounts[extensions.ShadowMismatchDataQuality] > 0 {
			gate.DataReviewRequired = appendUniqueShadowString(gate.DataReviewRequired, extensions.ShadowMismatchDataQuality)
		}
		if item.QualityMismatchCounts[extensions.ShadowMismatchTimestamp] > 0 {
			gate.DataReviewRequired = appendUniqueShadowString(gate.DataReviewRequired, extensions.ShadowMismatchTimestamp)
		}
		if item.ShadowErrorCount > 0 {
			gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "SHADOW_ERROR")
		}
		if item.LegacyErrorCount > 0 {
			gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "LEGACY_ERROR")
		}
		if item.ObjectPartialDataCount > 0 {
			gate.QualityWarnings = appendUniqueShadowString(gate.QualityWarnings, "OBJECT_PARTIAL_DATA")
			gate.QualityWarnings = appendUniqueShadowString(gate.QualityWarnings, "CLUSTER_DEGRADED")
		}
		if shadowValidationQualityFatal(item) {
			gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "PARTIAL_DATA")
		}
		if item.ObjectQueryFailureCount > 0 {
			gate.QualityWarnings = appendUniqueShadowString(gate.QualityWarnings, "OBJECT_QUERY_FAILURE")
		}
		if item.ClusterFatalQueryCount > 0 || (item.QueryFailureCount > 0 && item.ObjectQueryFailureCount == 0) {
			gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "QUERY_FAILURE")
		}
	}
	gate.CurrentMismatchCounts = makeShadowMismatchCountMap(extensions.ShadowMismatchTypes)
	for _, item := range comparable {
		mergeShadowCountMap(gate.CurrentMismatchCounts, item.MismatchCounts)
		gate.CurrentShadowErrorCount += item.ShadowErrorCount
		gate.CurrentLegacyErrorCount += item.LegacyErrorCount
		gate.CurrentPartialDataCount += item.PartialDataCount
		gate.CurrentObjectPartialDataCount += item.ObjectPartialDataCount
		gate.CurrentClusterDegradedCount += item.ClusterDegradedCount
		gate.CurrentClusterFatalDataCount += item.ClusterFatalDataCount
		gate.CurrentQueryFailureCount += item.QueryFailureCount
		gate.CurrentObjectQueryFailureCount += item.ObjectQueryFailureCount
		gate.CurrentClusterFatalQueryCount += item.ClusterFatalQueryCount
	}
	applyNotificationOutcomeGate(&gate, outcomes)
	sort.Strings(gate.BlockingMismatchTypes)
	sort.Strings(gate.DataReviewRequired)
	sort.Strings(gate.OperationalReviewReasons)
	sort.Strings(gate.QualityWarnings)
	gate.HardGatePassed = hardPassed
	gate.Eligible = hardPassed && len(gate.BlockingMismatchTypes) == 0 && len(gate.DataReviewRequired) == 0 && len(gate.OperationalReviewReasons) == 0
	return gate
}

func applyShadowHealthWindowGate(gate *extensionShadowValidationGate, window extensionShadowValidationHealthWindow) {
	if gate == nil {
		return
	}
	if window.InsufficientCycles {
		gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "INSUFFICIENT_HEALTHY_WINDOW")
	}
	if window.StaleData {
		gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "STALE_SHADOW_DATA")
	}
}

func shadowValidationAggregatePhase(item extensionShadowValidationAggregate) string {
	phase := strings.TrimSpace(item.ComparisonPhase)
	if phase == "" {
		// Unit callers that construct the aggregate directly predate the phase
		// column. Treat that zero value as the current comparable phase; rows read
		// from PostgreSQL are normalized to legacy_mixed before reaching here.
		return extensions.ShadowComparisonPhasePreSend
	}
	return phase
}

func applyNotificationOutcomeGate(gate *extensionShadowValidationGate, outcomes []extensionNotificationOutcomeAggregate) {
	if gate == nil {
		return
	}
	for _, outcome := range outcomes {
		if strings.TrimSpace(outcome.ComparisonPhase) != "" && outcome.ComparisonPhase != extensions.ShadowComparisonPhasePreSend {
			gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "NON_COMPARABLE_NOTIFICATION_OUTCOME")
			continue
		}
		gate.NotificationPreparationFailures += outcome.PreparationFailureCount
		gate.NotificationSenderFailures += outcome.SenderFailureCount
		gate.DuplicateNotificationCount += outcome.DuplicateDeliveryCount
		gate.RetryPendingCount += outcome.RetryPendingCount
		gate.RetryUnresolvedCount += outcome.RetryUnresolvedCount
	}
	if gate.NotificationPreparationFailures > 0 {
		gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "NOTIFICATION_PREPARATION_FAILURE")
	}
	if gate.NotificationSenderFailures > 0 {
		gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "NOTIFICATION_SENDER_FAILURE")
	}
	if gate.DuplicateNotificationCount > 0 {
		gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "DUPLICATE_NOTIFICATION")
	}
	if gate.RetryPendingCount > 0 {
		gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "RETRY_PENDING")
	}
	if gate.RetryUnresolvedCount > 0 {
		gate.OperationalReviewReasons = appendUniqueShadowString(gate.OperationalReviewReasons, "RETRY_NOT_CONVERGED")
	}
}

func aggregateExtensionNotificationOutcomes(rows []models.ExtensionNotificationOutcome, now time.Time) []extensionNotificationOutcomeAggregate {
	type rollup struct {
		item       *extensionNotificationOutcomeAggregate
		latest     map[string]models.ExtensionNotificationOutcome
		successIDs map[string]map[uint]struct{}
	}
	groups := map[extensionNotificationOutcomeGroupKey]*rollup{}
	for _, row := range rows {
		phase := strings.TrimSpace(row.ComparisonPhase)
		if phase == "" {
			phase = "legacy_only"
		}
		key := extensionNotificationOutcomeGroupKey{extensionKey: row.ExtensionKey, comparisonPhase: phase, clusterID: row.ClusterID}
		current := groups[key]
		if current == nil {
			current = &rollup{
				item:       &extensionNotificationOutcomeAggregate{ExtensionKey: row.ExtensionKey, ComparisonPhase: phase, ClusterID: row.ClusterID},
				latest:     map[string]models.ExtensionNotificationOutcome{},
				successIDs: map[string]map[uint]struct{}{},
			}
			groups[key] = current
		}
		item := current.item
		item.OutcomeCount++
		if !strings.EqualFold(strings.TrimSpace(row.PreparationStatus), "success") {
			item.PreparationFailureCount++
		}
		if row.SenderCalled && strings.EqualFold(strings.TrimSpace(row.DeliveryStatus), "failed") {
			item.SenderFailureCount++
		}
		if strings.EqualFold(strings.TrimSpace(row.DeliveryStatus), "success") {
			item.DeliverySuccessCount++
			if row.DeliveryID > 0 {
				if current.successIDs[row.IdempotencyKey] == nil {
					current.successIDs[row.IdempotencyKey] = map[uint]struct{}{}
				}
				current.successIDs[row.IdempotencyKey][row.DeliveryID] = struct{}{}
			}
		}
		if row.NextRetryAt != nil && row.NextRetryAt.After(now) && strings.EqualFold(strings.TrimSpace(row.DeliveryStatus), "failed") {
			item.RetryPendingCount++
		}
		if row.IdempotencyKey != "" {
			previous, exists := current.latest[row.IdempotencyKey]
			if !exists || previous.OutcomeAt.Before(row.OutcomeAt) || (previous.OutcomeAt.Equal(row.OutcomeAt) && previous.ID < row.ID) {
				current.latest[row.IdempotencyKey] = row
			}
		}
	}
	for _, current := range groups {
		for _, latest := range current.latest {
			if strings.EqualFold(strings.TrimSpace(latest.DeliveryStatus), "failed") && latest.NextRetryAt != nil && !latest.NextRetryAt.After(now) {
				current.item.RetryUnresolvedCount++
			}
		}
		for _, deliveryIDs := range current.successIDs {
			if len(deliveryIDs) > 1 {
				current.item.DuplicateDeliveryCount += int64(len(deliveryIDs) - 1)
			}
		}
	}
	items := make([]extensionNotificationOutcomeAggregate, 0, len(groups))
	for _, current := range groups {
		items = append(items, *current.item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ExtensionKey != items[j].ExtensionKey {
			return items[i].ExtensionKey < items[j].ExtensionKey
		}
		if items[i].ClusterID != items[j].ClusterID {
			return items[i].ClusterID < items[j].ClusterID
		}
		return items[i].ComparisonPhase < items[j].ComparisonPhase
	})
	return items
}

func makeShadowMismatchCountMap(categories []string) map[string]int64 {
	counts := make(map[string]int64, len(categories))
	for _, category := range categories {
		counts[category] = 0
	}
	return counts
}

func addShadowValidationClassCount(item *extensionShadowValidationAggregate, category string, count int64) {
	if item == nil || count == 0 {
		return
	}
	switch extensions.ShadowMismatchClass(category) {
	case extensions.ShadowMismatchClassHardLogic:
		if item.HardMismatchCounts == nil {
			item.HardMismatchCounts = map[string]int64{}
		}
		item.HardMismatchCounts[category] += count
	case extensions.ShadowMismatchClassQuality:
		if item.QualityMismatchCounts == nil {
			item.QualityMismatchCounts = map[string]int64{}
		}
		item.QualityMismatchCounts[category] += count
	default:
		if item.OtherMismatchCounts == nil {
			item.OtherMismatchCounts = map[string]int64{}
		}
		item.OtherMismatchCounts[category] += count
	}
}

func backfillShadowMismatchClasses(item *extensionShadowValidationAggregate) {
	if item == nil {
		return
	}
	for category, count := range item.MismatchCounts {
		if count <= 0 {
			continue
		}
		classifiedCount := int64(0)
		switch extensions.ShadowMismatchClass(category) {
		case extensions.ShadowMismatchClassHardLogic:
			classifiedCount = item.HardMismatchCounts[category]
		case extensions.ShadowMismatchClassQuality:
			classifiedCount = item.QualityMismatchCounts[category]
		default:
			classifiedCount = item.OtherMismatchCounts[category]
		}
		if classifiedCount == 0 {
			addShadowValidationClassCount(item, category, count)
		}
	}
}

func appendUniqueShadowString(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}
