<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">作业监控</h1>
        <p class="page-subtitle">基于 Slurm 与节点侧 Job 指标展示当前作业资源占用</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
      </el-space>
    </div>

    <section class="panel filter-panel">
      <div class="job-toolbar">
        <el-select v-model="clusterID" placeholder="选择集群" class="cluster-select" filterable>
          <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id">
            <span>{{ cluster.name }}</span>
            <span class="option-code">{{ cluster.code }}</span>
          </el-option>
        </el-select>
        <el-input v-model="user" placeholder="用户" clearable class="filter-input" />
        <el-input v-model="node" placeholder="节点" clearable class="filter-input" />
        <el-select v-model="sortBy" placeholder="排序" class="filter-select" @change="handleSortByChange">
          <el-option v-for="item in sortOptions" :key="item.value" :label="item.label" :value="item.value" />
        </el-select>
      </div>
    </section>

    <section class="job-overview">
      <div class="summary-panel">
        <el-alert
          v-if="response?.message"
          :title="response.message"
          type="info"
          show-icon
          :closable="false"
          class="message-alert"
        />

        <div class="summary-grid">
          <div class="summary-item primary">
            <span>运行 Job</span>
            <strong>{{ summary.running_jobs }}</strong>
          </div>
          <div class="summary-item primary">
            <span>活跃用户</span>
            <strong>{{ summary.active_users }}</strong>
          </div>
          <div class="summary-item primary">
            <span>CPU 使用核数</span>
            <strong>{{ formatCores(summary.total_cpu) }}</strong>
          </div>
          <div class="summary-item primary">
            <span>作业内存</span>
            <strong>{{ formatBytes(summary.total_memory) }}</strong>
          </div>
          <div class="summary-item">
            <span>申请核数</span>
            <strong>{{ formatCores(summary.total_allocated_cpu) }}</strong>
          </div>
          <div class="summary-item">
            <span>IO 读取</span>
            <strong>{{ formatRate(summary.total_read_bps) }}</strong>
          </div>
          <div class="summary-item">
            <span>IO 写入</span>
            <strong>{{ formatRate(summary.total_write_bps) }}</strong>
          </div>
          <div class="summary-item">
            <span>申请 GPU</span>
            <strong>{{ formatGPUCount(summary.total_allocated_gpu) }}</strong>
          </div>
          <div class="summary-item">
            <span>GPU 显存</span>
            <strong>{{ formatBytes(summary.total_gpu_memory) }}</strong>
          </div>
          <div class="summary-item">
            <span>GPU 进程</span>
            <strong>{{ formatInteger(summary.total_gpu_processes) }}</strong>
          </div>
          <div class="summary-item risk">
            <span>疑似闲置</span>
            <strong>{{ summary.idle_jobs }}</strong>
          </div>
          <div class="summary-item risk">
            <span>疑似超额运行</span>
            <strong>{{ summary.overloaded_jobs }}</strong>
          </div>
          <div v-if="jobConfig.show_unbounded_memory" class="summary-item risk">
            <span>内存未限制</span>
            <strong>{{ summary.unbounded_memory_jobs }}</strong>
          </div>
        </div>
      </div>

      <div class="ranking-panel">
        <el-tabs v-model="rankingTab" class="ranking-tabs">
          <el-tab-pane label="CPU" name="cpu" />
          <el-tab-pane label="内存" name="memory" />
          <el-tab-pane label="IO" name="io" />
          <el-tab-pane label="GPU" name="gpu" />
        </el-tabs>
        <el-table :data="rankingRows" size="small" border class="ranking-table">
          <el-table-column prop="job_id" label="Job ID" min-width="110" sortable />
          <el-table-column prop="user" label="用户" min-width="110" show-overflow-tooltip sortable />
          <el-table-column :label="rankingMetricLabel" min-width="120" sortable :sort-method="rankingSortMethod">
            <template #default="{ row }">{{ rankingMetricValue(row) }}</template>
          </el-table-column>
        </el-table>
      </div>
    </section>

    <section class="panel detail-panel">
      <div class="table-header">
        <div>
          <div class="section-title">作业明细</div>
          <div class="section-meta">共 {{ response?.total || 0 }} 条，当前 {{ response?.items?.length || 0 }} 条</div>
        </div>
        <el-checkbox v-model="showGPUUUID">显示 GPU UUID</el-checkbox>
      </div>
      <div class="panel-body">
        <el-table :data="response?.items || []" v-loading="loading" border class="job-table" size="small" @sort-change="handleJobTableSort">
          <el-table-column
            v-for="column in jobTableColumns"
            :key="column.key"
            :prop="jobColumnProp(column)"
            :label="jobColumnLabel(column)"
            :min-width="jobColumnMinWidth(column)"
            :width="jobColumnWidth(column)"
            :fixed="column.key === 'job_id' ? 'left' : false"
            :sortable="jobColumnSortable(column)"
            :sort-method="jobColumnSortMethod(column)"
          >
            <template #default="{ row }">
              <el-tooltip :content="columnTooltip(column.key, row, jobColumnFallbackTooltip(column, row))" placement="top" :disabled="!shouldShowColumnTooltip(column, row)">
                <el-tag v-if="column.key === 'health'" size="small" :type="healthTagType(row.health)">{{ healthText(row.health) }}</el-tag>
                <el-tag v-else-if="column.key === 'state'" size="small" type="success">{{ formatJobCell(row, column) }}</el-tag>
                <span v-else class="list-value">{{ formatJobCell(row, column) }}</span>
              </el-tooltip>
            </template>
          </el-table-column>
        </el-table>
        <div class="pagination">
          <el-pagination
            background
            layout="total, sizes, prev, pager, next"
            :total="response?.total || 0"
            :page-sizes="[50, 100, 200, 500]"
            v-model:current-page="jobPage"
            v-model:page-size="jobPageSize"
            @current-change="handleJobPageChange"
            @size-change="handleJobPageSizeChange"
          />
        </div>
        <div class="meta-line">
          <span>来源：{{ response?.source || '-' }}</span>
          <span>窗口：{{ response?.rate_window || '5m' }}</span>
          <span>{{ response?.cache_hit ? '缓存命中' : '实时查询' }}</span>
          <span>观测时间：{{ formatTime(response?.observed_at) }}</span>
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getClusters, type ClusterItem } from '../api/assets'
import { getJobMonitoring, type JobMonitoringColumn, type JobMonitoringItem, type JobMonitoringResponse } from '../api/jobs'
import {
  formatBytes,
  formatCores,
  formatDurationSeconds,
  formatGPUCount,
  formatInteger,
  formatOptionalBytes,
  formatOptionalCores,
  formatOptionalGPUCount,
  formatPercent,
  formatRate,
  isFiniteNumber,
} from '../utils/format'

const loading = ref(false)
const defaultClusterCode = 'hanhai20'
const jobsClusterStorageKey = 'ops.jobs.cluster_id'
const jobsPageStorageKey = 'ops.jobs.page'
const jobsPageSizeStorageKey = 'ops.jobs.page_size'
const jobsSortByStorageKey = 'ops.jobs.sort_by'
const jobsSortOrderStorageKey = 'ops.jobs.sort_order'
const clusters = ref<ClusterItem[]>([])
const clusterID = ref<number>()
const user = ref('')
const node = ref('')
const sortBy = ref(storedString(jobsSortByStorageKey, 'cpu'))
const sortOrder = ref<'asc' | 'desc'>(storedString(jobsSortOrderStorageKey, 'desc') === 'asc' ? 'asc' : 'desc')
const showGPUUUID = ref(false)
const rankingTab = ref<'cpu' | 'memory' | 'io' | 'gpu'>('cpu')
const response = ref<JobMonitoringResponse | null>(null)
const jobPage = ref(storedNumber(jobsPageStorageKey) || 1)
const jobPageSize = ref(storedNumber(jobsPageSizeStorageKey) || 100)
let initialized = false
const serverSortableJobFields = new Set([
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

const summary = computed(() => response.value?.summary || {
  running_jobs: 0,
  active_users: 0,
  total_cpu: 0,
  total_allocated_cpu: 0,
  total_memory: 0,
  total_read_bps: 0,
  total_write_bps: 0,
  total_processes: 0,
  total_allocated_gpu: 0,
  total_gpu_memory: 0,
  total_gpu_processes: 0,
  idle_jobs: 0,
  overloaded_jobs: 0,
  unbounded_memory_jobs: 0,
})
const defaultJobColumns = [
  ['job_id', 'Job ID'],
  ['user', '用户'],
  ['job_name', '名称'],
  ['state', '状态'],
  ['health', '健康'],
  ['nodes', '节点'],
  ['programs', '程序'],
  ['partition', '分区'],
  ['roles', '节点类型'],
  ['submit_time', '提交时间'],
  ['start_time', '开始时间'],
  ['elapsed_seconds', '运行时长'],
  ['queue_seconds', '排队时长'],
  ['time_left_seconds', '剩余时间'],
  ['cpu', 'CPU 使用核数'],
  ['allocated_cpu', '申请核数'],
  ['cpu_usage_percent', 'CPU 利用率'],
  ['memory', '作业内存'],
  ['read_bps', '读取'],
  ['write_bps', '写入'],
  ['processes', '进程'],
  ['allocated_gpu', '申请 GPU'],
  ['gpu_usage_percent', 'GPU 利用率'],
  ['gpu_memory', 'GPU 显存'],
  ['gpu_processes', 'GPU 进程'],
  ['gpu_identity', 'GPU 序号'],
  ['observed_at', '观测时间'],
].map(([key, title]) => ({ key, title, enabled: true, formatter: defaultColumnFormatter(key), tooltip_template: defaultColumnTooltip(key), tooltip_variables: defaultColumnTooltipVariables(key) }))
const jobConfig = computed(() => response.value?.config || {
  idle_cpu_usage_percent: 10,
  overloaded_cpu_usage_percent: 120,
  show_unbounded_memory: false,
  columns: defaultJobColumns,
  queries: [],
  derived_fields: [],
  sort_options: [],
  health_labels: [],
  allocation_accuracy_labels: [],
})
const sortOptions = computed(() => jobConfig.value.sort_options?.length ? jobConfig.value.sort_options : [
  { label: columnTitle('cpu'), value: 'cpu' },
  { label: columnTitle('cpu_usage_percent'), value: 'cpu_usage' },
  { label: columnTitle('memory'), value: 'memory' },
  { label: 'IO 总量', value: 'io' },
])
const jobColumnMap = computed(() => {
  const entries = (jobConfig.value.columns?.length ? jobConfig.value.columns : defaultJobColumns).map((item) => [item.key, item])
  return Object.fromEntries(entries)
})
const jobTableColumns = computed(() => (jobConfig.value.columns?.length ? jobConfig.value.columns : defaultJobColumns).filter((item) => item.enabled !== false))

const rankingRows = computed(() => {
  if (rankingTab.value === 'memory') return response.value?.top_memory || []
  if (rankingTab.value === 'io') return response.value?.top_io || []
  if (rankingTab.value === 'gpu') return response.value?.top_gpu || []
  return response.value?.top_cpu || []
})

const rankingMetricLabel = computed(() => {
  if (rankingTab.value === 'memory') return '内存'
  if (rankingTab.value === 'io') return 'IO'
  if (rankingTab.value === 'gpu') return '显存'
  return '使用核数'
})

async function loadClusters() {
  const result = await getClusters({ page: 1, page_size: 100 })
  clusters.value = result.items
  if (!clusterID.value) {
    const storedClusterID = storedNumber(jobsClusterStorageKey)
    const storedCluster = result.items.find((item) => item.id === storedClusterID)
    const defaultCluster = result.items.find((item) => item.code === defaultClusterCode) || result.items[0]
    clusterID.value = storedCluster?.id || defaultCluster?.id
    if (clusterID.value) storeNumber(jobsClusterStorageKey, clusterID.value)
  }
}

async function loadData() {
  if (!clusterID.value) return
  loading.value = true
  try {
    response.value = await getJobMonitoring({
      cluster_id: clusterID.value,
      user: user.value || undefined,
      node: node.value || undefined,
      sort: sortBy.value,
      sort_order: sortOrder.value,
      page: jobPage.value,
      page_size: jobPageSize.value,
    })
  } catch (error) {
    ElMessage.error('加载作业监控失败')
  } finally {
    loading.value = false
  }
}

function handleJobPageSizeChange() {
  jobPage.value = 1
  storeNumber(jobsPageStorageKey, jobPage.value)
  storeNumber(jobsPageSizeStorageKey, jobPageSize.value)
  loadData()
}

function handleJobPageChange() {
  storeNumber(jobsPageStorageKey, jobPage.value)
  loadData()
}

function handleSortByChange() {
  sortOrder.value = 'desc'
}

function handleJobTableSort(event: { prop?: string; order?: 'ascending' | 'descending' | null }) {
  const nextSort = jobTableSortField(event.prop)
  if (!nextSort || !event.order) return
  sortBy.value = nextSort
  sortOrder.value = event.order === 'ascending' ? 'asc' : 'desc'
  jobPage.value = 1
}

function formatOptionalPositiveInteger(value?: number) {
  if (!isFiniteNumber(value) || value <= 0) return '-'
  return formatInteger(value)
}

function jobColumnProp(column: JobMonitoringColumn) {
  if (column.key === 'gpu_identity') return showGPUUUID.value ? 'gpu_uuids' : 'gpu_indexes'
  return column.key
}

function jobColumnLabel(column: JobMonitoringColumn) {
  if (column.key === 'gpu_identity') return showGPUUUID.value ? 'GPU UUID' : column.title
  return column.title || column.key
}

function jobColumnFormatter(column: JobMonitoringColumn) {
  return column.formatter || defaultColumnFormatter(column.key)
}

function jobColumnWidth(column: JobMonitoringColumn) {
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

function jobColumnMinWidth(column: JobMonitoringColumn) {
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

function jobColumnSortable(column: JobMonitoringColumn) {
  if (serverSortableJobFields.has(column.key)) return 'custom'
  return true
}

function jobColumnSortMethod(column: JobMonitoringColumn) {
  if (serverSortableJobFields.has(column.key)) return undefined
  return (left: JobMonitoringItem, right: JobMonitoringItem) => compareJobColumnValues(jobColumnRawValue(left, column), jobColumnRawValue(right, column))
}

function compareJobColumnValues(left: unknown, right: unknown) {
  if (Array.isArray(left) || Array.isArray(right)) return compactList(left as string[] | undefined).localeCompare(compactList(right as string[] | undefined))
  if (typeof left === 'number' || typeof right === 'number') return (Number(left) || 0) - (Number(right) || 0)
  return String(left || '').localeCompare(String(right || ''))
}

function jobColumnRawValue(row: JobMonitoringItem, column: JobMonitoringColumn) {
  if (column.key === 'gpu_identity') return gpuIdentityValues(row)
  return (row as unknown as Record<string, unknown>)[column.key]
}

function formatJobCell(row: JobMonitoringItem, column: JobMonitoringColumn) {
  const value = jobColumnRawValue(row, column)
  const formatter = jobColumnFormatter(column)
  if (column.key === 'health') return healthText(row.health)
  if (formatter === 'gpu_identity') return compactList(gpuIdentityValues(row))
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
  if (value === null || value === undefined || value === '') return '-'
  return String(value)
}

function jobColumnFallbackTooltip(column: JobMonitoringColumn, row: JobMonitoringItem) {
  const formatter = jobColumnFormatter(column)
  if (formatter === 'list' || formatter === 'gpu_identity') return fullList(jobColumnRawValue(row, column) as string[] | undefined)
  if (column.key === 'allocated_cpu') return allocationHelp(row.allocation_accuracy)
  if (column.key === 'health') return row.health_message || '-'
  return formatJobCell(row, column)
}

function shouldShowColumnTooltip(column: JobMonitoringColumn, row: JobMonitoringItem) {
  const tooltip = columnTooltip(column.key, row, jobColumnFallbackTooltip(column, row))
  const raw = jobColumnRawValue(row, column)
  return Boolean(tooltip && (Array.isArray(raw) ? hasHiddenListItems(raw) : tooltip !== formatJobCell(row, column)))
}

function columnTitle(key: string) {
  return jobColumnMap.value[key]?.title || defaultJobColumns.find((item) => item.key === key)?.title || key
}

function columnTooltip(key: string, row: JobMonitoringItem, fallback = '') {
  const template = jobColumnMap.value[key]?.tooltip_template ?? defaultColumnTooltip(key)
  const variables = jobColumnMap.value[key]?.tooltip_variables || defaultColumnTooltipVariables(key)
  const rendered = template ? renderJobTemplate(template, row, variables) : fallback
  return rendered || fallback
}

function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function formatUnixSeconds(value?: number) {
  if (!isFiniteNumber(value) || value <= 0) return '-'
  return new Date(value * 1000).toLocaleString()
}

function compactList(values?: string[]) {
  if (!values || values.length === 0) return '-'
  if (values.length <= 4) return values.join(', ')
  return `${values.slice(0, 4).join(', ')} 等 ${values.length} 个`
}

function fullList(values?: string[]) {
  if (!values || values.length === 0) return '-'
  return values.join(', ')
}

function renderJobTemplate(template: string, row: JobMonitoringItem, variables: { name: string; source: string; format?: string; join?: string }[]) {
  const variableMap = Object.fromEntries(variables.map((item) => [item.name, item]))
  return template.replace(/\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}/g, (_, name: string) => {
    const variable = variableMap[name]
    if (variable) return stringifyJobTemplateValue(variable.source, row, variable)
    return stringifyJobTemplateValue(name, row)
  })
}

function stringifyJobTemplateValue(key: string, row: JobMonitoringItem, variable?: { format?: string; join?: string }) {
  const derived: Record<string, unknown> = {
    allocation_help: row.allocation_help || allocationHelp(row.allocation_accuracy),
    gpu_identity: gpuIdentityValues(row),
    health_text: healthText(row.health),
    observed_time: formatTime(row.observed_at),
    submit_time_text: formatTime(row.submit_time),
    start_time_text: formatTime(row.start_time),
  }
  const value = key in derived ? derived[key] : (row as unknown as Record<string, unknown>)[key]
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

function defaultColumnTooltip(key: string) {
  const tooltips: Record<string, string> = {
    user: '{{value}}',
    job_name: '{{value}}',
    health: '{{message}}',
    nodes: '{{items}}',
    programs: '{{items}}',
    partition: '{{value}}',
    roles: '{{items}}',
    allocated_cpu: '{{help}}',
    gpu_identity: '{{items}}',
  }
  return tooltips[key] || ''
}

function defaultColumnFormatter(key: string) {
  const formatters: Record<string, string> = {
    nodes: 'list',
    programs: 'list',
    roles: 'list',
    submit_time: 'time',
    start_time: 'time',
    elapsed_seconds: 'duration',
    queue_seconds: 'duration',
    time_left_seconds: 'duration',
    cpu: 'cores',
    allocated_cpu: 'cores_optional',
    cpu_usage_percent: 'percent',
    memory: 'bytes',
    allocated_memory: 'bytes_optional',
    read_bps: 'rate',
    write_bps: 'rate',
    processes: 'integer',
    allocated_gpu: 'gpu_optional',
    gpu_usage_percent: 'percent',
    gpu_memory: 'bytes_optional',
    gpu_processes: 'integer_positive_optional',
    gpu_identity: 'gpu_identity',
    observed_at: 'time',
  }
  return formatters[key] || ''
}

function defaultColumnTooltipVariables(key: string) {
  const variables: Record<string, { name: string; title?: string; source: string; format?: string; join?: string }[]> = {
    user: [{ name: 'value', title: '用户', source: 'user' }],
    job_name: [{ name: 'value', title: '作业名称', source: 'job_name' }],
    health: [{ name: 'message', title: '健康说明', source: 'health_message' }],
    nodes: [{ name: 'items', title: '完整节点列表', source: 'nodes', format: 'list', join: ', ' }],
    programs: [{ name: 'items', title: '完整程序列表', source: 'programs', format: 'list', join: ', ' }],
    partition: [{ name: 'value', title: '分区', source: 'partition' }],
    roles: [{ name: 'items', title: '完整节点类型列表', source: 'roles', format: 'list', join: ', ' }],
    submit_time: [{ name: 'value', title: '提交时间', source: 'submit_time', format: 'time' }],
    start_time: [{ name: 'value', title: '开始时间', source: 'start_time', format: 'time' }],
    allocated_cpu: [{ name: 'help', title: '申请核数说明', source: 'allocation_help' }],
    gpu_identity: [{ name: 'items', title: 'GPU 序号或 UUID', source: 'gpu_identity', format: 'list', join: ', ' }],
  }
  return variables[key] || []
}

function hasHiddenListItems(values?: string[]) {
  return Boolean(values && values.length > 4)
}

function rankingSortMethod(left: JobMonitoringItem, right: JobMonitoringItem) {
  return rankingMetricRawValue(left) - rankingMetricRawValue(right)
}

function rankingMetricRawValue(row: JobMonitoringItem) {
  if (rankingTab.value === 'memory') return row.memory
  if (rankingTab.value === 'io') return row.read_bps + row.write_bps
  if (rankingTab.value === 'gpu') return row.gpu_memory
  return row.cpu
}

function rankingMetricValue(row: JobMonitoringItem) {
  if (rankingTab.value === 'memory') return formatBytes(row.memory)
  if (rankingTab.value === 'io') return formatRate(row.read_bps + row.write_bps)
  if (rankingTab.value === 'gpu') return formatOptionalBytes(row.gpu_memory)
  return formatCores(row.cpu)
}

function jobTableSortField(prop?: string) {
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

function gpuIdentityValues(row: JobMonitoringItem) {
  return showGPUUUID.value ? row.gpu_uuids : row.gpu_indexes
}

function healthTagType(value?: string) {
  return healthLabel(value).type || 'info'
}

function healthText(value?: string) {
  return healthLabel(value).label
}

function healthLabel(value?: string) {
  const matched = jobConfig.value.health_labels?.find((item) => item.value === value)
  return matched || { value: value || 'unknown', label: value || '未知', type: 'info' }
}

function allocationHelp(value?: string) {
  const matched = jobConfig.value.allocation_accuracy_labels?.find((item) => item.value === value)
  return matched?.label || value || '缺少 Slurm 申请量指标。'
}

watch([clusterID, user, node, sortBy, sortOrder], () => {
  if (!initialized) return
  jobPage.value = 1
  if (clusterID.value) storeNumber(jobsClusterStorageKey, clusterID.value)
  storeNumber(jobsPageStorageKey, jobPage.value)
  storeNumber(jobsPageSizeStorageKey, jobPageSize.value)
  storeString(jobsSortByStorageKey, sortBy.value)
  storeString(jobsSortOrderStorageKey, sortOrder.value)
  loadData()
})

onMounted(async () => {
  try {
    await loadClusters()
    initialized = true
    await loadData()
  } catch (error) {
    ElMessage.error('加载集群失败')
  }
})

function storedNumber(key: string) {
  if (typeof window === 'undefined') return undefined
  const value = Number(window.localStorage.getItem(key))
  return Number.isFinite(value) && value > 0 ? value : undefined
}

function storedString(key: string, fallback: string) {
  if (typeof window === 'undefined') return fallback
  const value = window.localStorage.getItem(key)
  return value || fallback
}

function storeNumber(key: string, value: number) {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(key, String(value))
}

function storeString(key: string, value: string) {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(key, value)
}
</script>

<style scoped>
.filter-panel {
  margin-bottom: 14px;
}

.job-toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  justify-content: flex-start;
  align-items: center;
  padding: 14px 16px;
}

.cluster-select {
  width: 220px;
}

.filter-input {
  width: 180px;
}

.filter-select {
  width: 140px;
}

.option-code {
  float: right;
  color: var(--ops-text-muted);
  font-size: 12px;
  margin-left: 18px;
}

.message-alert {
  margin-bottom: 12px;
}

.job-overview {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(340px, 420px);
  gap: 14px;
  margin-bottom: 14px;
}

.summary-panel,
.ranking-panel {
  border: 1px solid var(--ops-border);
  border-radius: 8px;
  background: #ffffff;
  padding: 14px;
  min-width: 0;
}

.summary-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 10px;
}

.summary-item {
  border: 1px solid var(--ops-border);
  border-radius: 7px;
  padding: 10px;
  background: #ffffff;
  min-width: 0;
}

.summary-item.primary {
  background: #f8fafc;
}

.summary-item.risk strong {
  color: #b45309;
}

.summary-item span {
  display: block;
  color: var(--ops-text-muted);
  font-size: 12px;
  margin-bottom: 6px;
}

.summary-item strong {
  color: var(--ops-text);
  font-size: 18px;
  line-height: 1.2;
  word-break: break-word;
}

.ranking-tabs {
  margin-bottom: 8px;
}

.ranking-table {
  width: 100%;
}

.detail-panel {
  overflow: hidden;
}

.table-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  padding: 14px 16px 8px;
}

.section-title {
  font-weight: 700;
  color: var(--ops-text);
}

.section-meta {
  color: var(--ops-text-muted);
  font-size: 12px;
  margin-top: 3px;
}

.detail-panel .panel-body {
  padding-top: 0;
}

.job-table {
  margin-top: 0;
}

.list-value {
  display: inline-block;
  max-width: 100%;
  vertical-align: top;
}

.meta-line {
  display: flex;
  flex-wrap: wrap;
  gap: 14px;
  color: var(--ops-text-muted);
  font-size: 12px;
  margin-top: 12px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 12px;
}

@media (max-width: 1400px) {
  .summary-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@media (max-width: 1200px) {
  .job-overview {
    grid-template-columns: 1fr;
  }

  .summary-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@media (max-width: 760px) {
  .summary-grid {
    grid-template-columns: 1fr;
  }

  .cluster-select,
  .filter-input,
  .filter-select {
    width: 100%;
  }

  .table-header {
    align-items: flex-start;
    flex-direction: column;
  }
}
</style>
