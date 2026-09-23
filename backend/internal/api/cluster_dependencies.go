package api

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

type ClusterDependency struct {
	Resource string `json:"resource"`
	Count    int64  `json:"count"`
}

type clusterDependencySpec struct {
	table    string
	resource string
	model    func() any
}

// Every model below is part of the current AutoMigrate set and has a direct
// cluster_id column. We check all of them before deletion, including tables
// whose older schema may not have created a database FK, so a deletion cannot
// leave cluster-scoped runtime or historical records orphaned.
var clusterDependencySpecs = []clusterDependencySpec{
	{table: "nodes", resource: "节点", model: func() any { return &models.Node{} }},
	{table: "data_source_clusters", resource: "数据源绑定", model: func() any { return &models.DataSourceCluster{} }},
	{table: "metric_template_bindings", resource: "监控模板绑定", model: func() any { return &models.MetricTemplateBinding{} }},
	{table: "alert_rules", resource: "告警规则", model: func() any { return &models.AlertRule{} }},
	{table: "platform_variable_samples", resource: "平台变量历史采样", model: func() any { return &models.PlatformVariableSample{} }},
	{table: "platform_variable_latest_samples", resource: "平台变量最新采样", model: func() any { return &models.PlatformVariableLatestSample{} }},
	{table: "alert_rule_states", resource: "告警规则状态", model: func() any { return &models.AlertRuleState{} }},
	{table: "alert_events", resource: "告警事件", model: func() any { return &models.AlertEvent{} }},
	{table: "alert_event_histories", resource: "告警事件历史", model: func() any { return &models.AlertEventHistory{} }},
	{table: "extension_states", resource: "扩展运行状态", model: func() any { return &models.ExtensionState{} }},
	{table: "extension_state_archives", resource: "扩展状态历史", model: func() any { return &models.ExtensionStateArchive{} }},
	{table: "extension_shadow_validations", resource: "扩展影子校验记录", model: func() any { return &models.ExtensionShadowValidation{} }},
	{table: "extension_notification_outcomes", resource: "扩展通知结果", model: func() any { return &models.ExtensionNotificationOutcome{} }},
	{table: "extension_shadow_supplement_observations", resource: "扩展诊断观测", model: func() any { return &models.ExtensionShadowSupplementObservation{} }},
	{table: "job_accounting_reconciliation_cursors", resource: "作业对账游标", model: func() any { return &models.JobAccountingReconciliationCursor{} }},
	{table: "job_currents", resource: "当前作业", model: func() any { return &models.JobCurrent{} }},
	{table: "job_events", resource: "作业事件", model: func() any { return &models.JobEvent{} }},
	{table: "job_histories", resource: "作业历史", model: func() any { return &models.JobHistory{} }},
	{table: "job_history_samples", resource: "作业历史采样", model: func() any { return &models.JobHistorySample{} }},
	{table: "job_node_history_samples", resource: "作业节点历史采样", model: func() any { return &models.JobNodeHistorySample{} }},
	{table: "job_resource_hourly_rollups", resource: "作业资源小时汇总", model: func() any { return &models.JobResourceHourlyRollup{} }},
	{table: "job_node_resource_hourly_rollups", resource: "作业节点资源小时汇总", model: func() any { return &models.JobNodeResourceHourlyRollup{} }},
	{table: "storage_quota_samples", resource: "存储配额采样", model: func() any { return &models.StorageQuotaSample{} }},
	{table: "storage_quota_alert_states", resource: "存储配额告警状态", model: func() any { return &models.StorageQuotaAlertState{} }},
	{table: "slurm_oom_risk_alert_states", resource: "作业内存风险状态", model: func() any { return &models.SlurmOOMRiskAlertState{} }},
	{table: "user_login_snapshots", resource: "登录审计快照", model: func() any { return &models.UserLoginSnapshot{} }},
	{table: "user_login_sessions", resource: "登录会话记录", model: func() any { return &models.UserLoginSession{} }},
}

func collectClusterDependencies(db *gorm.DB, clusterID uint) ([]ClusterDependency, error) {
	return collectClusterDependenciesWithCheckers(
		func(spec clusterDependencySpec) (bool, error) {
			return clusterDependencyTableExists(db, spec.table)
		},
		func(spec clusterDependencySpec) (int64, error) {
			var count int64
			if err := db.Model(spec.model()).Where("cluster_id = ?", clusterID).Count(&count).Error; err != nil {
				return 0, err
			}
			return count, nil
		},
	)
}

type clusterDependencyTableChecker func(clusterDependencySpec) (bool, error)
type clusterDependencyCounter func(clusterDependencySpec) (int64, error)

// clusterDependencyTableExists deliberately uses a query that returns both the
// existence result and any metadata-query error. GORM's Migrator.HasTable only
// returns bool and can therefore turn a failed metadata query into false.
func clusterDependencyTableExists(db *gorm.DB, table string) (bool, error) {
	if db == nil {
		return false, errors.New("database connection is nil")
	}
	if strings.TrimSpace(table) == "" {
		return false, errors.New("dependency table name is empty")
	}

	var exists bool
	if err := db.Raw("SELECT to_regclass(?) IS NOT NULL", table).Scan(&exists).Error; err != nil {
		return false, fmt.Errorf("check dependency table %q: %w", table, err)
	}
	return exists, nil
}

func collectClusterDependenciesWithCounter(counter func(clusterDependencySpec) (int64, error)) ([]ClusterDependency, error) {
	return collectClusterDependenciesWithCheckers(
		func(clusterDependencySpec) (bool, error) { return true, nil },
		counter,
	)
}

func collectClusterDependenciesWithCheckers(tableExists clusterDependencyTableChecker, counter clusterDependencyCounter) ([]ClusterDependency, error) {
	if tableExists == nil {
		return nil, errors.New("dependency table checker is nil")
	}
	if counter == nil {
		return nil, errors.New("dependency counter is nil")
	}

	dependencies := make([]ClusterDependency, 0)
	for _, spec := range clusterDependencySpecs {
		if strings.TrimSpace(spec.table) == "" || strings.TrimSpace(spec.resource) == "" || spec.model == nil {
			return nil, fmt.Errorf("invalid cluster dependency registration for table %q", spec.table)
		}

		exists, err := tableExists(spec)
		if err != nil {
			return nil, fmt.Errorf("check cluster dependency table %q: %w", spec.table, err)
		}
		if !exists {
			continue
		}

		count, err := counter(spec)
		if err != nil {
			return nil, fmt.Errorf("count cluster dependency table %q: %w", spec.table, err)
		}
		if count > 0 {
			dependencies = append(dependencies, ClusterDependency{Resource: spec.resource, Count: count})
		}
	}
	return dependencies, nil
}

type clusterDeleteAttempt struct {
	dependencies  []ClusterDependency
	dependencyErr error
	deleteErr     error
}

// attemptClusterDelete keeps the dependency check as a hard gate: the delete
// callback is reached only after every registered dependency check succeeds
// and reports no rows.
func attemptClusterDelete(
	dependencyCheck func() ([]ClusterDependency, error),
	deleteFn func() error,
) clusterDeleteAttempt {
	if dependencyCheck == nil {
		return clusterDeleteAttempt{dependencyErr: errors.New("dependency check is nil")}
	}
	if deleteFn == nil {
		return clusterDeleteAttempt{dependencyErr: errors.New("cluster delete function is nil")}
	}

	dependencies, err := dependencyCheck()
	if err != nil {
		return clusterDeleteAttempt{dependencyErr: err}
	}
	if len(dependencies) > 0 {
		return clusterDeleteAttempt{dependencies: dependencies}
	}
	return clusterDeleteAttempt{deleteErr: deleteFn()}
}

type clusterDeleteConflictResponse struct {
	Error        string              `json:"error"`
	Message      string              `json:"message"`
	Dependencies []ClusterDependency `json:"dependencies"`
}

func clusterDeleteConflictBody(dependencies []ClusterDependency) clusterDeleteConflictResponse {
	if dependencies == nil {
		dependencies = []ClusterDependency{}
	}
	return clusterDeleteConflictResponse{
		Error:        "cluster has dependent records",
		Message:      "该集群仍有关联数据，暂时无法删除。",
		Dependencies: dependencies,
	}
}

func isForeignKeyViolation(err error) bool {
	if err == nil {
		return false
	}

	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
