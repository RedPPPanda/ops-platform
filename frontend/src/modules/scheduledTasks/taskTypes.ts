export type ScheduledTaskType =
  | 'prometheus_status_sync'
  | 'monitoring_cache_warmup'
  | 'platform_variable_sampling'
  | 'platform_variable_maintenance'
  | 'job_monitoring_archive'
  | 'job_accounting_archive'
  | 'job_history_backfill'
  | 'job_archive_cleanup'
  | 'storage_quota_archive'
  | 'alert_rule_evaluation'
  | 'alert_notification_dispatch'
  | 'user_email_sync'
  | 'monitor_definition_dual_read'
  | 'monitor_definition_collect'

export interface TaskDraft {
  source: {
    kind: 'prometheus' | 'database'
    data_source_keys: string[]
    cluster_codes: string[]
  }
  query: {
    mode: string
    template: string
    variable_keys: string[]
    rule_keys: string[]
    policy_keys: string[]
    channel_keys: string[]
    statuses: string[]
    source_types: string[]
    usages: string[]
  }
  transform: {
    mode: string
  }
  sink: {
    kind: 'cache' | 'sample_table' | 'database' | 'notification_delivery'
    target: string
    ttl_seconds: number
    cleanup_expired_samples: boolean
    cleanup_batch_size: number
  }
  policy: {
    sync_cluster_status: boolean
    warm_cluster_monitoring: boolean
    warm_node_table_metrics: boolean
    use_template_cache_ttl: boolean
    fallback_cache_ttl_seconds: number
    max_samples_per_variable: number
    respect_variable_refresh: boolean
    cleanup_expired_samples: boolean
    cleanup_batch_size: number
    evaluate_promql_rules: boolean
    evaluate_variable_rules: boolean
    enabled: boolean
    limit: number
  }
}

export interface TaskScope {
  source: 'all' | 'selected'
  cluster: 'all' | 'selected'
  variables: 'all' | 'selected'
  sourceTypes: 'all' | 'selected'
  usages: 'all' | 'selected'
}

export const staticTaskTypeOptions = [
  { label: 'Prometheus 状态同步', value: 'prometheus_status_sync' },
  { label: '监控缓存预热', value: 'monitoring_cache_warmup' },
  { label: '平台变量采样', value: 'platform_variable_sampling' },
  { label: '平台变量维护', value: 'platform_variable_maintenance' },
  { label: '作业监控归档', value: 'job_monitoring_archive' },
  { label: '作业 Accounting 归档', value: 'job_accounting_archive' },
  { label: '作业历史补采', value: 'job_history_backfill' },
  { label: '作业归档清理', value: 'job_archive_cleanup' },
  { label: '存储配额归档', value: 'storage_quota_archive' },
  { label: '告警规则评估', value: 'alert_rule_evaluation' },
  { label: '告警通知分发', value: 'alert_notification_dispatch' },
  { label: '用户邮箱同步', value: 'user_email_sync' },
  { label: '指标定义双读巡检', value: 'monitor_definition_dual_read' },
  { label: '指标定义数据采集', value: 'monitor_definition_collect' },
]

export const sourceTypeOptions = [
  { label: '作业监控', value: 'job_monitoring' },
  { label: '节点健康', value: 'node_health' },
  { label: '数据源', value: 'datasource' },
  { label: '调度器', value: 'scheduler' },
  { label: 'PromQL', value: 'promql' },
  { label: '转换', value: 'transform' },
]

export const usageOptions = [
  { label: '作业查询', value: 'job_query' },
  { label: '作业聚合', value: 'job_aggregation' },
  { label: '作业表格', value: 'job_table' },
  { label: '作业汇总', value: 'job_summary' },
  { label: '作业 Top', value: 'job_top' },
  { label: '节点健康', value: 'node_health' },
  { label: '数据源发现', value: 'datasource_discovery' },
  { label: '调度规则', value: 'scheduler_rules' },
  { label: '监控块', value: 'monitoring_block' },
  { label: '平台参数采样', value: 'platform_variable_sampling' },
]

export const transformOptions = [
  { label: '无转换', value: 'none' },
  { label: '采样转换', value: 'sample' },
  { label: '聚合转换', value: 'aggregate' },
  { label: '映射转换', value: 'map' },
]

export const sinkKindOptions = [
  { label: '缓存', value: 'cache' },
  { label: '样本表', value: 'sample_table' },
  { label: '数据库', value: 'database' },
  { label: '通知记录', value: 'notification_delivery' },
]
