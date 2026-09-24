<template>
  <article class="node-monitor-card">
    <div class="node-monitor-card__main">
      <div class="node-monitor-card__identity">
        <div class="node-monitor-card__name">{{ nodeDisplayName(node) }}</div>
        <div class="node-monitor-card__meta">
          <span>IP：{{ nodeDisplayAddress(node) }}</span>
          <span>类型：{{ nodeRoleText(node.role) }}</span>
          <span>最近观测：{{ formatTime(node.last_observed_at) }}</span>
        </div>
      </div>
      <div class="node-monitor-card__status">
        <el-tag :type="nodeStatusType(node.status)" size="small">{{ formatNodeStatus(node.status) }}</el-tag>
        <el-tag :type="hardwareHealthType(hardwareHealthStatus(node.id))" size="small">硬件：{{ hardwareHealthText(hardwareHealthStatus(node.id)) }}</el-tag>
        <el-tooltip v-if="slurmIssueLabel(node.id)" :content="slurmIssueTooltip(node.id)" placement="top">
          <el-tag :type="slurmHealthType(node.id)" size="small">{{ slurmIssueLabel(node.id) }}</el-tag>
        </el-tooltip>
      </div>
      <div class="node-metric-item node-metric-item--derived">
        <span class="node-metric-item__label">负载率</span>
        <strong class="node-metric-item__value">{{ loadRatio(node.id) === undefined ? '不可用' : `${loadRatio(node.id)!.toFixed(1)}%` }}</strong>
      </div>
    </div>

    <div class="node-monitor-card__metrics">
      <div v-for="column in summaryColumns" :key="column.key" class="node-metric-item" :class="metricStateClass(node.id, column)">
        <span class="node-metric-item__label">{{ column.title }}</span>
        <el-tooltip v-if="metricTooltip(node.id, column)" :content="metricTooltip(node.id, column)" placement="top">
          <strong class="node-metric-item__value">{{ formatMetric(node.id, column) }}</strong>
        </el-tooltip>
        <strong v-else class="node-metric-item__value">{{ formatMetric(node.id, column) }}</strong>
      </div>
    </div>

    <details class="node-job-context">
      <summary>
        <span>详细指标与运行作业</span>
        <strong>{{ runningJobCount(node.id) }}</strong>
      </summary>
      <div class="node-job-context__body">
        <section class="node-detail-group">
          <div class="node-detail-group__title">系统资源</div>
          <div class="node-monitor-card__metrics node-monitor-card__metrics--detail">
            <div v-for="column in systemColumns" :key="column.key" class="node-metric-item" :class="metricStateClass(node.id, column)">
              <span class="node-metric-item__label">{{ column.title }}</span>
              <el-tooltip v-if="metricTooltip(node.id, column)" :content="metricTooltip(node.id, column)" placement="top">
                <strong class="node-metric-item__value">{{ formatMetric(node.id, column) }}</strong>
              </el-tooltip>
              <strong v-else class="node-metric-item__value">{{ formatMetric(node.id, column) }}</strong>
            </div>
            <div class="node-metric-item">
              <span class="node-metric-item__label">负载率</span>
              <strong class="node-metric-item__value">{{ loadRatio(node.id) === undefined ? '不可用' : `${loadRatio(node.id)!.toFixed(1)}%` }}</strong>
            </div>
          </div>
        </section>

        <HardwareHealthSummary :summary="hardwareHealthSummary(node.id)" compact />

        <SmartDiskTable compact />

        <HighSpeedNetworkTable :panels="metricPanels(node.id)" compact />

        <section class="node-detail-group">
          <div class="node-detail-group__title">其他监控指标</div>
          <div v-if="detailGroups.length" class="node-detail-groups">
          <section v-for="group in detailGroups" :key="group.key" class="node-detail-group">
            <div class="node-detail-group__title">{{ group.title }}</div>
            <div class="node-monitor-card__metrics node-monitor-card__metrics--detail">
              <div v-for="column in group.columns" :key="column.key" class="node-metric-item" :class="metricStateClass(node.id, column)">
                <span class="node-metric-item__label">{{ column.title }}</span>
                <el-tooltip v-if="metricTooltip(node.id, column)" :content="metricTooltip(node.id, column)" placement="top">
                  <strong class="node-metric-item__value">{{ formatMetric(node.id, column) }}</strong>
                </el-tooltip>
                <strong v-else class="node-metric-item__value">{{ formatMetric(node.id, column) }}</strong>
              </div>
            </div>
          </section>
          </div>
          <el-empty v-else description="暂无监控数据" :image-size="56" />
        </section>
        <section class="node-detail-group">
          <div class="node-detail-group__title">作业</div>
          <div class="node-job-context__header">
            <div class="node-job-context__meta">共 {{ runningJobCount(node.id) }} 个运行作业</div>
            <el-button size="small" type="primary" plain :disabled="!runningJobCount(node.id)" @click="emit('open-jobs', node)">查看作业</el-button>
          </div>
          <div v-if="runningJobs(node.id).length" class="node-job-list">
            <button v-for="job in runningJobs(node.id)" :key="job.label" class="node-job-chip" type="button" @click="emit('open-jobs', node)">
              <span class="node-job-chip__id">{{ job.job_id }}</span>
              <span v-if="job.user" class="node-job-chip__user">{{ job.user }}</span>
            </button>
          </div>
          <el-empty v-else description="当前节点没有运行作业" :image-size="56" />
        </section>
      </div>
    </details>
  </article>
</template>

<script setup lang="ts">
import type { NodeItem, NodeTableMetricColumn } from '../../api/assets'
import HardwareHealthSummary from './HardwareHealthSummary.vue'
import HighSpeedNetworkTable from './HighSpeedNetworkTable.vue'
import SmartDiskTable from './SmartDiskTable.vue'
import type { NodeMetricPanel } from '../../api/assets'
import { nodeDisplayAddress, nodeDisplayName } from '../../utils/nodeDisplay'

export interface NodeMetricGroupView {
  key: string
  title: string
  columns: NodeTableMetricColumn[]
}

export interface NodeRunningJobView {
  label: string
  job_id: string
  user: string
}

defineProps<{
  node: NodeItem
  summaryColumns: NodeTableMetricColumn[]
  detailGroups: NodeMetricGroupView[]
  formatTime: (value?: string | null) => string
  formatNodeStatus: (value: string) => string
  nodeStatusType: (value: string) => string
  formatMetric: (nodeID: number, column: NodeTableMetricColumn) => string
  metricStateClass: (nodeID: number, column: NodeTableMetricColumn) => string
  metricTooltip: (nodeID: number, column: NodeTableMetricColumn) => string
  runningJobs: (nodeID: number) => NodeRunningJobView[]
  runningJobCount: (nodeID: number) => number
  slurmHealthType: (nodeID: number) => string
  slurmIssueLabel: (nodeID: number) => string
  slurmIssueTooltip: (nodeID: number) => string
  loadRatio: (nodeID: number) => number | undefined
  hardwareHealthStatus: (nodeID: number) => string
  hardwareHealthText: (value: string) => string
  hardwareHealthType: (value: string) => string
  hardwareHealthSummary: (nodeID: number) => import('../../api/assets').HardwareHealthSummary | undefined
  metricPanels: (nodeID: number) => NodeMetricPanel[]
}>()

const emit = defineEmits<{
  (event: 'open-jobs', value: NodeItem): void
}>()

function nodeRoleText(value?: string) {
  const role = String(value || '').trim().toLowerCase()
  if (['service', 'infrastructure', 'management', 'login'].includes(role)) return '服务节点 / 基础设施'
  if (role === 'gpu') return 'GPU 计算节点'
  if (role === 'compute') return '计算节点'
  return value || '未知'
}

const systemColumns: NodeTableMetricColumn[] = [
  { key: 'cpu_usage', title: 'CPU 使用率', unit: '%', type: 'gauge' },
  { key: 'memory_usage', title: '内存使用率', unit: '%', type: 'gauge' },
  { key: 'load1', title: '1 分钟负载', unit: '', type: 'gauge' },
  { key: 'network_rx', title: '网络接收', unit: 'B/s', type: 'gauge' },
  { key: 'network_tx', title: '网络发送', unit: 'B/s', type: 'gauge' },
  { key: 'local_disk_read_iops', title: '磁盘读 IOPS', unit: 'IOPS', type: 'gauge' },
  { key: 'local_disk_write_iops', title: '磁盘写 IOPS', unit: 'IOPS', type: 'gauge' },
]
</script>

<style scoped>
.node-monitor-card {
  border: 1px solid var(--ops-border);
  border-radius: var(--ops-radius);
  background: #ffffff;
  padding: 12px 14px;
}

.node-monitor-card + .node-monitor-card {
  margin-top: 10px;
}

.node-monitor-card__main {
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  grid-template-areas:
    "identity load"
    "status load";
  align-items: flex-start;
  gap: 12px;
}

.node-monitor-card__identity {
  grid-area: identity;
  min-width: 0;
}

.node-monitor-card__name {
  color: #1f2937;
  font-size: 15px;
  font-weight: 650;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.node-monitor-card__meta,
.node-job-context__meta {
  color: #6b7280;
  font-size: 12px;
  margin-top: 2px;
}

.node-monitor-card__meta {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
}

.node-monitor-card__status {
  grid-area: status;
  flex: 0 0 auto;
  display: inline-flex;
  align-items: center;
  justify-content: flex-start;
  flex-wrap: wrap;
  gap: 6px;
}

.node-metric-item--derived {
  grid-area: load;
  align-self: stretch;
  min-width: 132px;
}

.node-monitor-card__metrics {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(128px, 1fr));
  gap: 8px;
  margin-top: 12px;
}

.node-monitor-card__metrics--detail {
  grid-template-columns: repeat(auto-fit, minmax(132px, 1fr));
  margin-bottom: 12px;
}

.node-metric-item {
  min-width: 0;
  min-height: 56px;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  justify-content: center;
  text-align: left;
  border: 1px solid #e5eaf3;
  border-radius: 6px;
  background: #f8fafc;
  padding: 7px 9px;
}

.node-metric-item__label {
  display: block;
  max-width: 100%;
  color: #64748b;
  font-size: 12px;
  line-height: 1.2;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.node-metric-item__value {
  display: block;
  max-width: 100%;
  margin-top: 4px;
  color: #1f2937;
  font-size: 13px;
  font-weight: 650;
  line-height: 1.25;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.node-metric-item--success {
  border-color: #bbf7d0;
  background: #f0fdf4;
}

.node-metric-item--success .node-metric-item__value {
  color: #047857;
}

.node-metric-item--warning {
  border-color: #fde68a;
  background: #fffbeb;
}

.node-metric-item--warning .node-metric-item__value {
  color: #b45309;
}

.node-metric-item--danger {
  border-color: #fecaca;
  background: #fef2f2;
}

.node-metric-item--danger .node-metric-item__value {
  color: #b91c1c;
}

.node-metric-item--info {
  border-color: #bfdbfe;
  background: #eff6ff;
}

.node-metric-item--info .node-metric-item__value {
  color: #1d4ed8;
}

.node-job-context {
  margin-top: 10px;
  border-top: 1px solid #edf1f7;
  padding-top: 8px;
}

.node-job-context summary {
  display: inline-flex;
  align-items: center;
  min-height: 28px;
  gap: 8px;
  color: #475569;
  cursor: pointer;
  font-size: 13px;
  list-style: none;
}

.node-job-context summary::-webkit-details-marker {
  display: none;
}

.node-job-context summary::before {
  content: '';
  width: 0;
  height: 0;
  border-top: 4px solid transparent;
  border-bottom: 4px solid transparent;
  border-left: 5px solid #64748b;
  transition: transform 0.16s ease;
}

.node-job-context[open] summary::before {
  transform: rotate(90deg);
}

.node-job-context__body {
  margin-top: 10px;
}

.node-detail-groups {
  display: grid;
  gap: 12px;
  margin-bottom: 12px;
}

.node-detail-group {
  min-width: 0;
}

.node-detail-group + .node-detail-group {
  margin-top: 12px;
}

.node-detail-group__title {
  color: #334155;
  font-size: 12px;
  font-weight: 650;
  margin-bottom: 7px;
}

.node-job-context__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 10px;
}

.node-job-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.node-job-chip {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-height: 28px;
  max-width: 260px;
  border: 1px solid #d8e0ec;
  border-radius: 6px;
  background: #f8fafc;
  color: #1f2937;
  cursor: pointer;
  font: inherit;
  padding: 4px 10px;
}

.node-job-chip:hover {
  border-color: #409eff;
  color: #1d4ed8;
}

.node-job-chip__id,
.node-job-chip__user {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.node-job-chip__user {
  color: #64748b;
}

@media (max-width: 1100px) {
  .node-monitor-card__metrics {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }

  .node-monitor-card__metrics--detail {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 760px) {
  .node-monitor-card__metrics {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .node-monitor-card__main,
  .node-job-context__header {
    align-items: flex-start;
  }

  .node-monitor-card__main {
    grid-template-columns: minmax(0, 1fr);
    grid-template-areas:
      "identity"
      "status"
      "load";
  }
}

@media (max-width: 560px) {
  .node-monitor-card__metrics {
    grid-template-columns: 1fr;
  }
}
</style>
