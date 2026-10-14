package models

import "time"

type JobAccountingReconciliationCursor struct {
	ID            uint       `gorm:"primaryKey" json:"id"`
	DataSourceID  uint       `gorm:"not null;uniqueIndex:idx_job_accounting_cursor_source_cluster,priority:1" json:"data_source_id"`
	ClusterID     uint       `gorm:"not null;uniqueIndex:idx_job_accounting_cursor_source_cluster,priority:2" json:"cluster_id"`
	CursorAt      time.Time  `gorm:"not null;index" json:"cursor_at"`
	LastSuccessAt *time.Time `json:"last_success_at"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// JobAccountingAlertRecoveryAttempt throttles retries for alert-linked jobs
// whose accounting series are not yet available in Prometheus. This keeps
// missing historical sources from being queried on every archive run.
type JobAccountingAlertRecoveryAttempt struct {
	ID            uint      `gorm:"primaryKey" json:"id"`
	ClusterID     uint      `gorm:"not null;uniqueIndex:idx_job_accounting_alert_recovery_cluster_job,priority:1" json:"cluster_id"`
	JobID         string    `gorm:"size:160;not null;uniqueIndex:idx_job_accounting_alert_recovery_cluster_job,priority:2" json:"job_id"`
	LastAttemptAt time.Time `gorm:"not null;index" json:"last_attempt_at"`
	AttemptCount  uint      `gorm:"not null;default:1" json:"attempt_count"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type JobCurrent struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	ClusterID       uint       `gorm:"not null;uniqueIndex:idx_job_current_cluster_job;index" json:"cluster_id"`
	Cluster         Cluster    `json:"cluster,omitempty"`
	JobID           string     `gorm:"size:160;not null;uniqueIndex:idx_job_current_cluster_job;index" json:"job_id"`
	User            string     `gorm:"size:160;index" json:"user"`
	JobName         string     `gorm:"size:255" json:"job_name"`
	State           string     `gorm:"size:64;index" json:"state"`
	Reason          string     `gorm:"size:512" json:"reason"`
	Partition       string     `gorm:"size:160;index" json:"partition"`
	Health          string     `gorm:"size:64;index" json:"health"`
	HealthMessage   string     `gorm:"size:1024" json:"health_message"`
	CPU             float64    `json:"cpu"`
	AllocatedCPU    *float64   `json:"allocated_cpu"`
	Memory          float64    `json:"memory"`
	AllocatedMemory *float64   `json:"allocated_memory"`
	ReadBPS         float64    `json:"read_bps"`
	WriteBPS        float64    `json:"write_bps"`
	Processes       float64    `json:"processes"`
	AllocatedGPU    *float64   `json:"allocated_gpu"`
	GPUMemory       float64    `json:"gpu_memory"`
	GPUProcesses    float64    `json:"gpu_processes"`
	GPUUsagePercent *float64   `json:"gpu_usage_percent"`
	SubmitTime      *time.Time `json:"submit_time"`
	StartTime       *time.Time `json:"start_time"`
	ElapsedSeconds  *float64   `json:"elapsed_seconds"`
	QueueSeconds    *float64   `json:"queue_seconds"`
	Labels          JSONB      `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Values          JSONB      `gorm:"type:jsonb;default:'{}'" json:"values"`
	FirstObservedAt time.Time  `gorm:"index" json:"first_observed_at"`
	LastObservedAt  time.Time  `gorm:"index" json:"last_observed_at"`
	LastSeenAt      time.Time  `gorm:"index" json:"last_seen_at"`
	Active          bool       `gorm:"default:true;index" json:"active"`
	Terminal        bool       `gorm:"default:false;index" json:"terminal"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	RecordType      string     `gorm:"-" json:"record_type,omitempty"`
	RecordTypeLabel string     `gorm:"-" json:"record_type_label,omitempty"`
	RecordNote      string     `gorm:"-" json:"record_note,omitempty"`
}

type JobEvent struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	ClusterID  uint      `gorm:"not null;index" json:"cluster_id"`
	Cluster    Cluster   `json:"cluster,omitempty"`
	JobID      string    `gorm:"size:160;not null;index" json:"job_id"`
	EventType  string    `gorm:"size:64;not null;index" json:"event_type"`
	FromState  string    `gorm:"size:64" json:"from_state"`
	ToState    string    `gorm:"size:64;index" json:"to_state"`
	Reason     string    `gorm:"size:512" json:"reason"`
	Health     string    `gorm:"size:64;index" json:"health"`
	FromHealth string    `gorm:"size:64" json:"from_health"`
	ToHealth   string    `gorm:"size:64;index" json:"to_health"`
	Message    string    `gorm:"size:1024" json:"message"`
	Labels     JSONB     `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Values     JSONB     `gorm:"type:jsonb;default:'{}'" json:"values"`
	ObservedAt time.Time `gorm:"index" json:"observed_at"`
	CreatedAt  time.Time `json:"created_at"`
}

type JobHistory struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	ClusterID       uint       `gorm:"not null;uniqueIndex:idx_job_history_cluster_job;index" json:"cluster_id"`
	Cluster         Cluster    `json:"cluster,omitempty"`
	JobID           string     `gorm:"size:160;not null;uniqueIndex:idx_job_history_cluster_job;index" json:"job_id"`
	User            string     `gorm:"size:160;index" json:"user"`
	JobName         string     `gorm:"size:255" json:"job_name"`
	FinalState      string     `gorm:"size:64;index" json:"final_state"`
	Reason          string     `gorm:"size:512" json:"reason"`
	Partition       string     `gorm:"size:160;index" json:"partition"`
	Health          string     `gorm:"size:64;index" json:"health"`
	SubmitTime      *time.Time `json:"submit_time"`
	StartTime       *time.Time `json:"start_time"`
	EndObservedAt   time.Time  `gorm:"index" json:"end_observed_at"`
	FirstObservedAt time.Time  `gorm:"index" json:"first_observed_at"`
	LastSeenAt      time.Time  `gorm:"index" json:"last_seen_at"`
	Labels          JSONB      `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Values          JSONB      `gorm:"type:jsonb;default:'{}'" json:"values"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	RecordType      string     `gorm:"-" json:"record_type,omitempty"`
	RecordTypeLabel string     `gorm:"-" json:"record_type_label,omitempty"`
	RecordNote      string     `gorm:"-" json:"record_note,omitempty"`
}

type JobHistorySample struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	ClusterID       uint      `gorm:"not null;index:idx_job_history_sample_cluster_job_time,priority:1" json:"cluster_id"`
	Cluster         Cluster   `json:"cluster,omitempty"`
	JobID           string    `gorm:"size:160;not null;index:idx_job_history_sample_cluster_job_time,priority:2" json:"job_id"`
	User            string    `gorm:"size:160;index" json:"user"`
	JobName         string    `gorm:"size:255" json:"job_name"`
	State           string    `gorm:"size:64;index" json:"state"`
	Reason          string    `gorm:"size:512" json:"reason"`
	Partition       string    `gorm:"size:160;index" json:"partition"`
	Health          string    `gorm:"size:64;index" json:"health"`
	HealthMessage   string    `gorm:"size:1024" json:"health_message"`
	CPU             float64   `json:"cpu"`
	AllocatedCPU    *float64  `json:"allocated_cpu"`
	Memory          float64   `json:"memory"`
	AllocatedMemory *float64  `json:"allocated_memory"`
	ReadBPS         float64   `json:"read_bps"`
	WriteBPS        float64   `json:"write_bps"`
	Processes       float64   `json:"processes"`
	AllocatedGPU    *float64  `json:"allocated_gpu"`
	GPUMemory       float64   `json:"gpu_memory"`
	GPUProcesses    float64   `json:"gpu_processes"`
	GPUUsagePercent *float64  `json:"gpu_usage_percent"`
	ElapsedSeconds  *float64  `json:"elapsed_seconds"`
	QueueSeconds    *float64  `json:"queue_seconds"`
	Labels          JSONB     `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Values          JSONB     `gorm:"type:jsonb;default:'{}'" json:"values"`
	ObservedAt      time.Time `gorm:"not null;index:idx_job_history_sample_cluster_job_time,priority:3" json:"observed_at"`
	CreatedAt       time.Time `json:"created_at"`
}

type JobNodeHistorySample struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	ClusterID       uint      `gorm:"not null;index:idx_job_node_history_sample_cluster_job_node_time,priority:1" json:"cluster_id"`
	Cluster         Cluster   `json:"cluster,omitempty"`
	JobID           string    `gorm:"size:160;not null;index:idx_job_node_history_sample_cluster_job_node_time,priority:2" json:"job_id"`
	Node            string    `gorm:"size:160;not null;index:idx_job_node_history_sample_cluster_job_node_time,priority:3" json:"node"`
	User            string    `gorm:"size:160;index" json:"user"`
	Partition       string    `gorm:"size:160;index" json:"partition"`
	State           string    `gorm:"size:64;index" json:"state"`
	AllocatedCPU    *float64  `json:"allocated_cpu"`
	AllocatedMemory *float64  `json:"allocated_memory"`
	AllocatedGPU    *float64  `json:"allocated_gpu"`
	CPU             float64   `json:"cpu"`
	Memory          float64   `json:"memory"`
	GPUMemory       float64   `json:"gpu_memory"`
	GPUProcesses    float64   `json:"gpu_processes"`
	GRES            string    `gorm:"size:255" json:"gres"`
	Estimated       bool      `gorm:"default:true;index" json:"estimated"`
	MatchedAsset    bool      `gorm:"default:false;index" json:"matched_asset"`
	Labels          JSONB     `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Values          JSONB     `gorm:"type:jsonb;default:'{}'" json:"values"`
	ObservedAt      time.Time `gorm:"not null;index:idx_job_node_history_sample_cluster_job_node_time,priority:4" json:"observed_at"`
	CreatedAt       time.Time `json:"created_at"`
}

// JobResourceHourlyRollup keeps resource trends queryable after fine-grained
// samples expire. Average values remain in typed columns for chart
// compatibility; maxima and p95 values are stored in Values.
type JobResourceHourlyRollup struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	ClusterID       uint      `gorm:"not null;uniqueIndex:idx_job_resource_hour_cluster_job_time,priority:1;index" json:"cluster_id"`
	JobID           string    `gorm:"size:160;not null;uniqueIndex:idx_job_resource_hour_cluster_job_time,priority:2;index" json:"job_id"`
	User            string    `gorm:"size:160;index" json:"user"`
	JobName         string    `gorm:"size:255" json:"job_name"`
	State           string    `gorm:"size:64;index" json:"state"`
	Reason          string    `gorm:"size:512" json:"reason"`
	Partition       string    `gorm:"size:160;index" json:"partition"`
	Health          string    `gorm:"size:64;index" json:"health"`
	HealthMessage   string    `gorm:"size:1024" json:"health_message"`
	CPU             float64   `json:"cpu"`
	AllocatedCPU    *float64  `json:"allocated_cpu"`
	Memory          float64   `json:"memory"`
	AllocatedMemory *float64  `json:"allocated_memory"`
	ReadBPS         float64   `json:"read_bps"`
	WriteBPS        float64   `json:"write_bps"`
	Processes       float64   `json:"processes"`
	AllocatedGPU    *float64  `json:"allocated_gpu"`
	GPUMemory       float64   `json:"gpu_memory"`
	GPUProcesses    float64   `json:"gpu_processes"`
	GPUUsagePercent *float64  `json:"gpu_usage_percent"`
	ElapsedSeconds  *float64  `json:"elapsed_seconds"`
	QueueSeconds    *float64  `json:"queue_seconds"`
	SampleCount     int       `gorm:"not null" json:"sample_count"`
	Labels          JSONB     `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Values          JSONB     `gorm:"type:jsonb;default:'{}'" json:"values"`
	WindowStart     time.Time `gorm:"not null;uniqueIndex:idx_job_resource_hour_cluster_job_time,priority:3;index" json:"window_start"`
	WindowEnd       time.Time `gorm:"not null" json:"window_end"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type JobNodeResourceHourlyRollup struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	ClusterID       uint      `gorm:"not null;uniqueIndex:idx_job_node_resource_hour_identity,priority:1;index" json:"cluster_id"`
	JobID           string    `gorm:"size:160;not null;uniqueIndex:idx_job_node_resource_hour_identity,priority:2;index" json:"job_id"`
	Node            string    `gorm:"size:160;not null;uniqueIndex:idx_job_node_resource_hour_identity,priority:3;index" json:"node"`
	User            string    `gorm:"size:160;index" json:"user"`
	Partition       string    `gorm:"size:160;index" json:"partition"`
	State           string    `gorm:"size:64;index" json:"state"`
	AllocatedCPU    *float64  `json:"allocated_cpu"`
	AllocatedMemory *float64  `json:"allocated_memory"`
	AllocatedGPU    *float64  `json:"allocated_gpu"`
	CPU             float64   `json:"cpu"`
	Memory          float64   `json:"memory"`
	GPUMemory       float64   `json:"gpu_memory"`
	GPUProcesses    float64   `json:"gpu_processes"`
	GRES            string    `gorm:"size:255" json:"gres"`
	Estimated       bool      `gorm:"default:true;index" json:"estimated"`
	MatchedAsset    bool      `gorm:"default:false;index" json:"matched_asset"`
	SampleCount     int       `gorm:"not null" json:"sample_count"`
	Labels          JSONB     `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Values          JSONB     `gorm:"type:jsonb;default:'{}'" json:"values"`
	WindowStart     time.Time `gorm:"not null;uniqueIndex:idx_job_node_resource_hour_identity,priority:4;index" json:"window_start"`
	WindowEnd       time.Time `gorm:"not null" json:"window_end"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}
