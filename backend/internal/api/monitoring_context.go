package api

import (
	"strconv"
	"strings"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func monitoringRangeDataSource(c *gin.Context) (models.DataSource, models.JSONB, *uint, *uint, error) {
	if rawNodeID := strings.TrimSpace(c.Query("node_id")); rawNodeID != "" {
		id, err := strconv.ParseUint(rawNodeID, 10, 64)
		if err != nil || id == 0 {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("invalid node_id")
		}
		var node models.Node
		if err := database.DB.Preload("Cluster").Where("id = ?", uint(id)).First(&node).Error; err != nil {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("node not found")
		}
		dataSource, config, ok, err := nodeMonitoringDataSource(node)
		if err != nil {
			return models.DataSource{}, models.JSONB{}, nil, nil, err
		}
		if !ok {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("node monitoring data source not found")
		}
		clusterID := node.ClusterID
		nodeID := node.ID
		return dataSource, config, &clusterID, &nodeID, nil
	}

	if raw := strings.TrimSpace(c.Query("data_source_id")); raw != "" {
		if err := syncDataSourceConfigProjection(); err != nil {
			return models.DataSource{}, models.JSONB{}, nil, nil, err
		}
		id, err := strconv.ParseUint(raw, 10, 64)
		if err != nil || id == 0 {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("invalid data_source_id")
		}
		var dataSource models.DataSource
		if err := database.DB.Where("definition_source = ? AND id = ?", dataSourceDefinitionSource, uint(id)).First(&dataSource).Error; err != nil {
			return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("data source not found")
		}
		return dataSource, dataSource.Config, nil, nil, nil
	}

	rawClusterID := strings.TrimSpace(c.Query("cluster_id"))
	if rawClusterID == "" {
		return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("cluster_id, node_id or data_source_id is required")
	}
	id, err := strconv.ParseUint(rawClusterID, 10, 64)
	if err != nil || id == 0 {
		return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("invalid cluster_id")
	}

	var cluster models.Cluster
	if err := database.DB.Where("id = ?", uint(id)).First(&cluster).Error; err != nil {
		return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("cluster not found")
	}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil {
		return models.DataSource{}, models.JSONB{}, nil, nil, err
	}
	if !ok {
		return models.DataSource{}, models.JSONB{}, nil, nil, errInvalidQuery("cluster monitoring data source not found")
	}

	clusterID := cluster.ID
	return dataSource, config, &clusterID, nil, nil
}

func monitoringRangeVariables(clusterID *uint, nodeID *uint, config models.JSONB) map[string]string {
	variables := map[string]string{}
	for key, value := range configStringMap(configObjectFromJSONB(config, "variables")) {
		variables[key] = value
	}
	if nodeID != nil && *nodeID > 0 {
		var node models.Node
		if err := database.DB.Preload("Cluster").Where("id = ?", *nodeID).First(&node).Error; err == nil {
			instance := firstNodeInstance(node)
			variables["node"] = node.Hostname
			variables["hostname"] = node.Hostname
			variables["instance"] = instance
			mergeMetricLabelAliasVariables(variables, config, node.Hostname, instance)
			mergeMetricVariables(variables, node.Labels)
			mergeMetricVariables(variables, node.Metadata)
			variables["cluster"] = node.Cluster.Code
			variables["cluster_code"] = node.Cluster.Code
			variables["cluster_name"] = node.Cluster.Name
			mergeMetricVariables(variables, node.Cluster.Labels)
			mergeMetricVariables(variables, node.Cluster.Metadata)
			variables["job_suffix"] = clusterJobSuffix(node.Cluster)
			return variables
		}
	}
	if clusterID == nil || *clusterID == 0 {
		return variables
	}

	var cluster models.Cluster
	if err := database.DB.Where("id = ?", *clusterID).First(&cluster).Error; err != nil {
		return variables
	}
	variables["cluster"] = cluster.Code
	variables["cluster_code"] = cluster.Code
	variables["cluster_name"] = cluster.Name
	mergeMetricVariables(variables, cluster.Labels)
	mergeMetricVariables(variables, cluster.Metadata)
	variables["job_suffix"] = clusterJobSuffix(cluster)
	return variables
}

func clusterJobSuffix(cluster models.Cluster) string {
	return configString(cluster.Metadata, "job_suffix", cluster.Code)
}
