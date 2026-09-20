import { ref, type ComputedRef, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import { queryMonitoringInstant } from '../../api/monitoring'
import type { MonitoringTemplateBlock } from '../../api/metricTemplates'
import {
  buildTableBlockRows,
  normalizedTableBlockPageSize,
  tableBlockPageSizesOptions as configuredTableBlockPageSizesOptions,
} from './data'
import {
  compareTableBlockValues,
  tableBlockSortValue,
  type MonitoringTableRow,
} from './display'

interface UseMonitoringTableBlocksOptions {
  selectedClusterID: Ref<number | undefined>
  monitorMode: Ref<'cluster' | 'node' | 'governance'>
  activeTrendGroup: Ref<string>
  activeTableBlocks: ComputedRef<MonitoringTemplateBlock[]>
}

type SortState = { prop: string; order: 'ascending' | 'descending' | null }

export function useMonitoringTableBlocks(options: UseMonitoringTableBlocksOptions) {
  const tableBlockRows = ref<Record<string, MonitoringTableRow[]>>({})
  const tableBlockLoading = ref<Record<string, boolean>>({})
  const tableBlockPages = ref<Record<string, number>>({})
  const tableBlockPageSizes = ref<Record<string, number>>({})
  const tableBlockSorts = ref<Record<string, SortState>>({})

  async function loadTableBlocks(loadOptions: { silent?: boolean } = {}) {
    await runWithConcurrency(options.activeTableBlocks.value, 1, (block) => loadTableBlock(block, loadOptions))
  }

  async function loadTableBlock(block: MonitoringTemplateBlock, loadOptions: { silent?: boolean } = {}) {
    if (!options.selectedClusterID.value || !block.key || (block.display_type || block.type) !== 'table') return
    const clusterID = options.selectedClusterID.value
    const group = options.activeTrendGroup.value
    if (!loadOptions.silent) {
      tableBlockLoading.value = { ...tableBlockLoading.value, [block.key]: true }
    }
    try {
      const queries = block.queries || {}
      let hasWarmingQuery = false
      const entries = await runWithConcurrency(
        Object.entries(queries),
        4,
        async ([key, queryConfig]) => {
          const query = typeof queryConfig === 'string' ? queryConfig : String(queryConfig?.query || '')
          const variableKey = typeof queryConfig === 'string' ? undefined : queryConfig?.variable_key
          if (!query && !variableKey) return [key, []] as const
          const response = await queryMonitoringInstant({
            cluster_id: clusterID,
            query,
            variable_key: variableKey,
            cache_enabled: block.cache_enabled,
            cache_mode: block.cache_mode,
            cache_ttl_seconds: block.cache_ttl_seconds,
            stale_ttl_seconds: block.stale_ttl_seconds,
          })
          if (response.status === 'warming') hasWarmingQuery = true
          return [key, response.samples || []] as const
        },
      )
      if (!isSameTableContext(clusterID, group)) return
      const rows = buildTableBlockRows(block, Object.fromEntries(entries))
      tableBlockRows.value = { ...tableBlockRows.value, [block.key]: rows }
      if (!tableBlockPages.value[block.key]) {
        tableBlockPages.value = { ...tableBlockPages.value, [block.key]: 1 }
      }
      if (hasWarmingQuery) {
        window.setTimeout(() => {
          if (isSameTableContext(clusterID, group)) {
            loadTableBlock(block, { silent: true })
          }
        }, 2000)
      }
    } catch {
      if (options.selectedClusterID.value === clusterID) {
        tableBlockRows.value = { ...tableBlockRows.value, [block.key]: [] }
        tableBlockPages.value = { ...tableBlockPages.value, [block.key]: 1 }
        ElMessage.error(`加载${block.title || block.key}失败`)
      }
    } finally {
      if (options.selectedClusterID.value === clusterID && !loadOptions.silent) {
        tableBlockLoading.value = { ...tableBlockLoading.value, [block.key]: false }
      }
    }
  }

  function resetTableBlockPagination() {
    tableBlockPages.value = {}
    tableBlockPageSizes.value = {}
    tableBlockSorts.value = {}
  }

  function clearTableBlocks() {
    tableBlockRows.value = {}
    tableBlockLoading.value = {}
    resetTableBlockPagination()
  }

  function tableBlockPage(block: MonitoringTemplateBlock) {
    return tableBlockPages.value[block.key] || 1
  }

  function tableBlockPageSize(block: MonitoringTemplateBlock) {
    return tableBlockPageSizes.value[block.key] || normalizedTableBlockPageSize(block)
  }

  function tableBlockPageSizesOptions(block: MonitoringTemplateBlock) {
    return configuredTableBlockPageSizesOptions(block)
  }

  function setTableBlockPage(block: MonitoringTemplateBlock, page: number) {
    tableBlockPages.value = { ...tableBlockPages.value, [block.key]: page }
  }

  function setTableBlockPageSize(block: MonitoringTemplateBlock, size: number) {
    tableBlockPageSizes.value = { ...tableBlockPageSizes.value, [block.key]: size }
    setTableBlockPage(block, 1)
  }

  function handleTableBlockSort(block: MonitoringTemplateBlock, event: { prop?: string; order?: 'ascending' | 'descending' | null }) {
    if (!event.prop || !event.order) {
      const next = { ...tableBlockSorts.value }
      delete next[block.key]
      tableBlockSorts.value = next
    } else {
      tableBlockSorts.value = { ...tableBlockSorts.value, [block.key]: { prop: event.prop, order: event.order } }
    }
    setTableBlockPage(block, 1)
  }

  function pagedTableBlockRows(block: MonitoringTemplateBlock) {
    const rows = sortedTableBlockRows(block)
    const size = tableBlockPageSize(block)
    const page = tableBlockPage(block)
    const start = (page - 1) * size
    return rows.slice(start, start + size)
  }

  function sortedTableBlockRows(block: MonitoringTemplateBlock) {
    const rows = [...(tableBlockRows.value[block.key] || [])]
    const sortState = tableBlockSorts.value[block.key]
    if (!sortState?.prop || !sortState.order) return rows
    const column = (block.columns || []).find((item) => item.key === sortState.prop)
    rows.sort((left, right) => {
      const result = compareTableBlockValues(tableBlockSortValue(left, column, sortState.prop), tableBlockSortValue(right, column, sortState.prop))
      return sortState.order === 'descending' ? -result : result
    })
    return rows
  }

  function isSameTableContext(clusterID: number, group: string) {
    return options.selectedClusterID.value === clusterID && options.monitorMode.value === 'cluster' && options.activeTrendGroup.value === group
  }

  return {
    clearTableBlocks,
    handleTableBlockSort,
    loadTableBlock,
    loadTableBlocks,
    pagedTableBlockRows,
    resetTableBlockPagination,
    setTableBlockPage,
    setTableBlockPageSize,
    tableBlockLoading,
    tableBlockPage,
    tableBlockPageSize,
    tableBlockPageSizesOptions,
    tableBlockRows,
  }
}

async function runWithConcurrency<T, R>(items: T[], limit: number, worker: (item: T) => Promise<R>): Promise<R[]> {
  const results: R[] = []
  let nextIndex = 0
  const workerCount = Math.min(Math.max(limit, 1), items.length)
  await Promise.all(
    Array.from({ length: workerCount }, async () => {
      while (nextIndex < items.length) {
        const currentIndex = nextIndex
        nextIndex += 1
        results[currentIndex] = await worker(items[currentIndex])
      }
    }),
  )
  return results
}
