<template>
  <div class="job-node-context">
    <div class="node-context-inner">
      <div class="node-context-header">
        <div>
          <div class="node-context-title">运行节点</div>
          <div class="node-context-meta">
            {{ resolveResult?.matched_nodes?.length || 0 }} / {{ resolveResult?.requested_nodes?.length || nodeNames.length }} 个节点已匹配资产
            <span v-if="resolveResult?.source_variable">，来源 {{ resolveResult.source_variable }}</span>
          </div>
          <div class="node-context-cpu-note">作业 CPU 占比按该作业分配核数计算；整机 CPU 利用率按节点全部逻辑核数计算，包含其他作业和系统进程。</div>
        </div>
        <el-button size="small" :loading="loading" @click="loadData">刷新</el-button>
      </div>

      <el-alert
        v-if="!loading && resolvedNodeCount === 0"
        :title="emptyMessage"
        type="info"
        show-icon
        :closable="false"
        class="node-alert"
      />
      <el-alert
        v-else-if="resolveResult?.unmatched_nodes?.length"
        :title="`未匹配资产节点：${resolveResult.unmatched_nodes.join(', ')}`"
        type="warning"
        show-icon
        :closable="false"
        class="node-alert"
      />

      <el-table v-if="nodeRows.length" :data="nodeRows" v-loading="loading" size="small" border class="node-table">
        <el-table-column
          v-for="column in detailColumns"
          :key="column.key"
          :label="detailColumnLabel(column)"
          :width="column.width"
          :min-width="column.min_width || 90"
          show-overflow-tooltip
        >
          <template #default="{ row }">
            <el-button v-if="column.key === 'hostname' && allowNodeLink" link type="primary" @click="openNode(row.node.id)">{{ row.node.hostname }}</el-button>
            <span v-else-if="column.key === 'hostname'">{{ row.node.hostname || row.name || '-' }}</span>
            <el-tag v-else-if="column.key === 'status'" size="small" :type="nodeStatusType(row.node.status)">{{ row.node.status || 'unknown' }}</el-tag>
            <span v-else-if="column.key === 'role'">{{ row.node.role || '-' }}</span>
            <span v-else-if="column.key === 'matched_by'">{{ row.name }} / {{ row.matched_by }}</span>
            <span v-else>{{ detailValue(row, column) }}</span>
          </template>
        </el-table-column>
      </el-table>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  getJobNodeDetails,
  type JobMonitoringRecord,
  type JobNodeDetailColumn,
  type JobNodeDetailResponse,
  type JobNodeDetailRow,
} from '../../api/jobs'
import { formatBytes, formatNumber, formatPercent, formatRate } from '../../utils/format'
import { safeMetricMessage } from '../../utils/displayErrors'

const props = defineProps<{
  clusterId?: number
  record: JobMonitoringRecord
  readonly?: boolean
  compact?: boolean
  emptyMessage?: string
}>()

const router = useRouter()
const loading = ref(false)
const detailResult = ref<JobNodeDetailResponse | null>(null)

const emptyMessage = computed(() => props.emptyMessage || '当前作业没有可用的节点信息')
const allowNodeLink = computed(() => !props.readonly)
const contextPadding = computed(() => (props.compact ? '0' : '12px 18px 16px 46px'))
const contextBackground = computed(() => (props.compact ? 'transparent' : '#f8fafc'))
const nodeNames = computed(() => stringList(recordValue('nodes') || recordValue('job.nodes')))
const observedAt = computed(() => stringValue(recordValue('observed_at') || recordValue('job.observed_at') || props.record.observed_at))
const resolveResult = computed(() => detailResult.value)
const resolvedNodeCount = computed(() => detailResult.value?.requested_nodes?.length ?? nodeNames.value.length)
const nodeRows = computed(() => detailResult.value?.rows || [])
const detailColumns = computed(() => {
  const configured = detailResult.value?.columns || []
  if (configured.length) return filterDetailColumnsForContext(configured)
  return [
    { key: 'hostname', title: '节点', width: 130 },
    { key: 'status', title: '状态', width: 90 },
    { key: 'role', title: '角色', width: 90 },
    { key: 'matched_by', title: '匹配', min_width: 120 },
  ] as JobNodeDetailColumn[]
})

function filterDetailColumnsForContext(columns: JobNodeDetailColumn[]) {
  if (!props.readonly) return columns
  return columns.filter((column) => column.key !== 'job_node_allocation_estimated')
}

function detailColumnLabel(column: JobNodeDetailColumn) {
  const semanticLabels: Record<string, string> = {
    job_node_cpu_cores: '作业 CPU (核)',
    job_node_cpus_allocated: '作业分配 CPU (核)',
    job_node_cpu_percent: '占该作业分配 CPU (%)',
    node_cpu_usage: '整机 CPU 使用率 (%)',
  }
  return semanticLabels[column.key] || column.title || column.key
}

async function loadData() {
  if (!props.clusterId) return
  loading.value = true
  try {
    const resolved = await getJobNodeDetails({
      cluster_id: props.clusterId,
      job_id: props.record.id,
      nodes: nodeNames.value.join(','),
      observed_at: observedAt.value || undefined,
    })
    detailResult.value = resolved
  } catch (error) {
    ElMessage.error('加载作业节点失败')
  } finally {
    loading.value = false
  }
}

function openNode(id: number) {
  router.push(`/asset-management/nodes/${id}`)
}

function recordValue(key: string): unknown {
  if (props.record.values && key in props.record.values) return props.record.values[key]
  if (props.record.labels && key in props.record.labels) return props.record.labels[key]
  return undefined
}

function stringValue(value: unknown): string {
  if (typeof value === 'string') return value.trim()
  return ''
}

function stringList(value: unknown): string[] {
  if (Array.isArray(value)) return value.map((item) => String(item).trim()).filter(Boolean)
  if (typeof value === 'string') return value.split(/[,;\s]+/).map((item) => item.trim()).filter(Boolean)
  return []
}

function detailValue(row: JobNodeDetailRow, column: JobNodeDetailColumn) {
  const item = row.values?.[column.key]
  if (!item) return '-'
  if (item.text) return item.text
  if (item.value === undefined) return item.status === 'error' ? safeMetricMessage(item.message) || '-' : '-'
  if (column.type === 'status' || column.key.includes('estimated')) {
    return item.value > 0 ? '是' : '否'
  }
  return formatMetric(item.value, column.unit, column.key)
}

function formatMetric(value: number, unit = '', key = '') {
  if (unit === '%') return formatPercent(value)
  if (unit === 'B/s') return formatRate(value)
  if (unit === 'B') return formatBytes(value)
  if (key.includes('percent') || key.includes('usage') || key.includes('utilization')) return formatPercent(value)
  const text = formatNumber(value, 1)
  return unit && text !== '-' ? `${text} ${unit}` : text
}

function nodeStatusType(value?: string) {
  if (value === 'online' || value === 'active' || value === 'ready') return 'success'
  if (value === 'offline' || value === 'down') return 'danger'
  if (value === 'unknown') return 'info'
  return 'warning'
}

watch(() => [props.clusterId, props.record.id, nodeNames.value.join(','), observedAt.value], loadData)
onMounted(loadData)
</script>

<style scoped>
.job-node-context {
  padding: v-bind(contextPadding);
  background: v-bind(contextBackground);
}

.node-context-inner {
  min-width: 0;
  max-width: 1280px;
}

.node-context-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 10px;
}

.node-context-title {
  min-width: 0;
  color: var(--ops-text);
  font-weight: 700;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.node-context-meta {
  margin-top: 4px;
  color: var(--ops-text-muted);
  font-size: 12px;
}

.node-context-cpu-note {
  margin-top: 4px;
  color: var(--ops-text-muted);
  font-size: 12px;
}

.node-alert {
  margin-bottom: 10px;
}

.node-table {
  background: #ffffff;
  min-width: 0;
  max-width: 1280px;
}
</style>
