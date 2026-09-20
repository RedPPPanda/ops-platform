package models

import "time"

// ExtensionState is the durable state boundary for extension findings and
// notifications. StateKey is a canonical, hashed business identity; the
// individual identity columns remain queryable for diagnostics and cleanup.
// PendingClaim fields make notification ownership recoverable after a worker
// crash without relying on process memory.
type ExtensionState struct {
	ID                    uint       `gorm:"primaryKey" json:"id"`
	StateKey              string     `gorm:"size:128;not null;uniqueIndex" json:"state_key"`
	ExtensionKey          string     `gorm:"size:160;not null;index" json:"extension_key"`
	RuleKey               string     `gorm:"size:160;not null;index" json:"rule_key"`
	ClusterID             uint       `gorm:"not null;index" json:"cluster_id"`
	ObjectType            string     `gorm:"size:64;not null;index" json:"object_type"`
	ObjectKey             string     `gorm:"size:255;not null;index" json:"object_key"`
	SchemaVersion         int        `gorm:"not null;default:1" json:"schema_version"`
	Version               int64      `gorm:"not null;default:0" json:"version"`
	NotificationSequence  int64      `gorm:"not null;default:0" json:"notification_sequence"`
	Data                  JSONB      `gorm:"type:jsonb;default:'{}';not null" json:"data"`
	LastObservedAt        *time.Time `gorm:"index" json:"last_observed_at"`
	LastNotificationAt    *time.Time `gorm:"index" json:"last_notification_at"`
	NextRetryAt           *time.Time `gorm:"index" json:"next_retry_at"`
	LastError             string     `gorm:"type:text" json:"last_error"`
	PendingClaimID        string     `gorm:"size:128;index" json:"pending_claim_id"`
	PendingClaimExpiresAt *time.Time `gorm:"index" json:"pending_claim_expires_at"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}
