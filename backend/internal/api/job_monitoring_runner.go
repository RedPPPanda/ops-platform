package api

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

type jobMonitoringBackend struct {
	repository *jobmonitoring.Repository
	prometheus jobmonitoring.PrometheusClient
}

func NewJobMonitoringRunner() jobmonitoring.Runner {
	return jobmonitoring.NewService(jobMonitoringBackend{
		repository: jobmonitoring.NewRepository(database.DB),
		prometheus: jobMonitoringPrometheusClient{},
	})
}

func (jobMonitoringBackend) SyncProjections(includeMetricBindings bool) error {
	if err := SyncDataSourceConfigProjection(); err != nil {
		return err
	}
	if includeMetricBindings {
		return syncMetricTemplateBindingConfigProjection()
	}
	return nil
}

func (jobMonitoringBackend) Clusters(codes []string) ([]models.Cluster, error) {
	query := database.DB.Order("id ASC")
	if len(codes) > 0 {
		query = query.Where("code IN ?", codes)
	}
	var clusters []models.Cluster
	if err := query.Find(&clusters).Error; err != nil {
		return nil, err
	}
	return clusters, nil
}

func (backend jobMonitoringBackend) ArchiveCluster(ctx context.Context, cluster models.Cluster, taskConfig models.JSONB, maxJobs int, allowedSources map[string]struct{}) (jobmonitoring.ArchiveResult, error) {
	result := jobmonitoring.ArchiveResult{}
	dataSource, dsConfig, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil {
		return result, err
	}
	if !ok || !jobMonitoringSourceAllowed(dataSource.DefinitionKey, allowedSources) {
		result.Skipped++
		return result, nil
	}
	templateConfig, status := jobMonitoringTemplateConfig(cluster)
	if !status.Configured {
		result.Skipped++
		return result, nil
	}
	policy := configObjectFromJSONB(taskConfig, "policy")
	jobConfig := parseJobMetricConfig(dsConfig, templateConfig)
	response := JobMonitoringResponse{Records: []JobMonitoringRecord{}, TopResults: map[string][]JobMonitoringRecord{}, SummaryValues: models.JSONB{}}
	request := (&http.Request{}).WithContext(ctx)
	ginCtx := &gin.Context{Request: request}
	startedAt := time.Now()
	if err := fillJobMonitoringResponse(ginCtx, dataSource, cluster, jobConfig, "", "", "", "", configuredJobMonitoringDefaultSort(jobConfig), "desc", 1, maxJobs, &response); err != nil {
		return result, err
	}
	result.QueryDurationMS = time.Since(startedAt).Milliseconds()
	startedAt = time.Now()
	archived, err := archiveJobMonitoringItems(backend.repository, cluster, jobConfig, response.Items, policy)
	if err != nil {
		return result, err
	}
	result.ArchiveDurationMS = time.Since(startedAt).Milliseconds()
	result.Clusters = 1
	result.Jobs = archived.Jobs
	result.Events = archived.Events
	result.Histories = archived.Histories
	result.Samples = archived.Samples
	result.NodeSamples = archived.NodeSamples
	result.SkippedSamples = archived.SkippedSamples
	result.SkippedNodeSamples = archived.SkippedNodeSamples
	if configBool(policy, "archive_history", true) && configBool(policy, "archive_accounting", true) {
		startedAt = time.Now()
		histories, err := archiveAccountingJobHistories(backend.repository, backend.prometheus, ctx, dataSource, cluster, configObjectFromJSONB(taskConfig, "accounting"))
		if err != nil {
			return result, err
		}
		result.AccountingDurationMS = time.Since(startedAt).Milliseconds()
		result.Histories += histories
	}
	if configBool(policy, "run_backfill_inline", false) {
		backfilled, err := backfillJobHistorySamples(backend.repository, backend.prometheus, ctx, dataSource, cluster, configObjectFromJSONB(taskConfig, "backfill"))
		if err != nil {
			return result, err
		}
		result.BackfilledJobs = backfilled.Jobs
		result.BackfilledSamples = backfilled.Samples
		result.BackfilledNodeSamples = backfilled.NodeSamples
		result.BackfillErrors = backfilled.Errors
	}
	return result, nil
}

func (backend jobMonitoringBackend) BackfillCluster(ctx context.Context, cluster models.Cluster, config models.JSONB, allowedSources map[string]struct{}) (jobmonitoring.ArchiveResult, error) {
	result := jobmonitoring.ArchiveResult{}
	dataSource, _, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil {
		return result, err
	}
	if !ok || !jobMonitoringSourceAllowed(dataSource.DefinitionKey, allowedSources) {
		result.Skipped++
		return result, nil
	}
	backfilled, err := backfillJobHistorySamples(backend.repository, backend.prometheus, ctx, dataSource, cluster, config)
	if err != nil {
		return result, err
	}
	missingCurrent, err := backfillMissingRunningJobCurrents(backend.repository, backend.prometheus, ctx, dataSource, cluster, config)
	if err != nil {
		return result, err
	}
	result.Clusters = 1
	result.BackfilledJobs = backfilled.Jobs
	result.BackfilledSamples = backfilled.Samples
	result.BackfilledNodeSamples = backfilled.NodeSamples
	result.BackfillErrors = backfilled.Errors
	result.MissingCurrentJobs = missingCurrent.Jobs
	result.MissingCurrentSkipped = missingCurrent.Skipped
	result.MissingCurrentErrors = missingCurrent.Errors
	return result, nil
}

func (backend jobMonitoringBackend) ArchiveAccountingCluster(ctx context.Context, cluster models.Cluster, config models.JSONB, allowedSources map[string]struct{}) (jobmonitoring.ArchiveResult, error) {
	result := jobmonitoring.ArchiveResult{}
	dataSource, _, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil {
		return result, err
	}
	if !ok || !jobMonitoringSourceAllowed(dataSource.DefinitionKey, allowedSources) {
		result.Skipped++
		return result, nil
	}
	startedAt := time.Now()
	histories, err := archiveAccountingJobHistories(backend.repository, backend.prometheus, ctx, dataSource, cluster, config)
	if err != nil {
		return result, err
	}
	result.Clusters = 1
	result.Histories = histories
	result.AccountingDurationMS = time.Since(startedAt).Milliseconds()
	return result, nil
}

func (backend jobMonitoringBackend) CleanupArchive(config models.JSONB) (int64, error) {
	return backend.repository.Cleanup(jobmonitoring.ParseCleanupPolicy(config), time.Now())
}

func jobMonitoringSourceAllowed(key string, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	_, ok := allowed[key]
	return ok
}
