package models

import "time"

type DataSource struct {
	ID               uint                `gorm:"primaryKey" json:"id"`
	DefinitionSource string              `gorm:"size:32;default:config_file;index" json:"definition_source"`
	DefinitionKey    string              `gorm:"size:160;index" json:"definition_key"`
	Name             string              `gorm:"size:128;not null" json:"name"`
	Type             string              `gorm:"size:32;not null;index" json:"type"`
	URL              string              `gorm:"size:512;not null" json:"url"`
	AuthType         string              `gorm:"size:32;default:none" json:"auth_type"`
	Username         string              `gorm:"size:128" json:"username,omitempty"`
	Password         string              `gorm:"size:512" json:"-"`
	Token            string              `gorm:"size:1024" json:"-"`
	TimeoutSeconds   int                 `gorm:"default:5" json:"timeout_seconds"`
	Status           string              `gorm:"size:32;default:unknown;index" json:"status"`
	Description      string              `gorm:"size:255" json:"description"`
	Config           JSONB               `gorm:"type:jsonb;default:'{}'" json:"config"`
	LastCheckedAt    *time.Time          `json:"last_checked_at"`
	LastCheckMessage string              `gorm:"size:512" json:"last_check_message"`
	Clusters         []Cluster           `gorm:"many2many:data_source_clusters;" json:"clusters,omitempty"`
	ClusterBindings  []DataSourceCluster `json:"-"`
	CreatedAt        time.Time           `json:"created_at"`
	UpdatedAt        time.Time           `json:"updated_at"`
}

type DataSourceCluster struct {
	DataSourceID uint      `gorm:"primaryKey" json:"data_source_id"`
	ClusterID    uint      `gorm:"primaryKey" json:"cluster_id"`
	CreatedAt    time.Time `json:"created_at"`
}

type ScheduledTaskState struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	Key            string     `gorm:"size:128;not null;uniqueIndex" json:"key"`
	Status         string     `gorm:"size:32;default:idle;index" json:"status"`
	LastStartedAt  *time.Time `json:"last_started_at"`
	LastFinishedAt *time.Time `json:"last_finished_at"`
	LastDurationMS int64      `json:"last_duration_ms"`
	LastMessage    string     `gorm:"size:1024" json:"last_message"`
	LastError      string     `gorm:"size:1024" json:"last_error"`
	LastDetails    JSONB      `gorm:"type:jsonb;default:'{}'" json:"last_details,omitempty"`
	RunCount       int64      `json:"run_count"`
	FailCount      int64      `json:"fail_count"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type DataFileArchiveConfig struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	Enabled         bool       `gorm:"default:false;index" json:"enabled"`
	Path            string     `gorm:"size:1024" json:"path"`
	IntervalSeconds int        `gorm:"default:3600" json:"interval_seconds"`
	BatchSize       int        `gorm:"default:2000" json:"batch_size"`
	MaxRowsPerRun   int        `gorm:"default:50000" json:"max_rows_per_run"`
	LastStartedAt   *time.Time `json:"last_started_at"`
	LastFinishedAt  *time.Time `json:"last_finished_at"`
	LastStatus      string     `gorm:"size:32" json:"last_status"`
	LastMessage     string     `gorm:"size:1024" json:"last_message"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type DataFileArchiveCursor struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	TableName string    `gorm:"size:128;not null;uniqueIndex" json:"table_name"`
	CursorAt  time.Time `gorm:"index" json:"cursor_at"`
	CursorID  uint64    `json:"cursor_id"`
	// ExportedRows is the lifetime number of rows appended by archive runs; it
	// is not a count of unique IDs currently present in archive files.
	ExportedRows uint64    `gorm:"default:0" json:"exported_rows"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type MetricTemplate struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	DefinitionSource string    `gorm:"size:32;default:config_file;index" json:"definition_source"`
	DefinitionKey    string    `gorm:"size:160;index" json:"definition_key"`
	Name             string    `gorm:"size:128;not null" json:"name"`
	Type             string    `gorm:"size:64;not null;index" json:"type"`
	Enabled          bool      `gorm:"default:true;index" json:"enabled"`
	Config           JSONB     `gorm:"type:jsonb;default:'{}'" json:"config"`
	Description      string    `gorm:"size:255" json:"description"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type MetricTemplateBinding struct {
	ID               uint           `gorm:"primaryKey" json:"id"`
	DefinitionSource string         `gorm:"size:32;default:config_file;index" json:"definition_source"`
	DefinitionKey    string         `gorm:"size:160;index" json:"definition_key"`
	TemplateID       uint           `gorm:"index;not null" json:"template_id"`
	Template         MetricTemplate `json:"template,omitempty"`
	TargetType       string         `gorm:"size:32;default:global;index" json:"target_type"`
	ClusterID        *uint          `gorm:"index" json:"cluster_id"`
	Cluster          *Cluster       `json:"cluster,omitempty"`
	NodeID           *uint          `gorm:"index" json:"node_id"`
	Node             *Node          `json:"node,omitempty"`
	Role             string         `gorm:"size:64;index" json:"role"`
	Selector         JSONB          `gorm:"type:jsonb;default:'{}'" json:"selector"`
	Priority         int            `gorm:"default:100;index" json:"priority"`
	Enabled          bool           `gorm:"default:true;index" json:"enabled"`
	CreatedAt        time.Time      `json:"created_at"`
	UpdatedAt        time.Time      `json:"updated_at"`
}

type AlertRule struct {
	ID               uint              `gorm:"primaryKey" json:"id"`
	DefinitionSource string            `gorm:"size:32;default:config_file;index" json:"definition_source"`
	DefinitionKey    string            `gorm:"size:160;index" json:"definition_key"`
	Name             string            `gorm:"size:128;not null" json:"name"`
	Key              string            `gorm:"size:128;not null;index" json:"key"`
	RuleType         string            `gorm:"size:32;default:promql;index" json:"rule_type"`
	DataSourceID     *uint             `gorm:"index" json:"data_source_id"`
	DataSource       *DataSource       `json:"data_source,omitempty"`
	VariableID       *uint             `gorm:"index" json:"variable_id"`
	Variable         *PlatformVariable `json:"variable,omitempty"`
	ScopeType        string            `gorm:"size:32;default:global;index" json:"scope_type"`
	ClusterID        *uint             `gorm:"index" json:"cluster_id"`
	Cluster          *Cluster          `json:"cluster,omitempty"`
	NodeID           *uint             `gorm:"index" json:"node_id"`
	Node             *Node             `json:"node,omitempty"`
	Selector         JSONB             `gorm:"type:jsonb;default:'{}'" json:"selector"`
	Query            string            `gorm:"type:text" json:"query"`
	Operator         string            `gorm:"size:16;default:>" json:"operator"`
	Threshold        float64           `json:"threshold"`
	ValueString      string            `gorm:"size:512" json:"value_string"`
	ForSeconds       int               `gorm:"default:0" json:"for_seconds"`
	GroupBy          JSONB             `gorm:"type:jsonb;default:'{}'" json:"group_by"`
	Severity         string            `gorm:"size:32;default:warning" json:"severity"`
	Unit             string            `gorm:"size:32" json:"unit"`
	Limit            int               `gorm:"default:10" json:"limit"`
	Priority         int               `gorm:"default:100" json:"priority"`
	Enabled          bool              `gorm:"default:true" json:"enabled"`
	Description      string            `gorm:"size:255" json:"description"`
	CreatedAt        time.Time         `json:"created_at"`
	UpdatedAt        time.Time         `json:"updated_at"`
}

type PlatformVariable struct {
	ID               uint            `gorm:"primaryKey" json:"id"`
	DefinitionSource string          `gorm:"size:32;default:config_file;index" json:"definition_source"`
	DefinitionKey    string          `gorm:"size:160;index" json:"definition_key"`
	Key              string          `gorm:"size:160;not null;uniqueIndex" json:"key"`
	Name             string          `gorm:"size:128;not null" json:"name"`
	SourceType       string          `gorm:"size:64;not null;index" json:"source_type"`
	ValueType        string          `gorm:"size:32;not null;index" json:"value_type"`
	ScopeType        string          `gorm:"size:32;default:global;index" json:"scope_type"`
	DataSourceID     *uint           `gorm:"index" json:"data_source_id"`
	DataSource       *DataSource     `json:"data_source,omitempty"`
	MetricTemplateID *uint           `gorm:"index" json:"metric_template_id"`
	MetricTemplate   *MetricTemplate `json:"metric_template,omitempty"`
	Unit             string          `gorm:"size:32" json:"unit"`
	ManagedBy        string          `gorm:"size:32;default:user;index" json:"managed_by"`
	Category         string          `gorm:"size:64;default:custom;index" json:"category"`
	Visibility       string          `gorm:"size:32;default:normal;index" json:"visibility"`
	Editable         bool            `gorm:"default:true;index" json:"editable"`
	LockFields       JSONB           `gorm:"type:jsonb;default:'{}'" json:"lock_fields"`
	Dimensions       JSONB           `gorm:"type:jsonb;default:'{}'" json:"dimensions"`
	Config           JSONB           `gorm:"type:jsonb;default:'{}'" json:"config"`
	RefreshSeconds   int             `gorm:"default:60" json:"refresh_seconds"`
	RetentionSeconds int             `gorm:"default:604800" json:"retention_seconds"`
	Priority         int             `gorm:"default:100;index" json:"priority"`
	Enabled          bool            `gorm:"default:true;index" json:"enabled"`
	Description      string          `gorm:"size:512" json:"description"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

type PlatformVariableSample struct {
	ID          uint             `gorm:"primaryKey" json:"id"`
	VariableID  uint             `gorm:"index;not null" json:"variable_id"`
	Variable    PlatformVariable `json:"variable,omitempty"`
	ClusterID   *uint            `gorm:"index" json:"cluster_id"`
	Cluster     *Cluster         `json:"cluster,omitempty"`
	NodeID      *uint            `gorm:"index" json:"node_id"`
	Node        *Node            `json:"node,omitempty"`
	SubjectType string           `gorm:"size:64;index" json:"subject_type"`
	SubjectKey  string           `gorm:"size:160;index" json:"subject_key"`
	Labels      JSONB            `gorm:"type:jsonb;default:'{}'" json:"labels"`
	ValueNumber *float64         `json:"value_number"`
	ValueString string           `gorm:"size:512" json:"value_string"`
	ValueBool   *bool            `json:"value_bool"`
	Status      string           `gorm:"size:32;default:normal;index" json:"status"`
	ObservedAt  time.Time        `gorm:"index" json:"observed_at"`
	ExpiresAt   *time.Time       `gorm:"index" json:"expires_at"`
	CreatedAt   time.Time        `json:"created_at"`
}

type PlatformVariableLatestSample struct {
	ID          uint             `gorm:"primaryKey" json:"id"`
	SampleID    uint             `gorm:"index" json:"sample_id"`
	VariableID  uint             `gorm:"not null;uniqueIndex:idx_platform_variable_latest_samples_identity,priority:1;index" json:"variable_id"`
	Variable    PlatformVariable `json:"variable,omitempty"`
	IdentityKey string           `gorm:"size:255;not null;uniqueIndex:idx_platform_variable_latest_samples_identity,priority:2" json:"identity_key"`
	ClusterID   *uint            `gorm:"index" json:"cluster_id"`
	Cluster     *Cluster         `json:"cluster,omitempty"`
	NodeID      *uint            `gorm:"index" json:"node_id"`
	Node        *Node            `json:"node,omitempty"`
	SubjectType string           `gorm:"size:64;index" json:"subject_type"`
	SubjectKey  string           `gorm:"size:160;index" json:"subject_key"`
	Labels      JSONB            `gorm:"type:jsonb;default:'{}'" json:"labels"`
	ValueNumber *float64         `json:"value_number"`
	ValueString string           `gorm:"size:512" json:"value_string"`
	ValueBool   *bool            `json:"value_bool"`
	Status      string           `gorm:"size:32;default:normal;index" json:"status"`
	ObservedAt  time.Time        `gorm:"index" json:"observed_at"`
	ExpiresAt   *time.Time       `gorm:"index" json:"expires_at"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
}

type AlertRuleState struct {
	ID              uint              `gorm:"primaryKey" json:"id"`
	AlertRuleID     uint              `gorm:"index;not null" json:"alert_rule_id"`
	AlertRule       AlertRule         `json:"alert_rule,omitempty"`
	VariableID      *uint             `gorm:"index" json:"variable_id"`
	Variable        *PlatformVariable `json:"variable,omitempty"`
	Fingerprint     string            `gorm:"size:255;not null;uniqueIndex" json:"fingerprint"`
	ClusterID       *uint             `gorm:"index" json:"cluster_id"`
	NodeID          *uint             `gorm:"index" json:"node_id"`
	SubjectType     string            `gorm:"size:64;index" json:"subject_type"`
	SubjectKey      string            `gorm:"size:160;index" json:"subject_key"`
	Labels          JSONB             `gorm:"type:jsonb;default:'{}'" json:"labels"`
	ConditionMet    bool              `gorm:"default:false;index" json:"condition_met"`
	PendingSince    *time.Time        `json:"pending_since"`
	FirstMatchedAt  *time.Time        `json:"first_matched_at"`
	LastMatchedAt   *time.Time        `json:"last_matched_at"`
	LastEvaluatedAt *time.Time        `gorm:"index" json:"last_evaluated_at"`
	FiredAt         *time.Time        `json:"fired_at"`
	ResolvedAt      *time.Time        `json:"resolved_at"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

type AlertEvent struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	AlertRuleID    uint       `gorm:"index;not null" json:"alert_rule_id"`
	AlertRule      AlertRule  `json:"alert_rule,omitempty"`
	ClusterID      uint       `gorm:"index;not null" json:"cluster_id"`
	Cluster        Cluster    `json:"cluster,omitempty"`
	NodeID         *uint      `gorm:"index" json:"node_id"`
	Node           *Node      `json:"node,omitempty"`
	Fingerprint    string     `gorm:"size:255;not null;uniqueIndex" json:"fingerprint"`
	Hostname       string     `gorm:"size:128;index" json:"hostname"`
	MetricKey      string     `gorm:"size:128;index" json:"metric_key"`
	Title          string     `gorm:"size:128;not null" json:"title"`
	Severity       string     `gorm:"size:32;index" json:"severity"`
	Status         string     `gorm:"size:32;index" json:"status"`
	Labels         JSONB      `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Value          float64    `json:"value"`
	ValueText      string     `gorm:"size:512" json:"value_text"`
	Unit           string     `gorm:"size:32" json:"unit"`
	Message        string     `gorm:"size:512" json:"message"`
	FirstFiredAt   time.Time  `json:"first_fired_at"`
	LastFiredAt    time.Time  `json:"last_fired_at"`
	ResolvedAt     *time.Time `json:"resolved_at"`
	AcknowledgedBy string     `gorm:"size:128" json:"acknowledged_by"`
	AcknowledgedAt *time.Time `json:"acknowledged_at"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

type AlertEventHistory struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	AlertEventID *uint      `gorm:"index" json:"alert_event_id"`
	AlertEvent   AlertEvent `json:"alert_event,omitempty"`
	AlertRuleID  uint       `gorm:"index;not null" json:"alert_rule_id"`
	AlertRule    AlertRule  `json:"alert_rule,omitempty"`
	ClusterID    uint       `gorm:"index;not null" json:"cluster_id"`
	Cluster      Cluster    `json:"cluster,omitempty"`
	NodeID       *uint      `gorm:"index" json:"node_id"`
	Node         *Node      `json:"node,omitempty"`
	Fingerprint  string     `gorm:"size:255;index" json:"fingerprint"`
	Hostname     string     `gorm:"size:128;index" json:"hostname"`
	MetricKey    string     `gorm:"size:128;index" json:"metric_key"`
	Title        string     `gorm:"size:128;not null" json:"title"`
	Severity     string     `gorm:"size:32;index" json:"severity"`
	Action       string     `gorm:"size:32;index" json:"action"`
	StatusBefore string     `gorm:"size:32" json:"status_before"`
	StatusAfter  string     `gorm:"size:32;index" json:"status_after"`
	Labels       JSONB      `gorm:"type:jsonb;default:'{}'" json:"labels"`
	Value        float64    `json:"value"`
	ValueText    string     `gorm:"size:512" json:"value_text"`
	Unit         string     `gorm:"size:32" json:"unit"`
	Message      string     `gorm:"size:512" json:"message"`
	Actor        string     `gorm:"size:128;index" json:"actor"`
	OccurredAt   time.Time  `gorm:"index" json:"occurred_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

type AlertNotificationChannel struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	DefinitionSource string    `gorm:"size:32;default:config_file;index" json:"definition_source"`
	DefinitionKey    string    `gorm:"size:160;index" json:"definition_key"`
	Key              string    `gorm:"size:128;not null;index" json:"key"`
	Name             string    `gorm:"size:128;not null" json:"name"`
	Type             string    `gorm:"size:32;not null;index" json:"type"`
	Enabled          bool      `gorm:"default:true;index" json:"enabled"`
	Config           JSONB     `gorm:"type:jsonb;default:'{}'" json:"config"`
	Description      string    `gorm:"size:512" json:"description"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type AlertNotificationPolicy struct {
	ID                    uint      `gorm:"primaryKey" json:"id"`
	DefinitionSource      string    `gorm:"size:32;default:config_file;index" json:"definition_source"`
	DefinitionKey         string    `gorm:"size:160;index" json:"definition_key"`
	Key                   string    `gorm:"size:128;not null;index" json:"key"`
	Name                  string    `gorm:"size:128;not null" json:"name"`
	Enabled               bool      `gorm:"default:true;index" json:"enabled"`
	Match                 JSONB     `gorm:"type:jsonb;default:'{}'" json:"match"`
	Routes                JSONB     `gorm:"type:jsonb;default:'{}'" json:"routes"`
	Priority              int       `gorm:"default:100;index" json:"priority"`
	RepeatIntervalSeconds int       `gorm:"default:1800" json:"repeat_interval_seconds"`
	Description           string    `gorm:"size:512" json:"description"`
	CreatedAt             time.Time `json:"created_at"`
	UpdatedAt             time.Time `json:"updated_at"`
}

type AlertNotificationDelivery struct {
	ID             uint                     `gorm:"primaryKey" json:"id"`
	AlertEventID   *uint                    `gorm:"index" json:"alert_event_id"`
	AlertEvent     AlertEvent               `json:"alert_event,omitempty"`
	AlertRuleID    *uint                    `gorm:"index" json:"alert_rule_id"`
	AlertRule      AlertRule                `json:"alert_rule,omitempty"`
	PolicyID       *uint                    `gorm:"index" json:"policy_id"`
	Policy         AlertNotificationPolicy  `json:"policy,omitempty"`
	PolicyKey      string                   `gorm:"size:128;index" json:"policy_key"`
	ChannelID      uint                     `gorm:"index;not null" json:"channel_id"`
	Channel        AlertNotificationChannel `json:"channel,omitempty"`
	ChannelKey     string                   `gorm:"size:128;index" json:"channel_key"`
	ChannelType    string                   `gorm:"size:32;index" json:"channel_type"`
	RecipientType  string                   `gorm:"size:32;index" json:"recipient_type"`
	RecipientKey   string                   `gorm:"size:512;index" json:"recipient_key"`
	RecipientAddr  string                   `gorm:"size:1024" json:"recipient_address"`
	AlertCount     int                      `gorm:"default:1" json:"alert_count"`
	Subject        string                   `gorm:"size:512" json:"subject"`
	ContentPreview string                   `gorm:"type:text" json:"content_preview"`
	Fingerprint    string                   `gorm:"size:255;index" json:"fingerprint"`
	EventStatus    string                   `gorm:"size:32;index" json:"event_status"`
	NotifyAction   string                   `gorm:"size:32;index" json:"notify_action"`
	Status         string                   `gorm:"size:32;index" json:"status"`
	RequestPayload string                   `gorm:"type:text" json:"request_payload"`
	ResponseStatus int                      `json:"response_status"`
	ResponseBody   string                   `gorm:"type:text" json:"response_body"`
	Error          string                   `gorm:"type:text" json:"error"`
	Attempt        int                      `gorm:"default:1" json:"attempt"`
	SentAt         *time.Time               `gorm:"index" json:"sent_at"`
	CreatedAt      time.Time                `json:"created_at"`
	UpdatedAt      time.Time                `json:"updated_at"`
}
