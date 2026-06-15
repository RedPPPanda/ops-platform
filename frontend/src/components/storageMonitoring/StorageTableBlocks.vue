<template>
  <section v-if="activeTableBlocks.length" class="detail-section">
    <el-tabs v-model="activeTableBlockKey" class="storage-tabs">
      <el-tab-pane v-for="block in activeTableBlocks" :key="block.key" :label="tableBlockTabLabel(block)" :name="block.key" />
    </el-tabs>
    <div v-if="activeTableBlock" class="detail-heading">
      <div>
        <div class="detail-title">{{ activeTableBlock.title }}</div>
        <div class="detail-subtitle">{{ activeTableBlock.description || '按存储监控模板展示明细数据' }}</div>
      </div>
      <el-button size="small" :loading="tableBlockLoading[activeTableBlock.key]" @click="loadTableBlock(activeTableBlock)">刷新</el-button>
    </div>
    <el-table
      v-if="activeTableBlock"
      :data="pagedTableBlockRows(activeTableBlock)"
      v-loading="tableBlockLoading[activeTableBlock.key]"
      size="small"
      border
      :empty-text="tableBlockEmptyText(activeTableBlock)"
      :height="activeTableBlock.height"
      @sort-change="handleTableBlockSort(activeTableBlock, $event)"
    >
      <el-table-column
        v-for="column in activeTableBlock.columns"
        :key="column.key"
        :prop="column.key"
        :label="column.title || column.key"
        :width="column.width"
        :min-width="column.min_width || 120"
        :sortable="column.sortable === false ? false : 'custom'"
        show-overflow-tooltip
      >
        <template #default="{ row }">
          <el-tag v-if="column.format === 'status'" :type="statusCellType(tableCellValue(row, column))" size="small">
            {{ formatTableCell(tableCellValue(row, column), column) }}
          </el-tag>
          <span v-else>{{ formatTableCell(tableCellValue(row, column), column) }}</span>
        </template>
      </el-table-column>
    </el-table>
    <div v-if="activeTableBlock && tableBlockRows[activeTableBlock.key]?.length > tableBlockPageSize(activeTableBlock)" class="pagination">
      <el-pagination
        background
        layout="total, sizes, prev, pager, next"
        :total="tableBlockRows[activeTableBlock.key]?.length || 0"
        :page-sizes="tableBlockPageSizesOptions(activeTableBlock)"
        :current-page="tableBlockPage(activeTableBlock)"
        :page-size="tableBlockPageSize(activeTableBlock)"
        @current-change="setTableBlockPage(activeTableBlock, $event)"
        @size-change="setTableBlockPageSize(activeTableBlock, $event)"
      />
    </div>
  </section>
</template>

<script setup lang="ts">
import type { MonitoringTableColumn, MonitoringTemplateBlock } from '../../api/metricTemplates'
import type { StorageTableBlockRow } from '../../modules/storageMonitoring/types'

const activeTableBlockKey = defineModel<string>('activeTableBlockKey', { required: true })

defineProps<{
  activeTableBlock: MonitoringTemplateBlock | undefined
  activeTableBlocks: MonitoringTemplateBlock[]
  formatTableCell: (value: string | number | undefined, column: MonitoringTableColumn) => string
  handleTableBlockSort: (block: MonitoringTemplateBlock, event: { prop?: string; order?: 'ascending' | 'descending' | null }) => void
  loadTableBlock: (block: MonitoringTemplateBlock) => void
  pagedTableBlockRows: (block: MonitoringTemplateBlock) => StorageTableBlockRow[]
  setTableBlockPage: (block: MonitoringTemplateBlock, page: number) => void
  setTableBlockPageSize: (block: MonitoringTemplateBlock, size: number) => void
  statusCellType: (value?: string | number) => string
  tableBlockEmptyText: (block: MonitoringTemplateBlock) => string
  tableBlockLoading: Record<string, boolean>
  tableBlockPage: (block: MonitoringTemplateBlock) => number
  tableBlockPageSize: (block: MonitoringTemplateBlock) => number
  tableBlockPageSizesOptions: (block: MonitoringTemplateBlock) => number[]
  tableBlockRows: Record<string, StorageTableBlockRow[]>
  tableBlockTabLabel: (block: MonitoringTemplateBlock) => string
  tableCellValue: (row: StorageTableBlockRow, column: MonitoringTableColumn) => string | number | undefined
}>()
</script>

<style scoped>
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

.detail-heading > div {
  min-width: 0;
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
  align-items: center;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
  margin-top: 14px;
}
</style>
