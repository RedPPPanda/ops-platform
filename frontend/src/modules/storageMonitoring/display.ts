import { safeMetricMessage } from '../../utils/displayErrors'
import { formatBytes, formatInteger, formatNumber, formatPercent } from '../../utils/format'
import type { MonitoringTableColumn } from '../../api/metricTemplates'
import type { StorageTableBlockRow } from './types'

export function formatTableCell(value: string | number | undefined, column: MonitoringTableColumn) {
  const mapped = mappedTableValue(value, column)
  if (mapped !== undefined) return mapped
  if (column.format === 'bytes') return formatBytes(numberValue(value))
  if (column.format === 'ratio_percent') return formatRatioPercent(numberValue(value))
  if (column.format === 'status') {
    const numeric = numberValue(value)
    if (typeof numeric !== 'number') return '-'
    return numeric > 0 ? '正常' : '异常'
  }
  if (column.format === 'integer') return formatInteger(numberValue(value))
  if (column.format === 'number') return formatNumber(numberValue(value), 1)
  if (value === undefined || value === '') return '-'
  return String(value)
}

export function mappedTableValue(value: string | number | undefined, column: MonitoringTableColumn) {
  if (value === undefined || value === '') return undefined
  const key = String(value)
  return column.value_map?.[key]
}

export function statusCellType(value?: string | number) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return 'info'
  return value > 0 ? 'success' : 'danger'
}

export function formatRatioPercent(value?: number) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  return formatPercent(value * 100)
}

export function shortTrendMessage(message?: string) {
  if (!message) return ''
  const safe = safeMetricMessage(message, '趋势查询失败')
  if (safe !== message) return safe
  if (message.includes('timeout') || message.includes('deadline')) return '趋势查询超时'
  if (message.includes('query_range')) return '趋势查询失败'
  return message.length > 80 ? '趋势查询失败' : message
}

export function numberValue(value: string | number | undefined) {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string' && value.trim() !== '') {
    const numeric = Number(value)
    if (Number.isFinite(numeric)) return numeric
  }
  return undefined
}

export function compareOptionalNumbers(left?: number, right?: number) {
  const leftValid = typeof left === 'number' && Number.isFinite(left)
  const rightValid = typeof right === 'number' && Number.isFinite(right)
  if (!leftValid && !rightValid) return 0
  if (!leftValid) return 1
  if (!rightValid) return -1
  return left - right
}

export function compareTableBlockValues(left: string | number | undefined, right: string | number | undefined) {
  const leftNumber = numberValue(left)
  const rightNumber = numberValue(right)
  if (leftNumber !== undefined || rightNumber !== undefined) return compareOptionalNumbers(leftNumber, rightNumber)
  return String(left ?? '').localeCompare(String(right ?? ''))
}

export function tableCellValue(row: StorageTableBlockRow, column: MonitoringTableColumn) {
  if (column.source === 'metric' && column.query) return row[column.query]
  if (column.source === 'label' && column.label) return row[column.label]
  return row[column.key]
}
