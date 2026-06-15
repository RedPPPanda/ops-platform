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
          v-for="column in tableColumns"
          :key="column.key"
          :prop="jobColumnProp(column)"
          :label="jobColumnLabel(column)"
          :min-width="jobColumnMinWidth(column)"
          :width="jobColumnWidth(column)"
          :fixed="jobColumnFixed(column)"
          :sortable="jobColumnSortable(column)"
          :sort-method="jobColumnSortMethod(column)"
        >
          <template #default="{ row }">
            <el-tooltip :content="columnTooltip(column.key, row, jobColumnFallbackTooltip(column, row))" placement="top" :disabled="!shouldShowColumnTooltip(column, row)">
              <el-tag v-if="column.key === 'health'" size="small" :type="healthTagType(config, jobStatus(row))">{{ healthText(config, jobStatus(row)) }}</el-tag>
              <el-tag v-else-if="column.key === 'state'" size="small" :type="stateTagType(recordString(row, 'state'))">{{ stateText(recordString(row, 'state')) }}</el-tag>
              <span v-else class="list-value">{{ formatJobCell(row, column, config, showGpuUuid) }}</span>
            </el-tooltip>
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
        <span>{{ response?.cache_hit ? '缓存命中' : '实时查询' }}</span>
        <span>观测时间：{{ formatTime(response?.observed_at) }}</span>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { View } from '@element-plus/icons-vue'
import type {
  JobMonitoringColumn,
  JobMonitoringConfig,
  JobMonitoringRecord,
  JobMonitoringResponse,
} from '../../api/jobs'
import JobNodeContext from './JobNodeContext.vue'
import {
  allocationHelp,
  compareJobColumnValues,
  defaultJobMonitoringConfig,
  formatJobCell,
  formatTime,
  fullList,
  hasHiddenListItems,
  healthTagType,
  healthText,
  hiddenJobTableColumnKeys,
  hiddenJobTableVariableKeys,
  jobColumnFixed,
  jobColumnFormatter,
  jobColumnLabel,
  jobColumnMinWidth,
  jobColumnProp,
  jobColumnRawValue,
  jobColumnSortable,
  jobColumnWidth,
  jobStateFilterOptions,
  jobStatus,
  jobTableColumnOrder,
  jobTableSortField,
  recordString,
  renderJobTemplate,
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

const columnMap = computed(() => {
  const entries = (props.config.columns || []).map((item) => [item.key, item])
  return Object.fromEntries(entries)
})
const tableColumns = computed(() => (props.config.columns || [])
  .filter((item) => item.enabled !== false)
  .filter((item) => !hiddenJobTableColumnKeys.has(item.key) && !hiddenJobTableVariableKeys.has(item.variable_key || ''))
  .sort((left, right) => jobTableColumnOrder(left) - jobTableColumnOrder(right))
)

function handleTableSort(event: { prop?: string; order?: 'ascending' | 'descending' | null }) {
  const nextSort = jobTableSortField(event.prop, tableColumns.value, props.showGpuUuid)
  if (!nextSort || !event.order) return
  emit('sort-change', {
    sort: nextSort,
    sortOrder: event.order === 'ascending' ? 'asc' : 'desc',
  })
}

function jobColumnSortMethod(column: JobMonitoringColumn) {
  if (column.sort_key || jobColumnSortable(column) === 'custom') return undefined
  return (left: JobMonitoringRecord, right: JobMonitoringRecord) => compareJobColumnValues(
    jobColumnRawValue(left, column, props.showGpuUuid),
    jobColumnRawValue(right, column, props.showGpuUuid),
  )
}

function jobColumnFallbackTooltip(column: JobMonitoringColumn, row: JobMonitoringRecord) {
  const formatter = jobColumnFormatter(column)
  if (formatter === 'list' || formatter === 'gpu_identity') return fullList(jobColumnRawValue(row, column, props.showGpuUuid) as string[] | undefined)
  if (column.key === 'allocated_cpu') return allocationHelp(props.config, recordString(row, 'allocation_accuracy'))
  if (column.key === 'health') return recordString(row, 'health_message') || '-'
  return formatJobCell(row, column, props.config, props.showGpuUuid)
}

function shouldShowColumnTooltip(column: JobMonitoringColumn, row: JobMonitoringRecord) {
  const tooltip = columnTooltip(column.key, row, jobColumnFallbackTooltip(column, row))
  const raw = jobColumnRawValue(row, column, props.showGpuUuid)
  return Boolean(tooltip && (Array.isArray(raw) ? hasHiddenListItems(raw) : tooltip !== formatJobCell(row, column, props.config, props.showGpuUuid)))
}

function columnTooltip(key: string, row: JobMonitoringRecord, fallback = '') {
  const template = columnMap.value[key]?.tooltip_template || ''
  const variables = columnMap.value[key]?.tooltip_variables || []
  const rendered = template ? renderJobTemplate(template, row, variables) : fallback
  return rendered || fallback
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
