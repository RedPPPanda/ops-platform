<template>
  <el-tabs v-model="activeGroupModel" class="trend-tabs" @tab-change="emit('trend-group-change')">
    <el-tab-pane v-for="group in trendGroups" :key="group.type" :label="group.title" :name="group.type">
      <div class="trend-group-meta">{{ group.description || '按模板配置展示趋势监控' }}</div>
      <div class="trend-grid">
        <MetricLineChart
          v-for="item in trendCards"
          :key="item.key"
          :title="item.title"
          :legend="trendLegend"
          :unit="item.unit"
          :points="item.points"
          :loading="trendsLoading"
          :status="item.status"
          :message="item.message"
        />
      </div>
      <section v-for="block in tableBlocks" :key="block.key" class="detail-section">
        <div class="detail-heading">
          <div>
            <div class="detail-title">{{ block.title }}</div>
            <div class="detail-subtitle">{{ block.description || '按模板配置展示明细数据' }}</div>
          </div>
          <el-button size="small" :loading="tableBlockLoading[block.key]" @click="emit('load-table-block', block)">刷新</el-button>
        </div>
        <el-table
          :data="pagedTableBlockRows(block)"
          v-loading="tableBlockLoading[block.key]"
          size="small"
          border
          :height="block.height"
          @sort-change="emit('table-sort', block, $event)"
        >
          <el-table-column
            v-for="column in block.columns"
            :key="column.key"
            :prop="column.key"
            :label="column.title || column.key"
            :width="column.width"
            :min-width="column.min_width || 120"
            :sortable="column.sortable === false ? false : 'custom'"
            show-overflow-tooltip
          >
            <template #default="{ row }">
              <el-tag v-if="column.format === 'status'" :type="statusCellType(tableCellValue(row, column))" size="small">{{ formatTableCell(tableCellValue(row, column), column) }}</el-tag>
              <span v-else>{{ formatTableCell(tableCellValue(row, column), column) }}</span>
            </template>
          </el-table-column>
        </el-table>
        <div v-if="(tableBlockRows[block.key]?.length || 0) > tableBlockPageSize(block)" class="pagination">
          <el-pagination
            background
            layout="total, sizes, prev, pager, next"
            :total="tableBlockRows[block.key]?.length || 0"
            :page-sizes="tableBlockPageSizesOptions(block)"
            :current-page="tableBlockPage(block)"
            :page-size="tableBlockPageSize(block)"
            @current-change="emit('table-page-change', block, $event)"
            @size-change="emit('table-page-size-change', block, $event)"
          />
        </div>
      </section>
    </el-tab-pane>
  </el-tabs>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { MonitoringRangePoint } from '../../api/monitoring'
import type { MonitoringTableColumn, MonitoringTemplateBlock } from '../../api/metricTemplates'
import MetricLineChart from '../MetricLineChart.vue'

export interface MonitoringTrendGroupView {
  type: string
  title: string
  description: string
  blocks: MonitoringTemplateBlock[]
}

export interface MonitoringTrendCardView {
  key: string
  title: string
  unit: string
  points: MonitoringRangePoint[]
  status: string
  message: string
}

export type MonitoringTableBlockRow = Record<string, string | number | undefined>

const props = defineProps<{
  trendGroups: MonitoringTrendGroupView[]
  activeTrendGroup: string
  trendCards: MonitoringTrendCardView[]
  trendLegend: string
  trendsLoading: boolean
  tableBlocks: MonitoringTemplateBlock[]
  tableBlockRows: Record<string, MonitoringTableBlockRow[]>
  tableBlockLoading: Record<string, boolean>
  pagedTableBlockRows: (block: MonitoringTemplateBlock) => MonitoringTableBlockRow[]
  tableBlockPage: (block: MonitoringTemplateBlock) => number
  tableBlockPageSize: (block: MonitoringTemplateBlock) => number
  tableBlockPageSizesOptions: (block: MonitoringTemplateBlock) => number[]
  tableCellValue: (row: MonitoringTableBlockRow, column: MonitoringTableColumn) => string | number | undefined
  formatTableCell: (value: string | number | undefined, column: MonitoringTableColumn) => string
  statusCellType: (value?: string | number) => string
}>()

const emit = defineEmits<{
  (event: 'update:activeTrendGroup', value: string): void
  (event: 'trend-group-change'): void
  (event: 'load-table-block', block: MonitoringTemplateBlock): void
  (event: 'table-sort', block: MonitoringTemplateBlock, value: { prop?: string; order?: 'ascending' | 'descending' | null }): void
  (event: 'table-page-change', block: MonitoringTemplateBlock, value: number): void
  (event: 'table-page-size-change', block: MonitoringTemplateBlock, value: number): void
}>()

const activeGroupModel = computed({
  get: () => props.activeTrendGroup,
  set: (value: string) => emit('update:activeTrendGroup', value),
})
</script>

<style scoped>
.trend-tabs {
  margin-top: 14px;
}

.trend-group-meta {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.trend-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  margin-top: 14px;
}

.detail-section {
  margin-top: 16px;
}

.detail-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 10px;
}

.detail-title {
  color: var(--ops-text);
  font-size: 14px;
  font-weight: 650;
}

.detail-subtitle {
  margin-top: 3px;
  color: var(--ops-text-muted);
  font-size: 12px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  align-items: center;
  flex-wrap: wrap;
  margin-top: 14px;
}

@media (max-width: 1100px) {
  .trend-grid {
    grid-template-columns: 1fr;
  }
}
</style>
