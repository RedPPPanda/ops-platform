package middleware

import (
	"net/http"

	"ops-platform/backend/internal/services"

	"github.com/gin-gonic/gin"
)

func RequirePermission(permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		roleValue, exists := c.Get("role")
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing user role"})
			c.Abort()
			return
		}

		role, ok := roleValue.(string)
		if !ok || !services.HasPermission(role, permission) {
			c.JSON(http.StatusForbidden, gin.H{"error": "permission denied"})
			c.Abort()
			return
		}

		c.Next()
	}
}
