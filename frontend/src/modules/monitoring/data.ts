import type { DataSourceItem } from '../../api/datasources'
import type { MonitoringInstantSample } from '../../api/monitoring'
import type { MonitoringTableColumn, MonitoringTemplateBlock } from '../../api/metricTemplates'
import { safeMetricMessage } from '../../utils/displayErrors'
import { numberValue, type MonitoringTableRow } from './display'

export interface TrendDefinition {
  key: string
  title: string
  unit: string
  query: string
  variableKey?: string
  nodeQuery?: string
  cache_enabled?: boolean
  cache_mode?: 'prefer_cache' | 'cache_first'
  cache_ttl_seconds?: number
  stale_ttl_seconds?: number
}

export interface TrendGroup {
  type: string
  title: string
  description: string
  blocks: MonitoringTemplateBlock[]
}

export function normalizeTrendGroups(groups: TrendGroupSource[]): TrendGroup[] {
  return groups
    .filter((group) => group.type !== 'storage_panel')
    .map((group) => {
      const templateBlocks = normalizeTemplateBlocks(group.blocks || [])
      return {
        type: group.type,
        title: group.title,
        description: group.description,
        blocks: templateBlocks,
      }
    })
    .filter((group) => group.type && group.blocks.length)
}

export function normalizeTemplateBlocks(blocks: MonitoringTemplateBlock[]) {
  return blocks
    .filter((block) => block.key && (block.type || block.display_type))
    .map((block) => ({
      ...block,
      type: block.type || block.display_type || '',
      display_type: block.display_type || block.type || '',
      row_key: Array.isArray(block.row_key) ? block.row_key.map(String) : [],
      queries: block.queries || {},
      page_size: Number.isFinite(Number(block.page_size)) && Number(block.page_size) > 0 ? Number(block.page_size) : undefined,
      page_sizes: Array.isArray(block.page_sizes)
        ? block.page_sizes.map((item) => Number(item)).filter((item) => Number.isFinite(item) && item > 0)
        : undefined,
      columns: (block.columns || []).map((column) => ({
        ...column,
        key: String(column.key || ''),
        title: String(column.title || column.key || ''),
        fields: Array.isArray(column.fields) ? column.fields.map(String) : [],
      })).filter((column) => column.key),
    }))
}

export function trendDefinitionsFromBlocks(blocks: MonitoringTemplateBlock[]): TrendDefinition[] {
  return blocks
    .filter((block) => block.key && block.query)
    .map((block) => ({
      key: block.key,
      title: block.title || block.key,
      unit: block.unit || '',
      query: block.query || '',
      variableKey: block.variable_key,
      nodeQuery: block.node_query || block.query || '',
      cache_enabled: block.cache_enabled,
      cache_mode: block.cache_mode,
      cache_ttl_seconds: block.cache_ttl_seconds,
      stale_ttl_seconds: block.stale_ttl_seconds,
    }))
}

export function buildTableBlockRows(block: MonitoringTemplateBlock, groups: Record<string, MonitoringInstantSample[]>): MonitoringTableRow[] {
  const rowKeys = block.row_key?.length ? block.row_key : ['instance']
  const rows = new Map<string, MonitoringTableRow>()
  const ensureRow = (sample: MonitoringInstantSample) => {
    const key = rowKeys.map((item) => sample.metric[item] || '-').join('/')
    let row = rows.get(key)
    if (!row) {
      row = { key }
      rows.set(key, row)
    }
    for (const [label, value] of Object.entries(sample.metric)) {
      if (row[label] === undefined) row[label] = value
    }
    return row
  }
  for (const [queryKey, samples] of Object.entries(groups)) {
    for (const sample of samples || []) {
      const row = ensureRow(sample)
      if (Number.isFinite(sample.value)) row[queryKey] = sample.value
    }
  }
  for (const row of rows.values()) {
    applyComputedColumns(row, block.columns || [])
    normalizeTableBlockRow(row, block)
  }
  return [...rows.values()].sort((left, right) => String(left.key || '').localeCompare(String(right.key || '')))
}

export function normalizedTableBlockPageSize(block: MonitoringTemplateBlock) {
  const configured = Number(block.page_size)
  return Number.isFinite(configured) && configured > 0 ? configured : 50
}

export function tableBlockPageSizesOptions(block: MonitoringTemplateBlock) {
  const configured = Array.isArray(block.page_sizes)
    ? block.page_sizes.map((item) => Number(item)).filter((item) => Number.isFinite(item) && item > 0)
    : []
  const pageSize = normalizedTableBlockPageSize(block)
  const values = configured.length ? configured : [20, 50, 100, 200]
  return [...new Set([pageSize, ...values])].sort((left, right) => left - right)
}

export function shortTrendMessage(message?: string) {
  if (!message) return ''
  const safe = safeMetricMessage(message, '趋势查询失败')
  if (safe !== message) return safe
  if (message.includes('timeout') || message.includes('deadline')) return '趋势查询超时'
  if (message.includes('query_range')) return '趋势查询失败'
  return message.length > 80 ? '趋势查询失败' : message
}

export function trendWindow(value: string) {
  const now = new Date()
  const hours = value === '24h' ? 24 : value === '6h' ? 6 : 1
  const start = new Date(now.getTime() - hours * 60 * 60 * 1000)
  const step = hours >= 24 ? '15m' : hours >= 6 ? '5m' : '1m'
  return {
    start: start.toISOString(),
    end: now.toISOString(),
    step,
  }
}

export function dataSourceIncludesCluster(dataSource: DataSourceItem, clusterID: number) {
  if ((dataSource.cluster_ids || []).includes(clusterID)) return true
  return (dataSource.clusters || []).some((cluster) => cluster.id === clusterID)
}

export function dataSourceAutoRefreshSeconds(config: Record<string, unknown>) {
  const monitoring = config.monitoring
  if (monitoring && typeof monitoring === 'object' && !Array.isArray(monitoring)) {
    const value = Number((monitoring as Record<string, unknown>).auto_refresh_seconds)
    if (Number.isFinite(value) && value >= 0) return value
  }
  const fallback = Number(config.auto_refresh_seconds)
  return Number.isFinite(fallback) && fallback >= 0 ? fallback : 0
}

function applyComputedColumns(row: MonitoringTableRow, columns: MonitoringTableColumn[]) {
  for (const column of columns) {
    if (column.source !== 'computed') continue
    if (column.compute === 'sum') {
      row[column.key] = (column.fields || []).reduce((sum, field) => sum + (numberValue(row[field]) || 0), 0)
    }
  }
}

function normalizeTableBlockRow(row: MonitoringTableRow, block: MonitoringTemplateBlock) {
  if (block.key !== 'gpfs_quota_usage') return
  clampRowNumberMin(row, 'block_usage_bytes', 0)
  clampRowNumberMin(row, 'files_usage', 0)
  clampRowNumberMin(row, 'block_usage_ratio', 0)
  clampRowNumberMin(row, 'files_usage_ratio', 0)
}

function clampRowNumberMin(row: MonitoringTableRow, key: string, min: number) {
  const numeric = numberValue(row[key])
  if (numeric === undefined || numeric >= min) return
  row[key] = min
}

interface TrendGroupSource {
  type: string
  title: string
  description: string
  blocks?: MonitoringTemplateBlock[]
}
