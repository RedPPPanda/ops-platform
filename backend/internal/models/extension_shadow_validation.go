package models

import "time"

// ExtensionShadowValidation is an append-only contribution from one complete
// shadow evaluation and one cluster attribution. It is intentionally separate
// from ExtensionState, whose rows represent only the latest object state.
type ExtensionShadowValidation struct {
	ID                      uint       `gorm:"primaryKey" json:"id"`
	ExtensionKey            string     `gorm:"size:160;not null;index:idx_extension_shadow_validation_scope" json:"extension_key"`
	RuleKey                 string     `gorm:"size:160;not null;index" json:"rule_key"`
	ComparisonPhase         string     `gorm:"size:32;not null;default:'legacy_mixed';index:idx_extension_shadow_validation_scope" json:"comparison_phase"`
	ClusterID               uint       `gorm:"not null;index:idx_extension_shadow_validation_scope" json:"cluster_id"`
	ComparedAt              time.Time  `gorm:"not null;index:idx_extension_shadow_validation_scope" json:"compared_at"`
	EvaluationID            string     `gorm:"size:192;index" json:"evaluation_id,omitempty"`
	EvaluatedAt             *time.Time `gorm:"index" json:"evaluated_at,omitempty"`
	SnapshotCutoff          *time.Time `gorm:"index" json:"snapshot_cutoff,omitempty"`
	EvaluationCount         int64      `gorm:"not null;default:0" json:"evaluation_count"`
	ObjectCount             int64      `gorm:"not null;default:0" json:"object_count"`
	CandidateObjectCount    int64      `gorm:"not null;default:0" json:"candidate_object_count"`
	EvaluatedObjectCount    int64      `gorm:"not null;default:0" json:"evaluated_object_count"`
	NotEvaluableObjectCount int64      `gorm:"not null;default:0" json:"not_evaluable_object_count"`
	MatchedObjectCount      int64      `gorm:"not null;default:0" json:"matched_object_count"`
	FiringObjectCount       int64      `gorm:"not null;default:0" json:"firing_object_count"`
	RuleMatchCount          int64      `gorm:"not null;default:0" json:"rule_match_count"`
	MismatchCounts          JSONB      `gorm:"type:jsonb;default:'{}';not null" json:"mismatch_counts"`
	HardMismatchCounts      JSONB      `gorm:"type:jsonb;default:'{}';not null" json:"hard_mismatch_counts"`
	QualityMismatchCounts   JSONB      `gorm:"type:jsonb;default:'{}';not null" json:"quality_mismatch_counts"`
	OtherMismatchCounts     JSONB      `gorm:"type:jsonb;default:'{}';not null" json:"other_mismatch_counts"`
	ShadowErrorCount        int64      `gorm:"not null;default:0" json:"shadow_error_count"`
	LegacyErrorCount        int64      `gorm:"not null;default:0" json:"legacy_error_count"`
	PartialDataCount        int64      `gorm:"not null;default:0" json:"partial_data_count"`
	ObjectPartialDataCount  int64      `gorm:"not null;default:0" json:"object_partial_data_count"`
	ClusterDegradedCount    int64      `gorm:"not null;default:0" json:"cluster_degraded_count"`
	ClusterFatalDataCount   int64      `gorm:"not null;default:0" json:"cluster_fatal_data_count"`
	QueryFailureCount       int64      `gorm:"not null;default:0" json:"query_failure_count"`
	ObjectQueryFailureCount int64      `gorm:"not null;default:0" json:"object_query_failure_count"`
	ClusterFatalQueryCount  int64      `gorm:"not null;default:0" json:"cluster_fatal_query_count"`
	CreatedAt               time.Time  `gorm:"index" json:"created_at"`
}
