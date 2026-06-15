package jobs

import (
	"context"
	"fmt"
	"time"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func maintainPlatformVariables(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	if err := ctx.Err(); err != nil {
		return taskRunResult{}, err
	}
	if err := api.SyncPlatformVariableConfigProjection(); err != nil {
		return taskRunResult{}, err
	}

	policy := taskSection(config, "policy")
	now := time.Now()
	batchSize := taskSectionInt(policy, "cleanup_batch_size", 5000)
	maxBatches := taskSectionInt(policy, "cleanup_max_batches", 5)
	maxDurationMS := taskSectionInt(policy, "cleanup_max_duration_ms", 10000)

	var sampleDeleted int64
	var disabledSampleDeleted int64
	var latestExpiredDeleted int64
	var latestDisabledDeleted int64
	var err error

	if taskSectionBool(policy, "cleanup_expired_samples", true) {
		sampleDeleted, err = cleanupExpiredPlatformVariableSamples(now, batchSize, maxBatches, maxDurationMS)
		if err != nil {
			return taskRunResult{}, err
		}
	}
	if taskSectionBool(policy, "cleanup_disabled_samples", false) {
		disabledSampleDeleted, err = cleanupPlatformVariableSamplesForHistoryDisabled(batchSize, maxBatches, maxDurationMS)
		if err != nil {
			return taskRunResult{}, err
		}
	}
	if taskSectionBool(policy, "cleanup_expired_latest", true) {
		latestExpiredDeleted, err = cleanupExpiredPlatformVariableLatestSamples(now, batchSize)
		if err != nil {
			return taskRunResult{}, err
		}
	}
	if taskSectionBool(policy, "cleanup_disabled_latest", true) {
		latestDisabledDeleted, err = cleanupPlatformVariableLatestForDisabledVariablesFromDB()
		if err != nil {
			return taskRunResult{}, err
		}
	}

	return taskRunResult{
		Message: fmt.Sprintf("cleaned samples=%d disabled_samples=%d latest_expired=%d latest_disabled=%d", sampleDeleted, disabledSampleDeleted, latestExpiredDeleted, latestDisabledDeleted),
	}, nil
}

func cleanupExpiredPlatformVariableLatestSamples(now time.Time, batchSize int) (int64, error) {
	if batchSize <= 0 {
		batchSize = 5000
	}
	if batchSize > 100000 {
		batchSize = 100000
	}
	result := database.DB.Exec(
		`WITH expired AS (
			SELECT id
			FROM platform_variable_latest_samples
			WHERE expires_at IS NOT NULL AND expires_at < ?
			ORDER BY expires_at ASC, id ASC
			LIMIT ?
		)
		DELETE FROM platform_variable_latest_samples AS sample
		USING expired
		WHERE sample.id = expired.id`,
		now,
		batchSize,
	)
	return result.RowsAffected, result.Error
}

func cleanupPlatformVariableLatestForDisabledVariablesFromDB() (int64, error) {
	var variables []models.PlatformVariable
	if err := database.DB.
		Where("enabled = ?", false).
		Find(&variables).Error; err != nil {
		return 0, err
	}
	ids := make([]uint, 0)
	for _, variable := range variables {
		if variable.ID > 0 {
			ids = append(ids, variable.ID)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	result := database.DB.Where("variable_id IN ?", ids).Delete(&models.PlatformVariableLatestSample{})
	return result.RowsAffected, result.Error
}

func cleanupPlatformVariableSamplesForHistoryDisabled(batchSize int, maxBatches int, maxDurationMS int) (int64, error) {
	if batchSize <= 0 {
		batchSize = 5000
	}
	if batchSize > 100000 {
		batchSize = 100000
	}
	if maxBatches <= 0 {
		maxBatches = 1
	}
	if maxBatches > 50 {
		maxBatches = 50
	}
	var deadline time.Time
	if maxDurationMS > 0 {
		deadline = time.Now().Add(time.Duration(maxDurationMS) * time.Millisecond)
	}
	var deleted int64
	for batch := 0; batch < maxBatches; batch++ {
		if !deadline.IsZero() && time.Now().After(deadline) {
			break
		}
		result := database.DB.Exec(
			`WITH disabled_variables AS (
				SELECT id
				FROM platform_variables
				WHERE COALESCE((config->'sample_policy'->>'cache_only')::boolean, false) = true
				   OR COALESCE((config->'sample_policy'->>'history_enabled')::boolean, false) = false
			),
			disabled_samples AS (
				SELECT sample.id
				FROM platform_variable_samples AS sample
				WHERE sample.variable_id IN (SELECT id FROM disabled_variables)
				LIMIT ?
			)
			DELETE FROM platform_variable_samples AS sample
			USING disabled_samples
			WHERE sample.id = disabled_samples.id`,
			batchSize,
		)
		if result.Error != nil {
			return deleted, result.Error
		}
		deleted += result.RowsAffected
		if result.RowsAffected < int64(batchSize) {
			break
		}
	}
	return deleted, nil
}
