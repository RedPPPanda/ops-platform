package models

import "time"

// SlurmOOMRiskAlertState stores the durable notification state for one
// displayed Slurm JobID. For array tasks JobID is array_display_id; the
// internal Slurm task ID is retained separately for metric correlation.
type SlurmOOMRiskAlertState struct {
	ID                       uint       `gorm:"primaryKey" json:"id"`
	ClusterID                uint       `gorm:"not null;uniqueIndex:idx_slurm_oom_risk_state_identity,priority:1;index" json:"cluster_id"`
	Cluster                  Cluster    `json:"cluster,omitempty"`
	JobID                    string     `gorm:"size:160;not null;uniqueIndex:idx_slurm_oom_risk_state_identity,priority:2;index" json:"job_id"`
	User                     string     `gorm:"size:160;not null;index" json:"user"`
	InternalJobID            string     `gorm:"size:160" json:"internal_job_id"`
	JobName                  string     `gorm:"size:255" json:"job_name"`
	Partition                string     `gorm:"size:160" json:"partition"`
	RiskDetails              JSONB      `gorm:"type:jsonb;default:'{}'" json:"risk_details"`
	LastPredictedGrowthBytes *float64   `json:"last_predicted_growth_bytes"`
	LastObservedAt           *time.Time `gorm:"index" json:"last_observed_at"`
	LastNotificationAt       *time.Time `gorm:"index" json:"last_notification_at"`
	LastNotificationSequence int64      `gorm:"not null;default:0" json:"last_notification_sequence"`
	LastDeliveryID           *uint      `gorm:"index" json:"last_delivery_id"`
	LastAttemptAt            *time.Time `json:"last_attempt_at"`
	NextRetryAt              *time.Time `gorm:"index" json:"next_retry_at"`
	PendingBatchKey          string     `gorm:"size:255;index" json:"pending_batch_key"`
	PendingSequence          int64      `gorm:"not null;default:0" json:"pending_sequence"`
	PendingClaimID           string     `gorm:"size:255;index" json:"pending_claim_id"`
	PendingClaimedAt         *time.Time `json:"pending_claimed_at"`
	PendingClaimExpiresAt    *time.Time `gorm:"index" json:"pending_claim_expires_at"`
	LastError                string     `gorm:"type:text" json:"last_error"`
	CreatedAt                time.Time  `json:"created_at"`
	UpdatedAt                time.Time  `json:"updated_at"`
}
