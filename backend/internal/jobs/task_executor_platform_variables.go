package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm/clause"
	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"
)

func samplePlatformVariables(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	policyConfig := taskSection(config, "policy")
	sourceConfig := taskSection(config, "source")
	queryConfig := taskSection(config, "query")
	sinkConfig := taskSection(config, "sink")
	if err := api.SyncDataSourceConfigProjection(); err != nil {
		return taskRunResult{}, err
	}
	var dataSourceCount int64
	if err := database.DB.Model(&models.DataSource{}).Where("definition_source = ? AND type = ?", "config_file", "prometheus").Count(&dataSourceCount).Error; err != nil {
		return taskRunResult{}, err
	}
	if dataSourceCount == 0 {
		return taskRunResult{}, fmt.Errorf("no prometheus data sources configured for platform variable sampling")
	}
	if err := api.SyncPlatformVariableConfigProjection(); err != nil {
		return taskRunResult{}, err
	}
	var variables []models.PlatformVariable
	query := database.DB.Model(&models.PlatformVariable{}).Where("platform_variables.definition_source = ? AND platform_variables.enabled = ?", "config_file", true).Order("platform_variables.priority ASC, platform_variables.id ASC")
	if keys := taskSectionStringSet(sourceConfig, "data_source_keys"); len(keys) > 0 {
		query = query.Joins("JOIN data_sources ON data_sources.id = platform_variables.data_source_id").
			Where("data_sources.definition_source = ? AND data_sources.definition_key IN ?", "config_file", mapStringKeys(keys))
	}
	if keys := taskSectionStringSet(queryConfig, "variable_keys"); len(keys) > 0 {
		query = query.Where("platform_variables.key IN ?", mapStringKeys(keys))
	}
	if err := query.Find(&variables).Error; err != nil {
		return taskRunResult{}, err
	}
	variables = filterPlatformVariablesForSampling(variables, queryConfig)
	if len(variables) == 0 {
		return taskRunResult{Message: "no enabled platform variables matched"}, nil
	}

	var clusters []models.Cluster
	clusterQuery := database.DB.Order("id ASC")
	if codes := taskSectionStringSet(sourceConfig, "cluster_codes"); len(codes) > 0 {
		clusterQuery = clusterQuery.Where("code IN ?", mapStringKeys(codes))
	}
	if err := clusterQuery.Find(&clusters).Error; err != nil {
		return taskRunResult{}, err
	}

	maxSamples := taskSectionInt(policyConfig, "max_samples_per_variable", 1000)
	if maxSamples <= 0 {
		maxSamples = 1000
	}
	if maxSamples > 5000 {
		maxSamples = 5000
	}
	respectRefresh := taskSectionBool(policyConfig, "respect_variable_refresh", true)
	now := time.Now()
	var sampledVariables int
	var insertedSamples int
	var skippedVariables int
	var errorsCount int

	latestObservedAt, err := latestPlatformVariableObservedAt(variables, now)
	if err != nil {
		return taskRunResult{}, err
	}
	dueVariables := make([]models.PlatformVariable, 0, len(variables))
	for _, variable := range variables {
		if respectRefresh && !platformVariableDue(variable, now, latestObservedAt) {
			skippedVariables++
			continue
		}
		dueVariables = append(dueVariables, variable)
	}
	targetClusters := clusters
	if len(targetClusters) == 0 {
		targetClusters = []models.Cluster{{}}
	}
	for _, cluster := range targetClusters {
		var clusterID *uint
		if cluster.ID > 0 {
			id := cluster.ID
			clusterID = &id
		}
		clusterVariables := platformVariablesForCluster(dueVariables, clusterID)
		if len(clusterVariables) == 0 {
			continue
		}
		rawVariables, transformVariables := splitTransformVariables(clusterVariables)
		for _, batch := range [][]models.PlatformVariable{rawVariables, transformVariables} {
			if len(batch) == 0 {
				continue
			}
			samples, err := api.CollectPlatformVariablesSamples(ctx, batch, clusterID, maxSamples)
			if err != nil {
				errorsCount++
			}
			if len(samples) == 0 {
				continue
			}
			if err := database.DB.CreateInBatches(samples, 500).Error; err != nil {
				errorsCount++
				continue
			}
			if err := upsertPlatformVariableLatestSamples(samples); err != nil {
				errorsCount++
				continue
			}
			insertedSamples += len(samples)
			sampledVariables += countUniqueSampledVariables(samples)
		}
	}

	var deleted int64
	if taskSectionBool(sinkConfig, "cleanup_expired_samples", taskSectionBool(policyConfig, "cleanup_expired_samples", true)) {
		batchSize := taskSectionInt(sinkConfig, "cleanup_batch_size", taskSectionInt(policyConfig, "cleanup_batch_size", 5000))
		if batchSize <= 0 {
			batchSize = 5000
		}
		maxBatches := taskSectionInt(sinkConfig, "cleanup_max_batches", taskSectionInt(policyConfig, "cleanup_max_batches", 1))
		maxDurationMS := taskSectionInt(sinkConfig, "cleanup_max_duration_ms", taskSectionInt(policyConfig, "cleanup_max_duration_ms", 0))
		deleted, err = cleanupExpiredPlatformVariableSamples(now, batchSize, maxBatches, maxDurationMS)
		if err != nil {
			return taskRunResult{}, err
		}
	}

	message := fmt.Sprintf("sampled variables=%d, samples=%d, skipped=%d, errors=%d, cleaned=%d", sampledVariables, insertedSamples, skippedVariables, errorsCount, deleted)
	if errorsCount > 0 && insertedSamples == 0 {
		return taskRunResult{Message: message}, errors.New(message)
	}
	return taskRunResult{Message: message}, nil
}

func upsertPlatformVariableLatestSamples(samples []models.PlatformVariableSample) error {
	if len(samples) == 0 {
		return nil
	}
	latest := map[string]models.PlatformVariableLatestSample{}
	for _, sample := range samples {
		item := platformVariableLatestSampleFromSample(sample)
		key := fmt.Sprintf("%d:%s", item.VariableID, item.IdentityKey)
		existing, ok := latest[key]
		if !ok || item.ObservedAt.After(existing.ObservedAt) || (item.ObservedAt.Equal(existing.ObservedAt) && item.SampleID > existing.SampleID) {
			latest[key] = item
		}
	}
	items := make([]models.PlatformVariableLatestSample, 0, len(latest))
	for _, item := range latest {
		items = append(items, item)
	}
	return database.DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "variable_id"},
			{Name: "identity_key"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"sample_id",
			"cluster_id",
			"node_id",
			"subject_type",
			"subject_key",
			"labels",
			"value_number",
			"value_string",
			"value_bool",
			"status",
			"observed_at",
			"expires_at",
			"updated_at",
		}),
		Where: clause.Where{Exprs: []clause.Expression{
			clause.Expr{SQL: "platform_variable_latest_samples.observed_at <= excluded.observed_at"},
		}},
	}).CreateInBatches(items, 500).Error
}

func platformVariableLatestSampleFromSample(sample models.PlatformVariableSample) models.PlatformVariableLatestSample {
	return models.PlatformVariableLatestSample{
		SampleID:    sample.ID,
		VariableID:  sample.VariableID,
		IdentityKey: platformVariableLatestSampleIdentity(sample),
		ClusterID:   sample.ClusterID,
		NodeID:      sample.NodeID,
		SubjectType: sample.SubjectType,
		SubjectKey:  sample.SubjectKey,
		Labels:      sample.Labels,
		ValueNumber: sample.ValueNumber,
		ValueString: sample.ValueString,
		ValueBool:   sample.ValueBool,
		Status:      sample.Status,
		ObservedAt:  sample.ObservedAt,
		ExpiresAt:   sample.ExpiresAt,
	}
}

func platformVariableLatestSampleIdentity(sample models.PlatformVariableSample) string {
	parts := []string{
		platformVariableSampleUintIdentity(sample.ClusterID),
		platformVariableSampleUintIdentity(sample.NodeID),
		strings.TrimSpace(sample.SubjectType),
		strings.TrimSpace(sample.SubjectKey),
	}
	return strings.Join(parts, ":")
}

func platformVariableSampleUintIdentity(value *uint) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(*value)
}

func cleanupExpiredPlatformVariableSamples(now time.Time, batchSize int, maxBatches int, maxDurationMS int) (int64, error) {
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
			`WITH expired AS (
				SELECT id
				FROM platform_variable_samples
				WHERE expires_at IS NOT NULL AND expires_at < ?
				ORDER BY expires_at ASC, id ASC
				LIMIT ?
			)
			DELETE FROM platform_variable_samples AS sample
			USING expired
			WHERE sample.id = expired.id`,
			now,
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
