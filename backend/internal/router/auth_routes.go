package router

import (
	"net/http"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/middleware"

	"github.com/gin-gonic/gin"
)

func registerPingRoutes(apiV1 *gin.RouterGroup) {
	apiV1.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"message": "pong",
		})
	})
}

func registerAuthRoutes(apiV1 *gin.RouterGroup) {
	auth := apiV1.Group("/auth")
	auth.POST("/login", api.Login)

	authProtected := auth.Group("")
	authProtected.Use(middleware.AuthRequired())
	{
		authProtected.GET("/me", middleware.Audit("auth.me", "auth"), api.Me)
		authProtected.PUT("/password", middleware.Audit("auth.password", "auth"), api.ChangePassword)
	}
}

func registerPermissionRoutes(apiV1 *gin.RouterGroup) {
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
		permissionRoutes.POST(
			"/roles",
			middleware.RequirePermission("role_write_create"),
			middleware.Audit("role.create", "role"),
			api.CreateRole,
		)
		permissionRoutes.PUT(
			"/roles/:name",
			middleware.RequirePermission("role_write_update"),
			middleware.Audit("role.update", "role"),
			api.UpdateRole,
		)
		permissionRoutes.DELETE(
			"/roles/:name",
			middleware.RequirePermission("role_write_delete"),
			middleware.Audit("role.delete", "role"),
			api.DeleteRole,
		)
	}
}

func registerUserRoutes(apiV1 *gin.RouterGroup) {
	userRoutes := apiV1.Group("/users")
	userRoutes.Use(middleware.AuthRequired())
	{
		userRoutes.GET(
			"",
			middleware.RequirePermission("user_read_list"),
			middleware.Audit("user.read", "user"),
			api.ListUsers,
		)
		userRoutes.POST(
			"",
			middleware.RequirePermission("user_write_create"),
			middleware.Audit("user.create", "user"),
			api.CreateUser,
		)
		userRoutes.PUT(
			"/:id",
			middleware.RequirePermission("user_write_update"),
			middleware.Audit("user.update", "user"),
			api.UpdateUser,
		)
		userRoutes.PUT(
			"/:id/password",
			middleware.RequirePermission("user_write_password"),
			middleware.Audit("user.password", "user"),
			api.ResetUserPassword,
		)
		userRoutes.DELETE(
			"/:id",
			middleware.RequirePermission("user_write_delete"),
			middleware.Audit("user.delete", "user"),
			api.DeleteUser,
		)
	}
}

func registerAuditRoutes(apiV1 *gin.RouterGroup) {
	auditRoutes := apiV1.Group("/audit")
	auditRoutes.Use(middleware.AuthRequired(), middleware.RequirePermission("audit_read_log"))
	{
		auditRoutes.GET("/logs", middleware.Audit("audit.read", "audit"), api.ListAuditLogs)
	}
}
