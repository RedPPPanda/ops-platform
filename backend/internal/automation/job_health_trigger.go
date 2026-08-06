package automation

import (
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

const jobHealthCursorKey = "job_resource_alert_events"

func (executor *Executor) TriggerJobHealthEvents(limit int) (int, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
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
		for _, workflow := range workflows {
			matched, matchErr := executor.workflowMatchesJobHealth(workflow, event)
			if matchErr != nil {
				return started, matchErr
			}
			if !matched {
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
