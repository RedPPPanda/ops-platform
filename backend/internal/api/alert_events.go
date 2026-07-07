package api

import (
	"net/http"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func ListAlertEvents(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.AlertEvent{}).Preload("AlertRule").Preload("Cluster").Preload("Node")

	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if alertEventID := strings.TrimSpace(c.Query("alert_event_id")); alertEventID != "" {
		query = query.Where("id = ?", alertEventID)
	}
	if severity := strings.TrimSpace(c.Query("severity")); severity != "" {
		query = query.Where("severity = ?", severity)
	}
	if clusterID := strings.TrimSpace(c.Query("cluster_id")); clusterID != "" {
		query = query.Where("cluster_id = ?", clusterID)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("title ILIKE ? OR hostname ILIKE ? OR message ILIKE ?", like, like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count alert events failed"})
		return
	}

	var items []models.AlertEvent
	if err := query.Order("last_fired_at DESC, id DESC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list alert events failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func ListAlertEventHistory(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.AlertEventHistory{}).Preload("AlertRule").Preload("Cluster").Preload("Node")

	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status_after = ?", status)
	}
	if alertEventID := strings.TrimSpace(c.Query("alert_event_id")); alertEventID != "" {
		query = query.Where("alert_event_id = ?", alertEventID)
	}
	if action := strings.TrimSpace(c.Query("action")); action != "" {
		query = query.Where("action = ?", action)
	}
	if severity := strings.TrimSpace(c.Query("severity")); severity != "" {
		query = query.Where("severity = ?", severity)
	}
	if clusterID := strings.TrimSpace(c.Query("cluster_id")); clusterID != "" {
		query = query.Where("cluster_id = ?", clusterID)
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("title ILIKE ? OR hostname ILIKE ? OR message ILIKE ?", like, like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count alert event history failed"})
		return
	}

	var items []models.AlertEventHistory
	if err := query.Order("occurred_at DESC, id DESC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list alert event history failed"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func AcknowledgeAlertEvent(c *gin.Context) {
	var event models.AlertEvent
	if err := database.DB.Where("id = ?", c.Param("id")).First(&event).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert event not found"})
		return
	}
	if event.Status == "acknowledged" {
		c.JSON(http.StatusOK, event)
		return
	}
	if event.Status == "resolved" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "resolved alert event cannot be acknowledged"})
		return
	}

	now := time.Now()
	statusBefore := event.Status
	event.Status = "acknowledged"
	event.AcknowledgedAt = &now
	event.AcknowledgedBy = currentUsername(c)
	if err := database.DB.Save(&event).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "acknowledge alert event failed"})
		return
	}
	_ = appendAlertEventHistory(event, "acknowledged", statusBefore, event.Status, event.AcknowledgedBy, now)
	c.JSON(http.StatusOK, event)
}

func currentUsername(c *gin.Context) string {
	if value, exists := c.Get("username"); exists {
		if username, ok := value.(string); ok {
			return username
		}
	}
	return ""
}
