package router

import (
	"context"
	"net/http"
	"time"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/middleware"

	"github.com/gin-gonic/gin"
)

func SetupRouter() *gin.Engine {
	r := gin.Default()

	r.GET("/health", func(c *gin.Context) {
		overallStatus := "ok"
		status := gin.H{
			"service": "ops-platform-backend",
		}

		if database.DB == nil {
			overallStatus = "degraded"
			status["postgres"] = gin.H{"status": "not_initialized"}
		} else {
			sqlDB, err := database.DB.DB()
			if err != nil {
				overallStatus = "degraded"
				status["postgres"] = gin.H{"status": "error", "error": err.Error()}
			} else {
				ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
				defer cancel()

				if err := sqlDB.PingContext(ctx); err != nil {
					overallStatus = "degraded"
					status["postgres"] = gin.H{"status": "error", "error": err.Error()}
				} else {
					status["postgres"] = gin.H{"status": "ok"}
				}
			}
		}

		if database.RDB == nil {
			overallStatus = "degraded"
			status["redis"] = gin.H{"status": "not_initialized"}
		} else {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()

			if err := database.RDB.Ping(ctx).Err(); err != nil {
				overallStatus = "degraded"
				status["redis"] = gin.H{"status": "error", "error": err.Error()}
			} else {
				status["redis"] = gin.H{"status": "ok"}
			}
		}

		status["status"] = overallStatus
		c.JSON(http.StatusOK, status)
	})

	apiV1 := r.Group("/api/v1")
	{
		apiV1.GET("/ping", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{
				"message": "pong",
			})
		})

		auth := apiV1.Group("/auth")
		{
			auth.POST("/login", api.Login)

			authProtected := auth.Group("")
			authProtected.Use(middleware.AuthRequired())
			{
				authProtected.GET("/me", middleware.Audit("auth.me", "auth"), api.Me)
			}
		}

		permissionRoutes := apiV1.Group("/permissions")
		permissionRoutes.Use(middleware.AuthRequired())
		{
			permissionRoutes.GET("/me", middleware.Audit("permission.me", "permission"), api.MyPermissions)
			permissionRoutes.GET(
				"/roles",
				middleware.RequirePermission("role_read_list"),
				middleware.Audit("role.read", "role"),
				api.ListRoles,
			)
		}

		userRoutes := apiV1.Group("/users")
		userRoutes.Use(middleware.AuthRequired(), middleware.RequirePermission("user_read_list"))
		{
			userRoutes.GET("", middleware.Audit("user.read", "user"), api.ListUsers)
		}

		auditRoutes := apiV1.Group("/audit")
		auditRoutes.Use(middleware.AuthRequired(), middleware.RequirePermission("audit_read_log"))
		{
			auditRoutes.GET("/logs", middleware.Audit("audit.read", "audit"), api.ListAuditLogs)
		}
	}

	return r
}
