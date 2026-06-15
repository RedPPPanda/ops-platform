package models

import "time"

type UserLoginSnapshot struct {
	ID                    uint       `gorm:"primaryKey" json:"id"`
	ClusterID             uint       `gorm:"not null;uniqueIndex:idx_user_login_snapshot_identity,priority:1;index" json:"cluster_id"`
	Cluster               Cluster    `json:"cluster,omitempty"`
	Username              string     `gorm:"size:160;not null;uniqueIndex:idx_user_login_snapshot_identity,priority:2;index" json:"username"`
	KnownFrom             string     `gorm:"size:255" json:"known_from"`
	CurrentSessions       int        `gorm:"not null;default:0;index" json:"current_sessions"`
	HistorySessions       int        `gorm:"not null;default:0" json:"history_sessions"`
	LoginNodes            string     `gorm:"size:512" json:"login_nodes"`
	LastLoginAt           *time.Time `gorm:"index" json:"last_login_at"`
	DaysSinceLastLogin    *float64   `json:"days_since_last_login"`
	Status                string     `gorm:"size:64;not null;index" json:"status"`
	StatusMessage         string     `gorm:"size:512" json:"status_message"`
	InactiveThresholdDays int        `gorm:"not null;default:90" json:"inactive_threshold_days"`
	Labels                JSONB      `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Values                JSONB      `gorm:"type:jsonb;default:'{}'" json:"values"`
	ObservedAt            time.Time  `gorm:"not null;index" json:"observed_at"`
	LastCollectedAt       time.Time  `gorm:"not null;index" json:"last_collected_at"`
	CreatedAt             time.Time  `json:"created_at"`
	UpdatedAt             time.Time  `json:"updated_at"`
}

type UserLoginSession struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	ClusterID       uint       `gorm:"not null;index:idx_user_login_session_identity,priority:1" json:"cluster_id"`
	Cluster         Cluster    `json:"cluster,omitempty"`
	Username        string     `gorm:"size:160;not null;index:idx_user_login_session_identity,priority:2" json:"username"`
	Instance        string     `gorm:"size:160;not null;index:idx_user_login_session_identity,priority:3" json:"instance"`
	TTY             string     `gorm:"size:160;index:idx_user_login_session_identity,priority:4" json:"tty"`
	Source          string     `gorm:"size:255;index:idx_user_login_session_identity,priority:5" json:"source"`
	Session         string     `gorm:"size:255;index:idx_user_login_session_identity,priority:6" json:"session"`
	StartAt         *time.Time `gorm:"index" json:"start_at"`
	DurationSeconds *float64   `json:"duration_seconds"`
	Labels          JSONB      `gorm:"type:jsonb;default:'{}'" json:"labels"`
	ObservedAt      time.Time  `gorm:"not null;index" json:"observed_at"`
	LastCollectedAt time.Time  `gorm:"not null;index" json:"last_collected_at"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}
