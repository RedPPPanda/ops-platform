package api

import (
	"net/http"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func ListConfigProjectionStatuses(c *gin.Context) {
	items := configProjectionStatuses()
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func ListConfigModules(c *gin.Context) {
	items := configModuleMetadataItems()
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func ListConfigProjectionSyncEvents(c *gin.Context) {
	limit := parsePositiveInt(c.Query("limit"), 50)
	if limit > 200 {
		limit = 200
	}
	if database.DB == nil {
		c.JSON(http.StatusOK, gin.H{"items": []models.ConfigProjectionSyncEvent{}, "total": 0})
		return
	}
	query := database.DB.Model(&models.ConfigProjectionSyncEvent{})
	if key := strings.TrimSpace(c.Query("key")); key != "" {
		query = query.Where("key = ?", key)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	var items []models.ConfigProjectionSyncEvent
	if err := query.Order("created_at DESC").Limit(limit).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

func SyncConfigProjections(c *gin.Context) {
	var req ConfigProjectionSyncRequest
	_ = c.ShouldBindJSON(&req)
	scope := strings.TrimSpace(req.Scope)
	if scope == "" {
		scope = strings.TrimSpace(c.Query("scope"))
	}
	if scope == "" {
		scope = "all"
	}
	if err := forceSyncConfigProjectionScope(scope); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "items": configProjectionStatuses()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"synced": true, "scope": scope, "items": configProjectionStatuses()})
}
