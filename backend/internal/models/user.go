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

type UserEmailMapping struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	Username     string     `gorm:"size:128;not null;uniqueIndex;index" json:"username"`
	Email        string     `gorm:"size:255;not null;index" json:"email"`
	Source       string     `gorm:"size:64;default:manual;index" json:"source"`
	LastSyncedAt *time.Time `json:"last_synced_at"`
	Enabled      bool       `gorm:"default:true;index" json:"enabled"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

type UserEmailSyncConfig struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	Key            string    `gorm:"size:128;not null;uniqueIndex" json:"key"`
	Name           string    `gorm:"size:128;not null" json:"name"`
	Enabled        bool      `gorm:"default:false;index" json:"enabled"`
	URL            string    `gorm:"size:1024" json:"url"`
	Method         string    `gorm:"size:16;default:GET" json:"method"`
	Headers        JSONB     `gorm:"type:jsonb;default:'{}'" json:"headers"`
	RequestBody    string    `gorm:"type:text" json:"request_body"`
	UserQueryParam string    `gorm:"size:128" json:"user_query_param"`
	TimeoutSeconds int       `gorm:"default:10" json:"timeout_seconds"`
	ItemsPath      string    `gorm:"size:255" json:"items_path"`
	UsernamePath   string    `gorm:"size:255;default:username" json:"username_path"`
	EmailPath      string    `gorm:"size:255;default:email" json:"email_path"`
	DisableMissing bool      `gorm:"default:false" json:"disable_missing"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type UserEmailSyncRun struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	ConfigKey     string     `gorm:"size:128;index" json:"config_key"`
	Status        string     `gorm:"size:32;index" json:"status"`
	TotalCount    int        `json:"total_count"`
	CreatedCount  int        `json:"created_count"`
	UpdatedCount  int        `json:"updated_count"`
	DisabledCount int        `json:"disabled_count"`
	ErrorMessage  string     `gorm:"type:text" json:"error_message"`
	StartedAt     time.Time  `gorm:"index" json:"started_at"`
	FinishedAt    *time.Time `json:"finished_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type UserNotificationPreference struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	Username     string    `gorm:"size:128;not null;uniqueIndex;index" json:"username"`
	EmailEnabled bool      `gorm:"default:true;index" json:"email_enabled"`
	MinSeverity  string    `gorm:"size:32;default:warning" json:"min_severity"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}
