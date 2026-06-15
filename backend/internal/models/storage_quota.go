package models

import "time"

type StorageQuotaSample struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	ClusterID       uint      `gorm:"not null;uniqueIndex:idx_storage_quota_identity,priority:1;index" json:"cluster_id"`
	Cluster         Cluster   `json:"cluster,omitempty"`
	Filesystem      string    `gorm:"size:160;not null;uniqueIndex:idx_storage_quota_identity,priority:2;index" json:"filesystem"`
	Fileset         string    `gorm:"size:160;not null;uniqueIndex:idx_storage_quota_identity,priority:3;index" json:"fileset"`
	ObjectType      string    `gorm:"size:64;not null;uniqueIndex:idx_storage_quota_identity,priority:4;index" json:"object_type"`
	ObjectName      string    `gorm:"size:160;not null;uniqueIndex:idx_storage_quota_identity,priority:5;index" json:"object_name"`
	ObjectID        string    `gorm:"size:160" json:"object_id"`
	BlockUsageBytes *float64  `json:"block_usage_bytes"`
	BlockQuotaBytes *float64  `json:"block_quota_bytes"`
	BlockLimitBytes *float64  `json:"block_limit_bytes"`
	BlockUsageRatio *float64  `json:"block_usage_ratio"`
	FilesUsage      *float64  `json:"files_usage"`
	FilesQuota      *float64  `json:"files_quota"`
	FilesLimit      *float64  `json:"files_limit"`
	FilesUsageRatio *float64  `json:"files_usage_ratio"`
	Labels          JSONB     `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Values          JSONB     `gorm:"type:jsonb;default:'{}'" json:"values"`
	ObservedAt      time.Time `gorm:"not null;index" json:"observed_at"`
	LastCollectedAt time.Time `gorm:"not null;index" json:"last_collected_at"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}
