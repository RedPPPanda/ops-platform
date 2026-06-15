package api

import (
	"errors"
	"net/http"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
	"ops-platform/backend/internal/services"

	"github.com/gin-gonic/gin"
)

type CreateUserRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
	Nickname string `json:"nickname"`
	Role     string `json:"role" binding:"required"`
	Status   string `json:"status"`
}

type UpdateUserRequest struct {
	Nickname string `json:"nickname"`
	Role     string `json:"role" binding:"required"`
	Status   string `json:"status"`
}

type ResetPasswordRequest struct {
	Password string `json:"password" binding:"required"`
}

func ListUsers(c *gin.Context) {
	var users []models.User
	if err := database.DB.Order("id ASC").Find(&users).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list users failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": users})
}

func CreateUser(c *gin.Context) {
	var req CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	username := strings.TrimSpace(req.Username)
	if username == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username required"})
		return
	}

	if err := services.ValidatePasswordPolicy(req.Password); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if !roleExists(req.Role) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "role not found"})
		return
	}

	hash, err := services.HashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "hash password failed"})
		return
	}

	user := models.User{
		Username:     username,
		PasswordHash: hash,
		Nickname:     strings.TrimSpace(req.Nickname),
		Role:         strings.TrimSpace(req.Role),
		Status:       normalizeUserStatus(req.Status),
	}

	if err := database.DB.Create(&user).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create user failed"})
		return
	}

	c.JSON(http.StatusCreated, user)
}

func UpdateUser(c *gin.Context) {
	var user models.User
	if err := database.DB.Where("id = ?", c.Param("id")).First(&user).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	var req UpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	if !roleExists(req.Role) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "role not found"})
		return
	}
	nextRole := strings.TrimSpace(req.Role)
	nextStatus := normalizeUserStatus(req.Status)
	if err := ensureAdminContinuity(user, nextRole, nextStatus); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	user.Nickname = strings.TrimSpace(req.Nickname)
	if user.Role != nextRole || user.Status != nextStatus {
		user.TokenVersion++
	}
	user.Role = nextRole
	user.Status = nextStatus

	if err := database.DB.Save(&user).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update user failed"})
		return
	}

	c.JSON(http.StatusOK, user)
}

func ResetUserPassword(c *gin.Context) {
	var user models.User
	if err := database.DB.Where("id = ?", c.Param("id")).First(&user).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	var req ResetPasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	if err := services.ValidatePasswordPolicy(req.Password); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	hash, err := services.HashPassword(req.Password)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "hash password failed"})
		return
	}

	user.PasswordHash = hash
	user.TokenVersion++
	if user.TokenVersion <= 0 {
		user.TokenVersion = 1
	}
	if err := database.DB.Save(&user).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "reset password failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"updated": true})
}

func DeleteUser(c *gin.Context) {
	var user models.User
	if err := database.DB.Where("id = ?", c.Param("id")).First(&user).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "user not found"})
		return
	}

	if currentUserID, exists := c.Get("user_id"); exists && currentUserID == user.ID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cannot delete current user"})
		return
	}
	if err := ensureAdminContinuity(user, "", "disabled"); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := database.DB.Delete(&user).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete user failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func roleExists(roleName string) bool {
	var count int64
	err := database.DB.Model(&models.Role{}).
		Where("name = ? AND status = ?", strings.TrimSpace(roleName), "active").
		Count(&count).Error
	return err == nil && count > 0
}

func normalizeUserStatus(status string) string {
	switch strings.TrimSpace(status) {
	case "disabled":
		return "disabled"
	default:
		return "active"
	}
}

func ensureAdminContinuity(user models.User, nextRole string, nextStatus string) error {
	if user.Role != "admin" || user.Status != "active" {
		return nil
	}
	if nextRole == "admin" && nextStatus == "active" {
		return nil
	}
	var count int64
	if err := database.DB.Model(&models.User{}).
		Where("id <> ? AND role = ? AND status = ?", user.ID, "admin", "active").
		Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return errors.New("at least one active admin user is required")
	}
	return nil
}
