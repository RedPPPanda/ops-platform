package api

import (
	"fmt"
	"net/http"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type UserNotificationPreferenceRequest struct {
	Username     string `json:"username"`
	EmailEnabled *bool  `json:"email_enabled"`
	MinSeverity  string `json:"min_severity"`
}

func ListUserNotificationPreferences(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.UserNotificationPreference{})
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		query = query.Where("username ILIKE ?", "%"+q+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count user notification preferences failed"})
		return
	}
	var items []models.UserNotificationPreference
	if err := query.Order("username ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list user notification preferences failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func UpsertUserNotificationPreference(c *gin.Context) {
	var req UserNotificationPreferenceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item, err := userNotificationPreferenceFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	var existing models.UserNotificationPreference
	err = database.DB.Where("LOWER(username) = LOWER(?)", item.Username).First(&existing).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load user notification preference failed"})
		return
	}
	if err == nil {
		item.ID = existing.ID
		item.CreatedAt = existing.CreatedAt
	}
	if err := database.DB.Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "save user notification preference failed"})
		return
	}
	c.JSON(http.StatusOK, item)
}

func DeleteUserNotificationPreference(c *gin.Context) {
	var item models.UserNotificationPreference
	if err := database.DB.Where("id = ?", c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user notification preference not found"})
		return
	}
	if err := database.DB.Delete(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete user notification preference failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func userNotificationPreferenceFromRequest(req UserNotificationPreferenceRequest) (models.UserNotificationPreference, error) {
	username := strings.TrimSpace(req.Username)
	if username == "" {
		return models.UserNotificationPreference{}, fmt.Errorf("username is required")
	}
	emailEnabled := true
	if req.EmailEnabled != nil {
		emailEnabled = *req.EmailEnabled
	}
	minSeverity := strings.ToLower(strings.TrimSpace(req.MinSeverity))
	switch minSeverity {
	case "", "info", "warning", "critical":
	default:
		return models.UserNotificationPreference{}, fmt.Errorf("min_severity must be info, warning or critical")
	}
	if minSeverity == "" {
		minSeverity = "warning"
	}
	return models.UserNotificationPreference{
		Username:     username,
		EmailEnabled: emailEnabled,
		MinSeverity:  minSeverity,
	}, nil
}
