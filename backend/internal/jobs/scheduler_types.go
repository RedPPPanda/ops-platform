package jobs

import (
	"regexp"
	"sync"
	"time"

	"ops-platform/backend/internal/models"
)

const (
	TaskPrometheusStatusSync      = "prometheus_status_sync"
	TaskMonitoringCacheWarm       = "monitoring_cache_warmup"
	TaskPlatformVariableSample    = "platform_variable_sampling"
	TaskPlatformVariableMaint     = "platform_variable_maintenance"
	TaskJobMonitoringArchive      = "job_monitoring_archive"
	TaskJobAccountingArchive      = "job_accounting_archive"
	TaskJobHistoryBackfill        = "job_history_backfill"
	TaskJobArchiveCleanup         = "job_archive_cleanup"
	TaskStorageQuotaArchive       = "storage_quota_archive"
	TaskStorageQuotaAlert         = "storage_quota_alert"
	TaskSlurmOOMRiskAlert         = "slurm_oom_risk_alert"
	TaskJobHealthAlert            = "job_health_alert"
	TaskExtensionEvaluation       = "extension_evaluation"
	TaskUserLoginArchive          = "user_login_archive"
	TaskAlertRuleEvaluation       = "alert_rule_evaluation"
	TaskAlertNotification         = "alert_notification_dispatch"
	TaskUserEmailSync             = "user_email_sync"
	TaskMonitorDefinitionDualRead = "monitor_definition_dual_read"
	TaskMonitorDefinitionCollect  = "monitor_definition_collect"
)

var runningTasks sync.Map

var metricVariablePattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}|\$([A-Za-z_][A-Za-z0-9_]*)`)

type TaskUpdateRequest struct {
	Key             string       `json:"key"`
	Name            string       `json:"name"`
	Type            string       `json:"type"`
	Enabled         bool         `json:"enabled"`
	IntervalSeconds int          `json:"interval_seconds"`
	Config          models.JSONB `json:"config"`
}

type TaskConfigPackage struct {
	Items []TaskUpdateRequest `json:"items"`
}

type TaskValidationResponse struct {
	Valid            bool         `json:"valid"`
	Error            string       `json:"error,omitempty"`
	NormalizedConfig models.JSONB `json:"normalized_config,omitempty"`
	Task             any          `json:"task,omitempty"`
}

type ScheduledTaskView struct {
	ID              uint                   `json:"id"`
	Key             string                 `json:"key"`
	Name            string                 `json:"name"`
	Type            string                 `json:"type"`
	Enabled         bool                   `json:"enabled"`
	IntervalSeconds int                    `json:"interval_seconds"`
	Config          models.JSONB           `json:"config"`
	Dependencies    []TaskDependencyStatus `json:"dependencies"`
	Status          string                 `json:"status"`
	LastStartedAt   *time.Time             `json:"last_started_at"`
	LastFinishedAt  *time.Time             `json:"last_finished_at"`
	LastDurationMS  int64                  `json:"last_duration_ms"`
	LastMessage     string                 `json:"last_message"`
	LastError       string                 `json:"last_error"`
	LastDetails     models.JSONB           `json:"last_details"`
	RunCount        int64                  `json:"run_count"`
	FailCount       int64                  `json:"fail_count"`
	CreatedAt       time.Time              `json:"created_at"`
	UpdatedAt       time.Time              `json:"updated_at"`
}

type TaskDependencyStatus struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Items     int64  `json:"items"`
	LastError string `json:"last_error,omitempty"`
	Blocking  bool   `json:"blocking"`
}

type taskRunResult struct {
	Message string
	Status  string
	Details models.JSONB
}

type prometheusQueryResponse struct {
	Status string `json:"status"`
	Data   struct {
		Result []prometheusQueryResult `json:"result"`
	} `json:"data"`
	Error string `json:"error"`
}

type prometheusQueryResult struct {
	Metric map[string]string `json:"metric"`
	Value  []any             `json:"value"`
}
