package automation

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Repository struct {
	db *gorm.DB
}

func (repository *Repository) FindPublishedWorkflow(id uint) (*models.AutomationWorkflow, *models.AutomationWorkflowVersion, error) {
	workflow, err := repository.FindWorkflow(id)
	if err != nil || workflow == nil || workflow.Archived || !workflow.Enabled || workflow.PublishedVersion == 0 {
		return workflow, nil, err
	}
	version, err := repository.FindVersion(id, workflow.PublishedVersion)
	return workflow, version, err
}

func (repository *Repository) CreateRun(run *models.AutomationWorkflowRun) error {
	return repository.db.Create(run).Error
}

func (repository *Repository) SaveRun(run *models.AutomationWorkflowRun) error {
	return repository.db.Save(run).Error
}

// CancelNonTerminalRuns makes disabling or archiving a workflow a hard stop for
// work that has not completed yet. In particular, a waiting retry must never be
// resumed after its workflow has been disabled.
func (repository *Repository) CancelNonTerminalRuns(workflowID uint, reason string, now time.Time) error {
	return repository.db.Transaction(func(tx *gorm.DB) error {
		var runs []models.AutomationWorkflowRun
		if err := tx.Where("workflow_id = ? AND status NOT IN ?", workflowID, []string{"succeeded", "failed", "skipped", "cancelled", "timed_out"}).Find(&runs).Error; err != nil {
			return err
		}
		for _, run := range runs {
			if err := tx.Model(&models.AutomationWorkflowStepRun{}).
				Where("workflow_run_id = ? AND status IN ?", run.ID, []string{"pending", "running", "waiting"}).
				Updates(map[string]any{"status": "cancelled", "finished_at": &now, "waiting_until": nil}).Error; err != nil {
				return err
			}
			if err := tx.Model(&models.AutomationWorkflowRun{}).Where("id = ?", run.ID).Updates(map[string]any{
				"status": "cancelled", "finished_at": &now, "waiting_until": nil, "error": reason,
			}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (repository *Repository) FindRun(id uint) (*models.AutomationWorkflowRun, error) {
	var run models.AutomationWorkflowRun
	err := repository.db.First(&run, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &run, err
}

func (repository *Repository) FindRunByIdempotencyKey(key string) (*models.AutomationWorkflowRun, error) {
	var run models.AutomationWorkflowRun
	err := repository.db.Where("idempotency_key = ?", key).First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &run, err
}

func (repository *Repository) ListRuns(workflowID uint, limit int) ([]models.AutomationWorkflowRun, error) {
	query := repository.db.Order("id DESC").Limit(limit)
	if workflowID > 0 {
		query = query.Where("workflow_id = ?", workflowID)
	}
	var runs []models.AutomationWorkflowRun
	err := query.Find(&runs).Error
	return runs, err
}

func (repository *Repository) CreateStepRun(step *models.AutomationWorkflowStepRun) error {
	return repository.db.Create(step).Error
}

func (repository *Repository) SaveStepRun(step *models.AutomationWorkflowStepRun) error {
	return repository.db.Save(step).Error
}

func (repository *Repository) ListStepRuns(runID uint) ([]models.AutomationWorkflowStepRun, error) {
	var steps []models.AutomationWorkflowStepRun
	err := repository.db.Where("workflow_run_id = ?", runID).Order("id ASC").Find(&steps).Error
	return steps, err
}

func (repository *Repository) FindLatestStepRun(runID uint, nodeID string) (*models.AutomationWorkflowStepRun, error) {
	var step models.AutomationWorkflowStepRun
	err := repository.db.Where("workflow_run_id = ? AND node_id = ?", runID, nodeID).Order("attempt DESC").First(&step).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &step, err
}

func (repository *Repository) ListDueWaitingRuns(now time.Time, limit int) ([]models.AutomationWorkflowRun, error) {
	var runs []models.AutomationWorkflowRun
	err := repository.db.Where("status = ? AND waiting_until IS NOT NULL AND waiting_until <= ?", "waiting", now).
		Order("waiting_until ASC, id ASC").Limit(limit).Find(&runs).Error
	return runs, err
}

func (repository *Repository) QueueNotificationBatch(batch *models.AutomationNotificationBatch, delay time.Duration, now time.Time) (*models.AutomationNotificationBatch, error) {
	var result models.AutomationNotificationBatch
	err := repository.db.Transaction(func(tx *gorm.DB) error {
		var existing models.AutomationNotificationBatch
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("batch_key = ? AND status = ?", batch.BatchKey, "pending").First(&existing).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if createErr := tx.Create(batch).Error; createErr != nil {
				return createErr
			}
			result = *batch
			return nil
		}
		if err != nil {
			return err
		}
		if notificationBatchContainsItemKey(existing.Items, notificationBatchItemKey(batch.Items)) {
			result = existing
			return nil
		}
		existing.Items = appendNotificationBatchItem(existing.Items, batch.Items)
		if existing.WaitCycles < existing.MaxWaitCycles {
			existing.WaitCycles++
			existing.WaitingUntil = now.Add(delay)
		}
		if saveErr := tx.Save(&existing).Error; saveErr != nil {
			return saveErr
		}
		result = existing
		return nil
	})
	return &result, err
}

func (repository *Repository) NotificationSuppressed(key string, intervalSeconds int, now time.Time) (bool, error) {
	if strings.TrimSpace(key) == "" || intervalSeconds <= 0 {
		return false, nil
	}
	var count int64
	if err := repository.db.Model(&models.AutomationNotificationCooldown{}).Where("cooldown_key = ? AND expires_at > ?", key, now).Count(&count).Error; err != nil {
		return false, err
	}
	if count > 0 {
		return true, nil
	}
	cutoff := now.Add(-time.Duration(intervalSeconds) * time.Second)
	if err := repository.db.Model(&models.AlertNotificationDelivery{}).Where("fingerprint = ? AND status = ? AND COALESCE(sent_at, created_at) >= ?", key, "success", cutoff).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (repository *Repository) RecordNotificationBatchCooldowns(batch models.AutomationNotificationBatch, deliveryID uint, sentAt time.Time) error {
	return repository.db.Transaction(func(tx *gorm.DB) error {
		for _, item := range notificationBatchUniqueItems(notificationBatchItems(batch.Items)) {
			key := strings.TrimSpace(fmt.Sprint(item["cooldown_key"]))
			interval, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(item["repeat_interval_seconds"])))
			if key == "" || key == "<nil>" || err != nil || interval <= 0 {
				continue
			}
			cooldown := models.AutomationNotificationCooldown{CooldownKey: key, ExpiresAt: sentAt.Add(time.Duration(interval) * time.Second)}
			if deliveryID > 0 {
				cooldown.SourceDeliveryID = &deliveryID
			}
			if err := tx.Where("cooldown_key = ?", key).Assign(cooldown).FirstOrCreate(&cooldown).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (repository *Repository) ClaimDueNotificationBatches(now time.Time, limit int) ([]models.AutomationNotificationBatch, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var result []models.AutomationNotificationBatch
	err := repository.db.Transaction(func(tx *gorm.DB) error {
		var batches []models.AutomationNotificationBatch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).Where("status = ? AND waiting_until <= ?", "pending", now).Order("waiting_until ASC, id ASC").Limit(limit).Find(&batches).Error; err != nil {
			return err
		}
		for index := range batches {
			if err := tx.Model(&models.AutomationNotificationBatch{}).Where("id = ? AND status = ?", batches[index].ID, "pending").Update("status", "sending").Error; err != nil {
				return err
			}
			batches[index].Status = "sending"
		}
		result = batches
		return nil
	})
	return result, err
}

func (repository *Repository) CompleteNotificationBatch(id uint) error {
	return repository.db.Delete(&models.AutomationNotificationBatch{}, id).Error
}

func (repository *Repository) RetryNotificationBatch(id uint, when time.Time) error {
	return repository.db.Transaction(func(tx *gorm.DB) error {
		var sending models.AutomationNotificationBatch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND status = ?", id, "sending").First(&sending).Error; err != nil {
			return err
		}
		var pending models.AutomationNotificationBatch
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("batch_key = ? AND status = ?", sending.BatchKey, "pending").First(&pending).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return tx.Model(&models.AutomationNotificationBatch{}).Where("id = ?", sending.ID).Updates(map[string]any{"status": "pending", "waiting_until": when}).Error
		}
		if err != nil {
			return err
		}
		pending.Items = appendNotificationBatchItem(sending.Items, pending.Items)
		if pending.WaitingUntil.After(when) {
			pending.WaitingUntil = when
		}
		if err := tx.Save(&pending).Error; err != nil {
			return err
		}
		return tx.Delete(&models.AutomationNotificationBatch{}, sending.ID).Error
	})
}

func (repository *Repository) JobEventsAfter(id uint, limit int) ([]models.JobEvent, error) {
	var events []models.JobEvent
	err := repository.db.Where("id > ?", id).Order("id ASC").Limit(limit).Find(&events).Error
	return events, err
}

func (repository *Repository) AlertEventHistoriesAfter(id uint, limit int) ([]models.AlertEventHistory, error) {
	var items []models.AlertEventHistory
	err := repository.db.Preload("AlertRule").Where("id > ? AND action IN ? AND status_after = ?", id, []string{"firing", "refiring"}, "firing").Order("id ASC").Limit(limit).Find(&items).Error
	return items, err
}

func (repository *Repository) AlertTriggerCursor(key string) (*models.AutomationTriggerCursor, error) {
	var cursor models.AutomationTriggerCursor
	err := repository.db.Where("key = ?", key).First(&cursor).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		var lastID uint
		if queryErr := repository.db.Model(&models.AlertEventHistory{}).Select("COALESCE(MAX(id), 0)").Scan(&lastID).Error; queryErr != nil {
			return nil, queryErr
		}
		cursor = models.AutomationTriggerCursor{Key: key, LastID: lastID}
		if createErr := repository.db.Create(&cursor).Error; createErr != nil {
			return nil, createErr
		}
		return &cursor, nil
	}
	return &cursor, err
}

func (repository *Repository) TriggerCursor(key string) (*models.AutomationTriggerCursor, error) {
	var cursor models.AutomationTriggerCursor
	err := repository.db.Where("key = ?", key).First(&cursor).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		var lastID uint
		if queryErr := repository.db.Model(&models.JobEvent{}).Select("COALESCE(MAX(id), 0)").Scan(&lastID).Error; queryErr != nil {
			return nil, queryErr
		}
		cursor = models.AutomationTriggerCursor{Key: key, LastID: lastID}
		if createErr := repository.db.Create(&cursor).Error; createErr != nil {
			return nil, createErr
		}
		return &cursor, nil
	}
	return &cursor, err
}

func (repository *Repository) SaveTriggerCursor(cursor *models.AutomationTriggerCursor) error {
	return repository.db.Save(cursor).Error
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (repository *Repository) ListWorkflows() ([]models.AutomationWorkflow, error) {
	var items []models.AutomationWorkflow
	err := repository.db.Where("archived = ?", false).Order("category ASC, name ASC, id ASC").Find(&items).Error
	return items, err
}

func (repository *Repository) ListEnabledWorkflows() ([]models.AutomationWorkflow, error) {
	var items []models.AutomationWorkflow
	err := repository.db.Where("enabled = ? AND archived = ? AND published_version > 0", true, false).Order("id ASC").Find(&items).Error
	return items, err
}

func (repository *Repository) WorkflowRunCount(workflowID uint) (int64, error) {
	var count int64
	err := repository.db.Model(&models.AutomationWorkflowRun{}).Where("workflow_id = ?", workflowID).Count(&count).Error
	return count, err
}

func (repository *Repository) DeleteWorkflow(workflowID uint) error {
	return repository.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("workflow_id = ?", workflowID).Delete(&models.AutomationWorkflowVersion{}).Error; err != nil {
			return err
		}
		return tx.Delete(&models.AutomationWorkflow{}, workflowID).Error
	})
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
