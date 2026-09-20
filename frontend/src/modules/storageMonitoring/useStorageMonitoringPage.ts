import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { getClusters, type ClusterItem } from '../../api/assets'
import {
  getGPFSIOAttribution,
  getStorageQuotaSnapshots,
  queryMonitoringInstant,
  queryMonitoringRange,
  type GPFSIOAnnotation,
  type GPFSIOAttributionResponse,
  type GPFSIOAttributionParams,
} from '../../api/monitoring'
import { getMonitoringPanelGroups, type MonitoringPanelGroup, type MonitoringTemplateBlock } from '../../api/metricTemplates'
import { shortTrendMessage } from './display'
import {
  buildTableBlockRows,
  normalizedTableBlockPageSize,
  pagedTableBlockRows as getPagedTableBlockRows,
  tableBlockEmptyText as getTableBlockEmptyText,
  tableBlockPageSizesOptions as getTableBlockPageSizesOptions,
  tableBlockTabLabel as getTableBlockTabLabel,
} from './tableBlocks'
import {
  runWithConcurrency,
  storedNumber,
  storedString,
  storeNumber,
  trendWindow,
} from './runtime'
import type {
  StorageTableBlockRow,
  StorageTableBlockSort,
  StorageTrendCard,
  StorageTrendDefinition,
  StorageTrendGroup,
} from './types'

const pageSize = 100
const storageDataFreshMs = 3 * 60_000
const storageClusterStorageKey = 'ops.storage_monitoring.cluster_id'
const storageTrendRangeStorageKey = 'ops.storage_monitoring.trend_range'
const gpfsAttributionMetrics: GPFSIOAttributionParams['metric'][] = ['read_bps', 'write_bps', 'read_iops', 'write_iops']
type TrendWindow = ReturnType<typeof trendWindow>
type LoadStorageDataOptions = {
  silent?: boolean
}

export function useStorageMonitoringPage() {
  const clustersLoading = ref(false)
  const loading = ref(false)
  const trendsLoading = ref(false)
  const selectedClusterID = ref<number>()
  const trendRange = ref(storedString(storageTrendRangeStorageKey, '1h'))
  const clusters = ref<ClusterItem[]>([])
  const storageGroups = ref<StorageTrendGroup[]>([])
  const trendCards = ref<StorageTrendCard[]>([])
  const tableBlockRows = ref<Record<string, StorageTableBlockRow[]>>({})
  const tableBlockRowClusterIDs = ref<Record<string, number>>({})
  const tableBlockLoading = ref<Record<string, boolean>>({})
  const tableBlockPages = ref<Record<string, number>>({})
  const tableBlockPageSizes = ref<Record<string, number>>({})
  const tableBlockSorts = ref<Record<string, StorageTableBlockSort>>({})
  const tableBlockSearches = ref<Record<string, string>>({})
  const activeTableBlockKey = ref('')
  const gpfsAttributions = ref<Partial<Record<GPFSIOAttributionParams['metric'], GPFSIOAttributionResponse>>>({})
  let requestSeq = 0
  let lastLoadedAt = 0
  let clustersPromise: Promise<void> | undefined
  let storageDataPromise: Promise<void> | undefined

  const selectedCluster = computed(() => clusters.value.find((item) => item.id === selectedClusterID.value))
  const activeGroup = computed(() => storageGroups.value[0])
  const activeLineBlocks = computed(() => sortStorageLineBlocks((activeGroup.value?.blocks || []).filter((block) => (block.display_type || block.type) === 'line_chart')))
  const activeTableBlocks = computed(() => (activeGroup.value?.blocks || []).filter((block) => (block.display_type || block.type) === 'table'))
  const activeTableBlock = computed(() => activeTableBlocks.value.find((block) => block.key === activeTableBlockKey.value) || activeTableBlocks.value[0])
  const activeTrendDefinitions = computed<StorageTrendDefinition[]>(() =>
    activeLineBlocks.value
      .filter((block) => block.key && block.query)
      .map((block) => ({
        key: block.key,
        title: block.title || block.key,
        unit: block.unit || '',
        query: block.query || '',
        variableKey: block.variable_key,
        series_label: typeof block.series_label === 'string' ? block.series_label : undefined,
        extra_queries: normalizeTrendExtraQueries(block.extra_queries),
        cache_enabled: block.cache_enabled,
        cache_mode: block.cache_mode,
        cache_ttl_seconds: block.cache_ttl_seconds,
        stale_ttl_seconds: block.stale_ttl_seconds,
      })),
  )
  const gpfsAttributionEnabled = computed(() =>
    activeLineBlocks.value.some((block) => block.attribution_enabled === true && gpfsMetricFromTrendKey(block.key)),
  )
  const activeGPFSAttributionMetrics = computed(() => {
    const values = new Set<GPFSIOAttributionParams['metric']>()
    for (const block of activeLineBlocks.value) {
      const metric = gpfsMetricFromTrendKey(block.key)
      if (metric) values.add(metric)
    }
    return gpfsAttributionMetrics.filter((metric) => values.has(metric))
  })
  const trendLegend = computed(() => selectedCluster.value?.name || '集群')
  const storageStatus = computed(() => {
    if (!selectedClusterID.value) return { text: '未选择', type: 'info' as const }
    if (!activeGroup.value) return { text: '未启用', type: 'info' as const }
    const hasError = trendCards.value.some((item) => item.status === 'error') || Object.values(tableBlockLoading.value).some(Boolean)
    return hasError ? { text: '查询中', type: 'warning' as const } : { text: '已启用', type: 'success' as const }
  })

  async function loadClusters() {
    if (clustersPromise) return clustersPromise
    clustersLoading.value = true
    clustersPromise = (async () => {
      try {
        const response = await getClusters({ page: 1, page_size: pageSize })
        clusters.value = response.items
        if (!selectedClusterID.value && clusters.value.length) {
          const storedClusterID = storedNumber(storageClusterStorageKey)
          selectedClusterID.value = clusters.value.find((item) => item.id === storedClusterID)?.id || clusters.value[0].id
          storeNumber(storageClusterStorageKey, selectedClusterID.value)
        }
        if (selectedClusterID.value && (!lastLoadedAt || !storageGroups.value.length)) {
          await loadStorageData()
        }
      } catch {
        ElMessage.error('加载集群失败')
      } finally {
        clustersLoading.value = false
        clustersPromise = undefined
      }
    })()
    return clustersPromise
  }

  function activateStorageMonitoringPage() {
    if (!clusters.value.length) {
      void loadClusters()
      return
    }
    if (!selectedClusterID.value) return
    if (!lastLoadedAt || !activeGroup.value) {
      void loadStorageData()
      return
    }
    if (Date.now() - lastLoadedAt > storageDataFreshMs) {
      void loadStorageData({ silent: true })
    }
  }

  async function loadStorageData(rawOptions?: LoadStorageDataOptions) {
    if (storageDataPromise) return storageDataPromise
    const options = typeof rawOptions === 'object' && rawOptions ? rawOptions : {}
    storageDataPromise = doLoadStorageData(options).finally(() => {
      storageDataPromise = undefined
    })
    return storageDataPromise
  }

  async function doLoadStorageData(options: LoadStorageDataOptions = {}) {
    if (!selectedClusterID.value) {
      requestSeq += 1
      lastLoadedAt = 0
      storageGroups.value = []
      trendCards.value = []
      clearTableBlockRows()
      resetTableBlockPagination()
      return
    }
    const currentSeq = ++requestSeq
    const clusterID = selectedClusterID.value
    if (!options.silent) loading.value = true
    try {
      const response = await getMonitoringPanelGroups(clusterID)
      if (currentSeq !== requestSeq || selectedClusterID.value !== clusterID) return
      storageGroups.value = normalizeStorageGroups(response.groups || [])
      clearGPFSAttribution()
      if (!options.silent || !trendCards.value.length) trendCards.value = defaultTrendCards('loading')
      await Promise.all([
        loadTrends(currentSeq, clusterID, { silent: options.silent }),
        loadTableBlocks(currentSeq, clusterID, { silent: options.silent }),
      ])
      if (currentSeq === requestSeq && selectedClusterID.value === clusterID) lastLoadedAt = Date.now()
    } catch {
      if (currentSeq === requestSeq && !options.silent) ElMessage.error('加载存储监控失败')
    } finally {
      if (currentSeq === requestSeq && !options.silent) loading.value = false
    }
  }

  async function loadTrends(currentSeq = requestSeq, clusterID = selectedClusterID.value, options: LoadStorageDataOptions = {}) {
    if (!clusterID || !activeGroup.value) {
      trendCards.value = []
      return
    }
    if (!options.silent) trendsLoading.value = true
    const range = trendRange.value
    const { start, end, step } = trendWindow(range)
    const definitions = [...activeTrendDefinitions.value]
    if (!options.silent || !trendCards.value.length) {
      trendCards.value = definitions.map((definition) => ({ ...definition, points: [], status: 'loading', message: '' }))
    }
    try {
      const results = await Promise.all(
        definitions.map(async (definition) => {
          try {
            const response = await queryMonitoringRange({
              cluster_id: clusterID,
              query: definition.query,
			  variable_key: definition.variableKey,
              start,
              end,
              step,
              unit: definition.unit,
              cache_enabled: definition.cache_enabled,
              cache_mode: definition.cache_mode,
              cache_ttl_seconds: definition.cache_ttl_seconds,
              stale_ttl_seconds: definition.stale_ttl_seconds,
            })
            return {
              ...definition,
              points: response.series[0]?.points || [],
              series: await loadExtraTrendSeries(definition, response.series[0]?.points || [], { clusterID, start, end, step }),
              status: response.status,
              message: shortTrendMessage(response.message),
            }
          } catch {
            return { ...definition, points: [], status: 'error', message: '趋势查询失败' }
          }
        }),
      )
      if (currentSeq !== requestSeq || selectedClusterID.value !== clusterID || trendRange.value !== range) return
      trendCards.value = results
      if (gpfsAttributionEnabled.value) loadGPFSAttributions({ start, end, step })
    } finally {
      if (currentSeq === requestSeq && !options.silent) trendsLoading.value = false
    }
  }

  async function loadTableBlocks(currentSeq = requestSeq, clusterID = selectedClusterID.value, options: LoadStorageDataOptions = {}) {
    if (!clusterID || !activeGroup.value) {
      clearTableBlockRows()
      resetTableBlockPagination()
      return
    }
    const blocks = [...activeTableBlocks.value]
    if (!blocks.length) return
    await runWithConcurrency(blocks, 1, (block) => loadTableBlock(block, { silent: options.silent || block.key !== activeTableBlockKey.value }, currentSeq, clusterID))
    if (currentSeq !== requestSeq || selectedClusterID.value !== clusterID) return
    const currentRows = activeTableBlockKey.value ? tableBlockRows.value[activeTableBlockKey.value] : undefined
    if (currentRows?.length) return
    const firstBlockWithRows = blocks.find((block) => (tableBlockRows.value[block.key] || []).length > 0)
    if (firstBlockWithRows) activeTableBlockKey.value = firstBlockWithRows.key
  }

  async function loadTableBlock(block: MonitoringTemplateBlock, _options: { silent?: boolean } = {}, currentSeq = requestSeq, clusterID = selectedClusterID.value) {
    if (!clusterID || !block.key || (block.display_type || block.type) !== 'table') return []
    tableBlockLoading.value = { ...tableBlockLoading.value, [block.key]: true }
    try {
      if (block.data_source === 'storage_quota') {
        const response = await getStorageQuotaSnapshots(clusterID)
        if (currentSeq !== requestSeq || selectedClusterID.value !== clusterID) return []
        const rows: StorageTableBlockRow[] = response.items.map((item) => ({
          key: `${item.filesystem}/${item.fileset}/${item.object_name}`,
          filesystem: item.filesystem,
          fileset: item.fileset,
          quota_scope: item.quota_scope ?? undefined,
          object_name: item.object_name,
          object_id: item.object_id,
          block_usage_bytes: item.block_usage_bytes ?? undefined,
          block_quota_bytes: item.block_quota_bytes ?? undefined,
          block_limit_bytes: item.block_limit_bytes ?? undefined,
          block_usage_ratio: item.block_usage_ratio ?? undefined,
          files_usage: item.files_usage ?? undefined,
          files_quota: item.files_quota ?? undefined,
          files_limit: item.files_limit ?? undefined,
          files_usage_ratio: item.files_usage_ratio ?? undefined,
        }))
        tableBlockRows.value = { ...tableBlockRows.value, [block.key]: rows }
        tableBlockRowClusterIDs.value = { ...tableBlockRowClusterIDs.value, [block.key]: clusterID }
        if (!tableBlockPages.value[block.key]) tableBlockPages.value = { ...tableBlockPages.value, [block.key]: 1 }
        return rows
      }
      let hasWarmingQuery = false
      const entries = await runWithConcurrency(Object.entries(block.queries || {}), 4, async ([key, queryConfig]) => {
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
      })
      if (currentSeq !== requestSeq || selectedClusterID.value !== clusterID) return []
      if (hasWarmingQuery) {
        window.setTimeout(() => {
          if (currentSeq === requestSeq && selectedClusterID.value === clusterID) {
            loadTableBlock(block, { silent: true }, currentSeq, clusterID)
          }
        }, 2000)
        return tableBlockRowClusterIDs.value[block.key] === clusterID ? tableBlockRows.value[block.key] || [] : []
      }
      const rows = buildTableBlockRows(block, Object.fromEntries(entries))
      // Empty is authoritative. Keeping the previous rows here silently showed
      // old storage state as current after the database/upstream stopped updating.
      tableBlockRows.value = { ...tableBlockRows.value, [block.key]: rows }
      tableBlockRowClusterIDs.value = { ...tableBlockRowClusterIDs.value, [block.key]: clusterID }
      if (!tableBlockPages.value[block.key]) tableBlockPages.value = { ...tableBlockPages.value, [block.key]: 1 }
      return rows
    } catch {
      if (selectedClusterID.value === clusterID) {
        if (tableBlockRows.value[block.key] === undefined) {
          tableBlockRows.value = { ...tableBlockRows.value, [block.key]: [] }
          tableBlockRowClusterIDs.value = { ...tableBlockRowClusterIDs.value, [block.key]: clusterID }
        }
        ElMessage.error(`加载${block.title || block.key}失败`)
      }
      return []
    } finally {
      if (selectedClusterID.value === clusterID) {
        tableBlockLoading.value = { ...tableBlockLoading.value, [block.key]: false }
      }
    }
  }

  function handleClusterChange() {
    if (selectedClusterID.value) storeNumber(storageClusterStorageKey, selectedClusterID.value)
    lastLoadedAt = 0
    clearTableBlockRows()
    resetTableBlockPagination()
    clearGPFSAttribution()
    loadStorageData()
  }

  async function loadGPFSAttributions(window?: TrendWindow) {
    if (!selectedClusterID.value || !gpfsAttributionEnabled.value) return
    const clusterID = selectedClusterID.value
    const range = trendRange.value
    const { start, end, step } = window || trendWindow(range)
    const metrics = [...activeGPFSAttributionMetrics.value]
    if (!metrics.length) return
    const entries = await runWithConcurrency(metrics, 2, async (metric) => {
      try {
        const response = await getGPFSIOAttribution({
          cluster_id: clusterID,
          metric,
          start,
          end,
          step,
          peak_limit: 8,
          top_nodes: 5,
        })
        if (response.status === 'error') ElMessage.error(response.message || 'GPFS 峰值归因失败')
        return [metric, response] as const
      } catch {
        if (selectedClusterID.value === clusterID) ElMessage.error('GPFS 峰值归因失败')
        return [metric, undefined] as const
      }
    })
    if (selectedClusterID.value !== clusterID || trendRange.value !== range) return
    gpfsAttributions.value = Object.fromEntries(entries.filter((entry) => entry[1])) as Partial<Record<GPFSIOAttributionParams['metric'], GPFSIOAttributionResponse>>
  }

  function annotationsForTrendCard(card: StorageTrendCard): GPFSIOAnnotation[] {
    const metric = gpfsMetricFromTrendKey(card.key)
    if (!metric) return []
    return gpfsAttributions.value[metric]?.peaks.flatMap((peak) => peak.annotations || []) || []
  }

  function clearGPFSAttribution() {
    gpfsAttributions.value = {}
  }

  function normalizeStorageGroups(groups: MonitoringPanelGroup[]): StorageTrendGroup[] {
    return groups
      .filter((group) => group.type === 'storage_panel')
      .map((group) => ({
        type: group.type,
        title: group.title,
        description: group.description,
        blocks: normalizeTemplateBlocks(group.blocks || []),
      }))
      .filter((group) => group.blocks.length)
  }

  function normalizeTemplateBlocks(blocks: MonitoringTemplateBlock[]) {
    return blocks
      .filter((block) => block.key && (block.type || block.display_type))
      .map((block) => ({
        ...block,
        type: block.type || block.display_type || '',
        display_type: block.display_type || block.type || '',
        row_key: Array.isArray(block.row_key) ? block.row_key.map(String) : [],
        queries: block.queries || {},
        page_size: Number.isFinite(Number(block.page_size)) && Number(block.page_size) > 0 ? Number(block.page_size) : undefined,
        page_sizes: Array.isArray(block.page_sizes) ? block.page_sizes.map((item) => Number(item)).filter((item) => Number.isFinite(item) && item > 0) : undefined,
        columns: (block.columns || [])
          .map((column) => ({
            ...column,
            key: String(column.key || ''),
            title: String(column.title || column.key || ''),
            fields: Array.isArray(column.fields) ? column.fields.map(String) : [],
            numerator: typeof column.numerator === 'string' ? column.numerator : undefined,
            denominator: typeof column.denominator === 'string' ? column.denominator : undefined,
            value_map: column.value_map && typeof column.value_map === 'object' ? column.value_map : undefined,
          }))
          .filter((column) => column.key),
      }))
  }

  function normalizeTrendExtraQueries(value: MonitoringTemplateBlock['extra_queries']) {
    return Array.isArray(value)
      ? value
          .map((item) => ({
            key: String(item?.key || ''),
            label: String(item?.label || item?.key || ''),
            query: String(item?.query || ''),
            unit: typeof item?.unit === 'string' ? item.unit : undefined,
            variableKey: typeof item?.variable_key === 'string' ? item.variable_key : undefined,
          }))
          .filter((item) => item.key && item.label && item.query)
      : []
  }

  async function loadExtraTrendSeries(
    definition: StorageTrendDefinition,
    points: StorageTrendCard['points'],
    range: { clusterID: number; start: string; end: string; step: string },
  ) {
    const baseSeries = [{ name: definition.series_label || trendLegend.value || definition.title, points }]
    const extraQueries = definition.extra_queries || []
    if (!extraQueries.length) return baseSeries
    const extraSeries = await Promise.all(
      extraQueries.map(async (item) => {
        try {
          const response = await queryMonitoringRange({
            cluster_id: range.clusterID,
            query: item.query,
            variable_key: item.variableKey,
            start: range.start,
            end: range.end,
            step: range.step,
            unit: item.unit || definition.unit,
            cache_enabled: definition.cache_enabled,
            cache_mode: definition.cache_mode,
            cache_ttl_seconds: definition.cache_ttl_seconds,
            stale_ttl_seconds: definition.stale_ttl_seconds,
          })
          return { name: item.label, points: response.series[0]?.points || [] }
        } catch {
          return { name: item.label, points: [] }
        }
      }),
    )
    return [...baseSeries, ...extraSeries]
  }

  function defaultTrendCards(status = 'normal', message = ''): StorageTrendCard[] {
    return activeTrendDefinitions.value.map((definition) => ({ ...definition, points: [], status, message }))
  }

  function resetTableBlockPagination() {
    tableBlockPages.value = {}
    tableBlockPageSizes.value = {}
    tableBlockSorts.value = {}
    tableBlockSearches.value = {}
  }

  function clearTableBlockRows() {
    tableBlockRows.value = {}
    tableBlockRowClusterIDs.value = {}
    tableBlockLoading.value = {}
  }

  function tableBlockPage(block: MonitoringTemplateBlock) {
    return tableBlockPages.value[block.key] || 1
  }

  function tableBlockTabLabel(block: MonitoringTemplateBlock) {
    return getTableBlockTabLabel(block, tableBlockRows.value, tableBlockLoading.value)
  }

  function tableBlockEmptyText(block: MonitoringTemplateBlock) {
    return getTableBlockEmptyText(block, tableBlockLoading.value)
  }

  function tableBlockPageSize(block: MonitoringTemplateBlock) {
    return tableBlockPageSizes.value[block.key] || normalizedTableBlockPageSize(block)
  }

  function tableBlockPageSizesOptions(block: MonitoringTemplateBlock) {
    return getTableBlockPageSizesOptions(block)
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
    return getPagedTableBlockRows(block, tableBlockRows.value, tableBlockSorts.value, tableBlockPage(block), tableBlockPageSize(block), tableBlockSearch(block))
  }

  function tableBlockVisibleRowCount(block: MonitoringTemplateBlock) {
    return getPagedTableBlockRows(block, tableBlockRows.value, tableBlockSorts.value, 1, Number.MAX_SAFE_INTEGER, tableBlockSearch(block)).length
  }

  function tableBlockSearchEnabled(block: MonitoringTemplateBlock | undefined) {
    return block?.key === 'gpfs_quota_usage' || block?.key === 'gpfs_pdisk_status'
  }

  function tableBlockSearch(block: MonitoringTemplateBlock | undefined) {
    return block?.key ? tableBlockSearches.value[block.key] || '' : ''
  }

  function setTableBlockSearch(block: MonitoringTemplateBlock, value: string) {
    tableBlockSearches.value = { ...tableBlockSearches.value, [block.key]: value }
    setTableBlockPage(block, 1)
  }

  watch(trendRange, (value) => {
    if (typeof window !== 'undefined') window.localStorage.setItem(storageTrendRangeStorageKey, value)
    clearGPFSAttribution()
  })

  watch(activeTableBlocks, (blocks) => {
    if (!blocks.length) {
      activeTableBlockKey.value = ''
      return
    }
    if (!blocks.some((block) => block.key === activeTableBlockKey.value)) {
      activeTableBlockKey.value = blocks[0].key
    }
  })

  watch(activeTableBlockKey, (key) => {
    const block = activeTableBlocks.value.find((item) => item.key === key)
    if (!block || !selectedClusterID.value || tableBlockRows.value[key] !== undefined || tableBlockLoading.value[key]) return
    loadTableBlock(block)
  })

  return {
    activateStorageMonitoringPage,
    activeGroup,
    activeTableBlock,
    activeTableBlockKey,
    activeTableBlocks,
    annotationsForTrendCard,
    clusters,
    clustersLoading,
    handleClusterChange,
    handleTableBlockSort,
    loadGPFSAttributions,
    loadClusters,
    loadStorageData,
    loadTableBlock,
    loading,
    pagedTableBlockRows,
    selectedCluster,
    selectedClusterID,
    setTableBlockPage,
    setTableBlockPageSize,
    setTableBlockSearch,
    storageStatus,
    tableBlockEmptyText,
    tableBlockLoading,
    tableBlockPage,
    tableBlockPageSize,
    tableBlockPageSizesOptions,
    tableBlockRows,
    tableBlockSearch,
    tableBlockSearchEnabled,
    tableBlockTabLabel,
    tableBlockVisibleRowCount,
    trendCards,
    trendLegend,
    trendRange,
    trendsLoading,
  }
}

function gpfsMetricFromTrendKey(key: string): GPFSIOAttributionParams['metric'] | undefined {
  const normalized = String(key || '').toLowerCase()
  if (normalized.includes('gpfs_read_bps')) return 'read_bps'
  if (normalized.includes('gpfs_write_bps')) return 'write_bps'
  if (normalized.includes('gpfs_read_iops')) return 'read_iops'
  if (normalized.includes('gpfs_write_iops')) return 'write_iops'
  return undefined
}

function sortStorageLineBlocks(blocks: MonitoringTemplateBlock[]) {
  const attributionOrder: Record<GPFSIOAttributionParams['metric'], number> = {
    read_bps: 0,
    write_bps: 1,
    read_iops: 2,
    write_iops: 3,
  }
  return blocks
    .map((block, index) => ({ block, index }))
    .sort((left, right) => {
      const leftMetric = gpfsMetricFromTrendKey(left.block.key)
      const rightMetric = gpfsMetricFromTrendKey(right.block.key)
      const leftOrder = leftMetric ? attributionOrder[leftMetric] : Number.POSITIVE_INFINITY
      const rightOrder = rightMetric ? attributionOrder[rightMetric] : Number.POSITIVE_INFINITY
      return leftOrder - rightOrder || left.index - right.index
    })
    .map((item) => item.block)
}
