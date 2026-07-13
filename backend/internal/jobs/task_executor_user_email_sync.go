package jobs

import (
	"context"
	"fmt"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/models"
)

func syncUserEmails(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	policy := taskSection(config, "policy")
	if !taskSectionBool(policy, "enabled", true) {
		return taskRunResult{Message: "user email sync disabled"}, nil
	}
	result, err := api.SyncUserEmailsNow(ctx)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{
		Message: fmt.Sprintf("total=%d created=%d updated=%d disabled=%d", result.TotalCount, result.CreatedCount, result.UpdatedCount, result.DisabledCount),
	}, nil
}
