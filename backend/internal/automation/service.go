package automation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/models"
)

type Service struct {
	repository *Repository
	registry   *Registry
}

type WorkflowDetail struct {
	Workflow  models.AutomationWorkflow         `json:"workflow"`
	Draft     *models.AutomationWorkflowVersion `json:"draft,omitempty"`
	Published *models.AutomationWorkflowVersion `json:"published,omitempty"`
}

type DeleteWorkflowResult struct {
	Deleted  bool `json:"deleted"`
	Archived bool `json:"archived"`
}

func NewService(repository *Repository, registry *Registry) *Service {
	return &Service{repository: repository, registry: registry}
}

func (service *Service) ListWorkflows() ([]models.AutomationWorkflow, error) {
	return service.repository.ListWorkflows()
}

func (service *Service) GetWorkflow(id uint) (*WorkflowDetail, error) {
	workflow, err := service.repository.FindWorkflow(id)
	if err != nil || workflow == nil {
		return nil, err
	}
	detail := &WorkflowDetail{Workflow: *workflow}
	detail.Draft, err = service.repository.FindDraft(id)
	if err != nil {
		return nil, err
	}
	if workflow.PublishedVersion > 0 {
		detail.Published, err = service.repository.FindVersion(id, workflow.PublishedVersion)
	}
	return detail, err
}

func (service *Service) CreateWorkflow(key, name, category, description, actor string) (*WorkflowDetail, error) {
	key = strings.TrimSpace(key)
	name = strings.TrimSpace(name)
	category = strings.TrimSpace(category)
	if !identifierPattern.MatchString(key) {
		return nil, fmt.Errorf("invalid workflow key")
	}
	if name == "" || category == "" {
		return nil, fmt.Errorf("name and category are required")
	}
	exists, err := service.repository.KeyExists(key, 0)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, fmt.Errorf("workflow key already exists")
	}
	definition := Definition{SchemaVersion: DefinitionSchemaVersion, Nodes: []Node{}, Edges: []Edge{}}
	encoded, checksum, err := encodeDefinition(definition)
	if err != nil {
		return nil, err
	}
	workflow := models.AutomationWorkflow{Key: key, Name: name, Category: category, Description: strings.TrimSpace(description), CreatedBy: actor, UpdatedBy: actor}
	version := models.AutomationWorkflowVersion{Version: 1, Status: "draft", Definition: encoded, Checksum: checksum, CreatedBy: actor}
	if err := service.repository.CreateWorkflow(&workflow, &version); err != nil {
		return nil, err
	}
	return &WorkflowDetail{Workflow: workflow, Draft: &version}, nil
}

func (service *Service) UpdateWorkflow(id uint, name, category, description string, enabled bool, actor string) (*models.AutomationWorkflow, error) {
	workflow, err := service.repository.FindWorkflow(id)
	if err != nil || workflow == nil {
		return nil, err
	}
	if workflow.Archived {
		return nil, fmt.Errorf("archived workflow cannot be updated")
	}
	name = strings.TrimSpace(name)
	category = strings.TrimSpace(category)
	if name == "" || category == "" {
		return nil, fmt.Errorf("name and category are required")
	}
	if enabled && workflow.PublishedVersion == 0 {
		return nil, fmt.Errorf("workflow must be published before it can be enabled")
	}
	wasEnabled := workflow.Enabled
	workflow.Name = name
	workflow.Category = category
	workflow.Description = strings.TrimSpace(description)
	workflow.Enabled = enabled
	workflow.UpdatedBy = actor
	if err := service.repository.UpdateWorkflow(workflow); err != nil {
		return nil, err
	}
	if wasEnabled && !enabled {
		if err := service.repository.CancelNonTerminalRuns(workflow.ID, "cancelled because workflow was disabled", time.Now()); err != nil {
			return nil, err
		}
	}
	return workflow, nil
}

func (service *Service) DeleteWorkflow(id uint, actor string) (*DeleteWorkflowResult, error) {
	workflow, err := service.repository.FindWorkflow(id)
	if err != nil || workflow == nil {
		return nil, err
	}
	runCount, err := service.repository.WorkflowRunCount(id)
	if err != nil {
		return nil, err
	}
	if runCount == 0 {
		if err := service.repository.DeleteWorkflow(id); err != nil {
			return nil, err
		}
		return &DeleteWorkflowResult{Deleted: true}, nil
	}
	now := time.Now()
	workflow.Enabled = false
	workflow.Archived = true
	workflow.ArchivedAt = &now
	workflow.ArchivedBy = actor
	workflow.UpdatedBy = actor
	if err := service.repository.UpdateWorkflow(workflow); err != nil {
		return nil, err
	}
	if err := service.repository.CancelNonTerminalRuns(workflow.ID, "cancelled because workflow was archived", now); err != nil {
		return nil, err
	}
	return &DeleteWorkflowResult{Archived: true}, nil
}

func (service *Service) SaveDraft(workflowID uint, definition Definition, actor string) (*models.AutomationWorkflowVersion, ValidationResult, error) {
	workflow, err := service.repository.FindWorkflow(workflowID)
	if err != nil || workflow == nil {
		return nil, ValidationResult{}, err
	}
	if workflow.Archived {
		return nil, ValidationResult{}, fmt.Errorf("archived workflow cannot be edited")
	}
	validation := ValidateDefinition(definition, service.registry)
	encoded, checksum, err := encodeDefinition(definition)
	if err != nil {
		return nil, validation, err
	}
	draft, err := service.repository.FindDraft(workflowID)
	if err != nil {
		return nil, validation, err
	}
	if draft == nil {
		draft = &models.AutomationWorkflowVersion{WorkflowID: workflowID, Version: workflow.PublishedVersion + 1, Status: "draft", CreatedBy: actor}
		draft.Definition = encoded
		draft.Checksum = checksum
		err = service.repository.CreateDraft(draft)
	} else {
		draft.Definition = encoded
		draft.Checksum = checksum
		draft.CreatedBy = actor
		err = service.repository.SaveDraft(draft)
	}
	return draft, validation, err
}

func (service *Service) Publish(workflowID uint, actor string) (*models.AutomationWorkflowVersion, ValidationResult, error) {
	workflow, err := service.repository.FindWorkflow(workflowID)
	if err != nil || workflow == nil {
		return nil, ValidationResult{}, err
	}
	if workflow.Archived {
		return nil, ValidationResult{}, fmt.Errorf("archived workflow cannot be published")
	}
	draft, err := service.repository.FindDraft(workflowID)
	if err != nil || draft == nil {
		return nil, ValidationResult{}, err
	}
	definition, err := DecodeDefinition(draft.Definition)
	if err != nil {
		return nil, ValidationResult{}, err
	}
	validation := ValidateDefinition(definition, service.registry)
	if !validation.Valid {
		return draft, validation, nil
	}
	now := time.Now()
	draft.Status = "published"
	draft.PublishedBy = actor
	draft.PublishedAt = &now
	workflow.PublishedVersion = draft.Version
	workflow.UpdatedBy = actor
	if err := service.repository.Publish(workflow, draft); err != nil {
		return nil, validation, err
	}
	return draft, validation, nil
}

func (service *Service) ListVersions(workflowID uint) ([]models.AutomationWorkflowVersion, error) {
	return service.repository.ListVersions(workflowID)
}

func DecodeDefinition(source models.JSONB) (Definition, error) {
	var definition Definition
	encoded, err := json.Marshal(source)
	if err != nil {
		return definition, err
	}
	if err := json.Unmarshal(encoded, &definition); err != nil {
		return definition, err
	}
	return definition, nil
}

func encodeDefinition(definition Definition) (models.JSONB, string, error) {
	encoded, err := json.Marshal(definition)
	if err != nil {
		return nil, "", err
	}
	var result models.JSONB
	if err := json.Unmarshal(encoded, &result); err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(encoded)
	return result, hex.EncodeToString(sum[:]), nil
}
