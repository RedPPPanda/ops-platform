package jobs

import (
	"context"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/models"
)

type builtinTaskHandler struct {
	taskType       string
	manifest       extensions.Manifest
	normalize      func(models.JSONB) (models.JSONB, error)
	execute        func(context.Context, models.JSONB) (taskRunResult, error)
	dependencyKeys func(models.JSONB) []string
}

func (handler builtinTaskHandler) Type() string { return handler.taskType }

func (handler builtinTaskHandler) Manifest() extensions.Manifest { return handler.manifest }

func (handler builtinTaskHandler) Normalize(config models.JSONB) (models.JSONB, error) {
	return handler.normalize(config)
}

func (handler builtinTaskHandler) Execute(ctx context.Context, request extensions.TaskRequest) (extensions.TaskResult, error) {
	result, err := handler.execute(ctx, request.Config)
	return extensions.TaskResult{Message: result.Message, Status: result.Status, Details: result.Details}, err
}

func (handler builtinTaskHandler) DependencyKeys(config models.JSONB) []string {
	if handler.dependencyKeys != nil {
		return handler.dependencyKeys(config)
	}
	return append([]string(nil), handler.manifest.Dependencies...)
}

var taskHandlerRegistry = buildTaskHandlerRegistry()

// RegisterTaskHandler lets a built-in extension module add a task without
// modifying the scheduler's execution switch. Registration should happen
// during application bootstrap, before scheduled tasks are started.
func RegisterTaskHandler(handler extensions.TaskHandler) error {
	return taskHandlerRegistry.Register(handler)
}

func ListTaskHandlers() []extensions.TaskHandler {
	return taskHandlerRegistry.List()
}

func buildTaskHandlerRegistry() *extensions.TaskRegistry {
	registry := extensions.NewTaskRegistry()
	register := func(taskType, extensionKey, label string, dependencies, capabilities []string, normalize func(models.JSONB) (models.JSONB, error), execute func(context.Context, models.JSONB) (taskRunResult, error)) {
		manifest := extensions.Manifest{
			ContractVersion: extensions.ContractVersion,
			Key:             extensionKey,
			Version:         "1.0.0",
			Name:            label,
			Runtime:         extensions.RuntimeBuiltin,
			Provider:        taskType,
			Capabilities:    append([]string{}, capabilities...),
			Dependencies:    append([]string{}, dependencies...),
		}
		if err := registry.Register(builtinTaskHandler{taskType: taskType, manifest: manifest, normalize: normalize, execute: execute}); err != nil {
			panic(err)
		}
	}

	register(TaskPrometheusStatusSync, "builtin.prometheus-status-sync", "Prometheus 状态同步", []string{"datasources"}, nil, normalizePrometheusStatusSyncConfig, syncPrometheusStatus)
	register(TaskMonitoringCacheWarm, "builtin.monitoring-cache-warmup", "监控缓存预热", []string{"datasources", "metric_templates", "metric_template_bindings", "platform_variables"}, nil, normalizeMonitoringCacheWarmConfig, warmMonitoringCache)
	register(TaskPlatformVariableSample, "builtin.platform-variable-sampling", "平台变量采样", []string{"datasources", "platform_variables"}, nil, normalizePlatformVariableSampleConfig, samplePlatformVariables)
	register(TaskPlatformVariableMaint, "builtin.platform-variable-maintenance", "平台变量维护", []string{"platform_variables"}, nil, normalizePlatformVariableMaintenanceConfig, maintainPlatformVariables)
	register(TaskJobMonitoringArchive, "builtin.job-monitoring-archive", "作业监控归档", []string{"datasources", "metric_templates", "metric_template_bindings", "platform_variables"}, nil, normalizeJobMonitoringArchiveConfig, archiveJobMonitoring)
	register(TaskJobAccountingArchive, "builtin.job-accounting-archive", "作业 Accounting 归档", []string{"datasources", "platform_variables"}, nil, normalizeJobMonitoringArchiveConfig, archiveJobAccounting)
	register(TaskJobHistoryBackfill, "builtin.job-history-backfill", "作业历史补采", []string{"datasources", "platform_variables"}, nil, normalizeJobMonitoringArchiveConfig, backfillJobHistory)
	register(TaskJobArchiveCleanup, "builtin.job-archive-cleanup", "作业归档清理", nil, nil, normalizeJobMonitoringArchiveConfig, cleanupJobArchive)
	register(TaskStorageQuotaArchive, "builtin.storage-quota-archive", "存储配额归档", []string{"datasources", "platform_variables"}, []string{"storage.quota.read"}, normalizeStorageQuotaArchiveConfig, archiveStorageQuotas)
	// Alert features are executed through the generic extension_evaluation
	// runtime. The legacy task types remain constants for compatibility with
	// historical API references, but are deliberately not registered as active
	// schedulable handlers.
	if err := registry.Register(builtinTaskHandler{
		taskType: TaskExtensionEvaluation,
		manifest: extensions.Manifest{
			ContractVersion: extensions.ContractVersion,
			Key:             "extension-platform-runtime",
			Version:         "1.0.0",
			Name:            "公共扩展评估运行时",
			Runtime:         extensions.RuntimeBuiltin,
			Provider:        "builtin.extension_evaluation",
			Capabilities:    []string{"state.store", "notification.send"},
		},
		normalize: normalizeExtensionEvaluationConfig,
		execute:   evaluateConfiguredExtension,
		dependencyKeys: func(config models.JSONB) []string {
			return taskSectionStringList(config, "dependency_keys")
		},
	}); err != nil {
		panic(err)
	}
	register(TaskUserLoginArchive, "builtin.user-login-archive", "用户登录审计归档", []string{"datasources"}, nil, normalizeUserLoginArchiveConfig, archiveUserLogins)
	register(TaskAlertRuleEvaluation, "builtin.alert-rule-evaluation", "告警规则评估", []string{"datasources", "platform_variables", "alert_rules"}, []string{"alert.read"}, normalizeAlertRuleEvaluationConfig, evaluateAlertRules)
	register(TaskAlertNotification, "builtin.alert-notification-dispatch", "告警通知分发", []string{"alert_notifications"}, []string{"alert.read", "notification.send"}, normalizeAlertNotificationConfig, dispatchAlertNotifications)
	register(TaskUserEmailSync, "builtin.user-email-sync", "用户邮箱同步", nil, []string{"user.email.lookup"}, normalizeUserEmailSyncConfig, syncUserEmails)
	register(TaskMonitorDefinitionDualRead, "builtin.monitor-definition-dual-read", "指标定义双读巡检", []string{"datasources"}, nil, normalizeMonitorDefinitionDualReadConfig, runMonitorDefinitionDualRead)
	register(TaskMonitorDefinitionCollect, "builtin.monitor-definition-collect", "指标定义数据采集", []string{"datasources"}, nil, normalizeMonitorDefinitionCollectConfig, runMonitorDefinitionCollect)
	return registry
}
