package router

import (
	"context"
	"net/http"
	"time"

	"ops-platform/backend/internal/app"
	"ops-platform/backend/internal/buildinfo"

	"github.com/gin-gonic/gin"
)

func registerHealthRoutes(r *gin.Engine, dependencies *app.Dependencies) {
	r.GET("/health", func(c *gin.Context) {
		overallStatus := "ok"
		status := gin.H{
			"service": "ops-platform-backend",
			"version": buildinfo.Version,
			"git_commit": buildinfo.GitCommit,
			"build_time": buildinfo.BuildTime,
		}

		if dependencies == nil || dependencies.DB == nil {
			overallStatus = "degraded"
			status["postgres"] = gin.H{"status": "not_initialized"}
		} else {
			sqlDB, err := dependencies.DB.DB()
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

		if dependencies == nil || dependencies.Redis == nil {
			overallStatus = "degraded"
			status["redis"] = gin.H{"status": "not_initialized"}
		} else {
			ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
			defer cancel()

			if err := dependencies.Redis.Ping(ctx).Err(); err != nil {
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
