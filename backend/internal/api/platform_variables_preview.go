package api

import (
	"context"
	"fmt"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func previewVariableFromRequest(c *gin.Context, req PlatformVariablePreviewRequest) (models.PlatformVariable, error) {
	if req.Variable != nil {
		return platformVariableFromRequest(*req.Variable, nil)
	}
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return models.PlatformVariable{}, err
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		return models.PlatformVariable{}, fmt.Errorf("variable is required")
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND id = ?", platformVariableDefinitionSource, id).First(&variable).Error; err != nil {
		return models.PlatformVariable{}, fmt.Errorf("platform variable not found")
	}
	return variable, nil
}

func previewPlatformVariable(ctx context.Context, variable models.PlatformVariable, req PlatformVariablePreviewRequest) (PlatformVariablePreviewResponse, error) {
	samples, columns, err := collectPlatformVariablePreviewSamples(ctx, variable, req.ClusterID, req.NodeID, req.Limit, 200)
	if err != nil {
		return PlatformVariablePreviewResponse{}, err
	}
	return PlatformVariablePreviewResponse{Variable: variable, Samples: samples, Columns: columns, Lineage: platformVariableLineage(variable), Message: platformVariablePreviewMessage(variable, samples)}, nil
}

func CollectPlatformVariableSamples(ctx context.Context, variable models.PlatformVariable, clusterID *uint, nodeID *uint, limit int) ([]models.PlatformVariableSample, error) {
	samples, _, err := collectPlatformVariablePreviewSamples(ctx, variable, clusterID, nodeID, limit, 5000)
	if err != nil {
		return nil, err
	}
	return platformVariablePreviewSamplesToModels(variable, samples), nil
}

func CollectPlatformVariablesSamples(ctx context.Context, variables []models.PlatformVariable, clusterID *uint, limit int) ([]models.PlatformVariableSample, error) {
	if len(variables) == 0 {
		return []models.PlatformVariableSample{}, nil
	}
	grouped := map[string][]models.PlatformVariable{}
	for _, variable := range variables {
		schema := platformVariableSchemaFor(variable)
		grouped[schema.RuntimeType] = append(grouped[schema.RuntimeType], variable)
	}
	samples := []models.PlatformVariableSample{}
	var firstErr error
	for sourceType, items := range grouped {
		var collected []models.PlatformVariableSample
		var err error
		switch sourceType {
		case "job_monitoring":
			collected, err = collectJobMonitoringVariablesSamples(ctx, items, clusterID, limit)
		case "node_health", "monitoring_table":
			collected, err = collectNodeHealthVariablesSamples(ctx, items, clusterID, limit)
		default:
			collected, err = collectVariablesIndividually(ctx, items, clusterID, limit)
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
		samples = append(samples, collected...)
	}
	return samples, firstErr
}

func collectPlatformVariablePreviewSamples(ctx context.Context, variable models.PlatformVariable, clusterID *uint, nodeID *uint, requestedLimit int, maxLimit int) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error) {
	schema := platformVariableSchemaFor(variable)
	source, ok := platformVariableSources[schema.RuntimeType]
	if !ok {
		return nil, nil, fmt.Errorf("unsupported variable runtime type")
	}
	limit := requestedLimit
	if limit <= 0 {
		limit = configInt(variable.Config, "limit", 20)
	}
	if limit <= 0 {
		limit = 20
	}
	if maxLimit > 0 && limit > maxLimit {
		limit = maxLimit
	}
	samples, columns, err := source.Preview(ctx, variable, platformVariablePreviewOptions{ClusterID: clusterID, NodeID: nodeID, Limit: limit})
	if err != nil {
		return nil, nil, err
	}
	if len(samples) > limit {
		samples = samples[:limit]
	}
	return samples, columns, nil
}

func variableDataSourceAndCluster(variable models.PlatformVariable, clusterID *uint) (models.DataSource, *models.Cluster, error) {
	var cluster *models.Cluster
	if clusterID != nil && *clusterID > 0 {
		var item models.Cluster
		if err := database.DB.Where("id = ?", *clusterID).First(&item).Error; err != nil {
			return models.DataSource{}, nil, fmt.Errorf("cluster not found")
		}
		cluster = &item
	}
	if variable.DataSourceID != nil {
		if err := syncDataSourceConfigProjection(); err != nil {
			return models.DataSource{}, nil, err
		}
		var dataSource models.DataSource
		if err := database.DB.Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, *variable.DataSourceID).First(&dataSource).Error; err != nil {
			return models.DataSource{}, nil, fmt.Errorf("data source not found")
		}
		return dataSource, cluster, nil
	}
	if cluster != nil {
		dataSource, _, ok, err := clusterMonitoringDataSource(*cluster)
		if err != nil {
			return models.DataSource{}, nil, err
		}
		if ok {
			return dataSource, cluster, nil
		}
	}
	return models.DataSource{}, nil, fmt.Errorf("data_source_id or cluster_id is required")
}
