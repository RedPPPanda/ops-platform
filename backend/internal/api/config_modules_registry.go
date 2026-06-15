package api

import (
	"strings"

	"ops-platform/backend/internal/models"
)

func init() {
	registerConfigProjection(configProjectionProjector{
		Key:       "datasources",
		Title:     "数据源",
		Directory: "datasources",
		Visible:   true,
		SyncScope: "datasources",
		Sync:      syncDataSourceConfigProjectionWithForce,
		Count: func() int64 {
			return countConfigProjectionItems(&models.DataSource{}, "definition_source = ?", dataSourceDefinitionSource)
		},
		Diagnose: func(ctx *configDiagnosticsContext) {
			ctx.builder.validateDataSources(ctx.dataSources)
		},
	})
	registerConfigProjection(configProjectionProjector{
		Key:       "metric_templates",
		Title:     "指标模板",
		Directory: "metric-templates",
		Visible:   true,
		SyncScope: "metric_templates",
		Sync:      syncMetricTemplateConfigProjectionWithForce,
		Count: func() int64 {
			return countConfigProjectionItems(&models.MetricTemplate{}, "definition_source = ?", metricTemplateDefinitionSource)
		},
		Diagnose: func(ctx *configDiagnosticsContext) {
			ctx.builder.validateMetricTemplates(ctx.templates, ctx.variableKeys)
			ctx.builder.validateTemplateConfigReferences(ctx.templates, ctx.templateKeys)
		},
	})
	registerConfigProjection(configProjectionProjector{
		Key:          "metric_template_bindings",
		Title:        "指标模板绑定",
		Directory:    "metric-template-bindings",
		Visible:      true,
		SyncScope:    "metric_template_bindings",
		Dependencies: []string{"metric_templates"},
		Sync:         syncMetricTemplateBindingConfigProjectionWithForce,
		Count: func() int64 {
			return countConfigProjectionItems(&models.MetricTemplateBinding{}, "definition_source = ?", metricTemplateBindingDefinitionSource)
		},
		Diagnose: func(ctx *configDiagnosticsContext) {
			ctx.builder.validateMetricTemplateBindings(ctx.bindings, ctx.templateIDs, ctx.clusterIDs, ctx.nodeIDs)
			ctx.builder.validateBindingTemplateKeyReferences(ctx.bindings, ctx.templateKeys)
		},
	})
	registerConfigProjection(configProjectionProjector{
		Key:          "platform_variables",
		Title:        "平台变量",
		Directory:    "platform-variables",
		Visible:      true,
		SyncScope:    "platform_variables",
		Dependencies: []string{"datasources", "metric_templates"},
		Sync:         syncPlatformVariableConfigProjectionWithForce,
		Count: func() int64 {
			return countConfigProjectionItems(&models.PlatformVariable{}, "definition_source = ?", platformVariableDefinitionSource)
		},
		Diagnose: func(ctx *configDiagnosticsContext) {
			ctx.builder.validatePlatformVariables(ctx.variables, ctx.dataSourceIDs, ctx.templateIDs, ctx.variableKeys)
			ctx.builder.validateJobMonitoringVariables(ctx.variables, ctx.templates, ctx.variableKeys, ctx.variablesByKey)
		},
	})
	registerConfigProjection(configProjectionProjector{
		Key:          "alert_rules",
		Title:        "告警规则",
		Directory:    "alert-rules",
		Visible:      true,
		SyncScope:    "alert_rules",
		Dependencies: []string{"datasources", "platform_variables"},
		Sync:         syncAlertRuleConfigProjectionWithForce,
		Count: func() int64 {
			return countConfigProjectionItems(&models.AlertRule{}, "definition_source = ?", alertRuleDefinitionSource)
		},
		Diagnose: func(ctx *configDiagnosticsContext) {
			ctx.builder.validateAlertRules(ctx.alertRules, ctx.dataSourceIDs, ctx.variableKeys, ctx.clusterIDs, ctx.nodeIDs)
		},
	})
	registerConfigProjection(configProjectionProjector{
		Key:          "alert_notifications",
		Title:        "告警通知",
		Directory:    "alert-channels, alert-notification-policies",
		Visible:      false,
		SyncScope:    "alert_notifications",
		Children:     []string{"alert_notification_channels", "alert_notification_policies"},
		Dependencies: []string{"alert_rules"},
		Sync:         syncAlertNotificationConfigProjectionWithForce,
		Count: func() int64 {
			return countConfigProjectionItems(&models.AlertNotificationChannel{}, "definition_source = ?", alertNotificationDefinitionSource) +
				countConfigProjectionItems(&models.AlertNotificationPolicy{}, "definition_source = ?", alertNotificationDefinitionSource)
		},
		Diagnose: func(ctx *configDiagnosticsContext) {},
	})
	registerConfigProjection(configProjectionProjector{
		Key:           "alert_notification_channels",
		Title:         "告警通知通道",
		Directory:     "alert-channels",
		Visible:       true,
		SyncScope:     "alert_notifications",
		DiagnosticKey: "alert_notifications",
		Dependencies:  []string{"alert_rules"},
		Sync:          syncAlertNotificationConfigProjectionWithForce,
		Count: func() int64 {
			return countConfigProjectionItems(&models.AlertNotificationChannel{}, "definition_source = ?", alertNotificationDefinitionSource)
		},
	})
	registerConfigProjection(configProjectionProjector{
		Key:           "alert_notification_policies",
		Title:         "告警通知策略",
		Directory:     "alert-notification-policies",
		Visible:       true,
		SyncScope:     "alert_notifications",
		DiagnosticKey: "alert_notifications",
		Dependencies:  []string{"alert_rules", "alert_notification_channels"},
		Sync:          syncAlertNotificationConfigProjectionWithForce,
		Count: func() int64 {
			return countConfigProjectionItems(&models.AlertNotificationPolicy{}, "definition_source = ?", alertNotificationDefinitionSource)
		},
	})
	configProjectionSyncAllOrder = []string{
		"datasources",
		"metric_templates",
		"metric_template_bindings",
		"platform_variables",
		"alert_rules",
		"alert_notifications",
	}
}

func registerConfigProjection(projector configProjectionProjector) {
	if projector.Key == "" {
		return
	}
	if strings.TrimSpace(projector.SyncScope) == "" {
		projector.SyncScope = projector.Key
	}
	if strings.TrimSpace(projector.DiagnosticKey) == "" {
		projector.DiagnosticKey = projector.Key
	}
	configProjectionRegistry[projector.Key] = projector
	configProjectionStatusEntries[projector.Key] = configProjectionStatusEntry{
		Key:       projector.Key,
		Title:     projector.Title,
		Directory: projector.Directory,
	}
	if projector.Visible {
		configProjectionVisibleOrder = append(configProjectionVisibleOrder, projector.Key)
	}
	if projector.Diagnose != nil {
		configProjectionDiagnosticOrder = append(configProjectionDiagnosticOrder, projector.Key)
	}
}

func configModuleMetadataItems() []ConfigModuleMetadata {
	keys := make([]string, 0, len(configProjectionVisibleOrder)+len(configProjectionSyncAllOrder))
	seen := map[string]struct{}{}
	for _, key := range configProjectionVisibleOrder {
		keys = append(keys, key)
		seen[key] = struct{}{}
	}
	for _, key := range configProjectionSyncAllOrder {
		if _, ok := seen[key]; ok {
			continue
		}
		keys = append(keys, key)
		seen[key] = struct{}{}
	}
	result := make([]ConfigModuleMetadata, 0, len(keys))
	for _, key := range keys {
		projector, ok := configProjectionRegistry[key]
		if !ok {
			continue
		}
		result = append(result, configModuleMetadata(projector))
	}
	return result
}

func configModuleMetadata(projector configProjectionProjector) ConfigModuleMetadata {
	return ConfigModuleMetadata{
		Key:           projector.Key,
		Title:         projector.Title,
		Directory:     projector.Directory,
		Visible:       projector.Visible,
		CanSync:       projector.Sync != nil,
		CanDiagnose:   projector.Diagnose != nil,
		SyncScope:     projector.SyncScope,
		DiagnosticKey: projector.DiagnosticKey,
		Children:      append([]string{}, projector.Children...),
		Dependencies:  append([]string{}, projector.Dependencies...),
	}
}
