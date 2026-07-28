package jobmonitoring

import (
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

type QueryRequest struct {
	JobID     string
	User      string
	ExactUser bool
	Node      string
	State     string
	SortBy    string
	SortOrder string
	Page      int
	PageSize  int
}

// Summary contains the stable, transport-independent totals for a monitoring result.
type Summary struct {
	RunningJobs         int     `json:"running_jobs"`
	PendingJobs         int     `json:"pending_jobs"`
	ActiveUsers         int     `json:"active_users"`
	TotalCPU            float64 `json:"total_cpu"`
	TotalAllocatedCPU   float64 `json:"total_allocated_cpu"`
	TotalMemory         float64 `json:"total_memory"`
	TotalReadBPS        float64 `json:"total_read_bps"`
	TotalWriteBPS       float64 `json:"total_write_bps"`
	TotalProcesses      float64 `json:"total_processes"`
	TotalAllocatedGPU   float64 `json:"total_allocated_gpu"`
	TotalGPUMemory      float64 `json:"total_gpu_memory"`
	TotalGPUProcesses   float64 `json:"total_gpu_processes"`
	IdleJobs            int     `json:"idle_jobs"`
	OverloadedJobs      int     `json:"overloaded_jobs"`
	UnboundedMemoryJobs int     `json:"unbounded_memory_jobs"`
}

// Item is the normalized job representation shared by live monitoring and archives.
type Item struct {
	JobID              string       `json:"job_id"`
	User               string       `json:"user"`
	Users              []string     `json:"users"`
	JobName            string       `json:"job_name"`
	State              string       `json:"state"`
	Reason             string       `json:"reason"`
	Partition          string       `json:"partition"`
	Programs           []string     `json:"programs"`
	Sources            []string     `json:"sources"`
	Nodes              []string     `json:"nodes"`
	Roles              []string     `json:"roles"`
	CPU                float64      `json:"cpu"`
	AllocatedCPU       *float64     `json:"allocated_cpu,omitempty"`
	CPUUsagePercent    *float64     `json:"cpu_usage_percent,omitempty"`
	AllocationSource   string       `json:"allocation_source"`
	AllocationAccuracy string       `json:"allocation_accuracy"`
	AllocationHelp     string       `json:"allocation_help"`
	Memory             float64      `json:"memory"`
	AllocatedMemory    *float64     `json:"allocated_memory,omitempty"`
	MemoryLimitSet     bool         `json:"memory_limit_set"`
	ReadBPS            float64      `json:"read_bps"`
	WriteBPS           float64      `json:"write_bps"`
	Processes          float64      `json:"processes"`
	AllocatedGPU       *float64     `json:"allocated_gpu,omitempty"`
	GPUMemory          float64      `json:"gpu_memory"`
	GPUProcesses       float64      `json:"gpu_processes"`
	GPUUsagePercent    *float64     `json:"gpu_usage_percent,omitempty"`
	GPUIndexes         []string     `json:"gpu_indexes"`
	GPUUUIDs           []string     `json:"gpu_uuids"`
	GPUProcessNames    []string     `json:"gpu_process_names"`
	SubmitTime         *time.Time   `json:"submit_time,omitempty"`
	StartTime          *time.Time   `json:"start_time,omitempty"`
	ElapsedSeconds     *float64     `json:"elapsed_seconds,omitempty"`
	QueueSeconds       *float64     `json:"queue_seconds,omitempty"`
	TimeLimitSeconds   *float64     `json:"time_limit_seconds,omitempty"`
	TimeLeftSeconds    *float64     `json:"time_left_seconds,omitempty"`
	Health             string       `json:"health"`
	HealthMessage      string       `json:"health_message"`
	ObservedAt         *time.Time   `json:"observed_at"`
	Values             models.JSONB `json:"values"`
}

// Record is the generic labels-and-values projection consumed by configurable views.
type Record struct {
	ID         string       `json:"id"`
	Labels     models.JSONB `json:"labels"`
	Values     models.JSONB `json:"values"`
	Status     string       `json:"status,omitempty"`
	ObservedAt *time.Time   `json:"observed_at,omitempty"`
}

func ItemFromCurrent(row models.JobCurrent) Item {
	values := row.Values
	if values == nil {
		values = models.JSONB{}
	}
	return Item{
		JobID:           row.JobID,
		User:            row.User,
		JobName:         row.JobName,
		State:           strings.ToLower(row.State),
		Reason:          row.Reason,
		Partition:       row.Partition,
		CPU:             row.CPU,
		AllocatedCPU:    row.AllocatedCPU,
		Memory:          row.Memory,
		AllocatedMemory: row.AllocatedMemory,
		ReadBPS:         row.ReadBPS,
		WriteBPS:        row.WriteBPS,
		Processes:       row.Processes,
		AllocatedGPU:    row.AllocatedGPU,
		GPUMemory:       row.GPUMemory,
		GPUProcesses:    row.GPUProcesses,
		GPUUsagePercent: row.GPUUsagePercent,
		SubmitTime:      row.SubmitTime,
		StartTime:       row.StartTime,
		ElapsedSeconds:  row.ElapsedSeconds,
		QueueSeconds:    row.QueueSeconds,
		Health:          row.Health,
		HealthMessage:   row.HealthMessage,
		ObservedAt:      &row.LastObservedAt,
		Values:          values,
	}
}
