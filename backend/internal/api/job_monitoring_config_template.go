package api

import (
	"fmt"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

func jobMonitoringTemplateConfig(cluster models.Cluster) (models.JSONB, configStatusResponse) {
	return jobMonitoringTemplateConfigWithRepository(jobmonitoring.NewRepository(database.DB), cluster)
}

func jobMonitoringTemplateConfigWithRepository(repository *jobmonitoring.Repository, cluster models.Cluster) (models.JSONB, configStatusResponse) {
	status := configStatusForDir("job monitoring template binding", metricTemplateBindingConfigDir)
	if err := syncMetricTemplateConfigProjection(); err != nil {
		status.Configured = false
		status.Message = fmt.Sprintf("sync job monitoring template failed: %v", err)
		return models.JSONB{}, status
	}
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		status.Configured = false
		status.Message = fmt.Sprintf("sync job monitoring template binding failed: %v", err)
		return models.JSONB{}, status
	}

	nodes, _ := repository.FindClusterNodes(cluster.ID)
	bindings, err := repository.FindJobPanelBindings()
	if err != nil {
		status.Configured = false
		status.Message = fmt.Sprintf("load job monitoring template binding failed: %v", err)
		return models.JSONB{}, status
	}

	for _, binding := range bindings {
		if !metricTemplateBindingMatches(binding, cluster, nodes) {
			continue
		}
		templateConfig := ensureJSONB(binding.Template.Config)
		if len(templateConfig) == 0 {
			status.Configured = false
			status.Message = fmt.Sprintf("job monitoring template %s has empty config", binding.Template.DefinitionKey)
			return models.JSONB{}, status
		}
		status.Configured = true
		status.Message = ""
		return templateConfig, status
	}

	status.Configured = false
	if status.Message == "" {
		status.Message = fmt.Sprintf("no job monitoring template binding matched cluster %s", cluster.Code)
	}
	return models.JSONB{}, status
}
