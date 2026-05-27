package database

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/config"
	"ops-platform/backend/internal/models"
	"ops-platform/backend/internal/services"

	"github.com/redis/go-redis/v9"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var DB *gorm.DB
var RDB *redis.Client

func InitPostgres(cfg *config.Config) error {
	db, err := gorm.Open(postgres.Open(cfg.PostgresDSN), &gorm.Config{})
	if err != nil {
		return err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return err
	}

	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(50)
	sqlDB.SetConnMaxLifetime(time.Hour)

	DB = db

	if err := autoMigrate(); err != nil {
		return err
	}

	if err := ensurePlatformVariableSampleIndexes(); err != nil {
		return err
	}

	if err := normalizeAlertRuleSchema(); err != nil {
		return err
	}

	if err := seedDefaultRoles(); err != nil {
		return err
	}

	if err := seedAdminUser(); err != nil {
		return err
	}

	if err := normalizePlatformVariableConfigs(); err != nil {
		return err
	}

	if err := normalizeMetricTemplateConfigs(); err != nil {
		return err
	}

	return nil
}

func InitRedis(cfg *config.Config) error {
	RDB = redis.NewClient(&redis.Options{
		Addr:     cfg.RedisAddr,
		Password: cfg.RedisPassword,
		DB:       cfg.RedisDB,
	})

	return RDB.Ping(context.Background()).Err()
}

func autoMigrate() error {
	return DB.AutoMigrate(
		&models.User{},
		&models.Role{},
		&models.RolePermission{},
		&models.AuditLog{},
		&models.Cluster{},
		&models.Node{},
		&models.DataSource{},
		&models.DataSourceCluster{},
		&models.ScheduledTask{},
		&models.MetricTemplate{},
		&models.MetricTemplateBinding{},
		&models.AlertRule{},
		&models.PlatformVariable{},
		&models.PlatformVariableSample{},
		&models.AlertRuleState{},
		&models.AlertEvent{},
	)
}

func ensurePlatformVariableSampleIndexes() error {
	statements := []string{
		`CREATE INDEX IF NOT EXISTS idx_platform_variable_samples_variable_observed_at ON platform_variable_samples (variable_id, observed_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_platform_variable_samples_expires_at ON platform_variable_samples (expires_at) WHERE expires_at IS NOT NULL`,
	}
	for _, statement := range statements {
		if err := DB.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func normalizeAlertRuleSchema() error {
	statements := []string{
		"ALTER TABLE alert_rules ALTER COLUMN data_source_id DROP NOT NULL",
		"ALTER TABLE alert_rules ALTER COLUMN query DROP NOT NULL",
		"UPDATE alert_rules SET rule_type = 'promql' WHERE rule_type IS NULL OR rule_type = ''",
	}
	for _, statement := range statements {
		if err := DB.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func seedAdminUser() error {
	var count int64
	if err := DB.Model(&models.User{}).Where("username = ?", "admin").Count(&count).Error; err != nil {
		return err
	}

	if count > 0 {
		return nil
	}

	hash, err := services.HashPassword("admin123")
	if err != nil {
		return err
	}

	user := models.User{
		Username:     "admin",
		PasswordHash: hash,
		Nickname:     "系统管理员",
		Role:         "admin",
		Status:       "active",
	}

	if err := DB.Create(&user).Error; err != nil {
		return err
	}

	log.Println("default admin user created: admin / admin123")
	return nil
}

func seedDefaultRoles() error {
	for _, definition := range services.RoleDefinitions() {
		var count int64
		if err := DB.Model(&models.Role{}).Where("name = ?", definition.Name).Count(&count).Error; err != nil {
			return err
		}

		if count == 0 {
			role := models.Role{
				Name:        definition.Name,
				DisplayName: definition.DisplayName,
				Description: definition.Description,
				BuiltIn:     definition.BuiltIn,
				Status:      "active",
			}

			if err := DB.Create(&role).Error; err != nil {
				return err
			}

			for _, permission := range definition.Permissions {
				entry := models.RolePermission{
					RoleName:   definition.Name,
					Permission: permission,
				}
				if err := DB.Create(&entry).Error; err != nil {
					return err
				}
			}

			continue
		}

		for _, permission := range definition.Permissions {
			var permissionCount int64
			if err := DB.Model(&models.RolePermission{}).
				Where("role_name = ? AND permission = ?", definition.Name, permission).
				Count(&permissionCount).Error; err != nil {
				return err
			}

			if permissionCount == 0 {
				entry := models.RolePermission{
					RoleName:   definition.Name,
					Permission: permission,
				}
				if err := DB.Create(&entry).Error; err != nil {
					return err
				}
			}
		}
	}

	return nil
}

type platformVariableConfigPatch struct {
	Key              string       `json:"key"`
	Name             string       `json:"name"`
	SourceType       string       `json:"source_type"`
	ValueType        string       `json:"value_type"`
	ScopeType        string       `json:"scope_type"`
	Unit             string       `json:"unit"`
	ManagedBy        string       `json:"managed_by"`
	Category         string       `json:"category"`
	Visibility       string       `json:"visibility"`
	Editable         *bool        `json:"editable"`
	LockFields       models.JSONB `json:"lock_fields"`
	Dimensions       models.JSONB `json:"dimensions"`
	Priority         int          `json:"priority"`
	Description      string       `json:"description"`
	Config           models.JSONB `json:"config"`
	RefreshSeconds   int          `json:"refresh_seconds"`
	RetentionSeconds int          `json:"retention_seconds"`
}

func normalizePlatformVariableConfigs() error {
	for _, patch := range platformVariableConfigPatches() {
		if patch.Key == "" {
			continue
		}
		var variable models.PlatformVariable
		result := DB.Where("key = ?", patch.Key).Find(&variable)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			variable = models.PlatformVariable{
				Key:              patch.Key,
				Name:             patch.Name,
				SourceType:       patch.SourceType,
				ValueType:        patch.ValueType,
				ScopeType:        patch.ScopeType,
				Unit:             patch.Unit,
				ManagedBy:        defaultString(strings.TrimSpace(patch.ManagedBy), "config"),
				Category:         defaultString(strings.TrimSpace(patch.Category), "custom"),
				Visibility:       defaultString(strings.TrimSpace(patch.Visibility), "normal"),
				Editable:         patchEditable(patch, false),
				LockFields:       ensureModelJSONB(patch.LockFields),
				Dimensions:       ensureModelJSONB(patch.Dimensions),
				Config:           normalizeJobAggregationActionOps(ensureModelJSONB(patch.Config)),
				RefreshSeconds:   defaultInt(patch.RefreshSeconds, 60),
				RetentionSeconds: defaultInt(patch.RetentionSeconds, 7*24*3600),
				Priority:         defaultInt(patch.Priority, 100),
				Enabled:          true,
				Description:      patch.Description,
			}
			if err := DB.Create(&variable).Error; err != nil {
				return err
			}
			continue
		}
		nextConfig := mergeMissingJSONB(variable.Config, patch.Config)
		nextConfig = normalizeJobAggregationActionOps(nextConfig)
		updates := map[string]any{}
		if !reflect.DeepEqual(ensureModelJSONB(variable.Config), ensureModelJSONB(nextConfig)) {
			updates["config"] = nextConfig
		}
		if strings.TrimSpace(variable.Name) == "" && patch.Name != "" {
			updates["name"] = patch.Name
		}
		if strings.TrimSpace(variable.Unit) == "" && patch.Unit != "" {
			updates["unit"] = patch.Unit
		}
		if patch.ManagedBy != "" && variable.ManagedBy != patch.ManagedBy {
			updates["managed_by"] = patch.ManagedBy
		}
		if patch.Category != "" && variable.Category != patch.Category {
			updates["category"] = patch.Category
		}
		if patch.Visibility != "" && variable.Visibility != patch.Visibility {
			updates["visibility"] = patch.Visibility
		}
		if patch.Editable != nil && variable.Editable != *patch.Editable {
			updates["editable"] = *patch.Editable
		}
		if len(patch.LockFields) > 0 && !reflect.DeepEqual(ensureModelJSONB(variable.LockFields), ensureModelJSONB(patch.LockFields)) {
			updates["lock_fields"] = ensureModelJSONB(patch.LockFields)
		}
		if len(variable.Dimensions) == 0 && len(patch.Dimensions) > 0 {
			updates["dimensions"] = ensureModelJSONB(patch.Dimensions)
		}
		if variable.RefreshSeconds <= 0 && patch.RefreshSeconds > 0 {
			updates["refresh_seconds"] = patch.RefreshSeconds
		}
		if variable.RetentionSeconds <= 0 && patch.RetentionSeconds > 0 {
			updates["retention_seconds"] = patch.RetentionSeconds
		}
		if len(updates) == 0 {
			continue
		}
		if err := DB.Model(&variable).Updates(updates).Error; err != nil {
			return err
		}
	}
	return nil
}

func normalizeJobAggregationActionOps(config models.JSONB) models.JSONB {
	if config == nil || stringValue(config["display_section"]) != "job_aggregation" {
		return config
	}
	rawActions, ok := config["actions"].([]any)
	if !ok || len(rawActions) == 0 {
		return config
	}
	changed := false
	actions := make([]any, 0, len(rawActions))
	for _, rawAction := range rawActions {
		var action map[string]any
		switch typed := rawAction.(type) {
		case map[string]any:
			action = typed
		case models.JSONB:
			action = map[string]any(typed)
		default:
			actions = append(actions, rawAction)
			continue
		}
		next := models.JSONB{}
		for key, value := range action {
			next[key] = value
		}
		oldOp := stringValue(next["op"])
		newOp := normalizedJobAggregationActionOp(oldOp)
		if newOp != oldOp {
			next["op"] = newOp
			changed = true
		}
		actions = append(actions, next)
	}
	if changed {
		config["actions"] = actions
	}
	return config
}

func normalizedJobAggregationActionOp(op string) string {
	switch strings.TrimSpace(op) {
	case "set_number", "set_pointer", "set_float_pointer":
		return "set_field"
	case "set_number_if_zero":
		return "set_field_if_zero"
	case "set_time":
		return "set_time_field"
	case "collect_label":
		return "collect_from_label"
	case "set_string":
		return "set_from_label"
	case "set_string_if_empty":
		return "set_from_label_if_empty"
	default:
		return op
	}
}

func platformVariableConfigPatches() []platformVariableConfigPatch {
	bytes, err := readPlatformVariableConfigPatchFile("variable-patches.json")
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("read platform variable config patches failed: %v", err)
		}
		return nil
	}
	var patches []platformVariableConfigPatch
	if err := json.Unmarshal(bytes, &patches); err != nil {
		log.Printf("parse platform variable config patches failed: %v", err)
		return nil
	}
	return patches
}

func readPlatformVariableConfigPatchFile(name string) ([]byte, error) {
	candidates := []string{
		filepath.Join("configs", "platform-variables", name),
		filepath.Join("..", "configs", "platform-variables", name),
		filepath.Join("..", "..", "configs", "platform-variables", name),
	}
	var lastErr error
	for _, candidate := range candidates {
		bytes, err := os.ReadFile(candidate)
		if err == nil {
			return bytes, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func mergeMissingJSONB(current models.JSONB, patch models.JSONB) models.JSONB {
	next := ensureModelJSONB(current)
	for key, value := range patch {
		if _, ok := next[key]; ok {
			continue
		}
		next[key] = value
	}
	return next
}

func ensureModelJSONB(value models.JSONB) models.JSONB {
	if value == nil {
		return models.JSONB{}
	}
	return value
}

func patchEditable(patch platformVariableConfigPatch, fallback bool) bool {
	if patch.Editable == nil {
		return fallback
	}
	return *patch.Editable
}

func defaultInt(value int, fallback int) int {
	if value > 0 {
		return value
	}
	return fallback
}

func defaultString(value string, fallback string) string {
	if strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func normalizeMetricTemplateConfigs() error {
	var templates []models.MetricTemplate
	if err := DB.Where("type IN ?", []string{"cluster_panel", "gpu_panel", "hardware_panel", "storage_panel", "job_panel", "user_panel", "custom", "node_panel"}).Find(&templates).Error; err != nil {
		return err
	}
	variableIndex, err := metricTemplateVariableIndex()
	if err != nil {
		return err
	}
	for _, template := range templates {
		next, changed := metricTemplateConfigPreferBlocks(template.Config, variableIndex)
		if !changed {
			continue
		}
		if err := DB.Model(&models.MetricTemplate{}).Where("id = ?", template.ID).Update("config", next).Error; err != nil {
			return err
		}
	}
	return nil
}

type metricTemplateVariableLookup struct {
	byBlockKey           map[string]models.PlatformVariable
	byQuery              map[string]models.PlatformVariable
	byVariableKey        map[string]models.PlatformVariable
	jobColumnByKey       map[string]models.PlatformVariable
	jobColumnByTitle     map[string]models.PlatformVariable
	jobAggregationByKind map[string]models.PlatformVariable
	jobQueryByKind       map[string]models.PlatformVariable
	jobQueryByQuery      map[string]models.PlatformVariable
}

func metricTemplateVariableIndex() (metricTemplateVariableLookup, error) {
	index := metricTemplateVariableLookup{
		byBlockKey:           map[string]models.PlatformVariable{},
		byQuery:              map[string]models.PlatformVariable{},
		byVariableKey:        map[string]models.PlatformVariable{},
		jobColumnByKey:       map[string]models.PlatformVariable{},
		jobColumnByTitle:     map[string]models.PlatformVariable{},
		jobAggregationByKind: map[string]models.PlatformVariable{},
		jobQueryByKind:       map[string]models.PlatformVariable{},
		jobQueryByQuery:      map[string]models.PlatformVariable{},
	}
	var variables []models.PlatformVariable
	if err := DB.Where("enabled = ? AND source_type IN ?", true, []string{"promql", "job_monitoring"}).Find(&variables).Error; err != nil {
		return index, err
	}
	for _, variable := range variables {
		index.byVariableKey[variable.Key] = variable
		config := ensureModelJSONB(variable.Config)
		if variable.SourceType == "job_monitoring" && variable.ScopeType == "job" {
			if field := stringValue(config["field"]); field != "" && stringValue(config["query"]) == "" && !hasList(config, "actions") && stringValue(config["derived_field"]) != "true" && stringValue(config["target"]) == "" && stringValue(config["op"]) == "" {
				index.jobColumnByKey[field] = variable
				index.jobColumnByKey[variable.Key] = variable
				if variable.Name != "" {
					index.jobColumnByTitle[variable.Name] = variable
				}
			}
		}
		if variable.SourceType == "job_monitoring" && hasList(config, "actions") {
			if kind := stringValue(config["kind"]); kind != "" {
				index.jobAggregationByKind[kind] = variable
			}
		}
		if variable.SourceType == "job_monitoring" && stringValue(config["display_section"]) == "job_query" {
			if kind := stringValue(config["kind"]); kind != "" {
				index.jobQueryByKind[kind] = variable
			}
			if query := normalizeQueryForMatch(stringValue(config["query"])); query != "" {
				index.jobQueryByQuery[query] = variable
			}
			continue
		}
		if variable.SourceType != "promql" {
			continue
		}
		for _, key := range []string{
			stringValue(config["block_key"]),
			stringValue(config["field"]),
		} {
			if key != "" {
				index.byBlockKey[key] = variable
			}
		}
		if query := normalizeQueryForMatch(stringValue(config["query"])); query != "" {
			index.byQuery[query] = variable
		}
	}
	return index, nil
}

func metricTemplateConfigPreferBlocks(config models.JSONB, variableIndex metricTemplateVariableLookup) (models.JSONB, bool) {
	changed := false
	next := models.JSONB{}
	for key, value := range config {
		next[key] = value
	}
	blocks := make([]any, 0)
	seen := map[string]struct{}{}
	for _, listKey := range []string{"panels", "trends"} {
		for _, value := range jsonList(config, listKey) {
			panel, ok := jsonMap(value)
			if !ok {
				continue
			}
			key := strings.TrimSpace(stringValue(panel["key"]))
			query := strings.TrimSpace(stringValue(panel["query"]))
			if key == "" || query == "" {
				continue
			}
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			block, blockChanged := metricBlockPreferVariable(metricPanelBlock(panel, key, query), variableIndex)
			changed = changed || blockChanged
			blocks = append(blocks, block)
		}
	}
	for index, value := range jsonList(config, "blocks") {
		block, ok := jsonMap(value)
		if !ok {
			continue
		}
		key := strings.TrimSpace(stringValue(block["key"]))
		if key == "" {
			key = "block_" + strconv.Itoa(index+1)
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		nextBlock := models.JSONB{}
		for blockKey, blockValue := range block {
			nextBlock[blockKey] = blockValue
		}
		nextBlock["key"] = key
		if strings.TrimSpace(stringValue(nextBlock["display_type"])) == "" {
			nextBlock["display_type"] = defaultBlockDisplayType(nextBlock)
		}
		migratedBlock, blockChanged := metricBlockPreferVariable(nextBlock, variableIndex)
		changed = changed || blockChanged
		blocks = append(blocks, migratedBlock)
	}
	if migratedJobMonitoring, blockChanged := metricTemplateJobMonitoringPreferVariables(next["job_monitoring"], variableIndex); blockChanged {
		next["job_monitoring"] = migratedJobMonitoring
		changed = true
	}
	if len(blocks) == 0 && !hasList(config, "panels") && !hasList(config, "trends") {
		return next, changed
	}
	next["blocks"] = blocks
	if hasList(config, "panels") {
		delete(next, "panels")
		changed = true
	}
	if hasList(config, "trends") {
		delete(next, "trends")
		changed = true
	}
	return next, changed
}

func metricTemplateJobMonitoringPreferVariables(raw any, variableIndex metricTemplateVariableLookup) (models.JSONB, bool) {
	jobConfig, ok := jsonMap(raw)
	if !ok {
		return nil, false
	}
	next := models.JSONB{}
	for key, value := range jobConfig {
		next[key] = value
	}
	changed := false
	if migratedColumns, columnsChanged := metricTemplateJobColumnsPreferVariables(jobConfig["columns"], variableIndex); columnsChanged {
		next["columns"] = migratedColumns
		changed = true
	}
	if migratedAggregations, aggregationsChanged := metricTemplateJobAggregationsPreferVariables(jobConfig["aggregation_rules"], variableIndex); aggregationsChanged {
		next["aggregation_rules"] = migratedAggregations
		changed = true
	}
	rawQueries, ok := jobConfig["queries"].([]any)
	if !ok || len(rawQueries) == 0 {
		return next, changed
	}
	queries := make([]any, 0, len(rawQueries))
	for _, rawQuery := range rawQueries {
		queryMap, ok := jsonMap(rawQuery)
		if !ok {
			continue
		}
		nextQuery := models.JSONB{}
		for key, value := range queryMap {
			nextQuery[key] = value
		}
		if strings.TrimSpace(stringValue(nextQuery["variable_key"])) == "" {
			variable, matched := variableIndex.jobQueryByKind[strings.TrimSpace(stringValue(nextQuery["kind"]))]
			if !matched {
				variable, matched = variableIndex.jobQueryByQuery[normalizeQueryForMatch(stringValue(nextQuery["query"]))]
			}
			if matched {
				nextQuery["variable_key"] = variable.Key
				changed = true
			}
		}
		if strings.TrimSpace(stringValue(nextQuery["variable_key"])) != "" {
			for _, key := range []string{"kind", "query", "title", "description"} {
				if _, exists := nextQuery[key]; exists {
					delete(nextQuery, key)
					changed = true
				}
			}
		}
		queries = append(queries, nextQuery)
	}
	if changed {
		next["queries"] = queries
	}
	return next, changed
}

func metricTemplateJobColumnsPreferVariables(raw any, variableIndex metricTemplateVariableLookup) ([]any, bool) {
	rawColumns, ok := raw.([]any)
	if !ok || len(rawColumns) == 0 {
		return nil, false
	}
	changed := false
	columns := make([]any, 0, len(rawColumns))
	for _, rawColumn := range rawColumns {
		columnMap, ok := jsonMap(rawColumn)
		if !ok {
			continue
		}
		nextColumn := models.JSONB{}
		for key, value := range columnMap {
			nextColumn[key] = value
		}
		variableKey := strings.TrimSpace(stringValue(nextColumn["variable_key"]))
		_, variableKeyIsColumn := variableIndex.jobColumnByKey[variableKey]
		if variableKey == "" || !variableKeyIsColumn {
			if variable, matched := variableIndex.jobColumnByKey[strings.TrimSpace(stringValue(nextColumn["key"]))]; matched {
				variableKey = variable.Key
				nextColumn["variable_key"] = variable.Key
				changed = true
			} else if currentVariable, matched := variableIndex.byVariableKey[variableKey]; matched {
				if variable, matched := variableIndex.jobColumnByKey[stringValue(ensureModelJSONB(currentVariable.Config)["field"])]; matched {
					variableKey = variable.Key
					nextColumn["variable_key"] = variable.Key
					changed = true
				}
			} else if variable, matched := variableIndex.jobColumnByTitle[strings.TrimSpace(stringValue(nextColumn["title"]))]; matched {
				variableKey = variable.Key
				nextColumn["variable_key"] = variable.Key
				changed = true
			}
		}
		if variableKey != "" {
			for _, key := range []string{"key", "formatter"} {
				if _, exists := nextColumn[key]; exists {
					delete(nextColumn, key)
					changed = true
				}
			}
		}
		columns = append(columns, nextColumn)
	}
	return columns, changed
}

func metricTemplateJobAggregationsPreferVariables(raw any, variableIndex metricTemplateVariableLookup) ([]any, bool) {
	rawRules, ok := raw.([]any)
	if !ok || len(rawRules) == 0 {
		return nil, false
	}
	changed := false
	rules := make([]any, 0, len(rawRules))
	for _, rawRule := range rawRules {
		ruleMap, ok := jsonMap(rawRule)
		if !ok {
			continue
		}
		nextRule := models.JSONB{}
		for key, value := range ruleMap {
			nextRule[key] = value
		}
		if strings.TrimSpace(stringValue(nextRule["variable_key"])) == "" {
			if variable, matched := variableIndex.jobAggregationByKind[strings.TrimSpace(stringValue(nextRule["kind"]))]; matched {
				nextRule["variable_key"] = variable.Key
				changed = true
			}
		}
		if strings.TrimSpace(stringValue(nextRule["variable_key"])) != "" {
			for _, key := range []string{"kind", "title", "description", "actions"} {
				if _, exists := nextRule[key]; exists {
					delete(nextRule, key)
					changed = true
				}
			}
		}
		rules = append(rules, nextRule)
	}
	return rules, changed
}

func metricPanelBlock(panel map[string]any, key string, query string) models.JSONB {
	panelType := strings.TrimSpace(stringValue(panel["type"]))
	displayType := panelType
	if displayType == "" || displayType == "line" {
		displayType = "line_chart"
	}
	block := models.JSONB{
		"key":          key,
		"title":        stringValue(panel["title"]),
		"type":         displayType,
		"display_type": displayType,
		"unit":         stringValue(panel["unit"]),
		"query":        query,
	}
	if nodeQuery := strings.TrimSpace(stringValue(panel["node_query"])); nodeQuery != "" {
		block["node_query"] = nodeQuery
	}
	if ttl := panel["ttl_seconds"]; ttl != nil {
		block["ttl_seconds"] = ttl
	}
	return block
}

func metricBlockPreferVariable(block models.JSONB, variableIndex metricTemplateVariableLookup) (models.JSONB, bool) {
	if strings.TrimSpace(stringValue(block["variable_key"])) != "" {
		return metricBlockRemoveVariableOwnedFields(block)
	}
	variable, ok := variableIndex.byBlockKey[strings.TrimSpace(stringValue(block["key"]))]
	if !ok {
		variable, ok = variableIndex.byQuery[normalizeQueryForMatch(stringValue(block["query"]))]
	}
	if !ok {
		return block, false
	}
	next := models.JSONB{}
	for key, value := range block {
		next[key] = value
	}
	next["variable_key"] = variable.Key
	delete(next, "query")
	delete(next, "node_query")
	delete(next, "title")
	delete(next, "unit")
	return next, true
}

func metricBlockRemoveVariableOwnedFields(block models.JSONB) (models.JSONB, bool) {
	next := models.JSONB{}
	for key, value := range block {
		next[key] = value
	}
	changed := false
	for _, key := range []string{"query", "node_query", "title", "unit"} {
		if _, ok := next[key]; ok {
			delete(next, key)
			changed = true
		}
	}
	return next, changed
}

func normalizeQueryForMatch(query string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(query)), " ")
}

func defaultBlockDisplayType(block map[string]any) string {
	if displayType := strings.TrimSpace(stringValue(block["display_type"])); displayType != "" {
		return displayType
	}
	if blockType := strings.TrimSpace(stringValue(block["type"])); blockType != "" {
		return blockType
	}
	return "custom"
}

func hasList(config models.JSONB, key string) bool {
	return len(jsonList(config, key)) > 0
}

func jsonList(config models.JSONB, key string) []any {
	raw, ok := config[key]
	if !ok || raw == nil {
		return nil
	}
	values, ok := raw.([]any)
	if !ok {
		return nil
	}
	return values
}

func jsonMap(value any) (map[string]any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		return typed, true
	case models.JSONB:
		return map[string]any(typed), true
	default:
		return nil, false
	}
}

func stringValue(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(strings.Trim(strings.ReplaceAll(strings.TrimSpace(toString(value)), "\x00", ""), "\""))
}

func toString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	default:
		return ""
	}
}
