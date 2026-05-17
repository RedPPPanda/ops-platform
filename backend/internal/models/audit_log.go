package models

import "time"

type AuditLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    *uint     `gorm:"index" json:"user_id"`
	Username  string    `gorm:"size:64;index" json:"username"`
	Action    string    `gorm:"size:64;index;not null" json:"action"`
	Resource  string    `gorm:"size:64;index;not null" json:"resource"`
	Method    string    `gorm:"size:16;not null" json:"method"`
	Path      string    `gorm:"size:255;not null" json:"path"`
	Status    int       `json:"status"`
	ClientIP  string    `gorm:"size:64" json:"client_ip"`
	UserAgent string    `gorm:"size:255" json:"user_agent"`
	Message   string    `gorm:"size:255" json:"message"`
	CreatedAt time.Time `json:"created_at"`
}
