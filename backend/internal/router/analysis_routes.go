package router

import (
	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/middleware"

	"github.com/gin-gonic/gin"
)

func registerAnalysisRoutes(apiV1 *gin.RouterGroup) {
	analysisRoutes := apiV1.Group("/analysis")
	analysisRoutes.Use(middleware.AuthRequired())
	{
		analysisRoutes.GET(
			"/templates",
			middleware.RequirePermission("analysis_read_template"),
			middleware.Audit("analysis.templates", "analysis"),
			api.ListAnalysisTemplates,
		)
		analysisRoutes.GET(
			"/dashboards/:key",
			middleware.RequirePermission("analysis_read_dashboard"),
			middleware.Audit("analysis.dashboard", "analysis"),
			api.GetAnalysisDashboard,
		)
		analysisRoutes.GET(
			"/alert-effect/:kind",
			middleware.RequirePermission("analysis_read_dashboard"),
			middleware.Audit("analysis.alert_effect", "analysis"),
			api.GetAlertEffectDetails,
		)
	}
}
