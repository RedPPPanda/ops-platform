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
          <el-option label="CPU 使用核数" value="cpu" />
          <el-option label="CPU 使用率" value="cpu_usage" />
          <el-option label="内存" value="memory" />
          <el-option label="IO 总量" value="io" />
          <el-option label="读取" value="read" />
          <el-option label="写入" value="write" />
          <el-option label="申请 GPU" value="allocated_gpu" />
          <el-option label="GPU 利用率" value="gpu_usage" />
          <el-option label="GPU 显存" value="gpu_memory" />
          <el-option label="GPU 进程" value="gpu_processes" />
          <el-option label="进程数" value="processes" />
          <el-option label="提交时间" value="submit_time" />
          <el-option label="开始时间" value="start_time" />
          <el-option label="运行时长" value="elapsed_seconds" />
          <el-option label="排队时长" value="queue_seconds" />
          <el-option label="剩余时间" value="time_left_seconds" />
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
          <el-table-column v-if="columnEnabled('job_id')" prop="job_id" :label="columnTitle('job_id')" min-width="120" fixed sortable />
          <el-table-column v-if="columnEnabled('user')" prop="user" :label="columnTitle('user')" min-width="130" sortable>
            <template #default="{ row }">
              <el-tooltip :content="columnTooltip('user', row)" placement="top" :disabled="!columnTooltip('user', row)">
                <span class="list-value">{{ row.user || '-' }}</span>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('job_name')" prop="job_name" :label="columnTitle('job_name')" min-width="150" sortable>
            <template #default="{ row }">
              <el-tooltip :content="columnTooltip('job_name', row)" placement="top" :disabled="!columnTooltip('job_name', row)">
                <span class="list-value">{{ row.job_name || '-' }}</span>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('state')" prop="state" :label="columnTitle('state')" width="100" sortable>
            <template #default="{ row }">
              <el-tag size="small" type="success">{{ row.state || '-' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('health')" prop="health" :label="columnTitle('health')" width="120" sortable>
            <template #default="{ row }">
              <el-tooltip :content="columnTooltip('health', row, row.health_message || '-')" placement="top">
                <el-tag size="small" :type="healthTagType(row.health)">{{ healthText(row.health) }}</el-tag>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('nodes')" :label="columnTitle('nodes')" min-width="220" sortable :sort-method="listSortMethod('nodes')">
            <template #default="{ row }">
              <el-tooltip :content="columnTooltip('nodes', row, fullList(row.nodes))" placement="top" :disabled="!shouldShowListTooltip('nodes', row, row.nodes)">
                <span class="list-value">{{ compactList(row.nodes) }}</span>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('programs')" :label="columnTitle('programs')" min-width="140" sortable :sort-method="listSortMethod('programs')">
            <template #default="{ row }">
              <el-tooltip :content="columnTooltip('programs', row, fullList(row.programs))" placement="top" :disabled="!shouldShowListTooltip('programs', row, row.programs)">
                <span class="list-value">{{ compactList(row.programs) }}</span>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('partition')" prop="partition" :label="columnTitle('partition')" min-width="100" sortable>
            <template #default="{ row }">
              <el-tooltip :content="columnTooltip('partition', row)" placement="top" :disabled="!columnTooltip('partition', row)">
                <span class="list-value">{{ row.partition || '-' }}</span>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('roles')" :label="columnTitle('roles')" min-width="120" sortable :sort-method="listSortMethod('roles')">
            <template #default="{ row }">
              <el-tooltip :content="columnTooltip('roles', row, fullList(row.roles))" placement="top" :disabled="!shouldShowListTooltip('roles', row, row.roles)">
                <span class="list-value">{{ compactList(row.roles) }}</span>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('submit_time')" prop="submit_time" :label="columnTitle('submit_time')" min-width="170" sortable="custom">
            <template #default="{ row }">{{ formatTime(row.submit_time) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('start_time')" prop="start_time" :label="columnTitle('start_time')" min-width="170" sortable="custom">
            <template #default="{ row }">{{ formatTime(row.start_time) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('elapsed_seconds')" prop="elapsed_seconds" :label="columnTitle('elapsed_seconds')" width="120" sortable="custom">
            <template #default="{ row }">{{ formatDurationSeconds(row.elapsed_seconds) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('queue_seconds')" prop="queue_seconds" :label="columnTitle('queue_seconds')" width="120" sortable="custom">
            <template #default="{ row }">{{ formatDurationSeconds(row.queue_seconds) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('time_left_seconds')" prop="time_left_seconds" :label="columnTitle('time_left_seconds')" width="120" sortable="custom">
            <template #default="{ row }">{{ formatDurationSeconds(row.time_left_seconds) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('cpu')" prop="cpu" :label="columnTitle('cpu')" width="130" sortable="custom">
            <template #default="{ row }">{{ formatCores(row.cpu) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('allocated_cpu')" prop="allocated_cpu" :label="columnTitle('allocated_cpu')" width="120" sortable="custom">
            <template #default="{ row }">
              <el-tooltip :content="columnTooltip('allocated_cpu', row, allocationHelp(row.allocation_accuracy))" placement="top">
                <span>{{ formatOptionalCores(row.allocated_cpu) }}</span>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('cpu_usage_percent')" prop="cpu_usage_percent" :label="columnTitle('cpu_usage_percent')" width="120" sortable="custom">
            <template #default="{ row }">{{ formatPercent(row.cpu_usage_percent) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('memory')" prop="memory" width="140" sortable="custom">
            <template #header>
              <el-tooltip content="优先使用 cgroup memory.current；缺失时回退到进程 RSS 汇总，RSS 可能重复计算共享内存页。">
                <span>{{ columnTitle('memory') }}</span>
              </el-tooltip>
            </template>
            <template #default="{ row }">{{ formatBytes(row.memory) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('allocated_memory')" prop="allocated_memory" :label="columnTitle('allocated_memory')" width="110" sortable="custom">
            <template #default="{ row }">{{ row.memory_limit_set ? formatBytes(row.allocated_memory) : '未设置' }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('read_bps')" prop="read_bps" :label="columnTitle('read_bps')" width="120" sortable="custom">
            <template #default="{ row }">{{ formatRate(row.read_bps) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('write_bps')" prop="write_bps" :label="columnTitle('write_bps')" width="120" sortable="custom">
            <template #default="{ row }">{{ formatRate(row.write_bps) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('processes')" prop="processes" :label="columnTitle('processes')" width="90" sortable="custom">
            <template #default="{ row }">{{ formatInteger(row.processes) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('allocated_gpu')" prop="allocated_gpu" :label="columnTitle('allocated_gpu')" width="110" sortable="custom">
            <template #default="{ row }">{{ formatOptionalGPUCount(row.allocated_gpu) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('gpu_usage_percent')" prop="gpu_usage_percent" :label="columnTitle('gpu_usage_percent')" width="120" sortable="custom">
            <template #default="{ row }">{{ formatPercent(row.gpu_usage_percent) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('gpu_memory')" prop="gpu_memory" :label="columnTitle('gpu_memory')" width="120" sortable="custom">
            <template #default="{ row }">{{ formatOptionalBytes(row.gpu_memory) }}</template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('gpu_processes')" prop="gpu_processes" :label="columnTitle('gpu_processes')" width="110" sortable="custom">
            <template #default="{ row }">{{ formatOptionalPositiveInteger(row.gpu_processes) }}</template>
          </el-table-column>
          <el-table-column
            v-if="columnEnabled('gpu_identity')"
            :label="showGPUUUID ? 'GPU UUID' : 'GPU 序号'"
            min-width="180"
            sortable
            :sort-method="listSortMethod(showGPUUUID ? 'gpu_uuids' : 'gpu_indexes')"
          >
            <template #default="{ row }">
              <el-tooltip :content="columnTooltip('gpu_identity', row, fullList(gpuIdentityValues(row)))" placement="top" :disabled="!shouldShowListTooltip('gpu_identity', row, gpuIdentityValues(row))">
                <span class="list-value">{{ compactList(gpuIdentityValues(row)) }}</span>
              </el-tooltip>
            </template>
          </el-table-column>
          <el-table-column v-if="columnEnabled('observed_at')" prop="observed_at" :label="columnTitle('observed_at')" min-width="170" sortable>
            <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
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
import { getJobMonitoring, type JobMonitoringItem, type JobMonitoringResponse } from '../api/jobs'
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
].map(([key, title]) => ({ key, title, enabled: true, tooltip_template: defaultColumnTooltip(key), tooltip_variables: defaultColumnTooltipVariables(key) }))
const jobConfig = computed(() => response.value?.config || {
  idle_cpu_usage_percent: 10,
  overloaded_cpu_usage_percent: 120,
  show_unbounded_memory: false,
  columns: defaultJobColumns,
  queries: [],
  derived_fields: [],
})
const jobColumnMap = computed(() => {
  const entries = (jobConfig.value.columns?.length ? jobConfig.value.columns : defaultJobColumns).map((item) => [item.key, item])
  return Object.fromEntries(entries)
})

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

function columnEnabled(key: string) {
  const item = jobColumnMap.value[key]
  return item ? item.enabled !== false : false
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

function shouldShowListTooltip(key: string, row: JobMonitoringItem, values?: string[]) {
  const configured = jobColumnMap.value[key]?.tooltip_template
  if (configured && configured !== defaultColumnTooltip(key)) return Boolean(columnTooltip(key, row))
  return hasHiddenListItems(values)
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

function listSortMethod(field: 'nodes' | 'programs' | 'roles' | 'gpu_indexes' | 'gpu_uuids') {
  return (left: JobMonitoringItem, right: JobMonitoringItem) => compactList(left[field]).localeCompare(compactList(right[field]))
}

function gpuIdentityValues(row: JobMonitoringItem) {
  return showGPUUUID.value ? row.gpu_uuids : row.gpu_indexes
}

function healthTagType(value?: string) {
  if (value === 'idle') return 'warning'
  if (value === 'overloaded') return 'danger'
  if (value === 'normal') return 'success'
  return 'info'
}

function healthText(value?: string) {
  if (value === 'idle') return '疑似闲置'
  if (value === 'overloaded') return '疑似超额'
  if (value === 'normal') return '正常'
  return '未知'
}

function allocationHelp(value?: string) {
  if (value === 'job') return '来自 Job 级 Slurm 申请 CPU 指标。'
  return '缺少 Slurm 申请量指标。'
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
