package jobmonitoring

import (
	"errors"

	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

func (repository *Repository) FindCluster(clusterID uint) (*models.Cluster, error) {
	if clusterID == 0 {
		return nil, nil
	}
	var cluster models.Cluster
	err := repository.db.Where("id = ?", clusterID).Take(&cluster).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &cluster, err
}

func (repository *Repository) FindClusters(codes []string) ([]models.Cluster, error) {
	query := repository.db.Order("id ASC")
	if len(codes) > 0 {
		query = query.Where("code IN ?", codes)
	}
	var clusters []models.Cluster
	err := query.Find(&clusters).Error
	return clusters, err
}

func (repository *Repository) FindPrometheusDataSource(clusterID uint) (*models.DataSource, error) {
	if clusterID == 0 {
		return nil, nil
	}
	var dataSource models.DataSource
	err := repository.db.
		Joins("JOIN data_source_clusters ON data_source_clusters.data_source_id = data_sources.id").
		Where("data_sources.definition_source = ? AND data_sources.type = ? AND data_source_clusters.cluster_id = ?", "config_file", "prometheus", clusterID).
		Order("data_sources.id ASC").
		Take(&dataSource).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &dataSource, err
}

func (repository *Repository) FindJobPanelBindings() ([]models.MetricTemplateBinding, error) {
	var bindings []models.MetricTemplateBinding
	err := repository.db.Preload("Template").
		Where("metric_template_bindings.enabled = ?", true).
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_template_bindings.definition_source = ? AND metric_templates.definition_source = ? AND metric_templates.enabled = ? AND metric_templates.type = ?", "config_file", "config_file", true, "job_panel").
		Order("metric_template_bindings.priority ASC, metric_template_bindings.id ASC").
		Find(&bindings).Error
	return bindings, err
}
