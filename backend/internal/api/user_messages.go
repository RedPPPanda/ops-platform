package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type UserMessageCreateInput struct {
	RecipientName string       `json:"recipient_name"`
	RecipientID   uint         `json:"recipient_id"`
	SourceType    string       `json:"source_type"`
	SourceID      string       `json:"source_id"`
	SourceKey     string       `json:"source_key"`
	Category      string       `json:"category"`
	Severity      string       `json:"severity"`
	Title         string       `json:"title"`
	Content       string       `json:"content"`
	ActionURL     string       `json:"action_url"`
	Context       models.JSONB `json:"context"`
	DeliveryID    *uint        `json:"delivery_id"`
	AlertEventID  *uint        `json:"alert_event_id"`
	AlertRuleID   *uint        `json:"alert_rule_id"`
}

type UserMessageManualRequest struct {
	RecipientNames []string     `json:"recipient_names"`
	Roles          []string     `json:"roles"`
	Category       string       `json:"category"`
	Severity       string       `json:"severity"`
	Title          string       `json:"title" binding:"required"`
	Content        string       `json:"content" binding:"required"`
	ActionURL      string       `json:"action_url"`
	Context        models.JSONB `json:"context"`
}

func ListMyMessages(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "user not found"})
		return
	}
	listUserMessages(c, userID, false)
}

func ListAllUserMessages(c *gin.Context) {
	listUserMessages(c, 0, true)
}

func GetMyMessageSummary(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "user not found"})
		return
	}
	var unread int64
	if err := database.DB.Model(&models.UserMessage{}).Where("recipient_id = ? AND status = ?", userID, "unread").Count(&unread).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count messages failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"unread": unread})
}

func MarkMyMessageRead(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "user not found"})
		return
	}
	message, ok := findUserMessageForUpdate(c, userID, false)
	if !ok {
		return
	}
	markUserMessageRead(c, message)
}

func MarkUserMessageRead(c *gin.Context) {
	message, ok := findUserMessageForUpdate(c, 0, true)
	if !ok {
		return
	}
	markUserMessageRead(c, message)
}

func MarkMyMessagesRead(c *gin.Context) {
	userID, ok := currentUserID(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "user not found"})
		return
	}
	now := time.Now()
	query := database.DB.Model(&models.UserMessage{}).Where("recipient_id = ? AND status = ?", userID, "unread")
	if category := strings.TrimSpace(c.Query("category")); category != "" {
		query = query.Where("category = ?", category)
	}
	if err := query.Updates(map[string]any{"status": "read", "read_at": &now}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "mark messages read failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"updated": true})
}

func CreateManualUserMessage(c *gin.Context) {
	var req UserMessageManualRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	recipients := resolveManualMessageRecipients(req)
	if len(recipients) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "message recipients are required"})
		return
	}
	created := make([]models.UserMessage, 0, len(recipients))
	for _, recipient := range recipients {
		message, err := CreateUserMessage(UserMessageCreateInput{
			RecipientID: recipient.ID,
			SourceType:  "manual",
			Category:    defaultString(req.Category, "system"),
			Severity:    defaultString(req.Severity, "info"),
			Title:       req.Title,
			Content:     req.Content,
			ActionURL:   req.ActionURL,
			Context:     req.Context,
		})
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "create message failed"})
			return
		}
		created = append(created, message)
	}
	c.JSON(http.StatusOK, gin.H{"items": created, "total": len(created)})
}

func listUserMessages(c *gin.Context, recipientID uint, global bool) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.UserMessage{}).Preload("Recipient")
	if scopedRecipientID, scoped := userMessageRecipientScope(recipientID, global); scoped {
		query = query.Where("recipient_id = ?", scopedRecipientID)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if category := strings.TrimSpace(c.Query("category")); category != "" {
		query = query.Where("category = ?", category)
	}
	if severity := strings.TrimSpace(c.Query("severity")); severity != "" {
		query = query.Where("severity = ?", severity)
	}
	if username := strings.TrimSpace(c.Query("recipient")); global && username != "" {
		query = query.Where("recipient_name = ?", username)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count messages failed"})
		return
	}

	var items []models.UserMessage
	if err := query.Order("created_at DESC, id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list messages failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func findUserMessageForUpdate(c *gin.Context, recipientID uint, global bool) (models.UserMessage, bool) {
	var message models.UserMessage
	query := database.DB.Model(&models.UserMessage{})
	if scopedRecipientID, scoped := userMessageRecipientScope(recipientID, global); scoped {
		query = query.Where("recipient_id = ?", scopedRecipientID)
	}
	if err := query.Where("id = ?", c.Param("id")).First(&message).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "message not found"})
			return message, false
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load message failed"})
		return message, false
	}
	return message, true
}

func userMessageRecipientScope(recipientID uint, global bool) (uint, bool) {
	if global {
		return 0, false
	}
	return recipientID, true
}

func markUserMessageRead(c *gin.Context, message models.UserMessage) {
	if message.Status == "read" {
		c.JSON(http.StatusOK, message)
		return
	}
	now := time.Now()
	if err := database.DB.Model(&message).Updates(map[string]any{"status": "read", "read_at": &now}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "mark message read failed"})
		return
	}
	message.Status = "read"
	message.ReadAt = &now
	c.JSON(http.StatusOK, message)
}

func resolveManualMessageRecipients(req UserMessageManualRequest) []models.User {
	usersByID := map[uint]models.User{}
	for _, username := range req.RecipientNames {
		username = strings.TrimSpace(username)
		if username == "" {
			continue
		}
		var user models.User
		if err := database.DB.Where("username = ? AND status = ?", username, "active").First(&user).Error; err == nil {
			usersByID[user.ID] = user
		}
	}
	for _, role := range req.Roles {
		role = strings.TrimSpace(role)
		if role == "" {
			continue
		}
		var rows []models.User
		if err := database.DB.Where("role = ? AND status = ?", role, "active").Find(&rows).Error; err != nil {
			continue
		}
		for _, user := range rows {
			usersByID[user.ID] = user
		}
	}
	result := make([]models.User, 0, len(usersByID))
	for _, user := range usersByID {
		result = append(result, user)
	}
	return result
}

func CreateUserMessage(input UserMessageCreateInput) (models.UserMessage, error) {
	recipient, err := resolveMessageRecipient(input)
	if err != nil {
		return models.UserMessage{}, err
	}
	sourceKey := strings.TrimSpace(input.SourceKey)
	if sourceKey == "" {
		sourceKey = defaultMessageSourceKey(input, recipient.ID)
	}
	message := models.UserMessage{
		RecipientID:   recipient.ID,
		RecipientName: recipient.Username,
		SourceType:    defaultString(input.SourceType, "system"),
		SourceID:      strings.TrimSpace(input.SourceID),
		SourceKey:     sourceKey,
		Category:      defaultString(input.Category, "system"),
		Severity:      defaultString(input.Severity, "info"),
		Title:         strings.TrimSpace(input.Title),
		Content:       strings.TrimSpace(input.Content),
		Status:        "unread",
		ActionURL:     strings.TrimSpace(input.ActionURL),
		Context:       ensureJSONB(input.Context),
		DeliveryID:    input.DeliveryID,
		AlertEventID:  input.AlertEventID,
		AlertRuleID:   input.AlertRuleID,
	}
	if message.Title == "" {
		message.Title = "平台消息"
	}
	if message.SourceKey == "" {
		message.SourceKey = "message:" + recipient.Username + ":" + time.Now().Format("20060102150405.000000000")
	}

	var existing models.UserMessage
	if err := database.DB.Where("recipient_id = ? AND source_key = ?", message.RecipientID, message.SourceKey).First(&existing).Error; err == nil {
		updates := map[string]any{
			"source_type":    message.SourceType,
			"source_id":      message.SourceID,
			"category":       message.Category,
			"severity":       message.Severity,
			"title":          message.Title,
			"content":        message.Content,
			"status":         "unread",
			"action_url":     message.ActionURL,
			"context":        message.Context,
			"delivery_id":    message.DeliveryID,
			"alert_event_id": message.AlertEventID,
			"alert_rule_id":  message.AlertRuleID,
			"read_at":        nil,
		}
		if err := database.DB.Model(&existing).Updates(updates).Error; err != nil {
			return models.UserMessage{}, err
		}
		_ = database.DB.First(&existing, existing.ID).Error
		return existing, nil
	} else if err != gorm.ErrRecordNotFound {
		return models.UserMessage{}, err
	}

	if err := database.DB.Create(&message).Error; err != nil {
		return models.UserMessage{}, err
	}
	return message, nil
}

func resolveMessageRecipient(input UserMessageCreateInput) (models.User, error) {
	var recipient models.User
	query := database.DB.Model(&models.User{}).Where("status = ?", "active")
	if input.RecipientID != 0 {
		return recipient, query.Where("id = ?", input.RecipientID).First(&recipient).Error
	}
	return recipient, query.Where("username = ?", strings.TrimSpace(input.RecipientName)).First(&recipient).Error
}

func defaultMessageSourceKey(input UserMessageCreateInput, recipientID uint) string {
	sourceType := strings.TrimSpace(input.SourceType)
	sourceID := strings.TrimSpace(input.SourceID)
	if sourceType == "" || sourceID == "" {
		return ""
	}
	return sourceType + ":" + sourceID + ":" + strconvUint(recipientID)
}

func currentUserID(c *gin.Context) (uint, bool) {
	value, exists := c.Get("user_id")
	if !exists {
		return 0, false
	}
	switch typed := value.(type) {
	case uint:
		return typed, typed != 0
	case int:
		return uint(typed), typed > 0
	case int64:
		return uint(typed), typed > 0
	default:
		return 0, false
	}
}

func strconvUint(value uint) string {
	return strconv.FormatUint(uint64(value), 10)
}
