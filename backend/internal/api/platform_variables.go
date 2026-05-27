package api

import (
	"context"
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
)

type PlatformVariableRequest struct {
	Key              string       `json:"key" binding:"required"`
	Name             string       `json:"name" binding:"required"`
	SourceType       string       `json:"source_type" binding:"required"`
	ValueType        string       `json:"value_type" binding:"required"`
	ScopeType        string       `json:"scope_type"`
	DataSourceID     *uint        `json:"data_source_id"`
	MetricTemplateID *uint        `json:"metric_template_id"`
	Unit             string       `json:"unit"`
	ManagedBy        string       `json:"managed_by"`
	Category         string       `json:"category"`
	Visibility       string       `json:"visibility"`
	Editable         *bool        `json:"editable"`
	LockFields       models.JSONB `json:"lock_fields"`
	Dimensions       models.JSONB `json:"dimensions"`
	Config           models.JSONB `json:"config"`
	RefreshSeconds   int          `json:"refresh_seconds"`
	RetentionSeconds int          `json:"retention_seconds"`
	Priority         int          `json:"priority"`
	Enabled          bool         `json:"enabled"`
	Description      string       `json:"description"`
}

type PlatformVariablePreviewRequest struct {
	Variable  *PlatformVariableRequest `json:"variable"`
	ClusterID *uint                    `json:"cluster_id"`
	NodeID    *uint                    `json:"node_id"`
	Limit     int                      `json:"limit"`
}

type PlatformVariablePreviewSample struct {
	ClusterID   *uint        `json:"cluster_id,omitempty"`
	NodeID      *uint        `json:"node_id,omitempty"`
	SubjectType string       `json:"subject_type"`
	SubjectKey  string       `json:"subject_key"`
	Labels      models.JSONB `json:"labels"`
	ValueNumber *float64     `json:"value_number,omitempty"`
	ValueString string       `json:"value_string,omitempty"`
	ValueBool   *bool        `json:"value_bool,omitempty"`
	Status      string       `json:"status"`
	ObservedAt  time.Time    `json:"observed_at"`
}

type PlatformVariablePreviewResponse struct {
	Variable models.PlatformVariable         `json:"variable"`
	Samples  []PlatformVariablePreviewSample `json:"samples"`
	Columns  []PlatformVariablePreviewColumn `json:"columns"`
	Lineage  []PlatformVariableLineageItem   `json:"lineage"`
	Message  string                          `json:"message"`
}

type PlatformVariablePreviewColumn struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

type PlatformVariableLineageItem struct {
	Stage       string `json:"stage"`
	Title       string `json:"title"`
	VariableKey string `json:"variable_key,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Field       string `json:"field,omitempty"`
	Query       string `json:"query,omitempty"`
	Description string `json:"description,omitempty"`
}

type PlatformVariableReference struct {
	SourceType  string `json:"source_type"`
	SourceID    uint   `json:"source_id"`
	SourceName  string `json:"source_name"`
	UsageType   string `json:"usage_type"`
	Path        string `json:"path"`
	Description string `json:"description"`
}

type platformVariablePreviewOptions struct {
	ClusterID *uint
	NodeID    *uint
	Limit     int
}

type platformVariableSource interface {
	Preview(context.Context, models.PlatformVariable, platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error)
}

var platformVariableSources = map[string]platformVariableSource{
	"promql":           promQLVariableSource{},
	"transform":        transformVariableSource{},
	"job_monitoring":   jobMonitoringVariableSource{},
	"node_health":      nodeHealthVariableSource{},
	"monitoring_table": nodeHealthVariableSource{},
	"datasource":       configRuleVariableSource{},
	"scheduler":        configRuleVariableSource{},
}

func ListPlatformVariables(c *gin.Context) {
	page, pageSize := pagination(c)
	query := database.DB.Model(&models.PlatformVariable{}).Preload("DataSource").Preload("MetricTemplate")
	if sourceType := strings.TrimSpace(c.Query("source_type")); sourceType != "" {
		query = query.Where("source_type = ?", sourceType)
	}
	if valueType := strings.TrimSpace(c.Query("value_type")); valueType != "" {
		query = query.Where("value_type = ?", valueType)
	}
	if enabled := strings.TrimSpace(c.Query("enabled")); enabled != "" {
		query = query.Where("enabled = ?", enabled == "true" || enabled == "1")
	}
	if managedBy := strings.TrimSpace(c.Query("managed_by")); managedBy != "" {
		query = query.Where("managed_by = ?", managedBy)
	}
	if category := strings.TrimSpace(c.Query("category")); category != "" {
		query = query.Where("category = ?", category)
	}
	if visibility := strings.TrimSpace(c.Query("visibility")); visibility != "" {
		query = query.Where("visibility = ?", visibility)
	}
	if editable := strings.TrimSpace(c.Query("editable")); editable != "" {
		query = query.Where("editable = ?", editable == "true" || editable == "1")
	}
	if keyword := strings.TrimSpace(c.Query("keyword")); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("name ILIKE ? OR key ILIKE ? OR description ILIKE ?", like, like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count platform variables failed"})
		return
	}
	var items []models.PlatformVariable
	if err := query.Order("priority ASC, id ASC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list platform variables failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func CreatePlatformVariable(c *gin.Context) {
	var req PlatformVariableRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	item, err := platformVariableFromRequest(req, nil)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := database.DB.Create(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create platform variable failed"})
		return
	}
	c.JSON(http.StatusCreated, item)
}

func UpdatePlatformVariable(c *gin.Context) {
	var existing models.PlatformVariable
	if err := database.DB.Where("id = ?", c.Param("id")).First(&existing).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "platform variable not found"})
		return
	}
	var req PlatformVariableRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	if !existing.Editable {
		c.JSON(http.StatusForbidden, gin.H{"error": "platform variable is read-only"})
		return
	}
	item, err := platformVariableFromRequest(req, &existing)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	item.ID = existing.ID
	item.CreatedAt = existing.CreatedAt
	if err := database.DB.Session(&gorm.Session{FullSaveAssociations: false}).Save(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "update platform variable failed"})
		return
	}
	c.JSON(http.StatusOK, item)
}

func DeletePlatformVariable(c *gin.Context) {
	var item models.PlatformVariable
	if err := database.DB.Where("id = ?", c.Param("id")).First(&item).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "platform variable not found"})
		return
	}
	if !item.Editable {
		c.JSON(http.StatusForbidden, gin.H{"error": "platform variable is read-only"})
		return
	}
	if err := database.DB.Delete(&item).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "delete platform variable failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func ListPlatformVariableReferences(c *gin.Context) {
	var variable models.PlatformVariable
	if err := database.DB.Where("id = ?", c.Param("id")).First(&variable).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "platform variable not found"})
		return
	}
	references, err := platformVariableReferences(variable)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list platform variable references failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": references, "total": len(references)})
}

func PreviewPlatformVariable(c *gin.Context) {
	var req PlatformVariablePreviewRequest
	_ = c.ShouldBindJSON(&req)

	variable, err := previewVariableFromRequest(c, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	response, err := previewPlatformVariable(c.Request.Context(), variable, req)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, response)
}

func ListPlatformVariableSamples(c *gin.Context) {
	var variable models.PlatformVariable
	if err := database.DB.Where("id = ?", c.Param("id")).First(&variable).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "platform variable not found"})
		return
	}

	page, pageSize := pagination(c)
	query := database.DB.Model(&models.PlatformVariableSample{}).
		Preload("Variable").
		Preload("Cluster").
		Preload("Node").
		Where("variable_id = ?", variable.ID)
	if clusterID := strings.TrimSpace(c.Query("cluster_id")); clusterID != "" {
		query = query.Where("cluster_id = ?", clusterID)
	}
	if nodeID := strings.TrimSpace(c.Query("node_id")); nodeID != "" {
		query = query.Where("node_id = ?", nodeID)
	}
	if subjectType := strings.TrimSpace(c.Query("subject_type")); subjectType != "" {
		query = query.Where("subject_type = ?", subjectType)
	}
	if subjectKey := strings.TrimSpace(c.Query("subject_key")); subjectKey != "" {
		query = query.Where("subject_key = ?", subjectKey)
	}
	if since := strings.TrimSpace(c.Query("since")); since != "" {
		if parsed, err := time.Parse(time.RFC3339, since); err == nil {
			query = query.Where("observed_at >= ?", parsed)
		}
	}
	if latest := strings.TrimSpace(c.Query("latest")); latest == "true" || latest == "1" {
		var items []models.PlatformVariableSample
		limit := pageSize
		if limit <= 0 || limit > 1000 {
			limit = 200
		}
		err := query.
			Order("variable_id, cluster_id, node_id, subject_type, subject_key, observed_at DESC").
			Limit(5000).
			Find(&items).Error
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "list platform variable samples failed"})
			return
		}
		latestItems := latestPlatformVariableSamples(items)
		if len(latestItems) > limit {
			latestItems = latestItems[:limit]
		}
		c.JSON(http.StatusOK, gin.H{"items": latestItems, "total": len(latestItems), "page": 1, "page_size": limit})
		return
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "count platform variable samples failed"})
		return
	}
	var items []models.PlatformVariableSample
	if err := query.Order("observed_at DESC, id DESC").Limit(pageSize).Offset((page - 1) * pageSize).Find(&items).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "list platform variable samples failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": page, "page_size": pageSize})
}

func latestPlatformVariableSamples(items []models.PlatformVariableSample) []models.PlatformVariableSample {
	seen := map[string]struct{}{}
	result := make([]models.PlatformVariableSample, 0, len(items))
	for _, item := range items {
		key := platformVariableSampleIdentity(item)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, item)
	}
	return result
}

func platformVariableReferences(variable models.PlatformVariable) ([]PlatformVariableReference, error) {
	index := platformVariableReferenceIndex{seen: map[string]struct{}{}}

	var templates []models.MetricTemplate
	if err := database.DB.Find(&templates).Error; err != nil {
		return nil, err
	}
	for _, item := range templates {
		index.addJSON(item.Config, variable.Key, PlatformVariableReference{
			SourceType:  "metric_template",
			SourceID:    item.ID,
			SourceName:  item.Name,
			UsageType:   "template_config",
			Description: "监控模板配置引用该变量。",
		})
	}

	var variables []models.PlatformVariable
	if err := database.DB.Where("id <> ?", variable.ID).Find(&variables).Error; err != nil {
		return nil, err
	}
	for _, item := range variables {
		index.addJSON(item.Config, variable.Key, PlatformVariableReference{
			SourceType:  "platform_variable",
			SourceID:    item.ID,
			SourceName:  item.Name,
			UsageType:   "variable_dependency",
			Description: "其他平台变量的来源、转换或展示配置引用该变量。",
		})
		index.addJSON(item.Dimensions, variable.Key, PlatformVariableReference{
			SourceType:  "platform_variable",
			SourceID:    item.ID,
			SourceName:  item.Name,
			UsageType:   "variable_dimension",
			Description: "其他平台变量的维度配置引用该变量。",
		})
	}

	var alertRules []models.AlertRule
	if err := database.DB.Find(&alertRules).Error; err != nil {
		return nil, err
	}
	for _, item := range alertRules {
		if item.VariableID != nil && *item.VariableID == variable.ID {
			index.add(PlatformVariableReference{
				SourceType:  "alert_rule",
				SourceID:    item.ID,
				SourceName:  item.Name,
				UsageType:   "rule_variable",
				Path:        "variable_id",
				Description: "告警规则直接绑定该变量。",
			})
		}
		index.addJSON(item.Selector, variable.Key, PlatformVariableReference{
			SourceType:  "alert_rule",
			SourceID:    item.ID,
			SourceName:  item.Name,
			UsageType:   "rule_selector",
			Description: "告警规则选择器引用该变量。",
		})
		index.addJSON(item.GroupBy, variable.Key, PlatformVariableReference{
			SourceType:  "alert_rule",
			SourceID:    item.ID,
			SourceName:  item.Name,
			UsageType:   "rule_group_by",
			Description: "告警规则分组配置引用该变量。",
		})
	}

	var tasks []models.ScheduledTask
	if err := database.DB.Find(&tasks).Error; err != nil {
		return nil, err
	}
	for _, item := range tasks {
		index.addJSON(item.Config, variable.Key, PlatformVariableReference{
			SourceType:  "scheduled_task",
			SourceID:    item.ID,
			SourceName:  item.Name,
			UsageType:   "task_config",
			Description: "调度任务配置引用该变量。",
		})
	}

	var dataSources []models.DataSource
	if err := database.DB.Find(&dataSources).Error; err != nil {
		return nil, err
	}
	for _, item := range dataSources {
		index.addJSON(item.Config, variable.Key, PlatformVariableReference{
			SourceType:  "data_source",
			SourceID:    item.ID,
			SourceName:  item.Name,
			UsageType:   "data_source_config",
			Description: "数据源配置引用该变量。",
		})
	}

	sort.SliceStable(index.items, func(i, j int) bool {
		if index.items[i].SourceType != index.items[j].SourceType {
			return index.items[i].SourceType < index.items[j].SourceType
		}
		if index.items[i].SourceID != index.items[j].SourceID {
			return index.items[i].SourceID < index.items[j].SourceID
		}
		return index.items[i].Path < index.items[j].Path
	})
	return index.items, nil
}

type platformVariableReferenceIndex struct {
	items []PlatformVariableReference
	seen  map[string]struct{}
}

func (index *platformVariableReferenceIndex) add(item PlatformVariableReference) {
	key := fmt.Sprintf("%s:%d:%s:%s", item.SourceType, item.SourceID, item.UsageType, item.Path)
	if _, exists := index.seen[key]; exists {
		return
	}
	index.seen[key] = struct{}{}
	index.items = append(index.items, item)
}

func (index *platformVariableReferenceIndex) addJSON(value any, variableKey string, base PlatformVariableReference) {
	walkPlatformVariableReferences(value, variableKey, "", "", func(path string, usageType string) {
		item := base
		if usageType != "" {
			item.UsageType = usageType
		}
		item.Path = path
		index.add(item)
	})
}

func walkPlatformVariableReferences(value any, variableKey string, path string, parentKey string, add func(path string, usageType string)) {
	switch typed := value.(type) {
	case models.JSONB:
		walkPlatformVariableReferences(map[string]any(typed), variableKey, path, parentKey, add)
	case map[string]any:
		for key, child := range typed {
			childPath := key
			if path != "" {
				childPath = path + "." + key
			}
			walkPlatformVariableReferences(child, variableKey, childPath, key, add)
		}
	case []any:
		for i, child := range typed {
			childPath := fmt.Sprintf("[%d]", i)
			if path != "" {
				childPath = fmt.Sprintf("%s[%d]", path, i)
			}
			walkPlatformVariableReferences(child, variableKey, childPath, parentKey, add)
		}
	case string:
		if platformVariableStringReferences(typed, variableKey, path, parentKey) {
			add(path, platformVariableReferenceUsage(parentKey, path))
		}
	}
}

func platformVariableStringReferences(value string, variableKey string, path string, parentKey string) bool {
	text := strings.TrimSpace(value)
	if text == "" || variableKey == "" {
		return false
	}
	if text == variableKey && platformVariableReferenceField(parentKey, path) {
		return true
	}
	if strings.Contains(text, "{{"+variableKey+"}}") || strings.Contains(text, "${"+variableKey+"}") {
		return true
	}
	return false
}

func platformVariableReferenceField(parentKey string, path string) bool {
	key := strings.ToLower(parentKey)
	switch key {
	case "variable_key", "variablekey", "variable", "source_variable_key", "sourcevariablekey", "input_variable_key", "inputvariablekey":
		return true
	case "key":
		return strings.Contains(path, "inputs[") || strings.Contains(path, "dependencies[") || strings.Contains(path, "variables[")
	default:
		return strings.HasSuffix(key, "_variable_key") || strings.HasSuffix(key, "variablekey")
	}
}

func platformVariableReferenceUsage(parentKey string, path string) string {
	key := strings.ToLower(parentKey)
	switch {
	case strings.Contains(path, "inputs["):
		return "variable_input"
	case strings.Contains(path, "tooltip"):
		return "tooltip_template"
	case strings.Contains(path, "blocks[") || strings.Contains(path, "panels[") || strings.Contains(path, "tables["):
		return "display_block"
	case key == "variable_key" || strings.HasSuffix(key, "_variable_key") || strings.HasSuffix(key, "variablekey"):
		return "variable_key"
	default:
		return "template_reference"
	}
}

func platformVariableFromRequest(req PlatformVariableRequest, existing *models.PlatformVariable) (models.PlatformVariable, error) {
	key := strings.TrimSpace(req.Key)
	if key == "" {
		return models.PlatformVariable{}, fmt.Errorf("key is required")
	}
	sourceType := strings.TrimSpace(req.SourceType)
	if _, ok := platformVariableSources[sourceType]; !ok {
		return models.PlatformVariable{}, fmt.Errorf("unsupported source_type")
	}
	valueType := strings.TrimSpace(req.ValueType)
	if !validPlatformVariableValueType(valueType) {
		return models.PlatformVariable{}, fmt.Errorf("unsupported value_type")
	}
	if req.DataSourceID != nil && !dataSourceExists(*req.DataSourceID) {
		return models.PlatformVariable{}, fmt.Errorf("data source not found")
	}
	if req.MetricTemplateID != nil && !metricTemplateExists(*req.MetricTemplateID) {
		return models.PlatformVariable{}, fmt.Errorf("metric template not found")
	}

	item := models.PlatformVariable{}
	if existing != nil {
		item = *existing
	}
	item.Key = key
	item.Name = strings.TrimSpace(req.Name)
	item.SourceType = sourceType
	item.ValueType = valueType
	item.ScopeType = defaultString(strings.TrimSpace(req.ScopeType), "global")
	item.DataSourceID = req.DataSourceID
	item.MetricTemplateID = req.MetricTemplateID
	item.Unit = strings.TrimSpace(req.Unit)
	item.ManagedBy = defaultString(strings.TrimSpace(req.ManagedBy), "user")
	item.Category = defaultString(strings.TrimSpace(req.Category), defaultPlatformVariableCategory(sourceType, req.Config))
	item.Visibility = defaultString(strings.TrimSpace(req.Visibility), "normal")
	if req.Editable != nil {
		item.Editable = *req.Editable
	} else if existing == nil {
		item.Editable = true
	}
	item.LockFields = ensureJSONB(req.LockFields)
	item.Dimensions = ensureJSONB(req.Dimensions)
	item.Config = ensureJSONB(req.Config)
	item.RefreshSeconds = req.RefreshSeconds
	if item.RefreshSeconds <= 0 {
		item.RefreshSeconds = 60
	}
	item.RetentionSeconds = req.RetentionSeconds
	if item.RetentionSeconds <= 0 {
		item.RetentionSeconds = 7 * 24 * 3600
	}
	item.Priority = req.Priority
	if item.Priority <= 0 {
		item.Priority = 100
	}
	item.Enabled = req.Enabled
	item.Description = strings.TrimSpace(req.Description)
	if existing != nil {
		applyPlatformVariableFieldLocks(&item, *existing)
	}
	return item, nil
}

func applyPlatformVariableFieldLocks(item *models.PlatformVariable, existing models.PlatformVariable) {
	for _, field := range jsonStringSlice(existing.LockFields) {
		switch field {
		case "key":
			item.Key = existing.Key
		case "name":
			item.Name = existing.Name
		case "source_type":
			item.SourceType = existing.SourceType
		case "value_type":
			item.ValueType = existing.ValueType
		case "scope_type":
			item.ScopeType = existing.ScopeType
		case "data_source_id":
			item.DataSourceID = existing.DataSourceID
		case "metric_template_id":
			item.MetricTemplateID = existing.MetricTemplateID
		case "unit":
			item.Unit = existing.Unit
		case "managed_by":
			item.ManagedBy = existing.ManagedBy
		case "category":
			item.Category = existing.Category
		case "visibility":
			item.Visibility = existing.Visibility
		case "editable":
			item.Editable = existing.Editable
		case "lock_fields":
			item.LockFields = existing.LockFields
		case "dimensions":
			item.Dimensions = existing.Dimensions
		case "config":
			item.Config = existing.Config
		case "refresh_seconds":
			item.RefreshSeconds = existing.RefreshSeconds
		case "retention_seconds":
			item.RetentionSeconds = existing.RetentionSeconds
		case "priority":
			item.Priority = existing.Priority
		case "enabled":
			item.Enabled = existing.Enabled
		case "description":
			item.Description = existing.Description
		}
	}
}

func jsonStringSlice(value models.JSONB) []string {
	result := []string{}
	raw, ok := value["fields"]
	if !ok {
		return result
	}
	items, ok := raw.([]any)
	if !ok {
		return result
	}
	for _, item := range items {
		text := strings.TrimSpace(fmt.Sprint(item))
		if text != "" {
			result = append(result, text)
		}
	}
	return result
}

func defaultPlatformVariableCategory(sourceType string, config models.JSONB) string {
	switch sourceType {
	case "job_monitoring":
		return "job"
	case "node_health":
		return "node"
	case "datasource":
		return "datasource"
	case "scheduler":
		return "scheduler"
	case "transform":
		return "derived"
	case "promql":
		section := strings.TrimSpace(fmt.Sprint(config["display_section"]))
		if strings.Contains(section, "storage") || strings.Contains(section, "gpfs") {
			return "storage"
		}
		return "monitoring"
	default:
		return "custom"
	}
}

func previewVariableFromRequest(c *gin.Context, req PlatformVariablePreviewRequest) (models.PlatformVariable, error) {
	if req.Variable != nil {
		return platformVariableFromRequest(*req.Variable, nil)
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		return models.PlatformVariable{}, fmt.Errorf("variable is required")
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("id = ?", id).First(&variable).Error; err != nil {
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
		grouped[variable.SourceType] = append(grouped[variable.SourceType], variable)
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
	source, ok := platformVariableSources[variable.SourceType]
	if !ok {
		return nil, nil, fmt.Errorf("unsupported source_type")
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

type transformVariableSource struct{}

type transformInputConfig struct {
	Key       string
	Alias     string
	Required  bool
	Aggregate string
}

type transformInputSample struct {
	Variable models.PlatformVariable
	Sample   models.PlatformVariableSample
}

type transformGroup struct {
	ClusterID   *uint
	NodeID      *uint
	SubjectType string
	SubjectKey  string
	Labels      models.JSONB
	ObservedAt  time.Time
	Inputs      map[string][]transformInputSample
}

func (transformVariableSource) Preview(ctx context.Context, variable models.PlatformVariable, opts platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error) {
	_ = ctx
	inputs := transformRuleInputs(variable.Config)
	if len(inputs) == 0 {
		return nil, nil, fmt.Errorf("config.inputs is required")
	}
	inputVariables, err := loadTransformInputVariables(inputs)
	if err != nil {
		return nil, nil, err
	}
	latest, err := loadLatestTransformInputSamples(inputVariables, opts.ClusterID, opts.NodeID, maxInt(opts.Limit*len(inputs)*20, 1000))
	if err != nil {
		return nil, nil, err
	}
	rule, _ := configMap(variable.Config, "transform_rule")
	groups := buildTransformGroups(inputs, inputVariables, latest, transformGroupBy(rule))
	samples := applyTransformRule(variable, inputs, groups, rule)
	sort.SliceStable(samples, func(i, j int) bool {
		return samples[i].ObservedAt.After(samples[j].ObservedAt)
	})
	return samples, defaultPlatformVariablePreviewColumns(), nil
}

func transformRuleInputs(config models.JSONB) []transformInputConfig {
	raw, ok := config["inputs"].([]any)
	if !ok {
		return nil
	}
	inputs := []transformInputConfig{}
	for _, rawItem := range raw {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		key := strings.TrimSpace(fmt.Sprint(item["key"]))
		if key == "" {
			continue
		}
		alias := strings.TrimSpace(fmt.Sprint(item["alias"]))
		if alias == "" {
			alias = transformAliasFromKey(key)
		}
		inputs = append(inputs, transformInputConfig{
			Key:       key,
			Alias:     alias,
			Required:  item["required"] == nil || fmt.Sprint(item["required"]) != "false",
			Aggregate: defaultString(strings.TrimSpace(fmt.Sprint(item["aggregate"])), "last"),
		})
	}
	return inputs
}

func transformAliasFromKey(key string) string {
	key = strings.TrimSpace(key)
	if index := strings.LastIndex(key, "."); index >= 0 && index < len(key)-1 {
		return key[index+1:]
	}
	return strings.NewReplacer("-", "_", ".", "_").Replace(key)
}

func loadTransformInputVariables(inputs []transformInputConfig) (map[string]models.PlatformVariable, error) {
	keys := make([]string, 0, len(inputs))
	for _, input := range inputs {
		keys = append(keys, input.Key)
	}
	var variables []models.PlatformVariable
	if err := database.DB.Where("enabled = ? AND key IN ?", true, keys).Find(&variables).Error; err != nil {
		return nil, err
	}
	byKey := map[string]models.PlatformVariable{}
	for _, variable := range variables {
		byKey[variable.Key] = variable
	}
	for _, input := range inputs {
		if _, ok := byKey[input.Key]; !ok && input.Required {
			return nil, fmt.Errorf("input variable %s not found", input.Key)
		}
	}
	return byKey, nil
}

func loadLatestTransformInputSamples(variables map[string]models.PlatformVariable, clusterID *uint, nodeID *uint, limit int) (map[uint][]models.PlatformVariableSample, error) {
	if len(variables) == 0 {
		return map[uint][]models.PlatformVariableSample{}, nil
	}
	ids := make([]uint, 0, len(variables))
	for _, variable := range variables {
		ids = append(ids, variable.ID)
	}
	query := database.DB.Model(&models.PlatformVariableSample{}).Where("variable_id IN ?", ids)
	if clusterID != nil && *clusterID > 0 {
		query = query.Where("cluster_id = ?", *clusterID)
	}
	if nodeID != nil && *nodeID > 0 {
		query = query.Where("node_id = ?", *nodeID)
	}
	if limit <= 0 {
		limit = 5000
	}
	var samples []models.PlatformVariableSample
	if err := query.Order("observed_at DESC, id DESC").Limit(limit).Find(&samples).Error; err != nil {
		return nil, err
	}
	latest := latestPlatformVariableSamples(samples)
	byVariable := map[uint][]models.PlatformVariableSample{}
	for _, sample := range latest {
		byVariable[sample.VariableID] = append(byVariable[sample.VariableID], sample)
	}
	return byVariable, nil
}

func transformGroupBy(rule models.JSONB) []string {
	raw, ok := rule["group_by"].([]any)
	if !ok || len(raw) == 0 {
		return []string{"cluster_id", "node_id", "subject_type", "subject_key"}
	}
	values := []string{}
	for _, item := range raw {
		if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
			values = append(values, value)
		}
	}
	if len(values) == 0 {
		return []string{"cluster_id", "node_id", "subject_type", "subject_key"}
	}
	return values
}

func buildTransformGroups(inputs []transformInputConfig, variables map[string]models.PlatformVariable, latest map[uint][]models.PlatformVariableSample, groupBy []string) map[string]*transformGroup {
	groups := map[string]*transformGroup{}
	for _, input := range inputs {
		variable, ok := variables[input.Key]
		if !ok {
			continue
		}
		for _, sample := range latest[variable.ID] {
			key := transformSampleGroupKey(sample, groupBy)
			group := groups[key]
			if group == nil {
				group = &transformGroup{
					ClusterID:   sample.ClusterID,
					NodeID:      sample.NodeID,
					SubjectType: sample.SubjectType,
					SubjectKey:  sample.SubjectKey,
					Labels:      ensureJSONB(sample.Labels),
					ObservedAt:  sample.ObservedAt,
					Inputs:      map[string][]transformInputSample{},
				}
				groups[key] = group
			}
			if sample.ObservedAt.After(group.ObservedAt) {
				group.ObservedAt = sample.ObservedAt
			}
			mergeJSONBInto(group.Labels, sample.Labels)
			group.Inputs[input.Alias] = append(group.Inputs[input.Alias], transformInputSample{Variable: variable, Sample: sample})
		}
	}
	for key, group := range groups {
		for _, input := range inputs {
			if input.Required {
				if len(group.Inputs[input.Alias]) == 0 {
					delete(groups, key)
					break
				}
			}
		}
	}
	return groups
}

func transformSampleGroupKey(sample models.PlatformVariableSample, groupBy []string) string {
	parts := make([]string, 0, len(groupBy))
	for _, key := range groupBy {
		switch {
		case key == "cluster_id":
			parts = append(parts, fmt.Sprintf("cluster_id=%d", uintPointerValue(sample.ClusterID)))
		case key == "node_id":
			parts = append(parts, fmt.Sprintf("node_id=%d", uintPointerValue(sample.NodeID)))
		case key == "subject_type":
			parts = append(parts, "subject_type="+sample.SubjectType)
		case key == "subject_key":
			parts = append(parts, "subject_key="+sample.SubjectKey)
		case strings.HasPrefix(key, "label."):
			label := strings.TrimPrefix(key, "label.")
			parts = append(parts, label+"="+strings.TrimSpace(fmt.Sprint(sample.Labels[label])))
		default:
			parts = append(parts, key+"=")
		}
	}
	return strings.Join(parts, "|")
}

func applyTransformRule(variable models.PlatformVariable, inputs []transformInputConfig, groups map[string]*transformGroup, rule models.JSONB) []PlatformVariablePreviewSample {
	samples := make([]PlatformVariablePreviewSample, 0, len(groups))
	valueExpression := configString(rule, "value", "")
	defaultValue := configString(rule, "default_value", "")
	labelTemplates := transformRuleStringMap(rule, "labels")
	statusRules := transformRuleList(rule, "status_rules")
	valueRules := transformRuleList(rule, "rules")
	for _, group := range groups {
		if !transformGroupMatchesFilters(group, inputs, transformRuleList(rule, "filters")) {
			continue
		}
		values := transformGroupValues(group, inputs)
		labels := ensureJSONB(group.Labels)
		for key, template := range labelTemplates {
			if rendered := renderTransformTemplate(template, values, labels); rendered != "" {
				labels[key] = rendered
			}
		}
		number, text, boolValue := transformRuleOutputValue(variable, values, labels, valueExpression, defaultValue, valueRules)
		status := transformRuleStatus(values, labels, statusRules)
		samples = append(samples, platformVariableSample(variable, group.ClusterID, group.NodeID, defaultString(configString(rule, "subject_type", ""), group.SubjectType), group.SubjectKey, labels, number, text, boolValue, group.ObservedAt))
		if status != "" {
			samples[len(samples)-1].Status = status
		}
	}
	return samples
}

func transformGroupValues(group *transformGroup, inputs []transformInputConfig) map[string]float64 {
	values := map[string]float64{}
	aggregateByAlias := map[string]string{}
	for _, input := range inputs {
		aggregateByAlias[input.Alias] = input.Aggregate
	}
	for alias, samples := range group.Inputs {
		numbers := make([]float64, 0, len(samples))
		for _, input := range samples {
			if input.Sample.ValueNumber != nil {
				numbers = append(numbers, *input.Sample.ValueNumber)
				continue
			}
			if input.Sample.ValueBool != nil {
				if *input.Sample.ValueBool {
					numbers = append(numbers, 1)
				} else {
					numbers = append(numbers, 0)
				}
			}
		}
		if len(numbers) == 0 {
			continue
		}
		values[alias] = aggregateFloatValues(numbers, aggregateByAlias[alias])
	}
	return values
}

func aggregateFloatValues(values []float64, aggregate string) float64 {
	if len(values) == 0 {
		return 0
	}
	switch strings.TrimSpace(aggregate) {
	case "sum":
		var total float64
		for _, value := range values {
			total += value
		}
		return total
	case "avg", "mean":
		var total float64
		for _, value := range values {
			total += value
		}
		return total / float64(len(values))
	case "min":
		result := values[0]
		for _, value := range values[1:] {
			if value < result {
				result = value
			}
		}
		return result
	case "max":
		result := values[0]
		for _, value := range values[1:] {
			if value > result {
				result = value
			}
		}
		return result
	case "count":
		return float64(len(values))
	case "first":
		return values[len(values)-1]
	case "last", "":
		return values[0]
	default:
		return values[0]
	}
}

func transformRuleOutputValue(variable models.PlatformVariable, values map[string]float64, labels models.JSONB, expression string, defaultValue string, rules []models.JSONB) (*float64, string, *bool) {
	for _, rule := range rules {
		if condition := configString(rule, "condition", ""); condition != "" && !evaluateTransformCondition(condition, values) {
			continue
		}
		return transformRuleLiteralValue(variable, renderTransformTemplate(configString(rule, "value", ""), values, labels), values, rule)
	}
	if expression == "" {
		expression = defaultValue
	}
	if expression == "" {
		return nil, "", nil
	}
	return transformRuleLiteralValue(variable, renderTransformTemplate(expression, values, labels), values, models.JSONB{})
}

func transformRuleLiteralValue(variable models.PlatformVariable, value string, values map[string]float64, rule models.JSONB) (*float64, string, *bool) {
	value = transformRuleLookupValue(value, rule)
	switch variable.ValueType {
	case "number":
		result, err := evalNumericExpression(value, values)
		if err != nil {
			return nil, value, nil
		}
		result = normalizeMetricValue(variable.Unit, result)
		return &result, "", nil
	case "bool":
		parsed := strings.EqualFold(value, "true") || value == "1" || strings.EqualFold(value, "yes") || strings.EqualFold(value, "ok")
		return nil, "", &parsed
	default:
		return nil, value, nil
	}
}

func transformRuleLookupValue(value string, rule models.JSONB) string {
	raw, ok := rule["lookup"]
	if !ok || raw == nil {
		return value
	}
	lookup, ok := jsonMap(raw)
	if !ok {
		return value
	}
	if mapped, ok := lookup[value]; ok {
		return strings.TrimSpace(fmt.Sprint(mapped))
	}
	if mapped, ok := lookup["default"]; ok {
		return strings.TrimSpace(fmt.Sprint(mapped))
	}
	return value
}

func transformRuleStatus(values map[string]float64, labels models.JSONB, rules []models.JSONB) string {
	for _, rule := range rules {
		if condition := configString(rule, "condition", ""); condition != "" && !evaluateTransformCondition(condition, values) {
			continue
		}
		if status := renderTransformTemplate(configString(rule, "status", ""), values, labels); status != "" {
			return status
		}
	}
	return ""
}

func transformGroupMatchesFilters(group *transformGroup, inputs []transformInputConfig, filters []models.JSONB) bool {
	values := transformGroupValues(group, inputs)
	for _, filter := range filters {
		if condition := configString(filter, "condition", ""); condition != "" && !evaluateTransformCondition(condition, values) {
			return false
		}
	}
	return true
}

func transformRuleStringMap(rule models.JSONB, key string) map[string]string {
	return extractRuleStringMap(rule, key)
}

func transformRuleList(rule models.JSONB, key string) []models.JSONB {
	raw, ok := rule[key].([]any)
	if !ok {
		return nil
	}
	items := []models.JSONB{}
	for _, rawItem := range raw {
		if item, ok := jsonMap(rawItem); ok {
			items = append(items, models.JSONB(item))
		}
	}
	return items
}

func renderTransformTemplate(template string, values map[string]float64, labels models.JSONB) string {
	template = strings.TrimSpace(template)
	if template == "" {
		return ""
	}
	re := regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)
	return re.ReplaceAllStringFunc(template, func(match string) string {
		parts := re.FindStringSubmatch(match)
		if len(parts) < 2 {
			return ""
		}
		expr := strings.TrimSpace(parts[1])
		if strings.HasPrefix(expr, "labels.") {
			return strings.TrimSpace(fmt.Sprint(labels[strings.TrimPrefix(expr, "labels.")]))
		}
		if value, ok := values[expr]; ok {
			return strconv.FormatFloat(value, 'f', -1, 64)
		}
		result, err := evalNumericExpression(expr, values)
		if err != nil {
			return ""
		}
		return strconv.FormatFloat(result, 'f', -1, 64)
	})
}

func evaluateTransformCondition(condition string, values map[string]float64) bool {
	operators := []string{">=", "<=", "==", "!=", ">", "<"}
	for _, operator := range operators {
		if index := strings.Index(condition, operator); index > 0 {
			left := strings.TrimSpace(condition[:index])
			right := strings.TrimSpace(condition[index+len(operator):])
			leftValue, leftErr := evalNumericExpression(left, values)
			rightValue, rightErr := evalNumericExpression(right, values)
			if leftErr != nil || rightErr != nil {
				return false
			}
			switch operator {
			case ">=":
				return leftValue >= rightValue
			case "<=":
				return leftValue <= rightValue
			case "==":
				return leftValue == rightValue
			case "!=":
				return leftValue != rightValue
			case ">":
				return leftValue > rightValue
			case "<":
				return leftValue < rightValue
			}
		}
	}
	value, err := evalNumericExpression(condition, values)
	return err == nil && value != 0
}

type numericExpressionParser struct {
	tokens []string
	pos    int
	values map[string]float64
}

func evalNumericExpression(expression string, values map[string]float64) (float64, error) {
	if value, ok, err := evalNumericFunctionExpression(strings.TrimSpace(expression), values); ok || err != nil {
		return value, err
	}
	parser := numericExpressionParser{tokens: tokenizeNumericExpression(expression), values: values}
	if len(parser.tokens) == 0 {
		return 0, fmt.Errorf("empty expression")
	}
	value, err := parser.parseExpression()
	if err != nil {
		return 0, err
	}
	if parser.pos < len(parser.tokens) {
		return 0, fmt.Errorf("unexpected token %s", parser.tokens[parser.pos])
	}
	return value, nil
}

func evalNumericFunctionExpression(expression string, values map[string]float64) (float64, bool, error) {
	open := strings.Index(expression, "(")
	if open <= 0 || !strings.HasSuffix(expression, ")") {
		return 0, false, nil
	}
	name := strings.TrimSpace(expression[:open])
	args := splitFunctionArgs(expression[open+1 : len(expression)-1])
	if len(args) == 0 {
		return 0, true, fmt.Errorf("empty function arguments")
	}
	argValues := make([]float64, 0, len(args))
	for _, arg := range args {
		value, err := evalNumericExpression(arg, values)
		if err != nil {
			if name == "fallback" {
				continue
			}
			return 0, true, err
		}
		argValues = append(argValues, value)
	}
	if len(argValues) == 0 {
		return 0, true, fmt.Errorf("no usable function arguments")
	}
	value, err := applyNumericFunction(name, argValues)
	if err != nil {
		return 0, false, nil
	}
	return value, true, nil
}

func applyNumericFunction(name string, values []float64) (float64, error) {
	if len(values) == 0 {
		return 0, fmt.Errorf("no usable function arguments")
	}
	switch strings.TrimSpace(name) {
	case "fallback", "coalesce", "first":
		return values[0], nil
	case "sum":
		var total float64
		for _, value := range values {
			total += value
		}
		return total, nil
	case "avg", "mean":
		var total float64
		for _, value := range values {
			total += value
		}
		return total / float64(len(values)), nil
	case "min":
		return aggregateFloatValues(values, "min"), nil
	case "max":
		return aggregateFloatValues(values, "max"), nil
	case "count":
		return float64(len(values)), nil
	default:
		return 0, fmt.Errorf("unknown function %s", name)
	}
}

func splitFunctionArgs(raw string) []string {
	args := []string{}
	depth := 0
	start := 0
	for index, ch := range raw {
		switch ch {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				if value := strings.TrimSpace(raw[start:index]); value != "" {
					args = append(args, value)
				}
				start = index + 1
			}
		}
	}
	if value := strings.TrimSpace(raw[start:]); value != "" {
		args = append(args, value)
	}
	return args
}

func tokenizeNumericExpression(expression string) []string {
	tokens := []string{}
	for index := 0; index < len(expression); {
		ch := expression[index]
		if ch == ' ' || ch == '\t' || ch == '\n' {
			index++
			continue
		}
		if strings.ContainsRune("+-*/(),", rune(ch)) {
			tokens = append(tokens, string(ch))
			index++
			continue
		}
		start := index
		for index < len(expression) {
			next := expression[index]
			if next == ' ' || next == '\t' || next == '\n' || strings.ContainsRune("+-*/(),", rune(next)) {
				break
			}
			index++
		}
		tokens = append(tokens, expression[start:index])
	}
	return tokens
}

func (parser *numericExpressionParser) parseExpression() (float64, error) {
	value, err := parser.parseTerm()
	if err != nil {
		return 0, err
	}
	for parser.match("+") || parser.match("-") {
		operator := parser.tokens[parser.pos-1]
		right, err := parser.parseTerm()
		if err != nil {
			return 0, err
		}
		if operator == "+" {
			value += right
		} else {
			value -= right
		}
	}
	return value, nil
}

func (parser *numericExpressionParser) parseTerm() (float64, error) {
	value, err := parser.parseFactor()
	if err != nil {
		return 0, err
	}
	for parser.match("*") || parser.match("/") {
		operator := parser.tokens[parser.pos-1]
		right, err := parser.parseFactor()
		if err != nil {
			return 0, err
		}
		if operator == "*" {
			value *= right
		} else {
			if right == 0 {
				return 0, fmt.Errorf("division by zero")
			}
			value /= right
		}
	}
	return value, nil
}

func (parser *numericExpressionParser) parseFactor() (float64, error) {
	if parser.match("-") {
		value, err := parser.parseFactor()
		return -value, err
	}
	if parser.match("(") {
		value, err := parser.parseExpression()
		if err != nil {
			return 0, err
		}
		if !parser.match(")") {
			return 0, fmt.Errorf("missing closing parenthesis")
		}
		return value, nil
	}
	if parser.pos >= len(parser.tokens) {
		return 0, fmt.Errorf("unexpected end")
	}
	token := parser.tokens[parser.pos]
	parser.pos++
	if value, err := strconv.ParseFloat(token, 64); err == nil {
		return value, nil
	}
	if parser.match("(") {
		values := []float64{}
		if parser.match(")") {
			return 0, fmt.Errorf("empty function arguments")
		}
		for {
			value, err := parser.parseExpression()
			if err != nil {
				if token == "fallback" || token == "coalesce" {
					for parser.pos < len(parser.tokens) && parser.tokens[parser.pos] != "," && parser.tokens[parser.pos] != ")" {
						parser.pos++
					}
				} else {
					return 0, err
				}
			} else {
				values = append(values, value)
			}
			if parser.match(")") {
				break
			}
			if !parser.match(",") {
				return 0, fmt.Errorf("missing function argument separator")
			}
		}
		return applyNumericFunction(token, values)
	}
	if value, ok := parser.values[token]; ok {
		return value, nil
	}
	return 0, fmt.Errorf("unknown variable %s", token)
}

func (parser *numericExpressionParser) match(token string) bool {
	if parser.pos >= len(parser.tokens) || parser.tokens[parser.pos] != token {
		return false
	}
	parser.pos++
	return true
}

func mergeJSONBInto(target models.JSONB, source models.JSONB) {
	for key, value := range source {
		if _, exists := target[key]; exists {
			continue
		}
		target[key] = value
	}
}

func uintPointerValue(value *uint) uint {
	if value == nil {
		return 0
	}
	return *value
}

func maxInt(left int, right int) int {
	if left > right {
		return left
	}
	return right
}

func collectVariablesIndividually(ctx context.Context, variables []models.PlatformVariable, clusterID *uint, limit int) ([]models.PlatformVariableSample, error) {
	samples := []models.PlatformVariableSample{}
	var firstErr error
	for _, variable := range variables {
		collected, err := CollectPlatformVariableSamples(ctx, variable, clusterID, nil, limit)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		samples = append(samples, collected...)
	}
	return samples, firstErr
}

func collectJobMonitoringVariablesSamples(ctx context.Context, variables []models.PlatformVariable, clusterID *uint, limit int) ([]models.PlatformVariableSample, error) {
	if clusterID == nil || *clusterID == 0 {
		return nil, fmt.Errorf("cluster_id is required")
	}
	cluster, dataSource, config, err := variableClusterMonitoringContext(clusterID)
	if err != nil {
		return nil, err
	}
	templateConfig := jobMonitoringTemplateConfig(cluster)
	jobConfig := parseJobMetricConfig(config, templateConfig)
	response := JobMonitoringResponse{Items: []JobMonitoringItem{}}
	ginCtx := &gin.Context{Request: &http.Request{}}
	if err := fillJobMonitoringResponse(ginCtx, dataSource, cluster, jobConfig, "", "", "cpu", "desc", 1, limit, &response); err != nil {
		return nil, err
	}
	clusterIDValue := cluster.ID
	samples := []models.PlatformVariableSample{}
	for _, variable := range variables {
		field := configString(variable.Config, "field", "")
		if field == "" {
			continue
		}
		previewSamples := make([]PlatformVariablePreviewSample, 0, len(response.Items))
		for _, item := range response.Items {
			number, text, boolValue, ok := jobVariableValue(item, field)
			if !ok {
				continue
			}
			labels := models.JSONB{
				"job_id":      item.JobID,
				"user":        item.User,
				"state":       item.State,
				"partition":   item.Partition,
				"nodes":       item.Nodes,
				"roles":       item.Roles,
				"gpu_indexes": item.GPUIndexes,
			}
			observedAt := time.Now()
			if item.ObservedAt != nil {
				observedAt = *item.ObservedAt
			}
			previewSamples = append(previewSamples, platformVariableSample(variable, &clusterIDValue, nil, "job", item.JobID, labels, number, text, boolValue, observedAt))
		}
		samples = append(samples, platformVariablePreviewSamplesToModels(variable, previewSamples)...)
	}
	return samples, nil
}

func collectNodeHealthVariablesSamples(ctx context.Context, variables []models.PlatformVariable, clusterID *uint, limit int) ([]models.PlatformVariableSample, error) {
	if clusterID == nil || *clusterID == 0 {
		return nil, fmt.Errorf("cluster_id is required")
	}
	cluster, dataSource, config, err := variableClusterMonitoringContext(clusterID)
	if err != nil {
		return nil, err
	}
	var nodes []models.Node
	query := database.DB.Where("cluster_id = ?", cluster.ID).Order("hostname ASC")
	if limit > 0 {
		query = query.Limit(limit)
	}
	if err := query.Find(&nodes).Error; err != nil {
		return nil, err
	}
	columns, templateSource := nodeHealthTableColumns(cluster, nodes, config)
	response, _ := buildNodeTableMetricsResponse(ctx, cluster, nodes, dataSource, config, columns, templateSource, "")
	clusterIDValue := cluster.ID
	samples := []models.PlatformVariableSample{}
	for _, variable := range variables {
		field := configString(variable.Config, "field", "")
		if field == "" {
			continue
		}
		previewSamples := make([]PlatformVariablePreviewSample, 0, len(response.Rows))
		for _, row := range response.Rows {
			value, ok := row.Values[field]
			if !ok {
				continue
			}
			labels := models.JSONB{"hostname": row.Hostname}
			observedAt := time.Now()
			if value.ObservedAt != nil {
				observedAt = *value.ObservedAt
			}
			text := value.Status
			if value.Message != "" {
				labels["message"] = value.Message
			}
			previewSamples = append(previewSamples, platformVariableSample(variable, &clusterIDValue, &row.NodeID, "node", row.Hostname, labels, value.Value, text, nil, observedAt))
		}
		samples = append(samples, platformVariablePreviewSamplesToModels(variable, previewSamples)...)
	}
	return samples, nil
}

func platformVariablePreviewSamplesToModels(variable models.PlatformVariable, samples []PlatformVariablePreviewSample) []models.PlatformVariableSample {
	now := time.Now()
	var expiresAt *time.Time
	if variable.RetentionSeconds > 0 {
		value := now.Add(time.Duration(variable.RetentionSeconds) * time.Second)
		expiresAt = &value
	}
	modelsSamples := make([]models.PlatformVariableSample, 0, len(samples))
	for _, sample := range samples {
		modelsSamples = append(modelsSamples, models.PlatformVariableSample{
			VariableID:  variable.ID,
			ClusterID:   sample.ClusterID,
			NodeID:      sample.NodeID,
			SubjectType: sample.SubjectType,
			SubjectKey:  sample.SubjectKey,
			Labels:      ensureJSONB(sample.Labels),
			ValueNumber: sample.ValueNumber,
			ValueString: sample.ValueString,
			ValueBool:   sample.ValueBool,
			Status:      defaultString(sample.Status, "normal"),
			ObservedAt:  sample.ObservedAt,
			ExpiresAt:   expiresAt,
		})
	}
	return modelsSamples
}

func validPlatformVariableValueType(value string) bool {
	switch value {
	case "number", "string", "bool", "enum", "table", "query":
		return true
	default:
		return false
	}
}

func metricTemplateExists(id uint) bool {
	var count int64
	if err := database.DB.Model(&models.MetricTemplate{}).Where("id = ?", id).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

func platformVariableExists(id uint) bool {
	var count int64
	if err := database.DB.Model(&models.PlatformVariable{}).Where("id = ?", id).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

type promQLVariableSource struct{}

func (promQLVariableSource) Preview(ctx context.Context, variable models.PlatformVariable, opts platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error) {
	query := configString(variable.Config, "query", "")
	if query == "" {
		return nil, nil, fmt.Errorf("config.query is required")
	}
	dataSource, cluster, err := variableDataSourceAndCluster(variable, opts.ClusterID)
	if err != nil {
		return nil, nil, err
	}
	if dataSource.Type != "prometheus" {
		return nil, nil, fmt.Errorf("unsupported data source type")
	}
	if cluster != nil {
		query = renderMetricQuery(query, cluster.Code, "", "")
	}
	result, err := queryPrometheus(ctx, dataSource, query)
	if err != nil {
		return nil, nil, err
	}
	if rule, ok := configMap(variable.Config, "extract_rule"); ok && len(rule) > 0 {
		return extractPrometheusVariableSamples(variable, cluster, result.Data.Result, rule), defaultPlatformVariablePreviewColumns(), nil
	}
	subjectType := configString(variable.Config, "subject_type", variable.ScopeType)
	subjectLabel := configString(variable.Config, "subject_label", "")
	nodeLabel := configString(variable.Config, "node_label", "instance")
	samples := make([]PlatformVariablePreviewSample, 0, len(result.Data.Result))
	for _, item := range result.Data.Result {
		value := normalizeMetricValue(variable.Unit, prometheusSampleValue(item))
		labels := models.JSONB{}
		for key, labelValue := range item.Metric {
			labels[key] = labelValue
		}
		subjectKey := ""
		if subjectLabel != "" {
			subjectKey = item.Metric[subjectLabel]
		}
		if subjectKey == "" && subjectType == "node" {
			subjectKey = hostnameFromInstance(item.Metric[nodeLabel])
		}
		if subjectKey == "" {
			subjectKey = strings.Join(sortedMetricLabels(item.Metric), ",")
		}
		var clusterID *uint
		if cluster != nil {
			id := cluster.ID
			clusterID = &id
		}
		samples = append(samples, platformVariableSample(variable, clusterID, nil, subjectType, subjectKey, labels, &value, "", nil, prometheusSampleTimestampOrNow(item)))
	}
	return samples, defaultPlatformVariablePreviewColumns(), nil
}

func extractPrometheusVariableSamples(variable models.PlatformVariable, cluster *models.Cluster, results []PrometheusQueryResult, rule models.JSONB) []PlatformVariablePreviewSample {
	subjectType := configString(rule, "subject_type", defaultString(configString(variable.Config, "subject_type", ""), variable.ScopeType))
	subjectTemplate := configString(rule, "subject_key", "")
	nodeTemplate := configString(rule, "node_key", "")
	valueTemplate := configString(rule, "value", "{{value}}")
	statusTemplate := configString(rule, "status", "")
	includeRawLabels := configBool(rule, "include_raw_labels", true)
	labelTemplates := extractRuleStringMap(rule, "labels")
	nodeIDs := platformVariableNodeIDIndex(cluster, results, nodeTemplate)
	samples := make([]PlatformVariablePreviewSample, 0, len(results))
	for _, item := range results {
		if !prometheusSampleMatchesExtractRule(item, rule) {
			continue
		}
		rawValue := prometheusSampleValue(item)
		labels := models.JSONB{}
		if includeRawLabels {
			for key, labelValue := range item.Metric {
				labels[key] = labelValue
			}
		}
		for key, template := range labelTemplates {
			if rendered := renderPrometheusSampleTemplate(template, item, rawValue); rendered != "" {
				labels[key] = rendered
			}
		}
		nextSubjectType := renderPrometheusSampleTemplate(subjectType, item, rawValue)
		if nextSubjectType == "" {
			nextSubjectType = variable.ScopeType
		}
		subjectKey := renderPrometheusSampleTemplate(subjectTemplate, item, rawValue)
		if subjectKey == "" {
			subjectKey = prometheusSampleDefaultSubjectKey(nextSubjectType, item)
		}
		var nodeID *uint
		if nodeTemplate != "" {
			if id, ok := nodeIDs[renderPrometheusSampleTemplate(nodeTemplate, item, rawValue)]; ok {
				nodeID = &id
			}
		}
		var clusterID *uint
		if cluster != nil {
			id := cluster.ID
			clusterID = &id
		}
		number, text, boolValue := extractRuleValue(variable, renderPrometheusSampleTemplate(valueTemplate, item, rawValue), rawValue)
		status := renderPrometheusSampleTemplate(statusTemplate, item, rawValue)
		samples = append(samples, platformVariableSample(variable, clusterID, nodeID, nextSubjectType, subjectKey, labels, number, text, boolValue, prometheusSampleTimestampOrNow(item)))
		if status != "" {
			samples[len(samples)-1].Status = status
		}
	}
	return samples
}

func platformVariableNodeIDIndex(cluster *models.Cluster, results []PrometheusQueryResult, nodeTemplate string) map[string]uint {
	if cluster == nil || cluster.ID == 0 || strings.TrimSpace(nodeTemplate) == "" {
		return map[string]uint{}
	}
	hostnames := map[string]struct{}{}
	for _, item := range results {
		if hostname := renderPrometheusSampleTemplate(nodeTemplate, item, prometheusSampleValue(item)); hostname != "" {
			hostnames[hostname] = struct{}{}
		}
	}
	if len(hostnames) == 0 {
		return map[string]uint{}
	}
	var nodes []models.Node
	if err := database.DB.Select("id", "hostname").
		Where("cluster_id = ? AND hostname IN ?", cluster.ID, stringSetKeys(hostnames)).
		Find(&nodes).Error; err != nil {
		return map[string]uint{}
	}
	index := map[string]uint{}
	for _, node := range nodes {
		index[node.Hostname] = node.ID
	}
	return index
}

func stringSetKeys(values map[string]struct{}) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func prometheusSampleDefaultSubjectKey(subjectType string, item PrometheusQueryResult) string {
	switch subjectType {
	case "node":
		if hostname := hostnameFromInstance(item.Metric["instance"]); hostname != "" {
			return hostname
		}
	case "cluster":
		if site := strings.TrimSpace(item.Metric["site"]); site != "" {
			return site
		}
	case "job":
		for _, label := range []string{"job_id", "jobid", "slurm_job_id"} {
			if value := strings.TrimSpace(item.Metric[label]); value != "" {
				return value
			}
		}
	}
	return strings.Join(sortedMetricLabels(item.Metric), ",")
}

func extractRuleValue(variable models.PlatformVariable, rendered string, rawValue float64) (*float64, string, *bool) {
	valueType := strings.TrimSpace(variable.ValueType)
	if rendered == "" || rendered == "{{value}}" {
		rendered = strconv.FormatFloat(rawValue, 'f', -1, 64)
	}
	switch valueType {
	case "number":
		value, err := strconv.ParseFloat(strings.TrimSpace(rendered), 64)
		if err != nil {
			return nil, rendered, nil
		}
		value = normalizeMetricValue(variable.Unit, value)
		return &value, "", nil
	case "bool":
		parsed := strings.EqualFold(rendered, "true") || rendered == "1" || strings.EqualFold(rendered, "yes") || strings.EqualFold(rendered, "ok")
		return nil, "", &parsed
	default:
		return nil, rendered, nil
	}
}

func extractRuleStringMap(rule models.JSONB, key string) map[string]string {
	raw, ok := rule[key]
	if !ok || raw == nil {
		return map[string]string{}
	}
	values := map[string]string{}
	switch typed := raw.(type) {
	case map[string]any:
		for k, v := range typed {
			values[k] = strings.TrimSpace(fmt.Sprint(v))
		}
	case models.JSONB:
		for k, v := range typed {
			values[k] = strings.TrimSpace(fmt.Sprint(v))
		}
	}
	return values
}

func prometheusSampleMatchesExtractRule(item PrometheusQueryResult, rule models.JSONB) bool {
	raw, ok := rule["filters"]
	if !ok || raw == nil {
		return true
	}
	filters, ok := raw.([]any)
	if !ok {
		return true
	}
	for _, rawFilter := range filters {
		filter, ok := jsonMap(rawFilter)
		if !ok {
			continue
		}
		label := strings.TrimSpace(fmt.Sprint(filter["label"]))
		operator := strings.TrimSpace(fmt.Sprint(filter["operator"]))
		expected := strings.TrimSpace(fmt.Sprint(filter["value"]))
		actual := strings.TrimSpace(item.Metric[label])
		if !extractRuleFilterMatches(actual, operator, expected) {
			return false
		}
	}
	return true
}

func extractRuleFilterMatches(actual string, operator string, expected string) bool {
	switch operator {
	case "", "=", "==", "eq":
		return actual == expected
	case "!=", "ne":
		return actual != expected
	case "exists":
		return actual != ""
	case "not_exists":
		return actual == ""
	case "=~", "regex":
		ok, _ := regexp.MatchString(expected, actual)
		return ok
	case "!~", "not_regex":
		ok, _ := regexp.MatchString(expected, actual)
		return !ok
	default:
		return true
	}
}

func renderPrometheusSampleTemplate(template string, item PrometheusQueryResult, value float64) string {
	template = strings.TrimSpace(template)
	if template == "" {
		return ""
	}
	re := regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)
	return re.ReplaceAllStringFunc(template, func(match string) string {
		parts := re.FindStringSubmatch(match)
		if len(parts) < 2 {
			return ""
		}
		return evalPrometheusSampleExpression(parts[1], item, value)
	})
}

func evalPrometheusSampleExpression(expression string, item PrometheusQueryResult, value float64) string {
	segments := strings.Split(expression, "|")
	base := strings.TrimSpace(segments[0])
	result := ""
	switch {
	case base == "value":
		result = strconv.FormatFloat(value, 'f', -1, 64)
	case base == "timestamp":
		if observedAt := prometheusSampleTimestamp(item); observedAt != nil {
			result = strconv.FormatFloat(float64(observedAt.Unix()), 'f', 0, 64)
		}
	case strings.HasPrefix(base, "labels."):
		result = strings.TrimSpace(item.Metric[strings.TrimPrefix(base, "labels.")])
	case strings.HasPrefix(base, "label."):
		result = strings.TrimSpace(item.Metric[strings.TrimPrefix(base, "label.")])
	default:
		result = base
	}
	for _, rawPipe := range segments[1:] {
		pipe := strings.TrimSpace(rawPipe)
		switch {
		case pipe == "hostname":
			result = hostnameFromInstance(result)
		case strings.HasPrefix(pipe, "default:"):
			if result == "" {
				result = strings.TrimPrefix(pipe, "default:")
			}
		case strings.HasPrefix(pipe, "or:"):
			if result == "" {
				result = strings.TrimSpace(item.Metric[strings.TrimPrefix(pipe, "or:")])
			}
		}
	}
	return result
}

type jobMonitoringVariableSource struct{}

func (jobMonitoringVariableSource) Preview(ctx context.Context, variable models.PlatformVariable, opts platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error) {
	cluster, dataSource, config, err := variableClusterMonitoringContext(opts.ClusterID)
	if err != nil {
		return nil, nil, err
	}
	templateConfig := jobMonitoringTemplateConfig(cluster)
	jobConfig := parseJobMetricConfig(config, templateConfig)
	sortBy := configString(variable.Config, "sort", "cpu")
	sortOrder := configString(variable.Config, "sort_order", "desc")
	response := JobMonitoringResponse{Items: []JobMonitoringItem{}}
	ginCtx := &gin.Context{Request: &http.Request{}}
	if err := fillJobMonitoringResponse(ginCtx, dataSource, cluster, jobConfig, configString(variable.Config, "user", ""), configString(variable.Config, "node", ""), sortBy, sortOrder, 1, opts.Limit, &response); err != nil {
		return nil, nil, err
	}
	field := jobPreviewFieldForVariable(variable)
	if field == "" {
		return nil, nil, fmt.Errorf("config.field is required")
	}
	samples := make([]PlatformVariablePreviewSample, 0, len(response.Items))
	clusterID := cluster.ID
	for _, item := range response.Items {
		number, text, boolValue, ok := jobVariableValue(item, field)
		if !ok {
			continue
		}
		labels := models.JSONB{
			"job_id":    item.JobID,
			"user":      item.User,
			"state":     item.State,
			"partition": item.Partition,
			"nodes":     item.Nodes,
			"roles":     item.Roles,
		}
		observedAt := time.Now()
		if item.ObservedAt != nil {
			observedAt = *item.ObservedAt
		}
		samples = append(samples, platformVariableSample(variable, &clusterID, nil, "job", item.JobID, labels, number, text, boolValue, observedAt))
	}
	return samples, defaultPlatformVariablePreviewColumns(), nil
}

func jobPreviewFieldForVariable(variable models.PlatformVariable) string {
	if field := configString(variable.Config, "field", ""); field != "" {
		return field
	}
	if field := configString(variable.Config, "preview_field", ""); field != "" {
		return field
	}
	return "job_id"
}

type nodeHealthVariableSource struct{}

func (nodeHealthVariableSource) Preview(ctx context.Context, variable models.PlatformVariable, opts platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error) {
	cluster, dataSource, config, err := variableClusterMonitoringContext(opts.ClusterID)
	if err != nil {
		return nil, nil, err
	}
	var nodes []models.Node
	query := database.DB.Where("cluster_id = ?", cluster.ID).Order("hostname ASC")
	if opts.NodeID != nil {
		query = query.Where("id = ?", *opts.NodeID)
	}
	if err := query.Limit(opts.Limit).Find(&nodes).Error; err != nil {
		return nil, nil, err
	}
	columns, templateSource := nodeHealthTableColumns(cluster, nodes, config)
	response, _ := buildNodeTableMetricsResponse(ctx, cluster, nodes, dataSource, config, columns, templateSource, "")
	field := configString(variable.Config, "field", "")
	if field == "" {
		return nil, nil, fmt.Errorf("config.field is required")
	}
	clusterID := cluster.ID
	samples := make([]PlatformVariablePreviewSample, 0, len(response.Rows))
	for _, row := range response.Rows {
		value, ok := row.Values[field]
		if !ok {
			continue
		}
		labels := models.JSONB{"hostname": row.Hostname}
		observedAt := time.Now()
		if value.ObservedAt != nil {
			observedAt = *value.ObservedAt
		}
		text := value.Status
		if value.Message != "" {
			labels["message"] = value.Message
		}
		samples = append(samples, platformVariableSample(variable, &clusterID, &row.NodeID, "node", row.Hostname, labels, value.Value, text, nil, observedAt))
	}
	return samples, defaultPlatformVariablePreviewColumns(), nil
}

type configRuleVariableSource struct{}

func (configRuleVariableSource) Preview(ctx context.Context, variable models.PlatformVariable, opts platformVariablePreviewOptions) ([]PlatformVariablePreviewSample, []PlatformVariablePreviewColumn, error) {
	observedAt := time.Now()
	sample := PlatformVariablePreviewSample{
		SubjectType: defaultString(variable.ScopeType, "global"),
		SubjectKey:  variable.Key,
		ValueString: configRulePreviewValue(variable),
		Labels:      models.JSONB{"source_type": variable.SourceType, "display_section": configString(variable.Config, "display_section", "")},
		Status:      "normal",
		ObservedAt:  observedAt,
	}
	return []PlatformVariablePreviewSample{sample}, defaultPlatformVariablePreviewColumns(), nil
}

func configRulePreviewValue(variable models.PlatformVariable) string {
	if query := configString(variable.Config, "query", ""); query != "" {
		return query
	}
	if values := configStringList(variable.Config, "values"); len(values) > 0 {
		return strings.Join(values, ", ")
	}
	if section := configString(variable.Config, "display_section", ""); section != "" {
		return section
	}
	return variable.Key
}

func variableClusterMonitoringContext(clusterID *uint) (models.Cluster, models.DataSource, models.JSONB, error) {
	if clusterID == nil || *clusterID == 0 {
		return models.Cluster{}, models.DataSource{}, nil, fmt.Errorf("cluster_id is required: 作业监控、节点健康和监控表格变量需要先选择集群，平台才能知道使用哪一个 Prometheus 数据源和模板绑定")
	}
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", *clusterID).First(&cluster).Error; err != nil {
		return models.Cluster{}, models.DataSource{}, nil, fmt.Errorf("cluster not found")
	}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	if err != nil {
		return models.Cluster{}, models.DataSource{}, nil, err
	}
	if !ok {
		return models.Cluster{}, models.DataSource{}, nil, fmt.Errorf("cluster monitoring data source not found")
	}
	return cluster, dataSource, config, nil
}

func platformVariableLineage(variable models.PlatformVariable) []PlatformVariableLineageItem {
	switch variable.SourceType {
	case "job_monitoring":
		return jobMonitoringVariableLineage(variable)
	case "node_health":
		return []PlatformVariableLineageItem{
			{
				Stage:       "node_table_query",
				Title:       "节点健康列查询",
				Field:       configString(variable.Config, "field", ""),
				Query:       configString(variable.Config, "query", ""),
				Description: "节点健康页按模板列查询 Prometheus，按 instance 合并到节点行后，再从 field 指定的列读取变量值。",
			},
		}
	case "promql":
		lineage := []PlatformVariableLineageItem{
			{
				Stage:       "promql_query",
				Title:       "直接 PromQL 查询",
				Query:       configString(variable.Config, "query", ""),
				Description: "平台直接执行该 PromQL，并按返回标签生成样本对象。",
			},
		}
		if rule, ok := configMap(variable.Config, "extract_rule"); ok && len(rule) > 0 {
			lineage = append(lineage, PlatformVariableLineageItem{
				Stage:       "extract_rule",
				Title:       "样本提取规则",
				Query:       platformVariableRuleSummary(rule),
				Description: "按 extract_rule 将 Prometheus 的 labels/value/timestamp 转换成平台变量样本。",
			})
		}
		return lineage
	case "transform":
		lineage := []PlatformVariableLineageItem{}
		for _, input := range transformRuleInputs(variable.Config) {
			lineage = append(lineage, PlatformVariableLineageItem{
				Stage:       "transform_input",
				Title:       input.Alias,
				VariableKey: input.Key,
				Description: "转换变量输入样本，表达式和模板通过 alias 引用该输入值。",
			})
		}
		if rule, ok := configMap(variable.Config, "transform_rule"); ok && len(rule) > 0 {
			lineage = append(lineage, PlatformVariableLineageItem{
				Stage:       "transform_rule",
				Title:       "转换规则",
				Query:       platformVariableRuleSummary(rule),
				Description: "按 transform_rule 对输入变量样本分组、过滤、计算，并生成新的平台变量样本。",
			})
		}
		return lineage
	case "datasource":
		return []PlatformVariableLineageItem{
			{
				Stage:       "datasource_rule",
				Title:       defaultString(variable.Name, variable.Key),
				VariableKey: variable.Key,
				Query:       configString(variable.Config, "query", ""),
				Description: "这是数据源发现或同步规则变量。数据源相关任务读取该变量配置生成实际查询，并把结果写入资产或缓存。",
			},
		}
	case "scheduler":
		return []PlatformVariableLineageItem{
			{
				Stage:       "scheduler_rule",
				Title:       defaultString(variable.Name, variable.Key),
				VariableKey: variable.Key,
				Query:       platformVariableRuleSummary(variable.Config),
				Description: "这是调度器规则变量。作业监控、告警和后台任务可引用该变量，统一使用平台维护的调度判断规则。",
			},
		}
	default:
		return nil
	}
}

func platformVariableRuleSummary(rule models.JSONB) string {
	bytes, err := json.Marshal(rule)
	if err != nil {
		return ""
	}
	return string(bytes)
}

func jobMonitoringVariableLineage(variable models.PlatformVariable) []PlatformVariableLineageItem {
	section := configString(variable.Config, "display_section", "")
	field := configString(variable.Config, "field", "")
	lineage := []PlatformVariableLineageItem{}
	if section == "job_query" {
		lineage = append(lineage, PlatformVariableLineageItem{
			Stage:       "job_query",
			Title:       defaultString(variable.Name, variable.Key),
			VariableKey: variable.Key,
			Kind:        configString(variable.Config, "kind", ""),
			Query:       configString(variable.Config, "query", ""),
			Description: "这是作业聚合的输入查询。kind 会匹配作业监控模板里的聚合规则；聚合规则决定查询样本写入 Job 对象的哪个字段。",
		})
		if aggregation := jobAggregationRuleLineage(configString(variable.Config, "kind", "")); aggregation != nil {
			lineage = append(lineage, *aggregation)
		}
		return lineage
	}
	if section == "job_aggregation" {
		lineage = append(lineage, PlatformVariableLineageItem{
			Stage:       "job_aggregation_rule",
			Title:       defaultString(variable.Name, variable.Key),
			VariableKey: variable.Key,
			Kind:        configString(variable.Config, "kind", ""),
			Query:       jobAggregationRuleSummary(variable.Config["actions"]),
			Description: "这是作业聚合规则变量。作业监控模板通过 variable_key 引用它，用 actions 声明查询样本如何写入 Job 字段、标签集合或观测时间。",
		})
		return lineage
	}
	if section == "job_table" || field != "" {
		lineage = append(lineage, PlatformVariableLineageItem{
			Stage:       "job_table_field",
			Title:       "读取作业明细字段",
			Field:       field,
			Description: "该变量不单独查询 Prometheus，而是从作业监控已经聚合好的 Job 对象读取 field 字段。",
		})
		for _, item := range jobMonitoringQueryVariables() {
			lineage = append(lineage, PlatformVariableLineageItem{
				Stage:       "job_query",
				Title:       item.Title,
				VariableKey: item.VariableKey,
				Kind:        item.Kind,
				Query:       item.Query,
				Description: item.Description,
			})
		}
		if derived := jobDerivedFieldLineage(field); derived != nil {
			lineage = append(lineage, *derived)
		}
		for _, rule := range defaultJobMonitoringAggregationRules() {
			lineage = append(lineage, PlatformVariableLineageItem{
				Stage:       "job_aggregation_rule",
				Title:       defaultString(rule.Title, rule.Kind),
				VariableKey: rule.VariableKey,
				Kind:        rule.Kind,
				Query:       jobAggregationActionsSummary(rule.Actions),
				Description: defaultString(rule.Description, "作业监控模板通过该规则把同 kind 的查询样本合并到 Job 对象。"),
			})
		}
		return lineage
	}
	return lineage
}

func jobAggregationRuleLineage(kind string) *PlatformVariableLineageItem {
	if kind == "" {
		return nil
	}
	for _, rule := range defaultJobMonitoringAggregationRules() {
		if rule.Kind != kind {
			continue
		}
		return &PlatformVariableLineageItem{
			Stage:       "job_aggregation_rule",
			Title:       defaultString(rule.Title, rule.Kind),
			VariableKey: rule.VariableKey,
			Kind:        rule.Kind,
			Query:       jobAggregationActionsSummary(rule.Actions),
			Description: defaultString(rule.Description, "作业监控模板通过该规则把同 kind 的查询样本合并到 Job 对象。"),
		}
	}
	return nil
}

func jobAggregationRuleSummary(raw any) string {
	return jobAggregationActionsSummary(parseJobMonitoringAggregationActions(raw))
}

func jobAggregationActionsSummary(actions []JobMonitoringAggregationAction) string {
	if len(actions) == 0 {
		return ""
	}
	if bytes, err := json.Marshal(actions); err == nil {
		return string(bytes)
	}
	return ""
}

func jobDerivedFieldLineage(field string) *PlatformVariableLineageItem {
	if field == "" {
		return nil
	}
	var variable models.PlatformVariable
	if err := database.DB.
		Where("enabled = ? AND source_type = ? AND config->>'derived_field' = ? AND config->>'field' = ?", true, "job_monitoring", "true", field).
		First(&variable).Error; err != nil {
		return nil
	}
	return &PlatformVariableLineageItem{
		Stage:       "derived_field",
		Title:       defaultString(variable.Name, variable.Key),
		VariableKey: variable.Key,
		Field:       field,
		Query:       jobDerivedFieldRuleSummary(variable.Config),
		Description: "该字段由平台变量中的派生规则生成，规则保存在变量 config.rules / config.template 中。",
	}
}

func jobDerivedFieldRuleSummary(config models.JSONB) string {
	parts := []string{}
	if template := configString(config, "template", ""); template != "" {
		parts = append(parts, "template="+template)
	}
	if defaultValue := configString(config, "default_value", ""); defaultValue != "" {
		parts = append(parts, "default="+defaultValue)
	}
	if rules, ok := config["rules"]; ok && rules != nil {
		if bytes, err := json.Marshal(rules); err == nil {
			parts = append(parts, "rules="+string(bytes))
		}
	}
	return strings.Join(parts, "; ")
}

func platformVariablePreviewMessage(variable models.PlatformVariable, samples []PlatformVariablePreviewSample) string {
	if len(samples) == 0 {
		return "预览成功，但当前条件没有返回样本。请检查集群、节点筛选、变量字段或底层查询是否有数据。"
	}
	switch variable.SourceType {
	case "job_monitoring":
		if configString(variable.Config, "display_section", "") == "job_table" {
			return "该变量从作业监控聚合后的 Job 明细字段读取，不直接执行单独的 PromQL。"
		}
		if configString(variable.Config, "display_section", "") == "job_query" {
			return "该变量作为作业监控查询源参与 Job 聚合，预览展示聚合后的字段样本；具体如何合并由同 kind 的聚合规则变量控制。"
		}
		if configString(variable.Config, "display_section", "") == "job_aggregation" {
			return "该变量定义作业监控聚合动作，不直接查询 Prometheus；预览展示应用聚合后的作业样本。"
		}
	case "node_health":
		return "该变量从节点健康表格列读取，查询逻辑由节点健康模板列和平台变量共同决定。"
	case "promql":
		if _, ok := configMap(variable.Config, "extract_rule"); ok {
			return "该变量执行 config.query 中的 PromQL，并按 extract_rule 转换成平台变量样本。"
		}
		return "该变量直接执行 config.query 中的 PromQL；未配置 extract_rule 时会使用 subject_label 等旧字段生成样本。"
	case "transform":
		return "该变量读取 inputs 指定的平台变量样本，并按 transform_rule 生成新的平台变量样本。"
	case "datasource":
		return "该变量定义数据源发现或同步规则，不直接作为业务展示字段；预览展示规则配置和示例值。"
	case "scheduler":
		return "该变量定义调度器规则，不直接查询 Prometheus；预览展示规则配置和示例值。"
	}
	return ""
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
		var dataSource models.DataSource
		if err := database.DB.Where("id = ?", *variable.DataSourceID).First(&dataSource).Error; err != nil {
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

func platformVariableSample(variable models.PlatformVariable, clusterID *uint, nodeID *uint, subjectType string, subjectKey string, labels models.JSONB, number *float64, text string, boolValue *bool, observedAt time.Time) PlatformVariablePreviewSample {
	sample := PlatformVariablePreviewSample{
		ClusterID:   clusterID,
		NodeID:      nodeID,
		SubjectType: defaultString(subjectType, variable.ScopeType),
		SubjectKey:  subjectKey,
		Labels:      labels,
		Status:      "normal",
		ObservedAt:  observedAt,
	}
	switch variable.ValueType {
	case "number":
		sample.ValueNumber = number
	case "bool":
		sample.ValueBool = boolValue
		if sample.ValueBool == nil && text != "" {
			value := text == "true" || text == "1" || strings.EqualFold(text, "yes")
			sample.ValueBool = &value
		}
	default:
		if text == "" && number != nil {
			text = strconv.FormatFloat(*number, 'f', -1, 64)
		}
		sample.ValueString = text
	}
	return sample
}

func jobVariableValue(item JobMonitoringItem, field string) (*float64, string, *bool, bool) {
	bytes, _ := json.Marshal(item)
	values := map[string]any{}
	_ = json.Unmarshal(bytes, &values)
	value, ok := values[field]
	if !ok {
		return nil, "", nil, false
	}
	return variableScalarValue(value)
}

func variableScalarValue(value any) (*float64, string, *bool, bool) {
	switch typed := value.(type) {
	case float64:
		return &typed, "", nil, true
	case int:
		number := float64(typed)
		return &number, "", nil, true
	case string:
		return nil, typed, nil, true
	case bool:
		return nil, "", &typed, true
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, fmt.Sprint(item))
		}
		return nil, strings.Join(parts, ", "), nil, true
	case nil:
		return nil, "", nil, false
	default:
		return nil, fmt.Sprint(typed), nil, true
	}
}

func prometheusSampleTimestampOrNow(item PrometheusQueryResult) time.Time {
	if observedAt := prometheusSampleTimestamp(item); observedAt != nil {
		return *observedAt
	}
	return time.Now()
}

func sortedMetricLabels(labels map[string]string) []string {
	keys := make([]string, 0, len(labels))
	for key := range labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	values := make([]string, 0, len(keys))
	for _, key := range keys {
		values = append(values, key+"="+labels[key])
	}
	return values
}

func defaultPlatformVariablePreviewColumns() []PlatformVariablePreviewColumn {
	return []PlatformVariablePreviewColumn{
		{Key: "subject_type", Title: "对象类型", Type: "string"},
		{Key: "subject_key", Title: "对象", Type: "string"},
		{Key: "value", Title: "值", Type: "mixed"},
		{Key: "labels", Title: "标签", Type: "json"},
		{Key: "observed_at", Title: "观测时间", Type: "time"},
	}
}
