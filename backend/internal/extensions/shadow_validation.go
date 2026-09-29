package extensions

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ShadowValidationSummary is the append-only diagnostic contribution of one
// complete extension evaluation. Condition, state, and notification shadow
// phases are folded into the same cluster buckets so the cutover report has a
// single source of truth. It does not participate in active state or delivery
// decisions.
type ShadowValidationSummary struct {
	ExtensionKey    string
	RuleKey         string
	ComparisonPhase string
	ComparedAt      time.Time
	EvaluationID    string
	EvaluatedAt     time.Time
	SnapshotCutoff  time.Time
	Clusters        []ShadowClusterStats
}

// ShadowValidationStore persists historical shadow contributions separately
// from ExtensionState. The latter is intentionally a current-state table and
// cannot answer evaluation-window statistics after rows are overwritten.
type ShadowValidationStore interface {
	RecordShadowValidation(context.Context, ShadowValidationSummary) error
}

type ShadowValidationRetentionStore interface {
	CleanupShadowValidation(context.Context, string, time.Time, int) error
}

func (summary ShadowValidationSummary) Validate() error {
	if strings.TrimSpace(summary.ExtensionKey) == "" || strings.TrimSpace(summary.RuleKey) == "" {
		return fmt.Errorf("shadow validation extension_key and rule_key are required")
	}
	if summary.ComparisonPhase != "" && normalizeShadowComparisonPhase(summary.ComparisonPhase) == "" {
		return fmt.Errorf("unsupported shadow comparison phase: %s", summary.ComparisonPhase)
	}
	if summary.ComparedAt.IsZero() {
		return fmt.Errorf("shadow validation compared_at is required")
	}
	seen := map[uint]struct{}{}
	for _, cluster := range summary.Clusters {
		if _, exists := seen[cluster.ClusterID]; exists {
			return fmt.Errorf("duplicate shadow validation cluster: %d", cluster.ClusterID)
		}
		seen[cluster.ClusterID] = struct{}{}
		if cluster.EvaluationCount < 0 || cluster.ObjectCount < 0 || cluster.CandidateObjectCount < 0 || cluster.EvaluatedObjectCount < 0 || cluster.NotEvaluableObjectCount < 0 || cluster.MatchedObjectCount < 0 || cluster.FiringObjectCount < 0 || cluster.RuleMatchCount < 0 || cluster.PartialDataCount < 0 || cluster.ObjectPartialDataCount < 0 || cluster.ClusterDegradedCount < 0 || cluster.ClusterFatalDataCount < 0 || cluster.QueryFailureCount < 0 || cluster.ObjectQueryFailureCount < 0 || cluster.ClusterFatalQueryCount < 0 || cluster.ShadowErrorCount < 0 || cluster.LegacyErrorCount < 0 {
			return fmt.Errorf("shadow validation counts cannot be negative")
		}
		for _, counts := range []map[string]int64{
			cluster.MismatchCounts,
			cluster.HardMismatchCounts,
			cluster.QualityMismatchCounts,
			cluster.OtherMismatchCounts,
		} {
			for category, count := range counts {
				if strings.TrimSpace(category) == "" || count < 0 {
					return fmt.Errorf("shadow validation mismatch count is invalid")
				}
			}
		}
	}
	return nil
}

// BuildShadowValidationSummary combines all shadow phases without changing
// any of their decisions. A category is counted at the granularity at which
// that phase compares it: object condition/state comparisons or notification
// groups.
func BuildShadowValidationSummary(condition ShadowEvaluationResult, state *StateShadowEvaluationResult, notification *NotificationShadowResult) (ShadowValidationSummary, error) {
	if err := condition.Validate(); err != nil {
		return ShadowValidationSummary{}, err
	}
	summary := ShadowValidationSummary{
		ExtensionKey:    condition.ExtensionKey,
		RuleKey:         condition.RuleKey,
		ComparisonPhase: normalizedShadowResultPhase(condition.ComparisonPhase),
		ComparedAt:      condition.ComparedAt.UTC(),
		EvaluationID:    condition.EvaluationID,
		EvaluatedAt:     condition.EvaluatedAt.UTC(),
		SnapshotCutoff:  condition.SnapshotCutoff.UTC(),
		Clusters:        cloneShadowClusterStats(condition.ClusterStats),
	}
	byCluster := make(map[uint]int, len(summary.Clusters))
	for index := range summary.Clusters {
		cluster := &summary.Clusters[index]
		ensureShadowMismatchMaps(cluster)
		byCluster[cluster.ClusterID] = index
	}
	ensure := func(clusterID uint) *ShadowClusterStats {
		if index, exists := byCluster[clusterID]; exists {
			ensureShadowMismatchMaps(&summary.Clusters[index])
			return &summary.Clusters[index]
		}
		{
			cluster := newShadowClusterStats(clusterID)
			cluster.EvaluationCount = 0
			summary.Clusters = append(summary.Clusters, *cluster)
			index := len(summary.Clusters) - 1
			byCluster[clusterID] = index
			return &summary.Clusters[index]
		}
	}
	addCategories := func(clusterID uint, categories []string) {
		cluster := ensure(clusterID)
		for _, category := range categories {
			if strings.TrimSpace(category) != "" {
				addShadowClusterMismatch(cluster, category)
			}
		}
	}
	if state != nil {
		if err := state.Validate(); err != nil {
			return ShadowValidationSummary{}, err
		}
		for _, object := range state.Objects {
			clusterID := shadowIdentityClusterID(object.ObjectIdentity)
			addCategories(clusterID, object.MismatchCategories)
		}
	}
	if notification != nil {
		if err := notification.Validate(); err != nil {
			return ShadowValidationSummary{}, err
		}
		for _, group := range notification.Groups {
			clusterID := group.Shadow.ClusterID
			if clusterID == 0 {
				clusterID = group.Legacy.ClusterID
			}
			addCategories(clusterID, group.MismatchCategories)
		}
	}
	if len(summary.Clusters) == 0 {
		ensure(0)
	}
	for index := range summary.Clusters {
		nilEmptyShadowMismatchMaps(&summary.Clusters[index])
	}
	sort.Slice(summary.Clusters, func(i, j int) bool { return summary.Clusters[i].ClusterID < summary.Clusters[j].ClusterID })
	if err := summary.Validate(); err != nil {
		return ShadowValidationSummary{}, err
	}
	return summary, nil
}

func (summary *ShadowValidationSummary) AddError(clusterID uint, side ShadowErrorSide) {
	if summary == nil {
		return
	}
	if clusterID == 0 {
		knownCluster := false
		for _, cluster := range summary.Clusters {
			if cluster.ClusterID != 0 {
				knownCluster = true
				break
			}
		}
		if knownCluster {
			for index := range summary.Clusters {
				if summary.Clusters[index].ClusterID == 0 {
					continue
				}
				if side == ShadowErrorLegacy {
					summary.Clusters[index].LegacyErrorCount++
				} else {
					summary.Clusters[index].ShadowErrorCount++
				}
			}
			return
		}
	}
	for index := range summary.Clusters {
		if summary.Clusters[index].ClusterID == clusterID {
			if side == ShadowErrorLegacy {
				summary.Clusters[index].LegacyErrorCount++
			} else {
				summary.Clusters[index].ShadowErrorCount++
			}
			return
		}
	}
	cluster := ShadowClusterStats{ClusterID: clusterID}
	if side == ShadowErrorLegacy {
		cluster.LegacyErrorCount = 1
	} else {
		cluster.ShadowErrorCount = 1
	}
	summary.Clusters = append(summary.Clusters, cluster)
	sort.Slice(summary.Clusters, func(i, j int) bool { return summary.Clusters[i].ClusterID < summary.Clusters[j].ClusterID })
}

func (summary *ShadowValidationSummary) AddQueryFailure(clusterID uint) {
	if summary == nil {
		return
	}
	apply := func(cluster *ShadowClusterStats) {
		cluster.PartialDataCount++
		cluster.ClusterFatalDataCount++
		cluster.QueryFailureCount++
		cluster.ClusterFatalQueryCount++
	}
	if clusterID == 0 {
		knownCluster := false
		for _, cluster := range summary.Clusters {
			if cluster.ClusterID != 0 {
				knownCluster = true
				break
			}
		}
		if knownCluster {
			for index := range summary.Clusters {
				if summary.Clusters[index].ClusterID != 0 {
					apply(&summary.Clusters[index])
				}
			}
			return
		}
	}
	for index := range summary.Clusters {
		if summary.Clusters[index].ClusterID == clusterID {
			apply(&summary.Clusters[index])
			return
		}
	}
	cluster := ShadowClusterStats{ClusterID: clusterID}
	apply(&cluster)
	summary.Clusters = append(summary.Clusters, cluster)
	sort.Slice(summary.Clusters, func(i, j int) bool { return summary.Clusters[i].ClusterID < summary.Clusters[j].ClusterID })
}

func cloneShadowClusterStats(input []ShadowClusterStats) []ShadowClusterStats {
	result := make([]ShadowClusterStats, 0, len(input))
	for _, cluster := range input {
		clone := cluster
		clone.MismatchCounts = cloneShadowMismatchCounts(cluster.MismatchCounts)
		clone.HardMismatchCounts = cloneShadowMismatchCounts(cluster.HardMismatchCounts)
		clone.QualityMismatchCounts = cloneShadowMismatchCounts(cluster.QualityMismatchCounts)
		clone.OtherMismatchCounts = cloneShadowMismatchCounts(cluster.OtherMismatchCounts)
		ensureShadowMismatchMaps(&clone)
		for category, count := range clone.MismatchCounts {
			if count <= 0 {
				continue
			}
			switch ShadowMismatchClass(category) {
			case ShadowMismatchClassHardLogic:
				if clone.HardMismatchCounts[category] == 0 {
					clone.HardMismatchCounts[category] = count
				}
			case ShadowMismatchClassQuality:
				if clone.QualityMismatchCounts[category] == 0 {
					clone.QualityMismatchCounts[category] = count
				}
			default:
				if clone.OtherMismatchCounts[category] == 0 {
					clone.OtherMismatchCounts[category] = count
				}
			}
		}
		result = append(result, clone)
	}
	return result
}

func ensureShadowMismatchMaps(cluster *ShadowClusterStats) {
	if cluster == nil {
		return
	}
	if cluster.MismatchCounts == nil {
		cluster.MismatchCounts = map[string]int64{}
	}
	if cluster.HardMismatchCounts == nil {
		cluster.HardMismatchCounts = map[string]int64{}
	}
	if cluster.QualityMismatchCounts == nil {
		cluster.QualityMismatchCounts = map[string]int64{}
	}
	if cluster.OtherMismatchCounts == nil {
		cluster.OtherMismatchCounts = map[string]int64{}
	}
}

func cloneShadowMismatchCounts(input map[string]int64) map[string]int64 {
	if input == nil {
		return nil
	}
	output := make(map[string]int64, len(input))
	for category, count := range input {
		output[category] = count
	}
	return output
}

func shadowIdentityClusterID(identity ObjectIdentity) uint {
	clusterID, err := shadowClusterID(identity.Fields["cluster_id"])
	if err != nil {
		return 0
	}
	return clusterID
}
