package api

import (
	"net/http"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
	"ops-platform/backend/internal/services"

	"github.com/gin-gonic/gin"
)

type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
	Portal   string `json:"portal" binding:"required,oneof=admin user"`
}

func Login(c *gin.Context) {
	var req LoginRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		writeLoginAudit(c, "", http.StatusBadRequest, "invalid request")
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request",
		})
		return
	}

	var user models.User
	if err := database.DB.Where("username = ?", req.Username).First(&user).Error; err != nil {
		writeLoginAudit(c, req.Username, http.StatusUnauthorized, "invalid username or password")
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "invalid username or password",
		})
		return
	}

	if user.Status != "active" {
		writeLoginAudit(c, user.Username, http.StatusForbidden, "user disabled")
		c.JSON(http.StatusForbidden, gin.H{
			"error": "user disabled",
		})
		return
	}

	if !services.CheckPassword(req.Password, user.PasswordHash) {
		writeLoginAudit(c, user.Username, http.StatusUnauthorized, "invalid username or password")
		c.JSON(http.StatusUnauthorized, gin.H{
			"error": "invalid username or password",
		})
		return
	}

	if !services.CanLoginToPortal(user.Role, req.Portal) {
		writeLoginAudit(c, user.Username, http.StatusForbidden, "portal access denied")
		c.JSON(http.StatusForbidden, gin.H{
			"error": "portal access denied",
		})
		return
	}

	cfg := config.Load()

	token, err := services.GenerateToken(cfg.JWTSecret, user.ID, user.Username, user.Role)
	if err != nil {
		writeLoginAudit(c, user.Username, http.StatusInternalServerError, "generate token failed")
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "generate token failed",
		})
		return
	}

	writeLoginAudit(c, user.Username, http.StatusOK, "login success:"+req.Portal)
	c.JSON(http.StatusOK, gin.H{
		"token": token,
		"user": gin.H{
			"id":       user.ID,
			"username": user.Username,
			"nickname": user.Nickname,
			"role":     user.Role,
			"status":   user.Status,
		},
	})
}

func writeLoginAudit(c *gin.Context, username string, status int, message string) {
	if database.DB == nil {
		return
	}

	entry := models.AuditLog{
		Username:  username,
		Action:    "auth.login",
		Resource:  "auth",
		Method:    c.Request.Method,
		Path:      c.FullPath(),
		Status:    status,
		ClientIP:  c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
		Message:   message,
	}

	if entry.Path == "" {
		entry.Path = c.Request.URL.Path
	}

	_ = database.DB.Create(&entry).Error
}

func Me(c *gin.Context) {
	userID, _ := c.Get("user_id")
	username, _ := c.Get("username")
	role, _ := c.Get("role")

	c.JSON(http.StatusOK, gin.H{
		"id":       userID,
		"username": username,
		"role":     role,
	})
}
