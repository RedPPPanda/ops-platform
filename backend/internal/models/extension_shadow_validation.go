package models

import "time"

// ExtensionShadowValidation is an append-only contribution from one complete
// shadow evaluation and one cluster attribution. It is intentionally separate
// from ExtensionState, whose rows represent only the latest object state.
type ExtensionShadowValidation struct {
	ID                    uint      `gorm:"primaryKey" json:"id"`
	ExtensionKey          string    `gorm:"size:160;not null;index:idx_extension_shadow_validation_scope" json:"extension_key"`
	RuleKey               string    `gorm:"size:160;not null;index" json:"rule_key"`
	ComparisonPhase       string    `gorm:"size:32;not null;default:'legacy_mixed';index:idx_extension_shadow_validation_scope" json:"comparison_phase"`
	ClusterID             uint      `gorm:"not null;index:idx_extension_shadow_validation_scope" json:"cluster_id"`
	ComparedAt            time.Time `gorm:"not null;index:idx_extension_shadow_validation_scope" json:"compared_at"`
	EvaluationCount       int64     `gorm:"not null;default:0" json:"evaluation_count"`
	ObjectCount           int64     `gorm:"not null;default:0" json:"object_count"`
	RuleMatchCount        int64     `gorm:"not null;default:0" json:"rule_match_count"`
	MismatchCounts        JSONB     `gorm:"type:jsonb;default:'{}';not null" json:"mismatch_counts"`
	HardMismatchCounts    JSONB     `gorm:"type:jsonb;default:'{}';not null" json:"hard_mismatch_counts"`
	QualityMismatchCounts JSONB     `gorm:"type:jsonb;default:'{}';not null" json:"quality_mismatch_counts"`
	OtherMismatchCounts   JSONB     `gorm:"type:jsonb;default:'{}';not null" json:"other_mismatch_counts"`
	ShadowErrorCount      int64     `gorm:"not null;default:0" json:"shadow_error_count"`
	LegacyErrorCount      int64     `gorm:"not null;default:0" json:"legacy_error_count"`
	PartialDataCount      int64     `gorm:"not null;default:0" json:"partial_data_count"`
	QueryFailureCount     int64     `gorm:"not null;default:0" json:"query_failure_count"`
	CreatedAt             time.Time `gorm:"index" json:"created_at"`
}
