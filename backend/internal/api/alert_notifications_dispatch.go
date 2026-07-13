package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

type AlertNotificationDispatchOptions struct {
	PolicyKeys  map[string]struct{}
	ChannelKeys map[string]struct{}
	Status      map[string]struct{}
	Limit       int
}

type AlertNotificationDispatchResult struct {
	Events     int `json:"events"`
	Matched    int `json:"matched"`
	Sent       int `json:"sent"`
	Skipped    int `json:"skipped"`
	Failed     int `json:"failed"`
	Configured int `json:"configured"`
}

type AlertNotificationSendResult struct {
	Delivery       AlertNotificationDeliveryResponse `json:"delivery"`
	ResponseStatus int                               `json:"response_status"`
	ResponseBody   string                            `json:"response_body"`
	Error          string                            `json:"error"`
}

type alertNotificationRoute struct {
	ChannelKey            string
	On                    map[string]struct{}
	RepeatIntervalSeconds int
	Template              string
	Context               models.JSONB
	Aggregation           alertNotificationAggregation
}

type alertNotificationAggregation struct {
	Enabled      bool
	DelaySeconds int
	GroupBy      []string
	RuleKeys     map[string]struct{}
}

type alertNotificationDigestGroup struct {
	Policy  models.AlertNotificationPolicy
	Channel models.AlertNotificationChannel
	Route   alertNotificationRoute
	Events  []models.AlertEvent
}

type AlertNotificationDigestPayload struct {
	DigestID    string                         `json:"digest_id"`
	PolicyKey   string                         `json:"policy_key"`
	ChannelKey  string                         `json:"channel_key"`
	Cluster     string                         `json:"cluster"`
	User        string                         `json:"user"`
	RuleKey     string                         `json:"rule_key"`
	RuleName    string                         `json:"rule_name"`
	Severity    string                         `json:"severity"`
	EventCount  int                            `json:"event_count"`
	GeneratedAt time.Time                      `json:"generated_at"`
	EventIDs    []uint                         `json:"event_ids"`
	Events      []AlertNotificationDigestEvent `json:"events"`
}

type AlertNotificationDigestEvent struct {
	EventID      uint         `json:"event_id"`
	JobID        string       `json:"job_id"`
	JobName      string       `json:"job_name"`
	Partition    string       `json:"partition"`
	Node         string       `json:"node"`
	Object       string       `json:"object"`
	ClusterID    uint         `json:"cluster_id"`
	Cluster      string       `json:"cluster"`
	User         string       `json:"user"`
	RuleKey      string       `json:"rule_key"`
	RuleName     string       `json:"rule_name"`
	Severity     string       `json:"severity"`
	Status       string       `json:"status"`
	Message      string       `json:"message"`
	Value        float64      `json:"value"`
	ValueText    string       `json:"value_text"`
	Unit         string       `json:"unit"`
	Operator     string       `json:"operator"`
	Threshold    float64      `json:"threshold"`
	ValueString  string       `json:"value_string"`
	ForSeconds   int          `json:"for_seconds"`
	FirstFiredAt time.Time    `json:"first_fired_at"`
	LastFiredAt  time.Time    `json:"last_fired_at"`
	Labels       models.JSONB `json:"labels"`
}

func DispatchAlertNotificationsNow(ctx context.Context, options AlertNotificationDispatchOptions) (AlertNotificationDispatchResult, error) {
	if err := syncAlertNotificationConfigProjection(); err != nil {
		return AlertNotificationDispatchResult{}, err
	}
	result := AlertNotificationDispatchResult{}
	var policies []models.AlertNotificationPolicy
	if err := database.DB.Where("definition_source = ? AND enabled = ?", alertNotificationDefinitionSource, true).
		Order("priority ASC, id ASC").
		Find(&policies).Error; err != nil {
		return result, err
	}
	var channels []models.AlertNotificationChannel
	if err := database.DB.Where("definition_source = ? AND enabled = ?", alertNotificationDefinitionSource, true).Find(&channels).Error; err != nil {
		return result, err
	}
	channelByKey := map[string]models.AlertNotificationChannel{}
	for _, channel := range channels {
		channelByKey[channel.Key] = channel
	}
	result.Configured = len(policies)

	statuses := notificationStringKeys(options.Status)
	if len(statuses) == 0 {
		statuses = []string{"firing", "acknowledged", "resolved"}
	}
	limit := options.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	var events []models.AlertEvent
	if err := database.DB.Preload("AlertRule").Preload("Cluster").Preload("Node").
		Where("status IN ?", statuses).
		Order("updated_at DESC, last_fired_at DESC, id DESC").
		Limit(limit).
		Find(&events).Error; err != nil {
		return result, err
	}
	result.Events = len(events)

	now := time.Now()
	digestGroups := map[string]*alertNotificationDigestGroup{}
	for _, event := range events {
		if event.Status != "firing" {
			if event.Status == "resolved" {
				if _, err := updatePlatformMessagesForResolvedAlert(event, now); err != nil {
					result.Failed++
				}
			}
			continue
		}
		for _, policy := range policies {
			if !alertNotificationPolicyAllowed(policy, options.PolicyKeys) || !alertNotificationPolicyMatches(policy, event) {
				continue
			}
			for _, route := range alertNotificationPolicyRoutes(policy) {
				if !alertNotificationActionAllowed(route, event.Status) {
					continue
				}
				channel, ok := channelByKey[route.ChannelKey]
				if !ok || !alertNotificationChannelAllowed(channel, options.ChannelKeys) {
					result.Skipped++
					continue
				}
				result.Matched++
				if alertNotificationAggregationApplies(route.Aggregation, event) {
					if !alertNotificationDigestReady(event, route.Aggregation, now) {
						result.Skipped++
						continue
					}
					if !shouldSendAlertNotification(event, policy, channel, route, now) {
						result.Skipped++
						continue
					}
					key := alertNotificationDigestGroupKey(policy, channel, route, event)
					group := digestGroups[key]
					if group == nil {
						group = &alertNotificationDigestGroup{Policy: policy, Channel: channel, Route: route}
						digestGroups[key] = group
					}
					group.Events = append(group.Events, event)
					continue
				}
				if !shouldSendAlertNotification(event, policy, channel, route, now) {
					result.Skipped++
					continue
				}
				if err := sendAlertNotification(ctx, event, policy, channel, route, now); err != nil {
					result.Failed++
					continue
				}
				result.Sent++
			}
		}
	}
	for _, group := range digestGroups {
		if len(group.Events) == 0 {
			continue
		}
		if err := sendAlertNotificationDigest(ctx, *group, now); err != nil {
			result.Failed++
			continue
		}
		result.Sent++
	}
	return result, nil
}

func alertNotificationPolicyAllowed(policy models.AlertNotificationPolicy, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	if _, ok := allowed[policy.DefinitionKey]; ok {
		return true
	}
	_, ok := allowed[policy.Key]
	return ok
}

func alertNotificationChannelAllowed(channel models.AlertNotificationChannel, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	if _, ok := allowed[channel.DefinitionKey]; ok {
		return true
	}
	_, ok := allowed[channel.Key]
	return ok
}

func alertNotificationPolicyMatches(policy models.AlertNotificationPolicy, event models.AlertEvent) bool {
	match := ensureJSONB(policy.Match)
	if !alertNotificationMatchStringList(match, "severity", event.Severity) {
		return false
	}
	if !alertNotificationMatchStringList(match, "status", event.Status) {
		return false
	}
	if !alertNotificationMatchStringList(match, "rule_key", event.AlertRule.Key, event.AlertRule.DefinitionKey, event.MetricKey) {
		return false
	}
	if !alertNotificationMatchStringList(match, "cluster_code", event.Cluster.Code) {
		return false
	}
	if !alertNotificationMatchStringList(match, "hostname", event.Hostname) {
		return false
	}
	return true
}

func alertNotificationMatchStringList(config models.JSONB, key string, values ...string) bool {
	raw, ok := config[key]
	if !ok || raw == nil {
		return true
	}
	allowed := stringSetFromAny(raw)
	if len(allowed) == 0 {
		return true
	}
	for _, value := range values {
		if _, ok := allowed[strings.TrimSpace(value)]; ok {
			return true
		}
	}
	return false
}

func alertNotificationPolicyRoutes(policy models.AlertNotificationPolicy) []alertNotificationRoute {
	raw := ensureJSONB(policy.Routes)["items"]
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	routes := make([]alertNotificationRoute, 0, len(items))
	for _, item := range items {
		routeConfig, ok := item.(map[string]any)
		if !ok {
			continue
		}
		repeat := policy.RepeatIntervalSeconds
		if rawRepeat, ok := routeConfig["repeat_interval_seconds"]; ok {
			repeat = intFromAny(rawRepeat, policy.RepeatIntervalSeconds)
		}
		if repeat < 0 {
			repeat = policy.RepeatIntervalSeconds
		}
		routes = append(routes, alertNotificationRoute{
			ChannelKey:            strings.TrimSpace(fmt.Sprint(routeConfig["channel_key"])),
			On:                    stringSetFromAny(routeConfig["on"]),
			RepeatIntervalSeconds: repeat,
			Template:              strings.TrimSpace(fmt.Sprint(routeConfig["template"])),
			Context:               configObjectFromMap(routeConfig, "context"),
			Aggregation:           alertNotificationAggregationFromConfig(configObjectFromMap(routeConfig, "aggregation")),
		})
	}
	return routes
}

func alertNotificationAggregationFromConfig(config models.JSONB) alertNotificationAggregation {
	config = ensureJSONB(config)
	if !boolFromAny(config["enabled"]) {
		return alertNotificationAggregation{}
	}
	delay := configInt(config, "delay_seconds", 300)
	if delay <= 0 {
		delay = 300
	}
	groupBy := configStringListValue(config["group_by"])
	if len(groupBy) == 0 {
		groupBy = []string{"cluster", "user", "rule_key"}
	}
	return alertNotificationAggregation{
		Enabled:      true,
		DelaySeconds: delay,
		GroupBy:      groupBy,
		RuleKeys:     stringSetFromAny(config["rule_keys"]),
	}
}

func boolFromAny(raw any) bool {
	switch typed := raw.(type) {
	case bool:
		return typed
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "1", "true", "yes", "y", "on", "enabled":
			return true
		default:
			return false
		}
	case float64:
		return typed != 0
	case int:
		return typed != 0
	default:
		return false
	}
}

func alertNotificationAggregationApplies(config alertNotificationAggregation, event models.AlertEvent) bool {
	if !config.Enabled {
		return false
	}
	if len(config.RuleKeys) == 0 {
		return true
	}
	for _, key := range []string{event.AlertRule.Key, event.AlertRule.DefinitionKey, event.MetricKey} {
		if _, ok := config.RuleKeys[strings.TrimSpace(key)]; ok {
			return true
		}
	}
	return false
}

func alertNotificationDigestReady(event models.AlertEvent, config alertNotificationAggregation, now time.Time) bool {
	start := event.FirstFiredAt
	if start.IsZero() {
		start = event.CreatedAt
	}
	if start.IsZero() {
		start = now
	}
	return now.Sub(start) >= time.Duration(config.DelaySeconds)*time.Second
}

func alertNotificationDigestGroupKey(policy models.AlertNotificationPolicy, channel models.AlertNotificationChannel, route alertNotificationRoute, event models.AlertEvent) string {
	parts := []string{fmt.Sprint(policy.ID), fmt.Sprint(channel.ID)}
	for _, field := range route.Aggregation.GroupBy {
		parts = append(parts, alertNotificationDigestGroupValue(event, field))
	}
	bucketSize := route.Aggregation.DelaySeconds
	if bucketSize <= 0 {
		bucketSize = 300
	}
	bucket := time.Now().Unix() / int64(bucketSize)
	parts = append(parts, fmt.Sprintf("bucket:%d", bucket))
	return strings.Join(parts, "|")
}

func alertNotificationDigestGroupValue(event models.AlertEvent, field string) string {
	field = strings.TrimSpace(strings.ToLower(field))
	labels := ensureJSONB(event.Labels)
	switch field {
	case "cluster", "cluster_code":
		return defaultString(event.Cluster.Code, fmt.Sprint(event.ClusterID))
	case "user", "job_user", "owner", "username", "account":
		for _, key := range []string{"user", "job_user", "owner", "username", "account"} {
			if value := strings.TrimSpace(fmt.Sprint(labels[key])); value != "" && value != "<nil>" {
				return value
			}
		}
		return "-"
	case "rule", "rule_key":
		return defaultString(event.AlertRule.Key, defaultString(event.AlertRule.DefinitionKey, event.MetricKey))
	case "severity":
		return event.Severity
	case "status":
		return event.Status
	case "hostname", "subject":
		return event.Hostname
	default:
		if value := strings.TrimSpace(fmt.Sprint(labels[field])); value != "" && value != "<nil>" {
			return value
		}
		return "-"
	}
}

func alertNotificationActionAllowed(route alertNotificationRoute, status string) bool {
	if strings.TrimSpace(route.ChannelKey) == "" {
		return false
	}
	if len(route.On) == 0 {
		return status == "firing"
	}
	_, ok := route.On[status]
	return ok
}

func shouldSendAlertNotification(event models.AlertEvent, policy models.AlertNotificationPolicy, channel models.AlertNotificationChannel, route alertNotificationRoute, now time.Time) bool {
	if event.Status != "firing" {
		return false
	}
	var delivery models.AlertNotificationDelivery
	err := database.DB.Where(
		"alert_event_id = ? AND policy_id = ? AND channel_id = ? AND event_status = ?",
		event.ID, policy.ID, channel.ID, event.Status,
	).Order("sent_at DESC NULLS LAST, id DESC").First(&delivery).Error
	if err != nil {
		return true
	}
	if delivery.SentAt == nil {
		return false
	}
	return route.RepeatIntervalSeconds > 0 && now.Sub(*delivery.SentAt) >= time.Duration(route.RepeatIntervalSeconds)*time.Second
}

func alertNotificationHasSuccessfulStatus(event models.AlertEvent, policy models.AlertNotificationPolicy, channel models.AlertNotificationChannel, status string) bool {
	var count int64
	if err := database.DB.Model(&models.AlertNotificationDelivery{}).Where(
		"alert_event_id = ? AND policy_id = ? AND channel_id = ? AND event_status = ? AND status = ?",
		event.ID, policy.ID, channel.ID, status, "success",
	).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

func sendAlertNotification(ctx context.Context, event models.AlertEvent, policy models.AlertNotificationPolicy, channel models.AlertNotificationChannel, route alertNotificationRoute, now time.Time) error {
	payload := renderAlertNotificationPayload(event, policy, channel, route)
	delivery := models.AlertNotificationDelivery{
		AlertEventID:   notificationUintPtr(event.ID),
		AlertRuleID:    notificationUintPtr(event.AlertRuleID),
		PolicyID:       notificationUintPtr(policy.ID),
		PolicyKey:      policy.Key,
		ChannelID:      channel.ID,
		ChannelKey:     channel.Key,
		Fingerprint:    event.Fingerprint,
		EventStatus:    event.Status,
		NotifyAction:   event.Status,
		Status:         "pending",
		RequestPayload: payload,
		Attempt:        1,
	}
	_, err := executeAlertNotificationDelivery(ctx, channel, delivery, now)
	return err
}

func sendAlertNotificationDigest(ctx context.Context, group alertNotificationDigestGroup, now time.Time) error {
	if len(group.Events) == 0 {
		return nil
	}
	first := group.Events[0]
	digest := alertNotificationDigestPayload(group, now)
	payload := renderAlertNotificationDigestPayload(group, digest)
	delivery := models.AlertNotificationDelivery{
		AlertEventID:   notificationUintPtr(first.ID),
		AlertRuleID:    notificationUintPtr(first.AlertRuleID),
		PolicyID:       notificationUintPtr(group.Policy.ID),
		PolicyKey:      group.Policy.Key,
		ChannelID:      group.Channel.ID,
		ChannelKey:     group.Channel.Key,
		Fingerprint:    digest.DigestID,
		EventStatus:    first.Status,
		NotifyAction:   "digest",
		Status:         "pending",
		RequestPayload: payload,
		Attempt:        1,
	}
	if _, err := executeAlertNotificationDelivery(ctx, group.Channel, delivery, now); err != nil {
		return err
	}
	return createAlertNotificationDigestMemberDeliveries(group, payload, now)
}

func createAlertNotificationDigestMemberDeliveries(group alertNotificationDigestGroup, payload string, now time.Time) error {
	sentAt := now
	for index, event := range group.Events {
		if index == 0 {
			continue
		}
		delivery := models.AlertNotificationDelivery{
			AlertEventID:   notificationUintPtr(event.ID),
			AlertRuleID:    notificationUintPtr(event.AlertRuleID),
			PolicyID:       notificationUintPtr(group.Policy.ID),
			PolicyKey:      group.Policy.Key,
			ChannelID:      group.Channel.ID,
			ChannelKey:     group.Channel.Key,
			Fingerprint:    event.Fingerprint,
			EventStatus:    event.Status,
			NotifyAction:   "digest_member",
			Status:         "success",
			RequestPayload: payload,
			ResponseStatus: 200,
			ResponseBody:   "included in alert digest",
			Attempt:        1,
			SentAt:         &sentAt,
		}
		delivery = enrichAlertNotificationDelivery(group.Channel, delivery)
		delivery.AlertCount = 1
		if err := database.DB.Create(&delivery).Error; err != nil {
			return err
		}
	}
	return nil
}

func alertNotificationDigestFingerprint(group alertNotificationDigestGroup) string {
	if len(group.Events) == 0 {
		return fmt.Sprintf("digest:%s:%s:%d", group.Policy.Key, group.Channel.Key, time.Now().Unix())
	}
	return "digest:" + alertNotificationDigestGroupKey(group.Policy, group.Channel, group.Route, group.Events[0])
}

func renderAlertNotificationDigestPayload(group alertNotificationDigestGroup, digest AlertNotificationDigestPayload) string {
	text := alertNotificationDigestText(digest)
	if strings.EqualFold(group.Channel.Type, "user_email") {
		text = alertNotificationUserEmailDigestText(digest)
	}
	if strings.EqualFold(group.Channel.Type, "webhook") && alertNotificationDigestWantsFeishuPayload(group) {
		body, err := json.Marshal(map[string]any{
			"msg_type": "text",
			"content":  map[string]any{"text": text},
			"digest":   digest,
		})
		if err == nil {
			return string(body)
		}
	}
	body, err := json.Marshal(map[string]any{
		"text":        text,
		"policy_key":  group.Policy.Key,
		"channel_key": group.Channel.Key,
		"event_count": digest.EventCount,
		"event_ids":   digest.EventIDs,
		"digest":      digest,
	})
	if err != nil {
		return `{"text":"alert digest render failed"}`
	}
	return string(body)
}

func alertNotificationDigestWantsFeishuPayload(group alertNotificationDigestGroup) bool {
	template := group.Route.Template
	if template == "" {
		template = configString(group.Channel.Config, "template", "")
	}
	return strings.Contains(strings.ToLower(group.Channel.Key), "feishu") || strings.Contains(template, "msg_type")
}

func alertNotificationDigestPayload(group alertNotificationDigestGroup, now time.Time) AlertNotificationDigestPayload {
	events := group.Events
	if len(events) == 0 {
		return AlertNotificationDigestPayload{
			PolicyKey:   group.Policy.Key,
			ChannelKey:  group.Channel.Key,
			GeneratedAt: now,
		}
	}
	first := events[0]
	digestEvents := make([]AlertNotificationDigestEvent, 0, len(events))
	for _, event := range events {
		digestEvents = append(digestEvents, alertNotificationDigestEvent(event))
	}
	return AlertNotificationDigestPayload{
		DigestID:    alertNotificationDigestFingerprint(group),
		PolicyKey:   group.Policy.Key,
		ChannelKey:  group.Channel.Key,
		Cluster:     alertNotificationDigestGroupValue(first, "cluster"),
		User:        alertNotificationDigestGroupValue(first, "user"),
		RuleKey:     defaultString(first.AlertRule.Key, defaultString(first.AlertRule.DefinitionKey, first.MetricKey)),
		RuleName:    defaultString(first.AlertRule.Name, first.Title),
		Severity:    alertNotificationDigestSeverity(events),
		EventCount:  len(events),
		GeneratedAt: now,
		EventIDs:    alertNotificationDigestEventIDs(events),
		Events:      digestEvents,
	}
}

func alertNotificationDigestEvent(event models.AlertEvent) AlertNotificationDigestEvent {
	labels := ensureJSONB(event.Labels)
	jobID := digestLabelText(labels, "job_id")
	if jobID == "" {
		jobID = event.Hostname
	}
	if jobID == "" {
		jobID = fmt.Sprint(event.ID)
	}
	return AlertNotificationDigestEvent{
		EventID:      event.ID,
		JobID:        jobID,
		JobName:      digestLabelText(labels, "job_name"),
		Partition:    digestLabelText(labels, "partition"),
		Node:         digestNodeText(labels),
		Object:       event.Hostname,
		ClusterID:    event.ClusterID,
		Cluster:      alertNotificationDigestGroupValue(event, "cluster"),
		User:         alertNotificationDigestGroupValue(event, "user"),
		RuleKey:      defaultString(event.AlertRule.Key, defaultString(event.AlertRule.DefinitionKey, event.MetricKey)),
		RuleName:     defaultString(event.AlertRule.Name, event.Title),
		Severity:     event.Severity,
		Status:       event.Status,
		Message:      event.Message,
		Value:        event.Value,
		ValueText:    event.ValueText,
		Unit:         event.Unit,
		Operator:     event.AlertRule.Operator,
		Threshold:    event.AlertRule.Threshold,
		ValueString:  event.AlertRule.ValueString,
		ForSeconds:   event.AlertRule.ForSeconds,
		FirstFiredAt: event.FirstFiredAt,
		LastFiredAt:  event.LastFiredAt,
		Labels:       labels,
	}
}

func digestLabelText(labels models.JSONB, key string) string {
	value := strings.TrimSpace(fmt.Sprint(labels[key]))
	if value == "" || value == "<nil>" {
		return ""
	}
	return value
}

func digestNodeText(labels models.JSONB) string {
	for _, key := range []string{"node", "nodes", "node_list", "nodelist", "hostname"} {
		if value := digestLabelText(labels, key); value != "" {
			return value
		}
	}
	return ""
}

func alertNotificationDigestText(digest AlertNotificationDigestPayload) string {
	lines := []string{
		fmt.Sprintf("【%s】%s汇总", digest.Severity, digest.RuleName),
		fmt.Sprintf("集群：%s", digest.Cluster),
		fmt.Sprintf("用户：%s", digest.User),
		fmt.Sprintf("数量：%d 个告警", digest.EventCount),
	}
	if len(digest.Events) > 0 {
		lines = append(lines, "", "明细：")
	}
	for _, event := range digest.Events {
		lines = append(lines, alertNotificationDigestEventLine(event))
	}
	return strings.Join(lines, "\n")
}

func alertNotificationDigestSeverity(events []models.AlertEvent) string {
	rank := map[string]int{"info": 1, "warning": 2, "critical": 3}
	selected := "info"
	for _, event := range events {
		if rank[event.Severity] > rank[selected] {
			selected = event.Severity
		}
	}
	return selected
}

func alertNotificationDigestEventLine(event AlertNotificationDigestEvent) string {
	parts := []string{"作业 " + event.JobID}
	if event.JobName != "" {
		parts = append(parts, "名称 "+event.JobName)
	}
	if event.Partition != "" {
		parts = append(parts, "分区 "+event.Partition)
	}
	if event.Object != "" && event.Object != event.JobID {
		parts = append(parts, "对象 "+event.Object)
	}
	if !event.FirstFiredAt.IsZero() {
		parts = append(parts, "首次 "+event.FirstFiredAt.Format("2006-01-02 15:04:05"))
	}
	if !event.LastFiredAt.IsZero() {
		parts = append(parts, "最近 "+event.LastFiredAt.Format("2006-01-02 15:04:05"))
	}
	message := strings.TrimSpace(event.Message)
	if message != "" {
		parts = append(parts, "说明 "+message)
	}
	return "- " + strings.Join(parts, " | ")
}

func alertNotificationUserEmailDigestText(digest AlertNotificationDigestPayload) string {
	lines := []string{
		fmt.Sprintf("您好，%s：", defaultString(digest.User, "用户")),
		"",
		alertNotificationUserEmailIntro(digest),
		"请检查以下作业的运行情况，确认程序是否仍在按预期计算。",
	}
	if len(digest.Events) > 0 {
		lines = append(lines, "", "作业明细：")
	}
	for index, event := range digest.Events {
		lines = append(lines, alertNotificationUserEmailEventBlock(index+1, event)...)
	}
	lines = append(lines, "", "如果作业仍在正常计算，本邮件仅作为资源使用提醒。")
	return strings.Join(lines, "\n")
}

func alertNotificationUserEmailIntro(digest AlertNotificationDigestPayload) string {
	if strings.Contains(digest.RuleKey, "idle") || strings.Contains(digest.RuleName, "闲置") {
		return fmt.Sprintf("检测到您有 %d 个作业在最近一段时间内资源使用较低，可能存在程序等待、卡住或资源申请与实际使用不匹配的情况。", digest.EventCount)
	}
	return fmt.Sprintf("检测到您有 %d 个作业触发了资源使用提醒。", digest.EventCount)
}

func alertNotificationUserEmailEventBlock(index int, event AlertNotificationDigestEvent) []string {
	lines := []string{
		fmt.Sprintf("%d. 作业ID：%s", index, defaultString(event.JobID, "-")),
		fmt.Sprintf("   告警类型/原因：%s；%s", defaultString(event.RuleName, "资源使用提醒"), alertNotificationUserEmailReason(event)),
		fmt.Sprintf("   集群：%s", defaultString(event.Cluster, "-")),
		fmt.Sprintf("   分区：%s", defaultString(event.Partition, "-")),
		fmt.Sprintf("   节点：%s", defaultString(event.Node, "-")),
		fmt.Sprintf("   作业状况：%s", alertNotificationUserEmailJobState(event)),
		fmt.Sprintf("   首次触发：%s", alertNotificationTimeText(event.FirstFiredAt)),
		fmt.Sprintf("   最近确认：%s", alertNotificationTimeText(event.LastFiredAt)),
	}
	if ratio := alertNotificationUserEmailIdleRatioText(event); ratio != "" {
		lines = append(lines, "   低利用状态占运行时长："+ratio)
	}
	return lines
}

func alertNotificationUserEmailReason(event AlertNotificationDigestEvent) string {
	labels := ensureJSONB(event.Labels)
	if strings.Contains(event.RuleKey, "idle") || strings.Contains(event.RuleName, "闲置") {
		windowSeconds := configFloat(labels, "window_seconds", 0)
		if windowSeconds > 0 {
			return fmt.Sprintf("近 %s 内资源使用持续偏低", formatDurationForDisplay(windowSeconds))
		}
		if event.ForSeconds > 0 {
			return fmt.Sprintf("资源使用持续偏低已超过 %s", formatDurationForDisplay(float64(event.ForSeconds)))
		}
		return "资源使用持续偏低"
	}
	value := strings.TrimSpace(event.ValueText)
	if value == "" && event.Value != 0 {
		value = fmt.Sprintf("%.2f%s", event.Value, event.Unit)
	}
	if value != "" {
		return "当前值 " + value
	}
	return "达到告警条件"
}

func alertNotificationUserEmailJobState(event AlertNotificationDigestEvent) string {
	for _, key := range []string{"state", "current_state", "job_state"} {
		if value := digestLabelText(event.Labels, key); value != "" {
			return value
		}
	}
	return "运行中"
}

func alertNotificationUserEmailIdleRatioText(event AlertNotificationDigestEvent) string {
	labels := ensureJSONB(event.Labels)
	ratio := configFloat(labels, "idle_ratio", -1)
	samples := configInt(labels, "samples", 0)
	windowSeconds := configFloat(labels, "window_seconds", 0)
	elapsedSeconds := configFloat(labels, "elapsed_seconds", 0)
	if ratio < 0 || samples <= 0 || windowSeconds <= 0 || elapsedSeconds <= 0 {
		snapshot, ok := loadAlertNotificationUserEmailIdleRatioSnapshot(event)
		if !ok {
			return ""
		}
		if ratio < 0 || samples <= 0 {
			ratio = snapshot.Ratio
			samples = snapshot.Samples
		}
		if windowSeconds <= 0 {
			windowSeconds = snapshot.WindowSeconds
		}
		if elapsedSeconds <= 0 {
			elapsedSeconds = snapshot.ElapsedSeconds
		}
	}
	if ratio < 0 || samples <= 0 || windowSeconds <= 0 || elapsedSeconds <= 0 {
		return ""
	}
	lowUsageSeconds := ratio * windowSeconds
	if lowUsageSeconds > elapsedSeconds {
		lowUsageSeconds = elapsedSeconds
	}
	return fmt.Sprintf("约 %.1f%%", lowUsageSeconds/elapsedSeconds*100)
}

type alertNotificationUserEmailIdleRatioSnapshotRow struct {
	Samples        int
	IdleSamples    int
	Ratio          float64
	ElapsedSeconds float64
}

type alertNotificationUserEmailIdleRatioSnapshot struct {
	Samples        int
	IdleSamples    int
	Ratio          float64
	WindowSeconds  float64
	ElapsedSeconds float64
}

func loadAlertNotificationUserEmailIdleRatioSnapshot(event AlertNotificationDigestEvent) (alertNotificationUserEmailIdleRatioSnapshot, bool) {
	if event.ClusterID == 0 || strings.TrimSpace(event.JobID) == "" {
		return alertNotificationUserEmailIdleRatioSnapshot{}, false
	}
	windowSeconds := 3600.0
	cutoff := time.Now().Add(-time.Duration(windowSeconds) * time.Second)
	row := alertNotificationUserEmailIdleRatioSnapshotRow{}
	err := database.DB.Table("job_currents AS c").
		Select(`COUNT(s.id) AS samples,
			COUNT(s.id) FILTER (WHERE lower(s.health) = 'idle') AS idle_samples,
			(COUNT(s.id) FILTER (WHERE lower(s.health) = 'idle')::float / NULLIF(COUNT(s.id), 0)) AS ratio,
			COALESCE(MAX(c.elapsed_seconds), 0) AS elapsed_seconds`).
		Joins("JOIN job_history_samples AS s ON s.cluster_id = c.cluster_id AND s.job_id = c.job_id").
		Where("c.cluster_id = ? AND c.job_id = ? AND s.observed_at >= ?", event.ClusterID, event.JobID, cutoff).
		Scan(&row).Error
	if err != nil || row.Samples <= 0 {
		return alertNotificationUserEmailIdleRatioSnapshot{}, false
	}
	return alertNotificationUserEmailIdleRatioSnapshot{
		Samples:        row.Samples,
		IdleSamples:    row.IdleSamples,
		Ratio:          row.Ratio,
		WindowSeconds:  windowSeconds,
		ElapsedSeconds: row.ElapsedSeconds,
	}, true
}

func alertNotificationDigestEventIDs(events []models.AlertEvent) []uint {
	ids := make([]uint, 0, len(events))
	for _, event := range events {
		ids = append(ids, event.ID)
	}
	return ids
}

func executeAlertNotificationDelivery(ctx context.Context, channel models.AlertNotificationChannel, delivery models.AlertNotificationDelivery, now time.Time) (AlertNotificationSendResult, error) {
	delivery = enrichAlertNotificationDelivery(channel, delivery)
	if err := database.DB.Create(&delivery).Error; err != nil {
		return AlertNotificationSendResult{}, err
	}
	responseStatus, responseBody, err := executeAlertNotification(ctx, channel, delivery)
	sentAt := now
	updates := map[string]any{
		"response_status": responseStatus,
		"response_body":   truncateNotificationText(responseBody, 4096),
		"sent_at":         &sentAt,
	}
	if err != nil {
		updates["status"] = "failed"
		updates["error"] = truncateNotificationText(err.Error(), 4096)
		_ = database.DB.Model(&models.AlertNotificationDelivery{}).Where("id = ?", delivery.ID).Updates(updates).Error
		_ = database.DB.Preload("Channel").Preload("Policy").Preload("AlertEvent").Preload("AlertRule").First(&delivery, delivery.ID).Error
		return AlertNotificationSendResult{
			Delivery:       alertNotificationDeliveryResponse(delivery),
			ResponseStatus: responseStatus,
			ResponseBody:   truncateNotificationText(responseBody, 4096),
			Error:          truncateNotificationText(err.Error(), 4096),
		}, err
	}
	updates["status"] = "success"
	if err := database.DB.Model(&models.AlertNotificationDelivery{}).Where("id = ?", delivery.ID).Updates(updates).Error; err != nil {
		return AlertNotificationSendResult{}, err
	}
	_ = database.DB.Preload("Channel").Preload("Policy").Preload("AlertEvent").Preload("AlertRule").First(&delivery, delivery.ID).Error
	return AlertNotificationSendResult{
		Delivery:       alertNotificationDeliveryResponse(delivery),
		ResponseStatus: responseStatus,
		ResponseBody:   truncateNotificationText(responseBody, 4096),
	}, nil
}

func enrichAlertNotificationDelivery(channel models.AlertNotificationChannel, delivery models.AlertNotificationDelivery) models.AlertNotificationDelivery {
	channelType := strings.ToLower(strings.TrimSpace(channel.Type))
	delivery.ChannelType = channelType
	if delivery.AlertCount <= 0 {
		delivery.AlertCount = alertNotificationPayloadAlertCount(delivery)
	}
	if strings.TrimSpace(delivery.Subject) == "" {
		delivery.Subject = alertNotificationPayloadSubject(channel, delivery.RequestPayload)
	}
	if strings.TrimSpace(delivery.ContentPreview) == "" {
		delivery.ContentPreview = truncateNotificationText(alertNotificationPayloadText(delivery.RequestPayload), 1000)
	}
	if strings.TrimSpace(delivery.RecipientType) == "" || strings.TrimSpace(delivery.RecipientKey) == "" || strings.TrimSpace(delivery.RecipientAddr) == "" {
		recipientType, recipientKey, recipientAddr := alertNotificationRecipientSummary(channel, delivery)
		if strings.TrimSpace(delivery.RecipientType) == "" {
			delivery.RecipientType = recipientType
		}
		if strings.TrimSpace(delivery.RecipientKey) == "" {
			delivery.RecipientKey = recipientKey
		}
		if strings.TrimSpace(delivery.RecipientAddr) == "" {
			delivery.RecipientAddr = recipientAddr
		}
	}
	return delivery
}

func alertNotificationPayloadAlertCount(delivery models.AlertNotificationDelivery) int {
	if delivery.NotifyAction == "digest_member" {
		return 1
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(delivery.RequestPayload), &payload); err != nil {
		return 1
	}
	if digest, ok := payload["digest"].(map[string]any); ok {
		count := intFromAny(digest["event_count"], 0)
		if count > 0 {
			return count
		}
		if events, ok := digest["events"].([]any); ok && len(events) > 0 {
			return len(events)
		}
	}
	if count := intFromAny(payload["event_count"], 0); count > 0 {
		return count
	}
	return 1
}

func alertNotificationPayloadSubject(channel models.AlertNotificationChannel, payload string) string {
	config := ensureJSONB(channel.Config)
	if subject := strings.TrimSpace(configString(config, "subject", "")); subject != "" {
		return truncateNotificationText(subject, 512)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(payload), &parsed); err != nil {
		return ""
	}
	for _, key := range []string{"subject", "title"} {
		if value := strings.TrimSpace(fmt.Sprint(parsed[key])); value != "" && value != "<nil>" {
			return truncateNotificationText(value, 512)
		}
	}
	if digest, ok := parsed["digest"].(map[string]any); ok {
		severity := strings.TrimSpace(fmt.Sprint(digest["severity"]))
		ruleName := strings.TrimSpace(fmt.Sprint(digest["rule_name"]))
		if ruleName != "" && ruleName != "<nil>" {
			if severity != "" && severity != "<nil>" {
				return truncateNotificationText("【"+severity+"】"+ruleName, 512)
			}
			return truncateNotificationText(ruleName, 512)
		}
	}
	return ""
}

func alertNotificationPayloadText(payload string) string {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(payload), &parsed); err != nil {
		return strings.TrimSpace(payload)
	}
	if content, ok := parsed["content"].(map[string]any); ok {
		if text := strings.TrimSpace(fmt.Sprint(content["text"])); text != "" && text != "<nil>" {
			return text
		}
	}
	for _, key := range []string{"text", "message", "content", "body"} {
		if value := strings.TrimSpace(fmt.Sprint(parsed[key])); value != "" && value != "<nil>" {
			return value
		}
	}
	if digest, ok := parsed["digest"].(map[string]any); ok {
		if events, ok := digest["events"].([]any); ok {
			lines := []string{}
			for _, raw := range events {
				event, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				jobID := strings.TrimSpace(fmt.Sprint(event["job_id"]))
				ruleName := strings.TrimSpace(fmt.Sprint(event["rule_name"]))
				message := strings.TrimSpace(fmt.Sprint(event["message"]))
				lines = append(lines, strings.TrimSpace(strings.Join([]string{jobID, ruleName, message}, " ")))
			}
			return strings.Join(lines, "\n")
		}
	}
	return strings.TrimSpace(payload)
}

func alertNotificationRecipientSummary(channel models.AlertNotificationChannel, delivery models.AlertNotificationDelivery) (string, string, string) {
	config := ensureJSONB(channel.Config)
	switch strings.ToLower(strings.TrimSpace(channel.Type)) {
	case "email":
		recipients := append(configStringListValue(config["to"]), configStringListValue(config["cc"])...)
		return "email", strings.Join(recipients, ","), maskNotificationAddresses(recipients)
	case "user_email":
		usernames, _ := userEmailNotificationUsernames(delivery, config)
		emails := make([]string, 0, len(usernames))
		severity := userEmailNotificationSeverity(delivery)
		for _, username := range usernames {
			if !userEmailNotificationPreferenceAllows(username, severity, config) {
				continue
			}
			mapping, ok, err := findEnabledUserEmailMapping(username)
			if err != nil || !ok || strings.TrimSpace(mapping.Email) == "" {
				continue
			}
			emails = append(emails, strings.TrimSpace(mapping.Email))
		}
		emails = uniqueNonEmptyStrings(emails)
		return "user", strings.Join(usernames, ","), maskNotificationAddresses(emails)
	case "platform":
		users, _ := resolvePlatformNotificationRecipients(channel, delivery)
		names := make([]string, 0, len(users))
		for _, user := range users {
			names = append(names, user.Username)
		}
		return "platform_user", strings.Join(names, ","), strings.Join(names, ",")
	case "webhook":
		url := configString(config, "url", "")
		return "webhook", channel.Key, maskWebhookURL(url)
	default:
		return strings.ToLower(strings.TrimSpace(channel.Type)), channel.Key, ""
	}
}

func maskNotificationAddresses(items []string) string {
	masked := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		masked = append(masked, maskNotificationAddress(item))
	}
	return strings.Join(masked, ",")
}

func maskNotificationAddress(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	at := strings.Index(value, "@")
	if at <= 1 {
		return value
	}
	name := value[:at]
	domain := value[at+1:]
	if len(name) <= 2 {
		return name[:1] + "***@" + domain
	}
	return name[:2] + "***@" + domain
}

func maskWebhookURL(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	idx := strings.LastIndex(value, "/")
	if idx < 0 || idx == len(value)-1 {
		if len(value) <= 12 {
			return "***"
		}
		return value[:8] + "***"
	}
	token := value[idx+1:]
	if len(token) <= 8 {
		return value[:idx+1] + "***"
	}
	return value[:idx+1] + token[:4] + "***" + token[len(token)-4:]
}

func executeAlertNotification(ctx context.Context, channel models.AlertNotificationChannel, delivery models.AlertNotificationDelivery) (int, string, error) {
	switch strings.ToLower(strings.TrimSpace(channel.Type)) {
	case "webhook":
		return executeWebhookAlertNotification(ctx, channel, delivery.RequestPayload)
	case "email":
		return executeEmailAlertNotification(ctx, channel, delivery.RequestPayload)
	case "user_email":
		return executeUserEmailAlertNotification(ctx, channel, delivery)
	case "platform":
		return executePlatformAlertNotification(ctx, channel, delivery)
	default:
		return 0, "", fmt.Errorf("unsupported alert notification channel type: %s", channel.Type)
	}
}

func executePlatformAlertNotification(ctx context.Context, channel models.AlertNotificationChannel, delivery models.AlertNotificationDelivery) (int, string, error) {
	select {
	case <-ctx.Done():
		return 0, "", ctx.Err()
	default:
	}
	recipients, err := resolvePlatformNotificationRecipients(channel, delivery)
	if err != nil {
		return 0, "", err
	}
	if len(recipients) == 0 {
		return 0, "", fmt.Errorf("no platform message recipients resolved")
	}
	title, content := platformNotificationTitleContent(delivery.RequestPayload)
	config := ensureJSONB(channel.Config)
	category := defaultString(configString(config, "category", ""), "alert")
	severity := configString(config, "severity", "")
	actionURL := platformNotificationActionURL(config, delivery)
	created := 0
	for _, recipient := range recipients {
		message, err := CreateUserMessage(UserMessageCreateInput{
			RecipientID:  recipient.ID,
			SourceType:   "alert",
			SourceID:     delivery.Fingerprint,
			SourceKey:    platformMessageSourceKey(delivery, recipient.ID),
			Category:     category,
			Severity:     defaultString(severity, alertDeliverySeverity(delivery)),
			Title:        title,
			Content:      content,
			ActionURL:    actionURL,
			Context:      platformMessageContext(delivery),
			DeliveryID:   &delivery.ID,
			AlertEventID: delivery.AlertEventID,
			AlertRuleID:  delivery.AlertRuleID,
		})
		if err != nil {
			return 0, "", err
		}
		if message.ID != 0 {
			created++
		}
	}
	return 200, fmt.Sprintf("platform messages delivered: %d", created), nil
}

func executeWebhookAlertNotification(ctx context.Context, channel models.AlertNotificationChannel, payload string) (int, string, error) {
	url := configString(channel.Config, "url", "")
	if url == "" {
		return 0, "", fmt.Errorf("webhook url is required")
	}
	method := strings.ToUpper(configString(channel.Config, "method", "POST"))
	timeout := time.Duration(configInt(channel.Config, "timeout_seconds", 5)) * time.Second
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, url, bytes.NewBufferString(payload))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", defaultString(configString(channel.Config, "content_type", ""), "application/json"))
	for key, value := range configStringMap(configObjectFromJSONB(channel.Config, "headers")) {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, string(body), fmt.Errorf("webhook returned status %d", resp.StatusCode)
	}
	if err := alertNotificationWebhookBusinessError(body); err != nil {
		return resp.StatusCode, string(body), err
	}
	return resp.StatusCode, string(body), nil
}

func alertNotificationWebhookBusinessError(body []byte) error {
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}
	for _, key := range []string{"code", "errcode"} {
		if raw, ok := parsed[key]; ok && notificationResponseCode(raw) != 0 {
			message := defaultString(strings.TrimSpace(fmt.Sprint(parsed["msg"])), strings.TrimSpace(fmt.Sprint(parsed["errmsg"])))
			if message == "" {
				message = "webhook business error"
			}
			return fmt.Errorf("%s=%v: %s", key, raw, message)
		}
	}
	return nil
}

func notificationResponseCode(raw any) int {
	switch typed := raw.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	case int64:
		return int(typed)
	case string:
		value, err := strconv.Atoi(strings.TrimSpace(typed))
		if err == nil {
			return value
		}
	}
	return 0
}

func stringSetFromAny(raw any) map[string]struct{} {
	result := map[string]struct{}{}
	switch typed := raw.(type) {
	case []any:
		for _, item := range typed {
			if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
				result[value] = struct{}{}
			}
		}
	case []string:
		for _, item := range typed {
			if value := strings.TrimSpace(item); value != "" {
				result[value] = struct{}{}
			}
		}
	case string:
		if value := strings.TrimSpace(typed); value != "" {
			result[value] = struct{}{}
		}
	}
	return result
}

func intFromAny(raw any, fallback int) int {
	switch typed := raw.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	default:
		return fallback
	}
}

func truncateNotificationText(value string, limit int) string {
	if limit <= 0 || len(value) <= limit {
		return value
	}
	return value[:limit]
}

func notificationUintPtr(value uint) *uint {
	if value == 0 {
		return nil
	}
	return &value
}

func notificationStringKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	return keys
}
