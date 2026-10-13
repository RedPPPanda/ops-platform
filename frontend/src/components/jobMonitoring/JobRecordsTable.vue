<template>
  <section class="panel detail-panel">
    <div class="table-header">
      <div>
        <div class="section-title">作业明细</div>
        <div class="section-meta">共 {{ response?.total || 0 }} 条，当前 {{ records.length }} 条</div>
      </div>
      <div class="table-actions">
        <el-segmented v-model="stateFilterModel" :options="jobStateFilterOptions" size="small" />
      </div>
    </div>
    <div class="panel-body">
      <el-table :data="records" v-loading="loading" border class="job-table" size="small" row-key="id" @sort-change="handleTableSort">
        <el-table-column type="expand" width="42">
          <template #default="{ row }">
            <JobNodeContext :cluster-id="clusterId" :record="row" />
          </template>
        </el-table-column>
        <el-table-column
          prop="job_id"
          label="作业ID"
          min-width="130"
          fixed="left"
        >
          <template #default="{ row }">
            <span class="job-id">{{ row.id }}</span>
          </template>
        </el-table-column>
        <el-table-column prop="user" label="用户" min-width="120">
          <template #default="{ row }">
            {{ displayValue(row, 'user') }}
          </template>
        </el-table-column>
        <el-table-column prop="job_name" label="作业名" min-width="180" show-overflow-tooltip>
          <template #default="{ row }">
            {{ displayValue(row, 'job_name') }}
          </template>
        </el-table-column>
        <el-table-column prop="state" label="状态" width="150">
          <template #default="{ row }">
            <el-popover
              :disabled="!hasStatusDetails(row)"
              placement="top"
              trigger="hover"
              width="320"
            >
              <template #reference>
                <el-tag size="small" :type="statusTagType(row)">
                  {{ statusSummary(row) }}
                </el-tag>
              </template>
              <div class="popover-block">
                <div v-for="item in statusDetailRows(row)" :key="item.label" class="popover-row">
                  <span>{{ item.label }}</span>
                  <strong>{{ item.value }}</strong>
                </div>
              </div>
            </el-popover>
          </template>
        </el-table-column>
        <el-table-column prop="nodes" label="节点" min-width="150">
          <template #default="{ row }">
            <el-tooltip :content="nodeTooltip(row)" placement="top" :disabled="!hasNodeTooltip(row)">
              <span class="list-value">{{ nodeSummary(row) }}</span>
            </el-tooltip>
          </template>
        </el-table-column>
        <el-table-column prop="duration" label="时长" width="130" sortable="custom">
          <template #default="{ row }">
            <div class="duration-cell">
              <span>{{ durationSummary(row) }}</span>
              <span v-if="isPending(row) && pendingReason(row)" class="cell-subtext">有调度原因</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column prop="resource" label="当前资源" min-width="230" sortable="custom">
          <template #default="{ row }">
            <el-popover placement="top" trigger="hover" width="340">
              <template #reference>
                <div class="resource-summary">
                  <span v-for="item in resourceSummaryRows(row)" :key="item.key">{{ item.text }}</span>
                </div>
              </template>
              <div class="popover-block">
                <div v-if="resourceCurrentRows(row).length" class="popover-title">当前使用</div>
                <div v-for="item in resourceCurrentRows(row)" :key="item.label" class="popover-row">
                  <span>{{ item.label }}</span>
                  <strong>{{ item.value }}</strong>
                </div>
                <div v-if="!resourceCurrentRows(row).length" class="popover-row">
                  <span>当前使用</span>
                  <strong>未开始</strong>
                </div>
                <div v-if="resourceAllocationRows(row).length" class="popover-title">申请资源</div>
                <div v-for="item in resourceAllocationRows(row)" :key="item.label" class="popover-row">
                  <span>{{ item.label }}</span>
                  <strong>{{ item.value }}</strong>
                </div>
                <div v-if="resourceUsageRows(row).length" class="popover-title">使用率</div>
                <div v-for="item in resourceUsageRows(row)" :key="item.label" class="popover-row">
                  <span>{{ item.label }}</span>
                  <strong>{{ item.value }}</strong>
                </div>
              </div>
            </el-popover>
          </template>
        </el-table-column>
        <el-table-column label="" width="56" fixed="right" align="center">
          <template #default="{ row }">
            <el-tooltip content="查看详情" placement="top">
              <el-button :icon="View" circle text size="small" @click="emit('open-record', row)" />
            </el-tooltip>
          </template>
        </el-table-column>
      </el-table>
      <div class="pagination">
        <el-pagination
          background
          layout="total, sizes, prev, pager, next"
          :total="response?.total || 0"
          :page-sizes="[20, 50, 100, 200]"
          v-model:current-page="pageModel"
          v-model:page-size="pageSizeModel"
          @current-change="emit('page-change')"
          @size-change="emit('page-size-change')"
        />
      </div>
      <div class="meta-line">
        <span>来源：{{ response?.source || '-' }}</span>
        <span>窗口：{{ response?.rate_window || '5m' }}</span>
        <span>{{ response?.cache_hit ? '缓存命中' : '数据库读取' }}</span>
        <span>CPU 口径：作业百分比=实际核/申请核；节点百分比=同一窗口内整机忙核/总核数，包含非作业及系统负载</span>
        <span v-if="response?.data_status === 'stale'">数据延迟</span>
        <span>观测时间：{{ formatTime(response?.observed_at) }}</span>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { View } from '@element-plus/icons-vue'
import type {
  JobMonitoringConfig,
  JobMonitoringRecord,
  JobMonitoringResponse,
} from '../../api/jobs'
import JobNodeContext from './JobNodeContext.vue'
import {
  compactList,
  defaultJobMonitoringConfig,
  formatConfiguredValue,
  formatMemoryAllocation,
  formatTime,
  fullList,
  gpuUsageDisplay,
  healthTagType,
  healthText,
  jobStateFilterOptions,
  jobStatus,
  normalizeJobState,
  recordList,
  recordString,
  recordValue,
  stateTagType,
  stateText,
} from '../../modules/jobMonitoring/display'

const props = withDefaults(defineProps<{
  response: JobMonitoringResponse | null
  config?: JobMonitoringConfig
  records: JobMonitoringRecord[]
  clusterId?: number
  loading: boolean
  page: number
  pageSize: number
  stateFilter: string
  showGpuUuid?: boolean
}>(), {
  config: () => defaultJobMonitoringConfig,
  showGpuUuid: false,
})

const emit = defineEmits<{
  (event: 'update:page', value: number): void
  (event: 'update:pageSize', value: number): void
  (event: 'update:stateFilter', value: string): void
  (event: 'sort-change', value: { sort: string; sortOrder: 'asc' | 'desc' }): void
  (event: 'page-change'): void
  (event: 'page-size-change'): void
  (event: 'open-record', value: JobMonitoringRecord): void
}>()

const pageModel = computed({
  get: () => props.page,
  set: (value: number) => emit('update:page', value),
})
const pageSizeModel = computed({
  get: () => props.pageSize,
  set: (value: number) => emit('update:pageSize', value),
})
const stateFilterModel = computed({
  get: () => props.stateFilter,
  set: (value: string) => emit('update:stateFilter', value),
})

function handleTableSort(event: { prop?: string; order?: 'ascending' | 'descending' | null }) {
  const nextSort = summarySortField(event.prop)
  if (!nextSort || !event.order) return
  emit('sort-change', {
    sort: nextSort,
    sortOrder: event.order === 'ascending' ? 'asc' : 'desc',
  })
}

function summarySortField(prop?: string) {
  const map: Record<string, string> = {
    duration: props.stateFilter === 'pending' ? 'queue_seconds' : 'elapsed_seconds',
    resource: 'cpu',
  }
  return prop ? map[prop] : undefined
}

function displayValue(row: JobMonitoringRecord, key: string) {
  const value = recordValue(row, key)
  if (value === undefined || value === null || value === '') return '-'
  return String(value)
}

function isPending(row: JobMonitoringRecord) {
  return normalizeJobState(recordString(row, 'state')) === 'PENDING'
}

function isHealthAttention(row: JobMonitoringRecord) {
  const value = String(jobStatus(row) || '').trim().toLowerCase()
  return Boolean(value && !['normal', 'healthy', 'ok', 'waiting'].includes(value))
}

function statusSummary(row: JobMonitoringRecord) {
  const base = stateText(recordString(row, 'state'))
  if (!isHealthAttention(row)) return base
  return `${base} · ${healthText(props.config, jobStatus(row))}`
}

function statusTagType(row: JobMonitoringRecord) {
  return isHealthAttention(row) ? healthTagType(props.config, jobStatus(row)) : stateTagType(recordString(row, 'state'))
}

function pendingReason(row: JobMonitoringRecord) {
  return isPending(row) ? recordString(row, 'reason') : ''
}

function statusDetailRows(row: JobMonitoringRecord) {
  const rows = [
    { label: '状态', value: stateText(recordString(row, 'state')) },
  ]
  if (isHealthAttention(row)) {
    rows.push({ label: '健康', value: healthText(props.config, jobStatus(row)) })
  }
  const message = recordString(row, 'health_message')
  if (message && isHealthAttention(row)) {
    rows.push({ label: '异常说明', value: message })
  }
  const reason = pendingReason(row)
  if (reason) {
    rows.push({ label: '排队/调度原因', value: reason })
  }
  return rows
}

function hasStatusDetails(row: JobMonitoringRecord) {
  return statusDetailRows(row).length > 1
}

function nodeValues(row: JobMonitoringRecord) {
  const nodes = recordList(row, 'nodes')
  return nodes.length ? nodes : recordList(row, 'job.nodes')
}

function nodeSummary(row: JobMonitoringRecord) {
  const nodes = nodeValues(row)
  if (!nodes.length) return '-'
  if (nodes.length === 1) return nodes[0]
  return `${nodes[0]} 等 ${nodes.length} 个`
}

function nodeTooltip(row: JobMonitoringRecord) {
  return fullList(nodeValues(row))
}

function hasNodeTooltip(row: JobMonitoringRecord) {
  return nodeValues(row).length > 1
}

function durationSummary(row: JobMonitoringRecord) {
  if (isPending(row)) return formatConfiguredValue(recordValue(row, 'queue_seconds'), 'duration')
  return formatConfiguredValue(recordValue(row, 'elapsed_seconds'), 'duration')
}

function resourceSummaryRows(row: JobMonitoringRecord) {
  if (isPending(row)) return [{ key: 'pending', text: '未开始' }]
  const rows = [
    { key: 'cpu', text: `CPU ${formatConfiguredValue(recordValue(row, 'cpu'), 'cores')}` },
    { key: 'memory', text: `内存 ${formatConfiguredValue(recordValue(row, 'memory'), 'bytes')}` },
  ]
  const gpuText = gpuSummary(row)
  if (gpuText !== '-') rows.push({ key: 'gpu', text: gpuText })
  return rows
}

function gpuSummary(row: JobMonitoringRecord) {
  const allocated = formatConfiguredValue(recordValue(row, 'allocated_gpu'), 'gpu_optional')
  const usage = gpuUsageDisplay(row)
  const memory = formatConfiguredValue(recordValue(row, 'gpu_memory'), 'bytes_optional')
  if (allocated === '-' && usage === '-' && memory === '-') return '-'
  const parts = []
  if (allocated !== '-') parts.push(allocated)
  if (usage !== '-') parts.push(usage)
  if (memory !== '-') parts.push(memory)
  return `GPU ${parts.join(' / ')}`
}

function resourceCurrentRows(row: JobMonitoringRecord) {
  return compactRows([
    { label: 'CPU 使用', value: formatConfiguredValue(recordValue(row, 'cpu'), 'cores') },
    { label: '内存使用', value: formatConfiguredValue(recordValue(row, 'memory'), 'bytes') },
    { label: 'GPU 利用率', value: gpuUsageDisplay(row) },
    { label: 'GPU 显存', value: formatConfiguredValue(recordValue(row, 'gpu_memory'), 'bytes_optional') },
    { label: '进程数', value: formatConfiguredValue(recordValue(row, 'processes'), 'integer') },
  ])
}

function resourceAllocationRows(row: JobMonitoringRecord) {
  return compactRows([
    { label: '申请 CPU', value: formatConfiguredValue(recordValue(row, 'allocated_cpu'), 'cores_optional') },
    { label: '申请内存', value: formatMemoryAllocation(recordValue(row, 'allocated_memory')) },
    { label: '申请 GPU', value: formatConfiguredValue(recordValue(row, 'allocated_gpu'), 'gpu_optional') },
  ])
}

function resourceUsageRows(row: JobMonitoringRecord) {
  return compactRows([
    { label: '占申请 CPU', value: formatConfiguredValue(recordValue(row, 'cpu_usage_percent'), 'percent') },
    { label: 'GPU 进程', value: formatConfiguredValue(recordValue(row, 'gpu_processes'), 'integer_positive_optional') },
    { label: '读取速率', value: formatConfiguredValue(recordValue(row, 'read_bps'), 'rate') },
    { label: '写入速率', value: formatConfiguredValue(recordValue(row, 'write_bps'), 'rate') },
    { label: 'GPU 标识', value: compactList(recordList(row, props.showGpuUuid ? 'gpu_uuids' : 'gpu_indexes')) },
  ])
}

function compactRows(rows: Array<{ label: string; value: string }>) {
  return rows.filter((item) => item.value !== '-')
}
</script>

<style scoped>
.detail-panel {
  overflow: hidden;
}

.table-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  padding: 14px 16px 8px;
}

.table-actions {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 12px;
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

.job-id {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace;
  font-weight: 600;
}

.duration-cell,
.resource-summary {
  display: flex;
  flex-direction: column;
  gap: 3px;
  line-height: 1.35;
}

.cell-subtext {
  color: var(--ops-text-muted);
  font-size: 12px;
}

.popover-block {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.popover-title {
  color: var(--ops-text-muted);
  font-size: 12px;
  font-weight: 700;
  margin-top: 4px;
}

.popover-title:first-child {
  margin-top: 0;
}

.popover-row {
  display: grid;
  grid-template-columns: 104px minmax(0, 1fr);
  gap: 10px;
  align-items: baseline;
  font-size: 12px;
}

.popover-row span {
  color: var(--ops-text-muted);
}

.popover-row strong {
  min-width: 0;
  color: var(--ops-text);
  font-weight: 600;
  overflow-wrap: anywhere;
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
  align-items: center;
  flex-wrap: wrap;
  margin-top: 12px;
}

@media (max-width: 760px) {
  .table-header {
    align-items: flex-start;
    flex-direction: column;
  }

  .table-actions {
    justify-content: flex-start;
    width: 100%;
  }

  .table-actions :deep(.el-segmented) {
    width: 100%;
  }
}
</style>
