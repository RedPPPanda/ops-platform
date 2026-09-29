package automation

import (
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/models"

	"errors"

	"gorm.io/gorm"
)

const jobHealthCursorKey = "job_resource_alert_events"

func (executor *Executor) TriggerJobHealthEvents(limit int) (int, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	// Check the durable cutover owner before reading or advancing the legacy
	// trigger cursor.  During Extension State ownership the legacy entry point
	// must be a true no-op: even moving its cursor would make rollback/replay
	// semantics depend on an invocation that was explicitly rejected.
	ownedByCutover, ownershipErr := executor.jobHealthOwnedByCutover()
	if ownershipErr != nil {
		return 0, ownershipErr
	}
	if ownedByCutover {
		// A fenced legacy tick is an intentional no-op, not a task failure. The
		// scheduler/worker must not emit an error or advance any legacy cursor
		// while the Extension owner is active.
		return 0, nil
	}
	cursor, err := executor.repository.AlertTriggerCursor(jobHealthCursorKey)
	if err != nil {
		return 0, err
	}
	events, err := executor.repository.AlertEventHistoriesAfter(cursor.LastID, limit)
	if err != nil {
		return 0, err
	}
	if len(events) == 0 {
		return 0, nil
	}
	workflows, err := executor.repository.ListEnabledWorkflows()
	if err != nil {
		return 0, err
	}
	started := 0
	for _, event := range events {
		if jobHealthEventOwnedByExtension(event) {
			cursor.LastID = event.ID
			continue
		}
		for _, workflow := range workflows {
			matched, matchErr := executor.workflowMatchesJobHealth(workflow, event)
			if matchErr != nil {
				return started, matchErr
			}
			if !matched {
				continue
			}
			cooling, cooldownErr := executor.jobHealthWorkflowCooling(workflow, event)
			if cooldownErr != nil {
				return started, cooldownErr
			}
			if cooling {
				continue
			}
			detail, duplicate, startErr := executor.Start(workflow.ID, "alert_event", fmt.Sprintf("alert-event:%d:%d", workflow.ID, event.ID), jobHealthTriggerInput(event))
			if startErr != nil {
				return started, startErr
			}
			if !duplicate && detail != nil {
				started++
			}
		}
		cursor.LastID = event.ID
	}
	return started, executor.repository.SaveTriggerCursor(cursor)
}

func jobHealthEventOwnedByExtension(event models.AlertEventHistory) bool {
	selector := event.AlertRule.Selector
	owner := strings.ToLower(strings.TrimSpace(fmt.Sprint(selector["notification_owner"])))
	return owner == "extension" || owner == "provider"
}

// jobHealthOwnedByCutover is the durable counterpart to the historical
// AlertRule selector check. The selector remains useful for old events, but a
// cutover must not rely on a mutable rule definition to prevent the legacy
// workflow from starting while the Extension State owner is active.
func (executor *Executor) jobHealthOwnedByCutover() (bool, error) {
	if executor == nil || executor.repository == nil || executor.repository.db == nil {
		return false, nil
	}
	var control models.ExtensionCutover
	err := executor.repository.db.Where("extension_key = ?", "job-health-alert").First(&control).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if control.StateOwner != "extension" {
		return false, nil
	}
	return true, nil
}

// jobHealthWorkflowCooling stops a notification workflow before any job lookup,
// email resolution, chart rendering, or SMTP work when its configured cooldown
// still has a successful delivery.
func (executor *Executor) jobHealthWorkflowCooling(workflow models.AutomationWorkflow, event models.AlertEventHistory) (bool, error) {
	version, err := executor.repository.FindVersion(workflow.ID, workflow.PublishedVersion)
	if err != nil || version == nil {
		return false, err
	}
	definition, err := DecodeDefinition(version.Definition)
	if err != nil {
		return false, err
	}
	for _, node := range definition.Nodes {
		if node.Type != "send_notification" || !configBoolValue(node.Config, "cooldown_preflight") {
			continue
		}
		interval := notificationRepeatIntervalSeconds(node)
		if interval <= 0 {
			continue
		}
		// The published production workflow historically renders its
		// deduplication key from load_job.cluster.code.  Recreate that small
		// portion of context here so the preflight query uses precisely the
		// same fingerprint as the eventual send_notification node.
		var cluster models.Cluster
		if err := executor.repository.db.Select("code").First(&cluster, event.ClusterID).Error; err != nil {
			return false, err
		}
		fingerprint, err := jobHealthCooldownFingerprint(workflow.ID, event, node, cluster.Code)
		if err != nil {
			return false, err
		}
		var cooldown models.AutomationNotificationCooldown
		err = executor.repository.db.Where("cooldown_key = ? AND expires_at > ?", fingerprint, executor.now()).First(&cooldown).Error
		if err == nil {
			return true, nil
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return false, err
		}
		var count int64
		if err := executor.repository.db.Model(&models.AlertNotificationDelivery{}).
			Where("fingerprint = ? AND status = ? AND COALESCE(sent_at, created_at) >= ?", fingerprint, "success", executor.now().Add(-time.Duration(interval)*time.Second)).
			Count(&count).Error; err != nil {
			return false, err
		}
		if count > 0 {
			return true, nil
		}
		// During the one-time upgrade, seed the new business-key cooldown from
		// an old successful delivery. This path never sends a notification.
		if notificationCooldownKeyTemplate(node.Config) != "" {
			legacyNode := node
			legacyNode.Config = cloneJSONB(node.Config)
			delete(legacyNode.Config, "cooldown_key")
			legacyFingerprint, legacyErr := jobHealthCooldownFingerprint(workflow.ID, event, legacyNode, cluster.Code)
			if legacyErr != nil {
				return false, legacyErr
			}
			var delivery models.AlertNotificationDelivery
			err = executor.repository.db.Where("fingerprint = ? AND status = ? AND COALESCE(sent_at, created_at) >= ?", legacyFingerprint, "success", executor.now().Add(-time.Duration(interval)*time.Second)).Order("COALESCE(sent_at, created_at) DESC").First(&delivery).Error
			if err == nil {
				sentAt := delivery.CreatedAt
				if delivery.SentAt != nil {
					sentAt = *delivery.SentAt
				}
				cooldown := models.AutomationNotificationCooldown{CooldownKey: fingerprint, ExpiresAt: sentAt.Add(time.Duration(interval) * time.Second), SourceDeliveryID: &delivery.ID}
				if err := executor.repository.db.Where("cooldown_key = ?", fingerprint).Assign(cooldown).FirstOrCreate(&cooldown).Error; err != nil {
					return false, err
				}
				return true, nil
			}
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return false, err
			}
		}
	}
	return false, nil
}

func jobHealthCooldownFingerprint(workflowID uint, event models.AlertEventHistory, node Node, clusterCode string) (string, error) {
	jobID := strings.TrimSpace(fmt.Sprint(event.Labels["job_id"]))
	if jobID == "" || jobID == "<nil>" {
		jobID = strings.TrimSpace(event.Hostname)
	}
	run := &models.AutomationWorkflowRun{
		WorkflowID: workflowID,
		Context: models.JSONB{
			"trigger": jobHealthTriggerInput(event),
			"load_job": models.JSONB{
				"cluster": models.JSONB{"code": strings.TrimSpace(clusterCode)},
				"job":     models.JSONB{"job_id": jobID},
			},
		},
	}
	return notificationIdempotencyKey(run, node)
}

func (executor *Executor) workflowMatchesJobHealth(workflow models.AutomationWorkflow, event models.AlertEventHistory) (bool, error) {
	version, err := executor.repository.FindVersion(workflow.ID, workflow.PublishedVersion)
	if err != nil || version == nil {
		return false, err
	}
	definition, err := DecodeDefinition(version.Definition)
	if err != nil {
		return false, err
	}
	entry, err := entryNode(definition)
	if err != nil || entry.Type != "job_health_trigger" {
		return false, err
	}
	ruleKey := strings.TrimSpace(event.AlertRule.DefinitionKey)
	if ruleKey == "" {
		ruleKey = strings.TrimSpace(event.AlertRule.Key)
	}
	for _, configured := range configStringSlice(entry.Config, "alert_rule_keys") {
		if configured == ruleKey {
			return true, nil
		}
	}
	return false, nil
}

func jobHealthCondition(health string) string {
	switch strings.ToLower(strings.TrimSpace(health)) {
	case "idle":
		return "idle"
	case "overloaded", "overrun":
		return "overrun"
	case "gpu_low", "unhealthy":
		return "unhealthy"
	default:
		return ""
	}
}

func jobHealthTriggerInput(event models.AlertEventHistory) models.JSONB {
	jobID := strings.TrimSpace(fmt.Sprint(event.Labels["job_id"]))
	if jobID == "" || jobID == "<nil>" {
		jobID = strings.TrimSpace(event.Hostname)
	}
	ruleKey := strings.TrimSpace(event.AlertRule.DefinitionKey)
	if ruleKey == "" {
		ruleKey = strings.TrimSpace(event.AlertRule.Key)
	}
	input := models.JSONB{
		"event_id": event.ID, "event_type": "alert_firing", "job_id": jobID,
		"cluster_id": event.ClusterID, "alert_rule_key": ruleKey,
		"message": event.Message, "labels": event.Labels, "observed_at": event.OccurredAt.Format(time.RFC3339Nano),
	}
	if event.AlertEventID != nil && *event.AlertEventID > 0 {
		input["alert_event_id"] = *event.AlertEventID
	}
	return input
}

func configStringSlice(config models.JSONB, key string) []string {
	if values, ok := config[key].([]string); ok {
		return values
	}
	raw, ok := config[key].([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(raw))
	for _, value := range raw {
		if text := strings.TrimSpace(fmt.Sprint(value)); text != "" {
			result = append(result, text)
		}
	}
	return result
}
