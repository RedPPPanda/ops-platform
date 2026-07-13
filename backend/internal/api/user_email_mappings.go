package api

import (
	"fmt"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type UserEmailMappingRequest struct {
	Username     string `json:"username"`
	Email        string `json:"email"`
	Source       string `json:"source"`
	Enabled      *bool  `json:"enabled"`
	LastSyncedAt string `json:"last_synced_at"`
}

type UserEmailResolveRequest struct {
	Username string `json:"username"`
}

func ListUserEmailMappings(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.UserEmailMapping{})
	if enabled := strings.TrimSpace(c.Query("enabled")); enabled != "" {
		query = query.Where("enabled = ?", enabled == "true" || enabled == "1")
	}
	if source := strings.TrimSpace(c.Query("source")); source != "" {
		query = query.Where("source = ?", source)
	}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		like := "%" + q + "%"
		query = query.Where("username ILIKE ? OR email ILIKE ?", like, like)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count user email mappings failed"})
		return
	}
	var items []models.UserEmailMapping
	if err := query.Order("username ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list user email mappings failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func CreateUserEmailMapping(c *gin.Context) {
	var req UserEmailMappingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item, err := userEmailMappingFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := database.DB.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create user email mapping failed"})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func UpdateUserEmailMapping(c *gin.Context) {
	var existing models.UserEmailMapping
	if err := database.DB.Where("id = ?", c.Param("id")).First(&existing).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user email mapping not found"})
		return
	}
	var req UserEmailMappingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item, err := userEmailMappingFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.ID = existing.ID
	item.CreatedAt = existing.CreatedAt
	if err := database.DB.Session(&gorm.Session{FullSaveAssociations: false}).Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update user email mapping failed"})
		return
	}
	c.JSON(http.StatusOK, item)
}

func DeleteUserEmailMapping(c *gin.Context) {
	var item models.UserEmailMapping
	if err := database.DB.Where("id = ?", c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user email mapping not found"})
		return
	}
	if err := database.DB.Delete(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete user email mapping failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func EnableUserEmailMapping(c *gin.Context) {
	setUserEmailMappingEnabled(c, true)
}

func DisableUserEmailMapping(c *gin.Context) {
	setUserEmailMappingEnabled(c, false)
}

func ResolveUserEmailMapping(c *gin.Context) {
	var req UserEmailResolveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	username := strings.TrimSpace(req.Username)
	if username == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username is required"})
		return
	}
	mapping, ok, err := findEnabledUserEmailMapping(username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "resolve user email mapping failed"})
		return
	}
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "user email mapping not found", "username": username})
		return
	}
	c.JSON(http.StatusOK, mapping)
}

func setUserEmailMappingEnabled(c *gin.Context, enabled bool) {
	id, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid user email mapping id"})
		return
	}
	var item models.UserEmailMapping
	if err := database.DB.Where("id = ?", uint(id)).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user email mapping not found"})
		return
	}
	if err := database.DB.Model(&item).Update("enabled", enabled).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update user email mapping status failed"})
		return
	}
	item.Enabled = enabled
	c.JSON(http.StatusOK, item)
}

func userEmailMappingFromRequest(req UserEmailMappingRequest) (models.UserEmailMapping, error) {
	username := strings.TrimSpace(req.Username)
	email := strings.TrimSpace(req.Email)
	source := defaultString(strings.TrimSpace(req.Source), "manual")
	if username == "" {
		return models.UserEmailMapping{}, fmt.Errorf("username is required")
	}
	if email == "" {
		return models.UserEmailMapping{}, fmt.Errorf("email is required")
	}
	if _, err := mail.ParseAddress(email); err != nil {
		return models.UserEmailMapping{}, fmt.Errorf("email is invalid")
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	var lastSyncedAt *time.Time
	if text := strings.TrimSpace(req.LastSyncedAt); text != "" {
		parsed, err := time.Parse(time.RFC3339, text)
		if err != nil {
			return models.UserEmailMapping{}, fmt.Errorf("last_synced_at must be RFC3339")
		}
		lastSyncedAt = &parsed
	}
	return models.UserEmailMapping{
		Username:     username,
		Email:        email,
		Source:       source,
		LastSyncedAt: lastSyncedAt,
		Enabled:      enabled,
	}, nil
}

func findEnabledUserEmailMapping(username string) (models.UserEmailMapping, bool, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return models.UserEmailMapping{}, false, nil
	}
	var item models.UserEmailMapping
	err := database.DB.Where("LOWER(username) = LOWER(?) AND enabled = ?", username, true).First(&item).Error
	if err == nil {
		return item, true, nil
	}
	if err == gorm.ErrRecordNotFound {
		return models.UserEmailMapping{}, false, nil
	}
	return models.UserEmailMapping{}, false, err
}
