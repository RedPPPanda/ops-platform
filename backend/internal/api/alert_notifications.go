package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type AlertNotificationChannelResponse struct {
	ID               uint         `json:"id"`
	DefinitionSource string       `json:"definition_source"`
	DefinitionKey    string       `json:"definition_key"`
	Key              string       `json:"key"`
	Name             string       `json:"name"`
	Type             string       `json:"type"`
	Enabled          bool         `json:"enabled"`
	Config           models.JSONB `json:"config"`
	Description      string       `json:"description"`
	CreatedAt        time.Time    `json:"created_at"`
	UpdatedAt        time.Time    `json:"updated_at"`
}

type AlertNotificationChannelTestRequest struct {
	Title    string `json:"title"`
	Message  string `json:"message"`
	Severity string `json:"severity"`
}

type AlertNotificationDeliveryResponse struct {
	ID             uint                             `json:"id"`
	AlertEventID   *uint                            `json:"alert_event_id"`
	AlertEvent     models.AlertEvent                `json:"alert_event,omitempty"`
	AlertRuleID    *uint                            `json:"alert_rule_id"`
	AlertRule      models.AlertRule                 `json:"alert_rule,omitempty"`
	PolicyID       *uint                            `json:"policy_id"`
	Policy         models.AlertNotificationPolicy   `json:"policy,omitempty"`
	PolicyKey      string                           `json:"policy_key"`
	ChannelID      uint                             `json:"channel_id"`
	Channel        AlertNotificationChannelResponse `json:"channel,omitempty"`
	ChannelKey     string                           `json:"channel_key"`
	ChannelType    string                           `json:"channel_type"`
	RecipientType  string                           `json:"recipient_type"`
	RecipientKey   string                           `json:"recipient_key"`
	RecipientAddr  string                           `json:"recipient_address"`
	AlertCount     int                              `json:"alert_count"`
	Subject        string                           `json:"subject"`
	ContentPreview string                           `json:"content_preview"`
	Fingerprint    string                           `json:"fingerprint"`
	EventStatus    string                           `json:"event_status"`
	NotifyAction   string                           `json:"notify_action"`
	Status         string                           `json:"status"`
	RequestPayload string                           `json:"request_payload"`
	ResponseStatus int                              `json:"response_status"`
	ResponseBody   string                           `json:"response_body"`
	Error          string                           `json:"error"`
	Attempt        int                              `json:"attempt"`
	SentAt         *time.Time                       `json:"sent_at"`
	CreatedAt      time.Time                        `json:"created_at"`
	UpdatedAt      time.Time                        `json:"updated_at"`
}

type AlertNotificationDigestResponse struct {
	DeliveryID     uint                           `json:"delivery_id"`
	PolicyID       *uint                          `json:"policy_id"`
	PolicyKey      string                         `json:"policy_key"`
	ChannelID      uint                           `json:"channel_id"`
	ChannelKey     string                         `json:"channel_key"`
	Fingerprint    string                         `json:"fingerprint"`
	Status         string                         `json:"status"`
	EventStatus    string                         `json:"event_status"`
	NotifyAction   string                         `json:"notify_action"`
	SentAt         *time.Time                     `json:"sent_at"`
	CreatedAt      time.Time                      `json:"created_at"`
	Digest         AlertNotificationDigestPayload `json:"digest"`
	RequestPayload string                         `json:"request_payload,omitempty"`
}

func ListAlertNotificationChannels(c *gin.Context) {
	if err := syncAlertNotificationConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert notification config failed"})
		return
	}
	var items []models.AlertNotificationChannel
	query := database.DB.Model(&models.AlertNotificationChannel{})
	if enabled := strings.TrimSpace(c.Query("enabled")); enabled != "" {
		query = query.Where("enabled = ?", enabled == "true" || enabled == "1")
	}
	if err := query.Order("key ASC").Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list alert notification channels failed"})
		return
	}
	includeSensitive := requestHasPermission(c, "alert_notification_write_channel")
	c.JSON(http.StatusOK, gin.H{"items": alertNotificationChannelResponses(items, includeSensitive), "total": len(items)})
}

func CreateAlertNotificationChannel(c *gin.Context) {
	if err := syncAlertNotificationConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert notification config failed"})
		return
	}
	var req AlertNotificationChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item, err := alertNotificationChannelFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	requestedEnabled := item.Enabled
	item.DefinitionSource = alertNotificationDefinitionSource
	item.DefinitionKey = alertNotificationConfigKey(item.Key, 0, "alert-channel")
	var existingCount int64
	if err := database.DB.Model(&models.AlertNotificationChannel{}).Where("definition_source = ? AND definition_key = ?", alertNotificationDefinitionSource, item.DefinitionKey).Count(&existingCount).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "check alert notification channel failed"})
		return
	}
	if existingCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "alert notification channel key already exists"})
		return
	}
	if err := database.DB.Select("*").Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create alert notification channel failed"})
		return
	}
	if !requestedEnabled {
		item.Enabled = false
		_ = database.DB.Model(&item).Update("enabled", false).Error
	}
	if err := writeAlertNotificationChannelConfigFile(item); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write alert notification channel config failed"})
		return
	}
	c.JSON(http.StatusCreated, alertNotificationChannelResponse(item, true))
}

func UpdateAlertNotificationChannel(c *gin.Context) {
	if err := syncAlertNotificationConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert notification config failed"})
		return
	}
	var existing models.AlertNotificationChannel
	if err := database.DB.Where("definition_source = ? AND id = ?", alertNotificationDefinitionSource, c.Param("id")).First(&existing).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert notification channel not found"})
		return
	}
	var req AlertNotificationChannelRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item, err := alertNotificationChannelFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.ID = existing.ID
	item.CreatedAt = existing.CreatedAt
	item.DefinitionSource = alertNotificationDefinitionSource
	item.DefinitionKey = defaultString(existing.DefinitionKey, alertNotificationConfigKey(item.Key, item.ID, "alert-channel"))
	if err := database.DB.Session(&gorm.Session{FullSaveAssociations: false}).Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update alert notification channel failed"})
		return
	}
	if err := writeAlertNotificationChannelConfigFile(item); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write alert notification channel config failed"})
		return
	}
	c.JSON(http.StatusOK, alertNotificationChannelResponse(item, true))
}

func DeleteAlertNotificationChannel(c *gin.Context) {
	if err := syncAlertNotificationConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert notification config failed"})
		return
	}
	var item models.AlertNotificationChannel
	if err := database.DB.Where("definition_source = ? AND id = ?", alertNotificationDefinitionSource, c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert notification channel not found"})
		return
	}
	if err := deleteAlertNotificationChannelConfigFile(item.DefinitionKey); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete alert notification channel config failed"})
		return
	}
	if alertNotificationChannelHasDeliveries(item.ID) {
		if updateErr := database.DB.Model(&item).Updates(map[string]any{
			"definition_source": "orphaned_config_file",
			"enabled":           false,
			"config":            models.JSONB{},
			"description":       "disabled because delivery history still references this channel",
		}).Error; updateErr != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "disable alert notification channel failed"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"deleted": false, "disabled": true})
		return
	}
	if err := database.DB.Delete(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete alert notification channel failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func TestAlertNotificationChannel(c *gin.Context) {
	if err := syncAlertNotificationConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert notification config failed"})
		return
	}
	var channel models.AlertNotificationChannel
	if err := database.DB.Where("definition_source = ? AND id = ?", alertNotificationDefinitionSource, c.Param("id")).First(&channel).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert notification channel not found"})
		return
	}
	if strings.EqualFold(strings.TrimSpace(channel.Type), "sms") {
		c.JSON(http.StatusConflict, gin.H{
			"error":   "provider_not_configured",
			"message": "短信服务提供方尚未配置",
		})
		return
	}
	var req AlertNotificationChannelTestRequest
	if c.Request.Body != nil && c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid test payload"})
			return
		}
	}
	now := time.Now()
	event := models.AlertEvent{
		Fingerprint: fmt.Sprintf("alert-notification-test:%s:%d", channel.Key, now.Unix()),
		Hostname:    "ops-platform",
		MetricKey:   "alert_notification.test",
		Title:       defaultString(strings.TrimSpace(req.Title), "告警通知测试"),
		Severity:    defaultString(strings.TrimSpace(req.Severity), "info"),
		Status:      "firing",
		Labels: models.JSONB{
			"source":      "manual_test",
			"subject_key": "alert_notification_channel",
			"channel_key": channel.Key,
		},
		Value:        1,
		ValueText:    "1",
		Unit:         "test",
		Message:      defaultString(strings.TrimSpace(req.Message), "这是一条来自运维管理平台的告警通知测试消息，用于验证通知通道配置是否可达。"),
		FirstFiredAt: now,
		LastFiredAt:  now,
	}
	policy := models.AlertNotificationPolicy{
		Key:  "manual-test",
		Name: "手动测试",
	}
	route := alertNotificationRoute{
		ChannelKey: channel.Key,
		Template:   configString(channel.Config, "template", "{{severity}} {{title}} {{status}}: {{message}}"),
	}
	payload := renderAlertNotificationPayload(event, policy, channel, route)
	delivery := models.AlertNotificationDelivery{
		PolicyKey:      policy.Key,
		ChannelID:      channel.ID,
		ChannelKey:     channel.Key,
		Fingerprint:    event.Fingerprint,
		EventStatus:    "test",
		NotifyAction:   "test",
		Status:         "pending",
		RequestPayload: payload,
		Attempt:        1,
	}
	result, err := executeAlertNotificationDelivery(c.Request.Context(), channel, delivery, now)
	statusCode := http.StatusOK
	if err != nil {
		statusCode = http.StatusBadGateway
	}
	c.JSON(statusCode, result)
}

func ListAlertNotificationPolicies(c *gin.Context) {
	if err := syncAlertNotificationConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert notification config failed"})
		return
	}
	var items []models.AlertNotificationPolicy
	query := database.DB.Model(&models.AlertNotificationPolicy{})
	if enabled := strings.TrimSpace(c.Query("enabled")); enabled != "" {
		query = query.Where("enabled = ?", enabled == "true" || enabled == "1")
	}
	if err := query.Order("priority ASC, key ASC").Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list alert notification policies failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func alertNotificationChannelResponses(items []models.AlertNotificationChannel, includeSensitive bool) []AlertNotificationChannelResponse {
	responses := make([]AlertNotificationChannelResponse, 0, len(items))
	for _, item := range items {
		responses = append(responses, alertNotificationChannelResponse(item, includeSensitive))
	}
	return responses
}

func alertNotificationChannelResponse(item models.AlertNotificationChannel, includeSensitive bool) AlertNotificationChannelResponse {
	return AlertNotificationChannelResponse{
		ID:               item.ID,
		DefinitionSource: item.DefinitionSource,
		DefinitionKey:    item.DefinitionKey,
		Key:              item.Key,
		Name:             item.Name,
		Type:             item.Type,
		Enabled:          item.Enabled,
		Config:           alertNotificationChannelConfigForResponse(item.Config, includeSensitive),
		Description:      item.Description,
		CreatedAt:        item.CreatedAt,
		UpdatedAt:        item.UpdatedAt,
	}
}

func alertNotificationChannelConfigForResponse(config models.JSONB, includeSensitive bool) models.JSONB {
	config = ensureJSONB(config)
	if includeSensitive {
		return config
	}
	masked := maskSensitiveConfig(config)
	if value, ok := masked["url"]; ok && strings.TrimSpace(valueString(value)) != "" {
		masked["url"] = "******"
	}
	return masked
}

func valueString(value any) string {
	return strings.TrimSpace(fmt.Sprint(value))
}

func CreateAlertNotificationPolicy(c *gin.Context) {
	if err := syncAlertNotificationConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert notification config failed"})
		return
	}
	var req AlertNotificationPolicyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item, err := alertNotificationPolicyFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	requestedEnabled := item.Enabled
	item.DefinitionSource = alertNotificationDefinitionSource
	item.DefinitionKey = alertNotificationConfigKey(item.Key, 0, "alert-notification-policy")
	var existingCount int64
	if err := database.DB.Model(&models.AlertNotificationPolicy{}).Where("definition_source = ? AND definition_key = ?", alertNotificationDefinitionSource, item.DefinitionKey).Count(&existingCount).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "check alert notification policy failed"})
		return
	}
	if existingCount > 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "alert notification policy key already exists"})
		return
	}
	if err := database.DB.Select("*").Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create alert notification policy failed"})
		return
	}
	if !requestedEnabled {
		item.Enabled = false
		_ = database.DB.Model(&item).Update("enabled", false).Error
	}
	if err := writeAlertNotificationPolicyConfigFile(item); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write alert notification policy config failed"})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func UpdateAlertNotificationPolicy(c *gin.Context) {
	if err := syncAlertNotificationConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert notification config failed"})
		return
	}
	var existing models.AlertNotificationPolicy
	if err := database.DB.Where("definition_source = ? AND id = ?", alertNotificationDefinitionSource, c.Param("id")).First(&existing).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert notification policy not found"})
		return
	}
	var req AlertNotificationPolicyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item, err := alertNotificationPolicyFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.ID = existing.ID
	item.CreatedAt = existing.CreatedAt
	item.DefinitionSource = alertNotificationDefinitionSource
	item.DefinitionKey = defaultString(existing.DefinitionKey, alertNotificationConfigKey(item.Key, item.ID, "alert-notification-policy"))
	if err := database.DB.Session(&gorm.Session{FullSaveAssociations: false}).Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update alert notification policy failed"})
		return
	}
	if err := writeAlertNotificationPolicyConfigFile(item); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "write alert notification policy config failed"})
		return
	}
	c.JSON(http.StatusOK, item)
}

func DeleteAlertNotificationPolicy(c *gin.Context) {
	if err := syncAlertNotificationConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load alert notification config failed"})
		return
	}
	var item models.AlertNotificationPolicy
	if err := database.DB.Where("definition_source = ? AND id = ?", alertNotificationDefinitionSource, c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert notification policy not found"})
		return
	}
	if err := deleteAlertNotificationPolicyConfigFile(item.DefinitionKey); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete alert notification policy config failed"})
		return
	}
	if err := database.DB.Delete(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete alert notification policy failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func ListAlertNotificationDeliveries(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.AlertNotificationDelivery{}).
		Preload("AlertEvent").Preload("AlertRule").Preload("Policy").Preload("Channel")
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if policyKey := strings.TrimSpace(c.Query("policy_key")); policyKey != "" {
		query = query.Where("policy_key = ?", policyKey)
	}
	if channelKey := strings.TrimSpace(c.Query("channel_key")); channelKey != "" {
		query = query.Where("channel_key = ?", channelKey)
	}
	if eventStatus := strings.TrimSpace(c.Query("event_status")); eventStatus != "" {
		query = query.Where("event_status = ?", eventStatus)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count alert notification deliveries failed"})
		return
	}
	var items []models.AlertNotificationDelivery
	if err := query.Order("created_at DESC, id DESC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list alert notification deliveries failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": alertNotificationDeliveryResponses(items), "total": total, "page": page, "page_size": pageSize})
}

func ListAlertNotificationDigests(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.AlertNotificationDelivery{}).
		Preload("AlertEvent").Preload("AlertRule").Preload("Policy").Preload("Channel").
		Where("notify_action = ?", "digest")
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		query = query.Where("status = ?", status)
	}
	if policyKey := strings.TrimSpace(c.Query("policy_key")); policyKey != "" {
		query = query.Where("policy_key = ?", policyKey)
	}
	if channelKey := strings.TrimSpace(c.Query("channel_key")); channelKey != "" {
		query = query.Where("channel_key = ?", channelKey)
	}
	if user := strings.TrimSpace(c.Query("user")); user != "" {
		query = query.Where("request_payload ILIKE ?", "%\"user\":\""+user+"\"%")
	}
	if ruleKey := strings.TrimSpace(c.Query("rule_key")); ruleKey != "" {
		query = query.Where("request_payload ILIKE ?", "%\"rule_key\":\""+ruleKey+"\"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count alert notification digests failed"})
		return
	}
	var items []models.AlertNotificationDelivery
	if err := query.Order("created_at DESC, id DESC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list alert notification digests failed"})
		return
	}
	responses := make([]AlertNotificationDigestResponse, 0, len(items))
	for _, item := range items {
		response, err := alertNotificationDigestResponse(item, false)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "build alert notification digest failed"})
			return
		}
		responses = append(responses, response)
	}
	c.JSON(http.StatusOK, gin.H{"items": responses, "total": total, "page": page, "page_size": pageSize})
}

func GetAlertNotificationDigest(c *gin.Context) {
	id, err := strconv.ParseUint(strings.TrimSpace(c.Param("id")), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid digest id"})
		return
	}
	var item models.AlertNotificationDelivery
	if err := database.DB.Preload("AlertEvent").Preload("AlertRule").Preload("Policy").Preload("Channel").
		Where("id = ? AND notify_action = ?", uint(id), "digest").First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "alert notification digest not found"})
		return
	}
	response, err := alertNotificationDigestResponse(item, true)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "build alert notification digest failed"})
		return
	}
	c.JSON(http.StatusOK, response)
}

func DispatchAlertNotifications(c *gin.Context) {
	result, err := DispatchAlertNotificationsNow(c.Request.Context(), AlertNotificationDispatchOptions{})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

func alertNotificationDigestResponse(item models.AlertNotificationDelivery, includePayload bool) (AlertNotificationDigestResponse, error) {
	digest, err := alertNotificationDigestPayloadFromDelivery(item)
	if err != nil {
		return AlertNotificationDigestResponse{}, err
	}
	response := AlertNotificationDigestResponse{
		DeliveryID:   item.ID,
		PolicyID:     item.PolicyID,
		PolicyKey:    item.PolicyKey,
		ChannelID:    item.ChannelID,
		ChannelKey:   item.ChannelKey,
		Fingerprint:  item.Fingerprint,
		Status:       item.Status,
		EventStatus:  item.EventStatus,
		NotifyAction: item.NotifyAction,
		SentAt:       item.SentAt,
		CreatedAt:    item.CreatedAt,
		Digest:       digest,
	}
	if includePayload {
		response.RequestPayload = item.RequestPayload
	}
	return response, nil
}

func alertNotificationDigestPayloadFromDelivery(item models.AlertNotificationDelivery) (AlertNotificationDigestPayload, error) {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(item.RequestPayload), &parsed); err != nil {
		return AlertNotificationDigestPayload{}, err
	}
	if rawDigest, ok := parsed["digest"]; ok {
		body, err := json.Marshal(rawDigest)
		if err != nil {
			return AlertNotificationDigestPayload{}, err
		}
		var digest AlertNotificationDigestPayload
		if err := json.Unmarshal(body, &digest); err != nil {
			return AlertNotificationDigestPayload{}, err
		}
		if len(digest.Events) == 0 && len(digest.EventIDs) > 0 {
			events, err := alertNotificationDigestEventsByIDs(digest.EventIDs)
			if err != nil {
				return AlertNotificationDigestPayload{}, err
			}
			digest.Events = events
			digest.EventCount = len(events)
		}
		return digest, nil
	}
	eventIDs := alertNotificationDigestEventIDsFromParsedPayload(parsed)
	if len(eventIDs) == 0 && item.AlertEventID != nil {
		eventIDs = []uint{*item.AlertEventID}
	}
	events, err := alertNotificationDigestEventsByIDs(eventIDs)
	if err != nil {
		return AlertNotificationDigestPayload{}, err
	}
	digest := AlertNotificationDigestPayload{
		DigestID:    item.Fingerprint,
		PolicyKey:   item.PolicyKey,
		ChannelKey:  item.ChannelKey,
		EventCount:  len(events),
		GeneratedAt: item.CreatedAt,
		EventIDs:    eventIDs,
		Events:      events,
	}
	if len(events) > 0 {
		first := events[0]
		digest.Cluster = first.Cluster
		digest.User = first.User
		digest.RuleKey = first.RuleKey
		digest.RuleName = first.RuleName
		digest.Severity = alertNotificationDigestEventSeverity(events)
	}
	return digest, nil
}

func alertNotificationDigestEventIDsFromParsedPayload(parsed map[string]any) []uint {
	raw, ok := parsed["event_ids"]
	if !ok || raw == nil {
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	ids := make([]uint, 0, len(items))
	for _, item := range items {
		switch typed := item.(type) {
		case float64:
			if typed > 0 {
				ids = append(ids, uint(typed))
			}
		case string:
			parsedID, err := strconv.ParseUint(strings.TrimSpace(typed), 10, 64)
			if err == nil && parsedID > 0 {
				ids = append(ids, uint(parsedID))
			}
		}
	}
	return ids
}

func alertNotificationDigestEventsByIDs(ids []uint) ([]AlertNotificationDigestEvent, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var events []models.AlertEvent
	if err := database.DB.Preload("AlertRule").Preload("Cluster").Preload("Node").Where("id IN ?", ids).Find(&events).Error; err != nil {
		return nil, err
	}
	byID := map[uint]models.AlertEvent{}
	for _, event := range events {
		byID[event.ID] = event
	}
	result := make([]AlertNotificationDigestEvent, 0, len(ids))
	for _, id := range ids {
		if event, ok := byID[id]; ok {
			result = append(result, alertNotificationDigestEvent(event))
		}
	}
	return result, nil
}

func alertNotificationDigestEventSeverity(events []AlertNotificationDigestEvent) string {
	rank := map[string]int{"info": 1, "warning": 2, "critical": 3}
	selected := "info"
	for _, event := range events {
		if rank[event.Severity] > rank[selected] {
			selected = event.Severity
		}
	}
	return selected
}

func alertNotificationDeliveryResponses(items []models.AlertNotificationDelivery) []AlertNotificationDeliveryResponse {
	responses := make([]AlertNotificationDeliveryResponse, 0, len(items))
	for _, item := range items {
		responses = append(responses, alertNotificationDeliveryResponse(item))
	}
	return responses
}

func alertNotificationDeliveryResponse(item models.AlertNotificationDelivery) AlertNotificationDeliveryResponse {
	if item.Channel.ID != 0 {
		item = enrichAlertNotificationDelivery(item.Channel, item)
	}
	return AlertNotificationDeliveryResponse{
		ID:             item.ID,
		AlertEventID:   item.AlertEventID,
		AlertEvent:     item.AlertEvent,
		AlertRuleID:    item.AlertRuleID,
		AlertRule:      item.AlertRule,
		PolicyID:       item.PolicyID,
		Policy:         item.Policy,
		PolicyKey:      item.PolicyKey,
		ChannelID:      item.ChannelID,
		Channel:        alertNotificationChannelResponse(item.Channel, false),
		ChannelKey:     item.ChannelKey,
		ChannelType:    item.ChannelType,
		RecipientType:  item.RecipientType,
		RecipientKey:   item.RecipientKey,
		RecipientAddr:  item.RecipientAddr,
		AlertCount:     item.AlertCount,
		Subject:        item.Subject,
		ContentPreview: item.ContentPreview,
		Fingerprint:    item.Fingerprint,
		EventStatus:    item.EventStatus,
		NotifyAction:   item.NotifyAction,
		Status:         item.Status,
		RequestPayload: item.RequestPayload,
		ResponseStatus: item.ResponseStatus,
		ResponseBody:   item.ResponseBody,
		Error:          item.Error,
		Attempt:        item.Attempt,
		SentAt:         item.SentAt,
		CreatedAt:      item.CreatedAt,
		UpdatedAt:      item.UpdatedAt,
	}
}
