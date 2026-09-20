package models

import "time"

// AutomationNotificationCooldown is the durable business-level cooldown for an
// automation notification. CooldownKey must contain only stable business
// identity, never local database IDs, workflow IDs, node IDs, or run IDs.
type AutomationNotificationCooldown struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	CooldownKey      string    `gorm:"size:255;not null;uniqueIndex" json:"cooldown_key"`
	ExpiresAt        time.Time `gorm:"index;not null" json:"expires_at"`
	SourceDeliveryID *uint     `gorm:"index" json:"source_delivery_id,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}
