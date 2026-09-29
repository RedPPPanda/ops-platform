package router

import (
	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/middleware"

	"github.com/gin-gonic/gin"
)

func registerDataSourceRoutes(apiV1 *gin.RouterGroup) {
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
}

func registerMetricTemplateRoutes(apiV1 *gin.RouterGroup) {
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
		metricTemplateRoutes.GET(
			"/node-health-impact",
			middleware.RequirePermission("metric_profile_read_list"),
			middleware.Audit("metric_template.node_health_impact", "metric_template"),
			api.GetNodeHealthImpact,
		)
		metricTemplateRoutes.GET(
			"/node-health-impact/compare",
			middleware.RequirePermission("metric_profile_read_list"),
			middleware.Audit("metric_template.node_health_compare", "metric_template"),
			api.CompareNodeHealthCandidates,
		)
		metricTemplateRoutes.GET(
			"/node-health-impact/legacy-variables",
			middleware.RequirePermission("metric_profile_read_list"),
			middleware.Audit("metric_template.node_health_legacy_audit", "metric_template"),
			api.AuditLegacyNodeHealthVariables,
		)
		metricTemplateRoutes.GET(
			"/node-health-impact/legacy-variables/compare",
			middleware.RequirePermission("metric_profile_read_list"),
			middleware.Audit("metric_template.node_health_legacy_compare", "metric_template"),
			api.CompareLegacyNodeHealthVariables,
		)
		metricTemplateRoutes.GET(
			"/node-health-impact/legacy-variables/rate-semantics",
			middleware.RequirePermission("metric_profile_read_list"),
			middleware.Audit("metric_template.node_health_legacy_rate_semantics", "metric_template"),
			api.AuditLegacyNodeHealthRateSemantics,
		)
		metricTemplateRoutes.GET(
			"/node-health-impact/legacy-variables/memory-semantics",
			middleware.RequirePermission("metric_profile_read_list"),
			middleware.Audit("metric_template.node_health_legacy_memory_semantics", "metric_template"),
			api.AuditLegacyNodeHealthMemorySemantics,
		)
		metricTemplateRoutes.GET(
			"/node-health-impact/legacy-variables/gauge-semantics",
			middleware.RequirePermission("metric_profile_read_list"),
			middleware.Audit("metric_template.node_health_legacy_gauge_semantics", "metric_template"),
			api.AuditLegacyNodeHealthGaugeSemantics,
		)
		metricTemplateRoutes.GET(
			"/node-health-impact/legacy-variables/disk-semantics",
			middleware.RequirePermission("metric_profile_read_list"),
			middleware.Audit("metric_template.node_health_legacy_disk_semantics", "metric_template"),
			api.AuditLegacyNodeHealthDiskSemantics,
		)
		metricTemplateRoutes.GET(
			"/node-health-impact/legacy-variables/ipmi-semantics",
			middleware.RequirePermission("metric_profile_read_list"),
			middleware.Audit("metric_template.node_health_legacy_ipmi_semantics", "metric_template"),
			api.AuditLegacyNodeHealthIPMISemantics,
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
}

func registerAlertRuleRoutes(apiV1 *gin.RouterGroup) {
	alertRuleRoutes := apiV1.Group("/alert-rules")
	alertRuleRoutes.Use(middleware.AuthRequired())
	{
		alertRuleRoutes.GET(
			"",
			middleware.RequirePermission("alert_rule_read_list"),
			middleware.Audit("alert_rule.read", "alert_rule"),
			api.ListAlertRules,
		)
		alertRuleRoutes.GET(
			"/impact",
			middleware.RequirePermission("alert_rule_read_list"),
			middleware.Audit("alert_rule.impact", "alert_rule"),
			api.GetAlertRuleImpact,
		)
		alertRuleRoutes.POST(
			"",
			middleware.RequirePermission("alert_rule_write_create"),
			middleware.Audit("alert_rule.create", "alert_rule"),
			api.CreateAlertRule,
		)
		alertRuleRoutes.PUT(
			"/:id",
			middleware.RequirePermission("alert_rule_write_update"),
			middleware.Audit("alert_rule.update", "alert_rule"),
			api.UpdateAlertRule,
		)
		alertRuleRoutes.DELETE(
			"/:id",
			middleware.RequirePermission("alert_rule_write_delete"),
			middleware.Audit("alert_rule.delete", "alert_rule"),
			api.DeleteAlertRule,
		)
		alertRuleRoutes.POST(
			"/evaluate",
			middleware.RequirePermission("alert_rule_write_evaluate"),
			middleware.Audit("alert_rule.evaluate", "alert_rule"),
			api.EvaluateAlertRules,
		)
		alertRuleRoutes.GET(
			"/events",
			middleware.RequirePermission("alert_event_read_list"),
			middleware.Audit("alert_event.read", "alert_event"),
			api.ListAlertEvents,
		)
		alertRuleRoutes.GET(
			"/events/history",
			middleware.RequirePermission("alert_event_read_history"),
			middleware.Audit("alert_event_history.read", "alert_event_history"),
			api.ListAlertEventHistory,
		)
		alertRuleRoutes.POST(
			"/events/:id/ack",
			middleware.RequirePermission("alert_event_write_ack"),
			middleware.Audit("alert_event.ack", "alert_event"),
			api.AcknowledgeAlertEvent,
		)
	}

	alertNotificationRoutes := apiV1.Group("/alert-notifications")
	alertNotificationRoutes.Use(middleware.AuthRequired())
	{
		alertNotificationRoutes.GET(
			"/channels",
			middleware.RequirePermission("alert_notification_read_channel"),
			middleware.Audit("alert_notification_channel.read", "alert_notification_channel"),
			api.ListAlertNotificationChannels,
		)
		alertNotificationRoutes.POST(
			"/channels",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("alert_notification_channel.create", "alert_notification_channel"),
			api.CreateAlertNotificationChannel,
		)
		alertNotificationRoutes.PUT(
			"/channels/:id",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("alert_notification_channel.update", "alert_notification_channel"),
			api.UpdateAlertNotificationChannel,
		)
		alertNotificationRoutes.POST(
			"/channels/:id/test",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("alert_notification_channel.test", "alert_notification_channel"),
			api.TestAlertNotificationChannel,
		)
		alertNotificationRoutes.DELETE(
			"/channels/:id",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("alert_notification_channel.delete", "alert_notification_channel"),
			api.DeleteAlertNotificationChannel,
		)
		alertNotificationRoutes.GET(
			"/policies",
			middleware.RequirePermission("alert_notification_read_policy"),
			middleware.Audit("alert_notification_policy.read", "alert_notification_policy"),
			api.ListAlertNotificationPolicies,
		)
		alertNotificationRoutes.POST(
			"/policies",
			middleware.RequirePermission("alert_notification_write_policy"),
			middleware.Audit("alert_notification_policy.create", "alert_notification_policy"),
			api.CreateAlertNotificationPolicy,
		)
		alertNotificationRoutes.PUT(
			"/policies/:id",
			middleware.RequirePermission("alert_notification_write_policy"),
			middleware.Audit("alert_notification_policy.update", "alert_notification_policy"),
			api.UpdateAlertNotificationPolicy,
		)
		alertNotificationRoutes.DELETE(
			"/policies/:id",
			middleware.RequirePermission("alert_notification_write_policy"),
			middleware.Audit("alert_notification_policy.delete", "alert_notification_policy"),
			api.DeleteAlertNotificationPolicy,
		)
		alertNotificationRoutes.GET(
			"/deliveries",
			middleware.RequirePermission("alert_notification_read_delivery"),
			middleware.Audit("alert_notification_delivery.read", "alert_notification_delivery"),
			api.ListAlertNotificationDeliveries,
		)
		alertNotificationRoutes.GET(
			"/digests",
			middleware.RequirePermission("alert_notification_read_delivery"),
			middleware.Audit("alert_notification_digest.read", "alert_notification_digest"),
			api.ListAlertNotificationDigests,
		)
		alertNotificationRoutes.GET(
			"/digests/:id",
			middleware.RequirePermission("alert_notification_read_delivery"),
			middleware.Audit("alert_notification_digest.detail", "alert_notification_digest"),
			api.GetAlertNotificationDigest,
		)
		alertNotificationRoutes.GET(
			"/user-email-mappings",
			middleware.RequirePermission("alert_notification_read_channel"),
			middleware.Audit("user_email_mapping.read", "user_email_mapping"),
			api.ListUserEmailMappings,
		)
		alertNotificationRoutes.POST(
			"/user-email-mappings",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_email_mapping.create", "user_email_mapping"),
			api.CreateUserEmailMapping,
		)
		alertNotificationRoutes.PUT(
			"/user-email-mappings/:id",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_email_mapping.update", "user_email_mapping"),
			api.UpdateUserEmailMapping,
		)
		alertNotificationRoutes.DELETE(
			"/user-email-mappings/:id",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_email_mapping.delete", "user_email_mapping"),
			api.DeleteUserEmailMapping,
		)
		alertNotificationRoutes.POST(
			"/user-email-mappings/:id/enable",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_email_mapping.enable", "user_email_mapping"),
			api.EnableUserEmailMapping,
		)
		alertNotificationRoutes.POST(
			"/user-email-mappings/:id/disable",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_email_mapping.disable", "user_email_mapping"),
			api.DisableUserEmailMapping,
		)
		alertNotificationRoutes.POST(
			"/user-email-mappings/resolve",
			middleware.RequirePermission("alert_notification_read_channel"),
			middleware.Audit("user_email_mapping.resolve", "user_email_mapping"),
			api.ResolveUserEmailMapping,
		)
		alertNotificationRoutes.GET(
			"/user-email-sync/config",
			middleware.RequirePermission("alert_notification_read_channel"),
			middleware.Audit("user_email_sync_config.read", "user_email_sync_config"),
			api.GetUserEmailSyncConfig,
		)
		alertNotificationRoutes.GET(
			"/user-email-sync/configs",
			middleware.RequirePermission("alert_notification_read_channel"),
			middleware.Audit("user_email_sync_config.list", "user_email_sync_config"),
			api.ListUserEmailSyncConfigs,
		)
		alertNotificationRoutes.POST(
			"/user-email-sync/configs",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_email_sync_config.create", "user_email_sync_config"),
			api.CreateUserEmailSyncConfig,
		)
		alertNotificationRoutes.PUT(
			"/user-email-sync/configs/:id",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_email_sync_config.update", "user_email_sync_config"),
			api.UpdateUserEmailSyncConfigByID,
		)
		alertNotificationRoutes.DELETE(
			"/user-email-sync/configs/:id",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_email_sync_config.delete", "user_email_sync_config"),
			api.DeleteUserEmailSyncConfig,
		)
		alertNotificationRoutes.PUT(
			"/user-email-sync/config",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_email_sync_config.update", "user_email_sync_config"),
			api.UpdateUserEmailSyncConfig,
		)
		alertNotificationRoutes.POST(
			"/user-email-sync/run",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_email_sync.run", "user_email_sync"),
			api.RunUserEmailSync,
		)
		alertNotificationRoutes.POST(
			"/user-email-sync/run-one",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_email_sync.run_one", "user_email_sync"),
			api.RunUserEmailSyncOne,
		)
		alertNotificationRoutes.GET(
			"/user-email-sync/runs",
			middleware.RequirePermission("alert_notification_read_channel"),
			middleware.Audit("user_email_sync_run.read", "user_email_sync_run"),
			api.ListUserEmailSyncRuns,
		)
		alertNotificationRoutes.GET(
			"/user-notification-preferences",
			middleware.RequirePermission("alert_notification_read_channel"),
			middleware.Audit("user_notification_preference.read", "user_notification_preference"),
			api.ListUserNotificationPreferences,
		)
		alertNotificationRoutes.POST(
			"/user-notification-preferences",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_notification_preference.upsert", "user_notification_preference"),
			api.UpsertUserNotificationPreference,
		)
		alertNotificationRoutes.DELETE(
			"/user-notification-preferences/:id",
			middleware.RequirePermission("alert_notification_write_channel"),
			middleware.Audit("user_notification_preference.delete", "user_notification_preference"),
			api.DeleteUserNotificationPreference,
		)
		alertNotificationRoutes.POST(
			"/dispatch",
			middleware.RequirePermission("alert_notification_write_dispatch"),
			middleware.Audit("alert_notification.dispatch", "alert_notification"),
			api.DispatchAlertNotifications,
		)
	}
}

func registerPlatformVariableRoutes(apiV1 *gin.RouterGroup) {
	platformVariableRoutes := apiV1.Group("/platform-variables")
	platformVariableRoutes.Use(middleware.AuthRequired())
	{
		platformVariableRoutes.GET(
			"",
			middleware.RequirePermission("platform_variable_read_list"),
			middleware.Audit("platform_variable.read", "platform_variable"),
			api.ListPlatformVariables,
		)
		platformVariableRoutes.GET(
			"/schema",
			middleware.RequirePermission("platform_variable_read_list"),
			middleware.Audit("platform_variable.schema", "platform_variable"),
			api.GetPlatformVariableSchema,
		)
		platformVariableRoutes.POST(
			"/preview",
			middleware.RequirePermission("platform_variable_read_preview"),
			middleware.Audit("platform_variable.preview", "platform_variable"),
			api.PreviewPlatformVariable,
		)
		platformVariableRoutes.POST(
			"",
			middleware.RequirePermission("platform_variable_write_create"),
			middleware.Audit("platform_variable.create", "platform_variable"),
			api.CreatePlatformVariable,
		)
		platformVariableRoutes.PUT(
			"/:id",
			middleware.RequirePermission("platform_variable_write_update"),
			middleware.Audit("platform_variable.update", "platform_variable"),
			api.UpdatePlatformVariable,
		)
		platformVariableRoutes.DELETE(
			"/:id",
			middleware.RequirePermission("platform_variable_write_delete"),
			middleware.Audit("platform_variable.delete", "platform_variable"),
			api.DeletePlatformVariable,
		)
		platformVariableRoutes.GET(
			"/:id/references",
			middleware.RequirePermission("platform_variable_read_reference"),
			middleware.Audit("platform_variable.references", "platform_variable"),
			api.ListPlatformVariableReferences,
		)
		platformVariableRoutes.GET(
			"/:id/metadata",
			middleware.RequirePermission("platform_variable_read_metadata"),
			middleware.Audit("platform_variable.metadata", "platform_variable"),
			api.GetPlatformVariableMetadata,
		)
		platformVariableRoutes.POST(
			"/:id/preview",
			middleware.RequirePermission("platform_variable_read_preview"),
			middleware.Audit("platform_variable.preview", "platform_variable"),
			api.PreviewPlatformVariable,
		)
		platformVariableRoutes.GET(
			"/:id/samples",
			middleware.RequirePermission("platform_variable_read_sample"),
			middleware.Audit("platform_variable.samples", "platform_variable"),
			api.ListPlatformVariableSamples,
		)
	}
}

func registerMonitorDefinitionRoutes(apiV1 *gin.RouterGroup) {
	routes := apiV1.Group("/monitor-definitions")
	routes.Use(middleware.AuthRequired())
	{
		routes.GET("", middleware.RequirePermission("platform_variable_read_list"), middleware.Audit("monitor_definition.read", "monitor_definition"), api.ListMonitorDefinitions)
		routes.GET("/field-catalog", middleware.RequirePermission("platform_variable_read_list"), middleware.Audit("monitor_definition.field_catalog", "monitor_definition"), api.ListMonitorFieldCatalog)
		routes.GET("/source-catalog", middleware.RequirePermission("platform_variable_read_list"), middleware.Audit("monitor_definition.source_catalog", "monitor_definition"), api.ListMonitorSourceCatalog)
		routes.GET("/source-catalog/duplicate-impact", middleware.RequirePermission("platform_variable_read_reference"), middleware.Audit("monitor_definition.source_duplicate_impact", "monitor_definition"), api.AuditMonitorSourceDuplicates)
		routes.GET("/migration-status", middleware.RequirePermission("platform_variable_read_reference"), middleware.Audit("monitor_definition.migration_status", "monitor_definition"), api.GetMonitorMigrationStatus)
		routes.GET("/export", middleware.RequirePermission("platform_variable_read_reference"), middleware.Audit("monitor_definition.export", "monitor_definition"), api.ExportPublishedMonitorDefinitions)
		routes.POST("/import/preview", middleware.RequirePermission("platform_variable_read_preview"), middleware.Audit("monitor_definition.import_preview", "monitor_definition"), api.PreviewMonitorDefinitionImport)
		routes.POST("/import", middleware.RequirePermission("platform_variable_write_update"), middleware.Audit("monitor_definition.import", "monitor_definition"), api.ImportMonitorDefinitionsAsDrafts)
		routes.POST("", middleware.RequirePermission("platform_variable_write_create"), middleware.Audit("monitor_definition.create", "monitor_definition"), api.CreateMonitorDefinition)
		routes.PUT("/:id", middleware.RequirePermission("platform_variable_write_update"), middleware.Audit("monitor_definition.update", "monitor_definition"), api.UpdateMonitorDefinition)
		routes.POST("/preview", middleware.RequirePermission("platform_variable_read_preview"), middleware.Audit("monitor_definition.preview", "monitor_definition"), api.PreviewMonitorDefinition)
		routes.POST("/:id/validate", middleware.RequirePermission("platform_variable_read_preview"), middleware.Audit("monitor_definition.validate", "monitor_definition"), api.ValidateMonitorDefinition)
		routes.POST("/:id/compare-current-jobs", middleware.RequirePermission("platform_variable_read_preview"), middleware.Audit("monitor_definition.compare_current_jobs", "monitor_definition"), api.CompareMonitorDefinitionCurrentJobs)
		routes.POST("/:id/publish", middleware.RequirePermission("platform_variable_write_update"), middleware.Audit("monitor_definition.publish", "monitor_definition"), api.PublishMonitorDefinition)
		routes.GET("/:id/dependencies", middleware.RequirePermission("platform_variable_read_reference"), middleware.Audit("monitor_definition.dependencies", "monitor_definition"), api.ListMonitorDefinitionDependencies)
		routes.GET("/:id/runs", middleware.RequirePermission("platform_variable_read_reference"), middleware.Audit("monitor_definition.runs", "monitor_definition"), api.ListMonitorDefinitionRuns)
		routes.GET("/:id/versions", middleware.RequirePermission("platform_variable_read_reference"), middleware.Audit("monitor_definition.versions", "monitor_definition"), api.ListMonitorDefinitionVersions)
		routes.POST("/:id/versions/:version/rollback", middleware.RequirePermission("platform_variable_write_update"), middleware.Audit("monitor_definition.rollback", "monitor_definition"), api.RollbackMonitorDefinition)
		routes.GET("/:id/dual-read-summary", middleware.RequirePermission("platform_variable_read_reference"), middleware.Audit("monitor_definition.dual_read_summary", "monitor_definition"), api.GetMonitorDefinitionDualReadSummary)
		routes.POST("/:id/runtime-preview", middleware.RequirePermission("platform_variable_read_preview"), middleware.Audit("monitor_definition.runtime_preview", "monitor_definition"), api.PreviewMonitorDefinitionRuntimeRows)
		routes.POST("/:id/materialize", middleware.RequirePermission("platform_variable_write_update"), middleware.Audit("monitor_definition.materialize", "monitor_definition"), api.MaterializeMonitorDefinition)
		routes.GET("/:id/results/current", middleware.RequirePermission("platform_variable_read_list"), middleware.Audit("monitor_definition.results", "monitor_definition"), api.ListMonitorDefinitionCurrentRows)
	}
}
