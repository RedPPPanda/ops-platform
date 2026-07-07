import type { NodeItem } from '../../api/assets'
import type { AlertRuleItem } from '../../api/alertRules'
import type {
  PlatformVariableDerivedRule,
  PlatformVariableValueOption,
} from '../../api/platformVariables'

export const alertRuleTypeOptions = [
  { label: '平台变量', value: 'variable' },
  { label: '作业窗口', value: 'job_idle_window' },
  { label: '原始 PromQL', value: 'promql' },
]

export const alertRuleScopeOptions = [
  { label: '全局', value: 'global' },
  { label: '集群', value: 'cluster' },
  { label: '节点', value: 'node' },
  { label: '标签', value: 'label' },
]

export function nodeOptionLabel(node: NodeItem) {
  return `${node.cluster?.name || node.cluster_id} / ${node.hostname}`
}

export function bindText(item: AlertRuleItem) {
  if (item.scope_type === 'cluster') return item.cluster?.name || item.cluster_id || '-'
  if (item.scope_type === 'node') return item.node?.hostname || item.node_id || '-'
  if (item.scope_type === 'label') return JSON.stringify(item.selector || {})
  return '-'
}

export function sourceText(item: AlertRuleItem) {
  if (item.rule_type === 'variable') return item.variable ? `${item.variable.name}（${item.variable.key}）` : item.variable_id || '-'
  if (item.rule_type === 'job_idle_window') return '作业历史采样'
  return item.data_source?.name || item.data_source_id || '-'
}

export function conditionText(item: AlertRuleItem) {
  if (item.rule_type === 'job_idle_window') {
    const selector = item.selector || {}
    const windowMinutes = Math.round(Number(selector.window_seconds || 3600) / 60)
    const ratio = Number(selector.idle_ratio_threshold || item.threshold || 0.8)
    return `最近 ${windowMinutes} 分钟低利用占比 >= ${(ratio > 1 ? ratio : ratio * 100).toFixed(0)}%`
  }
  const variableValueType = item.variable?.value_type
  if (item.rule_type === 'variable' && variableValueType && variableValueType !== 'number') {
    return `${item.operator || '=='} ${item.value_string || '-'}`
  }
  return `${item.operator || '>'} ${item.threshold}${item.unit || ''}`
}

export function valueOptionLabel(item: PlatformVariableValueOption) {
  const parts = [item.label || item.value]
  if (item.source) parts.push(item.source)
  if (item.count) parts.push(String(item.count))
  return parts.join(' · ')
}

export function derivedRuleText(rule: PlatformVariableDerivedRule) {
  const main = `${rule.field} ${rule.operator} ${rule.value || ''}`.trim()
  const conditions = rule.conditions || []
  if (!conditions.length) return main
  const suffix = conditions.map((item) => `${item.field} ${item.operator} ${item.value || ''}`.trim()).join(' 且 ')
  return `${main}，条件：${suffix}`
}
