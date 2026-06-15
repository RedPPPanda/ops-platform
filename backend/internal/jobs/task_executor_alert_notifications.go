package jobs

import (
	"context"
	"fmt"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/models"
)

func dispatchAlertNotifications(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	query := taskSection(config, "query")
	policy := taskSection(config, "policy")
	if !taskSectionBool(policy, "enabled", true) {
		return taskRunResult{Message: "alert notification dispatch disabled"}, nil
	}
	result, err := api.DispatchAlertNotificationsNow(ctx, api.AlertNotificationDispatchOptions{
		PolicyKeys:  taskSectionStringSet(query, "policy_keys"),
		ChannelKeys: taskSectionStringSet(query, "channel_keys"),
		Status:      taskSectionStringSet(query, "statuses"),
		Limit:       taskSectionInt(policy, "limit", 200),
	})
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{
		Message: fmt.Sprintf("events=%d matched=%d sent=%d skipped=%d failed=%d configured=%d", result.Events, result.Matched, result.Sent, result.Skipped, result.Failed, result.Configured),
	}, nil
}
