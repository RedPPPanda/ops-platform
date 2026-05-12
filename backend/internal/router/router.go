package router

import (
	"net/http"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/middleware"

	"github.com/gin-gonic/gin"
)

func SetupRouter() *gin.Engine {
	r := gin.Default()

	r.GET("/health", func(c *gin.Context) {
		status := gin.H{
			"service": "ops-platform-backend",
			"status":  "ok",
		}

		if database.DB == nil {
			status["postgres"] = "not_initialized"
		} else {
			status["postgres"] = "ok"
		}

		if database.RDB == nil {
			status["redis"] = "not_initialized"
		} else {
			status["redis"] = "ok"
		}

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
				authProtected.GET("/me", api.Me)
			}
		}
	}

	return r
}
