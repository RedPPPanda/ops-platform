package api

import (
	"strings"

	"ops-platform/backend/internal/models"
)

func dataSourceResponses(dataSources []models.DataSource) []DataSourceResponse {
	responses := make([]DataSourceResponse, 0, len(dataSources))
	for _, dataSource := range dataSources {
		responses = append(responses, dataSourceResponse(dataSource))
	}
	return responses
}

func dataSourceResponse(dataSource models.DataSource) DataSourceResponse {
	clusterIDs := make([]uint, 0, len(dataSource.Clusters))
	clusterCodes := make([]string, 0, len(dataSource.Clusters))
	for _, cluster := range dataSource.Clusters {
		clusterIDs = append(clusterIDs, cluster.ID)
		if strings.TrimSpace(cluster.Code) != "" {
			clusterCodes = append(clusterCodes, cluster.Code)
		}
	}

	return DataSourceResponse{
		ID:               dataSource.ID,
		DefinitionSource: dataSource.DefinitionSource,
		DefinitionKey:    dataSource.DefinitionKey,
		Name:             dataSource.Name,
		Type:             dataSource.Type,
		URL:              dataSource.URL,
		AuthType:         dataSource.AuthType,
		Username:         dataSource.Username,
		SecretSet:        dataSource.Password != "" || dataSource.Token != "",
		TimeoutSeconds:   dataSource.TimeoutSeconds,
		Status:           dataSource.Status,
		Description:      dataSource.Description,
		Config:           maskSensitiveConfig(dataSource.Config),
		ClusterIDs:       clusterIDs,
		ClusterCodes:     clusterCodes,
		Clusters:         dataSource.Clusters,
		LastCheckedAt:    dataSource.LastCheckedAt,
		LastCheckMessage: dataSource.LastCheckMessage,
		CreatedAt:        dataSource.CreatedAt,
		UpdatedAt:        dataSource.UpdatedAt,
	}
}
