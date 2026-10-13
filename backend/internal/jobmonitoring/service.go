package jobmonitoring

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

// Backend contains the single-cluster operations still backed by legacy
// infrastructure. Service owns task configuration, iteration and aggregation.
type Backend interface {
	SyncProjections(includeMetricBindings bool) error
	Clusters(clusterCodes []string) ([]models.Cluster, error)
	ArchiveCluster(context.Context, models.Cluster, models.JSONB, int, map[string]struct{}) (ArchiveResult, error)
	BackfillCluster(context.Context, models.Cluster, models.JSONB, map[string]struct{}) (ArchiveResult, error)
	ArchiveAccountingCluster(context.Context, models.Cluster, models.JSONB, map[string]struct{}) (ArchiveResult, error)
	CleanupArchive(models.JSONB) (int64, error)
}

type Service struct {
	backend Backend
}

func NewService(backend Backend) *Service {
	return &Service{backend: backend}
}

func (service *Service) Archive(ctx context.Context, taskConfig models.JSONB) (ArchiveResult, error) {
	if err := service.backend.SyncProjections(true); err != nil {
		return ArchiveResult{}, err
	}
	source := objectValue(taskConfig, "source")
	policy := objectValue(taskConfig, "policy")
	clusters, err := service.requireClusters(source, "job monitoring archive")
	if err != nil {
		return ArchiveResult{}, err
	}
	maxJobs := boundedInt(policy, "max_jobs_per_cluster", 5000, 1, 20000)
	allowedSources := stringSet(stringList(source, "data_source_keys"))
	result := ArchiveResult{}
	var clusterErrors []error
	for _, cluster := range clusters {
		if err := ctx.Err(); err != nil {
			clusterErrors = append(clusterErrors, err)
			break
		}
		clusterResult, err := service.backend.ArchiveCluster(ctx, cluster, taskConfig, maxJobs, allowedSources)
		result.Add(clusterResult)
		if err != nil {
			clusterErrors = append(clusterErrors, clusterOperationError(cluster, "archive", err))
		}
	}
	if err := errors.Join(clusterErrors...); err != nil {
		// Do not run cross-cluster cleanup if any source failed validation or
		// archival. Other clusters have still been processed independently.
		return result, err
	}
	startedAt := time.Now()
	cleaned, err := service.backend.CleanupArchive(policy)
	result.CleanupDurationMS += time.Since(startedAt).Milliseconds()
	result.Cleaned += cleaned
	return result, err
}

func (service *Service) Backfill(ctx context.Context, taskConfig models.JSONB) (ArchiveResult, error) {
	if err := service.backend.SyncProjections(true); err != nil {
		return ArchiveResult{}, err
	}
	source := objectValue(taskConfig, "source")
	clusters, err := service.requireClusters(source, "job history backfill")
	if err != nil {
		return ArchiveResult{}, err
	}
	allowedSources := stringSet(stringList(source, "data_source_keys"))
	result := ArchiveResult{}
	var clusterErrors []error
	for _, cluster := range clusters {
		if err := ctx.Err(); err != nil {
			clusterErrors = append(clusterErrors, err)
			break
		}
		clusterResult, err := service.backend.BackfillCluster(ctx, cluster, objectValue(taskConfig, "backfill"), allowedSources)
		result.Add(clusterResult)
		if err != nil {
			clusterErrors = append(clusterErrors, clusterOperationError(cluster, "backfill", err))
		}
	}
	return result, errors.Join(clusterErrors...)
}

func (service *Service) ArchiveAccounting(ctx context.Context, taskConfig models.JSONB) (ArchiveResult, error) {
	if err := service.backend.SyncProjections(false); err != nil {
		return ArchiveResult{}, err
	}
	source := objectValue(taskConfig, "source")
	clusters, err := service.requireClusters(source, "job accounting archive")
	if err != nil {
		return ArchiveResult{}, err
	}
	allowedSources := stringSet(stringList(source, "data_source_keys"))
	result := ArchiveResult{}
	var clusterErrors []error
	for _, cluster := range clusters {
		if err := ctx.Err(); err != nil {
			clusterErrors = append(clusterErrors, err)
			break
		}
		clusterResult, err := service.backend.ArchiveAccountingCluster(ctx, cluster, objectValue(taskConfig, "accounting"), allowedSources)
		result.Add(clusterResult)
		if err != nil {
			clusterErrors = append(clusterErrors, clusterOperationError(cluster, "accounting archive", err))
		}
	}
	return result, errors.Join(clusterErrors...)
}

func clusterOperationError(cluster models.Cluster, operation string, err error) error {
	identity := strings.TrimSpace(cluster.Code)
	if identity == "" {
		identity = fmt.Sprintf("id=%d", cluster.ID)
	}
	return fmt.Errorf("cluster %s %s: %w", identity, operation, err)
}

func (service *Service) Cleanup(ctx context.Context, taskConfig models.JSONB) (ArchiveResult, error) {
	if err := ctx.Err(); err != nil {
		return ArchiveResult{}, err
	}
	cleaned, err := service.backend.CleanupArchive(objectValue(taskConfig, "policy"))
	return ArchiveResult{Cleaned: cleaned}, err
}

func (service *Service) requireClusters(source models.JSONB, operation string) ([]models.Cluster, error) {
	clusters, err := service.backend.Clusters(stringList(source, "cluster_codes"))
	if err != nil {
		return nil, err
	}
	if len(clusters) == 0 {
		return nil, fmt.Errorf("no clusters matched for %s", operation)
	}
	return clusters, nil
}

func (result *ArchiveResult) Add(item ArchiveResult) {
	result.Clusters += item.Clusters
	result.Jobs += item.Jobs
	result.Events += item.Events
	result.Histories += item.Histories
	result.Samples += item.Samples
	result.NodeSamples += item.NodeSamples
	result.SkippedSamples += item.SkippedSamples
	result.SkippedNodeSamples += item.SkippedNodeSamples
	result.BackfilledJobs += item.BackfilledJobs
	result.BackfilledSamples += item.BackfilledSamples
	result.BackfilledNodeSamples += item.BackfilledNodeSamples
	result.BackfillErrors += item.BackfillErrors
	result.MissingCurrentJobs += item.MissingCurrentJobs
	result.MissingCurrentSkipped += item.MissingCurrentSkipped
	result.MissingCurrentErrors += item.MissingCurrentErrors
	result.Cleaned += item.Cleaned
	result.Skipped += item.Skipped
	result.QueryDurationMS += item.QueryDurationMS
	result.ArchiveDurationMS += item.ArchiveDurationMS
	result.AccountingDurationMS += item.AccountingDurationMS
	result.CleanupDurationMS += item.CleanupDurationMS
}

func objectValue(config models.JSONB, key string) models.JSONB {
	if typed, ok := config[key].(models.JSONB); ok {
		return typed
	}
	if typed, ok := config[key].(map[string]any); ok {
		return models.JSONB(typed)
	}
	return models.JSONB{}
}

func boundedInt(config models.JSONB, key string, fallback, minimum, maximum int) int {
	value := intValue(config, key, fallback)
	if value < minimum {
		value = fallback
	}
	if value > maximum {
		value = maximum
	}
	return value
}

func stringList(config models.JSONB, key string) []string {
	raw, ok := config[key]
	if !ok {
		return nil
	}
	result := []string{}
	switch values := raw.(type) {
	case []string:
		for _, value := range values {
			if value = strings.TrimSpace(value); value != "" {
				result = append(result, value)
			}
		}
	case []any:
		for _, rawValue := range values {
			if value, ok := rawValue.(string); ok {
				if value = strings.TrimSpace(value); value != "" {
					result = append(result, value)
				}
			}
		}
	}
	return result
}

func stringSet(values []string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		result[value] = struct{}{}
	}
	return result
}
