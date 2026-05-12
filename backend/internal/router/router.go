package router

import (
	"net/http"

	"ops-platform/backend/internal/database"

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

	api := r.Group("/api/v1")
	{
		api.GET("/ping", func(c *gin.Context) {
			c.JSON(http.StatusOK, gin.H{
				"message": "pong",
			})
		})
	}

	return r
}
