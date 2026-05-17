package models

import "time"

type Role struct {
	ID          uint             `gorm:"primaryKey" json:"id"`
	Name        string           `gorm:"size:32;uniqueIndex;not null" json:"name"`
	DisplayName string           `gorm:"size:64;not null" json:"display_name"`
	Description string           `gorm:"size:255" json:"description"`
	BuiltIn     bool             `gorm:"default:false" json:"built_in"`
	Status      string           `gorm:"size:32;default:active" json:"status"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
	Permissions []RolePermission `gorm:"foreignKey:RoleName;references:Name" json:"permissions,omitempty"`
}

type RolePermission struct {
	ID         uint      `gorm:"primaryKey" json:"id"`
	RoleName   string    `gorm:"size:32;index;not null" json:"role_name"`
	Permission string    `gorm:"size:128;not null" json:"permission"`
	CreatedAt  time.Time `json:"created_at"`
}
