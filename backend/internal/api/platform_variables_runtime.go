package api

import (
	"fmt"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

func validPlatformVariableValueType(value string) bool {
	switch value {
	case "number", "string", "bool", "enum", "table", "query":
		return true
	default:
		return false
	}
}

func metricTemplateExists(id uint) bool {
	if err := syncMetricTemplateConfigProjection(); err != nil {
		return false
	}
	var count int64
	if err := database.DB.Model(&models.MetricTemplate{}).Where("definition_source = ? AND id = ?", metricTemplateDefinitionSource, id).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

func platformVariableExists(id uint) bool {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return false
	}
	var count int64
	if err := database.DB.Model(&models.PlatformVariable{}).Where("definition_source = ? AND id = ?", platformVariableDefinitionSource, id).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

func variableClusterMonitoringContext(clusterID *uint) (models.Cluster, models.DataSource, models.JSONB, error) {
	if clusterID == nil || *clusterID == 0 {
		return models.Cluster{}, models.DataSource{}, nil, fmt.Errorf("cluster_id is required: 作业监控、节点健康和监控表格变量需要先选择集群，平台才能知道使用哪一个 Prometheus 数据源和模板绑定")
	}
	repository := jobmonitoring.NewRepository(database.DB)
	cluster, err := repository.FindCluster(*clusterID)
	if err != nil || cluster == nil {
		return models.Cluster{}, models.DataSource{}, nil, fmt.Errorf("cluster not found")
	}
	if err := syncDataSourceConfigProjection(); err != nil {
		return models.Cluster{}, models.DataSource{}, nil, err
	}
	dataSource, err := repository.FindPrometheusDataSource(cluster.ID)
	if err != nil {
		return models.Cluster{}, models.DataSource{}, nil, err
	}
	if dataSource == nil {
		return models.Cluster{}, models.DataSource{}, nil, fmt.Errorf("cluster monitoring data source not found")
	}
	return *cluster, *dataSource, ensureJSONB(dataSource.Config), nil
}

func variableJobMonitoringContext(clusterID *uint) (jobMonitoringContext, error) {
	if clusterID == nil || *clusterID == 0 {
		return jobMonitoringContext{}, fmt.Errorf("cluster_id is required: 作业监控变量需要先选择集群，平台才能知道使用哪一个 Prometheus 数据源和模板绑定")
	}
	context, err := loadJobMonitoringContext(*clusterID, true)
	if err != nil {
		return jobMonitoringContext{}, err
	}
	if !context.DataSourceFound {
		return jobMonitoringContext{}, fmt.Errorf("cluster monitoring data source not found")
	}
	return context, nil
}
