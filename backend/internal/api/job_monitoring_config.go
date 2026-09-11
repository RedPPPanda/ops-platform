package api

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type jobMonitoringContext struct {
	Cluster          models.Cluster
	DataSource       models.DataSource
	DataSourceConfig models.JSONB
	TemplateConfig   models.JSONB
	TemplateStatus   configStatusResponse
	DataSourceFound  bool
}

func parseJobMonitoringClusterID(c *gin.Context) (uint, error) {
	rawClusterID := strings.TrimSpace(c.Query("cluster_id"))
	if rawClusterID == "" {
		return 0, errInvalidQuery("cluster_id is required")
	}
	id, err := strconv.ParseUint(rawClusterID, 10, 64)
	if err != nil || id == 0 {
		return 0, errInvalidQuery("invalid cluster_id")
	}
	return uint(id), nil
}

func loadJobMonitoringContext(clusterID uint, includeTemplate bool) (jobMonitoringContext, error) {
	return loadJobMonitoringContextWithRepository(jobmonitoring.NewRepository(database.DB), clusterID, includeTemplate)
}

func loadJobMonitoringContextWithRepository(repository *jobmonitoring.Repository, clusterID uint, includeTemplate bool) (jobMonitoringContext, error) {
	result := jobMonitoringContext{}
	if err := syncDataSourceConfigProjection(); err != nil {
		return result, err
	}
	cluster, err := repository.FindCluster(clusterID)
	if err != nil {
		return result, err
	}
	if cluster == nil {
		return result, fmt.Errorf("cluster not found")
	}
	result.Cluster = *cluster
	dataSource, err := repository.FindPrometheusDataSource(clusterID)
	if err != nil {
		return result, err
	}
	if dataSource == nil {
		return result, nil
	}
	result.DataSource = *dataSource
	result.DataSourceConfig = ensureJSONB(dataSource.Config)
	result.DataSourceFound = true
	if includeTemplate {
		result.TemplateConfig, result.TemplateStatus = jobMonitoringTemplateConfigWithRepository(repository, *cluster)
	}
	return result, nil
}

func jobMonitoringContextFromRequest(c *gin.Context, includeTemplate bool) (jobMonitoringContext, error) {
	return jobMonitoringContextFromRequestWithRepository(c, jobmonitoring.NewRepository(database.DB), includeTemplate)
}

func jobMonitoringContextFromRequestWithRepository(c *gin.Context, repository *jobmonitoring.Repository, includeTemplate bool) (jobMonitoringContext, error) {
	clusterID, err := parseJobMonitoringClusterID(c)
	if err != nil {
		return jobMonitoringContext{}, err
	}
	context, err := loadJobMonitoringContextWithRepository(repository, clusterID, includeTemplate)
	if err != nil && err.Error() == "cluster not found" {
		return jobMonitoringContext{}, errInvalidQuery("cluster not found")
	}
	return context, err
}

func jobMonitoringDataSource(c *gin.Context) (models.Cluster, models.DataSource, models.JSONB, bool, error) {
	context, err := jobMonitoringContextFromRequest(c, false)
	if err != nil {
		return models.Cluster{}, models.DataSource{}, models.JSONB{}, false, err
	}
	return context.Cluster, context.DataSource, context.DataSourceConfig, context.DataSourceFound, nil
}

func parseJobMetricConfig(config models.JSONB, templateConfig models.JSONB) jobMetricConfig {
	jobConfig := configObjectFromJSONB(config, "job_monitoring")
	templateJobConfig := configObjectFromJSONB(templateConfig, "job_monitoring")
	rateWindow := configString(jobConfig, "rate_window", "5m")
	if _, err := time.ParseDuration(rateWindow); err != nil {
		rateWindow = "5m"
	}
	ttlSeconds := configInt(jobConfig, "cache_ttl_seconds", 180)
	if ttlSeconds < 10 {
		ttlSeconds = 10
	}
	view := parseJobMonitoringViewConfig(templateJobConfig)
	executionPlan := parseJobMonitoringExecutionPlan(templateJobConfig["execution_plan"])
	identityRules := parseJobMonitoringIdentityRules(templateJobConfig["identity_rules"])
	queries := parseJobMonitoringExecutionQueries(executionPlan.Queries, identityRules)
	derivedFields := parseJobMonitoringDerivedFields(templateJobConfig["derived_fields"])
	aggregationRules := resolveJobMonitoringAggregationRules(
		parseJobMonitoringAggregationRules(templateJobConfig["aggregation_rules"]),
		jobMonitoringAggregationRuleVariables(),
	)
	finalizeRules := parseJobMonitoringFinalizeRules(templateJobConfig["finalize_rules"])
	deviceMappings := parseJobMonitoringDeviceMappings(templateJobConfig["device_mappings"])
	supportQueries := parseJobMonitoringSupportQueries(templateJobConfig["support_queries"])
	topConfigs := parseJobMonitoringTopConfigs(templateJobConfig["top_configs"])
	record := parseJobMonitoringRecordConfig(templateJobConfig["record"])
	summaryConfigs := parseJobMonitoringSummaryConfigs(templateJobConfig["summary_configs"])
	fields := parseJobMonitoringFieldDefinitions(templateJobConfig["fields"])
	fieldMap := jobMonitoringFieldDefinitionMap(fields)
	view.ExecutionPlan = executionPlan
	view.IdentityRules = identityRules
	view.Queries = queries
	view.Fields = fields
	view.DerivedFields = derivedFields
	view.AggregationRules = aggregationRules
	view.FinalizeRules = finalizeRules
	view.DeviceMappings = deviceMappings
	view.SupportQueries = supportQueries
	view.TopConfigs = topConfigs
	view.Record = record
	view.SummaryConfigs = summaryConfigs
	view.SortOptions = parseJobMonitoringSortOptions(templateJobConfig["sort_options"])
	view.HealthLabels = parseJobMonitoringValueLabels(templateJobConfig["health_labels"])
	view.AllocationAccuracyLabels = parseJobMonitoringValueLabels(templateJobConfig["allocation_accuracy_labels"])
	view.ValidJobStates = configTextList(templateJobConfig, "valid_job_states")
	return jobMetricConfig{
		LabelAliases:     jobMonitoringLabelAliases(templateJobConfig),
		RateWindow:       rateWindow,
		CacheTTL:         time.Duration(ttlSeconds) * time.Second,
		View:             view,
		Queries:          queries,
		QueryIdentities:  jobMonitoringQueryIdentityMap(queries),
		DerivedFields:    derivedFields,
		AggregationRules: jobMonitoringAggregationRuleMap(aggregationRules),
		FinalizeRules:    finalizeRules,
		DeviceMappings:   jobMonitoringDeviceMappingMap(deviceMappings),
		SupportQueries:   jobMonitoringSupportQueryMap(supportQueries),
		TopConfigs:       topConfigs,
		SummaryConfigs:   summaryConfigs,
		Fields:           fieldMap,
		FieldCandidates:  jobMonitoringFieldCandidateMap(fieldMap),
		ValidJobStates:   jobMonitoringValidStateSet(view.ValidJobStates),
	}
}

func parseJobMonitoringViewConfig(config models.JSONB) JobMonitoringViewConfig {
	return JobMonitoringViewConfig{
		IdleCPUUsagePercent:       configFloat(config, "idle_cpu_usage_percent", 10),
		IdleGPUUsagePercent:       configFloat(config, "idle_gpu_usage_percent", 10),
		OverloadedCPUUsagePercent: configFloat(config, "overloaded_cpu_usage_percent", 120),
		ShowUnboundedMemory:       configBool(config, "show_unbounded_memory", false),
		AttentionFilter:           parseJobMonitoringAttentionFilter(config["attention_filter"]),
		ExecutionPlan:             parseJobMonitoringExecutionPlan(config["execution_plan"]),
		IdentityRules:             parseJobMonitoringIdentityRules(config["identity_rules"]),
		Columns:                   parseJobMonitoringColumns(config["columns"]),
		Fields:                    parseJobMonitoringFieldDefinitions(config["fields"]),
		Queries:                   parseJobMonitoringExecutionQueries(parseJobMonitoringExecutionPlan(config["execution_plan"]).Queries, parseJobMonitoringIdentityRules(config["identity_rules"])),
		DerivedFields:             parseJobMonitoringDerivedFields(config["derived_fields"]),
		AggregationRules:          parseJobMonitoringAggregationRules(config["aggregation_rules"]),
		FinalizeRules:             parseJobMonitoringFinalizeRules(config["finalize_rules"]),
		DeviceMappings:            parseJobMonitoringDeviceMappings(config["device_mappings"]),
		SupportQueries:            parseJobMonitoringSupportQueries(config["support_queries"]),
		TopConfigs:                parseJobMonitoringTopConfigs(config["top_configs"]),
		Record:                    parseJobMonitoringRecordConfig(config["record"]),
		NodeRelation:              parseJobMonitoringNodeRelationConfig(config["node_relation"]),
		NodeDetail:                parseJobMonitoringNodeDetailConfig(config["node_detail"]),
		GPUDetail:                 parseJobMonitoringNodeDetailConfig(config["gpu_detail"]),
		SummaryConfigs:            parseJobMonitoringSummaryConfigs(config["summary_configs"]),
		SortOptions:               parseJobMonitoringSortOptions(config["sort_options"]),
		HealthLabels:              parseJobMonitoringValueLabels(config["health_labels"]),
		AllocationAccuracyLabels:  parseJobMonitoringValueLabels(config["allocation_accuracy_labels"]),
		ValidJobStates:            configTextList(config, "valid_job_states"),
	}
}

func parseJobMonitoringAttentionFilter(raw any) JobMonitoringAttentionFilter {
	item, ok := jsonMap(raw)
	if !ok {
		return JobMonitoringAttentionFilter{
			Key:          "attention",
			Label:        "疑似异常",
			StateGroups:  []string{"FAILED"},
			HealthValues: []string{"idle", "overloaded", "unknown"},
		}
	}
	filter := JobMonitoringAttentionFilter{
		Key:          strings.ToLower(configString(item, "key", "attention")),
		Label:        configString(item, "label", "疑似异常"),
		StateGroups:  configTextList(item, "state_groups"),
		States:       configTextList(item, "states"),
		HealthValues: configTextList(item, "health_values"),
	}
	if strings.TrimSpace(filter.Key) == "" {
		filter.Key = "attention"
	}
	return filter
}

func parseJobMonitoringNodeDetailConfig(raw any) JobMonitoringNodeDetailConfig {
	item, ok := jsonMap(raw)
	if !ok {
		return JobMonitoringNodeDetailConfig{}
	}
	return JobMonitoringNodeDetailConfig{
		Enabled:         configBool(item, "enabled", false),
		Title:           configText(item, "title"),
		CacheEnabled:    configBool(item, "cache_enabled", true),
		CacheTTLSeconds: configInteger(item, "cache_ttl_seconds", 0),
		NodeLabel:       configText(item, "node_label"),
		InstanceLabel:   configText(item, "instance_label"),
		Queries:         parseJobMonitoringNodeDetailQueries(item["queries"]),
		DerivedFields:   parseJobMonitoringNodeDetailFields(item["derived_fields"]),
		Columns:         parseJobMonitoringNodeDetailColumns(item["columns"]),
	}
}

func parseJobMonitoringNodeDetailQueries(raw any) []JobMonitoringNodeDetailQuery {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	result := make([]JobMonitoringNodeDetailQuery, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		key := configText(item, "key")
		query := configText(item, "query")
		if key == "" || query == "" {
			continue
		}
		result = append(result, JobMonitoringNodeDetailQuery{
			Key:                key,
			Title:              configText(item, "title"),
			Type:               configText(item, "type"),
			Unit:               configText(item, "unit"),
			Query:              query,
			NodeLabel:          configText(item, "node_label"),
			InstanceLabel:      configText(item, "instance_label"),
			ValueLabel:         configText(item, "value_label"),
			CacheMode:          configText(item, "cache_mode"),
			CacheVariableKey:   configText(item, "cache_variable_key"),
			CacheMaxAgeSeconds: configInteger(item, "cache_max_age_seconds", 0),
		})
	}
	return result
}

func parseJobMonitoringNodeDetailFields(raw any) []JobMonitoringNodeDetailField {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	result := make([]JobMonitoringNodeDetailField, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		key := configText(item, "key")
		if key == "" {
			continue
		}
		result = append(result, JobMonitoringNodeDetailField{
			Key:        key,
			Title:      configText(item, "title"),
			Type:       configText(item, "type"),
			Unit:       configText(item, "unit"),
			Expression: configText(item, "expression"),
		})
	}
	return result
}

func parseJobMonitoringNodeDetailColumns(raw any) []JobMonitoringNodeDetailColumn {
	items, ok := raw.([]any)
	if !ok {
		return nil
	}
	result := make([]JobMonitoringNodeDetailColumn, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		key := configText(item, "key")
		if key == "" {
			continue
		}
		result = append(result, JobMonitoringNodeDetailColumn{
			Key:      key,
			Title:    configText(item, "title"),
			Type:     configText(item, "type"),
			Unit:     configText(item, "unit"),
			Width:    configInteger(item, "width", 0),
			MinWidth: configInteger(item, "min_width", 0),
		})
	}
	return result
}

func jobMonitoringLabelAliases(config models.JSONB) map[string]string {
	aliases := transformRuleStringMap(config, "label_aliases")
	result := map[string]string{}
	for key, value := range aliases {
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if key == "" || value == "" {
			continue
		}
		result[key] = value
	}
	return result
}

func parseJobMonitoringDerivedFields(raw any) []JobMonitoringDerivedField {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	fields := make([]JobMonitoringDerivedField, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		key := configText(item, "key")
		if key == "" {
			continue
		}
		fields = append(fields, JobMonitoringDerivedField{
			Key:          key,
			VariableKey:  configText(item, "variable_key"),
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
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		rules = append(rules, JobMonitoringDerivedRule{
			Field:      configText(item, "field"),
			Operator:   configText(item, "operator"),
			Value:      configText(item, "value"),
			Result:     configText(item, "result"),
			Template:   configText(item, "template"),
			Skip:       configBool(item, "skip", false),
			Conditions: parseJobMonitoringDerivedConditions(item["conditions"]),
		})
	}
	return rules
}

func parseJobMonitoringDerivedConditions(raw any) []JobMonitoringDerivedCondition {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	conditions := make([]JobMonitoringDerivedCondition, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		conditions = append(conditions, JobMonitoringDerivedCondition{
			Field:    configText(item, "field"),
			Operator: configText(item, "operator"),
			Value:    configText(item, "value"),
		})
	}
	return conditions
}

func parseJobMonitoringAggregationRules(raw any) []JobMonitoringAggregationRule {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	rules := make([]JobMonitoringAggregationRule, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		inputVariable := configText(item, "input_variable")
		if inputVariable == "" {
			continue
		}
		actions := parseJobMonitoringAggregationActions(item["actions"])
		if len(actions) == 0 {
			continue
		}
		rules = append(rules, JobMonitoringAggregationRule{
			Kind:          configText(item, "target_kind"),
			VariableKey:   configText(item, "variable_key"),
			InputVariable: inputVariable,
			Title:         configText(item, "title"),
			Description:   configText(item, "description"),
			Actions:       actions,
		})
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
			Op:                op,
			Target:            configText(item, "target"),
			TargetVariable:    configText(item, "target_variable"),
			Label:             configText(item, "label"),
			Labels:            configTextList(item, "labels"),
			Value:             configText(item, "value"),
			Operator:          configText(item, "operator"),
			IgnoreValues:      configTextList(item, "ignore_values"),
			DeviceMapping:     configText(item, "device_mapping"),
			RequireValidState: configBool(item, "require_valid_state", false),
		})
	}
	return actions
}

func parseJobMonitoringFinalizeRules(raw any) []JobMonitoringFinalizeRule {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	rules := make([]JobMonitoringFinalizeRule, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		targetVariable := configText(item, "target_variable")
		sourceField := configText(item, "source_field")
		if targetVariable == "" || sourceField == "" {
			continue
		}
		rules = append(rules, JobMonitoringFinalizeRule{
			TargetVariable: targetVariable,
			SourceField:    sourceField,
			SkipEmpty:      configBool(item, "skip_empty", false),
		})
	}
	return rules
}

func parseJobMonitoringDeviceMappings(raw any) []JobMonitoringDeviceMapping {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	mappings := make([]JobMonitoringDeviceMapping, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		key := configText(item, "key")
		if key == "" {
			continue
		}
		mappings = append(mappings, JobMonitoringDeviceMapping{
			Key:                 key,
			IdentityLabel:       configText(item, "identity_label"),
			IndexSource:         parseJobMonitoringDeviceValueSource(item["index_source"]),
			UtilizationSource:   parseJobMonitoringDeviceValueSource(item["utilization_source"]),
			FallbackIndexLabels: configTextList(item, "fallback_index_labels"),
		})
	}
	return mappings
}

func parseJobMonitoringDeviceValueSource(raw any) JobMonitoringDeviceValueSource {
	item, ok := jsonMap(raw)
	if !ok {
		return JobMonitoringDeviceValueSource{}
	}
	return JobMonitoringDeviceValueSource{
		SupportQuery:  configText(item, "support_query"),
		IdentityLabel: configText(item, "identity_label"),
		ValueLabel:    configText(item, "value_label"),
	}
}

func parseJobMonitoringFieldDefinitions(raw any) []JobMonitoringFieldDefinition {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	fields := make([]JobMonitoringFieldDefinition, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		field := configText(item, "field")
		if field == "" {
			continue
		}
		fields = append(fields, JobMonitoringFieldDefinition{
			Key:              configText(item, "key"),
			VariableKey:      configText(item, "variable_key"),
			Title:            configText(item, "title"),
			Field:            field,
			Enabled:          configBool(item, "enabled", true),
			ValueType:        configText(item, "value_type"),
			Formatter:        configText(item, "formatter"),
			Unit:             configText(item, "unit"),
			StorageKind:      configText(item, "storage_kind"),
			Collection:       configBool(item, "collection", false),
			SortExpression:   configText(item, "sort_expression"),
			SortField:        configText(item, "sort_field"),
			FallbackFields:   configTextList(item, "fallback_fields"),
			Width:            configInteger(item, "width", 0),
			MinWidth:         configInteger(item, "min_width", 0),
			Fixed:            configText(item, "fixed"),
			Sortable:         configBool(item, "sortable", true),
			SortKey:          configText(item, "sort_key"),
			TooltipTemplate:  configText(item, "tooltip_template"),
			TooltipVariables: parseJobMonitoringTooltipVariables(item["tooltip_variables"], field),
		})
	}
	return fields
}

func parseJobMonitoringSupportQueries(raw any) []JobMonitoringSupportQuery {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	queries := make([]JobMonitoringSupportQuery, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		kind := configText(item, "kind")
		query := configText(item, "query")
		if kind == "" || query == "" {
			continue
		}
		queries = append(queries, JobMonitoringSupportQuery{
			Kind:        kind,
			VariableKey: configText(item, "variable_key"),
			Title:       configText(item, "title"),
			Query:       query,
			Labels:      transformRuleStringMap(models.JSONB(item), "labels"),
			Enabled:     configBool(item, "enabled", true),
		})
	}
	return queries
}

func parseJobMonitoringTopConfigs(raw any) []JobMonitoringTopConfig {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	configs := make([]JobMonitoringTopConfig, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		key := configText(item, "key")
		sortBy := configText(item, "sort_by")
		if key == "" || sortBy == "" {
			continue
		}
		configs = append(configs, JobMonitoringTopConfig{
			Key:          key,
			Title:        configText(item, "title"),
			SortBy:       sortBy,
			Formatter:    configText(item, "formatter"),
			MetricTitle:  configText(item, "metric_title"),
			Limit:        maxInt(configInteger(item, "limit", 5), 1),
			PositiveOnly: configBool(item, "positive_only", false),
			Enabled:      configBool(item, "enabled", true),
		})
	}
	return configs
}

func parseJobMonitoringRecordConfig(raw any) JobMonitoringRecordConfig {
	item, ok := jsonMap(raw)
	if !ok {
		return JobMonitoringRecordConfig{}
	}
	record := JobMonitoringRecordConfig{
		IDField: configText(item, "id_field"),
	}
	labelItems, ok := item["labels"].([]any)
	if !ok || len(labelItems) == 0 {
		return record
	}
	record.Labels = make([]JobMonitoringRecordLabel, 0, len(labelItems))
	for _, rawLabel := range labelItems {
		label, ok := jsonMap(rawLabel)
		if !ok {
			continue
		}
		key := configText(label, "key")
		field := configText(label, "field")
		if key == "" || field == "" {
			continue
		}
		record.Labels = append(record.Labels, JobMonitoringRecordLabel{
			Key:   key,
			Field: field,
		})
	}
	return record
}

func parseJobMonitoringNodeRelationConfig(raw any) JobMonitoringNodeRelationConfig {
	item, ok := jsonMap(raw)
	if !ok {
		return defaultJobMonitoringNodeRelationConfig()
	}
	config := JobMonitoringNodeRelationConfig{
		SourceVariable: defaultString(configText(item, "source_variable"), "job.nodes"),
		SourceField:    defaultString(configText(item, "source_field"), "nodes"),
		FallbackFields: configTextList(item, "fallback_fields"),
		MatchFields:    configTextList(item, "match_fields"),
		Normalizers:    configTextList(item, "normalizers"),
	}
	if len(config.FallbackFields) == 0 {
		config.FallbackFields = []string{"reason", "job.reason"}
	}
	if len(config.MatchFields) == 0 {
		config.MatchFields = []string{"hostname", "management_ip", "service_ip"}
	}
	if len(config.Normalizers) == 0 {
		config.Normalizers = []string{"trim_instance_port", "short_hostname", "lowercase"}
	}
	return config
}

func defaultJobMonitoringNodeRelationConfig() JobMonitoringNodeRelationConfig {
	return JobMonitoringNodeRelationConfig{
		SourceVariable: "job.nodes",
		SourceField:    "nodes",
		FallbackFields: []string{"reason", "job.reason"},
		MatchFields:    []string{"hostname", "management_ip", "service_ip"},
		Normalizers:    []string{"trim_instance_port", "short_hostname", "lowercase"},
	}
}

func parseJobMonitoringSortOptions(raw any) []JobMonitoringSortOption {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	options := make([]JobMonitoringSortOption, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		label := configText(item, "label")
		value := configText(item, "value")
		if label == "" || value == "" {
			continue
		}
		options = append(options, JobMonitoringSortOption{Label: label, Value: value})
	}
	return options
}

func parseJobMonitoringValueLabels(raw any) []JobMonitoringValueLabel {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	labels := make([]JobMonitoringValueLabel, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		value := configText(item, "value")
		label := configText(item, "label")
		if value == "" || label == "" {
			continue
		}
		labels = append(labels, JobMonitoringValueLabel{
			Value: value,
			Label: label,
			Type:  configText(item, "type"),
		})
	}
	return labels
}

func parseJobMonitoringSummaryConfigs(raw any) []JobMonitoringSummaryConfig {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
	}
	configs := make([]JobMonitoringSummaryConfig, 0, len(items))
	for _, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			continue
		}
		key := configText(item, "key")
		target := configText(item, "target")
		op := configText(item, "op")
		if key == "" || target == "" || op == "" {
			continue
		}
		configs = append(configs, JobMonitoringSummaryConfig{
			Key:         key,
			VariableKey: configText(item, "variable_key"),
			Title:       configText(item, "title"),
			Target:      target,
			Op:          op,
			Field:       configText(item, "field"),
			Value:       configText(item, "value"),
			Formatter:   configText(item, "formatter"),
			Unit:        configText(item, "unit"),
			ValueType:   configText(item, "value_type"),
			Emphasis:    configText(item, "emphasis"),
			Enabled:     configBool(item, "enabled", true),
		})
	}
	return configs
}

func normalizeQueryForJobMonitoring(query string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(query)), " ")
}
