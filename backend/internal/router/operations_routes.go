package router

import (
	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/jobs"
	"ops-platform/backend/internal/middleware"

	"github.com/gin-gonic/gin"
)

func registerSystemRoutes(apiV1 *gin.RouterGroup) {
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
			"/data-storage",
			middleware.RequirePermission("system_read_cache"),
			middleware.Audit("system.data_storage.read", "system"),
			api.GetDataStorageOverview,
		)
		systemRoutes.PUT(
			"/data-storage/archive",
			middleware.RequirePermission("system_task_write_update"),
			middleware.Audit("system.data_storage.archive.update", "system"),
			api.UpdateDataArchiveConfig,
		)
		systemRoutes.POST(
			"/data-storage/archive/run",
			middleware.RequirePermission("system_task_write_run"),
			middleware.Audit("system.data_storage.archive.run", "system"),
			api.RunDataArchiveNow,
		)
		systemRoutes.GET(
			"/tasks",
			middleware.RequirePermission("system_task_read"),
			middleware.Audit("system.tasks.read", "system"),
			jobs.ListTasks,
		)
		systemRoutes.GET(
			"/tasks/types",
			middleware.RequirePermission("system_task_read"),
			middleware.Audit("system.tasks.types.read", "system"),
			jobs.ListTaskTypes,
		)
		systemRoutes.GET(
			"/extensions",
			middleware.RequirePermission("system_task_read"),
			middleware.Audit("system.extensions.read", "system"),
			jobs.ListExtensions,
		)
		systemRoutes.GET(
			"/extensions/:key/shadow-state",
			middleware.RequirePermission("system_task_read"),
			middleware.Audit("system.extension.shadow_state.read", "system"),
			jobs.ListExtensionShadowState,
		)
		systemRoutes.GET(
			"/extensions/:key/shadow-diagnostics",
			middleware.RequirePermission("system_task_read"),
			middleware.Audit("system.extension.shadow_diagnostics.read", "system"),
			jobs.ListExtensionShadowDiagnostics,
		)
		systemRoutes.GET(
			"/extensions/:key/notification-outcomes",
			middleware.RequirePermission("system_task_read"),
			middleware.Audit("system.extension.notification_outcomes.read", "system"),
			jobs.ListExtensionNotificationOutcomes,
		)
		systemRoutes.GET(
			"/extensions/:key/cutover",
			middleware.RequirePermission("system_task_read"),
			middleware.Audit("system.extension.cutover.read", "system"),
			jobs.GetExtensionCutover,
		)
		systemRoutes.POST(
			"/extensions/:key/cutover/bootstrap",
			middleware.RequirePermission("system_task_write_update"),
			middleware.Audit("system.extension.cutover.bootstrap", "system"),
			jobs.BootstrapExtensionState,
		)
		systemRoutes.POST(
			"/extensions/:key/cutover/rebase",
			middleware.RequirePermission("system_task_write_update"),
			middleware.Audit("system.extension.cutover.rebase", "system"),
			jobs.RebaseExtensionState,
		)
		systemRoutes.POST(
			"/extensions/:key/cutover/state",
			middleware.RequirePermission("system_task_write_update"),
			middleware.Audit("system.extension.cutover.state", "system"),
			jobs.ClaimExtensionState,
		)
		systemRoutes.POST(
			"/extensions/:key/cutover/notification",
			middleware.RequirePermission("system_task_write_update"),
			middleware.Audit("system.extension.cutover.notification", "system"),
			jobs.EnableExtensionNotification,
		)
		systemRoutes.GET(
			"/extensions/:key/cutover/notification/validate",
			middleware.RequirePermission("system_task_read"),
			middleware.Audit("system.extension.cutover.notification.validate", "system"),
			jobs.ValidateExtensionNotificationCutover,
		)
		systemRoutes.POST(
			"/extensions/:key/cutover/rollback",
			middleware.RequirePermission("system_task_write_update"),
			middleware.Audit("system.extension.cutover.rollback", "system"),
			jobs.RollbackExtensionCutover,
		)
		systemRoutes.PUT(
			"/extensions/:key/config",
			middleware.RequirePermission("system_task_write_update"),
			middleware.Audit("system.extension.config.update", "system"),
			jobs.UpdateExtensionConfig,
		)
		systemRoutes.PUT(
			"/extensions/:key/mode",
			middleware.RequirePermission("system_task_write_update"),
			middleware.Audit("system.extension.mode.update", "system"),
			jobs.UpdateExtensionMode,
		)
		// Keep the one-segment definition route after the more specific
		// extension management routes. Gin otherwise lets /extensions/:key
		// capture paths such as /extensions/:key/cutover/notification/validate.
		systemRoutes.GET(
			"/extensions/:key",
			middleware.RequirePermission("system_task_read"),
			middleware.Audit("system.extension.read", "system"),
			jobs.GetExtension,
		)
		systemRoutes.GET(
			"/config/diagnostics",
			middleware.RequirePermission("system_config_read_diagnostics"),
			middleware.Audit("system.config.diagnostics", "system"),
			api.GetConfigDiagnostics,
		)
		systemRoutes.GET(
			"/config/modules",
			middleware.RequirePermission("system_config_read_diagnostics"),
			middleware.Audit("system.config.modules.read", "system"),
			api.ListConfigModules,
		)
		systemRoutes.GET(
			"/config/projections",
			middleware.RequirePermission("system_config_read_diagnostics"),
			middleware.Audit("system.config.projections.read", "system"),
			api.ListConfigProjectionStatuses,
		)
		systemRoutes.GET(
			"/config/projections/events",
			middleware.RequirePermission("system_config_read_diagnostics"),
			middleware.Audit("system.config.projections.events", "system"),
			api.ListConfigProjectionSyncEvents,
		)
		systemRoutes.POST(
			"/config/projections/sync",
			middleware.RequirePermission("system_config_write_sync"),
			middleware.Audit("system.config.projections.sync", "system"),
			api.SyncConfigProjections,
		)
		systemRoutes.GET(
			"/ui/navigation",
			middleware.RequirePermission("ui_navigation_read"),
			middleware.Audit("system.ui_navigation.read", "system"),
			api.GetUINavigation,
		)
		systemRoutes.POST(
			"/tasks",
			middleware.RequirePermission("system_task_write_create"),
			middleware.Audit("system.tasks.create", "system"),
			jobs.CreateTask,
		)
		systemRoutes.GET(
			"/tasks/export",
			middleware.RequirePermission("system_task_write_export"),
			middleware.Audit("system.tasks.export", "system"),
			jobs.ExportTasks,
		)
		systemRoutes.POST(
			"/tasks/import",
			middleware.RequirePermission("system_task_write_import"),
			middleware.Audit("system.tasks.import", "system"),
			jobs.ImportTasks,
		)
		systemRoutes.POST(
			"/tasks/validate",
			middleware.RequireAnyPermission("system_task_write_create", "system_task_write_update"),
			middleware.Audit("system.tasks.validate", "system"),
			jobs.ValidateTask,
		)
		systemRoutes.PUT(
			"/tasks/:id",
			middleware.RequirePermission("system_task_write_update"),
			middleware.Audit("system.tasks.update", "system"),
			jobs.UpdateTask,
		)
		systemRoutes.POST(
			"/tasks/:id/run",
			middleware.RequirePermission("system_task_write_run"),
			middleware.Audit("system.tasks.run", "system"),
			jobs.RunTaskNow,
		)
		systemRoutes.DELETE(
			"/tasks/:id",
			middleware.RequirePermission("system_task_write_delete"),
			middleware.Audit("system.tasks.delete", "system"),
			jobs.DeleteTask,
		)
	}
}

func registerMessageRoutes(apiV1 *gin.RouterGroup) {
	messageRoutes := apiV1.Group("/messages")
	messageRoutes.Use(middleware.AuthRequired())
	{
		messageRoutes.GET(
			"/my",
			middleware.RequirePermission("message_read_self"),
			middleware.Audit("message.my.read", "message"),
			api.ListMyMessages,
		)
		messageRoutes.GET(
			"/my/summary",
			middleware.RequirePermission("message_read_self"),
			middleware.Audit("message.my.summary", "message"),
			api.GetMyMessageSummary,
		)
		messageRoutes.PUT(
			"/my/:id/read",
			middleware.RequirePermission("message_write_self"),
			middleware.Audit("message.my.read.update", "message"),
			api.MarkMyMessageRead,
		)
		messageRoutes.PUT(
			"/my/read",
			middleware.RequirePermission("message_write_self"),
			middleware.Audit("message.my.read_all", "message"),
			api.MarkMyMessagesRead,
		)
		messageRoutes.GET(
			"/all",
			middleware.RequirePermission("message_read_all"),
			middleware.Audit("message.all.read", "message"),
			api.ListAllUserMessages,
		)
		messageRoutes.POST(
			"/all",
			middleware.RequirePermission("message_write_all"),
			middleware.Audit("message.all.create", "message"),
			api.CreateManualUserMessage,
		)
		messageRoutes.PUT(
			"/all/:id/read",
			middleware.RequirePermission("message_write_all"),
			middleware.Audit("message.all.read.update", "message"),
			api.MarkUserMessageRead,
		)
	}
}

func registerUserLoginAuditRoutes(apiV1 *gin.RouterGroup) {
	auditRoutes := apiV1.Group("/user-login-audit")
	auditRoutes.Use(middleware.AuthRequired())
	{
		auditRoutes.GET(
			"/summary",
			middleware.RequirePermission("user_login_audit_read"),
			middleware.Audit("user_login_audit.summary", "user_login_audit"),
			api.GetUserLoginSummary,
		)
		auditRoutes.GET(
			"/snapshots",
			middleware.RequirePermission("user_login_audit_read"),
			middleware.Audit("user_login_audit.snapshots", "user_login_audit"),
			api.ListUserLoginSnapshots,
		)
		auditRoutes.GET(
			"/sessions",
			middleware.RequirePermission("user_login_audit_read"),
			middleware.Audit("user_login_audit.sessions", "user_login_audit"),
			api.ListUserLoginSessions,
		)
		auditRoutes.GET(
			"/diagnostics",
			middleware.RequirePermission("user_login_audit_read"),
			middleware.Audit("user_login_audit.diagnostics", "user_login_audit"),
			api.GetUserLoginDiagnostics,
		)
	}
}

func registerUserPortalRoutes(apiV1 *gin.RouterGroup) {
	userPortalRoutes := apiV1.Group("/user")
	userPortalRoutes.Use(middleware.AuthRequired())
	{
		userPortalRoutes.GET(
			"/storage/quotas",
			middleware.RequirePermission("system_read_self"),
			middleware.Audit("user.storage.quotas", "user"),
			api.ListMyStorageQuotas,
		)
	}
}

func registerMonitoringRoutes(apiV1 *gin.RouterGroup) {
	monitoringRoutes := apiV1.Group("/monitoring")
	monitoringRoutes.Use(middleware.AuthRequired())
	{
		monitoringRoutes.GET(
			"/query-range",
			middleware.RequirePermission("monitoring_read_query"),
			middleware.Audit("monitoring.query_range", "monitoring"),
			api.QueryMonitoringRange,
		)
		monitoringRoutes.GET(
			"/query",
			middleware.RequirePermission("monitoring_read_query"),
			middleware.Audit("monitoring.query", "monitoring"),
			api.QueryMonitoringInstant,
		)
		monitoringRoutes.GET(
			"/login-node-governance",
			middleware.RequirePermission("monitoring_read_query"),
			middleware.Audit("monitoring.login_node_governance", "monitoring"),
			api.GetLoginNodeGovernance,
		)
		monitoringRoutes.GET(
			"/storage-quotas",
			middleware.RequirePermission("monitoring_read_query"),
			middleware.Audit("monitoring.storage_quotas", "monitoring"),
			api.ListStorageQuotas,
		)
		monitoringRoutes.GET(
			"/storage-alerts",
			middleware.RequirePermission("monitoring_read_query"),
			middleware.Audit("monitoring.storage_alerts", "monitoring"),
			api.ListStorageAlerts,
		)
		monitoringRoutes.GET(
			"/capabilities",
			middleware.RequirePermission("monitoring_read_query"),
			middleware.Audit("monitoring.capabilities", "monitoring"),
			api.ListExtensionCapabilities,
		)
		monitoringRoutes.GET(
			"/shadow-validation",
			middleware.RequirePermission("monitoring_read_query"),
			middleware.Audit("monitoring.shadow_validation", "monitoring"),
			api.ListExtensionShadowValidation,
		)
	}

	storageRoutes := apiV1.Group("/storage")
	storageRoutes.Use(middleware.AuthRequired())
	{
		storageRoutes.GET(
			"/gpfs/io-attribution",
			middleware.RequirePermission("monitoring_read_query"),
			middleware.Audit("storage.gpfs.io_attribution", "storage"),
			api.GetGPFSIOAttribution,
		)
	}
}

func registerJobRoutes(apiV1 *gin.RouterGroup) {
	jobRoutes := apiV1.Group("/jobs")
	jobRoutes.Use(middleware.AuthRequired())
	{
		jobRoutes.GET(
			"/metrics",
			middleware.RequireAnyPermission("job_read_metrics", "job_read_self"),
			middleware.Audit("job.metrics", "job"),
			api.GetJobMonitoring,
		)
		jobRoutes.GET(
			"/nodes/resolve",
			middleware.RequireAnyPermission("job_read_node_resolve", "job_read_self"),
			middleware.Audit("job.nodes.resolve", "job"),
			api.ResolveJobNodes,
		)
		jobRoutes.GET(
			"/nodes/detail",
			middleware.RequireAnyPermission("job_read_node_detail", "job_read_self"),
			middleware.Audit("job.nodes.detail", "job"),
			api.GetJobNodeDetails,
		)
		jobRoutes.GET(
			"/archive/current",
			middleware.RequireAnyPermission("job_read_archive_current", "job_read_self"),
			middleware.Audit("job.archive.current", "job"),
			api.ListJobArchiveCurrent,
		)
		jobRoutes.GET(
			"/archive/history",
			middleware.RequireAnyPermission("job_read_archive_history", "job_read_self"),
			middleware.Audit("job.archive.history", "job"),
			api.ListJobArchiveHistory,
		)
		jobRoutes.GET(
			"/archive/events",
			middleware.RequireAnyPermission("job_read_archive_event", "job_read_self"),
			middleware.Audit("job.archive.events", "job"),
			api.ListJobArchiveEvents,
		)
		jobRoutes.GET(
			"/archive/samples",
			middleware.RequireAnyPermission("job_read_archive_sample", "job_read_self"),
			middleware.Audit("job.archive.samples", "job"),
			api.ListJobArchiveSamples,
		)
		jobRoutes.GET(
			"/archive/node-samples",
			middleware.RequireAnyPermission("job_read_archive_node_sample", "job_read_self"),
			middleware.Audit("job.archive.node_samples", "job"),
			api.ListJobArchiveNodeSamples,
		)
		jobRoutes.GET(
			"/archive/node-utilization",
			middleware.RequireAnyPermission("job_read_archive_node_utilization", "job_read_self"),
			middleware.Audit("job.archive.node_utilization", "job"),
			api.GetJobArchiveNodeUtilization,
		)
		jobRoutes.GET(
			"/archive/gpu-detail",
			middleware.RequireAnyPermission("job_read_archive_node_utilization", "job_read_self"),
			middleware.Audit("job.archive.gpu_detail", "job"),
			api.GetJobArchiveGPUDetail,
		)
	}
}
