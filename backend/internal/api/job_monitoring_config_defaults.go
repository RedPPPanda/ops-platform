package api

func parseJobMonitoringColumns(raw any) []JobMonitoringColumn {
	items, ok := raw.([]any)
	if !ok || len(items) == 0 {
		return nil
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
	return columns
}
