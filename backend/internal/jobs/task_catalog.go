package jobs

import (
	"net/http"

	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

type ScheduledTaskTypeMetadata struct {
	Type                   string                 `json:"type"`
	Label                  string                 `json:"label"`
	DefaultIntervalSeconds int                    `json:"default_interval_seconds"`
	DefaultConfig          models.JSONB           `json:"default_config"`
	DefaultSource          string                 `json:"default_source"`
	Dependencies           []TaskDependencyStatus `json:"dependencies"`
}

type taskTypeDefinition struct {
	Type                   string
	Label                  string
	DefaultIntervalSeconds int
	DefaultConfig          func() models.JSONB
	Dependencies           []string
}

var taskTypeDefinitions = []taskTypeDefinition{
	{Type: TaskPrometheusStatusSync, Label: "Prometheus 状态同步", DefaultIntervalSeconds: 60, DefaultConfig: defaultPrometheusStatusSyncConfig, Dependencies: []string{"datasources"}},
	{Type: TaskMonitoringCacheWarm, Label: "监控缓存预热", DefaultIntervalSeconds: 60, DefaultConfig: defaultMonitoringCacheWarmConfig, Dependencies: []string{"datasources", "metric_templates", "metric_template_bindings", "platform_variables"}},
	{Type: TaskPlatformVariableSample, Label: "平台变量采样", DefaultIntervalSeconds: 60, DefaultConfig: defaultPlatformVariableSampleConfig, Dependencies: []string{"datasources", "platform_variables"}},
	{Type: TaskPlatformVariableMaint, Label: "平台变量维护", DefaultIntervalSeconds: 300, DefaultConfig: defaultPlatformVariableMaintenanceConfig, Dependencies: []string{"platform_variables"}},
	{Type: TaskJobMonitoringArchive, Label: "作业监控归档", DefaultIntervalSeconds: 60, DefaultConfig: defaultJobMonitoringArchiveConfig, Dependencies: []string{"datasources", "metric_templates", "metric_template_bindings", "platform_variables"}},
	{Type: TaskJobAccountingArchive, Label: "作业 Accounting 归档", DefaultIntervalSeconds: 300, DefaultConfig: defaultJobAccountingArchiveConfig, Dependencies: []string{"datasources", "platform_variables"}},
	{Type: TaskJobHistoryBackfill, Label: "作业历史补采", DefaultIntervalSeconds: 600, DefaultConfig: defaultJobHistoryBackfillConfig, Dependencies: []string{"datasources", "platform_variables"}},
	{Type: TaskJobArchiveCleanup, Label: "作业归档清理", DefaultIntervalSeconds: 3600, DefaultConfig: defaultJobArchiveCleanupConfig},
	{Type: TaskStorageQuotaArchive, Label: "存储配额归档", DefaultIntervalSeconds: 300, DefaultConfig: defaultStorageQuotaArchiveConfig, Dependencies: []string{"datasources", "platform_variables"}},
	{Type: TaskUserLoginArchive, Label: "用户登录审计归档", DefaultIntervalSeconds: 300, DefaultConfig: defaultUserLoginArchiveConfig, Dependencies: []string{"datasources"}},
	{Type: TaskAlertRuleEvaluation, Label: "告警规则评估", DefaultIntervalSeconds: 60, DefaultConfig: defaultAlertRuleEvaluationConfig, Dependencies: []string{"datasources", "platform_variables", "alert_rules"}},
	{Type: TaskAlertNotification, Label: "告警通知分发", DefaultIntervalSeconds: 60, DefaultConfig: defaultAlertNotificationConfig, Dependencies: []string{"alert_notifications"}},
	{Type: TaskUserEmailSync, Label: "用户邮箱同步", DefaultIntervalSeconds: 21600, DefaultConfig: defaultUserEmailSyncTaskConfig},
	{Type: TaskExtensionEvaluation, Label: "扩展平台评估", DefaultIntervalSeconds: 300, DefaultConfig: defaultExtensionEvaluationConfig},
}

func ListTaskTypes(c *gin.Context) {
	items := scheduledTaskTypeMetadataItems()
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

func scheduledTaskTypeMetadataItems() []ScheduledTaskTypeMetadata {
	configDefaults := loadScheduledTaskTypeConfigDefaults()
	items := make([]ScheduledTaskTypeMetadata, 0, len(taskTypeDefinitions))
	for _, definition := range taskTypeDefinitions {
		items = append(items, scheduledTaskTypeMetadata(definition, configDefaults))
	}
	return items
}

func scheduledTaskTypeMetadata(definition taskTypeDefinition, configDefaults map[string]TaskUpdateRequest) ScheduledTaskTypeMetadata {
	var config models.JSONB
	source := "code"
	interval := definition.DefaultIntervalSeconds
	if item, ok := configDefaults[definition.Type]; ok {
		config = item.Config
		if item.IntervalSeconds >= 30 {
			interval = item.IntervalSeconds
		}
		source = "config"
	}
	if definition.DefaultConfig != nil {
		if config == nil {
			config = definition.DefaultConfig()
		}
	}
	return ScheduledTaskTypeMetadata{
		Type:                   definition.Type,
		Label:                  definition.Label,
		DefaultIntervalSeconds: interval,
		DefaultConfig:          config,
		DefaultSource:          source,
		Dependencies:           taskDependencyStatusesForKeys(definition.Dependencies),
	}
}

func taskTypeDefinitionFor(taskType string) (taskTypeDefinition, bool) {
	for _, definition := range taskTypeDefinitions {
		if definition.Type == taskType {
			return definition, true
		}
	}
	return taskTypeDefinition{}, false
}

func supportedTaskType(taskType string) bool {
	_, ok := taskTypeDefinitionFor(taskType)
	return ok
}

func loadScheduledTaskTypeConfigDefaults() map[string]TaskUpdateRequest {
	items, err := loadScheduledTaskPackageFile()
	if err != nil {
		return map[string]TaskUpdateRequest{}
	}
	result := make(map[string]TaskUpdateRequest, len(items))
	for _, item := range items {
		if !supportedTaskType(item.Type) {
			continue
		}
		if _, exists := result[item.Type]; exists {
			continue
		}
		result[item.Type] = item
	}
	return result
}
