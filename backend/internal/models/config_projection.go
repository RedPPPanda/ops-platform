package models

import "time"

type ConfigProjectionState struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	Key           string     `gorm:"size:128;not null;uniqueIndex" json:"key"`
	Title         string     `gorm:"size:128" json:"title"`
	Directory     string     `gorm:"size:255" json:"directory"`
	Status        string     `gorm:"size:32;default:never_synced;index" json:"status"`
	Items         int64      `json:"items"`
	LastAttemptAt *time.Time `json:"last_attempt_at"`
	LastSuccessAt *time.Time `json:"last_success_at"`
	LastError     string     `gorm:"size:2048" json:"last_error"`
	SyncCount     int64      `json:"sync_count"`
	FailCount     int64      `json:"fail_count"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

type ConfigProjectionSyncEvent struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Key       string    `gorm:"size:128;not null;index" json:"key"`
	Title     string    `gorm:"size:128" json:"title"`
	Directory string    `gorm:"size:255" json:"directory"`
	Status    string    `gorm:"size:32;not null;index" json:"status"`
	Items     int64     `json:"items"`
	Error     string    `gorm:"size:2048" json:"error"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`
}
