package api

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/cache"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

var jobTemplateVariablePattern = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*(?:\|[A-Za-z_][A-Za-z0-9_]*)?)\s*\}\}`)

func GetJobMonitoring(c *gin.Context) {
	cluster, dataSource, config, ok, err := jobMonitoringDataSource(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cluster monitoring data source not found"})
		return
	}
	if dataSource.Type != "prometheus" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported data source type"})
		return
	}

	templateConfig := jobMonitoringTemplateConfig(cluster)
	jobConfig := parseJobMetricConfig(config, templateConfig)
	req, err := parseJobMonitoringRequest(c, jobConfig)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	cacheKey := jobMonitoringCacheKey(cluster.ID, req.User, req.Node, req.SortBy, req.SortOrder, req.Page, req.PageSize, jobConfig.RateWindow, jobMonitoringConfigSignature(jobConfig))
	var cached JobMonitoringResponse
	if ok, err := cache.GetJSON(c.Request.Context(), cacheKey, &cached); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "load job monitoring cache failed"})
		return
	} else if ok {
		cached.CacheKey = cacheKey
		cached.CacheHit = true
		c.JSON(http.StatusOK, cached)
		return
	}

	response := JobMonitoringResponse{
		ClusterID:     cluster.ID,
		Source:        dataSource.Name,
		CacheKey:      cacheKey,
		RateWindow:    jobConfig.RateWindow,
		Config:        jobConfig.View,
		Page:          req.Page,
		PageSize:      req.PageSize,
		SummaryValues: models.JSONB{},
		Records:       []JobMonitoringRecord{},
		TopResults:    map[string][]JobMonitoringRecord{},
		Items:         []JobMonitoringItem{},
	}
	if err := fillJobMonitoringResponse(c, dataSource, cluster, jobConfig, req.User, req.Node, req.SortBy, req.SortOrder, req.Page, req.PageSize, &response); err != nil {
		response.Message = err.Error()
		c.JSON(http.StatusOK, response)
		return
	}
	if len(response.Items) == 0 {
		response.Message = "no job monitoring metrics found for current filters"
	}

	if err := cache.SetJSON(c.Request.Context(), cacheKey, response, jobConfig.CacheTTL); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "cache job monitoring failed"})
		return
	}
	response.CacheHit = false
	c.JSON(http.StatusOK, response)
}

func fillJobMonitoringResponse(c *gin.Context, dataSource models.DataSource, cluster models.Cluster, config jobMetricConfig, user string, node string, sortBy string, sortOrder string, page int, pageSize int, response *JobMonitoringResponse) error {
	groups := map[string]*jobAggregation{}
	gpuDevices := queryGPUDeviceSnapshots(c, dataSource, cluster.Code, node, config)

	for _, item := range config.Queries {
		if !item.Enabled || strings.TrimSpace(item.Kind) == "" || strings.TrimSpace(item.Query) == "" {
			continue
		}
		query := renderJobMonitoringQuery(item.Query, cluster.Code, config, user, node)
		result, err := queryPrometheus(c.Request.Context(), dataSource, query)
		if err != nil {
			return err
		}
		for _, sample := range result.Data.Result {
			applyJobMetricSample(groups, config, item.Kind, sample, gpuDevices, config.AggregationRules[item.Kind])
			if observedAt := prometheusSampleTimestamp(sample); observedAt != nil {
				if response.ObservedAt == nil || observedAt.After(*response.ObservedAt) {
					response.ObservedAt = observedAt
				}
			}
		}
	}

	hasSchedulerJobInfo := false
	for _, group := range groups {
		if group.item.State != "" {
			hasSchedulerJobInfo = true
			break
		}
	}

	items := make([]JobMonitoringItem, 0, len(groups))
	nodeRoles := jobNodeRoles(cluster.ID)
	for _, group := range groups {
		if group.item.JobID == "" || !group.touched {
			continue
		}
		if hasSchedulerJobInfo && group.item.State == "" {
			continue
		}
		if group.item.Processes <= 0 && len(group.nodes) == 0 {
			continue
		}
		group.item.Users = sortedSet(group.users)
		group.item.Nodes = sortedSet(group.nodes)
		group.item.Roles = jobRolesForNodes(group.nodes, nodeRoles, group.roles)
		group.item.Programs = sortedSet(group.programs)
		group.item.Sources = sortedSet(group.sources)
		group.item.GPUIndexes = sortedSet(group.gpuIdx)
		group.item.GPUUUIDs = sortedSet(group.gpus)
		group.item.GPUProcessNames = sortedSet(group.gpuProcs)
		group.item.GPUUsagePercent = averageGPUUtilization(group.gpuUtil)
		setJobAggregationFinalVariableValues(group)
		if group.item.User == "" && len(group.item.Users) > 0 {
			group.item.User = group.item.Users[0]
		}
		applyJobAllocation(&group.item)
		group.item.Values = mergeJobMonitoringValues(group.item.Values, group.variableValues)
		applyJobDerivedFields(&group.item, config)
		group.item.Values = mergeJobMonitoringValues(jobMonitoringItemValues(group.item, config), group.variableValues)
		items = append(items, group.item)
	}
	applyJobSummaryConfigs(&response.Summary, items, config)
	response.Total = len(items)
	response.SummaryValues = jobMonitoringSummaryValues(response.Summary, config)
	response.TopResults = jobMonitoringTopResults(items, config)
	response.Items = pageJobs(sortJobs(items, sortBy, sortOrder, config), page, pageSize)
	response.Records = jobMonitoringRecords(response.Items, config)
	return nil
}

func jobMonitoringStorageField(config jobMetricConfig, target string) string {
	target = strings.TrimSpace(target)
	if target == "" {
		return ""
	}
	if definition, ok := config.Fields[target]; ok {
		if definition.Field != "" {
			return definition.Field
		}
	}
	return target
}

func jobMonitoringItemField(item *JobMonitoringItem, jsonField string) reflect.Value {
	if jsonField == "" {
		return reflect.Value{}
	}
	value := reflect.ValueOf(item)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return reflect.Value{}
	}
	elem := value.Elem()
	typ := elem.Type()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag := strings.Split(field.Tag.Get("json"), ",")[0]
		if tag == jsonField {
			return elem.Field(i)
		}
	}
	return reflect.Value{}
}

func jobMonitoringItemValueField(value reflect.Value, jsonField string) reflect.Value {
	if jsonField == "" {
		return reflect.Value{}
	}
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return reflect.Value{}
	}
	typ := value.Type()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag := strings.Split(field.Tag.Get("json"), ",")[0]
		if tag == jsonField {
			return value.Field(i)
		}
	}
	return reflect.Value{}
}

func jobMonitoringItemValues(item JobMonitoringItem, config jobMetricConfig) models.JSONB {
	values := models.JSONB{}
	for key, field := range config.Fields {
		if strings.TrimSpace(key) == "" || strings.TrimSpace(field.Field) == "" {
			continue
		}
		if value, ok := jobMonitoringItemJSONValue(item, field.Field); ok {
			values[key] = value
		}
	}
	for _, column := range config.View.Columns {
		if !column.Enabled || strings.TrimSpace(column.Key) == "" {
			continue
		}
		key := column.Key
		field := jobMonitoringStorageField(config, key)
		if key == "gpu_identity" {
			if len(item.GPUIndexes) > 0 {
				values[key] = item.GPUIndexes
			} else {
				values[key] = item.GPUUUIDs
			}
			continue
		}
		if value, ok := jobMonitoringItemJSONValue(item, field); ok {
			values[key] = value
		}
	}
	return values
}

func jobMonitoringItemJSONValue(item JobMonitoringItem, field string) (any, bool) {
	if value, ok := jobMonitoringValue(item, jobMetricConfig{}, field); ok {
		return value, true
	}
	return nil, false
}

func jobMonitoringValue(item JobMonitoringItem, config jobMetricConfig, key string) (any, bool) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, false
	}
	if item.Values != nil {
		if value, ok := item.Values[key]; ok {
			return value, true
		}
	}
	if definition, ok := config.Fields[key]; ok {
		if value, ok := jobMonitoringStructValue(item, definition.Field); ok {
			return value, true
		}
	}
	if value, ok := jobMonitoringStructValue(item, key); ok {
		return value, true
	}
	return nil, false
}

func jobMonitoringStructValue(item JobMonitoringItem, field string) (any, bool) {
	structField := jobMonitoringItemValueField(reflect.ValueOf(item), field)
	if !structField.IsValid() {
		return nil, false
	}
	switch structField.Kind() {
	case reflect.String:
		return structField.String(), true
	case reflect.Bool:
		return structField.Bool(), true
	case reflect.Float64:
		return structField.Float(), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return structField.Int(), true
	case reflect.Slice:
		values := make([]string, 0, structField.Len())
		for i := 0; i < structField.Len(); i++ {
			values = append(values, fmt.Sprint(structField.Index(i).Interface()))
		}
		return values, true
	case reflect.Pointer:
		if structField.IsNil() {
			return nil, true
		}
		if structField.Type() == reflect.TypeOf((*time.Time)(nil)) {
			return structField.Interface().(*time.Time), true
		}
		if structField.Type().Elem().Kind() == reflect.Float64 {
			return structField.Elem().Float(), true
		}
	}
	return nil, false
}

func jobMonitoringNumericValue(item JobMonitoringItem, config jobMetricConfig, key string) (float64, bool) {
	value, ok := jobMonitoringValue(item, config, key)
	if !ok || value == nil {
		return 0, false
	}
	switch typed := value.(type) {
	case float64:
		return typed, isFiniteFloat(typed)
	case float32:
		value := float64(typed)
		return value, isFiniteFloat(value)
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case int32:
		return float64(typed), true
	case uint:
		return float64(typed), true
	case uint64:
		return float64(typed), true
	case uint32:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil && isFiniteFloat(parsed)
	case *time.Time:
		if typed == nil || typed.IsZero() {
			return 0, false
		}
		return float64(typed.Unix()), true
	case time.Time:
		if typed.IsZero() {
			return 0, false
		}
		return float64(typed.Unix()), true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed, err == nil && isFiniteFloat(parsed)
	default:
		return 0, false
	}
}

func jobMonitoringRecords(items []JobMonitoringItem, config jobMetricConfig) []JobMonitoringRecord {
	records := make([]JobMonitoringRecord, 0, len(items))
	for _, item := range items {
		records = append(records, jobMonitoringRecord(item, config))
	}
	return records
}

func jobMonitoringRecord(item JobMonitoringItem, config jobMetricConfig) JobMonitoringRecord {
	values := item.Values
	if len(values) == 0 {
		values = jobMonitoringItemValues(item, config)
	}
	return JobMonitoringRecord{
		ID: item.JobID,
		Labels: models.JSONB{
			"job_id":    item.JobID,
			"user":      item.User,
			"state":     item.State,
			"partition": item.Partition,
			"nodes":     item.Nodes,
			"roles":     item.Roles,
		},
		Values:     values,
		Status:     item.Health,
		ObservedAt: item.ObservedAt,
	}
}

func jobMonitoringSummaryValues(summary JobMonitoringSummary, config jobMetricConfig) models.JSONB {
	values := models.JSONB{}
	for _, item := range config.SummaryConfigs {
		if !item.Enabled || strings.TrimSpace(item.Target) == "" {
			continue
		}
		if value, ok := jobMonitoringSummaryJSONValue(summary, item.Target); ok {
			values[item.Target] = value
			if item.VariableKey != "" {
				values[item.VariableKey] = value
			}
			if item.Key != "" {
				values[item.Key] = value
			}
		}
	}
	return values
}

func jobMonitoringSummaryJSONValue(summary JobMonitoringSummary, field string) (any, bool) {
	value := reflect.ValueOf(summary)
	structField := jobMonitoringItemValueField(value, field)
	if !structField.IsValid() {
		return nil, false
	}
	switch structField.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return structField.Int(), true
	case reflect.Float64:
		return structField.Float(), true
	default:
		return nil, false
	}
}

func jobMonitoringTopResults(items []JobMonitoringItem, config jobMetricConfig) map[string][]JobMonitoringRecord {
	results := map[string][]JobMonitoringRecord{}
	for _, item := range config.TopConfigs {
		if !item.Enabled || strings.TrimSpace(item.Key) == "" {
			continue
		}
		limit := item.Limit
		if limit <= 0 {
			limit = 5
		}
		if item.PositiveOnly {
			results[item.Key] = jobMonitoringRecords(topPositiveJobs(items, item.SortBy, limit, config), config)
			continue
		}
		results[item.Key] = jobMonitoringRecords(topJobs(items, item.SortBy, limit, config), config)
	}
	return results
}

func resolveJobAggregationLabel(label string, config jobMetricConfig) string {
	switch strings.TrimSpace(label) {
	case "$node_label":
		return config.NodeLabel
	case "$role_label":
		return config.RoleLabel
	case "$user_label":
		return config.UserLabel
	case "$job_id_label":
		return config.JobIDLabel
	default:
		return strings.TrimSpace(label)
	}
}

func jobMonitoringQueryIdentityMap(queries []JobMonitoringQuery) map[string]JobMonitoringIdentityConfig {
	result := map[string]JobMonitoringIdentityConfig{}
	for _, query := range queries {
		kind := strings.TrimSpace(query.Kind)
		if kind == "" || len(query.Identity.Labels) == 0 {
			continue
		}
		result[kind] = query.Identity
	}
	return result
}

func jobMonitoringSampleIdentity(config jobMetricConfig, kind string, sample PrometheusQueryResult) string {
	identity, ok := config.QueryIdentities[strings.TrimSpace(kind)]
	if !ok || len(identity.Labels) == 0 {
		return ""
	}
	switch strings.TrimSpace(identity.ValueFrom) {
	case "", "labels":
		for _, label := range identity.Labels {
			value := strings.TrimSpace(sample.Metric[resolveJobAggregationLabel(label, config)])
			if value != "" {
				return value
			}
		}
	}
	return ""
}

func applyJobAllocation(item *JobMonitoringItem) {
	if item.AllocatedCPU != nil {
		item.AllocationSource = strings.TrimSpace(item.AllocationSource)
		item.AllocationAccuracy = defaultString(item.AllocationAccuracy, "job")
		return
	}
	item.AllocationSource = "none"
	item.AllocationAccuracy = "none"
	item.MemoryLimitSet = item.AllocatedMemory != nil && *item.AllocatedMemory > 0
}

func applyJobDerivedFields(item *JobMonitoringItem, config jobMetricConfig) {
	view := config.View
	fields := view.DerivedFields
	if len(fields) == 0 {
		fields = defaultJobMonitoringDerivedFields()
	}
	for _, field := range fields {
		if !strings.EqualFold(field.Type, "expression") {
			continue
		}
		if value, ok := evaluateJobDerivedExpression(item, config, field); ok {
			setJobDerivedNumericField(item, config, field.Key, value)
		}
	}
	for _, field := range fields {
		if strings.EqualFold(field.Type, "expression") {
			continue
		}
		value := evaluateJobDerivedField(item, config, field)
		if value == "" {
			continue
		}
		setJobDerivedField(item, config, field.Key, value)
	}
	if item.Health == "" {
		item.Health = "normal"
		setJobDerivedField(item, config, "health", item.Health)
	}
	if item.HealthMessage == "" {
		item.HealthMessage = "资源使用正常"
		setJobDerivedField(item, config, "health_message", item.HealthMessage)
	}
	if item.AllocationHelp == "" {
		item.AllocationHelp = defaultJobAllocationHelp(item.AllocationAccuracy)
		setJobDerivedField(item, config, "allocation_help", item.AllocationHelp)
	}
}

func evaluateJobDerivedExpression(item *JobMonitoringItem, config jobMetricConfig, field JobMonitoringDerivedField) (float64, bool) {
	for _, rule := range field.Rules {
		if jobDerivedRuleMatches(item, config, rule) && rule.Skip {
			return 0, false
		}
	}
	expression := strings.TrimSpace(field.Expression)
	if expression == "" {
		expression = strings.TrimSpace(field.DefaultValue)
	}
	if expression == "" {
		return 0, false
	}
	value, err := evalNumericExpression(expression, jobDerivedNumericValues(item, config))
	return value, err == nil && isFiniteFloat(value)
}

func evaluateJobDerivedField(item *JobMonitoringItem, config jobMetricConfig, field JobMonitoringDerivedField) string {
	for _, rule := range field.Rules {
		if jobDerivedRuleMatches(item, config, rule) {
			if rule.Skip {
				return ""
			}
			if rule.Template != "" {
				return renderJobDerivedTemplate(rule.Template, item, config)
			}
			if rule.Result != "" {
				return renderJobDerivedTemplate(rule.Result, item, config)
			}
		}
	}
	if field.Template != "" {
		return renderJobDerivedTemplate(field.Template, item, config)
	}
	return renderJobDerivedTemplate(field.DefaultValue, item, config)
}

func jobDerivedRuleMatches(item *JobMonitoringItem, config jobMetricConfig, rule JobMonitoringDerivedRule) bool {
	if rule.Field == "" || rule.Operator == "" {
		return false
	}
	value, exists := jobDerivedFieldValue(item, config, rule.Field)
	switch strings.ToLower(rule.Operator) {
	case "missing":
		return !exists || strings.TrimSpace(value) == ""
	case "present":
		return exists && strings.TrimSpace(value) != ""
	case "eq":
		return strings.EqualFold(value, resolveJobDerivedRuleValue(rule.Value, config.View))
	case "ne":
		return !strings.EqualFold(value, resolveJobDerivedRuleValue(rule.Value, config.View))
	case "lt", "lte", "gt", "gte":
		left, ok := jobDerivedFieldNumber(item, config, rule.Field)
		if !ok {
			return false
		}
		right, err := strconv.ParseFloat(resolveJobDerivedRuleValue(rule.Value, config.View), 64)
		if err != nil {
			return false
		}
		switch strings.ToLower(rule.Operator) {
		case "lt":
			return left < right
		case "lte":
			return left <= right
		case "gt":
			return left > right
		case "gte":
			return left >= right
		}
	}
	return false
}

func resolveJobDerivedRuleValue(value string, view JobMonitoringViewConfig) string {
	switch strings.TrimSpace(value) {
	case "$idle_cpu_usage_percent":
		return strconv.FormatFloat(view.IdleCPUUsagePercent, 'f', -1, 64)
	case "$overloaded_cpu_usage_percent":
		return strconv.FormatFloat(view.OverloadedCPUUsagePercent, 'f', -1, 64)
	default:
		return value
	}
}

func setJobDerivedField(item *JobMonitoringItem, config jobMetricConfig, key string, value string) {
	setJobStringField(item, jobMetricConfig{}, key, value, false)
	setJobDerivedVariableValue(item, config, key, value)
}

func setJobDerivedNumericField(item *JobMonitoringItem, config jobMetricConfig, key string, value float64) {
	setJobNumericField(item, jobMetricConfig{}, key, value, false)
	setJobDerivedVariableValue(item, config, key, value)
}

func setJobDerivedVariableValue(item *JobMonitoringItem, config jobMetricConfig, key string, value any) {
	if item.Values == nil {
		item.Values = models.JSONB{}
	}
	if strings.TrimSpace(key) != "" {
		item.Values[key] = value
	}
	if definition, ok := config.Fields[key]; ok {
		if definition.Key != "" {
			item.Values[definition.Key] = value
		}
		if definition.VariableKey != "" {
			item.Values[definition.VariableKey] = value
		}
	}
}

func jobDerivedNumericValues(item *JobMonitoringItem, config jobMetricConfig) map[string]float64 {
	keys := []string{
		"cpu", "allocated_cpu", "cpu_usage_percent", "memory", "read_bps", "write_bps", "processes",
		"allocated_gpu", "gpu_memory", "gpu_processes", "gpu_usage_percent",
		"submit_time", "start_time", "elapsed_seconds", "queue_seconds", "time_limit_seconds", "time_left_seconds",
		"idle_cpu_usage_percent", "overloaded_cpu_usage_percent",
	}
	values := map[string]float64{}
	for _, key := range keys {
		if value, ok := jobDerivedFieldNumber(item, config, key); ok {
			values[key] = value
		}
	}
	for key := range config.Fields {
		if value, ok := jobDerivedFieldNumber(item, config, key); ok {
			values[key] = value
		}
	}
	for key := range item.Values {
		if value, ok := jobDerivedFieldNumber(item, config, key); ok {
			values[key] = value
		}
	}
	return values
}

func renderJobDerivedTemplate(template string, item *JobMonitoringItem, config jobMetricConfig) string {
	return jobTemplateVariablePattern.ReplaceAllStringFunc(template, func(match string) string {
		name := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(match, "{{"), "}}"))
		value, _ := jobDerivedFormattedValue(item, config, name)
		return value
	})
}

func jobDerivedFormattedValue(item *JobMonitoringItem, config jobMetricConfig, raw string) (string, bool) {
	parts := strings.SplitN(raw, "|", 2)
	key := strings.TrimSpace(parts[0])
	format := ""
	if len(parts) == 2 {
		format = strings.TrimSpace(parts[1])
	}
	value, ok := jobDerivedFieldValue(item, config, key)
	if !ok {
		return "-", false
	}
	number, numeric := jobDerivedFieldNumber(item, config, key)
	if numeric {
		switch format {
		case "cores":
			return fmt.Sprintf("%.1f cores", number), true
		case "percent":
			return fmt.Sprintf("%.1f%%", number), true
		case "bytes":
			return formatBytesForDisplay(number), true
		case "duration":
			return formatDurationForDisplay(number), true
		case "time":
			t := unixSecondsTime(number)
			return formatJobTimeValue(t), t != nil
		}
	}
	return value, true
}

func jobDerivedFieldValue(item *JobMonitoringItem, config jobMetricConfig, key string) (string, bool) {
	switch key {
	case "allocation_help":
		return defaultString(item.AllocationHelp, defaultJobAllocationHelp(item.AllocationAccuracy)), true
	case "idle_cpu_usage_percent":
		return strconv.FormatFloat(config.View.IdleCPUUsagePercent, 'f', -1, 64), true
	case "overloaded_cpu_usage_percent":
		return strconv.FormatFloat(config.View.OverloadedCPUUsagePercent, 'f', -1, 64), true
	case "gpu_identity":
		if len(item.GPUIndexes) > 0 {
			return strings.Join(item.GPUIndexes, ", "), true
		}
		return strings.Join(item.GPUUUIDs, ", "), len(item.GPUUUIDs) > 0
	}
	if number, ok := jobDerivedFieldNumber(item, config, key); ok {
		return strconv.FormatFloat(number, 'f', -1, 64), true
	}
	value, ok := jobMonitoringValue(*item, config, key)
	if !ok || value == nil {
		return "", false
	}
	switch typed := value.(type) {
	case string:
		value := strings.TrimSpace(typed)
		return value, value != ""
	case bool:
		return strconv.FormatBool(typed), true
	case []string:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(item); value != "" {
				items = append(items, value)
			}
		}
		return strings.Join(items, ", "), len(items) > 0
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
				items = append(items, value)
			}
		}
		return strings.Join(items, ", "), len(items) > 0
	case *time.Time:
		return formatJobTimeValue(typed), typed != nil
	case time.Time:
		return formatJobTimeValue(&typed), !typed.IsZero()
	}
	valueText := strings.TrimSpace(fmt.Sprint(value))
	return valueText, valueText != ""
}

func jobDerivedFieldNumber(item *JobMonitoringItem, config jobMetricConfig, key string) (float64, bool) {
	switch key {
	case "idle_cpu_usage_percent":
		return config.View.IdleCPUUsagePercent, true
	case "overloaded_cpu_usage_percent":
		return config.View.OverloadedCPUUsagePercent, true
	default:
		return jobNumericFieldValue(*item, key, config)
	}
}

func defaultJobAllocationHelp(accuracy string) string {
	if accuracy == "job" {
		return "来自 Job 级 Slurm 申请 CPU 指标。"
	}
	return "缺少 Slurm 申请量指标。"
}

func formatBytesForDisplay(value float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	size := value
	unit := 0
	for size >= 1024 && unit < len(units)-1 {
		size /= 1024
		unit++
	}
	return fmt.Sprintf("%.1f %s", size, units[unit])
}

func formatDurationForDisplay(value float64) string {
	if value < 0 || !isFiniteFloat(value) {
		return "-"
	}
	seconds := int64(value + 0.5)
	days := seconds / 86400
	seconds %= 86400
	hours := seconds / 3600
	seconds %= 3600
	minutes := seconds / 60
	seconds %= 60
	if days > 0 {
		return fmt.Sprintf("%dd %02d:%02d:%02d", days, hours, minutes, seconds)
	}
	return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds)
}

func formatJobTimeValue(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.Format(time.RFC3339)
}

func unixSecondsTime(value float64) *time.Time {
	if value <= 0 || !isFiniteFloat(value) {
		return nil
	}
	seconds := int64(value)
	nanos := int64((value - float64(seconds)) * 1e9)
	t := time.Unix(seconds, nanos).UTC()
	return &t
}

func finitePointer(value float64) *float64 {
	if !isFiniteFloat(value) {
		return nil
	}
	return &value
}

func isFiniteFloat(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func averageGPUUtilization(values map[string]float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	var sum float64
	var count float64
	for _, value := range values {
		sum += value
		count++
	}
	if count <= 0 {
		return nil
	}
	average := sum / count
	return &average
}

func jobSchedulerInfoUsable(config jobMetricConfig, kind string, sample PrometheusQueryResult) bool {
	if kind != "cluster_info" && kind != "cluster_state" {
		return true
	}
	return validJobState(config, sample.Metric["state"])
}

func validJobState(config jobMetricConfig, value string) bool {
	state := strings.ToUpper(strings.TrimSpace(value))
	if state == "" {
		return false
	}
	if len(config.ValidJobStates) == 0 {
		return true
	}
	_, ok := config.ValidJobStates[state]
	return ok
}

func defaultJobMonitoringValidStates() map[string]struct{} {
	if err := syncPlatformVariableConfigProjection(); err != nil {
		return nil
	}
	var variable models.PlatformVariable
	if err := database.DB.Where("definition_source = ? AND enabled = ? AND key = ?", platformVariableDefinitionSource, true, "scheduler.slurm.valid_job_states").First(&variable).Error; err != nil {
		return nil
	}
	states := configStringList(variable.Config, "values")
	if len(states) == 0 {
		return nil
	}
	result := map[string]struct{}{}
	for _, state := range states {
		if normalized := strings.ToUpper(strings.TrimSpace(state)); normalized != "" {
			result[normalized] = struct{}{}
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func jobNodeRoles(clusterID uint) map[string]string {
	var nodes []models.Node
	if err := database.DB.Select("hostname", "role").Where("cluster_id = ?", clusterID).Find(&nodes).Error; err != nil {
		return map[string]string{}
	}
	roles := make(map[string]string, len(nodes))
	for _, node := range nodes {
		hostname := strings.TrimSpace(node.Hostname)
		role := strings.TrimSpace(node.Role)
		if hostname != "" && role != "" {
			roles[hostname] = role
		}
	}
	return roles
}

func jobRolesForNodes(nodes map[string]struct{}, nodeRoles map[string]string, fallback map[string]struct{}) []string {
	roles := map[string]struct{}{}
	for node := range nodes {
		if role := strings.TrimSpace(nodeRoles[node]); role != "" {
			roles[role] = struct{}{}
		}
	}
	if len(roles) == 0 {
		for role := range fallback {
			if isLikelyNodeRole(role) {
				roles[role] = struct{}{}
			}
		}
	}
	return sortedSet(roles)
}

func isLikelyNodeRole(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	switch {
	case strings.HasSuffix(value, "node"):
		return true
	case strings.Contains(value, "CPU-"), strings.Contains(value, "GPU-"):
		return true
	default:
		return false
	}
}

func jobMonitoringCacheKey(clusterID uint, user string, node string, sortBy string, sortOrder string, page int, pageSize int, rateWindow string, querySignature string) string {
	parts := []string{
		fmt.Sprintf("ops:jobs:monitoring:v5:%d", clusterID),
		strings.ReplaceAll(user, ":", "_"),
		strings.ReplaceAll(node, ":", "_"),
		strings.ReplaceAll(sortBy, ":", "_"),
		strings.ReplaceAll(sortOrder, ":", "_"),
		strconv.Itoa(page),
		strconv.Itoa(pageSize),
		strings.ReplaceAll(rateWindow, ":", "_"),
		querySignature,
	}
	return strings.Join(parts, ":")
}

func jobMonitoringConfigSignature(config jobMetricConfig) string {
	parts := make([]string, 0, len(config.Queries)+len(config.DerivedFields)+len(config.AggregationRules)+len(config.SupportQueries)+len(config.TopConfigs))
	for _, item := range config.Queries {
		parts = append(parts, fmt.Sprintf("%s:%t:%s", item.Kind, item.Enabled, item.Query))
	}
	for _, item := range config.DerivedFields {
		parts = append(parts, fmt.Sprintf("derived:%s:%s:%s:%s:%s:%v", item.Key, item.Type, item.Expression, item.Template, item.DefaultValue, item.Rules))
	}
	aggregationKinds := make([]string, 0, len(config.AggregationRules))
	for kind := range config.AggregationRules {
		aggregationKinds = append(aggregationKinds, kind)
	}
	sort.Strings(aggregationKinds)
	for _, kind := range aggregationKinds {
		item := config.AggregationRules[kind]
		parts = append(parts, fmt.Sprintf("aggregation:%s:%s:%v", kind, item.VariableKey, item.Actions))
	}
	supportKinds := make([]string, 0, len(config.SupportQueries))
	for kind := range config.SupportQueries {
		supportKinds = append(supportKinds, kind)
	}
	sort.Strings(supportKinds)
	for _, kind := range supportKinds {
		item := config.SupportQueries[kind]
		parts = append(parts, fmt.Sprintf("support:%s:%s:%s:%v", kind, item.VariableKey, item.Query, item.Labels))
	}
	for _, item := range config.TopConfigs {
		parts = append(parts, fmt.Sprintf("top:%s:%s:%d:%t:%t", item.Key, item.SortBy, item.Limit, item.PositiveOnly, item.Enabled))
	}
	for _, item := range config.SummaryConfigs {
		parts = append(parts, fmt.Sprintf("summary:%s:%s:%s:%s:%s:%t", item.Key, item.Target, item.Op, item.Field, item.Value, item.Enabled))
	}
	return monitoringRangeQueryHash(strings.Join(parts, "|"))
}

func topJobs(items []JobMonitoringItem, sortBy string, limit int, config jobMetricConfig) []JobMonitoringItem {
	copied := sortJobs(items, sortBy, "desc", config)
	if limit > 0 && len(copied) > limit {
		copied = copied[:limit]
	}
	return copied
}

func sortJobs(items []JobMonitoringItem, sortBy string, sortOrder string, config jobMetricConfig) []JobMonitoringItem {
	copied := append([]JobMonitoringItem{}, items...)
	sort.SliceStable(copied, func(i, j int) bool {
		left := jobSortValue(copied[i], sortBy, config)
		right := jobSortValue(copied[j], sortBy, config)
		if left == right {
			return copied[i].JobID < copied[j].JobID
		}
		if sortOrder == "asc" {
			return left < right
		}
		return left > right
	})
	return copied
}

func pageJobs(items []JobMonitoringItem, page int, pageSize int) []JobMonitoringItem {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 50
	}
	start := (page - 1) * pageSize
	if start >= len(items) {
		return []JobMonitoringItem{}
	}
	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}
	return items[start:end]
}

func topPositiveJobs(items []JobMonitoringItem, sortBy string, limit int, config jobMetricConfig) []JobMonitoringItem {
	filtered := make([]JobMonitoringItem, 0, len(items))
	for _, item := range items {
		if jobSortValue(item, sortBy, config) > 0 {
			filtered = append(filtered, item)
		}
	}
	return topJobs(filtered, sortBy, limit, config)
}

func applyJobSummaryConfigs(summary *JobMonitoringSummary, items []JobMonitoringItem, config jobMetricConfig) {
	for _, summaryConfig := range config.SummaryConfigs {
		if !summaryConfig.Enabled {
			continue
		}
		value := evaluateJobSummaryValue(items, summaryConfig, config)
		setJobSummaryValue(summary, summaryConfig.Target, value)
	}
}

func evaluateJobSummaryValue(items []JobMonitoringItem, summaryConfig JobMonitoringSummaryConfig, config jobMetricConfig) float64 {
	switch strings.ToLower(strings.TrimSpace(summaryConfig.Op)) {
	case "count":
		return float64(len(items))
	case "sum":
		total := 0.0
		for _, item := range items {
			if value := jobNumericSortValue(item, summaryConfig.Field, config); value >= 0 {
				total += value
			}
		}
		return total
	case "unique_count":
		values := map[string]struct{}{}
		for _, item := range items {
			collectJobSummaryUniqueValues(values, item, summaryConfig.Field, config)
		}
		return float64(len(values))
	case "count_eq":
		total := 0
		for _, item := range items {
			if strings.EqualFold(jobStringValue(item, summaryConfig.Field, config), summaryConfig.Value) {
				total++
			}
		}
		return float64(total)
	case "count_false":
		total := 0
		for _, item := range items {
			if value, ok := jobBoolValue(item, summaryConfig.Field, config); ok && !value {
				total++
			}
		}
		return float64(total)
	case "count_missing":
		total := 0
		for _, item := range items {
			if jobFieldMissing(item, summaryConfig.Field, config) {
				total++
			}
		}
		return float64(total)
	default:
		return 0
	}
}

func setJobSummaryValue(summary *JobMonitoringSummary, target string, value float64) {
	field := jobMonitoringSummaryField(summary, target)
	if !field.IsValid() || !field.CanSet() {
		return
	}
	switch field.Kind() {
	case reflect.Int:
		field.SetInt(int64(value))
	case reflect.Float64:
		field.SetFloat(value)
	}
}

func jobMonitoringSummaryField(summary *JobMonitoringSummary, jsonField string) reflect.Value {
	value := reflect.ValueOf(summary)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return reflect.Value{}
	}
	elem := value.Elem()
	typ := elem.Type()
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		tag := strings.Split(field.Tag.Get("json"), ",")[0]
		if tag == jsonField {
			return elem.Field(i)
		}
	}
	return reflect.Value{}
}

func collectJobSummaryUniqueValues(values map[string]struct{}, item JobMonitoringItem, field string, config jobMetricConfig) {
	value, ok := jobMonitoringValue(item, config, field)
	if !ok || value == nil {
		return
	}
	switch typed := value.(type) {
	case []string:
		for _, item := range typed {
			if value := strings.TrimSpace(item); value != "" {
				values[value] = struct{}{}
			}
		}
	case []any:
		for _, item := range typed {
			if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
				values[value] = struct{}{}
			}
		}
	default:
		if value := strings.TrimSpace(fmt.Sprint(typed)); value != "" {
			values[value] = struct{}{}
		}
	}
}

func jobStringValue(item JobMonitoringItem, field string, config jobMetricConfig) string {
	value, ok := jobMonitoringValue(item, config, field)
	if !ok || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func jobBoolValue(item JobMonitoringItem, field string, config jobMetricConfig) (bool, bool) {
	value, ok := jobMonitoringValue(item, config, field)
	if !ok || value == nil {
		return false, false
	}
	switch typed := value.(type) {
	case bool:
		return typed, true
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(typed))
		return parsed, err == nil
	default:
		return false, false
	}
}

func jobFieldMissing(item JobMonitoringItem, field string, config jobMetricConfig) bool {
	value, ok := jobMonitoringValue(item, config, field)
	if !ok || value == nil {
		return true
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed) == ""
	case []string:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	case bool:
		return !typed
	default:
		if number, ok := jobMonitoringNumericValue(item, config, field); ok {
			return number <= 0
		}
		return false
	}
}

func jobSortValue(item JobMonitoringItem, sortBy string, config jobMetricConfig) float64 {
	sortBy = strings.TrimSpace(sortBy)
	if definition, ok := config.Fields[sortBy]; ok {
		if value, ok := jobConfiguredSortValue(item, definition, config); ok {
			return value
		}
	}
	switch sortBy {
	case "cpu_usage":
		return jobSortValue(item, "cpu_usage_percent", config)
	case "allocated_cpu":
		return jobNumericSortValue(item, "allocated_cpu", config)
	case "memory":
		return jobNumericSortValue(item, "memory", config)
	case "allocated_memory":
		return jobNumericSortValue(item, "allocated_memory", config)
	case "read":
		return jobNumericSortValue(item, "read_bps", config)
	case "write":
		return jobNumericSortValue(item, "write_bps", config)
	case "io":
		return jobNumericSortValue(item, "read_bps", config) + jobNumericSortValue(item, "write_bps", config)
	case "processes":
		return jobNumericSortValue(item, "processes", config)
	case "allocated_gpu":
		return jobNumericSortValue(item, "allocated_gpu", config)
	case "gpu_memory":
		return jobNumericSortValue(item, "gpu_memory", config)
	case "gpu_processes":
		return jobNumericSortValue(item, "gpu_processes", config)
	case "gpu_usage":
		return jobSortValue(item, "gpu_usage_percent", config)
	case "submit_time":
		return jobNumericSortValue(item, "submit_time", config)
	case "start_time":
		return jobNumericSortValue(item, "start_time", config)
	case "elapsed_seconds":
		return jobNumericSortValue(item, "elapsed_seconds", config)
	case "queue_seconds":
		return jobNumericSortValue(item, "queue_seconds", config)
	case "time_limit_seconds":
		return jobNumericSortValue(item, "time_limit_seconds", config)
	case "time_left_seconds":
		return jobNumericSortValue(item, "time_left_seconds", config)
	default:
		return jobNumericSortValue(item, "cpu", config)
	}
}

func jobConfiguredSortValue(item JobMonitoringItem, definition JobMonitoringFieldDefinition, config jobMetricConfig) (float64, bool) {
	if expression := strings.TrimSpace(definition.SortExpression); expression != "" {
		value, err := evalNumericExpression(expression, jobDerivedNumericValues(&item, config))
		return value, err == nil && isFiniteFloat(value)
	}
	if field := strings.TrimSpace(definition.SortField); field != "" {
		return jobNumericFieldValue(item, field, config)
	}
	if value, ok := jobNumericFieldValue(item, definition.Key, config); ok {
		return value, true
	}
	return jobNumericFieldValue(item, definition.Field, config)
}

func jobNumericSortValue(item JobMonitoringItem, field string, config jobMetricConfig) float64 {
	if value, ok := jobNumericFieldValue(item, field, config); ok {
		return value
	}
	return -1
}

func jobNumericFieldValue(item JobMonitoringItem, field string, config jobMetricConfig) (float64, bool) {
	return jobMonitoringNumericValue(item, config, field)
}

func configBool(config map[string]any, key string, fallback bool) bool {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok {
		return fallback
	}
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		parsed, err := strconv.ParseBool(strings.TrimSpace(typed))
		if err != nil {
			return fallback
		}
		return parsed
	default:
		return fallback
	}
}

func configText(config map[string]any, key string) string {
	if config == nil {
		return ""
	}
	value, ok := config[key]
	if !ok || value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	default:
		return strings.TrimSpace(fmt.Sprint(typed))
	}
}

func configInteger(config map[string]any, key string, fallback int) int {
	if config == nil {
		return fallback
	}
	value, ok := config[key]
	if !ok || value == nil {
		return fallback
	}
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err != nil {
			return fallback
		}
		return parsed
	default:
		return fallback
	}
}

func configTextList(config map[string]any, key string) []string {
	if config == nil {
		return nil
	}
	raw, ok := config[key]
	if !ok || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
				values = append(values, value)
			}
		}
		return values
	case []string:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(item); value != "" {
				values = append(values, value)
			}
		}
		return values
	case string:
		parts := strings.Split(typed, ",")
		values := make([]string, 0, len(parts))
		for _, item := range parts {
			if value := strings.TrimSpace(item); value != "" {
				values = append(values, value)
			}
		}
		return values
	default:
		return nil
	}
}

func configStringList(config models.JSONB, key string) []string {
	if config == nil {
		return nil
	}
	raw, ok := config[key]
	if !ok || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(fmt.Sprint(item)); value != "" {
				values = append(values, value)
			}
		}
		return values
	case []string:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := strings.TrimSpace(item); value != "" {
				values = append(values, value)
			}
		}
		return values
	case string:
		parts := strings.Split(typed, ",")
		values := make([]string, 0, len(parts))
		for _, item := range parts {
			if value := strings.TrimSpace(item); value != "" {
				values = append(values, value)
			}
		}
		return values
	default:
		return nil
	}
}

func sortedSet(values map[string]struct{}) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func queryInt(c *gin.Context, key string, fallback int) int {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return value
}
