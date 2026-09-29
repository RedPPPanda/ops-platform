<template>
  <el-drawer v-model="visibleModel" size="960px" class="job-detail-drawer" destroy-on-close>
    <template #header>
      <div class="job-drawer-header job-drawer-header--compact">
        <div class="job-drawer-heading">
          <div class="job-drawer-eyebrow">作业详情</div>
          <div class="job-drawer-main-title">
            <span class="job-drawer-id">Job {{ record?.id || '-' }}</span>
          </div>
        </div>

        <div v-if="record" class="job-drawer-actions">
          <div class="job-status-pills">
            <span
              class="job-status-pill job-status-pill--health"
              :class="`job-status-pill--${String(jobStatus(record) || 'unknown').toLowerCase()}`"
            >
              <i></i>
              <em>健康</em>
              <strong>{{ healthText(config, jobStatus(record)) }}</strong>
            </span>

            <span
              class="job-status-pill job-status-pill--state"
              :class="`job-status-pill--${normalizeJobState(recordString(record, 'state')).toLowerCase()}`"
            >
              <i></i>
              <em>状态</em>
              <strong>{{ stateText(recordString(record, 'state')) }}</strong>
            </span>
          </div>
        </div>
      </div>
    </template>

    <div v-if="record" class="job-record-detail">
      <section class="job-hero-card">
        <div class="job-hero-main">
          <div class="job-hero-left">
            <div class="job-hero-name">{{ recordString(record, 'job_name') || '-' }}</div>
            <div class="job-hero-desc">
              {{ recordString(record, 'user') || '-' }}
              <span>/</span>
              {{ formatDetailValue(coalesceRecordValue(record, 'partition', 'job.partition')) }}
              <span>/</span>
              {{ compactList(recordList(record, 'programs')) }}
            </div>
          </div>

          <div class="job-hero-node">
            <span>{{ detailReasonTitle(record) }}</span>
            <strong>{{ detailReasonValue(record) }}</strong>
          </div>
        </div>

        <div class="job-hero-meta">
          <div class="job-hero-meta-item">
            <span>用户</span>
            <strong>{{ recordString(record, 'user') || '-' }}</strong>
          </div>
          <div v-if="accountDisplay(record) !== '-'" class="job-hero-meta-item">
            <span>账户</span>
            <strong>{{ accountDisplay(record) }}</strong>
          </div>
          <div class="job-hero-meta-item">
            <span>分区</span>
            <strong>{{ formatDetailValue(coalesceRecordValue(record, 'partition', 'job.partition')) }}</strong>
          </div>
          <div class="job-hero-meta-item">
            <span>记录类型</span>
            <strong>{{ recordTypeText(record) }}</strong>
          </div>
        </div>
      </section>

      <el-alert
        v-if="recordString(record, 'record_note')"
        type="info"
        show-icon
        :closable="false"
        :title="recordString(record, 'record_note')"
      />

      <section v-if="executionInfoRows.length" class="detail-block">
        <div class="detail-block-title">执行信息</div>
        <div class="execution-info">
          <div v-for="row in executionInfoRows" :key="row.key" class="execution-info-item">
            <span>{{ row.label }}</span>
            <strong>{{ row.display }}</strong>
          </div>
        </div>
      </section>

      <div class="job-detail-groups">
        <section v-for="group in jobDetailGroups" :key="group.key" class="job-detail-group">
          <div class="job-detail-group__title">{{ group.title }}</div>
          <div class="job-detail-group__grid">
            <div v-for="item in group.items" :key="item.key" class="job-detail-field-card">
              <span>{{ item.label }}</span>
              <strong>{{ item.display }}</strong>
            </div>
          </div>
        </section>
      </div>

      <el-tabs v-model="activeTab" class="detail-tabs">
        <el-tab-pane label="资源趋势" name="trends">
          <div v-loading="trendLoading" class="job-detail-trends">
            <div class="job-detail-trend-toolbar">
              <el-segmented v-model="trendRangeModeModel" :options="trendRangeOptions" @change="emit('trendRangeChange')" />
              <el-date-picker
                v-model="trendTimeRangeModel"
                type="datetimerange"
                start-placeholder="开始时间"
                end-placeholder="结束时间"
                value-format="YYYY-MM-DDTHH:mm:ssZ"
                unlink-panels
                class="job-detail-trend-picker"
                @change="emit('trendTimeRangeChange')"
              />
              <el-button :icon="Refresh" :loading="trendLoading" @click="emit('trendRefresh')">刷新</el-button>
            </div>
            <el-empty
              v-if="!trendLoading && trendSamples.length === 0"
              :description="trendMessage || '暂无历史采样数据'"
            />
            <div v-else class="job-detail-trend-grid">
              <JobArchiveTrendChart title="CPU" unit="cores" :points="trendPoints" :fields="[{ key: 'cpu', label: '实际 CPU' }, { key: 'allocated_cpu', label: '申请 CPU', nullIfZero: true, connectNulls: true }]" />
              <JobArchiveTrendChart title="内存" unit="bytes" :points="trendPoints" :fields="[{ key: 'memory', label: '实际内存' }, { key: 'allocated_memory', label: '申请内存', nullIfZero: true, connectNulls: true }]" />
              <JobArchiveTrendChart title="IO" unit="B/s" :points="trendPoints" :fields="[{ key: 'read_bps', label: '读取' }, { key: 'write_bps', label: '写入' }]" />
              <JobArchiveTrendChart title="GPU 利用率" unit="%" :points="trendPoints" :fields="[{ key: 'gpu_usage_percent', label: '任务 GPU 利用率', connectNulls: true }]" />
              <JobArchiveTrendChart title="GPU 占用" unit="count" :points="trendPoints" :fields="[{ key: 'allocated_gpu', label: '申请 GPU', nullIfZero: true, connectNulls: true }, { key: 'gpu_processes', label: 'GPU 进程', connectNulls: true }]" />
              <JobArchiveTrendChart title="GPU 显存" unit="bytes" :points="trendPoints" :fields="[{ key: 'gpu_memory', label: '任务显存', connectNulls: true }]" />
            </div>
          </div>
        </el-tab-pane>
        <el-tab-pane label="变量" name="variables">
          <el-table :data="detailVariableRows" size="small" border class="detail-kv-table">
            <el-table-column prop="key" label="变量" min-width="220" show-overflow-tooltip />
            <el-table-column label="值" min-width="260">
              <template #default="{ row }">
                <span class="detail-value">{{ row.display }}</span>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>
        <el-tab-pane label="标签" name="labels">
          <el-table :data="detailLabelRows" size="small" border class="detail-kv-table">
            <el-table-column prop="key" label="标签" min-width="180" show-overflow-tooltip />
            <el-table-column label="值" min-width="260">
              <template #default="{ row }">
                <span class="detail-value">{{ row.display }}</span>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>
        <el-tab-pane label="兼容字段" name="fields">
          <el-table :data="detailFieldRows" size="small" border class="detail-kv-table">
            <el-table-column prop="key" label="字段" min-width="180" show-overflow-tooltip />
            <el-table-column label="值" min-width="260">
              <template #default="{ row }">
                <span class="detail-value">{{ row.display }}</span>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>
        <el-tab-pane label="原始 JSON" name="json">
          <pre class="detail-json">{{ selectedRecordJSON }}</pre>
        </el-tab-pane>
      </el-tabs>
    </div>
  </el-drawer>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Refresh } from '@element-plus/icons-vue'
import type { JobArchiveSample } from '../../api/jobArchive'
import type { JobMonitoringConfig, JobMonitoringRecord } from '../../api/jobs'
import JobArchiveTrendChart from '../jobArchive/JobArchiveTrendChart.vue'
import {
  accountDisplay,
  buildExecutionInfoRows,
  buildJobDetailGroups,
  coalesceRecordValue,
  compactList,
  defaultJobMonitoringConfig,
  detailReasonTitle,
  detailReasonValue,
  detailRows,
  formatDetailValue,
  healthText,
  jobStatus,
  normalizeJobState,
  recordList,
  recordString,
  recordTypeText,
  stateText,
} from '../../modules/jobMonitoring/display'

interface OptionItem {
  label: string
  value: string
}

const props = withDefaults(defineProps<{
  modelValue: boolean
  record: JobMonitoringRecord | null
  clusterId?: number
  config?: JobMonitoringConfig
  activeTab: string
  trendRangeMode: string
  trendTimeRange: [string, string] | null
  trendRangeOptions: OptionItem[]
  trendLoading: boolean
  trendMessage: string
  trendSamples: JobArchiveSample[]
}>(), {
  config: () => defaultJobMonitoringConfig,
  trendRangeOptions: () => [],
})

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  'update:activeTab': [value: string]
  'update:trendRangeMode': [value: string]
  'update:trendTimeRange': [value: [string, string] | null]
  trendRangeChange: []
  trendTimeRangeChange: []
  trendRefresh: []
}>()


const visibleModel = computed({
  get: () => props.modelValue,
  set: (value: boolean) => emit('update:modelValue', value),
})

const activeTab = computed({
  get: () => props.activeTab,
  set: (value: string) => emit('update:activeTab', value),
})

const trendRangeModeModel = computed({
  get: () => props.trendRangeMode,
  set: (value: string) => emit('update:trendRangeMode', value),
})

const trendTimeRangeModel = computed({
  get: () => props.trendTimeRange,
  set: (value: [string, string] | null) => emit('update:trendTimeRange', value),
})

const detailVariableRows = computed(() => detailRows(props.record?.values, (key) => key.startsWith('job.')))
const detailFieldRows = computed(() => detailRows(props.record?.values, (key) => !key.startsWith('job.')))
const detailLabelRows = computed(() => detailRows(props.record?.labels))
const selectedRecordJSON = computed(() => JSON.stringify(props.record, null, 2))
const executionInfoRows = computed(() => buildExecutionInfoRows(props.record))
const jobDetailGroups = computed(() => buildJobDetailGroups(props.record, props.config))
const trendPoints = computed(() => props.trendSamples.map((item) => ({ ...item } as Record<string, unknown>)))
</script>

<style scoped>
.job-detail-drawer :deep(.el-drawer__header) {
  margin-bottom: 0;
  padding: 16px 24px;
  border-bottom: 1px solid #e6edf5;
  background: linear-gradient(180deg, #ffffff 0%, #f8fafc 100%);
}

.job-detail-drawer :deep(.el-drawer__body) {
  padding: 18px 24px 24px;
  background: #f5f7fb;
}

.job-drawer-header {
  width: 100%;
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.job-drawer-header--compact {
  min-height: 42px;
  align-items: center;
  gap: 18px;
}

.job-drawer-heading {
  min-width: 0;
}

.job-drawer-eyebrow {
  color: #64748b;
  font-size: 12px;
  line-height: 1.2;
  margin-bottom: 4px;
}

.job-drawer-main-title {
  display: flex;
  align-items: center;
  gap: 10px;
}

.job-drawer-id {
  color: #0f172a;
  font-size: 20px;
  font-weight: 760;
  line-height: 1.15;
  letter-spacing: 0;
}

.job-status-pills {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 8px;
  flex-wrap: wrap;
}

.job-drawer-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 10px;
  flex-wrap: wrap;
}

.job-status-pill {
  height: 30px;
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 0 10px;
  border-radius: 999px;
  border: 1px solid #dbe4ef;
  background: #ffffff;
  color: #334155;
  box-shadow: 0 1px 2px rgba(15, 23, 42, 0.04);
}

.job-status-pill i {
  width: 7px;
  height: 7px;
  border-radius: 999px;
  background: #94a3b8;
}

.job-status-pill em {
  color: #64748b;
  font-size: 12px;
  font-style: normal;
  font-weight: 500;
}

.job-status-pill strong {
  color: #0f172a;
  font-size: 13px;
  font-weight: 680;
  line-height: 1;
}

.job-status-pill--normal,
.job-status-pill--running {
  border-color: #bbf7d0;
  background: #f0fdf4;
}

.job-status-pill--normal i,
.job-status-pill--running i {
  background: #22c55e;
}

.job-status-pill--pending {
  border-color: #fde68a;
  background: #fffbeb;
}

.job-status-pill--pending i {
  background: #f59e0b;
}

.job-status-pill--failed,
.job-status-pill--cancelled,
.job-status-pill--timeout,
.job-status-pill--node_fail,
.job-status-pill--out_of_memory,
.job-status-pill--danger {
  border-color: #fecaca;
  background: #fff1f2;
}

.job-status-pill--failed i,
.job-status-pill--cancelled i,
.job-status-pill--timeout i,
.job-status-pill--node_fail i,
.job-status-pill--out_of_memory i,
.job-status-pill--danger i {
  background: #ef4444;
}

.job-record-detail {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.job-hero-card {
  overflow: hidden;
  border: 1px solid #e4ebf5;
  border-radius: 16px;
  background: #ffffff;
  box-shadow: 0 10px 28px rgba(15, 23, 42, 0.06);
}

.job-hero-main {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 20px;
  padding: 18px 20px;
  background:
    radial-gradient(circle at top left, rgba(64, 158, 255, 0.12), transparent 34%),
    linear-gradient(180deg, #ffffff 0%, #fbfdff 100%);
}

.job-hero-left {
  min-width: 0;
}

.job-hero-name {
  color: #0f172a;
  font-size: 18px;
  font-weight: 760;
  line-height: 1.35;
  word-break: break-all;
}

.job-hero-desc {
  margin-top: 6px;
  color: #64748b;
  font-size: 13px;
  line-height: 1.45;
}

.job-hero-desc span {
  margin: 0 8px;
  color: #cbd5e1;
}

.job-hero-node {
  min-width: 180px;
  max-width: 360px;
  text-align: right;
}

.job-hero-node span {
  display: block;
  color: #64748b;
  font-size: 12px;
  margin-bottom: 6px;
}

.job-hero-node strong {
  color: #0f172a;
  font-size: 14px;
  font-weight: 650;
  line-height: 1.45;
  overflow-wrap: anywhere;
}

.job-hero-meta {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
  border-top: 1px solid #edf2f7;
  background: #ffffff;
}

.job-hero-meta-item {
  min-width: 0;
  padding: 13px 16px;
  border-right: 1px solid #edf2f7;
}

.job-hero-meta-item:last-child {
  border-right: 0;
}

.job-hero-meta-item span {
  display: block;
  color: #64748b;
  font-size: 12px;
  margin-bottom: 6px;
}

.job-hero-meta-item strong {
  display: block;
  color: #111827;
  font-size: 14px;
  font-weight: 680;
  line-height: 1.4;
  overflow-wrap: anywhere;
}

.detail-block,
.job-detail-group,
.detail-tabs {
  border: 1px solid #e4ebf5;
  border-radius: 14px;
  background: #ffffff;
  box-shadow: 0 6px 18px rgba(15, 23, 42, 0.035);
}

.detail-block,
.job-detail-group {
  padding: 14px;
}

.detail-block-title,
.job-detail-group__title {
  color: #0f172a;
  font-size: 13px;
  font-weight: 750;
  margin-bottom: 10px;
}

.execution-info {
  border: 1px solid #edf2f7;
  border-radius: 12px;
  display: grid;
  overflow: hidden;
  background: #ffffff;
}

.execution-info-item {
  display: grid;
  grid-template-columns: 96px minmax(0, 1fr);
  align-items: start;
  gap: 12px;
  padding: 11px 12px;
  min-width: 0;
}

.execution-info-item + .execution-info-item {
  border-top: 1px solid #edf2f7;
}

.execution-info-item span {
  color: #64748b;
  font-size: 12px;
  line-height: 1.6;
}

.execution-info-item strong {
  display: block;
  color: #0f172a;
  background: #f8fafc;
  border: 1px solid #eef2f7;
  border-radius: 8px;
  padding: 6px 8px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace;
  font-size: 12px;
  font-weight: 520;
  line-height: 1.5;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}

.job-detail-groups {
  display: grid;
  gap: 16px;
}

.job-detail-group {
  min-width: 0;
}

.job-detail-group__grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
}

.job-detail-field-card {
  min-width: 0;
  min-height: 72px;
  border: 1px solid #eef2f7;
  border-radius: 12px;
  background: #fbfcfe;
  padding: 12px 13px;
  box-shadow: none;
}

.job-detail-field-card span {
  display: block;
  color: #64748b;
  font-size: 12px;
  margin-bottom: 7px;
  line-height: 1.3;
}

.job-detail-field-card strong {
  display: block;
  color: #0f172a;
  font-size: 14px;
  font-weight: 680;
  line-height: 1.45;
  overflow-wrap: anywhere;
}

.detail-tabs {
  min-width: 0;
  padding: 6px 14px 14px;
}

.detail-tabs :deep(.el-tabs__header) {
  margin-bottom: 12px;
}

.job-detail-trends {
  min-height: 300px;
}

.job-detail-trend-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 12px;
}

.job-detail-trend-toolbar :deep(.el-segmented) {
  --el-segmented-item-selected-bg-color: #e8f1ff;
  --el-segmented-item-selected-color: #1d4ed8;
  font-size: 12px;
}

.job-detail-trend-picker {
  width: min(420px, 100%);
}

.job-detail-trend-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

.detail-kv-table {
  width: 100%;
}

.detail-value {
  display: inline-block;
  max-width: 100%;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  vertical-align: top;
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace;
  font-size: 12px;
  line-height: 1.5;
}

.detail-json {
  margin: 0;
  border: 1px solid #e4ebf5;
  border-radius: 10px;
  padding: 12px;
  max-height: 62vh;
  overflow: auto;
  background: #0f172a;
  color: #e5e7eb;
  font-size: 12px;
  line-height: 1.5;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

@media (max-width: 900px) {
  .job-hero-main {
    flex-direction: column;
  }

  .job-hero-node {
    text-align: left;
    max-width: none;
  }

  .job-hero-meta,
  .job-detail-group__grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 640px) {
  .job-drawer-header--compact {
    align-items: flex-start;
    flex-direction: column;
  }

  .job-status-pills {
    justify-content: flex-start;
  }

  .job-hero-meta,
  .job-detail-group__grid {
    grid-template-columns: 1fr;
  }

  .execution-info-item {
    grid-template-columns: 1fr;
  }
}
</style>
