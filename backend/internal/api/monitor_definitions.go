package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type monitorDefinitionRequest struct {
	Key                           string                                    `json:"key" binding:"required"`
	Name                          string                                    `json:"name" binding:"required"`
	Description                   string                                    `json:"description"`
	DataSourceID                  uint                                      `json:"data_source_id" binding:"required"`
	SourceMode                    string                                    `json:"source_mode"`
	MetricName                    string                                    `json:"metric_name"`
	Query                         string                                    `json:"query"`
	Selector                      models.JSONB                              `json:"selector"`
	SampleInterval                int                                       `json:"sample_interval_seconds"`
	StaleAfterSeconds             int                                       `json:"stale_after_seconds"`
	RetentionSeconds              int                                       `json:"retention_seconds"`
	MaxSeries                     int                                       `json:"max_series"`
	MaxRetentionSamples           int64                                     `json:"max_retention_samples"`
	SensitiveFieldsConfirmed      bool                                      `json:"sensitive_fields_confirmed"`
	StoragePolicy                 string                                    `json:"storage_policy"`
	IdentityStrategy              string                                    `json:"identity_strategy"`
	IdentityReferenceDefinitionID *uint                                     `json:"identity_reference_definition_id"`
	FieldMappings                 []monitorFieldMappingRequest              `json:"field_mappings"`
	ConsumerBindings              []monitorDefinitionConsumerBindingRequest `json:"consumer_bindings"`
}

type monitorDefinitionConsumerBindingRequest struct {
	ConsumerKey string `json:"consumer_key"`
	Title       string `json:"title"`
	Enabled     bool   `json:"enabled"`
	Priority    int    `json:"priority"`
}

type monitorFieldMappingRequest struct {
	FieldKey       string                         `json:"field_key" binding:"required"`
	DisplayName    string                         `json:"display_name" binding:"required"`
	SourceKind     string                         `json:"source_kind"`
	SourceKey      string                         `json:"source_key"`
	ValueType      string                         `json:"value_type"`
	Unit           string                         `json:"unit"`
	Role           string                         `json:"role"`
	Required       bool                           `json:"required"`
	UniqueKeyPart  bool                           `json:"unique_key_part"`
	MissingPolicy  string                         `json:"missing_policy"`
	DefaultValue   string                         `json:"default_value"`
	IgnoredValues  []string                       `json:"ignored_values"`
	IgnoreWhen     []models.MonitorFieldCondition `json:"ignore_when"`
	ConflictPolicy string                         `json:"conflict_policy"`
	Priority       int                            `json:"priority"`
}

type monitorDefinitionPortableDataSource struct {
	DefinitionKey string `json:"definition_key"`
	Name          string `json:"name"`
	Type          string `json:"type"`
}

type monitorDefinitionPortableDefinition struct {
	Key                            string                                    `json:"key"`
	Name                           string                                    `json:"name"`
	Description                    string                                    `json:"description"`
	DataSource                     monitorDefinitionPortableDataSource       `json:"data_source"`
	SourceMode                     string                                    `json:"source_mode"`
	MetricName                     string                                    `json:"metric_name"`
	Query                          string                                    `json:"query"`
	Selector                       models.JSONB                              `json:"selector"`
	SampleInterval                 int                                       `json:"sample_interval_seconds"`
	StaleAfterSeconds              int                                       `json:"stale_after_seconds"`
	RetentionSeconds               int                                       `json:"retention_seconds"`
	MaxSeries                      int                                       `json:"max_series"`
	MaxRetentionSamples            int64                                     `json:"max_retention_samples"`
	SensitiveFieldsConfirmed       bool                                      `json:"sensitive_fields_confirmed"`
	StoragePolicy                  string                                    `json:"storage_policy"`
	IdentityStrategy               string                                    `json:"identity_strategy"`
	IdentityReferenceDefinitionKey string                                    `json:"identity_reference_definition_key"`
	FieldMappings                  []monitorFieldMappingRequest              `json:"field_mappings"`
	ConsumerBindings               []monitorDefinitionConsumerBindingRequest `json:"consumer_bindings"`
}

type monitorDefinitionExportItem struct {
	Key              string                              `json:"key"`
	PublishedVersion int                                 `json:"published_version"`
	Definition       monitorDefinitionPortableDefinition `json:"definition"`
}

type monitorDefinitionExportPackage struct {
	Schema      string                        `json:"schema"`
	Checksum    string                        `json:"checksum"`
	Definitions []monitorDefinitionExportItem `json:"definitions"`
}

type monitorFieldCatalogItem struct {
	FieldKey            string   `json:"field_key"`
	DisplayName         string   `json:"display_name"`
	ValueType           string   `json:"value_type"`
	Unit                string   `json:"unit"`
	Role                string   `json:"role"`
	DefinitionKeys      []string `json:"definition_keys"`
	PlatformVariableKey string   `json:"platform_variable_key"`
	MappingCount        int      `json:"mapping_count"`
	AvailableForMapping bool     `json:"available_for_mapping"`
	Inconsistent        bool     `json:"inconsistent"`
}

// ListMonitorFieldCatalog exposes the stable fields already used by editable
// definitions. It gives the UI a reusable vocabulary without restricting users
// to hard-coded job, node, or user fields.
func ListMonitorFieldCatalog(c *gin.Context) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load existing platform fields failed"})
		return
	}
	var mappings []models.MonitorFieldMapping
	if err := database.DB.Order("field_key, priority, id").Find(&mappings).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load monitor field catalog failed"})
		return
	}
	definitionKeys := map[uint]string{}
	var definitions []models.MonitorDefinition
	if err := database.DB.Select("id", "key").Find(&definitions).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load monitor field definitions failed"})
		return
	}
	for _, definition := range definitions {
		definitionKeys[definition.ID] = definition.Key
	}
	var platformFields []models.PlatformVariable
	if err := database.DB.Where("definition_source = ?", platformVariableDefinitionSource).Find(&platformFields).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load existing platform fields failed"})
		return
	}
	items := buildMonitorFieldCatalog(mappings, definitionKeys, platformFields)
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func buildMonitorFieldCatalog(mappings []models.MonitorFieldMapping, definitionKeys map[uint]string, variables []models.PlatformVariable) []monitorFieldCatalogItem {
	itemsByKey := map[string]*monitorFieldCatalogItem{}
	seenDefinitions := map[string]map[string]struct{}{}
	for _, variable := range variables {
		kind := platformVariableParameterKind(variable.Config)
		if kind != "object_field" && kind != "object_identity" {
			continue
		}
		valueType, reusable := monitorFieldTypeFromPlatformVariable(variable.ValueType)
		role := "attribute"
		if platformVariableParameterRole(variable.Config) == "identity" || kind == "object_identity" {
			role = "identity"
		}
		itemsByKey[variable.Key] = &monitorFieldCatalogItem{
			FieldKey: variable.Key, DisplayName: variable.Name, ValueType: valueType, Unit: variable.Unit,
			Role: role, PlatformVariableKey: variable.Key, AvailableForMapping: reusable,
		}
		seenDefinitions[variable.Key] = map[string]struct{}{}
	}
	for _, mapping := range mappings {
		item := itemsByKey[mapping.FieldKey]
		if item == nil {
			item = &monitorFieldCatalogItem{FieldKey: mapping.FieldKey, DisplayName: mapping.DisplayName, ValueType: mapping.ValueType, Unit: mapping.Unit, Role: mapping.Role, AvailableForMapping: true}
			itemsByKey[mapping.FieldKey] = item
			seenDefinitions[mapping.FieldKey] = map[string]struct{}{}
		} else if item.MappingCount == 0 && item.PlatformVariableKey != "" {
			if item.ValueType != mapping.ValueType || !monitorFieldRolesCompatible(item.Role, mapping.Role) || (item.Unit != "" && mapping.Unit != "" && item.Unit != mapping.Unit) {
				item.Inconsistent = true
			}
			// Existing platform fields only distinguish identity from a generic
			// field. Once a monitor definition uses the field, its more precise
			// dimension/attribute/value role becomes the catalog contract.
			if item.Role != "identity" {
				item.Role = mapping.Role
			}
			if item.Unit == "" {
				item.Unit = mapping.Unit
			}
		} else {
			if item.ValueType != mapping.ValueType || item.Role != mapping.Role || (item.Unit != "" && mapping.Unit != "" && item.Unit != mapping.Unit) {
				item.Inconsistent = true
			}
			if item.Unit == "" {
				item.Unit = mapping.Unit
			}
		}
		item.MappingCount++
		if key := definitionKeys[mapping.MonitorDefinitionID]; key != "" {
			seenDefinitions[mapping.FieldKey][key] = struct{}{}
		}
	}
	items := make([]monitorFieldCatalogItem, 0, len(itemsByKey))
	for key, item := range itemsByKey {
		for definitionKey := range seenDefinitions[key] {
			item.DefinitionKeys = append(item.DefinitionKeys, definitionKey)
		}
		sort.Strings(item.DefinitionKeys)
		items = append(items, *item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].FieldKey < items[j].FieldKey })
	return items
}

func monitorFieldTypeFromPlatformVariable(valueType string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(valueType)) {
	case "string", "enum":
		return "string", true
	case "number":
		return "number", true
	case "integer":
		return "integer", true
	case "boolean", "bool":
		return "boolean", true
	case "table":
		return "string_list", true
	default:
		return strings.ToLower(strings.TrimSpace(valueType)), false
	}
}

func monitorFieldRolesCompatible(catalogRole, mappingRole string) bool {
	if catalogRole == "identity" || mappingRole == "identity" {
		return catalogRole == mappingRole
	}
	return true
}

func ListMonitorDefinitions(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.MonitorDefinition{}).Preload("DataSource").Preload("FieldMappings").Preload("ConsumerBindings")
	keyword := strings.TrimSpace(c.Query("keyword"))
	if keyword != "" {
		query = query.Where("key ILIKE ? OR name ILIKE ?", "%"+keyword+"%", "%"+keyword+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count monitor definitions failed"})
		return
	}
	var items []models.MonitorDefinition
	if err := query.Order("id DESC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list monitor definitions failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func ExportPublishedMonitorDefinitions(c *gin.Context) {
	var definitions []models.MonitorDefinition
	if err := database.DB.Where("published_version_id IS NOT NULL AND enabled = ?", true).Order("key").Find(&definitions).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load published monitor definitions failed"})
		return
	}
	items := make([]monitorDefinitionExportItem, 0, len(definitions))
	for _, base := range definitions {
		item, mappings, version, err := loadPublishedMonitorDefinition(base.ID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("load published definition %s failed: %v", base.Key, err)})
			return
		}
		var source models.DataSource
		if err := database.DB.First(&source, item.DataSourceID).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": fmt.Sprintf("load data source for %s failed", item.Key)})
			return
		}
		items = append(items, monitorDefinitionExportItem{Key: item.Key, PublishedVersion: version.Version, Definition: monitorDefinitionPortableSnapshot(item, mappings, source)})
	}
	raw, err := json.Marshal(items)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "encode monitor definition export failed"})
		return
	}
	checksum := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	c.JSON(http.StatusOK, monitorDefinitionExportPackage{Schema: "ops-platform.monitor-definitions/v1", Checksum: checksum, Definitions: items})
}

func monitorDefinitionPortableSnapshot(item models.MonitorDefinition, mappings []models.MonitorFieldMapping, source models.DataSource) monitorDefinitionPortableDefinition {
	fieldMappings := make([]monitorFieldMappingRequest, 0, len(mappings))
	for _, mapping := range mappings {
		fieldMappings = append(fieldMappings, monitorFieldMappingRequest{FieldKey: mapping.FieldKey, DisplayName: mapping.DisplayName, SourceKind: mapping.SourceKind, SourceKey: mapping.SourceKey, ValueType: mapping.ValueType, Unit: mapping.Unit, Role: mapping.Role, Required: mapping.Required, UniqueKeyPart: mapping.UniqueKeyPart, MissingPolicy: mapping.MissingPolicy, DefaultValue: mapping.DefaultValue, IgnoredValues: append([]string(nil), mapping.IgnoredValues...), IgnoreWhen: append([]models.MonitorFieldCondition(nil), mapping.IgnoreWhen...), ConflictPolicy: mapping.ConflictPolicy, Priority: mapping.Priority})
	}
	bindings := make([]monitorDefinitionConsumerBindingRequest, 0, len(item.ConsumerBindings))
	for _, binding := range item.ConsumerBindings {
		bindings = append(bindings, monitorDefinitionConsumerBindingRequest{ConsumerKey: binding.ConsumerKey, Title: binding.Title, Enabled: binding.Enabled, Priority: binding.Priority})
	}
	return monitorDefinitionPortableDefinition{
		Key: item.Key, Name: item.Name, Description: item.Description,
		DataSource: monitorDefinitionPortableDataSource{DefinitionKey: source.DefinitionKey, Name: source.Name, Type: source.Type},
		SourceMode: item.SourceMode, MetricName: item.MetricName, Query: item.Query, Selector: item.Selector,
		SampleInterval: item.SampleInterval, StaleAfterSeconds: item.StaleAfterSeconds, RetentionSeconds: item.RetentionSeconds,
		MaxSeries: item.MaxSeries, MaxRetentionSamples: item.MaxRetentionSamples, SensitiveFieldsConfirmed: item.SensitiveFieldsConfirmed,
		StoragePolicy: item.StoragePolicy, IdentityStrategy: item.IdentityStrategy,
		IdentityReferenceDefinitionKey: monitorDefinitionReferenceKey(item.IdentityReferenceDefinitionID),
		FieldMappings:                  fieldMappings, ConsumerBindings: bindings,
	}
}

func monitorDefinitionReferenceKey(id *uint) string {
	if id == nil || *id == 0 {
		return ""
	}
	var definition models.MonitorDefinition
	if database.DB.Select("key").First(&definition, *id).Error != nil {
		return ""
	}
	return definition.Key
}

type monitorDefinitionPreparedImport struct {
	Item         monitorDefinitionExportItem
	DataSourceID uint
	ExistingID   uint
}

func PreviewMonitorDefinitionImport(c *gin.Context) {
	var payload monitorDefinitionExportPackage
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid monitor definition package"})
		return
	}
	plan, _, err := prepareMonitorDefinitionImport(payload)
	if err != nil {
		c.JSON(http.StatusBadRequest, plan)
		return
	}
	c.JSON(http.StatusOK, plan)
}

func ImportMonitorDefinitionsAsDrafts(c *gin.Context) {
	var payload monitorDefinitionExportPackage
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid monitor definition package"})
		return
	}
	plan, prepared, err := prepareMonitorDefinitionImport(payload)
	if err != nil {
		c.JSON(http.StatusBadRequest, plan)
		return
	}
	actor := c.GetString("username")
	created, updated := 0, 0
	err = database.DB.Transaction(func(tx *gorm.DB) error {
		idByKey := map[string]uint{}
		var existing []models.MonitorDefinition
		if err := tx.Find(&existing).Error; err != nil {
			return err
		}
		for _, definition := range existing {
			idByKey[definition.Key] = definition.ID
		}
		pending := append([]monitorDefinitionPreparedImport(nil), prepared...)
		for len(pending) > 0 {
			progress := false
			next := make([]monitorDefinitionPreparedImport, 0, len(pending))
			for _, entry := range pending {
				referenceKey := strings.TrimSpace(entry.Item.Definition.IdentityReferenceDefinitionKey)
				if referenceKey != "" && idByKey[referenceKey] == 0 {
					next = append(next, entry)
					continue
				}
				req := monitorDefinitionRequestFromPortable(entry.Item.Definition, entry.DataSourceID, idByKey[referenceKey])
				item, mappings, err := monitorDefinitionFromRequest(req)
				if err != nil {
					return fmt.Errorf("definition %s: %w", entry.Item.Key, err)
				}
				if existingID := idByKey[entry.Item.Key]; existingID > 0 {
					var current models.MonitorDefinition
					if err := tx.First(&current, existingID).Error; err != nil {
						return err
					}
					item.ID = existingID
					item.Enabled = current.Enabled
					if err := updateMonitorDefinition(tx, &item, mappings, actor); err != nil {
						return err
					}
					updated++
				} else {
					if err := createMonitorDefinition(tx, &item, mappings, actor); err != nil {
						return err
					}
					idByKey[entry.Item.Key] = item.ID
					created++
				}
				progress = true
			}
			if !progress {
				return fmt.Errorf("definition references cannot be resolved")
			}
			pending = next
		}
		return nil
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "import monitor definitions failed: " + err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "draft", "created": created, "updated": updated, "runtime_effect": "draft_only", "plan": plan})
}

func prepareMonitorDefinitionImport(payload monitorDefinitionExportPackage) (gin.H, []monitorDefinitionPreparedImport, error) {
	issues := []string{}
	if payload.Schema != "ops-platform.monitor-definitions/v1" {
		issues = append(issues, "unsupported package schema")
	}
	raw, err := json.Marshal(payload.Definitions)
	if err != nil {
		issues = append(issues, "cannot encode package definitions")
	}
	expectedChecksum := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	if payload.Checksum != expectedChecksum {
		issues = append(issues, "package checksum mismatch")
	}
	keys := map[string]struct{}{}
	for _, entry := range payload.Definitions {
		key := strings.TrimSpace(entry.Key)
		if key == "" || key != strings.TrimSpace(entry.Definition.Key) {
			issues = append(issues, "package item key must match definition key")
			continue
		}
		if _, exists := keys[key]; exists {
			issues = append(issues, "duplicate definition key: "+key)
		}
		keys[key] = struct{}{}
	}
	prepared := make([]monitorDefinitionPreparedImport, 0, len(payload.Definitions))
	planItems := make([]gin.H, 0, len(payload.Definitions))
	for _, entry := range payload.Definitions {
		definition := entry.Definition
		var source models.DataSource
		if database.DB.Where("definition_key = ?", strings.TrimSpace(definition.DataSource.DefinitionKey)).First(&source).Error != nil {
			issues = append(issues, fmt.Sprintf("definition %s: data source key %s not found", entry.Key, definition.DataSource.DefinitionKey))
			continue
		}
		if source.Type != "prometheus" {
			issues = append(issues, fmt.Sprintf("definition %s: data source must be prometheus", entry.Key))
			continue
		}
		referenceKey := strings.TrimSpace(definition.IdentityReferenceDefinitionKey)
		var referenceID uint
		if referenceKey != "" {
			var reference models.MonitorDefinition
			if database.DB.Where("key = ?", referenceKey).First(&reference).Error == nil {
				referenceID = reference.ID
			} else if _, included := keys[referenceKey]; !included {
				issues = append(issues, fmt.Sprintf("definition %s: identity reference %s not found", entry.Key, referenceKey))
				continue
			} else {
				referenceID = 1
			}
		}
		req := monitorDefinitionRequestFromPortable(definition, source.ID, referenceID)
		if _, _, err := monitorDefinitionFromRequest(req); err != nil {
			issues = append(issues, fmt.Sprintf("definition %s: %v", entry.Key, err))
			continue
		}
		var existing models.MonitorDefinition
		_ = database.DB.Where("key = ?", entry.Key).First(&existing).Error
		action := "create"
		if existing.ID > 0 {
			action = "update_draft"
		}
		prepared = append(prepared, monitorDefinitionPreparedImport{Item: entry, DataSourceID: source.ID, ExistingID: existing.ID})
		planItems = append(planItems, gin.H{"key": entry.Key, "action": action, "data_source_key": definition.DataSource.DefinitionKey, "identity_reference_definition_key": referenceKey, "published_runtime_unchanged": existing.PublishedVersionID != nil})
	}
	if monitorDefinitionPortableReferenceCycle(payload.Definitions) {
		issues = append(issues, "package contains a circular definition reference")
	}
	plan := gin.H{"valid": len(issues) == 0, "issues": issues, "schema": payload.Schema, "checksum": payload.Checksum, "definitions": len(payload.Definitions), "items": planItems, "runtime_effect": "draft_only"}
	if len(issues) > 0 {
		return plan, nil, fmt.Errorf("invalid monitor definition package")
	}
	return plan, prepared, nil
}

func monitorDefinitionRequestFromPortable(definition monitorDefinitionPortableDefinition, dataSourceID, referenceID uint) monitorDefinitionRequest {
	var reference *uint
	if strings.TrimSpace(definition.IdentityReferenceDefinitionKey) != "" {
		value := referenceID
		reference = &value
	}
	return monitorDefinitionRequest{Key: definition.Key, Name: definition.Name, Description: definition.Description, DataSourceID: dataSourceID, SourceMode: definition.SourceMode, MetricName: definition.MetricName, Query: definition.Query, Selector: definition.Selector, SampleInterval: definition.SampleInterval, StaleAfterSeconds: definition.StaleAfterSeconds, RetentionSeconds: definition.RetentionSeconds, MaxSeries: definition.MaxSeries, MaxRetentionSamples: definition.MaxRetentionSamples, SensitiveFieldsConfirmed: definition.SensitiveFieldsConfirmed, StoragePolicy: definition.StoragePolicy, IdentityStrategy: definition.IdentityStrategy, IdentityReferenceDefinitionID: reference, FieldMappings: definition.FieldMappings, ConsumerBindings: definition.ConsumerBindings}
}

func monitorDefinitionPortableReferenceCycle(items []monitorDefinitionExportItem) bool {
	nextByKey := map[string]string{}
	for _, item := range items {
		nextByKey[item.Key] = strings.TrimSpace(item.Definition.IdentityReferenceDefinitionKey)
	}
	for key := range nextByKey {
		seen := map[string]struct{}{}
		for current := key; current != ""; current = nextByKey[current] {
			if _, exists := seen[current]; exists {
				return true
			}
			seen[current] = struct{}{}
		}
	}
	return false
}

func CreateMonitorDefinition(c *gin.Context) {
	var req monitorDefinitionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid monitor definition"})
		return
	}
	item, mappings, err := monitorDefinitionFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := database.DB.Transaction(func(tx *gorm.DB) error { return createMonitorDefinition(tx, &item, mappings, c.GetString("username")) }); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create monitor definition failed"})
		return
	}
	_ = database.DB.Preload("DataSource").Preload("FieldMappings").Preload("ConsumerBindings").First(&item, item.ID).Error
	c.JSON(http.StatusCreated, item)
}

// UpdateMonitorDefinition keeps the current editable draft separate from every
// immutable version snapshot.  A change intentionally returns the definition
// to draft state; publishing remains an explicit, separately audited action.
func UpdateMonitorDefinition(c *gin.Context) {
	var req monitorDefinitionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid monitor definition"})
		return
	}
	item, mappings, err := monitorDefinitionFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	current, _, ok := loadMonitorDefinitionForAction(c)
	if !ok {
		return
	}
	item.ID = current.ID
	item.Status = "draft"
	item.Enabled = current.Enabled
	actor := c.GetString("username")
	if err := database.DB.Transaction(func(tx *gorm.DB) error { return updateMonitorDefinition(tx, &item, mappings, actor) }); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update monitor definition failed"})
		return
	}
	_ = database.DB.Preload("DataSource").Preload("FieldMappings").Preload("ConsumerBindings").First(&item, item.ID).Error
	c.JSON(http.StatusOK, item)
}

func PreviewMonitorDefinition(c *gin.Context) {
	var req monitorDefinitionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid monitor definition"})
		return
	}
	item, mappings, err := monitorDefinitionFromRequest(req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := syncDataSourceConfigProjection(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load data source config failed"})
		return
	}
	var source models.DataSource
	if err := database.DB.First(&source, item.DataSourceID).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "data source not found"})
		return
	}
	if source.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "data source must be prometheus"})
		return
	}
	query, err := monitorDefinitionQuery(item)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	result, err := queryPrometheus(c.Request.Context(), source, query)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": fmt.Sprintf("preview query failed: %v", err)})
		return
	}
	preview := make([]gin.H, 0, len(result.Data.Result))
	for _, sample := range result.Data.Result {
		mapped := mapMonitorDefinitionSampleWithRules(sample, mappings)
		preview = append(preview, gin.H{"labels": sample.Metric, "value": prometheusSampleValue(sample), "mapped": mapped.Fields, "rejected": mapped.Rejected, "conversion_errors": mapped.ConversionErrors, "defaulted_fields": mapped.DefaultedFields, "ignored_fields": mapped.IgnoredFields})
	}
	c.JSON(http.StatusOK, gin.H{"query": query, "samples": preview, "sample_count": len(preview)})
}

func ValidateMonitorDefinition(c *gin.Context) {
	item, mappings, ok := loadMonitorDefinitionForAction(c)
	if !ok {
		return
	}
	diagnostics := validateMonitorDefinition(c, item, mappings)
	storeMonitorPublishRun(item.ID, "validate", diagnostics, c.GetString("username"))
	c.JSON(http.StatusOK, diagnostics)
}

func PublishMonitorDefinition(c *gin.Context) {
	item, mappings, ok := loadMonitorDefinitionForAction(c)
	if !ok {
		return
	}
	diagnostics := validateMonitorDefinition(c, item, mappings)
	if diagnostics["valid"] != true {
		storeMonitorPublishRun(item.ID, "publish", diagnostics, c.GetString("username"))
		c.JSON(http.StatusBadRequest, diagnostics)
		return
	}
	actor := c.GetString("username")
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		var latest int
		_ = tx.Model(&models.MonitorDefinitionVersion{}).Where("monitor_definition_id = ?", item.ID).Select("COALESCE(MAX(version), 0)").Scan(&latest).Error
		if err := tx.Model(&models.MonitorDefinitionVersion{}).Where("monitor_definition_id = ? AND status = ?", item.ID, "published").Update("status", "superseded").Error; err != nil {
			return err
		}
		snapshot := monitorDefinitionSnapshot(item, mappings)
		version := models.MonitorDefinitionVersion{MonitorDefinitionID: item.ID, Version: latest + 1, Snapshot: snapshot, Status: "published", CreatedBy: actor}
		if err := tx.Create(&version).Error; err != nil {
			return err
		}
		if err := replaceMonitorDefinitionActiveConsumerBindings(tx, item.ID, item.ConsumerBindings); err != nil {
			return err
		}
		return tx.Model(&models.MonitorDefinition{}).Where("id = ?", item.ID).Updates(map[string]any{"status": "published", "enabled": true, "published_version_id": version.ID}).Error
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "publish monitor definition failed"})
		return
	}
	storeMonitorPublishRun(item.ID, "publish", diagnostics, actor)
	c.JSON(http.StatusOK, gin.H{"status": "published", "definition_id": item.ID, "diagnostics": diagnostics, "runtime_effect": "active_snapshot_switched"})
}

func ListMonitorDefinitionVersions(c *gin.Context) {
	item, _, ok := loadMonitorDefinitionForAction(c)
	if !ok {
		return
	}
	var versions []models.MonitorDefinitionVersion
	if err := database.DB.Where("monitor_definition_id = ?", item.ID).Order("version DESC").Find(&versions).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list monitor definition versions failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": versions, "total": len(versions), "published_version_id": item.PublishedVersionID})
}

// RollbackMonitorDefinition restores an immutable snapshot into the editable
// draft only. The currently published snapshot remains active until the user
// validates and explicitly publishes the restored draft.
func RollbackMonitorDefinition(c *gin.Context) {
	item, _, ok := loadMonitorDefinitionForAction(c)
	if !ok {
		return
	}
	versionNumber, err := strconv.Atoi(c.Param("version"))
	if err != nil || versionNumber < 1 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid monitor definition version"})
		return
	}
	var version models.MonitorDefinitionVersion
	if err := database.DB.Where("monitor_definition_id = ? AND version = ?", item.ID, versionNumber).First(&version).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "monitor definition version not found"})
		return
	}
	restored, mappings, err := monitorDefinitionFromSnapshot(item, version.Snapshot)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid version snapshot: " + err.Error()})
		return
	}
	restored.ID = item.ID
	restored.Enabled = item.Enabled
	restored.PublishedVersionID = item.PublishedVersionID
	actor := c.GetString("username")
	if err := database.DB.Transaction(func(tx *gorm.DB) error { return updateMonitorDefinition(tx, &restored, mappings, actor) }); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "restore monitor definition version failed"})
		return
	}
	diagnostics := gin.H{"valid": true, "restored_version": version.Version, "published_version_id": item.PublishedVersionID, "runtime_effect": "draft_only"}
	storeMonitorPublishRun(item.ID, "rollback", diagnostics, actor)
	c.JSON(http.StatusOK, gin.H{"status": "draft", "definition_id": item.ID, "restored_version": version.Version, "published_version_id": item.PublishedVersionID, "runtime_effect": "draft_only"})
}

func ListMonitorDefinitionDependencies(c *gin.Context) {
	item, _, ok := loadMonitorDefinitionForAction(c)
	if !ok {
		return
	}
	var items []models.MonitorDefinitionDependency
	if err := database.DB.Where("monitor_definition_id = ?", item.ID).Order("direction, target_type, target_key").Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list monitor definition dependencies failed"})
		return
	}
	activeItems := []models.MonitorDefinitionDependency{}
	var activeVersion *models.MonitorDefinitionVersion
	if item.PublishedVersionID != nil {
		active, mappings, version, err := loadPublishedMonitorDefinition(item.ID)
		if err == nil {
			activeItems = monitorDefinitionDependencyProjection(active, mappings)
			activeVersion = &version
		}
	}
	appendMonitorDefinitionReverseDependencies(item.ID, &items, &activeItems)
	c.JSON(http.StatusOK, gin.H{"items": items, "draft_items": items, "active_items": activeItems, "total": len(items), "active_version": activeVersion})
}

func monitorDefinitionDependencyProjection(item models.MonitorDefinition, mappings []models.MonitorFieldMapping) []models.MonitorDefinitionDependency {
	dependencies := []models.MonitorDefinitionDependency{{MonitorDefinitionID: item.ID, Direction: "upstream", TargetType: "data_source", TargetKey: fmt.Sprint(item.DataSourceID), Title: "Prometheus 数据源"}}
	if item.IdentityReferenceDefinitionID != nil && *item.IdentityReferenceDefinitionID > 0 {
		dependencies = append(dependencies, models.MonitorDefinitionDependency{MonitorDefinitionID: item.ID, Direction: "upstream", TargetType: "monitor_definition", TargetKey: fmt.Sprint(*item.IdentityReferenceDefinitionID), Title: "作业身份基础定义"})
	}
	for _, mapping := range mappings {
		dependencies = append(dependencies, models.MonitorDefinitionDependency{MonitorDefinitionID: item.ID, Direction: "downstream", TargetType: "platform_field", TargetKey: mapping.FieldKey, Title: mapping.DisplayName, Metadata: models.JSONB{"role": mapping.Role, "source_kind": mapping.SourceKind, "source_key": mapping.SourceKey}})
	}
	for _, binding := range item.ConsumerBindings {
		dependencies = append(dependencies, models.MonitorDefinitionDependency{MonitorDefinitionID: item.ID, Direction: "downstream", TargetType: "consumer", TargetKey: binding.ConsumerKey, Title: binding.Title, Metadata: models.JSONB{"enabled": binding.Enabled, "priority": binding.Priority}})
	}
	return dependencies
}

func appendMonitorDefinitionReverseDependencies(id uint, draftItems, activeItems *[]models.MonitorDefinitionDependency) {
	targetKey := fmt.Sprint(id)
	var draftDependents []models.MonitorDefinitionDependency
	_ = database.DB.Where("target_type = ? AND target_key = ?", "monitor_definition", targetKey).Find(&draftDependents).Error
	for _, dependency := range draftDependents {
		if dependency.MonitorDefinitionID == id {
			continue
		}
		*draftItems = append(*draftItems, models.MonitorDefinitionDependency{MonitorDefinitionID: id, Direction: "downstream", TargetType: "monitor_definition", TargetKey: fmt.Sprint(dependency.MonitorDefinitionID), Title: "依赖此定义的草稿"})
	}
	var definitions []models.MonitorDefinition
	_ = database.DB.Where("published_version_id IS NOT NULL AND id <> ?", id).Find(&definitions).Error
	for _, definition := range definitions {
		active, _, _, err := loadPublishedMonitorDefinition(definition.ID)
		if err != nil || active.IdentityReferenceDefinitionID == nil || *active.IdentityReferenceDefinitionID != id {
			continue
		}
		*activeItems = append(*activeItems, models.MonitorDefinitionDependency{MonitorDefinitionID: id, Direction: "downstream", TargetType: "monitor_definition", TargetKey: fmt.Sprint(definition.ID), Title: active.Name})
	}
}

func ListMonitorDefinitionRuns(c *gin.Context) {
	item, _, ok := loadMonitorDefinitionForAction(c)
	if !ok {
		return
	}
	var items []models.MonitorPublishRun
	if err := database.DB.Where("monitor_definition_id = ?", item.ID).Order("created_at DESC").Limit(100).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list monitor definition runs failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func GetMonitorDefinitionDualReadSummary(c *gin.Context) {
	item, _, ok := loadMonitorDefinitionForAction(c)
	if !ok {
		return
	}
	var runs []models.MonitorPublishRun
	if err := database.DB.Where("monitor_definition_id = ? AND action = ?", item.ID, "dual_read").Order("created_at DESC").Limit(100).Find(&runs).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load dual-read summary failed"})
		return
	}
	summary := gin.H{"total_runs": len(runs), "successful_runs": 0, "abnormal_runs": 0, "matched": 0, "mismatched": 0, "missing_in_platform": 0, "missing_in_definition": 0, "legacy_sticky_node_values": 0, "latest_run_at": nil, "latest_abnormal_at": nil}
	for index, run := range runs {
		if index == 0 {
			summary["latest_run_at"] = run.CreatedAt
		}
		matched, _ := run.Diagnostics["matched"].(float64)
		mismatched, _ := run.Diagnostics["mismatched"].(float64)
		missing, _ := run.Diagnostics["missing_in_platform"].(float64)
		missingDefinition, _ := run.Diagnostics["missing_in_definition"].(float64)
		legacyStickyNodes, _ := run.Diagnostics["legacy_sticky_node_values"].(float64)
		summary["matched"] = summary["matched"].(int) + int(matched)
		summary["mismatched"] = summary["mismatched"].(int) + int(mismatched)
		summary["missing_in_platform"] = summary["missing_in_platform"].(int) + int(missing)
		summary["missing_in_definition"] = summary["missing_in_definition"].(int) + int(missingDefinition)
		summary["legacy_sticky_node_values"] = summary["legacy_sticky_node_values"].(int) + int(legacyStickyNodes)
		abnormal := run.Status != "success" || mismatched > 0 || missing > 0 || missingDefinition > 0
		if abnormal {
			summary["abnormal_runs"] = summary["abnormal_runs"].(int) + 1
			if summary["latest_abnormal_at"] == nil {
				summary["latest_abnormal_at"] = run.CreatedAt
			}
		} else {
			summary["successful_runs"] = summary["successful_runs"].(int) + 1
		}
	}
	c.JSON(http.StatusOK, summary)
}

func PreviewMonitorDefinitionRuntimeRows(c *gin.Context) {
	draft, _, ok := loadMonitorDefinitionForAction(c)
	if !ok {
		return
	}
	item, mappings, version, err := loadPublishedMonitorDefinition(draft.ID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	evaluation, err := evaluateMonitorDefinitionRuntime(c.Request.Context(), item, mappings)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	rows := evaluation.Rows
	if len(rows) > 100 {
		rows = rows[:100]
	}
	c.JSON(http.StatusOK, gin.H{"mode": "published_definition_runtime_preview", "runtime_effect": "active_snapshot_read", "definition_id": item.ID, "published_version": version.Version, "published_version_id": version.ID, "query": evaluation.Query, "total_samples": evaluation.TotalSamples, "stable_rows": len(evaluation.Rows), "identity_strategy": item.IdentityStrategy, "identity_reference_definition_id": item.IdentityReferenceDefinitionID, "normalized_identities": evaluation.NormalizedIdentities, "unresolved_identities": evaluation.UnresolvedIdentities, "ignored_array_summaries": evaluation.IgnoredArraySummaries, "duplicate_identities": evaluation.DuplicateIdentities, "conflicting_identities": evaluation.ConflictingIdentities, "resolved_conflicts": evaluation.ResolvedConflicts, "rejected_samples": evaluation.RejectedSamples, "conversion_errors": evaluation.ConversionErrors, "defaulted_fields": evaluation.DefaultedFields, "ignored_fields": evaluation.IgnoredFields, "rows": rows})
}

type monitorDefinitionRuntimeRow struct {
	Identity string         `json:"identity"`
	Fields   map[string]any `json:"fields"`
}

type monitorDefinitionRuntimeEvaluation struct {
	Query                 string
	TotalSamples          int
	NormalizedIdentities  int
	UnresolvedIdentities  int
	IgnoredArraySummaries int
	DuplicateIdentities   int
	ConflictingIdentities int
	ResolvedConflicts     int
	RejectedSamples       int
	ConversionErrors      int
	DefaultedFields       int
	IgnoredFields         int
	Rows                  []monitorDefinitionRuntimeRow
}

func evaluateMonitorDefinitionRuntime(ctx context.Context, item models.MonitorDefinition, mappings []models.MonitorFieldMapping) (monitorDefinitionRuntimeEvaluation, error) {
	evaluation := monitorDefinitionRuntimeEvaluation{}
	if item.Status != "published" {
		return evaluation, fmt.Errorf("runtime evaluation requires a published definition")
	}
	if err := syncDataSourceConfigProjection(); err != nil {
		return evaluation, fmt.Errorf("load data source config failed")
	}
	var source models.DataSource
	if err := database.DB.First(&source, item.DataSourceID).Error; err != nil || source.Type != "prometheus" {
		return evaluation, fmt.Errorf("data source must be prometheus")
	}
	query, err := monitorDefinitionQuery(item)
	if err != nil {
		return evaluation, err
	}
	result, err := queryPrometheus(ctx, source, query)
	if err != nil {
		return evaluation, fmt.Errorf("runtime query failed: %v", err)
	}
	evaluation.Query = query
	evaluation.TotalSamples = len(result.Data.Result)
	evaluation.Rows = make([]monitorDefinitionRuntimeRow, 0, len(result.Data.Result))
	aliases := map[string]string{}
	if item.IdentityStrategy == "array_display_id" {
		aliases, err = loadMonitorDefinitionIdentityAliases(ctx, item)
		if err != nil {
			return evaluation, fmt.Errorf("load identity reference failed: %v", err)
		}
	}
	fieldsByIdentity := map[string]map[string]any{}
	rowIndexByIdentity := map[string]int{}
	for _, sample := range result.Data.Result {
		mappedResult := mapMonitorDefinitionSampleWithRules(sample, mappings)
		evaluation.ConversionErrors += mappedResult.ConversionErrors
		evaluation.DefaultedFields += mappedResult.DefaultedFields
		evaluation.IgnoredFields += mappedResult.IgnoredFields
		if mappedResult.Rejected {
			evaluation.RejectedSamples++
			continue
		}
		mapped := mappedResult.Text
		if item.IdentityStrategy == "array_source_id" {
			if strings.TrimSpace(mapped["job.id"]) == "" {
				evaluation.UnresolvedIdentities++
				continue
			}
			if normalizeMonitorDefinitionArraySource(mapped) {
				evaluation.NormalizedIdentities++
				mappedResult.Fields["job.id"] = mapped["job.id"]
			}
		} else if item.IdentityStrategy == "array_display_id" {
			rawJobID := strings.TrimSpace(mapped["job.id"])
			if rawJobID == "" {
				evaluation.UnresolvedIdentities++
				continue
			}
			clusterCode := strings.TrimSpace(mapped["cluster.code"])
			if stableJobID, exists := aliases[monitorDefinitionIdentityKey(clusterCode, rawJobID)]; exists {
				if stableJobID != rawJobID {
					evaluation.NormalizedIdentities++
				}
				mapped["job.id"] = stableJobID
				mappedResult.Fields["job.id"] = stableJobID
			} else if monitorDefinitionAggregateArrayJobID(rawJobID) {
				evaluation.IgnoredArraySummaries++
				continue
			} else if strings.Contains(rawJobID, "_") {
				evaluation.UnresolvedIdentities++
			}
		}
		identity := monitorDefinitionRuntimeIdentity(mapped, mappings)
		if identity == "" {
			evaluation.UnresolvedIdentities++
			continue
		}
		if previous, exists := fieldsByIdentity[identity]; exists {
			evaluation.DuplicateIdentities++
			rejected, conflicts := mergeMonitorDefinitionFields(previous, mappedResult.Fields, mappings)
			if rejected {
				evaluation.ConflictingIdentities++
			} else {
				evaluation.ResolvedConflicts += conflicts
				evaluation.Rows[rowIndexByIdentity[identity]].Fields = previous
			}
			continue
		}
		fieldsByIdentity[identity] = mappedResult.Fields
		rowIndexByIdentity[identity] = len(evaluation.Rows)
		evaluation.Rows = append(evaluation.Rows, monitorDefinitionRuntimeRow{Identity: identity, Fields: mappedResult.Fields})
	}
	return evaluation, nil
}

func monitorDefinitionRuntimeIdentity(fields map[string]string, mappings []models.MonitorFieldMapping) string {
	parts := make([]string, 0)
	keys := make([]string, 0)
	for _, mapping := range mappings {
		if !mapping.UniqueKeyPart {
			continue
		}
		value := strings.TrimSpace(fields[mapping.FieldKey])
		if value == "" {
			return ""
		}
		keys = append(keys, mapping.FieldKey)
		parts = append(parts, mapping.FieldKey+"="+value)
	}
	if len(parts) == 0 {
		for _, mapping := range mappings {
			if mapping.Role != "identity" {
				continue
			}
			value := strings.TrimSpace(fields[mapping.FieldKey])
			if value != "" {
				parts = append(parts, mapping.FieldKey+"="+value)
			}
		}
	}
	if len(keys) == 2 && keys[0] == "cluster.code" && keys[1] == "job.id" {
		return strings.TrimSpace(fields["cluster.code"]) + ":" + strings.TrimSpace(fields["job.id"])
	}
	return strings.Join(parts, "|")
}

func MaterializeMonitorDefinition(c *gin.Context) {
	draft, _, ok := loadMonitorDefinitionForAction(c)
	if !ok {
		return
	}
	item, mappings, version, err := loadPublishedMonitorDefinition(draft.ID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	evaluation, err := evaluateMonitorDefinitionRuntime(c.Request.Context(), item, mappings)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if evaluation.UnresolvedIdentities > 0 || evaluation.ConflictingIdentities > 0 || evaluation.RejectedSamples > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "runtime result contains rejected, unresolved or conflicting samples", "rejected_samples": evaluation.RejectedSamples, "conversion_errors": evaluation.ConversionErrors, "unresolved_identities": evaluation.UnresolvedIdentities, "conflicting_identities": evaluation.ConflictingIdentities})
		return
	}
	now := time.Now()
	expiresAt, err := storeMonitorDefinitionEvaluation(item, evaluation, now)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "store materialized definition results failed"})
		return
	}
	diagnostics := gin.H{"stable_rows": len(evaluation.Rows), "normalized_identities": evaluation.NormalizedIdentities, "ignored_array_summaries": evaluation.IgnoredArraySummaries, "duplicate_identities": evaluation.DuplicateIdentities, "resolved_conflicts": evaluation.ResolvedConflicts, "defaulted_fields": evaluation.DefaultedFields, "ignored_fields": evaluation.IgnoredFields, "storage_policy": item.StoragePolicy}
	_ = database.DB.Create(&models.MonitorPublishRun{MonitorDefinitionID: item.ID, Action: "materialize", Status: "success", Diagnostics: models.JSONB(diagnostics), Actor: c.GetString("username")}).Error
	c.JSON(http.StatusOK, gin.H{"status": "stored", "definition_id": item.ID, "published_version": version.Version, "published_version_id": version.ID, "stored_rows": len(evaluation.Rows), "storage_policy": item.StoragePolicy, "sampled_at": now, "expires_at": expiresAt})
}

func storeMonitorDefinitionEvaluation(item models.MonitorDefinition, evaluation monitorDefinitionRuntimeEvaluation, now time.Time) (time.Time, error) {
	currentExpiresAt := now.Add(time.Duration(item.StaleAfterSeconds) * time.Second)
	sampleExpiresAt := now.Add(time.Duration(item.RetentionSeconds) * time.Second)
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		for _, row := range evaluation.Rows {
			fields := monitorDefinitionFieldsJSON(row.Fields)
			current := models.MonitorDefinitionCurrent{MonitorDefinitionID: item.ID, Identity: row.Identity, Fields: fields, SampledAt: now, ExpiresAt: currentExpiresAt}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "monitor_definition_id"}, {Name: "identity"}}, DoUpdates: clause.AssignmentColumns([]string{"fields", "sampled_at", "expires_at", "updated_at"})}).Create(&current).Error; err != nil {
				return err
			}
			if item.StoragePolicy == "history" {
				if err := tx.Create(&models.MonitorDefinitionSample{MonitorDefinitionID: item.ID, Identity: row.Identity, Fields: fields, SampledAt: now, ExpiresAt: sampleExpiresAt}).Error; err != nil {
					return err
				}
			}
		}
		if err := tx.Where("monitor_definition_id = ? AND sampled_at < ?", item.ID, now).Delete(&models.MonitorDefinitionCurrent{}).Error; err != nil {
			return err
		}
		return tx.Where("expires_at < ?", now).Delete(&models.MonitorDefinitionSample{}).Error
	})
	return currentExpiresAt, err
}

func MaterializePublishedMonitorDefinitions(ctx context.Context, definitionIDs []uint, actor string) (gin.H, error) {
	query := database.DB.Where("published_version_id IS NOT NULL AND enabled = ?", true).Order("id")
	if len(definitionIDs) > 0 {
		query = query.Where("id IN ?", definitionIDs)
	}
	var definitions []models.MonitorDefinition
	if err := query.Find(&definitions).Error; err != nil {
		return nil, err
	}
	storedDefinitions := 0
	storedRows := 0
	skippedDefinitions := 0
	errors := []string{}
	for _, item := range definitions {
		item, mappings, version, err := loadPublishedMonitorDefinition(item.ID)
		if err != nil {
			errors = append(errors, fmt.Sprintf("definition %d: load published snapshot failed: %v", item.ID, err))
			storeMonitorMaterializeFailure(item.ID, actor, version, err)
			continue
		}
		if !monitorDefinitionCollectionDue(item, version, time.Now()) {
			skippedDefinitions++
			continue
		}
		evaluation, err := evaluateMonitorDefinitionRuntime(ctx, item, mappings)
		if err != nil {
			errors = append(errors, fmt.Sprintf("definition %d: %v", item.ID, err))
			storeMonitorMaterializeFailure(item.ID, actor, version, err)
			continue
		}
		if evaluation.UnresolvedIdentities > 0 || evaluation.ConflictingIdentities > 0 || evaluation.RejectedSamples > 0 {
			err := fmt.Errorf("rejected=%d conversion_errors=%d unresolved=%d conflicting=%d", evaluation.RejectedSamples, evaluation.ConversionErrors, evaluation.UnresolvedIdentities, evaluation.ConflictingIdentities)
			errors = append(errors, fmt.Sprintf("definition %d: %v", item.ID, err))
			storeMonitorMaterializeFailure(item.ID, actor, version, err)
			continue
		}
		now := time.Now()
		if _, err := storeMonitorDefinitionEvaluation(item, evaluation, now); err != nil {
			errors = append(errors, fmt.Sprintf("definition %d: store failed: %v", item.ID, err))
			storeMonitorMaterializeFailure(item.ID, actor, version, err)
			continue
		}
		diagnostics := models.JSONB{"stable_rows": len(evaluation.Rows), "normalized_identities": evaluation.NormalizedIdentities, "ignored_array_summaries": evaluation.IgnoredArraySummaries, "storage_policy": item.StoragePolicy, "published_version": version.Version, "published_version_id": version.ID}
		_ = database.DB.Create(&models.MonitorPublishRun{MonitorDefinitionID: item.ID, Action: "materialize", Status: "success", Diagnostics: diagnostics, Actor: actor}).Error
		storedDefinitions++
		storedRows += len(evaluation.Rows)
	}
	_ = database.DB.Where("expires_at < ?", time.Now()).Delete(&models.MonitorDefinitionCurrent{}).Error
	result := gin.H{"definitions": len(definitions), "stored_definitions": storedDefinitions, "skipped_definitions": skippedDefinitions, "stored_rows": storedRows, "errors": errors}
	if len(errors) > 0 {
		return result, fmt.Errorf("%d monitor definitions failed materialization", len(errors))
	}
	return result, nil
}

func monitorDefinitionCollectionDue(item models.MonitorDefinition, version models.MonitorDefinitionVersion, now time.Time) bool {
	if item.SampleInterval <= 0 {
		return true
	}
	var run models.MonitorPublishRun
	err := database.DB.Where("monitor_definition_id = ? AND action = ? AND status = ?", item.ID, "materialize", "success").Order("created_at DESC").First(&run).Error
	if err != nil {
		return true
	}
	if runVersionID, ok := monitorDefinitionDiagnosticUint(run.Diagnostics["published_version_id"]); !ok || runVersionID != version.ID {
		return true
	}
	return !now.Before(run.CreatedAt.Add(time.Duration(item.SampleInterval) * time.Second))
}

func monitorDefinitionDiagnosticUint(value any) (uint, bool) {
	switch typed := value.(type) {
	case float64:
		return uint(typed), typed > 0
	case int:
		return uint(typed), typed > 0
	case uint:
		return typed, typed > 0
	case string:
		parsed, err := strconv.ParseUint(typed, 10, 64)
		return uint(parsed), err == nil && parsed > 0
	default:
		return 0, false
	}
}

func storeMonitorMaterializeFailure(definitionID uint, actor string, version models.MonitorDefinitionVersion, failure error) {
	diagnostics := models.JSONB{"error": failure.Error()}
	if version.ID > 0 {
		diagnostics["published_version"] = version.Version
		diagnostics["published_version_id"] = version.ID
	}
	_ = database.DB.Create(&models.MonitorPublishRun{MonitorDefinitionID: definitionID, Action: "materialize", Status: "failed", Diagnostics: diagnostics, Actor: actor}).Error
}

func ListMonitorDefinitionCurrentRows(c *gin.Context) {
	item, _, ok := loadMonitorDefinitionForAction(c)
	if !ok {
		return
	}
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.MonitorDefinitionCurrent{}).Where("monitor_definition_id = ? AND expires_at > ?", item.ID, time.Now())
	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count materialized rows failed"})
		return
	}
	var rows []models.MonitorDefinitionCurrent
	if err := query.Order("identity").Limit(pageSize).Offset((page - 1) * pageSize).Find(&rows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load materialized rows failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": rows, "total": total, "page": page, "page_size": pageSize})
}

func monitorDefinitionFieldsJSON(fields map[string]any) models.JSONB {
	result := models.JSONB{}
	for key, value := range fields {
		result[key] = value
	}
	return result
}

func monitorDefinitionFieldsEqual(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

func normalizeMonitorDefinitionArraySource(fields map[string]string) bool {
	jobID := strings.TrimSpace(fields["job.id"])
	arrayJobID := strings.TrimSpace(fields["job.array_job_id"])
	arrayTaskID := strings.TrimSpace(fields["job.array_task_id"])
	if jobID == "" || arrayJobID == "" || arrayTaskID == "" || jobID != arrayJobID {
		return false
	}
	fields["job.id"] = arrayJobID + "_" + arrayTaskID
	return true
}

func monitorDefinitionAggregateArrayJobID(jobID string) bool {
	jobID = strings.TrimSpace(jobID)
	marker := strings.LastIndex(jobID, "_[")
	return marker > 0 && strings.HasSuffix(jobID, "]")
}

func loadMonitorDefinitionIdentityAliases(ctx context.Context, item models.MonitorDefinition) (map[string]string, error) {
	if item.IdentityReferenceDefinitionID == nil || *item.IdentityReferenceDefinitionID == 0 {
		return nil, fmt.Errorf("identity reference definition is required")
	}
	if *item.IdentityReferenceDefinitionID == item.ID {
		return nil, fmt.Errorf("identity reference definition cannot reference itself")
	}
	reference, mappings, _, err := loadPublishedMonitorDefinition(*item.IdentityReferenceDefinitionID)
	if err != nil || !reference.Enabled {
		return nil, fmt.Errorf("identity reference definition must have an active published version")
	}
	byField := map[string]models.MonitorFieldMapping{}
	for _, mapping := range mappings {
		byField[mapping.FieldKey] = mapping
	}
	for _, field := range []string{"cluster.code", "job.id", "job.array_job_id", "job.array_task_id"} {
		if _, exists := byField[field]; !exists {
			return nil, fmt.Errorf("identity reference is missing field mapping %s", field)
		}
	}
	var source models.DataSource
	if err := database.DB.First(&source, reference.DataSourceID).Error; err != nil || source.Type != "prometheus" {
		return nil, fmt.Errorf("identity reference data source must be prometheus")
	}
	query, err := monitorDefinitionQuery(reference)
	if err != nil {
		return nil, err
	}
	result, err := queryPrometheus(ctx, source, query)
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]string, 0, len(result.Data.Result))
	for _, sample := range result.Data.Result {
		mapped := mapMonitorDefinitionSampleWithRules(sample, mappings)
		if !mapped.Rejected {
			rows = append(rows, mapped.Text)
		}
	}
	return buildMonitorDefinitionIdentityAliases(rows)
}

func buildMonitorDefinitionIdentityAliases(rows []map[string]string) (map[string]string, error) {
	aliases := map[string]string{}
	for _, row := range rows {
		clusterCode := strings.TrimSpace(row["cluster.code"])
		sourceJobID := strings.TrimSpace(row["job.id"])
		if clusterCode == "" || sourceJobID == "" {
			continue
		}
		// Scheduler info can expose an aggregate array summary (for example,
		// 1252544_[24]) alongside the concrete task (1252544_24). The summary
		// is not a task identity and must not claim the task's display alias;
		// otherwise it conflicts with the concrete row and blocks every
		// array-display consumer that uses this identity reference.
		if monitorDefinitionAggregateArrayJobID(sourceJobID) {
			continue
		}
		arrayJobID := strings.TrimSpace(row["job.array_job_id"])
		arrayTaskID := strings.TrimSpace(row["job.array_task_id"])
		stableJobID := strings.TrimSpace(row["job.internal_id"])
		if stableJobID == "" {
			stableJobID = sourceJobID
		}
		candidates := []string{sourceJobID}
		if stableJobID != sourceJobID {
			candidates = append(candidates, stableJobID)
		}
		if arrayJobID != "" && arrayTaskID != "" {
			displayJobID := arrayJobID + "_" + arrayTaskID
			// Some scheduler-side metrics expose the array parent as job_id
			// until a concrete child ID is available.  Keeping that parent as
			// the canonical ID would merge every task in the array.  Preserve
			// the display ID in that case; a real child ID from a higher-priority
			// node source remains canonical when present.
			canonicalFields := map[string]string{"job.id": sourceJobID, "job.array_job_id": arrayJobID, "job.array_task_id": arrayTaskID}
			if stableJobID == sourceJobID && normalizeMonitorDefinitionArraySource(canonicalFields) {
				stableJobID = canonicalFields["job.id"]
				candidates = []string{displayJobID}
			} else {
				candidates = append(candidates, displayJobID)
			}
		}
		for _, candidate := range candidates {
			key := monitorDefinitionIdentityKey(clusterCode, candidate)
			if previous, exists := aliases[key]; exists && previous != stableJobID {
				return nil, fmt.Errorf("identity alias %s:%s maps to both %s and %s", clusterCode, candidate, previous, stableJobID)
			}
			aliases[key] = stableJobID
		}
	}
	return aliases, nil
}

func monitorDefinitionIdentityKey(clusterCode, jobID string) string {
	return strings.TrimSpace(clusterCode) + "\x00" + strings.TrimSpace(jobID)
}

func loadMonitorDefinitionForAction(c *gin.Context) (models.MonitorDefinition, []models.MonitorFieldMapping, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid monitor definition id"})
		return models.MonitorDefinition{}, nil, false
	}
	var item models.MonitorDefinition
	if err := database.DB.First(&item, uint(id)).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "monitor definition not found"})
		return models.MonitorDefinition{}, nil, false
	}
	var mappings []models.MonitorFieldMapping
	if err := database.DB.Where("monitor_definition_id = ?", item.ID).Order("priority, id").Find(&mappings).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load monitor field mappings failed"})
		return models.MonitorDefinition{}, nil, false
	}
	if err := database.DB.Where("monitor_definition_id = ?", item.ID).Order("priority, id").Find(&item.ConsumerBindings).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load monitor definition consumer bindings failed"})
		return models.MonitorDefinition{}, nil, false
	}
	return item, mappings, true
}

func monitorDefinitionFromSnapshot(base models.MonitorDefinition, snapshot models.JSONB) (models.MonitorDefinition, []models.MonitorFieldMapping, error) {
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return models.MonitorDefinition{}, nil, err
	}
	var request monitorDefinitionRequest
	if err := json.Unmarshal(raw, &request); err != nil {
		return models.MonitorDefinition{}, nil, err
	}
	// Versions created before the full snapshot schema was introduced did not
	// persist these immutable source fields. They are filled from the definition
	// row solely to permit the one-time migration to a complete new version.
	if request.Key == "" {
		request.Key = base.Key
	}
	if request.Name == "" {
		request.Name = base.Name
	}
	if request.Description == "" {
		request.Description = base.Description
	}
	if request.DataSourceID == 0 {
		request.DataSourceID = base.DataSourceID
	}
	item, mappings, err := monitorDefinitionFromRequest(request)
	item.ID = base.ID
	return item, mappings, err
}

// loadPublishedMonitorDefinition resolves runtime configuration exclusively
// from the immutable active version. Mutable draft columns are deliberately
// ignored except for the definition ID and operational enabled switch.
func loadPublishedMonitorDefinition(id uint) (models.MonitorDefinition, []models.MonitorFieldMapping, models.MonitorDefinitionVersion, error) {
	var base models.MonitorDefinition
	if err := database.DB.First(&base, id).Error; err != nil {
		return base, nil, models.MonitorDefinitionVersion{}, fmt.Errorf("monitor definition not found")
	}
	if base.PublishedVersionID == nil || *base.PublishedVersionID == 0 {
		return base, nil, models.MonitorDefinitionVersion{}, fmt.Errorf("monitor definition has no active published version")
	}
	var version models.MonitorDefinitionVersion
	if err := database.DB.Where("id = ? AND monitor_definition_id = ?", *base.PublishedVersionID, id).First(&version).Error; err != nil {
		return base, nil, version, fmt.Errorf("active published version not found")
	}
	item, mappings, err := monitorDefinitionFromSnapshot(base, version.Snapshot)
	if err != nil {
		return base, nil, version, err
	}
	item.Status = "published"
	item.Enabled = base.Enabled
	item.PublishedVersionID = base.PublishedVersionID
	return item, mappings, version, nil
}

func validateMonitorDefinition(c *gin.Context, item models.MonitorDefinition, mappings []models.MonitorFieldMapping) gin.H {
	issues := []string{}
	if err := syncPlatformVariableConfigProjection(); err != nil {
		issues = append(issues, "load existing platform fields failed")
	} else {
		issues = append(issues, monitorDefinitionFieldCatalogIssues(item.ID, mappings)...)
	}
	if item.IdentityStrategy == "array_display_id" {
		if item.IdentityReferenceDefinitionID == nil || *item.IdentityReferenceDefinitionID == 0 {
			issues = append(issues, "identity reference definition is required")
		} else if *item.IdentityReferenceDefinitionID == item.ID {
			issues = append(issues, "identity reference definition cannot reference itself")
		} else {
			var reference models.MonitorDefinition
			if err := database.DB.First(&reference, *item.IdentityReferenceDefinitionID).Error; err != nil {
				issues = append(issues, "identity reference definition not found")
			} else if reference.PublishedVersionID == nil || !reference.Enabled {
				issues = append(issues, "identity reference definition must have an active published version")
			}
			if monitorDefinitionReferenceCycle(item) {
				issues = append(issues, "identity reference creates a circular definition dependency")
			}
		}
	}
	query, err := monitorDefinitionQuery(item)
	if err != nil {
		issues = append(issues, err.Error())
	}
	if err := syncDataSourceConfigProjection(); err != nil {
		issues = append(issues, "load data source config failed")
	}
	var source models.DataSource
	if len(issues) == 0 && database.DB.First(&source, item.DataSourceID).Error != nil {
		issues = append(issues, "data source not found")
	}
	if len(issues) == 0 && source.Type != "prometheus" {
		issues = append(issues, "data source must be prometheus")
	}
	var result PrometheusQueryResponse
	if len(issues) == 0 {
		result, err = queryPrometheus(c.Request.Context(), source, query)
		if err != nil {
			issues = append(issues, fmt.Sprintf("preview query failed: %v", err))
		}
	}
	unique := map[string]map[string]any{}
	missing := map[string]int{}
	conversionErrors := 0
	rejectedSamples := 0
	defaultedFields := 0
	ignoredFields := 0
	duplicateSamples := 0
	resolvedConflicts := 0
	cardinalityValues := map[string]map[string]struct{}{}
	for _, mapping := range mappings {
		cardinalityValues[mapping.FieldKey] = map[string]struct{}{}
	}
	for _, sample := range result.Data.Result {
		mapped := mapMonitorDefinitionSampleWithRules(sample, mappings)
		conversionErrors += mapped.ConversionErrors
		defaultedFields += mapped.DefaultedFields
		ignoredFields += mapped.IgnoredFields
		if mapped.Rejected {
			rejectedSamples++
		}
		for _, mapping := range mappings {
			value, exists := mapped.Text[mapping.FieldKey]
			if (mapping.Required || mapping.UniqueKeyPart || mapping.MissingPolicy == "reject") && !exists {
				missing[mapping.FieldKey]++
			}
			if exists {
				cardinalityValues[mapping.FieldKey][value] = struct{}{}
			}
		}
		if mapped.Rejected {
			continue
		}
		if item.IdentityStrategy == "array_source_id" {
			normalizeMonitorDefinitionArraySource(mapped.Text)
			if value, exists := mapped.Text["job.id"]; exists {
				mapped.Fields["job.id"] = value
			}
		}
		identity := monitorDefinitionRuntimeIdentity(mapped.Text, mappings)
		if identity == "" {
			continue
		}
		if previous, exists := unique[identity]; exists {
			duplicateSamples++
			rejected, conflicts := mergeMonitorDefinitionFields(previous, mapped.Fields, mappings)
			if rejected {
				issues = append(issues, fmt.Sprintf("duplicate identity %s has a rejected field conflict", identity))
			} else {
				resolvedConflicts += conflicts
			}
		} else {
			unique[identity] = mapped.Fields
		}
	}
	for field, count := range missing {
		issues = append(issues, fmt.Sprintf("required field %s is missing in %d preview samples", field, count))
	}
	if conversionErrors > 0 {
		issues = append(issues, fmt.Sprintf("%d preview field values failed type conversion", conversionErrors))
	}
	if len(mappings) == 0 {
		issues = append(issues, "at least one field mapping is required")
	}
	if !hasIdentityMapping(mappings) {
		issues = append(issues, "at least one identity or unique-key field is required")
	}
	if len(result.Data.Result) > item.MaxSeries {
		issues = append(issues, fmt.Sprintf("preview series %d exceeds configured maximum %d", len(result.Data.Result), item.MaxSeries))
	}
	sensitiveFields := monitorDefinitionSensitiveFields(mappings)
	if len(sensitiveFields) > 0 && !item.SensitiveFieldsConfirmed {
		issues = append(issues, "sensitive or high-cardinality fields require explicit confirmation: "+strings.Join(sensitiveFields, ", "))
	}
	daily := 0.0
	if item.SampleInterval > 0 {
		daily = float64(len(result.Data.Result)) * 86400 / float64(item.SampleInterval)
	}
	estimatedRetention := daily * float64(item.RetentionSeconds) / 86400
	if item.StoragePolicy == "history" && estimatedRetention > float64(item.MaxRetentionSamples) {
		issues = append(issues, fmt.Sprintf("estimated retention samples %.0f exceeds configured maximum %d", estimatedRetention, item.MaxRetentionSamples))
	}
	cardinality := map[string]int{}
	for field, values := range cardinalityValues {
		cardinality[field] = len(values)
	}
	return gin.H{"valid": len(issues) == 0, "issues": issues, "query": query, "sample_count": len(result.Data.Result), "mapped_identity_count": len(unique), "rejected_samples": rejectedSamples, "conversion_errors": conversionErrors, "defaulted_fields": defaultedFields, "ignored_fields": ignoredFields, "duplicate_samples": duplicateSamples, "resolved_conflicts": resolvedConflicts, "max_series": item.MaxSeries, "field_cardinality": cardinality, "sensitive_fields": sensitiveFields, "estimated_daily_samples": daily, "estimated_retention_samples": estimatedRetention, "max_retention_samples": item.MaxRetentionSamples}
}

func monitorDefinitionFieldCatalogIssues(definitionID uint, mappings []models.MonitorFieldMapping) []string {
	issues := []string{}
	for _, mapping := range mappings {
		var existing []models.MonitorFieldMapping
		query := database.DB.Where("field_key = ?", mapping.FieldKey)
		if definitionID > 0 {
			query = query.Where("monitor_definition_id <> ?", definitionID)
		}
		if err := query.Find(&existing).Error; err != nil {
			issues = append(issues, fmt.Sprintf("failed to verify stable field %s", mapping.FieldKey))
			continue
		}
		for _, other := range existing {
			if other.ValueType != mapping.ValueType || other.Role != mapping.Role || (other.Unit != "" && mapping.Unit != "" && other.Unit != mapping.Unit) {
				issues = append(issues, fmt.Sprintf("stable field %s is already defined as type=%s unit=%s role=%s", mapping.FieldKey, other.ValueType, other.Unit, other.Role))
				break
			}
		}
		var variable models.PlatformVariable
		if err := database.DB.Where("definition_source = ? AND key = ?", platformVariableDefinitionSource, mapping.FieldKey).First(&variable).Error; err == nil {
			kind := platformVariableParameterKind(variable.Config)
			if kind == "object_field" || kind == "object_identity" {
				existingType, reusable := monitorFieldTypeFromPlatformVariable(variable.ValueType)
				existingRole := "attribute"
				if platformVariableParameterRole(variable.Config) == "identity" || kind == "object_identity" {
					existingRole = "identity"
				}
				if !reusable {
					issues = append(issues, fmt.Sprintf("stable field %s uses non-scalar existing type=%s and cannot be mapped directly", mapping.FieldKey, variable.ValueType))
				} else if existingType != mapping.ValueType || !monitorFieldRolesCompatible(existingRole, mapping.Role) || (variable.Unit != "" && mapping.Unit != "" && variable.Unit != mapping.Unit) {
					issues = append(issues, fmt.Sprintf("stable field %s has existing contract type=%s unit=%s role=%s", mapping.FieldKey, existingType, variable.Unit, existingRole))
				}
			}
		} else if err != gorm.ErrRecordNotFound {
			issues = append(issues, fmt.Sprintf("failed to verify existing platform field %s", mapping.FieldKey))
		}
	}
	return issues
}

func monitorDefinitionSensitiveFields(mappings []models.MonitorFieldMapping) []string {
	riskTokens := map[string]struct{}{"pid": {}, "command": {}, "cmdline": {}, "path": {}, "token": {}, "secret": {}, "password": {}, "email": {}}
	fields := []string{}
	for _, mapping := range mappings {
		parts := strings.FieldsFunc(strings.ToLower(mapping.FieldKey+" "+mapping.SourceKey), func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
		})
		risky := false
		for _, part := range parts {
			if _, exists := riskTokens[part]; exists {
				risky = true
				break
			}
		}
		if risky {
			fields = append(fields, mapping.FieldKey)
		}
	}
	sort.Strings(fields)
	return fields
}

func monitorDefinitionReferenceCycle(candidate models.MonitorDefinition) bool {
	if candidate.ID == 0 || candidate.IdentityReferenceDefinitionID == nil {
		return false
	}
	seen := map[uint]struct{}{candidate.ID: {}}
	next := *candidate.IdentityReferenceDefinitionID
	for next > 0 {
		if _, exists := seen[next]; exists {
			return true
		}
		seen[next] = struct{}{}
		definition, _, _, err := loadPublishedMonitorDefinition(next)
		if err != nil || definition.IdentityReferenceDefinitionID == nil {
			return false
		}
		next = *definition.IdentityReferenceDefinitionID
	}
	return false
}

func hasIdentityMapping(mappings []models.MonitorFieldMapping) bool {
	for _, item := range mappings {
		if item.UniqueKeyPart || item.Role == "identity" {
			return true
		}
	}
	return false
}

func storeMonitorPublishRun(id uint, action string, diagnostics gin.H, actor string) {
	status := "success"
	if diagnostics["valid"] != true {
		status = "failed"
	}
	_ = database.DB.Create(&models.MonitorPublishRun{MonitorDefinitionID: id, Action: action, Status: status, Diagnostics: models.JSONB(diagnostics), Actor: actor}).Error
}

func monitorDefinitionSnapshot(item models.MonitorDefinition, mappings []models.MonitorFieldMapping) models.JSONB {
	return models.JSONB{"snapshot_schema_version": 6, "key": item.Key, "name": item.Name, "description": item.Description, "data_source_id": item.DataSourceID, "source_mode": item.SourceMode, "metric_name": item.MetricName, "query": item.Query, "selector": item.Selector, "sample_interval_seconds": item.SampleInterval, "stale_after_seconds": item.StaleAfterSeconds, "retention_seconds": item.RetentionSeconds, "max_series": item.MaxSeries, "max_retention_samples": item.MaxRetentionSamples, "sensitive_fields_confirmed": item.SensitiveFieldsConfirmed, "storage_policy": item.StoragePolicy, "identity_strategy": item.IdentityStrategy, "identity_reference_definition_id": item.IdentityReferenceDefinitionID, "enabled": item.Enabled, "field_mappings": mappings, "consumer_bindings": item.ConsumerBindings}
}

func monitorDefinitionFromRequest(req monitorDefinitionRequest) (models.MonitorDefinition, []models.MonitorFieldMapping, error) {
	item := models.MonitorDefinition{Key: strings.TrimSpace(req.Key), Name: strings.TrimSpace(req.Name), Description: strings.TrimSpace(req.Description), DataSourceID: req.DataSourceID, SourceMode: strings.TrimSpace(req.SourceMode), MetricName: strings.TrimSpace(req.MetricName), Query: strings.TrimSpace(req.Query), Selector: req.Selector, SampleInterval: req.SampleInterval, StaleAfterSeconds: req.StaleAfterSeconds, RetentionSeconds: req.RetentionSeconds, MaxSeries: req.MaxSeries, MaxRetentionSamples: req.MaxRetentionSamples, SensitiveFieldsConfirmed: req.SensitiveFieldsConfirmed, StoragePolicy: strings.TrimSpace(req.StoragePolicy), IdentityStrategy: strings.TrimSpace(req.IdentityStrategy), IdentityReferenceDefinitionID: req.IdentityReferenceDefinitionID, Status: "draft", Enabled: true}
	if item.SourceMode == "" {
		item.SourceMode = "metric_name"
	}
	if item.SampleInterval <= 0 {
		item.SampleInterval = 60
	}
	if item.SampleInterval < 60 {
		return item, nil, fmt.Errorf("sample_interval_seconds must be at least 60")
	}
	if item.StaleAfterSeconds <= 0 {
		item.StaleAfterSeconds = item.SampleInterval * 3
	}
	if item.StaleAfterSeconds < item.SampleInterval {
		return item, nil, fmt.Errorf("stale_after_seconds must not be shorter than sample_interval_seconds")
	}
	if item.RetentionSeconds <= 0 {
		item.RetentionSeconds = 604800
	}
	if item.MaxSeries <= 0 {
		item.MaxSeries = 5000
	}
	if item.MaxRetentionSamples <= 0 {
		item.MaxRetentionSamples = 5000000
	}
	if item.StoragePolicy == "" {
		item.StoragePolicy = "current"
	}
	if item.StoragePolicy != "current" && item.StoragePolicy != "history" {
		return item, nil, fmt.Errorf("unsupported storage_policy: %s", item.StoragePolicy)
	}
	if item.IdentityStrategy == "" || item.IdentityStrategy == "raw_job_id" {
		item.IdentityStrategy = "direct"
	}
	if item.IdentityStrategy != "direct" && item.IdentityStrategy != "array_source_id" && item.IdentityStrategy != "array_display_id" {
		return item, nil, fmt.Errorf("unsupported identity_strategy: %s", item.IdentityStrategy)
	}
	if item.IdentityStrategy == "array_display_id" && item.IdentityReferenceDefinitionID == nil {
		return item, nil, fmt.Errorf("identity_reference_definition_id is required for array_display_id")
	}
	if item.Key == "" || item.Name == "" || item.DataSourceID == 0 {
		return item, nil, fmt.Errorf("key, name and data_source_id are required")
	}
	if _, err := monitorDefinitionQuery(item); err != nil {
		return item, nil, err
	}
	mappings := make([]models.MonitorFieldMapping, 0, len(req.FieldMappings))
	seen := map[string]struct{}{}
	for _, raw := range req.FieldMappings {
		mapping := models.MonitorFieldMapping{FieldKey: strings.TrimSpace(raw.FieldKey), DisplayName: strings.TrimSpace(raw.DisplayName), SourceKind: strings.TrimSpace(raw.SourceKind), SourceKey: strings.TrimSpace(raw.SourceKey), ValueType: strings.ToLower(strings.TrimSpace(raw.ValueType)), Unit: strings.TrimSpace(raw.Unit), Role: strings.ToLower(strings.TrimSpace(raw.Role)), Required: raw.Required, UniqueKeyPart: raw.UniqueKeyPart, MissingPolicy: normalizedMonitorMissingPolicy(raw.MissingPolicy), DefaultValue: raw.DefaultValue, IgnoredValues: models.StringList(normalizedMonitorIgnoredValues(raw.IgnoredValues)), IgnoreWhen: models.MonitorFieldConditions(normalizedMonitorFieldConditions(raw.IgnoreWhen)), ConflictPolicy: normalizedMonitorConflictPolicy(raw.ConflictPolicy), Priority: raw.Priority}
		if mapping.SourceKind == "" {
			mapping.SourceKind = "label"
		}
		if mapping.ValueType == "" {
			mapping.ValueType = "string"
		}
		if mapping.Role == "" {
			mapping.Role = "attribute"
		}
		if mapping.Priority == 0 {
			mapping.Priority = 100
		}
		if mapping.FieldKey == "" || mapping.DisplayName == "" || (mapping.SourceKind != "value" && mapping.SourceKey == "") {
			return item, nil, fmt.Errorf("each field mapping needs field_key, display_name and a label source")
		}
		if _, ok := seen[mapping.FieldKey]; ok {
			return item, nil, fmt.Errorf("duplicate field mapping: %s", mapping.FieldKey)
		}
		if mapping.SourceKind != "label" && mapping.SourceKind != "value" {
			return item, nil, fmt.Errorf("unsupported source_kind for %s: %s", mapping.FieldKey, mapping.SourceKind)
		}
		if mapping.ValueType != "string" && mapping.ValueType != "number" && mapping.ValueType != "integer" && mapping.ValueType != "boolean" && mapping.ValueType != "string_list" {
			return item, nil, fmt.Errorf("unsupported value_type for %s: %s", mapping.FieldKey, mapping.ValueType)
		}
		if mapping.Role != "identity" && mapping.Role != "dimension" && mapping.Role != "attribute" && mapping.Role != "value" {
			return item, nil, fmt.Errorf("unsupported role for %s: %s", mapping.FieldKey, mapping.Role)
		}
		if mapping.MissingPolicy != "reject" && mapping.MissingPolicy != "skip_field" && mapping.MissingPolicy != "default" {
			return item, nil, fmt.Errorf("unsupported missing_policy for %s: %s", mapping.FieldKey, mapping.MissingPolicy)
		}
		if mapping.MissingPolicy == "default" {
			if _, _, err := convertMonitorFieldValue(mapping.DefaultValue, mapping.ValueType); err != nil {
				return item, nil, fmt.Errorf("invalid default value for %s: %v", mapping.FieldKey, err)
			}
		}
		if mapping.ConflictPolicy != "reject" && mapping.ConflictPolicy != "replace" && mapping.ConflictPolicy != "keep_first" && mapping.ConflictPolicy != "fill_if_empty" && mapping.ConflictPolicy != "union" {
			return item, nil, fmt.Errorf("unsupported conflict_policy for %s: %s", mapping.FieldKey, mapping.ConflictPolicy)
		}
		if mapping.UniqueKeyPart {
			mapping.Required = true
			mapping.MissingPolicy = "reject"
		}
		seen[mapping.FieldKey] = struct{}{}
		mappings = append(mappings, mapping)
	}
	if err := validateMonitorFieldConditions(mappings); err != nil {
		return item, nil, err
	}
	bindingKeys := map[string]struct{}{}
	for _, raw := range req.ConsumerBindings {
		binding := models.MonitorDefinitionConsumerBinding{ConsumerKey: strings.TrimSpace(raw.ConsumerKey), Title: strings.TrimSpace(raw.Title), Enabled: raw.Enabled, Priority: raw.Priority}
		if binding.ConsumerKey == "" {
			return item, nil, fmt.Errorf("consumer binding key is required")
		}
		if binding.Title == "" {
			binding.Title = binding.ConsumerKey
		}
		if binding.Priority == 0 {
			binding.Priority = 100
		}
		if _, exists := bindingKeys[binding.ConsumerKey]; exists {
			return item, nil, fmt.Errorf("duplicate consumer binding: %s", binding.ConsumerKey)
		}
		bindingKeys[binding.ConsumerKey] = struct{}{}
		item.ConsumerBindings = append(item.ConsumerBindings, binding)
	}
	return item, mappings, nil
}

func createMonitorDefinition(tx *gorm.DB, item *models.MonitorDefinition, mappings []models.MonitorFieldMapping, actor string) error {
	if err := tx.Create(item).Error; err != nil {
		return err
	}
	if err := replaceMonitorDefinitionMappingsAndDependencies(tx, item, mappings); err != nil {
		return err
	}
	snapshot := monitorDefinitionSnapshot(*item, mappings)
	return tx.Create(&models.MonitorDefinitionVersion{MonitorDefinitionID: item.ID, Version: 1, Snapshot: snapshot, Status: "draft", CreatedBy: actor}).Error
}

func updateMonitorDefinition(tx *gorm.DB, item *models.MonitorDefinition, mappings []models.MonitorFieldMapping, actor string) error {
	if err := tx.Model(&models.MonitorDefinition{}).Where("id = ?", item.ID).Updates(map[string]any{
		"key": item.Key, "name": item.Name, "description": item.Description, "data_source_id": item.DataSourceID,
		"source_mode": item.SourceMode, "metric_name": item.MetricName, "query": item.Query, "selector": item.Selector,
		"sample_interval": item.SampleInterval, "stale_after_seconds": item.StaleAfterSeconds, "retention_seconds": item.RetentionSeconds, "max_series": item.MaxSeries, "max_retention_samples": item.MaxRetentionSamples, "sensitive_fields_confirmed": item.SensitiveFieldsConfirmed, "storage_policy": item.StoragePolicy, "identity_strategy": item.IdentityStrategy, "identity_reference_definition_id": item.IdentityReferenceDefinitionID, "status": "draft",
	}).Error; err != nil {
		return err
	}
	if err := replaceMonitorDefinitionMappingsAndDependencies(tx, item, mappings); err != nil {
		return err
	}
	var latest int
	if err := tx.Model(&models.MonitorDefinitionVersion{}).Where("monitor_definition_id = ?", item.ID).Select("COALESCE(MAX(version), 0)").Scan(&latest).Error; err != nil {
		return err
	}
	snapshot := monitorDefinitionSnapshot(*item, mappings)
	return tx.Create(&models.MonitorDefinitionVersion{MonitorDefinitionID: item.ID, Version: latest + 1, Snapshot: snapshot, Status: "draft", CreatedBy: actor}).Error
}

func replaceMonitorDefinitionMappingsAndDependencies(tx *gorm.DB, item *models.MonitorDefinition, mappings []models.MonitorFieldMapping) error {
	if err := tx.Where("monitor_definition_id = ?", item.ID).Delete(&models.MonitorFieldMapping{}).Error; err != nil {
		return err
	}
	for index := range mappings {
		mappings[index].MonitorDefinitionID = item.ID
	}
	if len(mappings) > 0 {
		if err := tx.Create(&mappings).Error; err != nil {
			return err
		}
	}
	if err := tx.Where("monitor_definition_id = ?", item.ID).Delete(&models.MonitorDefinitionConsumerBinding{}).Error; err != nil {
		return err
	}
	for index := range item.ConsumerBindings {
		item.ConsumerBindings[index].ID = 0
		item.ConsumerBindings[index].MonitorDefinitionID = item.ID
	}
	if len(item.ConsumerBindings) > 0 {
		if err := tx.Create(&item.ConsumerBindings).Error; err != nil {
			return err
		}
	}
	if err := tx.Where("monitor_definition_id = ?", item.ID).Delete(&models.MonitorDefinitionDependency{}).Error; err != nil {
		return err
	}
	dependencies := []models.MonitorDefinitionDependency{{MonitorDefinitionID: item.ID, Direction: "upstream", TargetType: "data_source", TargetKey: fmt.Sprint(item.DataSourceID), Title: "Prometheus 数据源"}}
	if item.IdentityReferenceDefinitionID != nil && *item.IdentityReferenceDefinitionID > 0 {
		dependencies = append(dependencies, models.MonitorDefinitionDependency{MonitorDefinitionID: item.ID, Direction: "upstream", TargetType: "monitor_definition", TargetKey: fmt.Sprint(*item.IdentityReferenceDefinitionID), Title: "作业身份基础定义"})
	}
	for _, mapping := range mappings {
		dependencies = append(dependencies, models.MonitorDefinitionDependency{MonitorDefinitionID: item.ID, Direction: "downstream", TargetType: "platform_field", TargetKey: mapping.FieldKey, Title: mapping.DisplayName, Metadata: models.JSONB{"role": mapping.Role, "source_kind": mapping.SourceKind, "source_key": mapping.SourceKey}})
	}
	for _, binding := range item.ConsumerBindings {
		dependencies = append(dependencies, models.MonitorDefinitionDependency{MonitorDefinitionID: item.ID, Direction: "downstream", TargetType: "consumer", TargetKey: binding.ConsumerKey, Title: binding.Title, Metadata: models.JSONB{"enabled": binding.Enabled, "priority": binding.Priority}})
	}
	if err := tx.Create(&dependencies).Error; err != nil {
		return err
	}
	return nil
}

func replaceMonitorDefinitionActiveConsumerBindings(tx *gorm.DB, definitionID uint, bindings []models.MonitorDefinitionConsumerBinding) error {
	if err := tx.Where("monitor_definition_id = ?", definitionID).Delete(&models.MonitorDefinitionActiveConsumerBinding{}).Error; err != nil {
		return err
	}
	active := make([]models.MonitorDefinitionActiveConsumerBinding, 0, len(bindings))
	for _, binding := range bindings {
		active = append(active, models.MonitorDefinitionActiveConsumerBinding{
			MonitorDefinitionID: definitionID,
			ConsumerKey:         binding.ConsumerKey,
			Title:               binding.Title,
			Enabled:             binding.Enabled,
			Priority:            binding.Priority,
		})
	}
	if len(active) == 0 {
		return nil
	}
	return tx.Create(&active).Error
}

func monitorDefinitionQuery(item models.MonitorDefinition) (string, error) {
	if item.SourceMode == "promql" {
		if item.Query == "" {
			return "", fmt.Errorf("query is required for promql mode")
		}
		return item.Query, nil
	}
	if item.SourceMode != "metric_name" {
		return "", fmt.Errorf("unsupported source_mode: %s", item.SourceMode)
	}
	if item.MetricName == "" {
		return "", fmt.Errorf("metric_name is required")
	}
	if !regexp.MustCompile(`^[A-Za-z_:][A-Za-z0-9_:]*$`).MatchString(item.MetricName) {
		return "", fmt.Errorf("metric_name is invalid")
	}
	selectors := make([]string, 0, len(item.Selector))
	for key, value := range item.Selector {
		if !regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(key) {
			return "", fmt.Errorf("selector label is invalid: %s", key)
		}
		selectors = append(selectors, fmt.Sprintf(`%s=%q`, key, fmt.Sprint(value)))
	}
	sort.Strings(selectors)
	if len(selectors) == 0 {
		return item.MetricName, nil
	}
	return item.MetricName + "{" + strings.Join(selectors, ",") + "}", nil
}
