package automation

import (
	"errors"

	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (repository *Repository) ListWorkflows() ([]models.AutomationWorkflow, error) {
	var items []models.AutomationWorkflow
	err := repository.db.Order("category ASC, name ASC, id ASC").Find(&items).Error
	return items, err
}

func (repository *Repository) FindWorkflow(id uint) (*models.AutomationWorkflow, error) {
	var item models.AutomationWorkflow
	err := repository.db.First(&item, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &item, err
}

func (repository *Repository) KeyExists(key string, excludeID uint) (bool, error) {
	query := repository.db.Model(&models.AutomationWorkflow{}).Where("key = ?", key)
	if excludeID > 0 {
		query = query.Where("id <> ?", excludeID)
	}
	var count int64
	err := query.Count(&count).Error
	return count > 0, err
}

func (repository *Repository) CreateWorkflow(workflow *models.AutomationWorkflow, version *models.AutomationWorkflowVersion) error {
	return repository.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(workflow).Error; err != nil {
			return err
		}
		version.WorkflowID = workflow.ID
		return tx.Create(version).Error
	})
}

func (repository *Repository) UpdateWorkflow(workflow *models.AutomationWorkflow) error {
	return repository.db.Save(workflow).Error
}

func (repository *Repository) ListVersions(workflowID uint) ([]models.AutomationWorkflowVersion, error) {
	var items []models.AutomationWorkflowVersion
	err := repository.db.Where("workflow_id = ?", workflowID).Order("version DESC").Find(&items).Error
	return items, err
}

func (repository *Repository) FindDraft(workflowID uint) (*models.AutomationWorkflowVersion, error) {
	var item models.AutomationWorkflowVersion
	err := repository.db.Where("workflow_id = ? AND status = ?", workflowID, "draft").Order("version DESC").First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &item, err
}

func (repository *Repository) FindVersion(workflowID uint, version int) (*models.AutomationWorkflowVersion, error) {
	var item models.AutomationWorkflowVersion
	err := repository.db.Where("workflow_id = ? AND version = ?", workflowID, version).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &item, err
}

func (repository *Repository) SaveDraft(version *models.AutomationWorkflowVersion) error {
	return repository.db.Save(version).Error
}

func (repository *Repository) CreateDraft(version *models.AutomationWorkflowVersion) error {
	return repository.db.Create(version).Error
}

func (repository *Repository) Publish(workflow *models.AutomationWorkflow, version *models.AutomationWorkflowVersion) error {
	return repository.db.Transaction(func(tx *gorm.DB) error {
		now := version.PublishedAt
		if err := tx.Model(&models.AutomationWorkflowVersion{}).
			Where("workflow_id = ? AND status = ?", workflow.ID, "published").
			Updates(map[string]any{"status": "archived", "updated_at": now}).Error; err != nil {
			return err
		}
		if err := tx.Save(version).Error; err != nil {
			return err
		}
		return tx.Save(workflow).Error
	})
}
