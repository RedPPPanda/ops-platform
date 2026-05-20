package models

import "time"

type DataSource struct {
	ID               uint                `gorm:"primaryKey" json:"id"`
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

type ScheduledTask struct {
	ID              uint       `gorm:"primaryKey" json:"id"`
	Key             string     `gorm:"size:128;not null;uniqueIndex" json:"key"`
	Name            string     `gorm:"size:128;not null" json:"name"`
	Type            string     `gorm:"size:64;not null;index" json:"type"`
	Enabled         bool       `gorm:"default:true;index" json:"enabled"`
	IntervalSeconds int        `gorm:"default:60" json:"interval_seconds"`
	Config          JSONB      `gorm:"type:jsonb;default:'{}'" json:"config"`
	Status          string     `gorm:"size:32;default:idle;index" json:"status"`
	LastStartedAt   *time.Time `json:"last_started_at"`
	LastFinishedAt  *time.Time `json:"last_finished_at"`
	LastDurationMS  int64      `json:"last_duration_ms"`
	LastMessage     string     `gorm:"size:1024" json:"last_message"`
	LastError       string     `gorm:"size:1024" json:"last_error"`
	RunCount        int64      `json:"run_count"`
	FailCount       int64      `json:"fail_count"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

type MetricTemplate struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Name        string    `gorm:"size:128;not null" json:"name"`
	Type        string    `gorm:"size:64;not null;index" json:"type"`
	Enabled     bool      `gorm:"default:true;index" json:"enabled"`
	Config      JSONB     `gorm:"type:jsonb;default:'{}'" json:"config"`
	Description string    `gorm:"size:255" json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type MetricTemplateBinding struct {
	ID         uint           `gorm:"primaryKey" json:"id"`
	TemplateID uint           `gorm:"index;not null" json:"template_id"`
	Template   MetricTemplate `json:"template,omitempty"`
	TargetType string         `gorm:"size:32;default:global;index" json:"target_type"`
	ClusterID  *uint          `gorm:"index" json:"cluster_id"`
	Cluster    *Cluster       `json:"cluster,omitempty"`
	NodeID     *uint          `gorm:"index" json:"node_id"`
	Node       *Node          `json:"node,omitempty"`
	Role       string         `gorm:"size:64;index" json:"role"`
	Selector   JSONB          `gorm:"type:jsonb;default:'{}'" json:"selector"`
	Priority   int            `gorm:"default:100;index" json:"priority"`
	Enabled    bool           `gorm:"default:true;index" json:"enabled"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
}

type AlertRule struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	Name         string     `gorm:"size:128;not null" json:"name"`
	Key          string     `gorm:"size:128;not null;index" json:"key"`
	DataSourceID uint       `gorm:"index;not null" json:"data_source_id"`
	DataSource   DataSource `json:"data_source,omitempty"`
	ScopeType    string     `gorm:"size:32;default:global;index" json:"scope_type"`
	ClusterID    *uint      `gorm:"index" json:"cluster_id"`
	Cluster      *Cluster   `json:"cluster,omitempty"`
	NodeID       *uint      `gorm:"index" json:"node_id"`
	Node         *Node      `json:"node,omitempty"`
	Selector     JSONB      `gorm:"type:jsonb;default:'{}'" json:"selector"`
	Query        string     `gorm:"type:text;not null" json:"query"`
	Operator     string     `gorm:"size:8;default:>" json:"operator"`
	Threshold    float64    `json:"threshold"`
	Severity     string     `gorm:"size:32;default:warning" json:"severity"`
	Unit         string     `gorm:"size:32" json:"unit"`
	Limit        int        `gorm:"default:10" json:"limit"`
	Priority     int        `gorm:"default:100" json:"priority"`
	Enabled      bool       `gorm:"default:true" json:"enabled"`
	Description  string     `gorm:"size:255" json:"description"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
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
	Value          float64    `json:"value"`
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
