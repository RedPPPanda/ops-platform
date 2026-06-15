package api

func jobMonitoringAggregationRuleMap(rules []JobMonitoringAggregationRule) map[string]JobMonitoringAggregationRule {
	result := map[string]JobMonitoringAggregationRule{}
	for _, rule := range rules {
		if rule.InputVariable != "" {
			result[rule.InputVariable] = rule
		}
		if rule.Kind != "" {
			result[rule.Kind] = rule
		}
	}
	return result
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
		if field.SortKey != "" {
			result[field.SortKey] = field
		}
	}
	return result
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

func jobMonitoringDeviceMappingMap(mappings []JobMonitoringDeviceMapping) map[string]JobMonitoringDeviceMapping {
	result := map[string]JobMonitoringDeviceMapping{}
	for _, mapping := range mappings {
		if mapping.Key == "" {
			continue
		}
		result[mapping.Key] = mapping
	}
	return result
}
