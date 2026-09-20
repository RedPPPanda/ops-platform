package jobs

import (
	"context"
	"fmt"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/models"
)

func evaluateSlurmOOMRiskAlerts(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	result, err := api.EvaluateSlurmOOMRiskAlerts(ctx, config)
	if err != nil {
		return taskRunResult{}, err
	}
	return taskRunResult{Message: fmt.Sprintf(
		"clusters=%d risk_jobs=%d eligible_jobs=%d sent=%d cooldown=%d retry=%d failed=%d invalid=%d query_failed=%d",
		result.Clusters,
		result.RiskJobs,
		result.EligibleJobs,
		result.Sent,
		result.CooldownSkipped,
		result.RetrySkipped,
		result.Failed,
		result.Invalid,
		result.QueryFailed,
	)}, nil
}
