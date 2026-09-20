package jobs

import (
	"context"
	"fmt"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/models"
)

func evaluateStorageQuotaAlerts(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	result, err := api.EvaluateStorageQuotaAlerts(ctx, config)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{Message: fmt.Sprintf(
		"evaluated=%d sent=%d cooldown=%d active=%d missing_or_failed=%d stale_or_invalid=%d",
		result.Evaluated,
		result.Sent,
		result.CooldownSkipped,
		result.ActiveSkipped,
		result.MissingOrFailed,
		result.StaleOrInvalid,
	)}, nil
}
