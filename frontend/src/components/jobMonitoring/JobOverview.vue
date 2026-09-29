<template>
  <section class="job-overview">
    <div class="summary-panel">
      <el-alert
        v-if="response?.message"
        :title="response.message"
        :type="response.data_status === 'stale' || response.data_status === 'unavailable' ? 'warning' : 'info'"
        show-icon
        :closable="false"
        class="message-alert"
      />

      <div class="summary-grid">
        <div v-for="block in summaryBlocks" :key="block.key" class="summary-item" :class="block.emphasis">
          <span>{{ block.title || block.target }}</span>
          <strong>{{ formatConfiguredValue(summaryValue(block.target), block.formatter, block.unit) }}</strong>
        </div>
      </div>
    </div>

    <div v-if="topBlocks.length" class="ranking-panel">
      <el-tabs v-model="rankingTabModel" class="ranking-tabs">
        <el-tab-pane v-for="block in topBlocks" :key="block.key" :label="block.title || block.key" :name="block.key" />
      </el-tabs>
      <el-table :data="rankingRows" size="small" border class="ranking-table">
        <el-table-column label="Job ID" min-width="110" sortable :sort-method="rankingTextSortMethod('job_id')">
          <template #default="{ row }">{{ recordValue(row, 'job_id') || row.id }}</template>
        </el-table-column>
        <el-table-column label="用户" min-width="110" show-overflow-tooltip sortable :sort-method="rankingTextSortMethod('user')">
          <template #default="{ row }">{{ recordValue(row, 'user') || '-' }}</template>
        </el-table-column>
        <el-table-column :label="topMetricTitle(activeTopBlock)" min-width="120" sortable :sort-method="rankingSortMethod">
          <template #default="{ row }">{{ rankingMetricValue(row, activeTopBlock) }}</template>
        </el-table-column>
      </el-table>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type {
  JobMonitoringConfig,
  JobMonitoringRecord,
  JobMonitoringResponse,
} from '../../api/jobs'
import {
  defaultJobMonitoringConfig,
  formatConfiguredValue,
  rankingMetricRawValue,
  rankingMetricValue,
  recordValue,
  topMetricTitle,
} from '../../modules/jobMonitoring/display'

const props = withDefaults(defineProps<{
  response: JobMonitoringResponse | null
  config?: JobMonitoringConfig
  rankingTab: string
}>(), {
  config: () => defaultJobMonitoringConfig,
})

const emit = defineEmits<{
  (event: 'update:rankingTab', value: string): void
}>()

const rankingTabModel = computed({
  get: () => props.rankingTab,
  set: (value: string) => emit('update:rankingTab', value),
})

const summaryBlocks = computed(() => (props.config.summary_configs || [])
  .filter((item) => item.enabled !== false)
  .filter((item) => !['total_gpu_memory', 'total_memory'].includes(item.target))
  .filter((item) => !['job.summary.total_gpu_memory', 'job.summary.total_memory'].includes(item.key))
  .filter((item) => item.target !== 'unbounded_memory_jobs' || props.config.show_unbounded_memory)
)
const topBlocks = computed(() => (props.config.top_configs || []).filter((item) => item.enabled !== false))
const activeTopBlock = computed(() => topBlocks.value.find((item) => item.key === props.rankingTab) || topBlocks.value[0])

const rankingRows = computed(() => {
  const block = activeTopBlock.value
  if (!block) return []
  return props.response?.top_results?.[block.key] || []
})

function rankingSortMethod(left: JobMonitoringRecord, right: JobMonitoringRecord) {
  return rankingMetricRawValue(left, activeTopBlock.value) - rankingMetricRawValue(right, activeTopBlock.value)
}

function rankingTextSortMethod(key: string) {
  return (left: JobMonitoringRecord, right: JobMonitoringRecord) => String(recordValue(left, key) || '').localeCompare(String(recordValue(right, key) || ''))
}

function summaryValue(target: string) {
  return props.response?.summary_values?.[target] ?? props.response?.summary?.[target] ?? 0
}
</script>

<style scoped>
.job-overview {
  display: grid;
  grid-template-columns: minmax(0, 3fr) minmax(420px, 2fr);
  gap: 14px;
  margin-bottom: 14px;
}

.summary-panel,
.ranking-panel {
  border: 1px solid var(--ops-border);
  border-radius: 8px;
  background: #ffffff;
  padding: 12px;
  min-width: 0;
}

.summary-panel {
  display: flex;
  flex-direction: column;
}

.message-alert {
  margin-bottom: 12px;
}

.summary-grid {
  flex: 1;
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  grid-template-rows: repeat(3, minmax(62px, 1fr));
  gap: 8px;
}

.summary-item {
  display: flex;
  flex-direction: column;
  justify-content: center;
  min-height: 62px;
  border: 1px solid var(--ops-border);
  border-radius: 7px;
  padding: 8px;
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
  line-height: 1.25;
  margin-bottom: 4px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.summary-item strong {
  color: var(--ops-text);
  font-size: 16px;
  line-height: 1.2;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.ranking-tabs {
  margin-bottom: 8px;
}

.ranking-table {
  width: 100%;
}

@media (max-width: 1200px) {
  .job-overview {
    grid-template-columns: 1fr;
  }
}

@media (max-width: 760px) {
  .summary-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
    grid-template-rows: none;
  }
}
</style>
