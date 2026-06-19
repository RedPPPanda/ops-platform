import type { MonitoringInstantSample } from '../../api/monitoring'
import type { MonitoringTableColumn, MonitoringTemplateBlock } from '../../api/metricTemplates'
import {
  compareTableBlockValues,
  numberValue,
  tableCellValue,
} from './display'
import type {
  StorageTableBlockRow,
  StorageTableBlockSampleGroups,
  StorageTableBlockSort,
} from './types'

export function buildTableBlockRows(block: MonitoringTemplateBlock, groups: StorageTableBlockSampleGroups): StorageTableBlockRow[] {
  const rowKeys = block.row_key?.length ? block.row_key : ['instance']
  const rows = new Map<string, StorageTableBlockRow>()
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
  for (const row of rows.values()) applyComputedColumns(row, block.columns || [])
  return filterTableBlockRows(block, [...rows.values()])
    .sort((left, right) => String(left.key || '').localeCompare(String(right.key || '')))
}

export function filterTableBlockRows(block: MonitoringTemplateBlock, rows: StorageTableBlockRow[]) {
  const minUID = Number(block.min_uid)
  if (!Number.isFinite(minUID)) return rows
  const uidField = block.uid_field || 'object_id'
  return rows.filter((row) => {
    const uid = numberValue(row[uidField])
    return uid === undefined || uid >= minUID
  })
}

export function applyComputedColumns(row: StorageTableBlockRow, columns: MonitoringTableColumn[]) {
  for (const column of columns) {
    if (column.source !== 'computed') continue
    if (column.compute === 'sum') row[column.key] = (column.fields || []).reduce((sum, field) => sum + (numberValue(row[field]) || 0), 0)
    if (column.compute === 'ratio') {
      const numerator = numberValue(row[column.numerator || ''])
      const denominator = numberValue(row[column.denominator || ''])
      row[column.key] = typeof numerator === 'number' && typeof denominator === 'number' && denominator > 0 ? numerator / denominator : undefined
    }
  }
}

export function sortedTableBlockRows(
  block: MonitoringTemplateBlock,
  tableBlockRows: Record<string, StorageTableBlockRow[]>,
  tableBlockSorts: Record<string, StorageTableBlockSort>,
) {
  const rows = [...(tableBlockRows[block.key] || [])]
  const sortState = tableBlockSorts[block.key]
  if (!sortState?.prop || !sortState.order) return rows
  const column = (block.columns || []).find((item) => item.key === sortState.prop)
  rows.sort((left, right) => {
    const result = compareTableBlockValues(tableBlockSortValue(left, column, sortState.prop), tableBlockSortValue(right, column, sortState.prop))
    return sortState.order === 'descending' ? -result : result
  })
  return rows
}

export function pagedTableBlockRows(
  block: MonitoringTemplateBlock,
  tableBlockRows: Record<string, StorageTableBlockRow[]>,
  tableBlockSorts: Record<string, StorageTableBlockSort>,
  page: number,
  pageSize: number,
) {
  const rows = sortedTableBlockRows(block, tableBlockRows, tableBlockSorts)
  return rows.slice((page - 1) * pageSize, page * pageSize)
}

export function tableBlockSortValue(row: StorageTableBlockRow, column: MonitoringTableColumn | undefined, prop: string) {
  if (!column) return row[prop]
  return tableCellValue(row, column)
}

export function tableBlockTabLabel(block: MonitoringTemplateBlock, tableBlockRows: Record<string, StorageTableBlockRow[]>, tableBlockLoading: Record<string, boolean> = {}) {
  const title = block.title || block.key
  if (tableBlockLoading[block.key] && tableBlockRows[block.key] === undefined) return `${title} (...)`
  const rows = tableBlockRows[block.key]
  if (rows === undefined) return title
  return `${title} (${rows.length})`
}

export function tableBlockEmptyText(block: MonitoringTemplateBlock, tableBlockLoading: Record<string, boolean>) {
  if (tableBlockLoading[block.key]) return '加载中'
  return '当前表格暂无数据'
}

export function normalizedTableBlockPageSize(block: MonitoringTemplateBlock) {
  const configured = Number(block.page_size)
  return Number.isFinite(configured) && configured > 0 ? configured : 50
}

export function tableBlockPageSizesOptions(block: MonitoringTemplateBlock) {
  const configured = Array.isArray(block.page_sizes) ? block.page_sizes.map((item) => Number(item)).filter((item) => Number.isFinite(item) && item > 0) : []
  const pageSize = normalizedTableBlockPageSize(block)
  const values = configured.length ? configured : [20, 50, 100, 200]
  return [...new Set([pageSize, ...values])].sort((left, right) => left - right)
}
