export function section(config: Record<string, unknown>, key: string) {
  const raw = config?.[key]
  return raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
}

export function scopeText(value: unknown, emptyText: string) {
  return Array.isArray(value) && value.length ? value.join(', ') : emptyText
}

export function stringArray(value: unknown) {
  if (!Array.isArray(value)) return []
  return value
    .map((item) => String(item).trim())
    .filter((item) => item.length > 0)
}

export function booleanText(value: unknown, fallback: boolean) {
  const next = typeof value === 'boolean' ? value : fallback
  return next ? '开启' : '关闭'
}

export function booleanValue(value: unknown, fallback: boolean) {
  return typeof value === 'boolean' ? value : fallback
}

export function numberText(value: unknown, fallback: number) {
  const next = Number(value)
  return Number.isFinite(next) && next > 0 ? next : fallback
}

export function stringText(value: unknown, fallback: string) {
  const next = typeof value === 'string' ? value.trim() : ''
  return next || fallback
}

export function numberValue(value: unknown, fallback: number) {
  const next = Number(value)
  return Number.isFinite(next) && next > 0 ? next : fallback
}

export function cloneRecord(value: Record<string, unknown>) {
  return JSON.parse(JSON.stringify(value || {})) as Record<string, unknown>
}

export function scopeSummary(type: string, config: Record<string, unknown>) {
  const source = section(config, 'source')
  if (type === 'prometheus_status_sync') {
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；集群：${scopeText(source.cluster_codes, '全部集群')}`
  }
  if (type === 'monitoring_cache_warmup') {
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；集群：${scopeText(source.cluster_codes, '全部集群')}`
  }
  if (type === 'platform_variable_sampling') {
    const query = section(config, 'query')
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；变量：${scopeText(query.variable_keys, '全部平台参数')}`
  }
  if (type === 'platform_variable_maintenance') {
    return `样本维护：${scopeText(source.cluster_codes, '全部集群')}`
  }
  if (type === 'storage_quota_archive') {
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；集群：${scopeText(source.cluster_codes, '全部集群')}`
  }
  if (type === 'alert_rule_evaluation') {
    const query = section(config, 'query')
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；集群：${scopeText(source.cluster_codes, '全部集群')}；规则：${scopeText(query.rule_keys, '全部告警规则')}`
  }
  if (type === 'alert_notification_dispatch') {
    const query = section(config, 'query')
    return `策略：${scopeText(query.policy_keys, '全部通知策略')}；通道：${scopeText(query.channel_keys, '全部通知通道')}；状态：${scopeText(query.statuses, '默认状态')}`
  }
  if (type === 'user_email_sync') {
    return '外部用户接口 -> 用户邮箱映射'
  }
  return JSON.stringify(config)
}

export function configSummaryFrom(type: string, config: Record<string, unknown>) {
  const source = section(config, 'source')
  const query = section(config, 'query')
  const sink = section(config, 'sink')
  const policy = section(config, 'policy')
  if (type === 'prometheus_status_sync') {
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；集群：${scopeText(source.cluster_codes, '全部集群')}；查询：${stringText(query.mode, 'status_sync')}；目标：${stringText(sink.target, 'cluster_summary')}；状态同步：${booleanText(policy.sync_cluster_status, true)}；转换：${stringText(section(config, 'transform').mode, 'none')}；TTL：${numberText(sink.ttl_seconds, 120)}s`
  }
  if (type === 'monitoring_cache_warmup') {
    const useTemplateTTL = booleanValue(policy.use_template_cache_ttl, true)
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；集群：${scopeText(source.cluster_codes, '全部集群')}；查询：${stringText(query.mode, 'monitoring_summary')}；目标：${stringText(sink.target, 'monitoring_cache')}；集群监控：${booleanText(policy.warm_cluster_monitoring, true)}；节点表格：${booleanText(policy.warm_node_table_metrics, false)}；转换：${stringText(section(config, 'transform').mode, 'none')}；TTL：${useTemplateTTL ? '模板配置' : `${numberText(policy.fallback_cache_ttl_seconds, 120)}s`}`
  }
  if (type === 'platform_variable_sampling') {
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；变量：${scopeText(query.variable_keys, '全部平台参数')}；集群：${scopeText(source.cluster_codes, '全部集群')}；来源：${scopeText(query.source_types, '全部来源')}；用途：${scopeText(query.usages, '全部用途')}；查询：${stringText(query.mode, 'platform_variable_sampling')}；目标：${stringText(sink.target, 'platform_variable_samples')}；转换：${stringText(section(config, 'transform').mode, 'sample')}；单变量上限：${numberText(policy.max_samples_per_variable, 1000)}`
  }
  if (type === 'platform_variable_maintenance') {
    return `目标：${stringText(sink.target, 'platform_variable_samples')}；清理过期样本：${booleanText(policy.cleanup_expired_samples, true)}；批量：${numberText(policy.cleanup_batch_size, 5000)}`
  }
  if (type === 'job_monitoring_archive') {
    return `集群：${scopeText(source.cluster_codes, '全部集群')}；当前态：${booleanText(policy.archive_current, true)}；事件：${booleanText(policy.archive_events, true)}；终态：${booleanText(policy.archive_history, true)}；历史采样间隔：${numberText(policy.history_sample_interval_seconds, 300)}s；节点采样间隔：${numberText(policy.node_history_sample_interval_seconds, 300)}s`
  }
  if (type === 'job_accounting_archive') {
    const accounting = section(config, 'accounting')
    return `集群：${scopeText(source.cluster_codes, '全部集群')}；Accounting：${booleanText(accounting.enabled, true)}；Info：${stringText(accounting.info_metric, 'cluster_ext_slurm_acct_job_info')}；终态归档：${booleanText(policy.archive_accounting, true)}`
  }
  if (type === 'job_history_backfill') {
    const backfill = section(config, 'backfill')
    return `集群：${scopeText(source.cluster_codes, '全部集群')}；每轮作业：${numberText(backfill.max_jobs_per_run, 5)}；步长：${numberText(backfill.step_seconds, 300)}s；回看：${numberText(backfill.lookback_seconds, 604800)}s；活跃缺口：${booleanText(backfill.active_gap_enabled, true)}`
  }
  if (type === 'job_archive_cleanup') {
    return `保留：${numberText(policy.retention_seconds, 604800)}s；样本保留：${numberText(policy.sample_retention_seconds, 604800)}s；节点样本保留：${numberText(policy.node_sample_retention_seconds, 604800)}s；批量：${numberText(policy.cleanup_batch_size, 5000)}`
  }
  if (type === 'storage_quota_archive') {
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；集群：${scopeText(source.cluster_codes, '全部集群')}；目标：${stringText(sink.target, 'storage_quotas')}；保留：${numberText(policy.retention_seconds, 604800)}s`
  }
  if (type === 'alert_rule_evaluation') {
    return `数据源：${scopeText(source.data_source_keys, '全部 Prometheus 数据源')}；集群：${scopeText(source.cluster_codes, '全部集群')}；规则：${scopeText(query.rule_keys, '全部告警规则')}；变量：${scopeText(query.variable_keys, '全部平台参数')}；PromQL：${booleanText(policy.evaluate_promql_rules, true)}；变量告警：${booleanText(policy.evaluate_variable_rules, true)}；目标：${stringText(sink.target, 'alert_events')}`
  }
  if (type === 'alert_notification_dispatch') {
    return `策略：${scopeText(query.policy_keys, '全部通知策略')}；通道：${scopeText(query.channel_keys, '全部通知通道')}；状态：${scopeText(query.statuses, '默认状态')}；目标：${stringText(sink.target, 'alert_notification_deliveries')}；上限：${numberText(policy.limit, 200)}；启用：${booleanText(policy.enabled, true)}`
  }
  if (type === 'user_email_sync') {
    return `目标：${stringText(sink.target, 'user_email_mappings')}；启用：${booleanText(policy.enabled, true)}`
  }
  return JSON.stringify(config)
}
