package router

import (
	"context"
	"net/http"
	"time"

	"ops-platform/backend/internal/buildinfo"
	"ops-platform/backend/internal/database"

	"github.com/gin-gonic/gin"
)

func registerHealthRoutes(r *gin.Engine) {
	r.GET("/health", func(c *gin.Context) {
		overallStatus := "ok"
		status := gin.H{
			"service": "ops-platform-backend",
		}
		info := buildinfo.Current()
		status["version"] = info.Version
		status["git_commit"] = info.GitCommit
		status["build_time"] = info.BuildTime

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
}
