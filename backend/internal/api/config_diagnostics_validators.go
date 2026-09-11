package api

import (
	"fmt"
	"strings"

	"ops-platform/backend/internal/models"
)

func (b *configDiagnosticsBuilder) validateDataSources(items []models.DataSource) {
	seen := map[string]struct{}{}
	for _, item := range items {
		key := diagnosticDefinitionKey(item.DefinitionKey, item.Name, item.ID)
		if strings.TrimSpace(item.DefinitionKey) == "" {
			b.addError("datasources", key, "definition_key is required", nil)
		} else if _, ok := seen[item.DefinitionKey]; ok {
			b.addError("datasources", item.DefinitionKey, "duplicate definition_key", nil)
		} else {
			seen[item.DefinitionKey] = struct{}{}
		}
		if strings.TrimSpace(item.Name) == "" {
			b.addError("datasources", key, "name is required", nil)
		}
		if strings.TrimSpace(item.Type) == "" {
			b.addError("datasources", key, "type is required", nil)
		}
		if strings.TrimSpace(item.URL) == "" {
			b.addError("datasources", key, "url is required", nil)
		}
		if len(item.Clusters) == 0 {
			b.addWarning("datasources", key, "data source is not bound to any cluster", nil)
		}
	}
}

func (b *configDiagnosticsBuilder) validateMetricTemplates(items []models.MetricTemplate, variableKeys map[string]struct{}) {
	seen := map[string]struct{}{}
	for _, item := range items {
		key := diagnosticDefinitionKey(item.DefinitionKey, item.Name, item.ID)
		if strings.TrimSpace(item.DefinitionKey) == "" {
			b.addError("metric-templates", key, "definition_key is required", nil)
		} else if _, ok := seen[item.DefinitionKey]; ok {
			b.addError("metric-templates", item.DefinitionKey, "duplicate definition_key", nil)
		} else {
			seen[item.DefinitionKey] = struct{}{}
		}
		if strings.TrimSpace(item.Name) == "" {
			b.addError("metric-templates", key, "name is required", nil)
		}
		if strings.TrimSpace(item.Type) == "" {
			b.addError("metric-templates", key, "type is required", nil)
		}
		b.validateVariableReferences("metric-templates", key, item.Config, variableKeys)
		b.validateMetricTemplateReadModel(key, item)
	}
}

func (b *configDiagnosticsBuilder) validateMetricTemplateReadModel(templateKey string, item models.MetricTemplate) {
	if !item.Enabled {
		return
	}
	switch strings.TrimSpace(item.Type) {
	case "node_health_table":
		columns, _ := item.Config["columns"].([]any)
		for index, raw := range columns {
			column, ok := jsonMap(raw)
			if !ok || strings.TrimSpace(stringFromMap(column, "source")) == "job_current" {
				continue
			}
			if strings.TrimSpace(stringFromMap(column, "variable_key")) == "" {
				b.addError("metric-templates", templateKey, "product monitoring column must reference a database read model", map[string]any{"path": "config.columns", "index": index})
			}
		}
	case "cluster_panel", "gpu_panel", "hardware_panel", "storage_panel", "node_panel":
		blocks, _ := item.Config["blocks"].([]any)
		for index, raw := range blocks {
			block, ok := jsonMap(raw)
			if !ok {
				continue
			}
			if strings.TrimSpace(stringFromMap(block, "data_source")) == "storage_quota" {
				continue
			}
			displayType := strings.TrimSpace(stringFromMap(block, "display_type"))
			if displayType == "table" {
				queries, _ := jsonMap(block["queries"])
				for queryKey, rawQuery := range queries {
					query, ok := jsonMap(rawQuery)
					if !ok || strings.TrimSpace(stringFromMap(query, "variable_key")) == "" {
						b.addError("metric-templates", templateKey, "product monitoring table query must reference a database variable", map[string]any{"path": "config.blocks.queries", "index": index, "query_key": queryKey})
					}
				}
				continue
			}
			if strings.TrimSpace(stringFromMap(block, "variable_key")) == "" {
				b.addError("metric-templates", templateKey, "product monitoring block must reference a database variable", map[string]any{"path": "config.blocks", "index": index})
			}
		}
	}
}

func (b *configDiagnosticsBuilder) validateMetricTemplateBindings(items []models.MetricTemplateBinding, templateIDs map[uint]models.MetricTemplate, clusterIDs map[uint]struct{}, nodeIDs map[uint]struct{}) {
	seen := map[string]struct{}{}
	for _, item := range items {
		key := diagnosticDefinitionKey(item.DefinitionKey, "", item.ID)
		if strings.TrimSpace(item.DefinitionKey) == "" {
			b.addError("metric-template-bindings", key, "definition_key is required", nil)
		} else if _, ok := seen[item.DefinitionKey]; ok {
			b.addError("metric-template-bindings", item.DefinitionKey, "duplicate definition_key", nil)
		} else {
			seen[item.DefinitionKey] = struct{}{}
		}
		if _, ok := templateIDs[item.TemplateID]; item.TemplateID == 0 || !ok {
			b.addError("metric-template-bindings", key, "template reference is missing or invalid", map[string]any{"template_id": item.TemplateID})
		}
		if !item.Enabled {
			continue
		}
		switch strings.TrimSpace(item.TargetType) {
		case "", "global":
		case "cluster":
			if item.ClusterID == nil || *item.ClusterID == 0 {
				b.addError("metric-template-bindings", key, "cluster target requires cluster_id", nil)
			} else if _, ok := clusterIDs[*item.ClusterID]; !ok {
				b.addError("metric-template-bindings", key, "cluster target references missing cluster", map[string]any{"cluster_id": *item.ClusterID})
			}
		case "node":
			if item.NodeID == nil || *item.NodeID == 0 {
				b.addError("metric-template-bindings", key, "node target requires node_id", nil)
			} else if _, ok := nodeIDs[*item.NodeID]; !ok {
				b.addError("metric-template-bindings", key, "node target references missing node", map[string]any{"node_id": *item.NodeID})
			}
		case "role":
			if strings.TrimSpace(item.Role) == "" {
				b.addError("metric-template-bindings", key, "role target requires role", nil)
			}
		default:
			b.addWarning("metric-template-bindings", key, "unknown target_type", map[string]any{"target_type": item.TargetType})
		}
	}
}

func (b *configDiagnosticsBuilder) validatePlatformVariables(items []models.PlatformVariable, dataSourceIDs map[uint]struct{}, templateIDs map[uint]models.MetricTemplate, variableKeys map[string]struct{}) {
	seen := map[string]struct{}{}
	storedQueries := map[string]string{}
	for _, item := range items {
		key := strings.TrimSpace(item.Key)
		if key == "" {
			key = diagnosticDefinitionKey(item.DefinitionKey, item.Name, item.ID)
		}
		if strings.TrimSpace(item.DefinitionKey) == "" {
			b.addWarning("platform-variables", key, "definition_key is empty", nil)
		}
		if strings.TrimSpace(item.Key) == "" {
			b.addError("platform-variables", key, "key is required", nil)
		} else if _, ok := seen[item.Key]; ok {
			b.addError("platform-variables", item.Key, "duplicate key", nil)
		} else {
			seen[item.Key] = struct{}{}
		}
		if strings.TrimSpace(item.SourceType) == "" {
			b.addError("platform-variables", key, "source_type is required", nil)
		}
		if strings.TrimSpace(item.ValueType) == "" {
			b.addError("platform-variables", key, "value_type is required", nil)
		}
		if _, err := normalizePlatformVariableSourceType(item.SourceType, item.Config); err != nil {
			b.addError("platform-variables", key, "source_type is invalid", map[string]any{"path": "source_type", "source_type": item.SourceType, "error": err.Error()})
		}
		if err := validatePlatformParameterSchema(ensureJSONB(item.Config)); err != nil {
			b.addError("platform-variables", key, "platform parameter schema is invalid", map[string]any{"path": "config", "error": err.Error()})
		} else {
			b.validatePlatformVariableSchemaDiagnostics(item)
		}
		if item.DataSourceID != nil {
			if _, ok := dataSourceIDs[*item.DataSourceID]; !ok {
				b.addError("platform-variables", key, "data_source_id references missing config data source", map[string]any{"data_source_id": *item.DataSourceID})
			}
		}
		if item.MetricTemplateID != nil {
			if _, ok := templateIDs[*item.MetricTemplateID]; !ok {
				b.addError("platform-variables", key, "metric_template_id references missing config template", map[string]any{"metric_template_id": *item.MetricTemplateID})
			}
		}
		b.validateEnabledMetricQuery(item)
		b.validatePlatformVariableNodeMetricSource(item)
		b.validatePlatformVariableStorageAuthority(item, storedQueries)
		b.validateVariableReferences("platform-variables", key, item.Config, variableKeys)
	}
}

func (b *configDiagnosticsBuilder) validatePlatformVariableNodeMetricSource(item models.PlatformVariable) {
	if !item.Enabled || item.Key == "datasource.discovery.node_ext" {
		return
	}
	for _, field := range []string{"query", "node_query"} {
		query := strings.TrimSpace(configString(item.Config, field, ""))
		if query == "" || !strings.Contains(query, "node_ext_") || strings.Contains(query, "$unified_") {
			continue
		}
		if !strings.Contains(query, "job=") && !strings.Contains(query, "job=~") && !strings.Contains(query, "job!~") {
			b.addError("platform-variables", item.Key, "node exporter query must select one canonical scrape channel", map[string]any{
				"path":           "config." + field,
				"recommendation": "select node-metrics-fast/slow/long/jobs explicitly to prevent duplicate series",
			})
		}
		if (strings.HasPrefix(item.Key, "node_ext.local_disk_") || item.Key == "node.detail.disk_busy_seconds_per_second") &&
			strings.Contains(query, "node_ext_node_disk_") && !strings.Contains(query, "device=~") {
			b.addError("platform-variables", item.Key, "local disk query must select whole physical devices", map[string]any{
				"path":           "config." + field,
				"recommendation": "exclude partitions and logical devices so disk I/O is not counted more than once",
			})
		}
	}
}

func (b *configDiagnosticsBuilder) validatePlatformVariableStorageAuthority(item models.PlatformVariable, storedQueries map[string]string) {
	if !item.Enabled {
		return
	}
	policy, policyConfigured := configMap(item.Config, "sample_policy")
	historyEnabled := configBool(policy, "history_enabled", false)
	cacheOnly := configBool(policy, "cache_only", false)
	// Keep this default identical to the sampler: a legacy history writer also
	// maintains latest, while disabling history does not implicitly create a
	// latest writer.
	latestEnabled := configBool(policy, "latest_enabled", historyEnabled && !cacheOnly)
	sourceKey := strings.TrimSpace(configString(item.Config, "source_variable_key", ""))
	if sourceKey != "" && (historyEnabled || !cacheOnly) {
		b.addError("platform-variables", item.Key, "compatibility alias must not persist an independent copy", map[string]any{
			"path":                "config.sample_policy",
			"source_variable_key": sourceKey,
			"required":            "history_enabled=false, cache_only=true (latest_enabled=false is recommended)",
		})
	}
	if policyConfigured && !cacheOnly && !historyEnabled && !latestEnabled {
		b.addError("platform-variables", item.Key, "enabled persistent variable has no storage projection", map[string]any{
			"path":     "config.sample_policy",
			"required": "enable latest_enabled or history_enabled, or mark the variable cache_only",
		})
	}
	if cacheOnly || (!historyEnabled && !latestEnabled) {
		return
	}
	if configString(item.Config, "display_type", "") == "table_metric" && latestEnabled {
		extractRule, _ := configMap(item.Config, "extract_rule")
		subjectKey := configString(extractRule, "subject_key", "")
		if rowKeys, ok := item.Config["row_key"].([]any); ok {
			for _, rawKey := range rowKeys {
				rowKey := strings.TrimSpace(fmt.Sprint(rawKey))
				if rowKey != "" && !strings.Contains(subjectKey, "{{labels."+rowKey+"}}") {
					b.addError("platform-variables", item.Key, "table latest identity must include every row key", map[string]any{"path": "config.extract_rule.subject_key", "missing_row_key": rowKey})
				}
			}
		}
	}
	query := strings.Join(strings.Fields(configString(item.Config, "query", "")), " ")
	if query == "" {
		return
	}
	identity := strings.Join([]string{strings.TrimSpace(item.SourceType), strings.TrimSpace(configString(item.Config, "runtime_type", "")), strings.TrimSpace(configString(item.Config, "subject_type", "")), query}, "\x00")
	if authority, exists := storedQueries[identity]; exists && authority != item.Key {
		b.addWarning("platform-variables", item.Key, "identical query has more than one persistent writer", map[string]any{
			"path":           "config.sample_policy",
			"other_key":      authority,
			"recommendation": "choose one authoritative key and make aliases cache_only",
		})
		return
	}
	storedQueries[identity] = item.Key
}

func (b *configDiagnosticsBuilder) validateEnabledMetricQuery(item models.PlatformVariable) {
	if !item.Enabled {
		return
	}
	if configString(item.Config, "parameter_kind", "") != "metric_query" {
		return
	}
	key := strings.TrimSpace(item.Key)
	if configString(item.Config, "query", "") == "" {
		b.addError("platform-variables", key, "enabled metric_query requires config.query", map[string]any{"path": "config.query"})
	}
	if configString(item.Config, "runtime_type", "") == "" {
		b.addError("platform-variables", key, "enabled metric_query requires config.runtime_type", map[string]any{"path": "config.runtime_type"})
	}
	if configString(item.Config, "subject_type", "") == "" {
		b.addError("platform-variables", key, "enabled metric_query requires config.subject_type", map[string]any{"path": "config.subject_type"})
	}

	// config.kind is only required by job-monitoring aggregation dispatch.
	if configString(item.Config, "runtime_type", "") == "job_monitoring" &&
		configString(item.Config, "subject_type", "") == "job" &&
		configString(item.Config, "kind", "") == "" {
		b.addError("platform-variables", key, "enabled job_monitoring metric_query requires config.kind", map[string]any{"path": "config.kind"})
	}
}

func (b *configDiagnosticsBuilder) validateAlertRules(items []models.AlertRule, dataSourceIDs map[uint]struct{}, variableKeys map[string]struct{}, clusterIDs map[uint]struct{}, nodeIDs map[uint]struct{}) {
	seen := map[string]struct{}{}
	for _, item := range items {
		key := diagnosticDefinitionKey(item.DefinitionKey, item.Key, item.ID)
		if strings.TrimSpace(item.DefinitionKey) == "" {
			b.addError("alert-rules", key, "definition_key is required", nil)
		} else if _, ok := seen[item.DefinitionKey]; ok {
			b.addError("alert-rules", item.DefinitionKey, "duplicate definition_key", nil)
		} else {
			seen[item.DefinitionKey] = struct{}{}
		}
		if !item.Enabled {
			continue
		}
		if item.DataSourceID != nil {
			if _, ok := dataSourceIDs[*item.DataSourceID]; !ok {
				b.addError("alert-rules", key, "data_source_id references missing config data source", map[string]any{"data_source_id": *item.DataSourceID})
			}
		}
		if item.Variable != nil {
			if _, ok := variableKeys[item.Variable.Key]; !ok {
				b.addError("alert-rules", key, "variable reference is missing", map[string]any{"variable_key": item.Variable.Key})
			}
		}
		if item.ClusterID != nil {
			if _, ok := clusterIDs[*item.ClusterID]; !ok {
				b.addError("alert-rules", key, "cluster_id references missing cluster", map[string]any{"cluster_id": *item.ClusterID})
			}
		}
		if item.NodeID != nil {
			if _, ok := nodeIDs[*item.NodeID]; !ok {
				b.addError("alert-rules", key, "node_id references missing node", map[string]any{"node_id": *item.NodeID})
			}
		}
		if item.RuleType != "job_idle_window" && strings.TrimSpace(item.Query) == "" && item.VariableID == nil {
			b.addWarning("alert-rules", key, "enabled alert rule has neither query nor variable reference", nil)
		}
	}
}
