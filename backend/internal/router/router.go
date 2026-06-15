package router

import "github.com/gin-gonic/gin"

func SetupRouter() *gin.Engine {
	r := gin.Default()

	registerHealthRoutes(r)

	apiV1 := r.Group("/api/v1")
	registerPingRoutes(apiV1)
	registerAuthRoutes(apiV1)
	registerPermissionRoutes(apiV1)
	registerUserRoutes(apiV1)
	registerAuditRoutes(apiV1)
	registerSystemRoutes(apiV1)
	registerMessageRoutes(apiV1)
	registerUserLoginAuditRoutes(apiV1)
	registerUserPortalRoutes(apiV1)
	registerMonitoringRoutes(apiV1)
	registerJobRoutes(apiV1)
	registerAnalysisRoutes(apiV1)
	registerDataSourceRoutes(apiV1)
	registerMetricTemplateRoutes(apiV1)
	registerAlertRuleRoutes(apiV1)
	registerPlatformVariableRoutes(apiV1)
	registerAssetRoutes(apiV1)

	return r
}
