import type { JobArchiveSample } from '../../api/jobArchive'
import type {
  JobMonitoringColumn,
  JobMonitoringConfig,
  JobMonitoringRecord,
  JobMonitoringTopConfig,
  JobMonitoringTooltipVariable,
} from '../../api/jobs'
import {
  formatBytes,
  formatCores,
  formatDurationSeconds,
  formatInteger,
  formatOptionalBytes,
  formatOptionalCores,
  formatOptionalGPUCount,
  formatPercent,
  formatRate,
  isFiniteNumber,
} from '../../utils/format'

export const jobStateFilterOptions = [
  { label: '全部', value: '' },
  { label: '运行中', value: 'running' },
  { label: '排队中', value: 'pending' },
  { label: '疑似异常', value: 'attention' },
]

export const serverSortableJobFields = new Set([
  'cpu',
  'allocated_cpu',
  'cpu_usage_percent',
  'memory',
  'allocated_memory',
  'read_bps',
  'write_bps',
  'processes',
  'allocated_gpu',
  'gpu_usage_percent',
  'gpu_memory',
  'gpu_processes',
  'submit_time',
  'start_time',
  'elapsed_seconds',
  'queue_seconds',
  'time_left_seconds',
])

export const defaultJobMonitoringConfig: JobMonitoringConfig = {
	idle_cpu_usage_percent: 0,
	overloaded_cpu_usage_percent: 0,
  show_unbounded_memory: false,
  columns: [],
  queries: [],
  derived_fields: [],
  summary_configs: [],
  top_configs: [],
  sort_options: [],
  health_labels: [],
  allocation_accuracy_labels: [],
  valid_job_states: [],
}

export function jobColumnProp(column: JobMonitoringColumn, showGPUUUID = false) {
  if (column.key === 'gpu_identity') return showGPUUUID ? 'gpu_uuids' : 'gpu_indexes'
  return column.key
}

export function jobColumnLabel(column: JobMonitoringColumn, showGPUUUID = false) {
  if (column.key === 'gpu_identity') return showGPUUUID ? 'GPU UUID' : column.title
  if (column.key === 'cpu_usage_percent') return '占申请 CPU (%)'
  return column.title || column.key
}

export function jobColumnFormatter(column: JobMonitoringColumn) {
  return column.formatter || ''
}

export function jobColumnWidth(column: JobMonitoringColumn) {
  if (column.width) return column.width
  const widths: Record<string, number> = {
    state: 100,
    health: 120,
    elapsed_seconds: 120,
    queue_seconds: 120,
    time_left_seconds: 120,
    cpu: 130,
    allocated_cpu: 120,
    cpu_usage_percent: 120,
    memory: 140,
    allocated_memory: 120,
    read_bps: 120,
    write_bps: 120,
    processes: 90,
    allocated_gpu: 110,
    gpu_usage_percent: 120,
    gpu_memory: 120,
    gpu_processes: 110,
  }
  return widths[column.key]
}

export function jobColumnMinWidth(column: JobMonitoringColumn) {
  if (column.min_width) return column.min_width
  const widths: Record<string, number> = {
    job_id: 120,
    user: 130,
    job_name: 150,
    nodes: 220,
    programs: 140,
    partition: 100,
    roles: 120,
    submit_time: 170,
    start_time: 170,
    gpu_identity: 180,
    observed_at: 170,
  }
  return widths[column.key] || 110
}

export function jobColumnFixed(column: JobMonitoringColumn) {
  if (column.fixed === 'left' || column.fixed === 'right') return column.fixed
  return false
}

export function jobColumnSortable(column: JobMonitoringColumn) {
  if (column.sortable === false) return false
  if (column.sort_key || serverSortableJobFields.has(column.key)) return 'custom'
  return true
}

export function compareJobColumnValues(left: unknown, right: unknown) {
  if (Array.isArray(left) || Array.isArray(right)) return compactList(left as string[] | undefined).localeCompare(compactList(right as string[] | undefined))
  if (typeof left === 'number' || typeof right === 'number') return (Number(left) || 0) - (Number(right) || 0)
  return String(left || '').localeCompare(String(right || ''))
}

export function jobColumnRawValue(row: JobMonitoringRecord, column: JobMonitoringColumn, showGPUUUID = false) {
  if (column.key === 'gpu_identity') return gpuIdentityValues(row, showGPUUUID)
  return recordValue(row, column.key)
}

export function formatJobCell(row: JobMonitoringRecord, column: JobMonitoringColumn, config: JobMonitoringConfig, showGPUUUID = false) {
  const value = jobColumnRawValue(row, column, showGPUUUID)
  const formatter = jobColumnFormatter(column)
  if (column.key === 'health') return healthText(config, jobStatus(row))
  if (column.key === 'allocated_memory') return formatMemoryAllocation(value)
  if (column.key === 'gpu_usage_percent') return gpuUsageDisplay(row)
  if (formatter === 'gpu_identity') return compactList(gpuIdentityValues(row, showGPUUUID))
  return formatConfiguredValue(value, formatter, column.unit)
}

export function formatMemoryAllocation(value: unknown) {
  return isFiniteNumber(value as number) && Number(value) > 0 ? formatBytes(Number(value)) : '无限制'
}

export function gpuUsageDisplay(row: JobMonitoringRecord) {
  const usage = coalesceRecordValue(row, 'gpu_usage_percent', 'job.gpu_usage_percent')
  if (isFiniteNumber(usage as number)) return formatPercent(Number(usage))
  const allocated = Number(coalesceRecordValue(row, 'allocated_gpu', 'job.allocated_gpu') || 0)
  if (allocated <= 0) return '-'
  const processes = Number(coalesceRecordValue(row, 'gpu_processes', 'job.gpu_processes') || 0)
  return processes > 0 ? '暂无法关联作业级利用率' : '未检测到 GPU 进程'
}

export function formatConfiguredValue(value: unknown, formatter = '', unit = '') {
  if (formatter === 'list') return compactList(value as string[] | undefined)
  if (formatter === 'time') return typeof value === 'number' ? formatUnixSeconds(value) : formatTime(value as string | undefined)
  if (formatter === 'duration') return formatDurationSeconds(value as number | undefined)
  if (formatter === 'cores') return formatCores(value as number | undefined)
  if (formatter === 'cores_optional') return formatOptionalCores(value as number | undefined)
  if (formatter === 'percent') return formatPercent(value as number | undefined)
  if (formatter === 'bytes') return formatBytes(value as number | undefined)
  if (formatter === 'bytes_optional') return formatOptionalBytes(value as number | undefined)
  if (formatter === 'rate') return formatRate(value as number | undefined)
  if (formatter === 'integer') return formatInteger(value as number | undefined)
  if (formatter === 'integer_positive_optional') return formatOptionalPositiveInteger(value as number | undefined)
  if (formatter === 'gpu_optional') return formatOptionalGPUCount(value as number | undefined)
  if (formatter === 'number') return isFiniteNumber(value as number) ? formatInteger(value as number) : '-'
  if (!formatter && unit === 'B') return formatBytes(value as number | undefined)
  if (!formatter && unit === 'B/s') return formatRate(value as number | undefined)
  if (!formatter && unit === 'cores') return formatCores(value as number | undefined)
  if (!formatter && unit === 'count') return formatInteger(value as number | undefined)
  if (value === null || value === undefined || value === '') return '-'
  return String(value)
}

export function formatOptionalPositiveInteger(value?: number) {
  if (!isFiniteNumber(value) || value <= 0) return '-'
  return formatInteger(value)
}

export function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

export function formatUnixSeconds(value?: number) {
  if (!isFiniteNumber(value) || value <= 0) return '-'
  return new Date(value * 1000).toLocaleString()
}

export function compactList(values?: string[]) {
  if (!values || values.length === 0) return '-'
  if (values.length <= 4) return values.join(', ')
  return `${values.slice(0, 4).join(', ')} 等 ${values.length} 个`
}

export function fullList(values?: string[]) {
  if (!values || values.length === 0) return '-'
  return values.join(', ')
}

export function hasHiddenListItems(values?: string[]) {
  return Boolean(values && values.length > 4)
}

export function recordList(row: JobMonitoringRecord, key: string) {
  const value = recordValue(row, key)
  if (Array.isArray(value)) return value.map((item) => String(item).trim()).filter(Boolean)
  if (typeof value === 'string') return value.split(/[,;\s]+/).map((item) => item.trim()).filter(Boolean)
  return []
}

export function recordString(row: JobMonitoringRecord, key: string) {
  const value = recordValue(row, key)
  return typeof value === 'string' ? value : ''
}

export function recordValue(row: JobMonitoringRecord, key: string): unknown {
  if (row.values && key in row.values) return row.values[key]
  if (row.labels && key in row.labels) return row.labels[key]
  if (key === 'observed_at') return row.observed_at
  if (key === 'health') return row.status
  if (key === 'job_id') return row.id
  return undefined
}

export function detailRows(values?: Record<string, unknown>, predicate?: (key: string) => boolean) {
  return Object.entries(values || {})
    .filter(([key]) => (predicate ? predicate(key) : true))
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([key, value]) => ({
      key,
      value,
      display: formatDetailValue(value),
    }))
}

export function buildExecutionInfoRows(record: JobMonitoringRecord | null) {
  return [
    { key: 'job.workdir', label: '执行目录', candidates: ['job.workdir', 'workdir', 'WorkDir'] },
    { key: 'job.command', label: '执行命令', candidates: ['job.command', 'command', 'Command'] },
    { key: 'job.stdout', label: '标准输出', candidates: ['job.stdout', 'stdout', 'StdOut'] },
    { key: 'job.stderr', label: '标准错误', candidates: ['job.stderr', 'stderr', 'StdErr'] },
  ]
    .map((item) => ({
      key: item.key,
      label: item.label,
      value: firstRecordDetailValue(record, item.candidates),
      display: formatDetailValue(firstRecordDetailValue(record, item.candidates)),
    }))
    .filter((item) => item.value !== undefined && item.value !== null && item.display !== '-')
}

export function buildJobDetailGroups(row: JobMonitoringRecord | null, config: JobMonitoringConfig) {
  if (!row) return []
  return [
    {
      key: 'basic',
      title: '基本信息',
      items: [
        detailGroupItem(row, 'job_id', '作业 ID', '', config),
        detailGroupItem(row, 'user', '用户', '', config),
        detailGroupItem(row, 'job_name', '名称', '', config),
        detailGroupItem(row, 'partition', '分区', '', config),
        detailGroupItem(row, 'account', '账户', '', config),
        detailGroupItem(row, 'programs', '程序', 'list', config),
        detailGroupItem(row, 'roles', '节点类型', 'list', config),
      ],
    },
    {
      key: 'schedule',
      title: '调度状态',
      items: [
        detailGroupItem(row, 'state', '状态', 'state', config),
        detailGroupItem(row, 'health', '健康', 'health', config),
        detailGroupItem(row, 'reason', detailReasonTitle(row), '', config),
        detailGroupItem(row, 'nodes', '运行节点', 'list', config),
        detailGroupItem(row, 'submit_time', '提交时间', 'time', config),
        detailGroupItem(row, 'start_time', '开始时间', 'time', config),
        detailGroupItem(row, 'elapsed_seconds', '运行时长', 'duration', config),
        detailGroupItem(row, 'queue_seconds', '排队时长', 'duration', config),
        detailGroupItem(row, 'time_left_seconds', '剩余时间', 'duration', config),
      ],
    },
    {
      key: 'resources',
      title: '资源使用',
      items: [
        detailGroupItem(row, 'allocated_cpu', '申请 CPU', 'cores_optional', config),
        detailGroupItem(row, 'cpu', 'CPU 使用', 'cores', config),
        detailGroupItem(row, 'cpu_usage_percent', '占申请 CPU', 'percent', config),
        detailGroupItem(row, 'allocated_memory', '申请内存', 'bytes_optional', config),
        detailGroupItem(row, 'memory', '内存使用', 'bytes', config),
        detailGroupItem(row, 'allocated_gpu', '申请 GPU', 'gpu_optional', config),
        detailGroupItem(row, 'gpu_usage_percent', 'GPU 利用率', 'percent', config),
        detailGroupItem(row, 'gpu_memory', 'GPU 显存', 'bytes_optional', config),
        detailGroupItem(row, 'gpu_indexes', 'GPU 编号', 'list', config),
        detailGroupItem(row, 'gpu_uuids', 'GPU UUID', 'list', config),
      ],
    },
    {
      key: 'io_process',
      title: 'IO 与进程',
      items: [
        detailGroupItem(row, 'read_bps', '读取速率', 'rate', config),
        detailGroupItem(row, 'write_bps', '写入速率', 'rate', config),
        detailGroupItem(row, 'processes', '进程数', 'integer', config),
        detailGroupItem(row, 'gpu_processes', 'GPU 进程', 'integer_positive_optional', config),
      ],
    },
  ]
    .map((group) => ({ ...group, items: group.items.filter((item) => item.display !== '-') }))
    .filter((group) => group.items.length)
}

export function detailGroupItem(row: JobMonitoringRecord, key: string, label: string, formatter = '', config = defaultJobMonitoringConfig) {
  const value = key === 'job_id' ? row.id : coalesceRecordValue(row, key, `job.${key}`)
  return {
    key,
    label,
    value,
    display: key === 'allocated_memory'
      ? formatMemoryAllocation(value)
      : key === 'gpu_usage_percent'
        ? gpuUsageDisplay(row)
        : formatter === 'state'
          ? stateText(String(value || ''))
          : formatter === 'health'
            ? healthText(config, String(value || jobStatus(row) || ''))
            : formatter === 'list'
              ? compactList(recordList(row, key))
              : formatConfiguredValue(value, formatter),
  }
}

export function coalesceRecordValue(row: JobMonitoringRecord, ...keys: string[]) {
  for (const key of keys) {
    const value = recordValue(row, key)
    if (value !== undefined && value !== null && value !== '') return value
  }
  return undefined
}

export function firstRecordDetailValue(row: JobMonitoringRecord | null, keys: string[]) {
  if (!row) return undefined
  return coalesceRecordValue(row, ...keys)
}

export function accountDisplay(row: JobMonitoringRecord | null) {
  if (!row) return '-'
  const account = String(coalesceRecordValue(row, 'account', 'job.account') ?? '').trim()
  const user = String(coalesceRecordValue(row, 'user', 'job.user') ?? recordString(row, 'user') ?? '').trim()
  if (!account || account === '-' || account === user) return '-'
  return account
}

export function formatDetailValue(value: unknown): string {
  if (Array.isArray(value)) return value.length ? value.map((item) => formatDetailValue(item)).join(', ') : '[]'
  if (value && typeof value === 'object') return JSON.stringify(value)
  if (typeof value === 'boolean') return value ? 'true' : 'false'
  if (value === null) return 'null'
  if (value === undefined || value === '') return '-'
  return String(value)
}

export function healthTagType(config: JobMonitoringConfig, value?: string) {
  return healthLabel(config, value).type || 'info'
}

export function healthText(config: JobMonitoringConfig, value?: string) {
  return healthLabel(config, value).label
}

export function stateTagType(value?: string) {
  const state = normalizeJobState(value)
  if (state === 'RUNNING') return 'success'
  if (state === 'PENDING') return 'warning'
  if (state === 'CONFIGURING' || state === 'RESIZING' || state === 'SIGNALING' || state === 'STAGE_OUT') return 'primary'
  if (state === 'COMPLETING' || state === 'SUSPENDED' || state === 'STOPPED') return 'info'
  if (['FAILED', 'CANCELLED', 'TIMEOUT', 'NODE_FAIL', 'OUT_OF_MEMORY', 'BOOT_FAIL', 'DEADLINE'].includes(state)) return 'danger'
  return 'info'
}

export function stateText(value?: string) {
  const state = normalizeJobState(value)
  const labels: Record<string, string> = {
    RUNNING: '运行中',
    PENDING: '排队中',
    CONFIGURING: '调度中',
    COMPLETING: '结束中',
    SUSPENDED: '已暂停',
    STOPPED: '已停止',
    RESIZING: '调整中',
    SIGNALING: '信号处理中',
    STAGE_OUT: '收尾中',
    COMPLETED: '已完成',
    CANCELLED: '已取消',
    FAILED: '失败',
    TIMEOUT: '超时',
    NODE_FAIL: '节点失败',
    OUT_OF_MEMORY: '内存超限',
    BOOT_FAIL: '启动失败',
  }
  return labels[state] || value || '-'
}

export function recordTypeText(row?: JobMonitoringRecord | null) {
  if (!row) return '-'
  const label = recordString(row, 'record_type_label')
  if (label) return label
  const normalized = recordString(row, 'record_type').toLowerCase()
  const labels: Record<string, string> = {
    normal: '普通作业',
    array_task: '数组子任务',
    array_task_alias: '数组子任务',
    array_range: '数组范围占位',
    array_parent: '数组父/汇总',
    detail_mismatch: '详情疑似串用',
    runtime_summary: '运行汇总',
    unknown: '未知记录',
  }
  return labels[normalized] || '普通作业'
}

export function normalizeJobState(value?: string) {
  return String(value || '').trim().toUpperCase()
}

export function healthLabel(config: JobMonitoringConfig, value?: string) {
  const matched = config.health_labels?.find((item) => item.value === value)
  return matched || { value: value || 'unknown', label: value || '未知', type: 'info' }
}

export function allocationHelp(config: JobMonitoringConfig, value?: string) {
  const matched = config.allocation_accuracy_labels?.find((item) => item.value === value)
  return matched?.label || value || '缺少 Slurm 申请量指标。'
}

export function detailReasonTitle(row: JobMonitoringRecord) {
  return normalizeJobState(recordString(row, 'state')) === 'RUNNING' ? '运行节点' : '排队/调度原因'
}

export function detailReasonValue(row: JobMonitoringRecord) {
  if (normalizeJobState(recordString(row, 'state')) === 'RUNNING') {
    return compactList(recordList(row, 'nodes').length ? recordList(row, 'nodes') : recordList(row, 'job.nodes'))
  }
  return recordString(row, 'reason') || '-'
}

export function renderJobTemplate(template: string, row: JobMonitoringRecord, variables: JobMonitoringTooltipVariable[]) {
  const variableMap = Object.fromEntries(variables.map((item) => [item.name, item]))
  return template.replace(/\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}/g, (_, name: string) => {
    const variable = variableMap[name]
    if (variable) return stringifyJobTemplateValue(variable.source, row, variable)
    return stringifyJobTemplateValue(name, row)
  })
}

export function stringifyJobTemplateValue(key: string, row: JobMonitoringRecord, variable?: { format?: string; join?: string }) {
  const derived: Record<string, unknown> = {
    allocation_help: recordValue(row, 'allocation_help'),
    gpu_identity: gpuIdentityValues(row),
    health_text: recordString(row, 'health') || row.status,
    observed_time: formatTime(recordString(row, 'observed_at')),
    submit_time_text: formatTime(recordString(row, 'submit_time')),
    start_time_text: formatTime(recordString(row, 'start_time')),
  }
  const value = key in derived ? derived[key] : recordValue(row, key)
  const format = variable?.format || ''
  if (Array.isArray(value)) return value.length ? value.map((item) => String(item)).join(variable?.join || ', ') : '-'
  if (typeof value === 'number') {
    if (format === 'bytes') return formatBytes(value)
    if (format === 'cores') return formatCores(value)
    if (format === 'percent') return formatPercent(value)
    if (format === 'rate') return formatRate(value)
    if (format === 'integer') return formatInteger(value)
    if (format === 'duration') return formatDurationSeconds(value)
    if (format === 'time') return formatUnixSeconds(value)
    return String(value)
  }
  if (typeof value === 'boolean') return value ? 'true' : 'false'
  if (value === null || value === undefined || value === '') return '-'
  return String(value)
}

export function rankingMetricRawValue(row: JobMonitoringRecord, block?: JobMonitoringTopConfig) {
  const sortBy = block?.sort_by || 'cpu'
  if (sortBy === 'io') return Number(recordValue(row, 'io') ?? Number(recordValue(row, 'read_bps') || 0) + Number(recordValue(row, 'write_bps') || 0))
  const field = sortBy === 'read' ? 'read_bps' : sortBy === 'write' ? 'write_bps' : sortBy === 'gpu_usage' ? 'gpu_usage_percent' : sortBy === 'cpu_usage' ? 'cpu_usage_percent' : sortBy
  const value = recordValue(row, field)
  return typeof value === 'number' && Number.isFinite(value) ? value : 0
}

export function rankingMetricValue(row: JobMonitoringRecord, block?: JobMonitoringTopConfig) {
  return formatConfiguredValue(rankingMetricRawValue(row, block), block?.formatter || topMetricFormatter(block))
}

export function topMetricFormatter(block?: JobMonitoringTopConfig) {
  const sortBy = block?.sort_by || ''
  if (sortBy === 'cpu' || sortBy === 'allocated_cpu') return 'cores'
  if (sortBy === 'memory' || sortBy === 'allocated_memory' || sortBy === 'gpu_memory') return 'bytes'
  if (sortBy === 'read' || sortBy === 'write' || sortBy === 'io' || sortBy.endsWith('_bps')) return 'rate'
  if (sortBy === 'cpu_usage' || sortBy === 'cpu_usage_percent' || sortBy === 'gpu_usage' || sortBy === 'gpu_usage_percent') return 'percent'
  if (sortBy === 'elapsed_seconds' || sortBy === 'queue_seconds' || sortBy === 'time_left_seconds') return 'duration'
  if (sortBy === 'submit_time' || sortBy === 'start_time') return 'time'
  if (sortBy === 'processes' || sortBy === 'gpu_processes' || sortBy === 'allocated_gpu') return 'integer'
  return ''
}

export function topMetricTitle(block?: JobMonitoringTopConfig) {
  if (block?.metric_title) return block.metric_title
  const sortBy = block?.sort_by || ''
  if (sortBy === 'cpu') return 'CPU 使用'
  if (sortBy === 'memory') return '内存使用'
  if (sortBy === 'io') return 'IO 速率'
  if (sortBy === 'gpu_memory') return 'GPU 显存'
  return '指标值'
}

export function jobTableSortField(prop: string | undefined, columns: JobMonitoringColumn[], showGPUUUID = false) {
  const configured = columns.find((item) => jobColumnProp(item, showGPUUUID) === prop || item.key === prop)
  if (configured?.sort_key) return configured.sort_key
  const map: Record<string, string> = {
    cpu: 'cpu',
    allocated_cpu: 'allocated_cpu',
    cpu_usage_percent: 'cpu_usage',
    memory: 'memory',
    allocated_memory: 'allocated_memory',
    read_bps: 'read',
    write_bps: 'write',
    processes: 'processes',
    allocated_gpu: 'allocated_gpu',
    gpu_usage_percent: 'gpu_usage',
    gpu_memory: 'gpu_memory',
    gpu_processes: 'gpu_processes',
    submit_time: 'submit_time',
    start_time: 'start_time',
    elapsed_seconds: 'elapsed_seconds',
    queue_seconds: 'queue_seconds',
    time_left_seconds: 'time_left_seconds',
  }
  return prop ? map[prop] : undefined
}

export function gpuIdentityValues(row: JobMonitoringRecord, showGPUUUID = false) {
  const preferred = showGPUUUID ? recordValue(row, 'gpu_uuids') : recordValue(row, 'gpu_indexes')
  return (preferred || recordValue(row, 'gpu_identity')) as string[] | undefined
}

export function jobStatus(row: JobMonitoringRecord) {
  return recordString(row, 'health') || row.status || undefined
}

export function detailTrendJobIDs(row: JobMonitoringRecord) {
  return uniqueStrings([
    row.id,
    recordString(row, 'job_id'),
    recordString(row, 'job.id'),
    recordString(row, 'job.internal_id'),
    recordString(row, 'internal_job_id'),
  ])
}

export function uniqueStrings(values: Array<unknown>) {
  return Array.from(new Set(values.map((item) => String(item || '').trim()).filter(Boolean)))
}

export function detailTrendRange(row: JobMonitoringRecord) {
  const range = detailTrendRangeForMode(row, '24h')
  return {
    from: range?.[0] || '',
    to: range?.[1] || '',
  }
}

export function detailTrendRangeForMode(row: JobMonitoringRecord, mode: string): [string, string] | null {
  const now = new Date()
  const observed = validDate(recordString(row, 'observed_at')) || validDate(row.observed_at)
  const end = observed && observed.getTime() > now.getTime() ? observed : now
  if (mode === '1h') return [toDateTimeValue(new Date(end.getTime() - 60 * 60 * 1000)), toDateTimeValue(new Date(end.getTime() + 60 * 1000))]
  if (mode === '6h') return [toDateTimeValue(new Date(end.getTime() - 6 * 60 * 60 * 1000)), toDateTimeValue(new Date(end.getTime() + 60 * 1000))]
  if (mode === '24h') return [toDateTimeValue(new Date(end.getTime() - 24 * 60 * 60 * 1000)), toDateTimeValue(new Date(end.getTime() + 60 * 1000))]

  const from = validDate(String(coalesceRecordValue(row, 'first_observed_at', 'start_time', 'submit_time') || ''))
  const lifecycleEnd = validDate(String(coalesceRecordValue(row, 'end_observed_at', 'last_observed_at', 'last_seen_at', 'observed_at') || '')) || end
  if (!from || !lifecycleEnd) return null
  return [toDateTimeValue(from), toDateTimeValue(new Date(Math.max(lifecycleEnd.getTime(), from.getTime()) + 60 * 1000))]
}

export function detailTrendStep(range: [string, string] | null) {
  if (!range) return '5m'
  const from = validDate(range[0])
  const to = validDate(range[1])
  if (!from || !to) return '5m'
  const duration = to.getTime() - from.getTime()
  if (duration <= 2 * 60 * 60 * 1000) return '1m'
  if (duration <= 12 * 60 * 60 * 1000) return '5m'
  if (duration <= 48 * 60 * 60 * 1000) return '15m'
  return '1h'
}

function toDateTimeValue(value: Date) {
  const offset = -value.getTimezoneOffset()
  const sign = offset >= 0 ? '+' : '-'
  const abs = Math.abs(offset)
  const hours = String(Math.floor(abs / 60)).padStart(2, '0')
  const minutes = String(abs % 60).padStart(2, '0')
  return `${value.getFullYear()}-${String(value.getMonth() + 1).padStart(2, '0')}-${String(value.getDate()).padStart(2, '0')}T${String(value.getHours()).padStart(2, '0')}:${String(value.getMinutes()).padStart(2, '0')}:${String(value.getSeconds()).padStart(2, '0')}${sign}${hours}:${minutes}`
}

export function normalizeDetailTrendSamples(samples: JobArchiveSample[]) {
  const seen = new Set<string>()
  return samples
    .filter((item) => Number.isFinite(new Date(item.observed_at).getTime()))
    .sort((left, right) => new Date(left.observed_at).getTime() - new Date(right.observed_at).getTime())
    .filter((item) => {
      const key = `${item.observed_at}:${item.job_id}`
      if (seen.has(key)) return false
      seen.add(key)
      return true
    })
}

export function validDate(value?: string | null) {
  if (!value) return null
  const timestamp = new Date(value).getTime()
  return Number.isFinite(timestamp) ? new Date(timestamp) : null
}

export function validUnixSeconds(value: unknown) {
  const parsed = Number(value)
  if (!Number.isFinite(parsed) || parsed <= 0) return null
  return new Date(parsed * 1000)
}
