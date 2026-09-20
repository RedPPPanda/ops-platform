package models

import "time"

// ExtensionShadowSupplementObservation is an append-only diagnostic record for
// provider shadow supplements. It is deliberately separate from
// ExtensionState: it preserves per-execution Incident snapshots and validation
// events without becoming an input to Rule, State, Cooldown, or Notification.
//
// RecordType is currently one of:
//   - execution_cycle: one summary row for a supplement execution/cluster;
//   - incident_cycle: one node Incident snapshot for that execution;
//   - node_telemetry: one diagnostic-only node telemetry snapshot;
//   - oom_validation: a read-only correlation of a newly observed OOM event.
type ExtensionShadowSupplementObservation struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	UniqueKey       string    `gorm:"size:640;not null;uniqueIndex" json:"unique_key"`
	ExtensionKey    string    `gorm:"size:160;not null;index:idx_extension_shadow_supplement_observation_scope" json:"extension_key"`
	SupplementKey   string    `gorm:"size:160;not null;index:idx_extension_shadow_supplement_observation_scope" json:"supplement_key"`
	ComparisonPhase string    `gorm:"size:32;not null;index:idx_extension_shadow_supplement_observation_scope" json:"comparison_phase"`
	RecordType      string    `gorm:"size:32;not null;index" json:"record_type"`
	ClusterID       uint      `gorm:"not null;index:idx_extension_shadow_supplement_observation_scope" json:"cluster_id"`
	ObjectType      string    `gorm:"size:64;index" json:"object_type"`
	ObjectKey       string    `gorm:"size:255;index" json:"object_key"`
	IncidentID      string    `gorm:"size:255;index" json:"incident_id"`
	ObservedAt      time.Time `gorm:"not null;index:idx_extension_shadow_supplement_observation_scope" json:"observed_at"`
	Data            JSONB     `gorm:"type:jsonb;default:'{}';not null" json:"data"`
	CreatedAt       time.Time `gorm:"index" json:"created_at"`
}
