import type { MetricTemplateBindingItem, MetricTemplateItem } from '../../api/metricTemplates'
import { formatNumber } from '../../utils/format'
import { templateTypeLabel } from './options'
import type { TemplateConfigItem } from './types'

export function diagnoseStatusType(status: string) {
  if (status === 'normal') return 'success'
  if (status === 'no_data') return 'warning'
  return 'danger'
}

export function diagnoseStatusText(status: string) {
  if (status === 'normal') return '有数据'
  if (status === 'no_data') return '无数据'
  return '错误'
}

export function formatMetricValue(value?: number) {
  return formatNumber(value, 1)
}

export function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

export function templateColumnCount(config: Record<string, unknown>) {
  return templateConfigItems(config).length
}

export function templateColumnCountSortMethod(left: MetricTemplateItem, right: MetricTemplateItem) {
  return templateColumnCount(left.config || {}) - templateColumnCount(right.config || {})
}

export function configItemSource(config: Record<string, unknown>) {
  if (Array.isArray(config?.blocks)) return '监控展示块 blocks'
  if (Array.isArray(config?.columns)) return '节点健康列配置 columns'
  return '暂无配置项'
}

export function templateConfigItems(config: Record<string, unknown>) {
  return configItemsFromConfig(config)
}

export function configItemsFromConfig(config: Record<string, unknown>) {
  const rawItems = Array.isArray(config?.columns)
    ? config.columns
    : Array.isArray(config?.blocks)
      ? config.blocks
      : []
  return rawItems.map(normalizeConfigItem)
}

export function normalizeConfigItem(raw: unknown): TemplateConfigItem {
  const item = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {}
  const columnCount = Array.isArray(item.columns) ? item.columns.length : 0
  const queryCount = item.queries && typeof item.queries === 'object' && !Array.isArray(item.queries) ? Object.keys(item.queries).length : 0
  return {
    key: String(item.key || ''),
    variable_key: String(item.variable_key || ''),
    title: String(item.title || ''),
    type: String(item.type || 'stat'),
    unit: String(item.unit || ''),
    query: String(item.query || (queryCount ? `${queryCount} 个查询` : '')),
    node_query: String(item.node_query || ''),
    ttl_seconds: Number(item.ttl_seconds || 0),
    description: columnCount ? `${columnCount} 列` : '',
  }
}

export function bindingTarget(item: MetricTemplateBindingItem) {
  if (item.target_type === 'global') return '全局'
  if (item.target_type === 'cluster') return item.cluster?.name || item.cluster_id || '-'
  if (item.target_type === 'node') return item.node?.hostname || item.node_id || '-'
  if (item.target_type === 'role') return item.role || '-'
  if (item.target_type === 'label') return JSON.stringify(item.selector || {})
  return '-'
}

export function bindingTemplateSortMethod(left: MetricTemplateBindingItem, right: MetricTemplateBindingItem) {
  return String(left.template?.name || left.template_id || '').localeCompare(String(right.template?.name || right.template_id || ''))
}

export function bindingTypeSortMethod(left: MetricTemplateBindingItem, right: MetricTemplateBindingItem) {
  return templateTypeLabel(left.template?.type).localeCompare(templateTypeLabel(right.template?.type))
}

export function bindingTargetSortMethod(left: MetricTemplateBindingItem, right: MetricTemplateBindingItem) {
  return String(bindingTarget(left)).localeCompare(String(bindingTarget(right)))
}
