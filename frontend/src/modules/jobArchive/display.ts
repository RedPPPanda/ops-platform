import type {
  JobArchiveEvent,
  JobArchiveGPUDetailColumn,
  JobArchiveGPUDetailRow,
  JobArchiveNodeUtilization,
  JobArchiveSample,
  JobNodeArchiveSample,
} from '../../api/jobArchive'
import { formatBytes, formatNumber } from '../../utils/format'
import type { ArchiveJob } from './types'

export function stateTagType(value?: string) {
  const normalized = String(value || '').toUpperCase()
  if (normalized === 'RUNNING') return 'success'
  if (normalized === 'PENDING') return 'warning'
  if (['FAILED', 'TIMEOUT', 'CANCELLED'].includes(normalized)) return 'danger'
  if (['COMPLETED', 'COMPLETING'].includes(normalized)) return 'info'
  return 'info'
}

export function healthTagType(value?: string) {
  const normalized = String(value || '').toLowerCase()
  if (normalized === 'idle') return 'warning'
  if (normalized === 'over_allocated' || normalized === 'overloaded' || normalized === 'failed') return 'danger'
  if (normalized === 'waiting' || normalized === 'cancelled') return 'info'
  return 'success'
}

export function stateText(value?: string) {
  const normalized = String(value || '').toUpperCase()
  const map: Record<string, string> = {
    RUNNING: '运行中',
    PENDING: '排队中',
    CONFIGURING: '配置中',
    COMPLETING: '结束中',
    COMPLETED: '已完成',
    ENDED: '已离开队列',
    FAILED: '失败',
    CANCELLED: '取消',
    TIMEOUT: '超时',
    SUSPENDED: '挂起',
  }
  return map[normalized] || value || '-'
}

export function healthText(value?: string) {
  const normalized = String(value || '').toLowerCase()
  const map: Record<string, string> = {
    healthy: '正常',
    normal: '正常',
    idle: '疑似闲置',
    overloaded: '疑似超额',
    over_allocated: '疑似超额',
    waiting: '等待',
    cancelled: '已取消',
    failed: '异常终止',
  }
  return map[normalized] || value || '-'
}

export function recordTypeText(row?: Partial<ArchiveJob>) {
  if (!row) return '-'
  if (row.record_type_label) return row.record_type_label
  const normalized = String(row.record_type || '').toLowerCase()
  const map: Record<string, string> = {
    normal: '普通作业',
    array_task: '数组子任务',
    array_task_alias: '数组子任务',
    array_range: '数组范围占位',
    array_parent: '数组父/汇总',
    detail_mismatch: '详情疑似串用',
    runtime_summary: '运行汇总',
    unknown: '未知记录',
  }
  return map[normalized] || '普通作业'
}

export function recordTypeTagType(value?: string) {
  const normalized = String(value || 'normal').toLowerCase()
  if (normalized === 'normal') return 'info'
  if (normalized === 'array_task' || normalized === 'array_task_alias') return 'success'
  if (normalized === 'array_range' || normalized === 'array_parent' || normalized === 'runtime_summary') return 'warning'
  if (normalized === 'detail_mismatch' || normalized === 'unknown') return 'danger'
  return 'info'
}

export function eventTypeText(value?: string) {
  const map: Record<string, string> = {
    observed: '首次观测',
    state_change: '状态变化',
    reason_change: '原因变化',
    health_change: '健康变化',
  }
  return map[value || ''] || value || '-'
}

export function eventChangeText(row: JobArchiveEvent) {
  if (row.event_type === 'health_change') {
    const from = row.from_health || ''
    const to = row.to_health || row.health || ''
    return `${healthText(from)} → ${healthText(to)}`
  }
  if (row.event_type === 'reason_change') {
    return row.reason ? `原因变为 ${row.reason}` : '原因已变化'
  }
  if (row.event_type === 'observed') {
    return stateText(row.to_state)
  }
  return `${stateText(row.from_state)} → ${stateText(row.to_state)}`
}

export function formatTime(value?: string | null) {
  if (!value) return '-'
  const timestamp = new Date(value).getTime()
  if (!Number.isFinite(timestamp)) return '-'
  return new Date(timestamp).toLocaleString()
}

export function validTime(value?: string | null) {
  if (!value) return false
  return Number.isFinite(new Date(value).getTime())
}

export function jobDisplayState(row: ArchiveJob) {
  return 'state' in row ? row.state : row.final_state
}

export function jobEndTime(row: ArchiveJob) {
  if ('end_observed_at' in row) return row.end_observed_at
  if (row.terminal) return row.last_observed_at || row.last_seen_at
  return null
}

export function jobStartTime(row: ArchiveJob) {
  if (!row.start_time) return null
  if ('end_observed_at' in row && row.end_observed_at && new Date(row.start_time).getTime() > new Date(row.end_observed_at).getTime()) {
    return null
  }
  return row.start_time
}

export function jobObservedEndTime(row: ArchiveJob) {
  if ('end_observed_at' in row) return row.end_observed_at
  return row.last_observed_at || row.last_seen_at || null
}

export function displayValue(value: unknown) {
  if (value === undefined || value === null || value === '') return '-'
  if (Array.isArray(value)) return value.join(', ')
  return String(value)
}

export function formatNumberValue(value?: number) {
  return typeof value === 'number' && Number.isFinite(value) ? formatNumber(value, 1) : '-'
}

export function formatBytesValue(value?: number) {
  return typeof value === 'number' && Number.isFinite(value) ? formatBytes(value) : '-'
}

export function formatPercentValue(value?: number) {
  return typeof value === 'number' && Number.isFinite(value) ? `${formatNumber(value, 1)}%` : '-'
}

export function resourceRatio(used?: number, allocated?: number) {
  return ratio(used, allocated)
}

export function ratio(used?: number, allocated?: number) {
  if (typeof used !== 'number' || typeof allocated !== 'number' || !Number.isFinite(used) || !Number.isFinite(allocated) || allocated <= 0) return undefined
  return (used / allocated) * 100
}

export function average(values: Array<number | undefined>) {
  const filtered = values.filter((item): item is number => typeof item === 'number' && Number.isFinite(item))
  if (!filtered.length) return undefined
  return filtered.reduce((sum, item) => sum + item, 0) / filtered.length
}

export function positiveNumber(value?: number) {
  return typeof value === 'number' && Number.isFinite(value) && value > 0 ? value : undefined
}

export function maximum(values: Array<number | undefined>) {
  const filtered = values.filter((item): item is number => typeof item === 'number' && Number.isFinite(item))
  if (!filtered.length) return undefined
  return Math.max(...filtered)
}

export function defaultAnalysisTimeRange(row: ArchiveJob): [string, string] | null {
  return rangeForMode(row, 'job_lifecycle')
}

export function rangeForMode(row: ArchiveJob, mode: string): [string, string] | null {
  const now = new Date()
  if (mode === '1h') return [toDateTimeValue(new Date(now.getTime() - 3600 * 1000)), toDateTimeValue(now)]
  if (mode === '6h') return [toDateTimeValue(new Date(now.getTime() - 6 * 3600 * 1000)), toDateTimeValue(now)]
  if (mode === '24h') return [toDateTimeValue(new Date(now.getTime() - 24 * 3600 * 1000)), toDateTimeValue(now)]
  const from = new Date(row.first_observed_at || row.start_time || row.submit_time || now)
  const to = new Date(('end_observed_at' in row ? row.end_observed_at : row.last_observed_at) || row.last_seen_at || now)
  if (!Number.isFinite(from.getTime()) || !Number.isFinite(to.getTime())) return null
  return [toDateTimeValue(from), toDateTimeValue(to)]
}

export function toDateTimeValue(value: Date) {
  const offset = -value.getTimezoneOffset()
  const sign = offset >= 0 ? '+' : '-'
  const abs = Math.abs(offset)
  const hours = String(Math.floor(abs / 60)).padStart(2, '0')
  const minutes = String(abs % 60).padStart(2, '0')
  return `${value.getFullYear()}-${String(value.getMonth() + 1).padStart(2, '0')}-${String(value.getDate()).padStart(2, '0')}T${String(value.getHours()).padStart(2, '0')}:${String(value.getMinutes()).padStart(2, '0')}:${String(value.getSeconds()).padStart(2, '0')}${sign}${hours}:${minutes}`
}

export function nodeSampleSource(row: JobNodeArchiveSample) {
  const source = displayValue(row.values?.source)
  if (source !== '-') return row.estimated ? `${source}（估算）` : source
  return row.estimated ? '作业总量按节点均分' : '节点级采样'
}

export function gpuDetailCell(row: JobArchiveGPUDetailRow, column: JobArchiveGPUDetailColumn) {
  if (column.key === 'node') return row.node || row.labels?.node || '-'
  if (column.key === 'uuid') return row.uuid || row.labels?.uuid || '-'
  if (column.type === 'label') return displayValue(row.labels?.[column.key])
  const value = row.values?.[column.key]
  if (!value) return displayValue(row.labels?.[column.key])
  if (value.text) return value.text
  if (typeof value.value !== 'number' || !Number.isFinite(value.value)) return '-'
  if (column.unit === 'B') return formatBytesValue(value.value)
  if (column.unit === '%') return formatPercentValue(value.value)
  return formatNumberValue(value.value)
}

export function gpuDetailColumnWidth(column: JobArchiveGPUDetailColumn) {
  if (column.key === 'uuid') return 180
  if (column.key === 'process') return 180
  if (column.key === 'pid') return 120
  return 100
}

export function normalizeTrendSample(item: JobArchiveSample) {
  const next: Record<string, unknown> = { ...item }
  if (gpuSourceMissing(item) && resourceRequested(item.allocated_gpu)) {
    next.gpu_memory = undefined
    next.gpu_processes = undefined
    next.gpu_usage_percent = undefined
  }
  return next
}

export function rangeMetricPanel(metric: JobArchiveNodeUtilization['metrics'][number]) {
  const pointMap = new Map<string, Record<string, unknown>>()
  const fields: Array<{ key: string; label: string }> = []
  for (const series of metric.series) {
    const node = rangeSeriesNode(series.metric)
    const key = `node_${fields.length}`
    fields.push({ key, label: node })
    for (const point of series.points || []) {
      const timestamp = point.timestamp
      const row = pointMap.get(timestamp) || { observed_at: timestamp }
      row[key] = point.value
      pointMap.set(timestamp, row)
    }
  }
  return {
    key: metric.key,
    title: metric.title,
    unit: metric.unit,
    fields,
    points: Array.from(pointMap.values()).sort((a, b) => new Date(String(a.observed_at)).getTime() - new Date(String(b.observed_at)).getTime()),
  }
}

function gpuSourceMissing(item: JobArchiveSample) {
  const sources = sampleSources(item)
  return !sources.some((source) => source === 'node_ext_gpu' || source.startsWith('node_ext_gpu_'))
}

function sampleSources(item: JobArchiveSample) {
  const raw = item.values?.['job.sources'] || item.values?.sources
  if (Array.isArray(raw)) return raw.map((source) => String(source))
  if (typeof raw === 'string') return raw.split(',').map((source) => source.trim()).filter(Boolean)
  return []
}

function resourceRequested(value?: number) {
  return typeof value === 'number' && Number.isFinite(value) && value > 0
}

function rangeSeriesNode(metric: Record<string, string>) {
  const raw = metric.node || metric.hostname || metric.instance || 'node'
  return raw.replace(/:\d+$/, '')
}
