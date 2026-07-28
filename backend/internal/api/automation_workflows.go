package api

import (
	"net/http"
	"strconv"
	"strings"

	"ops-platform/backend/internal/automation"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type automationWorkflowRequest struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
	Enabled     bool   `json:"enabled"`
}

type automationDraftRequest struct {
	Definition automation.Definition `json:"definition"`
}

type automationRunRequest struct {
	TriggerType    string       `json:"trigger_type"`
	IdempotencyKey string       `json:"idempotency_key"`
	Input          models.JSONB `json:"input"`
}

func automationService() *automation.Service {
	return automation.NewService(automation.NewRepository(database.DB), automation.BuiltinRegistry())
}

func automationExecutor() *automation.Executor {
	return automation.NewExecutor(automation.NewRepository(database.DB), NewAutomationIntegration(database.DB))
}

func ListAutomationNodeTypes(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"items": automation.BuiltinRegistry().List(), "schema_version": automation.DefinitionSchemaVersion})
}

func ValidateAutomationWorkflow(c *gin.Context) {
	var request automationDraftRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid workflow definition"})
		return
	}
	c.JSON(http.StatusOK, automation.ValidateDefinition(request.Definition, automation.BuiltinRegistry()))
}

func ListAutomationWorkflows(c *gin.Context) {
	items, err := automationService().ListWorkflows()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list automation workflows failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func GetAutomationWorkflow(c *gin.Context) {
	id, ok := automationWorkflowID(c)
	if !ok {
		return
	}
	item, err := automationService().GetWorkflow(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load automation workflow failed"})
		return
	}
	if item == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "automation workflow not found"})
		return
	}
	c.JSON(http.StatusOK, item)
}

func CreateAutomationWorkflow(c *gin.Context) {
	var request automationWorkflowRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid workflow request"})
		return
	}
	item, err := automationService().CreateWorkflow(request.Key, request.Name, request.Category, request.Description, currentUsername(c))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func UpdateAutomationWorkflow(c *gin.Context) {
	id, ok := automationWorkflowID(c)
	if !ok {
		return
	}
	var request automationWorkflowRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid workflow request"})
		return
	}
	item, err := automationService().UpdateWorkflow(id, request.Name, request.Category, request.Description, request.Enabled, currentUsername(c))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if item == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "automation workflow not found"})
		return
	}
	c.JSON(http.StatusOK, item)
}

func DeleteAutomationWorkflow(c *gin.Context) {
	id, ok := automationWorkflowID(c)
	if !ok {
		return
	}
	result, err := automationService().DeleteWorkflow(id, currentUsername(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete automation workflow failed"})
		return
	}
	if result == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "automation workflow not found"})
		return
	}
	c.JSON(http.StatusOK, result)
}

func SaveAutomationWorkflowDraft(c *gin.Context) {
	id, ok := automationWorkflowID(c)
	if !ok {
		return
	}
	var request automationDraftRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid workflow definition"})
		return
	}
	version, validation, err := automationService().SaveDraft(id, request.Definition, currentUsername(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "save workflow draft failed"})
		return
	}
	if version == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "automation workflow not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"version": version, "validation": validation})
}

func PublishAutomationWorkflow(c *gin.Context) {
	id, ok := automationWorkflowID(c)
	if !ok {
		return
	}
	version, validation, err := automationService().Publish(id, currentUsername(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "publish workflow failed"})
		return
	}
	if version == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "workflow or draft not found"})
		return
	}
	if !validation.Valid {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "workflow validation failed", "validation": validation})
		return
	}
	c.JSON(http.StatusOK, gin.H{"version": version, "validation": validation})
}

func ListAutomationWorkflowVersions(c *gin.Context) {
	id, ok := automationWorkflowID(c)
	if !ok {
		return
	}
	items, err := automationService().ListVersions(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list workflow versions failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func StartAutomationWorkflowRun(c *gin.Context) {
	id, ok := automationWorkflowID(c)
	if !ok {
		return
	}
	var request automationRunRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid workflow run request"})
		return
	}
	detail, duplicate, err := automationExecutor().Start(id, request.TriggerType, request.IdempotencyKey, request.Input)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	safe := sanitizeAutomationRunDetail(detail)
	c.JSON(http.StatusCreated, gin.H{"run": safe.Run, "steps": safe.Steps, "duplicate": duplicate})
}

func ListAutomationWorkflowRuns(c *gin.Context) {
	workflowID := uint(0)
	if raw := strings.TrimSpace(c.Query("workflow_id")); raw != "" {
		parsed, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || parsed == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid workflow_id"})
			return
		}
		workflowID = uint(parsed)
	}
	limit := 100
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 500 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "limit must be between 1 and 500"})
			return
		}
		limit = parsed
	}
	items, err := automation.NewRepository(database.DB).ListRuns(workflowID, limit)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list automation runs failed"})
		return
	}
	for index := range items {
		items[index] = sanitizeAutomationRun(items[index])
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func GetAutomationWorkflowRun(c *gin.Context) {
	id, ok := automationRunID(c)
	if !ok {
		return
	}
	detail, err := automationExecutor().Detail(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load automation run failed"})
		return
	}
	if detail == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "automation run not found"})
		return
	}
	c.JSON(http.StatusOK, sanitizeAutomationRunDetail(detail))
}

func ResumeAutomationWorkflowRun(c *gin.Context) {
	id, ok := automationRunID(c)
	if !ok {
		return
	}
	detail, err := automationExecutor().Resume(id)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if detail == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "automation run not found"})
		return
	}
	c.JSON(http.StatusOK, sanitizeAutomationRunDetail(detail))
}

func CancelAutomationWorkflowRun(c *gin.Context) {
	id, ok := automationRunID(c)
	if !ok {
		return
	}
	detail, err := automationExecutor().Cancel(id)
	respondAutomationRunDetail(c, detail, err, "cancel automation run failed")
}

func RetryAutomationWorkflowRun(c *gin.Context) {
	id, ok := automationRunID(c)
	if !ok {
		return
	}
	detail, err := automationExecutor().Retry(id)
	respondAutomationRunDetail(c, detail, err, "retry automation run failed")
}

func respondAutomationRunDetail(c *gin.Context, detail *automation.RunDetail, err error, message string) {
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if detail == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "automation run not found"})
		return
	}
	c.JSON(http.StatusOK, sanitizeAutomationRunDetail(detail))
}

func automationWorkflowID(c *gin.Context) (uint, bool) {
	raw := strings.TrimSpace(c.Param("id"))
	parsed, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || parsed == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid workflow id"})
		return 0, false
	}
	return uint(parsed), true
}

func automationRunID(c *gin.Context) (uint, bool) {
	raw := strings.TrimSpace(c.Param("run_id"))
	parsed, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || parsed == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid automation run id"})
		return 0, false
	}
	return uint(parsed), true
}
