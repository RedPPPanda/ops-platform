package models

import "time"

type User struct {
	ID                 uint      `gorm:"primaryKey" json:"id"`
	Username           string    `gorm:"size:64;uniqueIndex;not null" json:"username"`
	PasswordHash       string    `gorm:"size:255;not null" json:"-"`
	Nickname           string    `gorm:"size:64" json:"nickname"`
	Role               string    `gorm:"size:32;default:admin" json:"role"`
	Status             string    `gorm:"size:32;default:active" json:"status"`
	MustChangePassword bool      `gorm:"default:false" json:"must_change_password"`
	TokenVersion       int       `gorm:"default:1" json:"-"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

type UserMessage struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	RecipientID   uint       `gorm:"index;not null" json:"recipient_id"`
	Recipient     User       `json:"recipient,omitempty"`
	RecipientName string     `gorm:"size:64;index" json:"recipient_name"`
	SourceType    string     `gorm:"size:64;index" json:"source_type"`
	SourceID      string     `gorm:"size:128;index" json:"source_id"`
	SourceKey     string     `gorm:"size:255;index" json:"source_key"`
	Category      string     `gorm:"size:64;index" json:"category"`
	Severity      string     `gorm:"size:32;index" json:"severity"`
	Title         string     `gorm:"size:160;not null" json:"title"`
	Content       string     `gorm:"type:text" json:"content"`
	Status        string     `gorm:"size:32;default:unread;index" json:"status"`
	ActionURL     string     `gorm:"size:512" json:"action_url"`
	Context       JSONB      `gorm:"type:jsonb;default:'{}'" json:"context"`
	DeliveryID    *uint      `gorm:"index" json:"delivery_id"`
	AlertEventID  *uint      `gorm:"index" json:"alert_event_id"`
	AlertRuleID   *uint      `gorm:"index" json:"alert_rule_id"`
	ReadAt        *time.Time `json:"read_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}
