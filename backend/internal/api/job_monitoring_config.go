package api

import (
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

var jobMonitoringConfigKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

func jobMonitoringDataSource(c *gin.Context) (models.Cluster, models.DataSource, models.JSONB, bool, error) {
	rawClusterID := strings.TrimSpace(c.Query("cluster_id"))
	if rawClusterID == "" {
		return models.Cluster{}, models.DataSource{}, models.JSONB{}, false, errInvalidQuery("cluster_id is required")
	}
	id, err := strconv.ParseUint(rawClusterID, 10, 64)
	if err != nil || id == 0 {
		return models.Cluster{}, models.DataSource{}, models.JSONB{}, false, errInvalidQuery("invalid cluster_id")
	}
	var cluster models.Cluster
	if err := database.DB.Where("id = ?", uint(id)).First(&cluster).Error; err != nil {
		return models.Cluster{}, models.DataSource{}, models.JSONB{}, false, errInvalidQuery("cluster not found")
	}
	dataSource, config, ok, err := clusterMonitoringDataSource(cluster)
	return cluster, dataSource, config, ok, err
}

func parseJobMetricConfig(config models.JSONB, templateConfig models.JSONB) jobMetricConfig {
	jobConfig := configObjectFromJSONB(config, "job_monitoring")
	templateJobConfig := configObjectFromJSONB(templateConfig, "job_monitoring")
	rateWindow := configString(jobConfig, "rate_window", "5m")
	if _, err := time.ParseDuration(rateWindow); err != nil {
		rateWindow = "5m"
	}
	ttlSeconds := configInt(jobConfig, "cache_ttl_seconds", 30)
	if ttlSeconds < 10 {
		ttlSeconds = 10
	}
	view := parseJobMonitoringViewConfig(templateJobConfig)
	queries := parseJobMonitoringQueries(templateJobConfig["queries"])
	derivedFields := parseJobMonitoringDerivedFields(templateJobConfig["derived_fields"])
	aggregationRules := parseJobMonitoringAggregationRules(templateJobConfig["aggregation_rules"])
	supportQueries := defaultJobMonitoringSupportQueries()
	topConfigs := defaultJobMonitoringTopConfigs()
	summaryConfigs := defaultJobMonitoringSummaryConfigs()
	fields := defaultJobMonitoringFieldDefinitions()
	view.Queries = queries
	view.DerivedFields = derivedFields
	view.AggregationRules = aggregationRules
	view.SupportQueries = supportQueries
	view.TopConfigs = topConfigs
	view.SummaryConfigs = summaryConfigs
	view.SortOptions = defaultJobMonitoringSortOptions(view.Columns)
	view.HealthLabels = defaultJobMonitoringHealthLabels()
	view.AllocationAccuracyLabels = defaultJobMonitoringAllocationAccuracyLabels()
	return jobMetricConfig{
		JobIDLabel:       configString(jobConfig, "job_id_label", "jobid"),
		UserLabel:        configString(jobConfig, "user_label", "user"),
		NodeLabel:        configString(jobConfig, "node_label", "node"),
		RoleLabel:        configString(jobConfig, "role_label", "role"),
		RateWindow:       rateWindow,
		CacheTTL:         time.Duration(ttlSeconds) * time.Second,
		View:             view,
		Queries:          queries,
		QueryIdentities:  jobMonitoringQueryIdentityMap(queries),
		DerivedFields:    derivedFields,
		AggregationRules: jobMonitoringAggregationRuleMap(aggregationRules),
		SupportQueries:   jobMonitoringSupportQueryMap(supportQueries),
		TopConfigs:       topConfigs,
		SummaryConfigs:   summaryConfigs,
		Fields:           jobMonitoringFieldDefinitionMap(fields),
		ValidJobStates:   defaultJobMonitoringValidStates(),
	}
}

func validateJobMonitoringTemplateConfig(config models.JSONB) error {
	raw, ok := jsonMap(config["job_monitoring"])
	if !ok {
		return fmt.Errorf("job_monitoring config is required")
	}
	if err := validateJobMonitoringConfigArray(raw, "columns", validateJobMonitoringColumnConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "queries", validateJobMonitoringQueryConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "derived_fields", validateJobMonitoringDerivedFieldConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "top_configs", validateJobMonitoringTopConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "summary_configs", validateJobMonitoringSummaryConfig); err != nil {
		return err
	}
	return nil
}

func validateJobMonitoringConfigArray(config map[string]any, key string, validate func(int, map[string]any) error) error {
	raw := config[key]
	if raw == nil {
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		return fmt.Errorf("job_monitoring.%s must be an array", key)
	}
	for index, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			return fmt.Errorf("job_monitoring.%s[%d] must be an object", key, index)
		}
		if err := validate(index, item); err != nil {
			return err
		}
	}
	return nil
}

func validateJobMonitoringColumnConfig(index int, item map[string]any) error {
	key := strings.TrimSpace(configText(item, "key"))
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.columns[%d].key", index), key); err != nil {
		return err
	}
	if formatter := strings.TrimSpace(configText(item, "formatter")); formatter != "" && !jobMonitoringAllowedFormatters()[formatter] {
		return fmt.Errorf("job_monitoring.columns[%d].formatter is unsupported: %s", index, formatter)
	}
	if sortKey := strings.TrimSpace(configText(item, "sort_key")); sortKey != "" {
		if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.columns[%d].sort_key", index), sortKey); err != nil {
			return err
		}
	}
	for _, widthKey := range []string{"width", "min_width"} {
		if value, ok := item[widthKey]; ok && value != nil {
			width := configInteger(item, widthKey, 0)
			if width < 0 || width > 600 {
				return fmt.Errorf("job_monitoring.columns[%d].%s must be between 0 and 600", index, widthKey)
			}
		}
	}
	if fixed := strings.TrimSpace(configText(item, "fixed")); fixed != "" && fixed != "left" && fixed != "right" {
		return fmt.Errorf("job_monitoring.columns[%d].fixed must be left or right", index)
	}
	return validateJobMonitoringTooltipVariables(fmt.Sprintf("job_monitoring.columns[%d]", index), item["tooltip_variables"])
}

func validateJobMonitoringQueryConfig(index int, item map[string]any) error {
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.queries[%d].kind", index), strings.TrimSpace(configText(item, "kind"))); err != nil {
		return err
	}
	if configBool(item, "enabled", true) && strings.TrimSpace(configText(item, "query")) == "" {
		return fmt.Errorf("job_monitoring.queries[%d].query is required when enabled", index)
	}
	return nil
}

func validateJobMonitoringDerivedFieldConfig(index int, item map[string]any) error {
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.derived_fields[%d].key", index), strings.TrimSpace(configText(item, "key"))); err != nil {
		return err
	}
	fieldType := strings.TrimSpace(configText(item, "type"))
	switch fieldType {
	case "expression", "rules", "template", "":
		return nil
	default:
		return fmt.Errorf("job_monitoring.derived_fields[%d].type is unsupported: %s", index, fieldType)
	}
}

func validateJobMonitoringTopConfig(index int, item map[string]any) error {
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.top_configs[%d].key", index), strings.TrimSpace(configText(item, "key"))); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.top_configs[%d].sort_by", index), strings.TrimSpace(configText(item, "sort_by"))); err != nil {
		return err
	}
	if formatter := strings.TrimSpace(configText(item, "formatter")); formatter != "" && !jobMonitoringAllowedFormatters()[formatter] {
		return fmt.Errorf("job_monitoring.top_configs[%d].formatter is unsupported: %s", index, formatter)
	}
	if limit := configInteger(item, "limit", 5); limit < 1 || limit > 50 {
		return fmt.Errorf("job_monitoring.top_configs[%d].limit must be between 1 and 50", index)
	}
	return nil
}

func validateJobMonitoringSummaryConfig(index int, item map[string]any) error {
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.summary_configs[%d].key", index), strings.TrimSpace(configText(item, "key"))); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.summary_configs[%d].target", index), strings.TrimSpace(configText(item, "target"))); err != nil {
		return err
	}
	if formatter := strings.TrimSpace(configText(item, "formatter")); formatter != "" && !jobMonitoringAllowedFormatters()[formatter] {
		return fmt.Errorf("job_monitoring.summary_configs[%d].formatter is unsupported: %s", index, formatter)
	}
	op := strings.TrimSpace(configText(item, "op"))
	switch op {
	case "count", "count_unique", "sum", "count_where", "count_missing", "":
		return nil
	default:
		return fmt.Errorf("job_monitoring.summary_configs[%d].op is unsupported: %s", index, op)
	}
}

func validateJobMonitoringTooltipVariables(path string, raw any) error {
	if raw == nil {
		return nil
	}
	items, ok := raw.([]any)
	if !ok {
		return fmt.Errorf("%s.tooltip_variables must be an array", path)
	}
	for index, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			return fmt.Errorf("%s.tooltip_variables[%d] must be an object", path, index)
		}
		if err := validateJobMonitoringConfigKey(fmt.Sprintf("%s.tooltip_variables[%d].name", path, index), strings.TrimSpace(configText(item, "name"))); err != nil {
			return err
		}
		if err := validateJobMonitoringConfigKey(fmt.Sprintf("%s.tooltip_variables[%d].source", path, index), strings.TrimSpace(configText(item, "source"))); err != nil {
			return err
		}
		if formatter := strings.TrimSpace(configText(item, "format")); formatter != "" && !jobMonitoringAllowedFormatters()[formatter] {
			return fmt.Errorf("%s.tooltip_variables[%d].format is unsupported: %s", path, index, formatter)
		}
	}
	return nil
}

func validateJobMonitoringConfigKey(path string, value string) error {
	if value == "" {
		return fmt.Errorf("%s is required", path)
	}
	if !jobMonitoringConfigKeyPattern.MatchString(value) {
		return fmt.Errorf("%s must be an ASCII identifier", path)
	}
	return nil
}

func jobMonitoringAllowedFormatters() map[string]bool {
	return map[string]bool{
		"list":                      true,
		"time":                      true,
		"duration":                  true,
		"cores":                     true,
		"cores_optional":            true,
		"percent":                   true,
		"bytes":                     true,
		"bytes_optional":            true,
		"rate":                      true,
		"integer":                   true,
		"integer_positive_optional": true,
		"gpu_optional":              true,
		"gpu_identity":              true,
		"number":                    true,
	}
}

func parseJobMonitoringViewConfig(config models.JSONB) JobMonitoringViewConfig {
	return JobMonitoringViewConfig{
		IdleCPUUsagePercent:       configFloat(config, "idle_cpu_usage_percent", 10),
		OverloadedCPUUsagePercent: configFloat(config, "overloaded_cpu_usage_percent", 120),
		ShowUnboundedMemory:       configBool(config, "show_unbounded_memory", false),
		Columns:                   parseJobMonitoringColumns(config["columns"]),
		Queries:                   parseJobMonitoringQueries(config["queries"]),
		DerivedFields:             parseJobMonitoringDerivedFields(config["derived_fields"]),
		AggregationRules:          parseJobMonitoringAggregationRules(config["aggregation_rules"]),
		SupportQueries:            defaultJobMonitoringSupportQueries(),
		TopConfigs:                defaultJobMonitoringTopConfigs(),
	}
}

func parseJobMonitoringQueries(raw any) []JobMonitoringQuery {
	defaults := defaultJobMonitoringQueries()
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return defaults
	}
	queries := make([]JobMonitoringQuery, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		queryConfig := resolveJobMonitoringQueryConfig(configText(item, "variable_key"))
		if queryConfig.Kind == "" || queryConfig.Query == "" {
			continue
		}
		queries = append(queries, JobMonitoringQuery{
			Kind:        queryConfig.Kind,
			VariableKey: queryConfig.VariableKey,
			Title:       defaultString(queryConfig.Title, defaultJobMonitoringQueryTitle(queryConfig.Kind)),
			Query:       queryConfig.Query,
			Enabled:     configBool(item, "enabled", true),
			Description: queryConfig.Description,
			Identity:    queryConfig.Identity,
		})
	}
	if len(queries) == 0 {
		return defaults
	}
	return queries
}

type jobMonitoringQueryVariable struct {
	Kind        string
	VariableKey string
	Title       string
	Query       string
	Description string
	Identity    JobMonitoringIdentityConfig
	Order       int
}

func resolveJobMonitoringQueryConfig(variableKey string) jobMonitoringQueryVariable {
	variableKey = strings.TrimSpace(variableKey)
	if variableKey != "" {
		if item, ok := jobMonitoringQueryVariableByKey(variableKey); ok {
			return item
		}
	}
	return jobMonitoringQueryVariable{}
}

func jobMonitoringQueryVariableByKey(key string) (jobMonitoringQueryVariable, bool) {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return jobMonitoringQueryVariable{}, false
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND enabled = ? AND key = ?", platformVariableDefinitionSource, true, key).First(&variable).Error; err != nil {
		return jobMonitoringQueryVariable{}, false
	}
	item := jobMonitoringQueryVariableFromPlatformVariable(variable)
	return item, item.Kind != "" && item.Query != ""
}

func jobMonitoringQueryVariableFromPlatformVariable(variable models.PlatformVariable) jobMonitoringQueryVariable {
	return jobMonitoringQueryVariable{
		Kind:        configString(variable.Config, "kind", ""),
		VariableKey: variable.Key,
		Title:       defaultString(variable.Name, configString(variable.Config, "title", "")),
		Query:       configString(variable.Config, "query", ""),
		Description: defaultString(variable.Description, configString(variable.Config, "description", "")),
		Identity:    jobMonitoringIdentityConfigFromConfig(variable.Config["identity"]),
		Order:       configInt(variable.Config, "display_order", variable.Priority),
	}
}

func jobMonitoringIdentityConfigFromConfig(raw any) JobMonitoringIdentityConfig {
	item, ok := jsonMap(raw)
	if !ok {
		return JobMonitoringIdentityConfig{}
	}
	return JobMonitoringIdentityConfig{
		TargetVariable: configText(item, "target_variable"),
		SubjectType:    configText(item, "subject_type"),
		ValueFrom:      configText(item, "value_from"),
		Labels:         configTextList(item, "labels"),
	}
}

func jobMonitoringQueryVariables() []jobMonitoringQueryVariable {
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterKind: "metric_query",
		RuntimeType:   "job_monitoring",
		SourceKind:    "prometheus",
		SubjectType:   "job",
	})
	items := make([]jobMonitoringQueryVariable, 0, len(variables))
	for _, variable := range variables {
		item := jobMonitoringQueryVariableFromPlatformVariable(variable)
		if item.Kind == "" || item.Query == "" {
			continue
		}
		items = append(items, item)
	}
	return items
}

type platformVariableSelector struct {
	ParameterKind string
	ParameterRole string
	RuntimeType   string
	SourceKind    string
	SubjectType   string
	DerivedField  *bool
}

func jobMonitoringVariablesBySchema(selector platformVariableSelector) []models.PlatformVariable {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return nil
	}
	query := database.DB.Where("definition_source = ? AND enabled = ?", platformVariableDefinitionSource, true)
	if value := strings.TrimSpace(selector.ParameterKind); value != "" {
		query = query.Where("config->>'parameter_kind' = ?", value)
	}
	if value := strings.TrimSpace(selector.ParameterRole); value != "" {
		query = query.Where("config->>'parameter_role' = ?", value)
	}
	if value := strings.TrimSpace(selector.RuntimeType); value != "" {
		query = query.Where("config->>'runtime_type' = ?", value)
	}
	if value := strings.TrimSpace(selector.SourceKind); value != "" {
		query = query.Where("config->>'source_kind' = ?", value)
	}
	if value := strings.TrimSpace(selector.SubjectType); value != "" {
		query = query.Where("config->>'subject_type' = ? OR scope_type = ?", value, value)
	}
	if selector.DerivedField != nil {
		query = query.Where("config->>'derived_field' = ?", strconv.FormatBool(*selector.DerivedField))
	}
	var variables []models.PlatformVariable
	err := query.Order("(config->>'display_order')::int ASC, priority ASC, id ASC").Find(&variables).Error
	if err != nil {
		return nil
	}
	return variables
}

func parseJobMonitoringDerivedFields(raw any) []JobMonitoringDerivedField {
	defaults := defaultJobMonitoringDerivedFields()
	if len(defaults) > 0 {
		return defaults
	}
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	fields := make([]JobMonitoringDerivedField, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		key := configText(item, "key")
		if key == "" {
			continue
		}
		fields = append(fields, JobMonitoringDerivedField{
			Key:          key,
			Title:        configText(item, "title"),
			Type:         defaultString(configText(item, "type"), "template"),
			Expression:   configText(item, "expression"),
			Template:     configText(item, "template"),
			DefaultValue: configText(item, "default_value"),
			Rules:        parseJobMonitoringDerivedRules(item["rules"]),
		})
	}
	if len(fields) == 0 {
		return nil
	}
	return fields
}

func parseJobMonitoringDerivedRules(raw any) []JobMonitoringDerivedRule {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	rules := make([]JobMonitoringDerivedRule, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		rules = append(rules, JobMonitoringDerivedRule{
			Field:    configText(item, "field"),
			Operator: configText(item, "operator"),
			Value:    configText(item, "value"),
			Result:   configText(item, "result"),
			Template: configText(item, "template"),
			Skip:     configBool(item, "skip", false),
		})
	}
	return rules
}

func parseJobMonitoringAggregationRules(raw any) []JobMonitoringAggregationRule {
	defaults := defaultJobMonitoringAggregationRules()
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return defaults
	}
	byVariableKey := map[string]JobMonitoringAggregationRule{}
	for _, item := range defaults {
		if item.VariableKey != "" {
			byVariableKey[item.VariableKey] = item
		}
	}
	rules := make([]JobMonitoringAggregationRule, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		variableKey := configText(item, "variable_key")
		if variableKey == "" {
			continue
		}
		rule, ok := byVariableKey[variableKey]
		if !ok || rule.Kind == "" || len(rule.Actions) == 0 {
			continue
		}
		rules = append(rules, rule)
	}
	if len(rules) == 0 {
		return defaults
	}
	return rules
}

func parseJobMonitoringAggregationActions(raw any) []JobMonitoringAggregationAction {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	actions := make([]JobMonitoringAggregationAction, 0, len(items))
	for _, rawItem := range items {
		var item map[string]any
		switch typed := rawItem.(type) {
		case map[string]any:
			item = typed
		case models.JSONB:
			item = map[string]any(typed)
		default:
			continue
		}
		op := configText(item, "op")
		if op == "" {
			continue
		}
		actions = append(actions, JobMonitoringAggregationAction{
			Op:             op,
			Target:         configText(item, "target"),
			TargetVariable: configText(item, "target_variable"),
			Label:          configText(item, "label"),
			Labels:         configTextList(item, "labels"),
			Value:          configText(item, "value"),
			Source:         configText(item, "source"),
			Accuracy:       configText(item, "accuracy"),
		})
	}
	return actions
}

func defaultJobMonitoringAggregationRules() []JobMonitoringAggregationRule {
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterKind: "aggregation_rule",
		RuntimeType:   "job_monitoring",
		SourceKind:    "variable",
		SubjectType:   "job",
	})
	if len(variables) > 0 {
		rules := make([]JobMonitoringAggregationRule, 0, len(variables))
		for _, variable := range variables {
			rule := JobMonitoringAggregationRule{
				Kind:        configString(variable.Config, "kind", ""),
				VariableKey: variable.Key,
				Title:       variable.Name,
				Description: variable.Description,
				Actions:     parseJobMonitoringAggregationActions(variable.Config["actions"]),
			}
			if rule.Kind != "" && len(rule.Actions) > 0 {
				rules = append(rules, rule)
			}
		}
		if len(rules) > 0 {
			return rules
		}
	}
	return nil
}

func defaultJobMonitoringSupportQueries() []JobMonitoringSupportQuery {
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterRole: "support",
		RuntimeType:   "job_monitoring",
		SubjectType:   "job",
	})
	queries := make([]JobMonitoringSupportQuery, 0, len(variables))
	for _, variable := range variables {
		kind := configString(variable.Config, "kind", "")
		query := configString(variable.Config, "query", "")
		if kind == "" || query == "" {
			continue
		}
		queries = append(queries, JobMonitoringSupportQuery{
			Kind:        kind,
			VariableKey: variable.Key,
			Title:       defaultString(variable.Name, kind),
			Query:       query,
			Labels:      transformRuleStringMap(variable.Config, "labels"),
			Enabled:     configBool(variable.Config, "display_enabled", true),
		})
	}
	return queries
}

func jobMonitoringSupportQueryMap(queries []JobMonitoringSupportQuery) map[string]JobMonitoringSupportQuery {
	result := map[string]JobMonitoringSupportQuery{}
	for _, query := range queries {
		if query.Kind == "" || !query.Enabled {
			continue
		}
		result[query.Kind] = query
	}
	return result
}

func defaultJobMonitoringTopConfigs() []JobMonitoringTopConfig {
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterKind: "top",
		ParameterRole: "top",
		RuntimeType:   "job_monitoring",
		SubjectType:   "job",
	})
	configs := make([]JobMonitoringTopConfig, 0, len(variables))
	for _, variable := range variables {
		sortBy := configString(variable.Config, "sort_by", "")
		if sortBy == "" {
			continue
		}
		configs = append(configs, JobMonitoringTopConfig{
			Key:          variable.Key,
			Title:        defaultString(variable.Name, variable.Key),
			SortBy:       sortBy,
			Formatter:    configString(variable.Config, "formatter", defaultJobMonitoringTopFormatter(sortBy)),
			MetricTitle:  configString(variable.Config, "metric_title", defaultJobMonitoringTopMetricTitle(sortBy)),
			Limit:        maxInt(configInt(variable.Config, "limit", 5), 1),
			PositiveOnly: configBool(variable.Config, "positive_only", false),
			Enabled:      configBool(variable.Config, "display_enabled", true),
		})
	}
	return configs
}

func defaultJobMonitoringSummaryConfigs() []JobMonitoringSummaryConfig {
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterKind: "summary",
		ParameterRole: "summary",
		RuntimeType:   "job_monitoring",
		SubjectType:   "job",
	})
	if len(variables) == 0 {
		return nil
	}
	configs := make([]JobMonitoringSummaryConfig, 0, len(variables))
	for _, variable := range variables {
		target := configString(variable.Config, "target", "")
		op := configString(variable.Config, "op", "")
		if target == "" || op == "" {
			continue
		}
		configs = append(configs, JobMonitoringSummaryConfig{
			Key:         variable.Key,
			VariableKey: variable.Key,
			Title:       defaultString(variable.Name, target),
			Target:      target,
			Op:          op,
			Field:       configString(variable.Config, "field", ""),
			Value:       configString(variable.Config, "value", ""),
			Formatter:   configString(variable.Config, "formatter", defaultJobMonitoringFormatter(variable.ValueType, variable.Unit)),
			Unit:        variable.Unit,
			ValueType:   variable.ValueType,
			Emphasis:    configString(variable.Config, "emphasis", defaultJobMonitoringSummaryEmphasis(target)),
			Enabled:     configBool(variable.Config, "display_enabled", true),
		})
	}
	if len(configs) == 0 {
		return nil
	}
	return configs
}

func jobMonitoringAggregationRuleMap(rules []JobMonitoringAggregationRule) map[string]JobMonitoringAggregationRule {
	result := map[string]JobMonitoringAggregationRule{}
	for _, rule := range rules {
		if rule.Kind == "" {
			continue
		}
		result[rule.Kind] = rule
	}
	return result
}

func parseJobMonitoringColumns(raw any) []JobMonitoringColumn {
	defaults := defaultJobMonitoringColumns()
	if len(defaults) > 0 {
		items, ok := raw.([]any)
		if !ok || len(items) == 0 {
			return defaults
		}
		byKey := map[string]JobMonitoringColumn{}
		for _, item := range defaults {
			byKey[item.Key] = item
			if item.VariableKey != "" {
				byKey[item.VariableKey] = item
			}
		}
		columns := make([]JobMonitoringColumn, 0, len(items))
		for _, rawItem := range items {
			item, ok := rawItem.(map[string]any)
			if !ok {
				continue
			}
			variableKey := configText(item, "variable_key")
			key := defaultString(configText(item, "key"), variableKey)
			if key == "" && variableKey == "" {
				continue
			}
			column, ok := byKey[defaultString(variableKey, key)]
			if !ok && key != "" {
				column, ok = byKey[key]
			}
			if !ok {
				continue
			}
			if title := configText(item, "title"); title != "" {
				column.Title = title
			}
			column.Enabled = configBool(item, "enabled", true)
			if tooltip := configText(item, "tooltip_template"); tooltip != "" {
				column.TooltipTemplate = tooltip
			}
			if variables := parseJobMonitoringTooltipVariables(item["tooltip_variables"], key); len(variables) > 0 {
				column.TooltipVariables = variables
			}
			columns = append(columns, column)
		}
		if len(columns) > 0 {
			return columns
		}
		return defaults
	}
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return defaults
	}
	columns := make([]JobMonitoringColumn, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		key := configText(item, "key")
		if key == "" {
			continue
		}
		title := configText(item, "title")
		if title == "" {
			title = key
		}
		columns = append(columns, JobMonitoringColumn{
			Key:              key,
			VariableKey:      configText(item, "variable_key"),
			Title:            title,
			Enabled:          configBool(item, "enabled", true),
			Formatter:        configText(item, "formatter"),
			ValueType:        configText(item, "value_type"),
			Unit:             configText(item, "unit"),
			Width:            configInteger(item, "width", 0),
			MinWidth:         configInteger(item, "min_width", 0),
			Fixed:            configText(item, "fixed"),
			Sortable:         configBool(item, "sortable", true),
			SortKey:          configText(item, "sort_key"),
			TooltipTemplate:  configText(item, "tooltip_template"),
			TooltipVariables: parseJobMonitoringTooltipVariables(item["tooltip_variables"], key),
		})
	}
	if len(columns) == 0 {
		return defaults
	}
	return columns
}

func defaultJobMonitoringColumns() []JobMonitoringColumn {
	if fields := defaultJobMonitoringFieldDefinitions(); len(fields) > 0 {
		columns := make([]JobMonitoringColumn, 0, len(fields))
		for _, field := range fields {
			columns = append(columns, JobMonitoringColumn{
				Key:              field.Field,
				VariableKey:      field.VariableKey,
				Title:            field.Title,
				Enabled:          field.Enabled,
				Formatter:        field.Formatter,
				ValueType:        field.ValueType,
				Unit:             field.Unit,
				Width:            field.Width,
				MinWidth:         field.MinWidth,
				Fixed:            field.Fixed,
				Sortable:         field.Sortable,
				SortKey:          field.SortKey,
				TooltipTemplate:  field.TooltipTemplate,
				TooltipVariables: field.TooltipVariables,
			})
		}
		return columns
	}
	return nil
}

func defaultJobMonitoringFieldDefinitions() []JobMonitoringFieldDefinition {
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		ParameterKind: "object_field",
		RuntimeType:   "job_monitoring",
		SourceKind:    "variable",
		SubjectType:   "job",
	})
	if len(variables) == 0 {
		return nil
	}
	fields := make([]JobMonitoringFieldDefinition, 0, len(variables))
	for _, variable := range variables {
		field := configString(variable.Config, "field", "")
		if field == "" {
			continue
		}
		if configString(variable.Config, "query", "") != "" || jsonArrayConfigLen(variable.Config, "actions") > 0 || configBool(variable.Config, "derived_field", false) || configString(variable.Config, "target", "") != "" || configString(variable.Config, "op", "") != "" {
			continue
		}
		key := strings.TrimSpace(variable.Key)
		if key == "" {
			key = field
		}
		fields = append(fields, JobMonitoringFieldDefinition{
			Key:              key,
			VariableKey:      variable.Key,
			Title:            defaultString(variable.Name, field),
			Field:            field,
			Enabled:          configBool(variable.Config, "display_enabled", true),
			ValueType:        variable.ValueType,
			Formatter:        configString(variable.Config, "formatter", ""),
			Unit:             variable.Unit,
			StorageKind:      defaultString(configString(variable.Config, "storage_kind", ""), jobMonitoringStorageKind(field)),
			Collection:       configBool(variable.Config, "collection", jobMonitoringFieldIsCollection(field)),
			SortExpression:   configString(variable.Config, "sort_expression", ""),
			SortField:        configString(variable.Config, "sort_field", ""),
			Width:            configInt(variable.Config, "width", 0),
			MinWidth:         configInt(variable.Config, "min_width", defaultJobMonitoringColumnMinWidth(field)),
			Fixed:            configString(variable.Config, "fixed", defaultJobMonitoringColumnFixed(field)),
			Sortable:         configBool(variable.Config, "sortable", true),
			SortKey:          defaultString(configString(variable.Config, "sort_key", ""), defaultJobMonitoringColumnSortKey(field)),
			TooltipTemplate:  configString(variable.Config, "tooltip_template", ""),
			TooltipVariables: jobTooltipVariablesFromConfig(variable.Config["tooltip_variables"]),
		})
	}
	return fields
}

func jsonArrayConfigLen(config models.JSONB, key string) int {
	value, ok := config[key]
	if !ok {
		return 0
	}
	items, ok := value.([]any)
	if !ok {
		return 0
	}
	return len(items)
}

func jobMonitoringFieldDefinitionMap(fields []JobMonitoringFieldDefinition) map[string]JobMonitoringFieldDefinition {
	result := map[string]JobMonitoringFieldDefinition{}
	for _, field := range fields {
		if field.Field != "" {
			result[field.Field] = field
		}
		if field.Key != "" {
			result[field.Key] = field
		}
		if field.VariableKey != "" {
			result[field.VariableKey] = field
		}
	}
	return result
}

func jobMonitoringStorageKind(field string) string {
	if structField, ok := jobMonitoringItemStructField(field); ok {
		switch structField.Type.Kind() {
		case reflect.Float64:
			return "number"
		case reflect.String:
			return "string"
		case reflect.Slice:
			return "collection"
		case reflect.Pointer:
			if structField.Type == reflect.TypeOf((*time.Time)(nil)) {
				return "time"
			}
			if structField.Type.Elem().Kind() == reflect.Float64 {
				return "number_pointer"
			}
		case reflect.Bool:
			return "bool"
		}
	}
	return ""
}

func jobMonitoringFieldIsCollection(field string) bool {
	if structField, ok := jobMonitoringItemStructField(field); ok {
		return structField.Type.Kind() == reflect.Slice
	}
	return false
}

func jobMonitoringItemStructField(jsonField string) (reflect.StructField, bool) {
	typ := reflect.TypeOf(JobMonitoringItem{})
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag := strings.Split(field.Tag.Get("json"), ",")[0]
		if tag == jsonField {
			return field, true
		}
	}
	return reflect.StructField{}, false
}

func jobTooltipVariablesFromConfig(raw any) []JobMonitoringTooltipVariable {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	variables := make([]JobMonitoringTooltipVariable, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		name := configText(item, "name")
		source := configText(item, "source")
		if name == "" || source == "" {
			continue
		}
		variables = append(variables, JobMonitoringTooltipVariable{
			Name:   name,
			Title:  configText(item, "title"),
			Source: source,
			Format: configText(item, "format"),
			Join:   defaultString(configText(item, "join"), ", "),
		})
	}
	return variables
}

func parseJobMonitoringTooltipVariables(raw any, columnKey string) []JobMonitoringTooltipVariable {
	_ = columnKey
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	variables := make([]JobMonitoringTooltipVariable, 0, len(items))
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		name := configText(item, "name")
		source := configText(item, "source")
		if name == "" || source == "" {
			continue
		}
		variables = append(variables, JobMonitoringTooltipVariable{
			Name:   name,
			Title:  configText(item, "title"),
			Source: source,
			Format: configText(item, "format"),
			Join:   defaultString(configText(item, "join"), ", "),
		})
	}
	if len(variables) == 0 {
		return nil
	}
	return variables
}

func defaultJobMonitoringDerivedFields() []JobMonitoringDerivedField {
	derived := true
	variables := jobMonitoringVariablesBySchema(platformVariableSelector{
		RuntimeType:  "job_monitoring",
		SubjectType:  "job",
		DerivedField: &derived,
	})
	if len(variables) > 0 {
		fields := make([]JobMonitoringDerivedField, 0, len(variables))
		for _, variable := range variables {
			field := configString(variable.Config, "field", "")
			if field == "" {
				continue
			}
			fields = append(fields, JobMonitoringDerivedField{
				Key:          field,
				Title:        variable.Name,
				Type:         defaultString(configString(variable.Config, "derived_type", ""), "template"),
				Expression:   configString(variable.Config, "expression", ""),
				Template:     configString(variable.Config, "template", ""),
				DefaultValue: configString(variable.Config, "default_value", ""),
				Rules:        parseJobMonitoringDerivedRules(variable.Config["rules"]),
			})
		}
		if len(fields) > 0 {
			return fields
		}
	}
	return nil
}

func defaultJobMonitoringQueries() []JobMonitoringQuery {
	if variables := jobMonitoringQueryVariables(); len(variables) > 0 {
		queries := make([]JobMonitoringQuery, 0, len(variables))
		for _, variable := range variables {
			queries = append(queries, JobMonitoringQuery{
				Kind:        variable.Kind,
				VariableKey: variable.VariableKey,
				Title:       variable.Title,
				Query:       variable.Query,
				Enabled:     true,
				Description: variable.Description,
				Identity:    variable.Identity,
			})
		}
		return queries
	}
	return nil
}

func defaultJobMonitoringSortOptions(columns []JobMonitoringColumn) []JobMonitoringSortOption {
	sortByField := map[string]string{
		"cpu":               "cpu",
		"cpu_usage_percent": "cpu_usage",
		"memory":            "memory",
		"read_bps":          "read",
		"write_bps":         "write",
		"allocated_gpu":     "allocated_gpu",
		"gpu_usage_percent": "gpu_usage",
		"gpu_memory":        "gpu_memory",
		"gpu_processes":     "gpu_processes",
		"processes":         "processes",
		"submit_time":       "submit_time",
		"start_time":        "start_time",
		"elapsed_seconds":   "elapsed_seconds",
		"queue_seconds":     "queue_seconds",
		"time_left_seconds": "time_left_seconds",
	}
	options := make([]JobMonitoringSortOption, 0, len(sortByField)+1)
	for _, column := range columns {
		if !column.Enabled {
			continue
		}
		value, ok := sortByField[column.Key]
		if !ok {
			continue
		}
		options = append(options, JobMonitoringSortOption{Label: column.Title, Value: value})
	}
	options = append(options, JobMonitoringSortOption{Label: "IO 总量", Value: "io"})
	return options
}

func defaultJobMonitoringFormatter(valueType string, unit string) string {
	switch unit {
	case "B":
		return "bytes"
	case "B/s":
		return "rate"
	case "cores":
		return "cores"
	case "%":
		return "percent"
	case "seconds":
		return "duration"
	}
	switch valueType {
	case "number":
		return "number"
	case "table":
		return "list"
	default:
		return ""
	}
}

func defaultJobMonitoringTopFormatter(sortBy string) string {
	switch sortBy {
	case "memory", "gpu_memory":
		return "bytes"
	case "read", "write", "io":
		return "rate"
	case "gpu_usage", "cpu_usage":
		return "percent"
	case "processes", "gpu_processes", "allocated_gpu":
		return "integer"
	default:
		return "cores"
	}
}

func defaultJobMonitoringTopMetricTitle(sortBy string) string {
	switch sortBy {
	case "memory":
		return "内存"
	case "io":
		return "IO"
	case "gpu_memory", "gpu_usage", "allocated_gpu":
		return "GPU"
	default:
		return "指标值"
	}
}

func defaultJobMonitoringSummaryEmphasis(target string) string {
	switch target {
	case "running_jobs", "active_users", "total_cpu", "total_memory":
		return "primary"
	case "idle_jobs", "overloaded_jobs", "unbounded_memory_jobs":
		return "risk"
	default:
		return ""
	}
}

func defaultJobMonitoringColumnMinWidth(field string) int {
	switch field {
	case "job_id":
		return 120
	case "user":
		return 130
	case "job_name":
		return 150
	case "nodes":
		return 220
	case "programs":
		return 140
	case "partition", "state":
		return 100
	case "roles":
		return 120
	case "submit_time", "start_time", "observed_at":
		return 170
	case "gpu_identity":
		return 180
	default:
		return 110
	}
}

func defaultJobMonitoringColumnFixed(field string) string {
	if field == "job_id" {
		return "left"
	}
	return ""
}

func defaultJobMonitoringColumnSortKey(field string) string {
	switch field {
	case "cpu":
		return "cpu"
	case "allocated_cpu":
		return "allocated_cpu"
	case "cpu_usage_percent":
		return "cpu_usage"
	case "memory":
		return "memory"
	case "allocated_memory":
		return "allocated_memory"
	case "read_bps":
		return "read"
	case "write_bps":
		return "write"
	case "processes":
		return "processes"
	case "allocated_gpu":
		return "allocated_gpu"
	case "gpu_usage_percent":
		return "gpu_usage"
	case "gpu_memory":
		return "gpu_memory"
	case "gpu_processes":
		return "gpu_processes"
	case "submit_time":
		return "submit_time"
	case "start_time":
		return "start_time"
	case "elapsed_seconds":
		return "elapsed_seconds"
	case "queue_seconds":
		return "queue_seconds"
	case "time_left_seconds":
		return "time_left_seconds"
	default:
		return ""
	}
}

func defaultJobMonitoringHealthLabels() []JobMonitoringValueLabel {
	return []JobMonitoringValueLabel{
		{Value: "idle", Label: "疑似闲置", Type: "warning"},
		{Value: "overloaded", Label: "疑似超额", Type: "danger"},
		{Value: "normal", Label: "正常", Type: "success"},
		{Value: "unknown", Label: "未知", Type: "info"},
	}
}

func defaultJobMonitoringAllocationAccuracyLabels() []JobMonitoringValueLabel {
	return []JobMonitoringValueLabel{
		{Value: "job", Label: "来自 Job 级 Slurm 申请 CPU 指标。"},
		{Value: "none", Label: "缺少 Slurm 申请量指标。"},
	}
}

func normalizeQueryForJobMonitoring(query string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(query)), " ")
}

func defaultJobMonitoringQueryTitle(kind string) string {
	for _, item := range defaultJobMonitoringQueries() {
		if item.Kind == kind && item.Title != "" {
			return item.Title
		}
	}
	return kind
}

func jobMonitoringTemplateConfig(cluster models.Cluster) (models.JSONB, configStatusResponse) {
	status := configStatusForDir("job monitoring template binding", metricTemplateBindingConfigDir)
	if err := syncMetricTemplateBindingConfigProjection(); err != nil {
		status.Configured = false
		status.Message = fmt.Sprintf("sync job monitoring template binding failed: %v", err)
		return models.JSONB{}, status
	}

	var nodes []models.Node
	_ = database.DB.Where("cluster_id = ?", cluster.ID).Find(&nodes).Error
	var bindings []models.MetricTemplateBinding
	if err := database.DB.Preload("Template").
		Where("metric_template_bindings.enabled = ?", true).
		Joins("JOIN metric_templates ON metric_templates.id = metric_template_bindings.template_id").
		Where("metric_template_bindings.definition_source = ? AND metric_templates.definition_source = ? AND metric_templates.enabled = ? AND metric_templates.type = ?", metricTemplateBindingDefinitionSource, metricTemplateDefinitionSource, true, "job_panel").
		Order("metric_template_bindings.priority ASC, metric_template_bindings.id ASC").
		Find(&bindings).Error; err != nil {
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
