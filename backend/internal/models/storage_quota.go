package models

import (
	"fmt"
	"strings"
	"time"
)

const (
	StorageQuotaScopeFilesystem = "filesystem"
	StorageQuotaScopeFileset    = "fileset"
)

// NormalizeStorageQuotaScope accepts only the explicit scope values emitted by
// the GPFS exporter. An empty or unknown value is deliberately not inferred
// from fileset.
func NormalizeStorageQuotaScope(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case StorageQuotaScopeFilesystem:
		return StorageQuotaScopeFilesystem, true
	case StorageQuotaScopeFileset:
		return StorageQuotaScopeFileset, true
	default:
		return "", false
	}
}

// ValidateStorageQuotaScope checks the source-declared scope and its expected
// fileset relationship without rewriting either source value.
func ValidateStorageQuotaScope(scope, fileset string) error {
	normalized, ok := NormalizeStorageQuotaScope(scope)
	if !ok {
		return fmt.Errorf("unsupported or missing quota_scope %q", scope)
	}
	fileset = strings.TrimSpace(fileset)
	switch normalized {
	case StorageQuotaScopeFilesystem:
		if fileset != "" {
			return fmt.Errorf("filesystem quota_scope must have an empty fileset, got %q", fileset)
		}
	case StorageQuotaScopeFileset:
		if fileset == "" {
			return fmt.Errorf("fileset quota_scope must have a non-empty fileset")
		}
	}
	return nil
}

// StorageQuotaSample stores one GPFS user quota observation. QuotaScope is the
// source-declared filesystem/fileset scope. Fileset is empty for a valid
// filesystem-level quota; it remains an identity component rather than a
// value to infer the scope from.
type StorageQuotaSample struct {
	ID              uint      `gorm:"primaryKey" json:"id"`
	ClusterID       uint      `gorm:"not null;uniqueIndex:idx_storage_quota_identity,priority:1;index" json:"cluster_id"`
	Cluster         Cluster   `json:"cluster,omitempty"`
	Filesystem      string    `gorm:"size:160;not null;uniqueIndex:idx_storage_quota_identity,priority:2;index" json:"filesystem"`
	Fileset         string    `gorm:"size:160;not null;uniqueIndex:idx_storage_quota_identity,priority:3;index" json:"fileset"`
	QuotaScope      string    `gorm:"size:32;index" json:"quota_scope"`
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
