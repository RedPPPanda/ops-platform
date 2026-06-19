import type { NodeTableMetricColumn, NodeTableMetricValue } from '../../api/assets'
import type { MonitoringTableColumn } from '../../api/metricTemplates'
import { formatBytes, formatNumber, formatPercent, formatRate } from '../../utils/format'
import { safeMetricMessage } from '../../utils/displayErrors'

export interface NodeRunningJob {
  label: string
  job_id: string
  user: string
}

export interface NodeMetricGroup {
  key: string
  title: string
  order: number
  columns: NodeTableMetricColumn[]
}

export type MonitoringTableRow = Record<string, string | number | undefined>

export const summaryNodeMetricKeys = new Set(['slurm_state', 'cpu_usage', 'memory_usage', 'load1', 'network_rx', 'network_tx'])

const nodeMetricGroupDefinitions: NodeMetricGroup[] = [
  { key: 'scheduler', title: '调度资源', order: 10, columns: [] },
  { key: 'system', title: '基础资源', order: 20, columns: [] },
  { key: 'gpu', title: 'GPU', order: 30, columns: [] },
  { key: 'thermal_power', title: '温度功耗', order: 40, columns: [] },
  { key: 'storage', title: '本地存储', order: 50, columns: [] },
  { key: 'network_service', title: '网络与服务', order: 60, columns: [] },
  { key: 'hardware_error', title: '硬件错误', order: 70, columns: [] },
  { key: 'other', title: '其他', order: 100, columns: [] },
]
const nodeMetricGroupMap = new Map(nodeMetricGroupDefinitions.map((group) => [group.key, group]))

export function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

export function nodeStatusType(value: string) {
  if (value === 'online') return 'success'
  if (value === 'offline') return 'danger'
  if (value === 'maintenance' || value === 'stale') return 'warning'
  return 'info'
}

export function formatNodeStatus(value: string) {
  if (value === 'online') return '在线'
  if (value === 'offline') return '离线'
  if (value === 'stale') return '疑似异常'
  if (value === 'maintenance') return '维护'
  if (value === 'unknown') return '未知'
  return value || '-'
}

export function statusCellType(value?: string | number) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return 'info'
  return value > 0 ? 'success' : 'danger'
}

export function formatMetricValue(value?: number) {
  return formatNumber(value, 1)
}

export function formatNodeTableMetricValue(item: NodeTableMetricValue | undefined, column: NodeTableMetricColumn) {
  if (!item || item.status === 'no_data') return '-'
  if (item.text) return item.text
  if (item.status === 'error' && item.message) return safeMetricMessage(item.message)
  const value = item.value
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  if (isStatusColumn(column)) return value > 0 ? '在线' : '离线'
  if (isBytesPerSecondColumn(column)) return formatRate(value)
  if (column.unit === 'B') return formatBytes(value)
  const formatted = formatNumber(value, 1)
  return `${formatted}${column.unit || ''}`
}

export function slurmStateHealth(item: NodeTableMetricValue | undefined) {
  const states = slurmStates(item)
  if (!states.length) return ''
  if (states.some((state) => slurmDangerStates.has(state))) return 'danger'
  if (states.some((state) => slurmWarningStates.has(state) || !slurmNormalStates.has(state))) return 'warning'
  return 'success'
}

export function slurmStateIssueLabel(item: NodeTableMetricValue | undefined) {
  const health = slurmStateHealth(item)
  if (health === 'danger' || health === 'warning') return 'Slurm 异常'
  return ''
}

export function slurmStateTooltip(item: NodeTableMetricValue | undefined) {
  const label = slurmStateIssueLabel(item)
  if (!label) return ''
  const states = slurmStates(item)
  return states.length ? `${label}：${states.join(', ')}` : label
}

export function slurmStateText(item: NodeTableMetricValue | undefined) {
  return String(item?.text || '').trim()
}

export function slurmStateMatchesFilter(item: NodeTableMetricValue | undefined, filter: string) {
  filter = filter.trim().toLowerCase()
  if (!filter) return true
  const states = slurmStates(item)
  if (filter === 'normal') return states.length > 0 && slurmStateHealth(item) === 'success'
  if (filter === 'issue') return slurmStateHealth(item) === 'warning' || slurmStateHealth(item) === 'danger'
  if (filter === 'none') return states.length === 0
  return states.includes(filter)
}

export function slurmStateSortRank(item: NodeTableMetricValue | undefined) {
  const health = slurmStateHealth(item)
  if (health === 'danger') return 0
  if (health === 'warning') return 1
  if (health === 'success') return 2
  return 3
}

export function parseNodeRunningJobs(item: NodeTableMetricValue | undefined): NodeRunningJob[] {
  const raw = item?.message || item?.text || ''
  if (!raw || raw === '-') return []
  return raw
    .split(',')
    .map((entry) => entry.trim())
    .filter(Boolean)
    .map((label) => {
      const [jobID = label, user = ''] = label.split('/', 2)
      return { label, job_id: jobID.trim(), user: user.trim() }
    })
    .filter((job) => job.job_id)
}

export function nodeRunningJobCountFromMetric(item: NodeTableMetricValue | undefined, jobs: NodeRunningJob[]) {
  const value = item?.value
  return typeof value === 'number' && Number.isFinite(value) ? value : jobs.length
}

export function nodeTableMetricTooltipValue(item: NodeTableMetricValue | undefined, column: NodeTableMetricColumn) {
  if (!item?.message || item.message === item.text) return ''
  if (column.type !== 'job_relation' && item.status !== 'error') return ''
  return safeMetricMessage(item.message)
}

export function groupNodeMetricColumns(columns: NodeTableMetricColumn[]): NodeMetricGroup[] {
  const groups = new Map<string, NodeMetricGroup>()
  for (const column of columns) {
    const groupKey = nodeMetricGroupKey(column)
    const definition = nodeMetricGroupMap.get(groupKey) || nodeMetricGroupMap.get('other')
    const group = groups.get(groupKey) || {
      key: groupKey,
      title: definition?.title || nodeMetricCategory(column) || '其他',
      order: definition?.order || 100,
      columns: [],
    }
    group.columns.push(column)
    groups.set(groupKey, group)
  }
  return [...groups.values()]
    .map((group) => ({ ...group, columns: orderedNodeMetricColumns(group.columns) }))
    .sort((left, right) => left.order - right.order || left.title.localeCompare(right.title))
}

export function orderedNodeMetricColumns(columns: NodeTableMetricColumn[]) {
  return [...columns].sort((left, right) => nodeMetricDisplayOrder(left) - nodeMetricDisplayOrder(right) || left.title.localeCompare(right.title))
}

export function isNodeOnlineMetricColumn(column: NodeTableMetricColumn) {
  return column.key === 'node_up' || column.key === 'up' || column.title === '在线'
}

export function formatTableCell(value: string | number | undefined, column: MonitoringTableColumn) {
  if (column.format === 'bytes') return formatBytes(numberValue(value))
  if (column.format === 'ratio_percent') return formatRatioPercent(numberValue(value))
  if (column.format === 'status') {
    const numeric = numberValue(value)
    if (typeof numeric !== 'number') return '-'
    return numeric > 0 ? '正常' : '异常'
  }
  if (column.format === 'number') return formatMetricValue(numberValue(value))
  if (value === undefined || value === '') return '-'
  return String(value)
}

export function tableCellValue(row: MonitoringTableRow, column: MonitoringTableColumn) {
  if (column.source === 'metric' && column.query) return row[column.query]
  if (column.source === 'label' && column.label) return row[column.label]
  return row[column.key]
}

export function tableBlockSortValue(row: MonitoringTableRow, column: MonitoringTableColumn | undefined, prop: string) {
  if (!column) return row[prop]
  return tableCellValue(row, column)
}

export function compareTableBlockValues(left: string | number | undefined, right: string | number | undefined) {
  const leftNumber = numberValue(left)
  const rightNumber = numberValue(right)
  if (leftNumber !== undefined || rightNumber !== undefined) {
    return compareOptionalNumbers(leftNumber, rightNumber)
  }
  return String(left ?? '').localeCompare(String(right ?? ''))
}

export function numberValue(value: string | number | undefined) {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string' && value.trim() !== '') {
    const numeric = Number(value)
    if (Number.isFinite(numeric)) return numeric
  }
  return undefined
}

function nodeMetricDisplayOrder(column: NodeTableMetricColumn) {
  const configured = Number(column.display_order)
  if (Number.isFinite(configured) && configured > 0) return configured
  return fallbackNodeMetricOrder(column.key)
}

function nodeMetricGroupKey(column: NodeTableMetricColumn) {
  const configured = nodeMetricCategory(column)
  if (configured) return configured
  const key = column.key
  if (key.startsWith('slurm_')) return 'scheduler'
  if (['cpu_usage', 'memory_usage', 'load1'].includes(key)) return 'system'
  if (key.startsWith('gpu_')) return 'gpu'
  if (key.startsWith('ipmi_') || key === 'psu_power') return 'thermal_power'
  if (key.startsWith('local_disk_') || key === 'filesystem_usage') return 'storage'
  if (key.startsWith('network_') || key === 'ib_up' || key === 'service_up') return 'network_service'
  if (key === 'edac_errors' || key === 'pcie_errors') return 'hardware_error'
  return 'other'
}

function nodeMetricCategory(column: NodeTableMetricColumn) {
  return String(column.category || '').trim()
}

function fallbackNodeMetricOrder(key: string) {
  const orders: Record<string, number> = {
    slurm_state: 10,
    slurm_cpus_allocated: 20,
    slurm_cpus_total: 30,
    slurm_memory_allocated: 40,
    slurm_memory_total: 50,
    slurm_gpus_allocated: 60,
    slurm_gpus_total: 70,
    slurm_gres: 80,
    cpu_usage: 110,
    memory_usage: 120,
    load1: 130,
    network_rx: 140,
    network_tx: 150,
    gpu_utilization: 210,
    gpu_temperature: 220,
    ipmi_inlet_temperature: 310,
    ipmi_outlet_temperature: 320,
    ipmi_cpu_temperature: 330,
    ipmi_power: 340,
    psu_power: 350,
    local_disk_read_iops: 410,
    local_disk_write_iops: 420,
    local_disk_read_bps: 430,
    local_disk_write_bps: 440,
    filesystem_usage: 450,
    ib_up: 510,
    service_up: 520,
    edac_errors: 610,
    pcie_errors: 620,
  }
  return orders[key] || 1000
}

const slurmNormalStates = new Set([
  'alloc',
  'allocated',
  'comp',
  'completing',
  'idle',
  'mix',
  'mixed',
  'planned',
])

const slurmWarningStates = new Set([
  'drain',
  'draining',
  'maint',
  'maintenance',
  'planned_down',
  'power_down',
  'powering_down',
  'power_up',
  'powering_up',
  'reboot',
  'reserved',
  'resv',
  'unk',
  'unknown',
])

const slurmDangerStates = new Set([
  'down',
  'fail',
  'failing',
  'no_respond',
  'not_responding',
  'not responding',
])

function slurmStates(item: NodeTableMetricValue | undefined) {
  const raw = String(item?.text || '').trim()
  if (!raw || raw === '-') return []
  return raw
    .split(',')
    .map((state) => state.trim().toLowerCase().replaceAll('-', '_'))
    .filter(Boolean)
}

function isStatusColumn(column: NodeTableMetricColumn) {
  return column.type === 'status' || (!column.unit && (column.key === 'node_up' || column.key === 'up' || column.title === '在线' || column.title === '状态'))
}

function isBytesPerSecondColumn(column: NodeTableMetricColumn) {
  return column.unit === 'B/s'
}

function formatRatioPercent(value?: number) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  return formatPercent(value * 100)
}

function compareOptionalNumbers(left?: number, right?: number) {
  const leftValid = typeof left === 'number' && Number.isFinite(left)
  const rightValid = typeof right === 'number' && Number.isFinite(right)
  if (!leftValid && !rightValid) return 0
  if (!leftValid) return 1
  if (!rightValid) return -1
  return left - right
}
