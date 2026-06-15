import { reactive, type Ref } from 'vue'
import type { ScheduledTaskTypeMetadata } from '../../api/system'
import { booleanValue, cloneRecord, numberValue, section, stringArray, stringText } from './taskConfig'
import type { TaskDraft, TaskScope } from './taskTypes'

export function useScheduledTaskDraft(taskTypes: Ref<ScheduledTaskTypeMetadata[]>) {
  const taskScope = reactive<TaskScope>({
    source: 'all',
    cluster: 'all',
    variables: 'all',
    sourceTypes: 'all',
    usages: 'all',
  })
  const taskDraft = reactive<TaskDraft>(createTaskDraft('prometheus_status_sync'))

  function createTaskDraft(type: string): TaskDraft {
    const draft: TaskDraft = {
      source: {
        kind: 'prometheus',
        data_source_keys: [],
        cluster_codes: [],
      },
      query: {
        mode: type,
        template: type === 'prometheus_status_sync' ? 'up{${cluster_label}="$cluster"}' : '',
        variable_keys: [],
        rule_keys: [],
        policy_keys: [],
        channel_keys: [],
        statuses: type === 'alert_notification_dispatch' ? ['firing', 'acknowledged', 'resolved'] : [],
        source_types: [],
        usages: [],
      },
      transform: {
        mode: 'none',
      },
      sink: {
        kind:
          type === 'platform_variable_sampling'
            ? 'sample_table'
            : type === 'alert_rule_evaluation' || type === 'storage_quota_archive' || type === 'platform_variable_maintenance'
              ? 'database'
              : type === 'alert_notification_dispatch'
                ? 'notification_delivery'
                : 'cache',
        target:
          type === 'prometheus_status_sync'
            ? 'cluster_summary'
            : type === 'monitoring_cache_warmup'
              ? 'monitoring_cache'
              : type === 'platform_variable_maintenance'
                ? 'platform_variable_samples'
                : type === 'storage_quota_archive'
                  ? 'storage_quotas'
                  : type === 'alert_rule_evaluation'
                    ? 'alert_events'
                    : type === 'alert_notification_dispatch'
                      ? 'alert_notification_deliveries'
                      : 'platform_variable_samples',
        ttl_seconds: type === 'platform_variable_sampling' ? 604800 : 120,
        cleanup_expired_samples: type === 'platform_variable_sampling',
        cleanup_batch_size: 5000,
      },
      policy: {
        sync_cluster_status: type === 'prometheus_status_sync',
        warm_cluster_monitoring: type === 'monitoring_cache_warmup',
        warm_node_table_metrics: false,
        use_template_cache_ttl: true,
        fallback_cache_ttl_seconds: 120,
        max_samples_per_variable: 1000,
        respect_variable_refresh: true,
        cleanup_expired_samples: true,
        cleanup_batch_size: 5000,
        evaluate_promql_rules: true,
        evaluate_variable_rules: true,
        enabled: true,
        limit: 200,
      },
    }
    if (type === 'platform_variable_sampling') {
      draft.transform.mode = 'sample'
    } else if (type === 'alert_rule_evaluation') {
      draft.transform.mode = 'stateful_threshold'
    } else if (type === 'alert_notification_dispatch') {
      draft.source.kind = 'database'
      draft.query.mode = 'alert_events'
      draft.transform.mode = 'policy_match'
    }
    applyDraftConfig(draft, taskTypeDefaultConfig(type))
    return draft
  }

  function taskTypeDefaultInterval(type: string, fallback: number) {
    const item = taskTypes.value.find((entry) => entry.type === type)
    return Number(item?.default_interval_seconds || fallback)
  }

  function taskTypeDefaultConfig(type: string) {
    const item = taskTypes.value.find((entry) => entry.type === type)
    return cloneRecord(item?.default_config || {})
  }

  function applyDraftConfig(draft: TaskDraft, config: Record<string, unknown>) {
    if (!Object.keys(config || {}).length) return
    const source = section(config, 'source')
    const query = section(config, 'query')
    const transform = section(config, 'transform')
    const sink = section(config, 'sink')
    const policy = section(config, 'policy')

    draft.source.kind = stringText(source.kind, draft.source.kind) as 'prometheus' | 'database'
    draft.source.data_source_keys = stringArray(source.data_source_keys)
    draft.source.cluster_codes = stringArray(source.cluster_codes)
    draft.query.mode = stringText(query.mode, draft.query.mode)
    draft.query.template = stringText(query.template, draft.query.template)
    draft.query.variable_keys = stringArray(query.variable_keys)
    draft.query.rule_keys = stringArray(query.rule_keys)
    draft.query.policy_keys = stringArray(query.policy_keys)
    draft.query.channel_keys = stringArray(query.channel_keys)
    draft.query.statuses = stringArray(query.statuses)
    draft.query.source_types = stringArray(query.source_types)
    draft.query.usages = stringArray(query.usages)
    draft.transform.mode = stringText(transform.mode, draft.transform.mode)
    draft.sink.kind = stringText(sink.kind, draft.sink.kind) as 'cache' | 'sample_table' | 'database' | 'notification_delivery'
    draft.sink.target = stringText(sink.target, draft.sink.target)
    draft.sink.ttl_seconds = numberValue(sink.ttl_seconds, draft.sink.ttl_seconds)
    draft.sink.cleanup_expired_samples = booleanValue(sink.cleanup_expired_samples, draft.sink.cleanup_expired_samples)
    draft.sink.cleanup_batch_size = numberValue(sink.cleanup_batch_size, draft.sink.cleanup_batch_size)
    draft.policy.sync_cluster_status = booleanValue(policy.sync_cluster_status, draft.policy.sync_cluster_status)
    draft.policy.warm_cluster_monitoring = booleanValue(policy.warm_cluster_monitoring, draft.policy.warm_cluster_monitoring)
    draft.policy.warm_node_table_metrics = booleanValue(policy.warm_node_table_metrics, draft.policy.warm_node_table_metrics)
    draft.policy.use_template_cache_ttl = booleanValue(policy.use_template_cache_ttl, draft.policy.use_template_cache_ttl)
    draft.policy.fallback_cache_ttl_seconds = numberValue(policy.fallback_cache_ttl_seconds, draft.policy.fallback_cache_ttl_seconds)
    draft.policy.max_samples_per_variable = numberValue(policy.max_samples_per_variable, draft.policy.max_samples_per_variable)
    draft.policy.respect_variable_refresh = booleanValue(policy.respect_variable_refresh, draft.policy.respect_variable_refresh)
    draft.policy.cleanup_expired_samples = booleanValue(policy.cleanup_expired_samples, draft.policy.cleanup_expired_samples)
    draft.policy.cleanup_batch_size = numberValue(policy.cleanup_batch_size, draft.policy.cleanup_batch_size)
    draft.policy.evaluate_promql_rules = booleanValue(policy.evaluate_promql_rules, draft.policy.evaluate_promql_rules)
    draft.policy.evaluate_variable_rules = booleanValue(policy.evaluate_variable_rules, draft.policy.evaluate_variable_rules)
    draft.policy.enabled = booleanValue(policy.enabled, draft.policy.enabled)
    draft.policy.limit = numberValue(policy.limit, draft.policy.limit)
  }

  function hydrateTaskDraft(type: string, config: Record<string, unknown> = {}) {
    const next = createTaskDraft(type)
    applyDraftConfig(next, {
      source: section(config, 'source'),
      query: section(config, 'query'),
      transform: section(config, 'transform'),
      sink: section(config, 'sink'),
      policy: section(config, 'policy'),
    })

    assignTaskDraft(next)
    taskScope.source = next.source.data_source_keys.length > 0 ? 'selected' : 'all'
    taskScope.cluster = next.source.cluster_codes.length > 0 ? 'selected' : 'all'
    taskScope.variables = next.query.variable_keys.length > 0 ? 'selected' : 'all'
    taskScope.sourceTypes = next.query.source_types.length > 0 ? 'selected' : 'all'
    taskScope.usages = next.query.usages.length > 0 ? 'selected' : 'all'
  }

  function buildTaskConfig(type: string) {
    const base = taskTypeDefaultConfig(type)
    return {
      ...base,
      source: {
        ...section(base, 'source'),
        kind: taskDraft.source.kind,
        data_source_keys: taskScope.source === 'selected' ? [...taskDraft.source.data_source_keys] : [],
        cluster_codes: taskScope.cluster === 'selected' ? [...taskDraft.source.cluster_codes] : [],
      },
      query: {
        ...section(base, 'query'),
        mode: taskDraft.query.mode,
        template: taskDraft.query.template,
        variable_keys: taskScope.variables === 'selected' ? [...taskDraft.query.variable_keys] : [],
        rule_keys: [...taskDraft.query.rule_keys],
        policy_keys: [...taskDraft.query.policy_keys],
        channel_keys: [...taskDraft.query.channel_keys],
        statuses: [...taskDraft.query.statuses],
        source_types: taskScope.sourceTypes === 'selected' ? [...taskDraft.query.source_types] : [],
        usages: taskScope.usages === 'selected' ? [...taskDraft.query.usages] : [],
      },
      transform: {
        ...section(base, 'transform'),
        mode: taskDraft.transform.mode,
      },
      sink: {
        ...section(base, 'sink'),
        kind: taskDraft.sink.kind,
        target: taskDraft.sink.target,
        ttl_seconds: taskDraft.sink.ttl_seconds,
        cleanup_expired_samples: taskDraft.sink.cleanup_expired_samples,
        cleanup_batch_size: taskDraft.sink.cleanup_batch_size,
      },
      policy: {
        ...section(base, 'policy'),
        sync_cluster_status: taskDraft.policy.sync_cluster_status,
        warm_cluster_monitoring: taskDraft.policy.warm_cluster_monitoring,
        warm_node_table_metrics: taskDraft.policy.warm_node_table_metrics,
        use_template_cache_ttl: taskDraft.policy.use_template_cache_ttl,
        fallback_cache_ttl_seconds: taskDraft.policy.fallback_cache_ttl_seconds,
        max_samples_per_variable: taskDraft.policy.max_samples_per_variable,
        respect_variable_refresh: taskDraft.policy.respect_variable_refresh,
        cleanup_expired_samples: taskDraft.policy.cleanup_expired_samples,
        cleanup_batch_size: taskDraft.policy.cleanup_batch_size,
        evaluate_promql_rules: taskDraft.policy.evaluate_promql_rules,
        evaluate_variable_rules: taskDraft.policy.evaluate_variable_rules,
        enabled: taskDraft.policy.enabled,
        limit: taskDraft.policy.limit,
      },
    }
  }

  function assignTaskDraft(next: TaskDraft) {
    taskDraft.source.kind = next.source.kind
    taskDraft.source.data_source_keys = [...next.source.data_source_keys]
    taskDraft.source.cluster_codes = [...next.source.cluster_codes]
    taskDraft.query.mode = next.query.mode
    taskDraft.query.template = next.query.template
    taskDraft.query.variable_keys = [...next.query.variable_keys]
    taskDraft.query.rule_keys = [...next.query.rule_keys]
    taskDraft.query.policy_keys = [...next.query.policy_keys]
    taskDraft.query.channel_keys = [...next.query.channel_keys]
    taskDraft.query.statuses = [...next.query.statuses]
    taskDraft.query.source_types = [...next.query.source_types]
    taskDraft.query.usages = [...next.query.usages]
    taskDraft.transform.mode = next.transform.mode
    taskDraft.sink.kind = next.sink.kind
    taskDraft.sink.target = next.sink.target
    taskDraft.sink.ttl_seconds = next.sink.ttl_seconds
    taskDraft.sink.cleanup_expired_samples = next.sink.cleanup_expired_samples
    taskDraft.sink.cleanup_batch_size = next.sink.cleanup_batch_size
    taskDraft.policy.sync_cluster_status = next.policy.sync_cluster_status
    taskDraft.policy.warm_cluster_monitoring = next.policy.warm_cluster_monitoring
    taskDraft.policy.warm_node_table_metrics = next.policy.warm_node_table_metrics
    taskDraft.policy.use_template_cache_ttl = next.policy.use_template_cache_ttl
    taskDraft.policy.fallback_cache_ttl_seconds = next.policy.fallback_cache_ttl_seconds
    taskDraft.policy.max_samples_per_variable = next.policy.max_samples_per_variable
    taskDraft.policy.respect_variable_refresh = next.policy.respect_variable_refresh
    taskDraft.policy.cleanup_expired_samples = next.policy.cleanup_expired_samples
    taskDraft.policy.cleanup_batch_size = next.policy.cleanup_batch_size
    taskDraft.policy.evaluate_promql_rules = next.policy.evaluate_promql_rules
    taskDraft.policy.evaluate_variable_rules = next.policy.evaluate_variable_rules
    taskDraft.policy.enabled = next.policy.enabled
    taskDraft.policy.limit = next.policy.limit
  }

  return {
    taskDraft,
    taskScope,
    hydrateTaskDraft,
    buildTaskConfig,
    taskTypeDefaultInterval,
  }
}
