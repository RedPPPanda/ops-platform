package api

import (
	"context"
	"fmt"
	"time"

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

func (backend jobMonitoringBackend) Clusters(codes []string) ([]models.Cluster, error) {
	return backend.repository.FindClusters(codes)
}

func (backend jobMonitoringBackend) ArchiveCluster(ctx context.Context, cluster models.Cluster, taskConfig models.JSONB, maxJobs int, allowedSources map[string]struct{}) (jobmonitoring.ArchiveResult, error) {
	result := jobmonitoring.ArchiveResult{}
	monitoringContext, err := loadJobMonitoringContextWithRepository(backend.repository, cluster.ID, true)
	if err != nil {
		return result, err
	}
	if !monitoringContext.DataSourceFound || !jobMonitoringSourceAllowed(monitoringContext.DataSource.DefinitionKey, allowedSources) {
		result.Skipped++
		return result, nil
	}
	if !monitoringContext.TemplateStatus.Configured {
		result.Skipped++
		return result, nil
	}
	cluster = monitoringContext.Cluster
	dataSource := monitoringContext.DataSource
	policy := configObjectFromJSONB(taskConfig, "policy")
	jobConfig := parseJobMetricConfig(monitoringContext.DataSourceConfig, monitoringContext.TemplateConfig)
	response := JobMonitoringResponse{Records: []JobMonitoringRecord{}, TopResults: map[string][]JobMonitoringRecord{}, SummaryValues: models.JSONB{}}
	startedAt := time.Now()
	req := jobMonitoringRequest{SortBy: configuredJobMonitoringDefaultSort(jobConfig), SortOrder: "desc", Page: 1, PageSize: maxJobs}
	queryClient := backend.prometheus
	evaluationTime := time.Now()
	if _, isDefaultClient := backend.prometheus.(jobMonitoringPrometheusClient); isDefaultClient {
		if taskTime, ok := jobmonitoring.EvaluationTime(ctx); ok {
			evaluationTime = taskTime
		}
		queryClient = newFixedTimeJobMonitoringPrometheusClient(evaluationTime)
	}
	if err := validateJobMonitoringArchiveSource(ctx, queryClient, dataSource, cluster.Code, evaluationTime); err != nil {
		return result, err
	}
	if err := fillJobMonitoringResponse(ctx, backend.repository, queryClient, dataSource, cluster, jobConfig, req, &response); err != nil {
		return result, err
	}
	if response.Total > maxJobs {
		return result, fmt.Errorf("cluster %s has %d active jobs, exceeding complete archive limit %d", cluster.Code, response.Total, maxJobs)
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
	monitoringContext, err := loadJobMonitoringContextWithRepository(backend.repository, cluster.ID, false)
	if err != nil {
		return result, err
	}
	if !monitoringContext.DataSourceFound || !jobMonitoringSourceAllowed(monitoringContext.DataSource.DefinitionKey, allowedSources) {
		result.Skipped++
		return result, nil
	}
	cluster = monitoringContext.Cluster
	dataSource := monitoringContext.DataSource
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
	monitoringContext, err := loadJobMonitoringContextWithRepository(backend.repository, cluster.ID, false)
	if err != nil {
		return result, err
	}
	if !monitoringContext.DataSourceFound || !jobMonitoringSourceAllowed(monitoringContext.DataSource.DefinitionKey, allowedSources) {
		result.Skipped++
		return result, nil
	}
	cluster = monitoringContext.Cluster
	dataSource := monitoringContext.DataSource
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
	return backend.repository.RollupAndCleanup(jobmonitoring.ParseCleanupPolicy(config), time.Now())
}

func jobMonitoringSourceAllowed(key string, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	_, ok := allowed[key]
	return ok
}
