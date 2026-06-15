import type { PlatformVariableItem, PlatformVariablePreviewSample } from '../../api/platformVariables'
import { categoryOptions } from './options'

export function emptyPreviewMessage(count: number) {
  return count === 0 ? '预览成功，但当前筛选条件下没有返回样本。可以换集群、放大限制数量，或检查变量的数据来源。' : ''
}

export function apiErrorMessage(error: unknown, fallback: string) {
  const value = error as { response?: { data?: { error?: string } }; message?: string }
  return value?.response?.data?.error || value?.message || fallback
}

export function isHTTPStatus(error: unknown, status: number) {
  const value = error as { response?: { status?: number } }
  return value?.response?.status === status
}

export function variableSourceDescription(item: PlatformVariableItem) {
  const sourceKind = variableKindValue(item)
  const kind = parameterKindValue(item)
  if (sourceKind === 'prometheus') {
    return '执行 config.query 中的原始 PromQL，再按 extract_rule 把返回样本转换成平台变量样本；页面、告警和后台采样都复用同一套规则。'
  }
  if (kind === 'aggregation_rule') {
    return '该参数读取查询样本并执行聚合动作，生成对象字段；规则本身由配置声明，不再靠旧用途字段触发。'
  }
  if (kind === 'object_field' || kind === 'object_identity') {
    return '该参数表示对象身份或对象字段，值来自 Prometheus 查询参数、转换参数或 generated_by 声明的聚合动作。'
  }
  if (kind === 'top' || kind === 'summary') {
    return '该参数表示视图配置，控制相关模块如何组织 Top 或汇总结果，不直接生成业务数据。'
  }
  if (sourceKind === 'derived') {
    return '读取 config.inputs 指定的平台变量样本，再按 transform_rule 分组、过滤、计算，生成新的平台变量样本。'
  }
  return '按变量语义解析 config，并生成可缓存、可告警、可复用的样本。'
}

export function variableLifecycleItems(item: PlatformVariableItem) {
  const config = item.config || {}
  const extractRule = config.extract_rule && typeof config.extract_rule === 'object' ? config.extract_rule as Record<string, unknown> : {}
  return [
    { label: '语义', value: `${item.name || item.key} / ${valueTypeText(item.value_type)} / ${item.scope_type || '-'}` },
    { label: '来源', value: variableSourceSummary(item) },
    { label: '对象', value: String(extractRule.subject_type || item.scope_type || '-') },
    { label: '主键', value: String(extractRule.subject_key || config.field || config.key || '-') },
    { label: '取值', value: String(extractRule.value || config.field || config.query || '-') },
    { label: '调用', value: parameterAvailabilitySummary(item) },
    { label: '策略', value: variablePolicySummary(item) },
  ]
}

export function variableSourceSummary(item: PlatformVariableItem) {
  const config = item.config || {}
  if (variableKindValue(item) === 'prometheus') return config.query ? 'Prometheus 查询' : 'Prometheus 查询未配置'
  return '基于变量生成'
}

export function parameterRoleSummary(item: PlatformVariableItem) {
  const kind = parameterKindText(item)
  const role = parameterRoleValue(item)
  return role ? `${kind} / ${role}` : kind
}

export function variableKindValue(item: PlatformVariableItem) {
  const sourceKind = String(item.config?.source_kind || '')
  if (sourceKind === 'prometheus') return 'prometheus'
  if (sourceKind === 'variable') return 'derived'
  return item.source_type === 'prometheus' ? 'prometheus' : 'derived'
}

export function variableKindText(item: PlatformVariableItem) {
  return variableKindValue(item) === 'prometheus' ? 'Prometheus 查询' : '基于参数生成'
}

export function variableKindSortMethod(left: PlatformVariableItem, right: PlatformVariableItem) {
  return variableKindText(left).localeCompare(variableKindText(right))
}

export function parameterKindSortMethod(left: PlatformVariableItem, right: PlatformVariableItem) {
  return parameterKindText(left).localeCompare(parameterKindText(right))
}

export function parameterKindText(item: PlatformVariableItem) {
  const kind = String(item.config?.parameter_kind || '')
  const role = String(item.config?.parameter_role || '')
  if (kind === 'object_identity' || role === 'identity') return '对象身份'
  if (kind === 'metric_query') return '指标查询'
  if (kind === 'object_field') return '对象字段'
  if (kind === 'derived') return '派生参数'
  if (kind === 'aggregation_rule') return '聚合规则'
  if (kind === 'summary') return '汇总参数'
  if (kind === 'top') return 'Top 参数'
  if (kind === 'scheduler_rule') return '调度规则'
  if (kind === 'discovery_rule') return '发现规则'
  return role || kind || '-'
}

export function parameterKindValue(item: PlatformVariableItem) {
  return String(item.config?.parameter_kind || '')
}

export function parameterRoleValue(item: PlatformVariableItem) {
  return String(item.config?.parameter_role || '')
}

export function parameterViewMatches(item: PlatformVariableItem, view: string) {
  const kind = parameterKindValue(item)
  const role = parameterRoleValue(item)
  if (view === 'all') return true
  if (view === 'identity') return kind === 'object_identity' || role === 'identity'
  if (view === 'metric_query') return kind === 'metric_query'
  if (view === 'object_field') return kind === 'object_field'
  if (view === 'derived') return kind === 'derived'
  if (view === 'rule') return ['aggregation_rule', 'scheduler_rule', 'discovery_rule'].includes(kind) || role === 'rule'
  if (view === 'callable') return parameterCallable(item)
  return true
}

export function parameterCallable(item: PlatformVariableItem) {
  const availability = (item.config?.availability || {}) as Record<string, unknown>
  return availability.callable === true
}

export function parameterAvailabilitySummary(item: PlatformVariableItem) {
  const availability = (item.config?.availability || {}) as Record<string, unknown>
  if (Object.keys(availability).length === 0) return '-'
  const callable = parameterCallable(item) ? '可调用' : '不可调用'
  const scope = availability.scope === 'global' ? '全局' : availability.scope === 'internal' ? '内部' : '对象域'
  const contexts = Array.isArray(availability.contexts) ? availability.contexts.join(', ') : ''
  return contexts ? `${scope} / ${callable} / ${contexts}` : `${scope} / ${callable}`
}

export function subjectSortMethod(left: PlatformVariableItem, right: PlatformVariableItem) {
  return String(left.scope_type || '').localeCompare(String(right.scope_type || ''))
}

export function variablePolicySummary(item: PlatformVariableItem) {
  const config = item.config || {}
  const sampling = config.sampling_enabled === false ? '不采样' : `采样 ${item.refresh_seconds || 0}s`
  const cache = config.cache_enabled === false ? '不缓存' : `缓存 ${Number(config.cache_ttl_seconds || config.ttl_seconds || item.refresh_seconds || 0)}s`
  return `${sampling} / ${cache} / 保留 ${formatRetention(item.retention_seconds || 0)}`
}

export function configExplainItems(item: PlatformVariableItem) {
  const config = item.config || {}
  const labels: Record<string, string> = {
    source_kind: '变量数据来源，只允许 prometheus 或 variable；页面名、作业名、节点名不再作为来源类型。',
    subject_type: '变量绑定的对象域，例如 job、node、cluster、global。',
    display_order: '默认展示排序，数字越小越靠前。',
    display_enabled: '是否默认在对应页面展示；关闭后变量仍可存在，但默认配置不会显示。',
    field: '从聚合后的对象里读取哪个字段，例如 job_id 表示读取作业明细的 job_id 字段。',
    preview_field: '变量预览时优先展示哪个聚合字段。作业查询变量和聚合规则变量通常用它说明预览值来自哪里。',
    formatter: '前端显示格式，例如 bytes、percent、duration、time、integer、list。',
    query: 'Prometheus 查询变量会直接执行该 PromQL。',
    extract_rule: 'Prometheus 样本提取规则，声明 subject_type、subject_key、node_key、labels、value 和 filters，把标准 Prometheus 样本转换成平台变量样本。',
    inputs: '转换变量的输入变量列表。每项包含 key、alias、required，规则表达式用 alias 引用输入值。',
    transform_rule: '平台变量转换规则，支持 group_by、filters、value、rules、status_rules、labels、lookup；输入支持 aggregate，表达式支持 sum/avg/min/max/count/fallback。',
    node_query: '节点详情场景使用的查询语句。',
    kind: '作业处理类型。查询参数和聚合规则使用同一个 kind 关联查询样本和聚合动作。',
    actions: '变量聚合动作列表，例如 set_field 写入字段，collect_from_label 收集标签，touch 标记对象被观测到。',
    execution_plan: '作业监控执行计划，声明执行哪些查询变量、是否必需、执行顺序、身份变量和合并策略。',
    identity_rules: '对象身份提取规则，声明哪些查询变量可以从 labels 中提取 job.id 等对象主键。',
    aggregation_rules: '作业聚合规则，按 input_variable 绑定查询变量，并用 actions 显式写入目标字段和 job.* 变量。',
    finalize_rules: '聚合完成后的最终写回规则，把对象字段统一写回平台变量值。',
    derived_fields: '派生字段规则，按 expression/template/condition 从已有对象值生成新的 job.* 变量。',
    device_mappings: '设备映射配置，声明设备 identity、序号、利用率来自哪些 support query 和 label。',
    support_queries: '辅助查询配置，供设备映射或其它运行规则查询补充数据，不直接作为主执行计划查询。',
    fields: '对象字段定义，声明 job.* 变量对应的运行字段、展示格式、排序表达式和 fallback 字段。',
    columns: '页面表格列配置，声明哪些字段在主表显示以及标题、格式化、排序和 tooltip。',
    summary_configs: '汇总指标配置，声明作业监控顶部汇总值如何从 records 计算出来。',
    top_configs: 'Top 排名配置，声明按哪个字段排序、展示多少条和使用什么格式。',
    sort_options: '排序选项配置，声明前端可选的排序字段。',
    record: '作业 record 输出配置，声明 record.id 和 labels 从哪些字段生成。',
    label_aliases: 'Prometheus label 别名配置，例如 $job_id_label 实际映射到 jobid 或 job_id。',
    valid_job_states: '有效作业状态列表，供 require_valid_state 等规则判断样本是否可信。',
    require_valid_state: '聚合 action 的可信样本开关；开启后只有 state 在 valid_job_states 中才会写入该字段。',
    block_key: '监控模板 block 的稳定 key，用于把旧模板或展示块匹配到该变量。',
    column_type: '节点健康列或监控块的展示类型，例如 stat、status、line_chart。',
    ttl_seconds: '该字段单独的缓存保鲜时间，适合 IPMI 这类低频采集指标。',
    sampling_enabled: '是否由后台采样任务定期生成变量样本。关闭后变量仍可被实时预览或被其他配置引用。',
    cache_enabled: '页面和后台查询是否优先复用缓存样本，适合查询慢或采集低频的指标。',
    cache_ttl_seconds: '变量样本作为缓存数据的保鲜时间；过期后后台采样会重新刷新。',
    stale_seconds: '缓存过期后的宽限时间，允许页面短时间继续展示旧值，减少低频指标空窗。',
    limit: '预览或采样时默认最多返回多少条样本。',
    on_error: '采样失败时的处理策略，例如 keep_last 保留旧值，mark_error 标记异常，drop_sample 丢弃本次样本。',
  }
  return Object.keys(config)
    .sort()
    .map((key) => ({
      key,
      value: stringifyConfigValue(config[key]),
      help: labels[key] || '自定义配置项，具体含义由变量来源类型和调用页面决定。',
    }))
}

export function stringifyConfigValue(value: unknown) {
  if (typeof value === 'string') return value || '""'
  if (typeof value === 'number' || typeof value === 'boolean') return String(value)
  return JSON.stringify(value)
}

export function previewValue(row: PlatformVariablePreviewSample) {
  if (typeof row.value_number === 'number') return row.value_number
  if (typeof row.value_bool === 'boolean') return row.value_bool ? 'true' : 'false'
  return row.value_string || '-'
}

export function managedByText(value: string) {
  return value === 'config' ? '配置提供' : value === 'user' ? '用户自定义' : value === 'system' ? '系统保留' : value || '-'
}

export function categoryText(value: string) {
  return categoryOptions.find((item) => item.value === value)?.label || value || '-'
}

export function valueTypeText(value: string) {
  return ({ number: '数值', string: '文本', bool: '布尔', enum: '枚举', table: '表格', query: '查询' } as Record<string, string>)[value] || value
}

export function referenceSourceText(value: string) {
  return (
    {
      metric_template: '监控模板',
      platform_variable: '平台变量',
      alert_rule: '告警规则',
      scheduled_task: '调度任务',
      data_source: '数据源',
    } as Record<string, string>
  )[value] || value
}

export function referenceRelationText(value: string) {
  return (
    {
      template_config: '模板配置',
      variable_dependency: '参数依赖',
      variable_dimension: '参数维度',
      variable_input: '参数输入',
      variable_key: '参数引用',
      display_block: '展示块',
      tooltip_template: '悬浮提示',
      rule_variable: '告警变量',
      rule_selector: '告警选择器',
      rule_group_by: '告警分组',
      task_config: '任务配置',
      data_source_config: '数据源配置',
      template_reference: '模板引用',
    } as Record<string, string>
  )[value] || value
}

export function formatRetention(seconds: number) {
  if (seconds >= 86400) return `${Math.round(seconds / 86400)}d`
  if (seconds >= 3600) return `${Math.round(seconds / 3600)}h`
  return `${seconds}s`
}

export function formatTime(value?: string) {
  return value ? new Date(value).toLocaleString() : '-'
}
