package api

import (
	"fmt"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

func upsertAlertEvent(rule models.AlertRule, clusterID uint, nodeID *uint, hostname string, fingerprint string, value float64, now time.Time) error {
	return upsertAlertEventWithMessage(rule, clusterID, nodeID, hostname, fingerprint, value, "", alertEventMessage(rule, value), nil, now)
}

func upsertAlertEventWithMessage(rule models.AlertRule, clusterID uint, nodeID *uint, hostname string, fingerprint string, value float64, valueText string, message string, labels models.JSONB, now time.Time) error {
	var event models.AlertEvent
	labels = ensureJSONB(labels)
	err := database.DB.Where("fingerprint = ?", fingerprint).First(&event).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return err
	}
	if err == gorm.ErrRecordNotFound {
		event = models.AlertEvent{
			AlertRuleID:  rule.ID,
			ClusterID:    clusterID,
			NodeID:       nodeID,
			Fingerprint:  fingerprint,
			Hostname:     hostname,
			MetricKey:    rule.Key,
			Title:        rule.Name,
			Severity:     defaultString(rule.Severity, "warning"),
			Status:       "firing",
			Labels:       labels,
			Value:        value,
			ValueText:    valueText,
			Unit:         rule.Unit,
			Message:      message,
			FirstFiredAt: now,
			LastFiredAt:  now,
		}
		if err := database.DB.Create(&event).Error; err != nil {
			return err
		}
		return appendAlertEventHistory(event, "firing", "", event.Status, "", now)
	}

	statusBefore := event.Status
	action := "firing_update"
	if event.Status == "resolved" {
		action = "refiring"
		event.FirstFiredAt = now
		event.ResolvedAt = nil
		event.AcknowledgedAt = nil
		event.AcknowledgedBy = ""
	}
	if event.Status != "acknowledged" {
		event.Status = "firing"
	}
	event.NodeID = nodeID
	event.Hostname = hostname
	event.Value = value
	event.ValueText = valueText
	event.Severity = defaultString(rule.Severity, "warning")
	event.Labels = labels
	event.Unit = rule.Unit
	event.Message = message
	event.LastFiredAt = now
	if err := database.DB.Save(&event).Error; err != nil {
		return err
	}
	if action == "firing_update" {
		return nil
	}
	return appendAlertEventHistory(event, action, statusBefore, event.Status, "", now)
}

func appendAlertEventHistory(event models.AlertEvent, action string, statusBefore string, statusAfter string, actor string, occurredAt time.Time) error {
	eventID := event.ID
	item := models.AlertEventHistory{
		AlertEventID: &eventID,
		AlertRuleID:  event.AlertRuleID,
		ClusterID:    event.ClusterID,
		NodeID:       event.NodeID,
		Fingerprint:  event.Fingerprint,
		Hostname:     event.Hostname,
		MetricKey:    event.MetricKey,
		Title:        event.Title,
		Severity:     event.Severity,
		Action:       action,
		StatusBefore: statusBefore,
		StatusAfter:  statusAfter,
		Labels:       ensureJSONB(event.Labels),
		Value:        event.Value,
		ValueText:    event.ValueText,
		Unit:         event.Unit,
		Message:      event.Message,
		Actor:        actor,
		OccurredAt:   occurredAt,
	}
	return database.DB.Create(&item).Error
}

func alertFingerprint(ruleID uint, clusterID uint, hostname string, key string) string {
	return fmt.Sprintf("%d:%d:%s:%s", ruleID, clusterID, hostname, key)
}

func alertEventMessage(rule models.AlertRule, value float64) string {
	return fmt.Sprintf("%s %s %.2f%s，当前 %.2f%s", rule.Name, rule.Operator, rule.Threshold, rule.Unit, value, rule.Unit)
}
