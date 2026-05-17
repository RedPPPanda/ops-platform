package models

import "time"

type Cluster struct {
	ID             uint      `gorm:"primaryKey" json:"id"`
	Name           string    `gorm:"size:128;not null" json:"name"`
	Code           string    `gorm:"size:64;uniqueIndex;not null" json:"code"`
	Type           string    `gorm:"size:32;not null" json:"type"`
	Environment    string    `gorm:"size:32;default:prod" json:"environment"`
	Status         string    `gorm:"size:32;default:active" json:"status"`
	Endpoint       string    `gorm:"size:255" json:"endpoint"`
	DataSourceType string    `gorm:"size:32" json:"data_source_type"`
	Description    string    `gorm:"size:255" json:"description"`
	Labels         JSONB     `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Metadata       JSONB     `gorm:"type:jsonb;default:'{}'" json:"metadata"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type Node struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	ClusterID      uint       `gorm:"index;not null" json:"cluster_id"`
	Cluster        Cluster    `json:"cluster,omitempty"`
	Hostname       string     `gorm:"size:128;not null;index" json:"hostname"`
	ManagementIP   string     `gorm:"size:64;index" json:"management_ip"`
	ServiceIP      string     `gorm:"size:64" json:"service_ip"`
	Role           string     `gorm:"size:64;index" json:"role"`
	Status         string     `gorm:"size:32;default:unknown;index" json:"status"`
	CPUCoreCount   int        `json:"cpu_core_count"`
	MemoryGB       int        `json:"memory_gb"`
	GPUCount       int        `json:"gpu_count"`
	OS             string     `gorm:"size:128" json:"os"`
	Kernel         string     `gorm:"size:128" json:"kernel"`
	Arch           string     `gorm:"size:64" json:"arch"`
	Description    string     `gorm:"size:255" json:"description"`
	Labels         JSONB      `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Metadata       JSONB      `gorm:"type:jsonb;default:'{}'" json:"metadata"`
	LastObservedAt *time.Time `json:"last_observed_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}
