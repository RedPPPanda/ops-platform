package models

import "time"

type AutomationWorkflow struct {
	ID               uint       `gorm:"primaryKey" json:"id"`
	Key              string     `gorm:"size:128;not null;uniqueIndex" json:"key"`
	Name             string     `gorm:"size:160;not null" json:"name"`
	Category         string     `gorm:"size:64;not null;index" json:"category"`
	Description      string     `gorm:"size:1024" json:"description"`
	Enabled          bool       `gorm:"default:false;index" json:"enabled"`
	Archived         bool       `gorm:"default:false;index" json:"archived"`
	PublishedVersion int        `gorm:"default:0" json:"published_version"`
	CreatedBy        string     `gorm:"size:128" json:"created_by"`
	UpdatedBy        string     `gorm:"size:128" json:"updated_by"`
	ArchivedBy       string     `gorm:"size:128" json:"archived_by"`
	ArchivedAt       *time.Time `gorm:"index" json:"archived_at"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

type AutomationWorkflowVersion struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	WorkflowID  uint       `gorm:"not null;uniqueIndex:idx_automation_workflow_version" json:"workflow_id"`
	Version     int        `gorm:"not null;uniqueIndex:idx_automation_workflow_version" json:"version"`
	Status      string     `gorm:"size:32;not null;default:draft;index" json:"status"`
	Definition  JSONB      `gorm:"type:jsonb;default:'{}';not null" json:"definition"`
	Checksum    string     `gorm:"size:64" json:"checksum"`
	CreatedBy   string     `gorm:"size:128" json:"created_by"`
	PublishedBy string     `gorm:"size:128" json:"published_by"`
	PublishedAt *time.Time `gorm:"index" json:"published_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type AutomationWorkflowRun struct {
	ID                uint       `gorm:"primaryKey" json:"id"`
	WorkflowID        uint       `gorm:"not null;index" json:"workflow_id"`
	WorkflowVersionID uint       `gorm:"not null;index" json:"workflow_version_id"`
	Status            string     `gorm:"size:32;not null;default:pending;index" json:"status"`
	TriggerType       string     `gorm:"size:64;not null;index" json:"trigger_type"`
	TriggerKey        string     `gorm:"size:255;index" json:"trigger_key"`
	IdempotencyKey    string     `gorm:"size:255;uniqueIndex" json:"idempotency_key"`
	CurrentNodeID     string     `gorm:"size:128;index" json:"current_node_id"`
	Input             JSONB      `gorm:"type:jsonb;default:'{}'" json:"input"`
	Context           JSONB      `gorm:"type:jsonb;default:'{}'" json:"context"`
	Output            JSONB      `gorm:"type:jsonb;default:'{}'" json:"output"`
	Error             string     `gorm:"type:text" json:"error"`
	StartedAt         *time.Time `gorm:"index" json:"started_at"`
	WaitingUntil      *time.Time `gorm:"index" json:"waiting_until"`
	FinishedAt        *time.Time `gorm:"index" json:"finished_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

type AutomationWorkflowStepRun struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	WorkflowRunID  uint       `gorm:"not null;index;uniqueIndex:idx_automation_step_attempt" json:"workflow_run_id"`
	NodeID         string     `gorm:"size:128;not null;index;uniqueIndex:idx_automation_step_attempt" json:"node_id"`
	NodeType       string     `gorm:"size:64;not null;index" json:"node_type"`
	Status         string     `gorm:"size:32;not null;default:pending;index" json:"status"`
	Attempt        int        `gorm:"not null;default:1;uniqueIndex:idx_automation_step_attempt" json:"attempt"`
	Input          JSONB      `gorm:"type:jsonb;default:'{}'" json:"input"`
	Output         JSONB      `gorm:"type:jsonb;default:'{}'" json:"output"`
	ExternalTaskID string     `gorm:"size:255;index" json:"external_task_id"`
	Error          string     `gorm:"type:text" json:"error"`
	StartedAt      *time.Time `gorm:"index" json:"started_at"`
	WaitingUntil   *time.Time `gorm:"index" json:"waiting_until"`
	FinishedAt     *time.Time `gorm:"index" json:"finished_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type AutomationTriggerCursor struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	Key       string    `gorm:"size:128;not null;uniqueIndex" json:"key"`
	LastID    uint      `gorm:"not null;default:0" json:"last_id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// AutomationNotificationBatch is a durable, recipient-scoped notification
// digest.  It intentionally only stores live batches: successful batches are
// removed after the normal delivery record has been written.
type AutomationNotificationBatch struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	BatchKey      string    `gorm:"size:512;not null;uniqueIndex:idx_automation_notification_batch_live" json:"batch_key"`
	WorkflowID    uint      `gorm:"not null;index" json:"workflow_id"`
	NodeID        string    `gorm:"size:128;not null;index" json:"node_id"`
	ChannelKey    string    `gorm:"size:128;not null" json:"channel_key"`
	Recipient     string    `gorm:"size:512;not null" json:"recipient"`
	ContentType   string    `gorm:"size:128" json:"content_type"`
	Subject       string    `gorm:"size:512" json:"subject"`
	Items         JSONB     `gorm:"type:jsonb;default:'[]';not null" json:"items"`
	FirstQueuedAt time.Time `gorm:"not null;index" json:"first_queued_at"`
	WaitingUntil  time.Time `gorm:"not null;index" json:"waiting_until"`
	WaitCycles    int       `gorm:"not null;default:1" json:"wait_cycles"`
	MaxWaitCycles int       `gorm:"not null" json:"max_wait_cycles"`
	Status        string    `gorm:"size:32;not null;default:pending;index;uniqueIndex:idx_automation_notification_batch_live" json:"status"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}
