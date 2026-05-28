package router

import (
	"context"
	"net/http"
	"time"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobs"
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
				authProtected.PUT("/password", middleware.Audit("auth.password", "auth"), api.ChangePassword)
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

		auditRoutes := apiV1.Group("/audit")
		auditRoutes.Use(middleware.AuthRequired(), middleware.RequirePermission("audit_read_log"))
		{
			auditRoutes.GET("/logs", middleware.Audit("audit.read", "audit"), api.ListAuditLogs)
		}

		systemRoutes := apiV1.Group("/system")
		systemRoutes.Use(middleware.AuthRequired())
		{
			systemRoutes.GET(
				"/overview",
				middleware.RequirePermission("system_read_overview"),
				middleware.Audit("system.overview.read", "system"),
				api.GetSystemOverview,
			)
			systemRoutes.GET(
				"/cache",
				middleware.RequirePermission("system_read_cache"),
				middleware.Audit("system.cache.read", "system"),
				api.ListCacheEntries,
			)
			systemRoutes.GET(
				"/tasks",
				middleware.RequirePermission("system_read_cache"),
				middleware.Audit("system.tasks.read", "system"),
				jobs.ListTasks,
			)
			systemRoutes.GET(
				"/config/diagnostics",
				middleware.RequirePermission("system_read_overview"),
				middleware.Audit("system.config.diagnostics", "system"),
				api.GetConfigDiagnostics,
			)
			systemRoutes.POST(
				"/tasks",
				middleware.RequirePermission("datasource_write_sync"),
				middleware.Audit("system.tasks.create", "system"),
				jobs.CreateTask,
			)
			systemRoutes.GET(
				"/tasks/export",
				middleware.RequirePermission("datasource_write_sync"),
				middleware.Audit("system.tasks.export", "system"),
				jobs.ExportTasks,
			)
			systemRoutes.POST(
				"/tasks/import",
				middleware.RequirePermission("datasource_write_sync"),
				middleware.Audit("system.tasks.import", "system"),
				jobs.ImportTasks,
			)
			systemRoutes.PUT(
				"/tasks/:id",
				middleware.RequirePermission("datasource_write_sync"),
				middleware.Audit("system.tasks.update", "system"),
				jobs.UpdateTask,
			)
			systemRoutes.POST(
				"/tasks/:id/run",
				middleware.RequirePermission("datasource_write_sync"),
				middleware.Audit("system.tasks.run", "system"),
				jobs.RunTaskNow,
			)
			systemRoutes.DELETE(
				"/tasks/:id",
				middleware.RequirePermission("datasource_write_sync"),
				middleware.Audit("system.tasks.delete", "system"),
				jobs.DeleteTask,
			)
		}

		monitoringRoutes := apiV1.Group("/monitoring")
		monitoringRoutes.Use(middleware.AuthRequired())
		{
			monitoringRoutes.GET(
				"/query-range",
				middleware.RequirePermission("system_read_overview"),
				middleware.Audit("monitoring.query_range", "monitoring"),
				api.QueryMonitoringRange,
			)
			monitoringRoutes.GET(
				"/query",
				middleware.RequirePermission("system_read_overview"),
				middleware.Audit("monitoring.query", "monitoring"),
				api.QueryMonitoringInstant,
			)
		}

		jobRoutes := apiV1.Group("/jobs")
		jobRoutes.Use(middleware.AuthRequired())
		{
			jobRoutes.GET(
				"/metrics",
				middleware.RequirePermission("job_read_*"),
				middleware.Audit("job.metrics", "job"),
				api.GetJobMonitoring,
			)
		}

		dataSourceRoutes := apiV1.Group("/datasources")
		dataSourceRoutes.Use(middleware.AuthRequired())
		{
			dataSourceRoutes.GET(
				"",
				middleware.RequirePermission("datasource_read_list"),
				middleware.Audit("datasource.read", "datasource"),
				api.ListDataSources,
			)
			dataSourceRoutes.GET(
				"/:id",
				middleware.RequirePermission("datasource_read_detail"),
				middleware.Audit("datasource.detail", "datasource"),
				api.GetDataSource,
			)
			dataSourceRoutes.POST(
				"",
				middleware.RequirePermission("datasource_write_create"),
				middleware.Audit("datasource.create", "datasource"),
				api.CreateDataSource,
			)
			dataSourceRoutes.PUT(
				"/:id",
				middleware.RequirePermission("datasource_write_update"),
				middleware.Audit("datasource.update", "datasource"),
				api.UpdateDataSource,
			)
			dataSourceRoutes.DELETE(
				"/:id",
				middleware.RequirePermission("datasource_write_delete"),
				middleware.Audit("datasource.delete", "datasource"),
				api.DeleteDataSource,
			)
			dataSourceRoutes.POST(
				"/:id/check",
				middleware.RequirePermission("datasource_write_check"),
				middleware.Audit("datasource.check", "datasource"),
				api.CheckDataSource,
			)
			dataSourceRoutes.POST(
				"/:id/sync-status",
				middleware.RequirePermission("datasource_write_sync"),
				middleware.Audit("datasource.sync", "datasource"),
				api.SyncDataSourceStatus,
			)
			dataSourceRoutes.POST(
				"/:id/discover-nodes",
				middleware.RequirePermission("datasource_write_discover"),
				middleware.Audit("datasource.discover", "datasource"),
				api.DiscoverDataSourceNodes,
			)
		}

		metricTemplateRoutes := apiV1.Group("/metric-templates")
		metricTemplateRoutes.Use(middleware.AuthRequired())
		{
			metricTemplateRoutes.GET(
				"",
				middleware.RequirePermission("metric_profile_read_list"),
				middleware.Audit("metric_template.read", "metric_template"),
				api.ListMetricTemplates,
			)
			metricTemplateRoutes.GET(
				"/monitoring-panels",
				middleware.RequirePermission("metric_profile_read_list"),
				middleware.Audit("metric_template.monitoring_panels", "metric_template"),
				api.ListMonitoringPanelGroups,
			)
			metricTemplateRoutes.POST(
				"/import-monitoring-panels",
				middleware.RequirePermission("metric_profile_write_create"),
				middleware.Audit("metric_template.import_monitoring_panels", "metric_template"),
				api.ImportMonitoringTemplates,
			)
			metricTemplateRoutes.POST(
				"/diagnose",
				middleware.RequirePermission("metric_profile_read_list"),
				middleware.Audit("metric_template.diagnose", "metric_template"),
				api.DiagnoseMetricTemplate,
			)
			metricTemplateRoutes.POST(
				"",
				middleware.RequirePermission("metric_profile_write_create"),
				middleware.Audit("metric_template.create", "metric_template"),
				api.CreateMetricTemplate,
			)
			metricTemplateRoutes.PUT(
				"/:id",
				middleware.RequirePermission("metric_profile_write_update"),
				middleware.Audit("metric_template.update", "metric_template"),
				api.UpdateMetricTemplate,
			)
			metricTemplateRoutes.DELETE(
				"/:id",
				middleware.RequirePermission("metric_profile_write_delete"),
				middleware.Audit("metric_template.delete", "metric_template"),
				api.DeleteMetricTemplate,
			)
			metricTemplateRoutes.GET(
				"/bindings",
				middleware.RequirePermission("metric_profile_read_list"),
				middleware.Audit("metric_template_binding.read", "metric_template_binding"),
				api.ListMetricTemplateBindings,
			)
			metricTemplateRoutes.POST(
				"/bindings",
				middleware.RequirePermission("metric_profile_write_create"),
				middleware.Audit("metric_template_binding.create", "metric_template_binding"),
				api.CreateMetricTemplateBinding,
			)
			metricTemplateRoutes.PUT(
				"/bindings/:id",
				middleware.RequirePermission("metric_profile_write_update"),
				middleware.Audit("metric_template_binding.update", "metric_template_binding"),
				api.UpdateMetricTemplateBinding,
			)
			metricTemplateRoutes.DELETE(
				"/bindings/:id",
				middleware.RequirePermission("metric_profile_write_delete"),
				middleware.Audit("metric_template_binding.delete", "metric_template_binding"),
				api.DeleteMetricTemplateBinding,
			)
		}

		alertRuleRoutes := apiV1.Group("/alert-rules")
		alertRuleRoutes.Use(middleware.AuthRequired())
		{
			alertRuleRoutes.GET(
				"",
				middleware.RequirePermission("metric_profile_read_list"),
				middleware.Audit("alert_rule.read", "alert_rule"),
				api.ListAlertRules,
			)
			alertRuleRoutes.POST(
				"",
				middleware.RequirePermission("metric_profile_write_create"),
				middleware.Audit("alert_rule.create", "alert_rule"),
				api.CreateAlertRule,
			)
			alertRuleRoutes.PUT(
				"/:id",
				middleware.RequirePermission("metric_profile_write_update"),
				middleware.Audit("alert_rule.update", "alert_rule"),
				api.UpdateAlertRule,
			)
			alertRuleRoutes.DELETE(
				"/:id",
				middleware.RequirePermission("metric_profile_write_delete"),
				middleware.Audit("alert_rule.delete", "alert_rule"),
				api.DeleteAlertRule,
			)
			alertRuleRoutes.POST(
				"/evaluate",
				middleware.RequirePermission("metric_profile_write_update"),
				middleware.Audit("alert_rule.evaluate", "alert_rule"),
				api.EvaluateAlertRules,
			)
			alertRuleRoutes.GET(
				"/events",
				middleware.RequirePermission("metric_profile_read_list"),
				middleware.Audit("alert_event.read", "alert_event"),
				api.ListAlertEvents,
			)
			alertRuleRoutes.POST(
				"/events/:id/ack",
				middleware.RequirePermission("metric_profile_write_update"),
				middleware.Audit("alert_event.ack", "alert_event"),
				api.AcknowledgeAlertEvent,
			)
		}

		platformVariableRoutes := apiV1.Group("/platform-variables")
		platformVariableRoutes.Use(middleware.AuthRequired())
		{
			platformVariableRoutes.GET(
				"",
				middleware.RequirePermission("metric_profile_read_list"),
				middleware.Audit("platform_variable.read", "platform_variable"),
				api.ListPlatformVariables,
			)
			platformVariableRoutes.POST(
				"/preview",
				middleware.RequirePermission("metric_profile_read_list"),
				middleware.Audit("platform_variable.preview", "platform_variable"),
				api.PreviewPlatformVariable,
			)
			platformVariableRoutes.POST(
				"",
				middleware.RequirePermission("metric_profile_write_create"),
				middleware.Audit("platform_variable.create", "platform_variable"),
				api.CreatePlatformVariable,
			)
			platformVariableRoutes.PUT(
				"/:id",
				middleware.RequirePermission("metric_profile_write_update"),
				middleware.Audit("platform_variable.update", "platform_variable"),
				api.UpdatePlatformVariable,
			)
			platformVariableRoutes.DELETE(
				"/:id",
				middleware.RequirePermission("metric_profile_write_delete"),
				middleware.Audit("platform_variable.delete", "platform_variable"),
				api.DeletePlatformVariable,
			)
			platformVariableRoutes.GET(
				"/:id/references",
				middleware.RequirePermission("metric_profile_read_list"),
				middleware.Audit("platform_variable.references", "platform_variable"),
				api.ListPlatformVariableReferences,
			)
			platformVariableRoutes.POST(
				"/:id/preview",
				middleware.RequirePermission("metric_profile_read_list"),
				middleware.Audit("platform_variable.preview", "platform_variable"),
				api.PreviewPlatformVariable,
			)
			platformVariableRoutes.GET(
				"/:id/samples",
				middleware.RequirePermission("metric_profile_read_list"),
				middleware.Audit("platform_variable.samples", "platform_variable"),
				api.ListPlatformVariableSamples,
			)
		}

		assetRoutes := apiV1.Group("/assets")
		assetRoutes.Use(middleware.AuthRequired())
		{
			assetRoutes.GET(
				"/clusters",
				middleware.RequirePermission("asset_read_cluster"),
				middleware.Audit("asset.cluster.read", "cluster"),
				api.ListClusters,
			)
			assetRoutes.GET(
				"/clusters/:id",
				middleware.RequirePermission("asset_read_cluster"),
				middleware.Audit("asset.cluster.detail", "cluster"),
				api.GetCluster,
			)
			assetRoutes.GET(
				"/clusters/:id/status",
				middleware.RequirePermission("asset_read_cluster"),
				middleware.Audit("asset.cluster.status", "cluster"),
				api.GetClusterStatusSummary,
			)
			assetRoutes.GET(
				"/clusters/:id/metrics",
				middleware.RequirePermission("asset_read_cluster"),
				middleware.Audit("asset.cluster.metrics", "cluster"),
				api.GetClusterMetrics,
			)
			assetRoutes.GET(
				"/clusters/:id/monitoring",
				middleware.RequirePermission("asset_read_cluster"),
				middleware.Audit("asset.cluster.monitoring", "cluster"),
				api.GetClusterMonitoring,
			)
			assetRoutes.GET(
				"/clusters/:id/node-table-metrics",
				middleware.RequirePermission("asset_read_node"),
				middleware.Audit("asset.cluster.node_table_metrics", "node"),
				api.GetClusterNodeTableMetrics,
			)
			assetRoutes.GET(
				"/clusters/:id/nodes",
				middleware.RequirePermission("asset_read_node"),
				middleware.Audit("asset.cluster.nodes", "node"),
				api.ListClusterNodes,
			)
			assetRoutes.POST(
				"/clusters",
				middleware.RequirePermission("asset_write_cluster"),
				middleware.Audit("asset.cluster.create", "cluster"),
				api.CreateCluster,
			)
			assetRoutes.PUT(
				"/clusters/:id",
				middleware.RequirePermission("asset_write_cluster"),
				middleware.Audit("asset.cluster.update", "cluster"),
				api.UpdateCluster,
			)
			assetRoutes.DELETE(
				"/clusters/:id",
				middleware.RequirePermission("asset_write_cluster"),
				middleware.Audit("asset.cluster.delete", "cluster"),
				api.DeleteCluster,
			)
			assetRoutes.GET(
				"/nodes",
				middleware.RequirePermission("asset_read_node"),
				middleware.Audit("asset.node.read", "node"),
				api.ListNodes,
			)
			assetRoutes.GET(
				"/nodes/export",
				middleware.RequirePermission("asset_read_node"),
				middleware.Audit("asset.node.export", "node"),
				api.ExportNodes,
			)
			assetRoutes.POST(
				"/nodes/import",
				middleware.RequirePermission("asset_write_node"),
				middleware.Audit("asset.node.import", "node"),
				api.ImportNodes,
			)
			assetRoutes.GET(
				"/nodes/:id",
				middleware.RequirePermission("asset_read_node"),
				middleware.Audit("asset.node.detail", "node"),
				api.GetNode,
			)
			assetRoutes.GET(
				"/nodes/:id/status",
				middleware.RequirePermission("asset_read_node"),
				middleware.Audit("asset.node.status", "node"),
				api.GetNodeStatus,
			)
			assetRoutes.GET(
				"/nodes/:id/metrics",
				middleware.RequirePermission("asset_read_node"),
				middleware.Audit("asset.node.metrics", "node"),
				api.GetNodeMetrics,
			)
			assetRoutes.POST(
				"/nodes",
				middleware.RequirePermission("asset_write_node"),
				middleware.Audit("asset.node.create", "node"),
				api.CreateNode,
			)
			assetRoutes.PUT(
				"/nodes/:id",
				middleware.RequirePermission("asset_write_node"),
				middleware.Audit("asset.node.update", "node"),
				api.UpdateNode,
			)
			assetRoutes.DELETE(
				"/nodes/:id",
				middleware.RequirePermission("asset_write_node"),
				middleware.Audit("asset.node.delete", "node"),
				api.DeleteNode,
			)
		}
	}

	return r
}
