package models

import "time"

// ExtensionCutover is the durable control record for a controlled legacy to
// extension-runtime handover. It is deliberately keyed by extension rather
// than by a new instance model: the current platform still has one implicit
// scheduled-task binding per extension.
//
// The record is also the ownership fence. A runtime may not perform live
// state/notification work for an extension whose state_owner belongs to the
// other side of the handover.
type ExtensionCutover struct {
	ID                     uint       `gorm:"primaryKey" json:"id"`
	ExtensionKey           string     `gorm:"size:160;not null;uniqueIndex" json:"extension_key"`
	TaskKey                string     `gorm:"size:160;not null" json:"task_key"`
	CutoverID              string     `gorm:"size:128;not null;uniqueIndex" json:"cutover_id"`
	Phase                  string     `gorm:"size:64;not null;index" json:"phase"`
	StateOwner             string     `gorm:"size:32;not null" json:"state_owner"`
	NotificationMode       string     `gorm:"size:32;not null" json:"notification_mode"`
	BootstrapVersion       string     `gorm:"size:64;not null" json:"bootstrap_version"`
	StateGeneration        string     `gorm:"size:128;index" json:"state_generation"`
	BaselineHash           string     `gorm:"size:128;index" json:"baseline_hash"`
	GenerationStartedAt    *time.Time `gorm:"index" json:"generation_started_at,omitempty"`
	Version                int64      `gorm:"not null;default:1" json:"version"`
	LegacyStateSnapshot    JSONB      `gorm:"type:jsonb;default:'{}';not null" json:"legacy_state_snapshot"`
	ExtensionStateSnapshot JSONB      `gorm:"type:jsonb;default:'{}';not null" json:"extension_state_snapshot"`
	ConfigSnapshot         JSONB      `gorm:"type:jsonb;default:'{}';not null" json:"config_snapshot"`
	GateSnapshot           JSONB      `gorm:"type:jsonb;default:'{}';not null" json:"gate_snapshot"`
	LastError              string     `gorm:"type:text" json:"last_error"`
	CreatedAt              time.Time  `json:"created_at"`
	UpdatedAt              time.Time  `json:"updated_at"`
}

// ExtensionStateArchive preserves an old cutover/rehearsal generation after
// a rebase.  The active extension_states row is a current-runtime namespace;
// this append-only copy is what makes rebase auditable without overwriting a
// frozen state in place.
type ExtensionStateArchive struct {
	ID                    uint       `gorm:"primaryKey" json:"id"`
	SourceStateID         uint       `gorm:"not null;uniqueIndex:idx_extension_state_archive_source_generation" json:"source_state_id"`
	StateGeneration       string     `gorm:"size:128;not null;uniqueIndex:idx_extension_state_archive_source_generation" json:"state_generation"`
	RebaseID              string     `gorm:"size:128;not null;index" json:"rebase_id"`
	ArchiveReason         string     `gorm:"size:64;not null" json:"archive_reason"`
	ArchivedAt            time.Time  `gorm:"index" json:"archived_at"`
	StateKey              string     `gorm:"size:128;not null;index" json:"state_key"`
	ExtensionKey          string     `gorm:"size:160;not null;index" json:"extension_key"`
	RuleKey               string     `gorm:"size:160;not null;index" json:"rule_key"`
	ClusterID             uint       `gorm:"not null;index" json:"cluster_id"`
	ObjectType            string     `gorm:"size:64;not null;index" json:"object_type"`
	ObjectKey             string     `gorm:"size:255;not null;index" json:"object_key"`
	SchemaVersion         int        `gorm:"not null;default:1" json:"schema_version"`
	Version               int64      `json:"version"`
	NotificationSequence  int64      `json:"notification_sequence"`
	Data                  JSONB      `gorm:"type:jsonb;default:'{}';not null" json:"data"`
	LastObservedAt        *time.Time `json:"last_observed_at,omitempty"`
	LastNotificationAt    *time.Time `json:"last_notification_at,omitempty"`
	NextRetryAt           *time.Time `json:"next_retry_at,omitempty"`
	LastError             string     `gorm:"type:text" json:"last_error"`
	PendingClaimID        string     `gorm:"size:128" json:"pending_claim_id"`
	PendingClaimExpiresAt *time.Time `json:"pending_claim_expires_at,omitempty"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

// ExtensionCutoverEvent is a compact append-only audit trail for cutover
// actions. It stores decisions and summaries, not Prometheus raw samples.
type ExtensionCutoverEvent struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	ExtensionKey string    `gorm:"size:160;not null;index" json:"extension_key"`
	CutoverID    string    `gorm:"size:128;not null;index" json:"cutover_id"`
	Action       string    `gorm:"size:64;not null;index" json:"action"`
	FromPhase    string    `gorm:"size:64" json:"from_phase"`
	ToPhase      string    `gorm:"size:64" json:"to_phase"`
	Actor        string    `gorm:"size:128" json:"actor"`
	Details      JSONB     `gorm:"type:jsonb;default:'{}';not null" json:"details"`
	CreatedAt    time.Time `gorm:"index" json:"created_at"`
}
