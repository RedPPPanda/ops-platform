package middleware

import (
	"net/http"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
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
		if !ok || !roleHasPermission(role, permission) {
			c.JSON(http.StatusForbidden, gin.H{"error": "permission denied"})
			c.Abort()
			return
		}

		c.Next()
	}
}

func RequireAnyPermission(permissions ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		roleValue, exists := c.Get("role")
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "missing user role"})
			c.Abort()
			return
		}

		role, ok := roleValue.(string)
		if !ok {
			c.JSON(http.StatusForbidden, gin.H{"error": "permission denied"})
			c.Abort()
			return
		}

		for _, permission := range permissions {
			if roleHasPermission(role, permission) {
				c.Next()
				return
			}
		}

		c.JSON(http.StatusForbidden, gin.H{"error": "permission denied"})
		c.Abort()
	}
}

func roleHasPermission(role string, permission string) bool {
	if database.DB == nil {
		return services.HasPermission(role, permission)
	}

	var roleModel models.Role
	if err := database.DB.Where("name = ? AND status = ?", role, "active").First(&roleModel).Error; err != nil {
		return false
	}

	var permissions []models.RolePermission
	if err := database.DB.Where("role_name = ?", role).Find(&permissions).Error; err != nil {
		return false
	}

	grants := make([]string, 0, len(permissions))
	for _, item := range permissions {
		grants = append(grants, item.Permission)
	}

	return services.HasAnyPermission(grants, permission)
}
