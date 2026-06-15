package middleware

import (
	"net/http"
	"strings"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
	"ops-platform/backend/internal/services"

	"github.com/gin-gonic/gin"
)

func AuthRequired() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": "missing authorization header",
			})
			c.Abort()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || parts[0] != "Bearer" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": "invalid authorization header",
			})
			c.Abort()
			return
		}

		cfg := config.Load()

		claims, err := services.ParseToken(cfg.JWTSecret, parts[1])
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": "invalid or expired token",
			})
			c.Abort()
			return
		}

		c.Set("user_id", claims.UserID)
		c.Set("username", claims.Username)
		c.Set("role", claims.Role)

		if database.DB != nil {
			var user models.User
			if err := database.DB.Where("id = ?", claims.UserID).First(&user).Error; err != nil || user.Status != "active" {
				c.JSON(http.StatusUnauthorized, gin.H{"error": "user disabled or not found"})
				c.Abort()
				return
			}
			tokenVersion := user.TokenVersion
			if tokenVersion <= 0 {
				tokenVersion = 1
			}
			if claims.TokenVersion != tokenVersion {
				c.JSON(http.StatusUnauthorized, gin.H{"error": "token revoked"})
				c.Abort()
				return
			}
			c.Set("username", user.Username)
			c.Set("role", user.Role)
		}

		c.Next()
	}
}
