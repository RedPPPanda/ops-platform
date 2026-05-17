package middleware

import (
	"log"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func Audit(action string, resource string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()

		writeAuditLog(c, action, resource, "")
	}
}

func writeAuditLog(c *gin.Context, action string, resource string, message string) {
	if database.DB == nil {
		return
	}

	var userID *uint
	if value, exists := c.Get("user_id"); exists {
		if id, ok := value.(uint); ok {
			userID = &id
		}
	}

	username := ""
	if value, exists := c.Get("username"); exists {
		if name, ok := value.(string); ok {
			username = name
		}
	}

	entry := models.AuditLog{
		UserID:    userID,
		Username:  username,
		Action:    action,
		Resource:  resource,
		Method:    c.Request.Method,
		Path:      c.FullPath(),
		Status:    c.Writer.Status(),
		ClientIP:  c.ClientIP(),
		UserAgent: c.Request.UserAgent(),
		Message:   message,
	}

	if entry.Path == "" {
		entry.Path = c.Request.URL.Path
	}

	if err := database.DB.Create(&entry).Error; err != nil {
		log.Printf("write audit log failed: %v", err)
	}
}
