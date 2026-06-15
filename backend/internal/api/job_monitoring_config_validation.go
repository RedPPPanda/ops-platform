package api

import (
	"fmt"
	"regexp"
	"strings"

	"ops-platform/backend/internal/models"
)

var jobMonitoringConfigKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

func validateJobMonitoringTemplateConfig(config models.JSONB) error {
	raw, ok := jsonMap(config["job_monitoring"])
	if !ok {
		return fmt.Errorf("job_monitoring config is required")
	}
	if err := validateJobMonitoringExecutionPlan(raw); err != nil {
		return err
	}
	if err := validateJobMonitoringLabelAliases(raw); err != nil {
		return err
	}
	if err := validateJobMonitoringIdentityRules(raw); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "columns", validateJobMonitoringColumnConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "fields", validateJobMonitoringFieldConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "derived_fields", validateJobMonitoringDerivedFieldConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "aggregation_rules", validateJobMonitoringAggregationRuleConfig); err != nil {
		return err
	}
	if len(parseJobMonitoringFinalizeRules(raw["finalize_rules"])) == 0 {
		return fmt.Errorf("job_monitoring.finalize_rules must be a non-empty array")
	}
	if err := validateJobMonitoringConfigArray(raw, "finalize_rules", validateJobMonitoringFinalizeRuleConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "device_mappings", validateJobMonitoringDeviceMappingConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "support_queries", validateJobMonitoringSupportQueryConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "top_configs", validateJobMonitoringTopConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringRecordConfig(raw); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigArray(raw, "summary_configs", validateJobMonitoringSummaryConfig); err != nil {
		return err
	}
	if len(parseJobMonitoringSortOptions(raw["sort_options"])) == 0 {
		return fmt.Errorf("job_monitoring.sort_options must be a non-empty array")
	}
	if err := validateJobMonitoringConfigArray(raw, "sort_options", validateJobMonitoringSortOptionConfig); err != nil {
		return err
	}
	if len(parseJobMonitoringValueLabels(raw["health_labels"])) == 0 {
		return fmt.Errorf("job_monitoring.health_labels must be a non-empty array")
	}
	if err := validateJobMonitoringConfigArray(raw, "health_labels", validateJobMonitoringValueLabelConfig); err != nil {
		return err
	}
	if len(parseJobMonitoringValueLabels(raw["allocation_accuracy_labels"])) == 0 {
		return fmt.Errorf("job_monitoring.allocation_accuracy_labels must be a non-empty array")
	}
	if err := validateJobMonitoringConfigArray(raw, "allocation_accuracy_labels", validateJobMonitoringValueLabelConfig); err != nil {
		return err
	}
	if err := validateJobMonitoringValidStates(raw); err != nil {
		return err
	}
	if err := validateJobMonitoringConfigReferences(raw); err != nil {
		return err
	}
	return nil
}

func validateJobMonitoringExecutionPlan(config map[string]any) error {
	raw, ok := jsonMap(config["execution_plan"])
	if !ok {
		return fmt.Errorf("job_monitoring.execution_plan is required")
	}
	if subjectType := strings.TrimSpace(configText(raw, "subject_type")); subjectType != "job" {
		return fmt.Errorf("job_monitoring.execution_plan.subject_type must be job")
	}
	if identityVariable := strings.TrimSpace(configText(raw, "identity_variable")); identityVariable == "" {
		return fmt.Errorf("job_monitoring.execution_plan.identity_variable is required")
	}
	merge, ok := jsonMap(raw["merge"])
	if !ok {
		return fmt.Errorf("job_monitoring.execution_plan.merge is required")
	}
	if strategy := strings.TrimSpace(configText(merge, "strategy")); strategy != "merge_by_identity" {
		return fmt.Errorf("job_monitoring.execution_plan.merge.strategy must be merge_by_identity")
	}
	items, ok := raw["queries"].([]any)
	if !ok || len(items) == 0 {
		return fmt.Errorf("job_monitoring.execution_plan.queries must be a non-empty array")
	}
	seen := map[string]struct{}{}
	for index, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			return fmt.Errorf("job_monitoring.execution_plan.queries[%d] must be an object", index)
		}
		key := strings.TrimSpace(configText(item, "variable_key"))
		if key == "" {
			return fmt.Errorf("job_monitoring.execution_plan.queries[%d].variable_key is required", index)
		}
		if _, exists := seen[key]; exists {
			return fmt.Errorf("job_monitoring.execution_plan.queries[%d].variable_key is duplicate: %s", index, key)
		}
		seen[key] = struct{}{}
	}
	return nil
}

func validateJobMonitoringLabelAliases(config map[string]any) error {
	aliases := jobMonitoringLabelAliases(config)
	if len(aliases) == 0 {
		return fmt.Errorf("job_monitoring.label_aliases must be a non-empty object")
	}
	for key, value := range aliases {
		if !strings.HasPrefix(key, "$") {
			return fmt.Errorf("job_monitoring.label_aliases.%s must start with $", key)
		}
		if strings.ContainsAny(value, " \t\r\n") {
			return fmt.Errorf("job_monitoring.label_aliases.%s must be a single label name", key)
		}
	}
	return nil
}

func validateJobMonitoringIdentityRules(config map[string]any) error {
	items, ok := config["identity_rules"].([]any)
	if !ok || len(items) == 0 {
		return fmt.Errorf("job_monitoring.identity_rules must be a non-empty array")
	}
	for index, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			return fmt.Errorf("job_monitoring.identity_rules[%d] must be an object", index)
		}
		if strings.TrimSpace(configText(item, "target_variable")) == "" {
			return fmt.Errorf("job_monitoring.identity_rules[%d].target_variable is required", index)
		}
		if strings.TrimSpace(configText(item, "target_field")) == "" {
			return fmt.Errorf("job_monitoring.identity_rules[%d].target_field is required", index)
		}
		inputs, ok := item["inputs"].([]any)
		if !ok || len(inputs) == 0 {
			return fmt.Errorf("job_monitoring.identity_rules[%d].inputs must be a non-empty array", index)
		}
		for inputIndex, rawInput := range inputs {
			input, ok := jsonMap(rawInput)
			if !ok {
				return fmt.Errorf("job_monitoring.identity_rules[%d].inputs[%d] must be an object", index, inputIndex)
			}
			if strings.TrimSpace(configText(input, "variable_key")) == "" {
				return fmt.Errorf("job_monitoring.identity_rules[%d].inputs[%d].variable_key is required", index, inputIndex)
			}
			if len(configTextList(input, "label_candidates")) == 0 {
				return fmt.Errorf("job_monitoring.identity_rules[%d].inputs[%d].label_candidates is required", index, inputIndex)
			}
		}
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

func validateJobMonitoringFieldConfig(index int, item map[string]any) error {
	if strings.TrimSpace(configText(item, "key")) == "" {
		return fmt.Errorf("job_monitoring.fields[%d].key is required", index)
	}
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.fields[%d].field", index), strings.TrimSpace(configText(item, "field"))); err != nil {
		return err
	}
	if formatter := strings.TrimSpace(configText(item, "formatter")); formatter != "" && !jobMonitoringAllowedFormatters()[formatter] {
		return fmt.Errorf("job_monitoring.fields[%d].formatter is unsupported: %s", index, formatter)
	}
	return nil
}

func validateJobMonitoringAggregationRuleConfig(index int, item map[string]any) error {
	if strings.TrimSpace(configText(item, "input_variable")) == "" {
		return fmt.Errorf("job_monitoring.aggregation_rules[%d].input_variable is required", index)
	}
	if strings.TrimSpace(configText(item, "target_kind")) == "" {
		return fmt.Errorf("job_monitoring.aggregation_rules[%d].target_kind is required", index)
	}
	actions, ok := item["actions"].([]any)
	if !ok || len(actions) == 0 {
		return fmt.Errorf("job_monitoring.aggregation_rules[%d].actions must be a non-empty array", index)
	}
	for actionIndex, rawAction := range actions {
		action, ok := jsonMap(rawAction)
		if !ok {
			return fmt.Errorf("job_monitoring.aggregation_rules[%d].actions[%d] must be an object", index, actionIndex)
		}
		if err := validateJobAggregationActionConfig(action); err != nil {
			return fmt.Errorf("job_monitoring.aggregation_rules[%d].actions[%d].%s", index, actionIndex, err.Error())
		}
	}
	return nil
}

func validateJobMonitoringSupportQueryConfig(index int, item map[string]any) error {
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.support_queries[%d].kind", index), strings.TrimSpace(configText(item, "kind"))); err != nil {
		return err
	}
	if strings.TrimSpace(configText(item, "query")) == "" {
		return fmt.Errorf("job_monitoring.support_queries[%d].query is required", index)
	}
	return nil
}

func validateJobMonitoringDeviceMappingConfig(index int, item map[string]any) error {
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.device_mappings[%d].key", index), strings.TrimSpace(configText(item, "key"))); err != nil {
		return err
	}
	if strings.TrimSpace(configText(item, "identity_label")) == "" {
		return fmt.Errorf("job_monitoring.device_mappings[%d].identity_label is required", index)
	}
	if err := validateJobMonitoringDeviceValueSource(fmt.Sprintf("job_monitoring.device_mappings[%d].index_source", index), item["index_source"], true); err != nil {
		return err
	}
	if err := validateJobMonitoringDeviceValueSource(fmt.Sprintf("job_monitoring.device_mappings[%d].utilization_source", index), item["utilization_source"], false); err != nil {
		return err
	}
	return nil
}

func validateJobMonitoringDeviceValueSource(path string, raw any, requireValueLabel bool) error {
	item, ok := jsonMap(raw)
	if !ok {
		return fmt.Errorf("%s must be an object", path)
	}
	if strings.TrimSpace(configText(item, "support_query")) == "" {
		return fmt.Errorf("%s.support_query is required", path)
	}
	if strings.TrimSpace(configText(item, "identity_label")) == "" {
		return fmt.Errorf("%s.identity_label is required", path)
	}
	if requireValueLabel && strings.TrimSpace(configText(item, "value_label")) == "" {
		return fmt.Errorf("%s.value_label is required", path)
	}
	return nil
}

func validateJobMonitoringFinalizeRuleConfig(index int, item map[string]any) error {
	if strings.TrimSpace(configText(item, "target_variable")) == "" {
		return fmt.Errorf("job_monitoring.finalize_rules[%d].target_variable is required", index)
	}
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.finalize_rules[%d].source_field", index), strings.TrimSpace(configText(item, "source_field"))); err != nil {
		return err
	}
	return nil
}

func validateJobMonitoringDerivedFieldConfig(index int, item map[string]any) error {
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.derived_fields[%d].key", index), strings.TrimSpace(configText(item, "key"))); err != nil {
		return err
	}
	fieldType := strings.TrimSpace(configText(item, "type"))
	switch fieldType {
	case "condition", "expression", "rules", "template", "":
		return nil
	default:
		return fmt.Errorf("job_monitoring.derived_fields[%d].type is unsupported: %s", index, fieldType)
	}
}

func validateJobMonitoringTopConfig(index int, item map[string]any) error {
	if strings.TrimSpace(configText(item, "key")) == "" {
		return fmt.Errorf("job_monitoring.top_configs[%d].key is required", index)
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

func validateJobMonitoringRecordConfig(config map[string]any) error {
	raw, ok := jsonMap(config["record"])
	if !ok {
		return fmt.Errorf("job_monitoring.record is required")
	}
	if err := validateJobMonitoringConfigKey("job_monitoring.record.id_field", strings.TrimSpace(configText(raw, "id_field"))); err != nil {
		return err
	}
	items, ok := raw["labels"].([]any)
	if !ok || len(items) == 0 {
		return fmt.Errorf("job_monitoring.record.labels must be a non-empty array")
	}
	for index, rawItem := range items {
		item, ok := jsonMap(rawItem)
		if !ok {
			return fmt.Errorf("job_monitoring.record.labels[%d] must be an object", index)
		}
		if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.record.labels[%d].key", index), strings.TrimSpace(configText(item, "key"))); err != nil {
			return err
		}
		if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.record.labels[%d].field", index), strings.TrimSpace(configText(item, "field"))); err != nil {
			return err
		}
	}
	return nil
}

func validateJobMonitoringSummaryConfig(index int, item map[string]any) error {
	if strings.TrimSpace(configText(item, "key")) == "" {
		return fmt.Errorf("job_monitoring.summary_configs[%d].key is required", index)
	}
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.summary_configs[%d].target", index), strings.TrimSpace(configText(item, "target"))); err != nil {
		return err
	}
	if formatter := strings.TrimSpace(configText(item, "formatter")); formatter != "" && !jobMonitoringAllowedFormatters()[formatter] {
		return fmt.Errorf("job_monitoring.summary_configs[%d].formatter is unsupported: %s", index, formatter)
	}
	op := strings.TrimSpace(configText(item, "op"))
	switch op {
	case "count", "count_unique", "unique_count", "sum", "count_where", "count_missing", "count_eq", "count_false", "":
		return nil
	default:
		return fmt.Errorf("job_monitoring.summary_configs[%d].op is unsupported: %s", index, op)
	}
}

func validateJobMonitoringSortOptionConfig(index int, item map[string]any) error {
	if strings.TrimSpace(configText(item, "label")) == "" {
		return fmt.Errorf("job_monitoring.sort_options[%d].label is required", index)
	}
	if err := validateJobMonitoringConfigKey(fmt.Sprintf("job_monitoring.sort_options[%d].value", index), strings.TrimSpace(configText(item, "value"))); err != nil {
		return err
	}
	return nil
}

func validateJobMonitoringValueLabelConfig(index int, item map[string]any) error {
	if strings.TrimSpace(configText(item, "value")) == "" {
		return fmt.Errorf("job_monitoring value label[%d].value is required", index)
	}
	if strings.TrimSpace(configText(item, "label")) == "" {
		return fmt.Errorf("job_monitoring value label[%d].label is required", index)
	}
	return nil
}

func validateJobMonitoringValidStates(config map[string]any) error {
	states := configTextList(config, "valid_job_states")
	if len(states) == 0 {
		return fmt.Errorf("job_monitoring.valid_job_states must be a non-empty array")
	}
	return nil
}

func validateJobMonitoringConfigReferences(config map[string]any) error {
	if err := validateJobMonitoringLabelAliasReferences(config); err != nil {
		return err
	}
	if err := validateJobMonitoringDeviceMappingReferences(config); err != nil {
		return err
	}
	planKeys := map[string]struct{}{}
	for _, query := range parseJobMonitoringExecutionPlan(config["execution_plan"]).Queries {
		if query.Enabled && strings.TrimSpace(query.VariableKey) != "" {
			planKeys[query.VariableKey] = struct{}{}
		}
	}
	if len(planKeys) == 0 {
		return nil
	}
	for index, rule := range parseJobMonitoringIdentityRules(config["identity_rules"]) {
		for inputIndex, input := range rule.Inputs {
			if _, ok := planKeys[input.VariableKey]; !ok {
				return fmt.Errorf("job_monitoring.identity_rules[%d].inputs[%d].variable_key is not in execution_plan: %s", index, inputIndex, input.VariableKey)
			}
		}
	}
	for index, rule := range parseJobMonitoringAggregationRules(config["aggregation_rules"]) {
		if _, ok := planKeys[rule.InputVariable]; !ok {
			return fmt.Errorf("job_monitoring.aggregation_rules[%d].input_variable is not in execution_plan: %s", index, rule.InputVariable)
		}
	}
	sortKeys := jobMonitoringConfiguredSortKeys(config)
	for index, item := range parseJobMonitoringSortOptions(config["sort_options"]) {
		if _, ok := sortKeys[item.Value]; !ok {
			return fmt.Errorf("job_monitoring.sort_options[%d].value has no configured field/column/top reference: %s", index, item.Value)
		}
	}
	for index, item := range parseJobMonitoringTopConfigs(config["top_configs"]) {
		if _, ok := sortKeys[item.SortBy]; !ok {
			return fmt.Errorf("job_monitoring.top_configs[%d].sort_by has no configured field/column/sort option reference: %s", index, item.SortBy)
		}
	}
	return nil
}

func validateJobMonitoringDeviceMappingReferences(config map[string]any) error {
	supportQueries := map[string]struct{}{}
	for _, query := range parseJobMonitoringSupportQueries(config["support_queries"]) {
		supportQueries[query.Kind] = struct{}{}
	}
	deviceMappings := map[string]struct{}{}
	for index, mapping := range parseJobMonitoringDeviceMappings(config["device_mappings"]) {
		deviceMappings[mapping.Key] = struct{}{}
		for _, ref := range []string{mapping.IndexSource.SupportQuery, mapping.UtilizationSource.SupportQuery} {
			if strings.TrimSpace(ref) == "" {
				continue
			}
			if _, ok := supportQueries[ref]; !ok {
				return fmt.Errorf("job_monitoring.device_mappings[%d] references missing support_query: %s", index, ref)
			}
		}
	}
	for ruleIndex, rule := range parseJobMonitoringAggregationRules(config["aggregation_rules"]) {
		for actionIndex, action := range rule.Actions {
			if action.Op != "collect_device_identity" {
				continue
			}
			if _, ok := deviceMappings[action.DeviceMapping]; !ok {
				return fmt.Errorf("job_monitoring.aggregation_rules[%d].actions[%d].device_mapping is missing: %s", ruleIndex, actionIndex, action.DeviceMapping)
			}
		}
	}
	return nil
}

func validateJobMonitoringLabelAliasReferences(config map[string]any) error {
	aliases := jobMonitoringLabelAliases(config)
	var missing []string
	collectJobMonitoringLabelAliasReferences("", config, aliases, map[string]struct{}{}, &missing)
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("job_monitoring references undefined label_alias: %s", strings.Join(missing, ", "))
}

func collectJobMonitoringLabelAliasReferences(key string, value any, aliases map[string]string, seen map[string]struct{}, missing *[]string) {
	switch typed := value.(type) {
	case map[string]any:
		for childKey, child := range typed {
			collectJobMonitoringLabelAliasReferences(childKey, child, aliases, seen, missing)
		}
	case []any:
		for _, child := range typed {
			collectJobMonitoringLabelAliasReferences(key, child, aliases, seen, missing)
		}
	case string:
		if !jobMonitoringLabelReferenceKey(key) {
			return
		}
		text := strings.TrimSpace(typed)
		if !strings.HasPrefix(text, "$") {
			return
		}
		if _, ok := aliases[text]; ok {
			return
		}
		if _, ok := seen[text]; ok {
			return
		}
		seen[text] = struct{}{}
		*missing = append(*missing, text)
	}
}

func jobMonitoringLabelReferenceKey(key string) bool {
	switch strings.TrimSpace(key) {
	case "label", "labels", "label_candidates":
		return true
	default:
		return false
	}
}

func jobMonitoringConfiguredSortKeys(config map[string]any) map[string]struct{} {
	keys := map[string]struct{}{}
	for _, field := range parseJobMonitoringFieldDefinitions(config["fields"]) {
		addJobMonitoringReferenceKey(keys, field.Field)
		addJobMonitoringReferenceKey(keys, field.Key)
		addJobMonitoringReferenceKey(keys, field.VariableKey)
		addJobMonitoringReferenceKey(keys, field.SortKey)
	}
	for _, column := range parseJobMonitoringColumns(config["columns"]) {
		addJobMonitoringReferenceKey(keys, column.Key)
		addJobMonitoringReferenceKey(keys, column.VariableKey)
		addJobMonitoringReferenceKey(keys, column.SortKey)
	}
	for _, item := range parseJobMonitoringSortOptions(config["sort_options"]) {
		addJobMonitoringReferenceKey(keys, item.Value)
	}
	return keys
}

func addJobMonitoringReferenceKey(keys map[string]struct{}, value string) {
	value = strings.TrimSpace(value)
	if value == "" {
		return
	}
	keys[value] = struct{}{}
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
