package models

import "time"

// StorageQuotaAlertState stores the durable hysteresis state for one GPFS
// user-quota row. The identity deliberately matches StorageQuotaSample so a
// cluster, filesystem, fileset, and user never share alert state. Fileset may
// be empty when the source quota is scoped to the filesystem itself.
type StorageQuotaAlertState struct {
	ID                   uint       `gorm:"primaryKey" json:"id"`
	ClusterID            uint       `gorm:"not null;uniqueIndex:idx_storage_quota_alert_state_identity,priority:1;index" json:"cluster_id"`
	Filesystem           string     `gorm:"size:255;not null;uniqueIndex:idx_storage_quota_alert_state_identity,priority:2" json:"filesystem"`
	Fileset              string     `gorm:"size:255;not null;uniqueIndex:idx_storage_quota_alert_state_identity,priority:3" json:"fileset"`
	ObjectType           string     `gorm:"size:64;not null;uniqueIndex:idx_storage_quota_alert_state_identity,priority:4" json:"object_type"`
	ObjectName           string     `gorm:"size:255;not null;uniqueIndex:idx_storage_quota_alert_state_identity,priority:5;index" json:"object_name"`
	ObjectID             string     `gorm:"size:128" json:"object_id"`
	Armed                bool       `gorm:"not null;default:true;index" json:"armed"`
	AlertSequence        int64      `gorm:"not null;default:0" json:"alert_sequence"`
	PendingSequence      *int64     `json:"pending_sequence"`
	LastUsageRatio       *float64   `json:"last_usage_ratio"`
	LastObservedAt       *time.Time `gorm:"index" json:"last_observed_at"`
	LastBelowThresholdAt *time.Time `json:"last_below_threshold_at"`
	LastAlertSentAt      *time.Time `gorm:"index" json:"last_alert_sent_at"`
	LastDeliveryID       *uint      `gorm:"index" json:"last_delivery_id"`
	LastError            string     `gorm:"type:text" json:"last_error"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}
