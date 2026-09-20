package models

import "time"

// ExtensionNotificationOutcome records the outcome of a notification side
// effect for an extension evaluation. It is separate from ExtensionState and
// ExtensionShadowValidation so delivery failures cannot be mistaken for rule
// or state-equivalence mismatches.
type ExtensionNotificationOutcome struct {
	ID                   uint       `gorm:"primaryKey" json:"id"`
	ExtensionKey         string     `gorm:"size:160;not null;index:idx_extension_notification_outcome_scope" json:"extension_key"`
	RuleKey              string     `gorm:"size:160;not null;index" json:"rule_key"`
	ComparisonPhase      string     `gorm:"size:32;not null;default:'legacy_only';index:idx_extension_notification_outcome_scope" json:"comparison_phase"`
	ComparedAt           time.Time  `gorm:"not null;index:idx_extension_notification_outcome_scope" json:"compared_at"`
	OutcomeAt            time.Time  `gorm:"not null;index" json:"outcome_at"`
	ClusterID            uint       `gorm:"not null;index:idx_extension_notification_outcome_scope" json:"cluster_id"`
	GroupKey             string     `gorm:"size:512;index" json:"group_key"`
	IdempotencyKey       string     `gorm:"size:512;index" json:"idempotency_key"`
	FindingKeys          JSONB      `gorm:"type:jsonb;default:'{}';not null" json:"finding_keys"`
	PreparationStatus    string     `gorm:"size:32;index" json:"preparation_status"`
	SenderCalled         bool       `gorm:"not null;default:false" json:"sender_called"`
	DeliveryID           uint       `gorm:"index" json:"delivery_id"`
	DeliveryStatus       string     `gorm:"size:32;index" json:"delivery_status"`
	ProviderStatus       int        `json:"provider_status"`
	ResponseBody         string     `gorm:"type:text" json:"response_body"`
	ProviderError        string     `gorm:"type:text" json:"provider_error"`
	LastError            string     `gorm:"type:text" json:"last_error"`
	NextRetryAt          *time.Time `gorm:"index" json:"next_retry_at"`
	LastNotificationAt   *time.Time `gorm:"index" json:"last_notification_at"`
	NotificationSequence int64      `gorm:"not null;default:0" json:"notification_sequence"`
	CreatedAt            time.Time  `gorm:"index" json:"created_at"`
}
