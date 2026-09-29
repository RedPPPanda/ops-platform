<template>
  <el-drawer v-model="visible" size="980px" class="job-analysis-drawer" destroy-on-close>
    <template #header>
      <div class="drawer-title">
        <span>作业详细信息</span>
        <strong>{{ selectedJob?.job_id || '-' }}</strong>
      </div>
    </template>

    <div v-if="selectedJob" v-loading="analysisLoading" class="job-analysis-detail">
      <section class="analysis-controls">
        <el-segmented v-model="analysisRangeMode" :options="analysisRangeOptions" @change="reloadJobAnalysis" />
        <el-date-picker
          v-model="analysisTimeRange"
          type="datetimerange"
          start-placeholder="开始时间"
          end-placeholder="结束时间"
          value-format="YYYY-MM-DDTHH:mm:ssZ"
          unlink-panels
          class="analysis-time-picker"
          @change="onAnalysisTimeRangeChange"
        />
        <el-button :icon="Refresh" :loading="analysisLoading" @click="reloadJobAnalysis">刷新</el-button>
      </section>

      <section class="job-detail-overview">
        <div class="job-detail-line">
          <div class="job-detail-field">
            <span>用户</span>
            <strong>{{ selectedJob.user || '-' }}</strong>
          </div>
          <div class="job-detail-field">
            <span>分区</span>
            <strong>{{ selectedJob.partition || '-' }}</strong>
          </div>
          <div class="job-detail-field">
            <span>状态</span>
            <el-tag size="small" :type="stateTagType(jobDisplayState(selectedJob))">{{ stateText(jobDisplayState(selectedJob)) }}</el-tag>
          </div>
          <div class="job-detail-field">
            <span>记录类型</span>
            <el-tag size="small" :type="recordTypeTagType(selectedJob.record_type)" effect="plain">{{ recordTypeText(selectedJob) }}</el-tag>
          </div>
          <div class="job-detail-field">
            <span>健康</span>
            <el-tag size="small" :type="healthTagType(selectedJob.health)">{{ healthText(selectedJob.health) }}</el-tag>
          </div>
          <div class="job-detail-field">
            <span>采样点</span>
            <strong>{{ samples.length }}</strong>
          </div>
          <div class="job-detail-field">
            <span>节点采样</span>
            <strong>{{ nodeSamples.length }}</strong>
          </div>
        </div>
        <el-alert
          v-if="selectedJob.record_note"
          class="job-record-note"
          type="info"
          :closable="false"
          show-icon
          :title="selectedJob.record_note"
        />
        <div class="job-detail-line job-detail-time-line">
          <div class="job-detail-field job-detail-time">
            <span>首次观测</span>
            <strong>{{ formatTime(selectedJob.first_observed_at) }}</strong>
          </div>
          <div class="job-detail-field job-detail-time">
            <span>结束观测</span>
            <strong>{{ formatTime(jobObservedEndTime(selectedJob)) }}</strong>
          </div>
        </div>
      </section>

      <section class="resource-summary">
        <div v-for="item in resourceSummaryRows" :key="item.key" class="resource-summary-item">
          <span>{{ item.label }}</span>
          <strong>{{ item.value }}</strong>
          <small>{{ item.hint }}</small>
        </div>
      </section>

      <section v-if="executionRows.length" class="execution-info">
        <div v-for="row in executionRows" :key="row.key" class="execution-info-item">
          <span>{{ row.label }}</span>
          <strong>{{ row.value }}</strong>
        </div>
      </section>

      <section class="analysis-section-tabs">
        <el-segmented
          v-model="analysisTab"
          :options="analysisTabOptions"
          class="analysis-tab-switch"
          @mousedown="rememberAnalysisScroll"
          @change="restoreAnalysisScroll"
        />
      </section>

      <section v-show="analysisTab === 'trends'" class="analysis-tab-panel">
        <el-alert
          v-if="usesHourlyRollup && trendSamples.length"
          class="rollup-note"
          type="info"
          :closable="false"
          show-icon
          title="较早时间段按小时汇总展示；平均值按原始采样数加权，峰值仍按小时内实际峰值统计。"
        />
        <el-empty v-if="!trendSamples.length" description="暂无作业历史采样" />
        <div v-else-if="analysisTab === 'trends'" class="trend-grid">
          <JobArchiveTrendChart title="CPU" unit="cores" :points="trendSamples" :fields="[{ key: 'cpu', label: '实际 CPU' }, { key: 'allocated_cpu', label: '申请 CPU', nullIfZero: true, connectNulls: true }]" />
          <JobArchiveTrendChart title="内存" unit="bytes" :points="trendSamples" :fields="[{ key: 'memory', label: '实际内存' }, { key: 'allocated_memory', label: '申请内存', nullIfZero: true, connectNulls: true }]" />
          <JobArchiveTrendChart title="IO" unit="B/s" :points="trendSamples" :fields="[{ key: 'read_bps', label: '读取' }, { key: 'write_bps', label: '写入' }]" />
          <JobArchiveTrendChart title="GPU 利用率" unit="%" :points="trendSamples" :fields="[{ key: 'gpu_usage_percent', label: '任务 GPU 利用率', connectNulls: true }]" />
          <JobArchiveTrendChart title="GPU 占用" unit="count" :points="trendSamples" :fields="[{ key: 'allocated_gpu', label: '申请 GPU', nullIfZero: true, connectNulls: true }, { key: 'gpu_processes', label: 'GPU 进程', connectNulls: true }]" />
          <JobArchiveTrendChart title="GPU 显存" unit="bytes" :points="trendSamples" :fields="[{ key: 'gpu_memory', label: '任务显存', connectNulls: true }]" />
        </div>
      </section>

      <section v-show="analysisTab === 'nodes'" class="analysis-tab-panel">
        <el-empty v-if="!nodeUtilizationPanels.length && !latestNodeRows.length" description="暂无节点资源数据" />
        <div v-if="analysisTab === 'nodes' && nodeUtilizationPanels.length" class="node-utilization-grid">
          <JobArchiveTrendChart
            v-for="panel in nodeUtilizationPanels"
            :key="panel.key"
            :title="panel.title"
            :unit="panel.unit"
            :points="panel.points"
            :fields="panel.fields"
          />
        </div>
        <el-table :data="latestNodeRows" size="small" border>
          <el-table-column prop="node" label="节点" min-width="130" />
          <el-table-column label="状态" width="100">
            <template #default="{ row }">{{ stateText(row.state) }}</template>
          </el-table-column>
          <el-table-column label="分配 CPU" width="110">
            <template #default="{ row }">{{ formatNumberValue(row.allocated_cpu) }}</template>
          </el-table-column>
          <el-table-column label="分配内存" width="120">
            <template #default="{ row }">{{ formatBytesValue(row.allocated_memory) }}</template>
          </el-table-column>
          <el-table-column label="分配 GPU" width="110">
            <template #default="{ row }">{{ formatNumberValue(row.allocated_gpu) }}</template>
          </el-table-column>
          <el-table-column label="CPU 使用" width="110">
            <template #default="{ row }">{{ formatNumberValue(row.cpu) }}</template>
          </el-table-column>
          <el-table-column label="内存使用" width="120">
            <template #default="{ row }">{{ formatBytesValue(row.memory) }}</template>
          </el-table-column>
          <el-table-column label="GPU 显存" width="120">
            <template #default="{ row }">{{ formatBytesValue(row.gpu_memory) }}</template>
          </el-table-column>
          <el-table-column label="CPU 利用率" width="110">
            <template #default="{ row }">{{ formatPercentValue(resourceRatio(row.cpu, row.allocated_cpu)) }}</template>
          </el-table-column>
          <el-table-column label="估算" width="90">
            <template #default="{ row }">
              <el-tag size="small" :type="row.estimated ? 'warning' : 'success'">{{ row.estimated ? '是' : '否' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="来源" min-width="150">
            <template #default="{ row }">{{ nodeSampleSource(row) }}</template>
          </el-table-column>
          <el-table-column label="观测时间" min-width="170">
            <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
          </el-table-column>
        </el-table>
      </section>

      <section v-show="analysisTab === 'gpus'" class="analysis-tab-panel">
        <el-empty v-if="!gpuDetailRows.length" :description="gpuDetail?.message || '暂无 GPU 占用数据'" />
        <el-table v-else :data="gpuDetailRows" size="small" border>
          <el-table-column
            v-for="column in gpuDetailColumns"
            :key="column.key"
            :label="column.title || column.key"
            :width="column.width || undefined"
            :min-width="column.min_width || gpuDetailColumnWidth(column)"
            show-overflow-tooltip
          >
            <template #default="{ row }">{{ gpuDetailCell(row, column) }}</template>
          </el-table-column>
          <el-table-column label="观测时间" min-width="170">
            <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
          </el-table-column>
        </el-table>
      </section>

      <section v-show="analysisTab === 'events'" class="analysis-tab-panel">
        <el-table :data="analysisEvents" size="small" border>
          <el-table-column label="时间" min-width="170">
            <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
          </el-table-column>
          <el-table-column label="类型" width="110">
            <template #default="{ row }">{{ eventTypeText(row.event_type) }}</template>
          </el-table-column>
          <el-table-column label="变化内容" min-width="180">
            <template #default="{ row }">{{ eventChangeText(row) }}</template>
          </el-table-column>
          <el-table-column prop="reason" label="原因" min-width="180" show-overflow-tooltip />
          <el-table-column prop="message" label="说明" min-width="220" show-overflow-tooltip />
        </el-table>
      </section>
    </div>
  </el-drawer>
</template>

<script setup lang="ts">
import { Refresh } from '@element-plus/icons-vue'
import type {
  JobArchiveEvent,
  JobArchiveGPUDetail,
  JobArchiveGPUDetailColumn,
  JobArchiveGPUDetailRow,
  JobArchiveSample,
  JobNodeArchiveSample,
} from '../../api/jobArchive'
import {
  eventChangeText,
  eventTypeText,
  formatBytesValue,
  formatNumberValue,
  formatPercentValue,
  formatTime,
  gpuDetailCell,
  gpuDetailColumnWidth,
  healthTagType,
  healthText,
  jobDisplayState,
  jobObservedEndTime,
  nodeSampleSource,
  recordTypeTagType,
  recordTypeText,
  resourceRatio,
  stateTagType,
  stateText,
} from '../../modules/jobArchive/display'
import type { ArchiveJob } from '../../modules/jobArchive/types'
import JobArchiveTrendChart from './JobArchiveTrendChart.vue'

interface OptionItem {
  label: string
  value: string
}

interface SummaryRow {
  key: string
  label: string
  value: string
  hint: string
}

interface ExecutionRow {
  key: string
  label: string
  value: string
}

interface NodeUtilizationPanel {
  key: string
  title: string
  unit: string
  fields: Array<{ key: string; label: string }>
  points: Array<Record<string, unknown>>
}

const visible = defineModel<boolean>('visible', { required: true })
const analysisRangeMode = defineModel<string>('analysisRangeMode', { required: true })
const analysisTab = defineModel<'trends' | 'nodes' | 'gpus' | 'events'>('analysisTab', { required: true })
const analysisTimeRange = defineModel<[string, string] | null>('analysisTimeRange', { required: true })

defineProps<{
  analysisEvents: JobArchiveEvent[]
  analysisLoading: boolean
  analysisRangeOptions: OptionItem[]
  analysisTabOptions: OptionItem[]
  executionRows: ExecutionRow[]
  gpuDetail: JobArchiveGPUDetail | null
  gpuDetailColumns: JobArchiveGPUDetailColumn[]
  gpuDetailRows: JobArchiveGPUDetailRow[]
  latestNodeRows: JobNodeArchiveSample[]
  nodeSamples: JobNodeArchiveSample[]
  nodeUtilizationPanels: NodeUtilizationPanel[]
  onAnalysisTimeRangeChange: () => void
  reloadJobAnalysis: () => void
  rememberAnalysisScroll: () => void
  resourceSummaryRows: SummaryRow[]
  restoreAnalysisScroll: () => void
  samples: JobArchiveSample[]
  selectedJob: ArchiveJob | null
  trendSamples: Array<Record<string, unknown>>
  usesHourlyRollup: boolean
}>()
</script>

<style scoped>
.drawer-title {
  display: flex;
  align-items: center;
  min-width: 0;
  gap: 12px;
}

.drawer-title strong {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.job-analysis-detail {
  display: flex;
  flex-direction: column;
  gap: 14px;
  min-width: 0;
}

.analysis-controls {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  min-width: 0;
}

.analysis-time-picker {
  width: min(390px, 100%);
}

.rollup-note {
  margin-bottom: 12px;
}

.job-detail-overview {
  min-width: 0;
  border: 1px solid var(--el-border-color-light);
  border-radius: 6px;
  background: var(--el-fill-color-extra-light);
}

.job-detail-line {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 0;
}

.job-detail-line + .job-detail-line {
  border-top: 1px solid var(--el-border-color-lighter);
}

.job-detail-field {
  min-width: 0;
  min-height: 54px;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  justify-content: center;
  text-align: left;
  padding: 10px 12px;
}

.job-detail-field + .job-detail-field {
  border-left: 1px solid var(--el-border-color-lighter);
}

.job-detail-time-line {
  grid-template-columns: repeat(2, minmax(0, 1fr));
}

.job-detail-time strong {
  font-size: 13px;
}

.resource-summary-item {
  min-width: 0;
  min-height: 58px;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  justify-content: center;
  text-align: left;
  border: 1px solid var(--el-border-color-light);
  border-radius: 6px;
  padding: 10px;
  background: var(--el-fill-color-lighter);
}

.job-detail-field span,
.resource-summary-item span,
.execution-info-item span {
  display: block;
  max-width: 100%;
  color: var(--el-text-color-secondary);
  font-size: 12px;
  line-height: 1.25;
  margin-bottom: 6px;
}

.job-detail-field strong,
.resource-summary-item strong,
.execution-info-item strong {
  display: block;
  max-width: 100%;
  color: var(--el-text-color-primary);
  font-size: 14px;
  line-height: 1.35;
  overflow-wrap: anywhere;
}

.resource-summary {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.resource-summary-item small {
  display: block;
  color: var(--el-text-color-secondary);
  margin-top: 4px;
}

.execution-info {
  min-width: 0;
  border: 1px solid var(--el-border-color-light);
  border-radius: 6px;
  padding: 4px 12px;
}

.execution-info-item {
  min-width: 0;
  padding: 10px 0;
}

.execution-info-item + .execution-info-item {
  border-top: 1px solid var(--el-border-color-lighter);
}

.analysis-section-tabs {
  display: flex;
  align-items: center;
  min-width: 0;
}

.analysis-tab-switch {
  width: min(360px, 100%);
}

.analysis-tab-switch :deep(.el-segmented__item) {
  width: 120px;
}

.analysis-tab-panel {
  min-width: 0;
  min-height: 320px;
}

.trend-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.node-utilization-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  margin-bottom: 12px;
}

@media (max-width: 900px) {
  .job-detail-line,
  .job-detail-time-line,
  .resource-summary {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .job-detail-field:nth-child(odd) {
    border-left: 0;
  }

  .trend-grid,
  .node-utilization-grid {
    grid-template-columns: 1fr;
  }

  .analysis-time-picker {
    width: 100%;
  }

  .analysis-section-tabs {
    width: 100%;
  }

  .analysis-tab-switch {
    width: 100%;
  }
}

@media (max-width: 620px) {
  .job-detail-line,
  .job-detail-time-line,
  .resource-summary {
    grid-template-columns: 1fr;
  }

  .job-detail-field + .job-detail-field {
    border-left: 0;
    border-top: 1px solid var(--el-border-color-lighter);
  }
}
</style>
