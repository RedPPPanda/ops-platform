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

type MetricProfile struct {
	ID           uint       `gorm:"primaryKey" json:"id"`
	Name         string     `gorm:"size:128;not null" json:"name"`
	DataSourceID uint       `gorm:"index;not null" json:"data_source_id"`
	DataSource   DataSource `json:"data_source,omitempty"`
	ScopeType    string     `gorm:"size:32;default:global;index" json:"scope_type"`
	ClusterID    *uint      `gorm:"index" json:"cluster_id"`
	Cluster      *Cluster   `json:"cluster,omitempty"`
	NodeID       *uint      `gorm:"index" json:"node_id"`
	Node         *Node      `json:"node,omitempty"`
	Priority     int        `gorm:"default:100" json:"priority"`
	Enabled      bool       `gorm:"default:true" json:"enabled"`
	Config       JSONB      `gorm:"type:jsonb;default:'{}'" json:"config"`
	Description  string     `gorm:"size:255" json:"description"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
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
