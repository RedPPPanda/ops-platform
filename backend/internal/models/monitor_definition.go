package models

import "time"

// MonitorDefinition is the user-facing definition of one Prometheus metric or
// query. It deliberately keeps source labels separate from the stable platform
// fields described by MonitorFieldMapping.
type MonitorDefinition struct {
	ID                            uint                               `gorm:"primaryKey" json:"id"`
	Key                           string                             `gorm:"size:160;not null;uniqueIndex" json:"key"`
	Name                          string                             `gorm:"size:160;not null" json:"name"`
	Description                   string                             `gorm:"size:512" json:"description"`
	DataSourceID                  uint                               `gorm:"not null;index" json:"data_source_id"`
	DataSource                    DataSource                         `json:"data_source,omitempty"`
	SourceMode                    string                             `gorm:"size:32;not null;default:metric_name;index" json:"source_mode"`
	MetricName                    string                             `gorm:"size:512" json:"metric_name"`
	Query                         string                             `gorm:"type:text" json:"query"`
	Selector                      JSONB                              `gorm:"type:jsonb;default:'{}'" json:"selector"`
	SampleInterval                int                                `gorm:"default:60" json:"sample_interval_seconds"`
	StaleAfterSeconds             int                                `gorm:"default:180" json:"stale_after_seconds"`
	RetentionSeconds              int                                `gorm:"default:604800" json:"retention_seconds"`
	MaxSeries                     int                                `gorm:"default:5000" json:"max_series"`
	MaxRetentionSamples           int64                              `gorm:"default:5000000" json:"max_retention_samples"`
	SensitiveFieldsConfirmed      bool                               `gorm:"default:false" json:"sensitive_fields_confirmed"`
	StoragePolicy                 string                             `gorm:"size:32;not null;default:current" json:"storage_policy"`
	IdentityStrategy              string                             `gorm:"size:64;not null;default:direct" json:"identity_strategy"`
	IdentityReferenceDefinitionID *uint                              `gorm:"index" json:"identity_reference_definition_id,omitempty"`
	PublishedVersionID            *uint                              `gorm:"index" json:"published_version_id,omitempty"`
	Status                        string                             `gorm:"size:32;not null;default:draft;index" json:"status"`
	Enabled                       bool                               `gorm:"default:true;index" json:"enabled"`
	CreatedAt                     time.Time                          `json:"created_at"`
	UpdatedAt                     time.Time                          `json:"updated_at"`
	FieldMappings                 []MonitorFieldMapping              `json:"field_mappings,omitempty"`
	ConsumerBindings              []MonitorDefinitionConsumerBinding `json:"consumer_bindings,omitempty"`
}

type MonitorDefinitionConsumerBinding struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	MonitorDefinitionID uint      `gorm:"not null;uniqueIndex:idx_monitor_definition_consumer;index" json:"monitor_definition_id"`
	ConsumerKey         string    `gorm:"size:160;not null;uniqueIndex:idx_monitor_definition_consumer;index" json:"consumer_key"`
	Title               string    `gorm:"size:160;not null" json:"title"`
	Enabled             bool      `gorm:"not null;default:true;index" json:"enabled"`
	Priority            int       `gorm:"not null;default:100" json:"priority"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// MonitorDefinitionActiveConsumerBinding is the published consumer projection.
// Draft edits never alter this table, so consumers keep reading the last known
// good configuration until a new version is published atomically.
type MonitorDefinitionActiveConsumerBinding struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	MonitorDefinitionID uint      `gorm:"not null;uniqueIndex:idx_monitor_definition_active_consumer;index" json:"monitor_definition_id"`
	ConsumerKey         string    `gorm:"size:160;not null;uniqueIndex:idx_monitor_definition_active_consumer;index" json:"consumer_key"`
	Title               string    `gorm:"size:160;not null" json:"title"`
	Enabled             bool      `gorm:"not null;default:true;index" json:"enabled"`
	Priority            int       `gorm:"not null;default:100" json:"priority"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// MonitorFieldMapping maps a Prometheus output label (or the sample value) to
// a stable, user-managed platform field key such as job.array_job_id.
type MonitorFieldMapping struct {
	ID                  uint                   `gorm:"primaryKey" json:"id"`
	MonitorDefinitionID uint                   `gorm:"not null;uniqueIndex:idx_monitor_field_mapping_key;index" json:"monitor_definition_id"`
	FieldKey            string                 `gorm:"size:160;not null;uniqueIndex:idx_monitor_field_mapping_key" json:"field_key"`
	DisplayName         string                 `gorm:"size:160;not null" json:"display_name"`
	SourceKind          string                 `gorm:"size:32;not null;default:label" json:"source_kind"`
	SourceKey           string                 `gorm:"size:160" json:"source_key"`
	ValueType           string                 `gorm:"size:32;not null;default:string" json:"value_type"`
	Unit                string                 `gorm:"size:64" json:"unit"`
	Role                string                 `gorm:"size:32;not null;default:attribute" json:"role"`
	Required            bool                   `gorm:"default:false" json:"required"`
	UniqueKeyPart       bool                   `gorm:"default:false" json:"unique_key_part"`
	MissingPolicy       string                 `gorm:"size:32;not null;default:empty" json:"missing_policy"`
	DefaultValue        string                 `gorm:"type:text" json:"default_value"`
	IgnoredValues       StringList             `gorm:"type:jsonb;default:'[]'" json:"ignored_values"`
	IgnoreWhen          MonitorFieldConditions `gorm:"type:jsonb;default:'[]'" json:"ignore_when"`
	ConflictPolicy      string                 `gorm:"size:32;not null;default:fill_if_empty" json:"conflict_policy"`
	Priority            int                    `gorm:"default:100" json:"priority"`
	CreatedAt           time.Time              `json:"created_at"`
	UpdatedAt           time.Time              `json:"updated_at"`
}

type MonitorDefinitionVersion struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	MonitorDefinitionID uint      `gorm:"not null;index" json:"monitor_definition_id"`
	Version             int       `gorm:"not null" json:"version"`
	Snapshot            JSONB     `gorm:"type:jsonb;default:'{}'" json:"snapshot"`
	Status              string    `gorm:"size:32;not null;default:draft;index" json:"status"`
	CreatedBy           string    `gorm:"size:128" json:"created_by"`
	CreatedAt           time.Time `json:"created_at"`
}

type MonitorPublishRun struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	MonitorDefinitionID uint      `gorm:"not null;index" json:"monitor_definition_id"`
	Action              string    `gorm:"size:32;not null;index" json:"action"`
	Status              string    `gorm:"size:32;not null;index" json:"status"`
	Diagnostics         JSONB     `gorm:"type:jsonb;default:'{}'" json:"diagnostics"`
	Actor               string    `gorm:"size:128" json:"actor"`
	CreatedAt           time.Time `json:"created_at"`
}

// MonitorDefinitionDependency is a queryable projection of upstream sources
// and stable output fields. Downstream consumers will be added incrementally.
type MonitorDefinitionDependency struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	MonitorDefinitionID uint      `gorm:"not null;index" json:"monitor_definition_id"`
	Direction           string    `gorm:"size:16;not null;index" json:"direction"`
	TargetType          string    `gorm:"size:64;not null;index" json:"target_type"`
	TargetKey           string    `gorm:"size:255;not null;index" json:"target_key"`
	Title               string    `gorm:"size:255" json:"title"`
	Metadata            JSONB     `gorm:"type:jsonb;default:'{}'" json:"metadata"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

// MonitorDefinitionCurrent stores the latest materialized stable row for a
// definition. Consumers read this table by stable field keys and never need to
// know the exporter label names used to produce it.
type MonitorDefinitionCurrent struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	MonitorDefinitionID uint      `gorm:"not null;uniqueIndex:idx_monitor_definition_current_identity;index" json:"monitor_definition_id"`
	Identity            string    `gorm:"size:512;not null;uniqueIndex:idx_monitor_definition_current_identity" json:"identity"`
	Fields              JSONB     `gorm:"type:jsonb;default:'{}'" json:"fields"`
	SampledAt           time.Time `gorm:"not null;index" json:"sampled_at"`
	ExpiresAt           time.Time `gorm:"not null;index" json:"expires_at"`
	CreatedAt           time.Time `json:"created_at"`
	UpdatedAt           time.Time `json:"updated_at"`
}

type MonitorDefinitionSample struct {
	ID                  uint      `gorm:"primaryKey" json:"id"`
	MonitorDefinitionID uint      `gorm:"not null;index" json:"monitor_definition_id"`
	Identity            string    `gorm:"size:512;not null;index" json:"identity"`
	Fields              JSONB     `gorm:"type:jsonb;default:'{}'" json:"fields"`
	SampledAt           time.Time `gorm:"not null;index" json:"sampled_at"`
	ExpiresAt           time.Time `gorm:"not null;index" json:"expires_at"`
	CreatedAt           time.Time `json:"created_at"`
}
