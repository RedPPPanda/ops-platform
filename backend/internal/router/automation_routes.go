package router

import (
	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/middleware"

	"github.com/gin-gonic/gin"
)

func registerAutomationRoutes(apiV1 *gin.RouterGroup) {
	routes := apiV1.Group("/automation")
	routes.Use(middleware.AuthRequired())
	{
		routes.GET("/node-types", middleware.RequirePermission("automation_read_definition"), middleware.Audit("automation.node_types.read", "automation"), api.ListAutomationNodeTypes)
		routes.POST("/workflows/validate", middleware.RequirePermission("automation_read_definition"), middleware.Audit("automation.workflow.validate", "automation"), api.ValidateAutomationWorkflow)
		routes.GET("/workflows", middleware.RequirePermission("automation_read_definition"), middleware.Audit("automation.workflow.read", "automation"), api.ListAutomationWorkflows)
		routes.POST("/workflows", middleware.RequirePermission("automation_write_definition"), middleware.Audit("automation.workflow.create", "automation"), api.CreateAutomationWorkflow)
		routes.GET("/workflows/:id", middleware.RequirePermission("automation_read_definition"), middleware.Audit("automation.workflow.detail", "automation"), api.GetAutomationWorkflow)
		routes.PUT("/workflows/:id", middleware.RequirePermission("automation_write_definition"), middleware.Audit("automation.workflow.update", "automation"), api.UpdateAutomationWorkflow)
		routes.DELETE("/workflows/:id", middleware.RequirePermission("automation_write_definition"), middleware.Audit("automation.workflow.delete", "automation"), api.DeleteAutomationWorkflow)
		routes.PUT("/workflows/:id/draft", middleware.RequirePermission("automation_write_definition"), middleware.Audit("automation.workflow.draft", "automation"), api.SaveAutomationWorkflowDraft)
		routes.POST("/workflows/:id/publish", middleware.RequirePermission("automation_write_publish"), middleware.Audit("automation.workflow.publish", "automation"), api.PublishAutomationWorkflow)
		routes.GET("/workflows/:id/versions", middleware.RequirePermission("automation_read_definition"), middleware.Audit("automation.workflow.versions", "automation"), api.ListAutomationWorkflowVersions)
		routes.POST("/workflows/:id/runs", middleware.RequirePermission("automation_execute_run"), middleware.Audit("automation.run.create", "automation"), api.StartAutomationWorkflowRun)
		routes.GET("/runs", middleware.RequirePermission("automation_read_run"), middleware.Audit("automation.run.read", "automation"), api.ListAutomationWorkflowRuns)
		routes.GET("/runs/:run_id", middleware.RequirePermission("automation_read_run"), middleware.Audit("automation.run.detail", "automation"), api.GetAutomationWorkflowRun)
		routes.POST("/runs/:run_id/resume", middleware.RequirePermission("automation_execute_run"), middleware.Audit("automation.run.resume", "automation"), api.ResumeAutomationWorkflowRun)
		routes.POST("/runs/:run_id/cancel", middleware.RequirePermission("automation_execute_run"), middleware.Audit("automation.run.cancel", "automation"), api.CancelAutomationWorkflowRun)
		routes.POST("/runs/:run_id/retry", middleware.RequirePermission("automation_execute_run"), middleware.Audit("automation.run.retry", "automation"), api.RetryAutomationWorkflowRun)
	}
}
