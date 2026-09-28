package models

import "time"

// AutomationNotificationCooldown is the durable business-level cooldown used
// by the generic extension state store.
type AutomationNotificationCooldown struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	CooldownKey      string    `gorm:"size:255;not null;uniqueIndex" json:"cooldown_key"`
	ExpiresAt        time.Time `gorm:"index;not null" json:"expires_at"`
	SourceDeliveryID *uint     `gorm:"index" json:"source_delivery_id,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}
