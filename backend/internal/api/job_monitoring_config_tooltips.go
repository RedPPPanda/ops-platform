package api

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
