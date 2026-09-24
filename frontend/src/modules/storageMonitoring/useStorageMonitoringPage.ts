import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { getClusters, type ClusterItem } from '../../api/assets'
import { filterVisibleOperationalClusters } from '../../utils/clusterVisibility'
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
import {
  detectStorageProviderKeys,
  filterStorageGroupsByProvider,
  getStorageProvider,
  readStoredProviderModeForCluster,
  readStoredResolvedProviderForCluster,
  storeProviderModeForCluster,
  storeProviderForCluster,
  type StorageProviderKey,
  type StorageProviderMode,
} from './providers'
import { createGPFSProviderUISchema, mergeGPFSProviderRuntime } from './gpfsSchema'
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
  panelGroups?: MonitoringPanelGroup[]
}
type StoragePanelSource = 'none' | 'schema' | 'template'

interface StorageMonitoringPageOptions {
  shouldLoadData?: () => boolean
}

export function useStorageMonitoringPage(options: StorageMonitoringPageOptions = {}) {
  const providerMode = ref<StorageProviderMode>('auto')
  const resolvedProvider = ref<StorageProviderKey>()
  const detectedProviderKeys = ref<StorageProviderKey[]>([])
  const providerDetectionLoading = ref(true)
  const providerDetectionClusterID = ref<number>()
  const shouldLoadData = options.shouldLoadData || (() => getStorageProvider(resolvedProvider.value)?.dataAvailable === true)
  const clustersLoading = ref(false)
  const loading = ref(false)
  const trendsLoading = ref(false)
  const selectedClusterID = ref<number>()
  const trendRange = ref(storedString(storageTrendRangeStorageKey, '1h'))
  const clusters = ref<ClusterItem[]>([])
  const storageGroups = ref<StorageTrendGroup[]>([])
  const storagePanelSource = ref<StoragePanelSource>('none')
  const templateLoading = ref(false)
  const templateLoaded = ref(false)
  const templateLoadError = ref(false)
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
  let storageDataPromiseRequestSeq: number | undefined
  let providerDetectionSeq = 0

  const selectedCluster = computed(() => clusters.value.find((item) => item.id === selectedClusterID.value))
  const activeGroup = computed(() => storageGroups.value[0])
  const activeLineBlocks = computed(() => sortStorageLineBlocks((activeGroup.value?.blocks || []).filter((block) => (block.display_type || block.type) === 'line_chart')))
  const activeTableBlocks = computed(() => (activeGroup.value?.blocks || []).filter((block) => (block.display_type || block.type) === 'table'))
  const activeTableBlock = computed(() => activeTableBlocks.value.find((block) => block.key === activeTableBlockKey.value) || activeTableBlocks.value[0])
  const activeTrendDefinitions = computed<StorageTrendDefinition[]>(() =>
    activeLineBlocks.value
      .filter((block) => block.key)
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
  const dataAvailable = computed(() =>
    trendCards.value.some((card) => card.points.length > 0) || Object.values(tableBlockRows.value).some((rows) => rows.length > 0),
  )
  const storageStatus = computed(() => {
    if (!selectedClusterID.value) return { text: '未选择', type: 'info' as const }
    if (storagePanelSource.value === 'none') return { text: '未接入', type: 'info' as const }
    if (templateLoading.value && !templateLoaded.value) return { text: '加载中', type: 'warning' as const }
    if (templateLoadError.value) return { text: '配置加载失败', type: 'warning' as const }
    if (storagePanelSource.value === 'schema' && templateLoaded.value) return { text: '未接入', type: 'info' as const }
    if (!dataAvailable.value) return { text: '暂无监控数据', type: 'info' as const }
    const hasError = trendCards.value.some((item) => item.status === 'error') || Object.values(tableBlockLoading.value).some(Boolean)
    return hasError ? { text: '查询中', type: 'warning' as const } : { text: '已启用', type: 'success' as const }
  })

  async function loadClusters() {
    if (clustersPromise) return clustersPromise
    clustersLoading.value = true
    clustersPromise = (async () => {
      try {
        const response = await getClusters({ page: 1, page_size: pageSize })
        clusters.value = filterVisibleOperationalClusters(response.items)
        if (!selectedClusterID.value && clusters.value.length) {
          const storedClusterID = storedNumber(storageClusterStorageKey)
          selectedClusterID.value = clusters.value.find((item) => item.id === storedClusterID)?.id || clusters.value[0].id
          storeNumber(storageClusterStorageKey, selectedClusterID.value)
        }
        if (selectedClusterID.value) {
          await resolveProviderModeForCluster(selectedClusterID.value)
        }
      } catch {
        ElMessage.error('加载集群失败')
      } finally {
        clustersLoading.value = false
        if (!selectedClusterID.value) providerDetectionLoading.value = false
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
    if (providerDetectionClusterID.value !== selectedClusterID.value) {
      if (!providerDetectionLoading.value) void resolveProviderModeForCluster(selectedClusterID.value)
      return
    }
    if (!shouldLoadData()) return
    if (!lastLoadedAt || !activeGroup.value) {
      void loadStorageData()
      return
    }
    if (Date.now() - lastLoadedAt > storageDataFreshMs) {
      void loadStorageData({ silent: true })
    }
  }

  async function loadStorageData(rawOptions?: LoadStorageDataOptions) {
    if (!shouldLoadData()) return
    if (storageDataPromise && storageDataPromiseRequestSeq === requestSeq) return storageDataPromise
    const options = typeof rawOptions === 'object' && rawOptions ? rawOptions : {}
    const loadPromise = doLoadStorageData(options)
    const requestSeqAtStart = requestSeq
    let trackedPromise: Promise<void>
    trackedPromise = loadPromise.finally(() => {
      if (storageDataPromise === trackedPromise) {
        storageDataPromise = undefined
        storageDataPromiseRequestSeq = undefined
      }
    })
    storageDataPromise = trackedPromise
    storageDataPromiseRequestSeq = requestSeqAtStart
    return trackedPromise
  }

  function invalidateStorageData() {
    requestSeq += 1
    lastLoadedAt = 0
    loading.value = false
    trendsLoading.value = false
    storageGroups.value = []
    storagePanelSource.value = 'none'
    templateLoading.value = false
    templateLoaded.value = false
    templateLoadError.value = false
    trendCards.value = []
    clearGPFSAttribution()
    clearTableBlockRows()
    resetTableBlockPagination()
  }

  function initializeGPFSProviderUISchema(templateIsLoading = false) {
    storageGroups.value = [createGPFSProviderUISchema()]
    storagePanelSource.value = 'schema'
    templateLoading.value = templateIsLoading
    templateLoaded.value = false
    templateLoadError.value = false
    trendsLoading.value = templateIsLoading
    trendCards.value = defaultTrendCards(templateIsLoading ? 'loading' : 'no_data', templateIsLoading ? '' : '暂无监控数据')
    clearGPFSAttribution()
    clearTableBlockRows()
    resetTableBlockPagination()
  }

  async function doLoadStorageData(options: LoadStorageDataOptions = {}) {
    if (!selectedClusterID.value) {
      requestSeq += 1
      lastLoadedAt = 0
      storageGroups.value = []
      storagePanelSource.value = 'none'
      templateLoading.value = false
      templateLoaded.value = false
      templateLoadError.value = false
      trendCards.value = []
      clearTableBlockRows()
      resetTableBlockPagination()
      return
    }
    const currentSeq = ++requestSeq
    const clusterID = selectedClusterID.value
    if (!options.silent) loading.value = true
    if (!options.silent) {
      templateLoading.value = true
      templateLoaded.value = false
      templateLoadError.value = false
    }
    try {
      const response = options.panelGroups ? { groups: options.panelGroups } : await getMonitoringPanelGroups(clusterID)
      if (currentSeq !== requestSeq || selectedClusterID.value !== clusterID || !shouldLoadData()) return
      const normalizedGroups = normalizeStorageGroups(filterStorageGroupsByProvider(response.groups || [], resolvedProvider.value))
      if (resolvedProvider.value === 'gpfs') {
        if (normalizedGroups.length) {
          storageGroups.value = normalizeStorageGroups([mergeGPFSProviderRuntime(normalizedGroups)])
          storagePanelSource.value = 'template'
        } else {
          storageGroups.value = [createGPFSProviderUISchema()]
          storagePanelSource.value = 'schema'
        }
      } else if (normalizedGroups.length) {
        storageGroups.value = normalizedGroups
        storagePanelSource.value = 'template'
      } else {
        storageGroups.value = []
        storagePanelSource.value = 'none'
      }
      templateLoading.value = false
      templateLoaded.value = true
      templateLoadError.value = false
      clearGPFSAttribution()
      if (!options.silent || !trendCards.value.length) trendCards.value = defaultTrendCards('loading')
      await Promise.all([
        loadTrends(currentSeq, clusterID, { silent: options.silent }),
        loadTableBlocks(currentSeq, clusterID, { silent: options.silent }),
      ])
      if (currentSeq === requestSeq && selectedClusterID.value === clusterID && shouldLoadData()) lastLoadedAt = Date.now()
    } catch {
      if (currentSeq === requestSeq && selectedClusterID.value === clusterID && shouldLoadData()) {
        templateLoading.value = false
        templateLoaded.value = false
        templateLoadError.value = true
        if (resolvedProvider.value === 'gpfs') {
          storageGroups.value = [createGPFSProviderUISchema()]
          storagePanelSource.value = 'schema'
          trendCards.value = defaultTrendCards('no_data', '暂无监控数据')
          trendsLoading.value = false
          clearTableBlockRows()
          resetTableBlockPagination()
        }
        if (!options.silent) ElMessage.error('加载存储监控配置失败')
      }
    } finally {
      if (currentSeq === requestSeq) templateLoading.value = false
      if (currentSeq === requestSeq && !options.silent) loading.value = false
    }
  }

  async function resolveProviderModeForCluster(clusterID: number) {
    const mode = readStoredProviderModeForCluster(clusterID) || 'auto'
    providerMode.value = mode
    if (mode === 'auto') {
      await resolveAutoProvider(clusterID)
      return
    }
    resolveManualProvider(clusterID, mode)
  }

  async function resolveAutoProvider(clusterID: number) {
    const detectionSeq = ++providerDetectionSeq
    providerDetectionLoading.value = true
    providerDetectionClusterID.value = undefined
    resolvedProvider.value = undefined
    detectedProviderKeys.value = []
    invalidateStorageData()
    try {
      const response = await getMonitoringPanelGroups(clusterID)
      if (detectionSeq !== providerDetectionSeq || selectedClusterID.value !== clusterID || providerMode.value !== 'auto') return
      const providerKeys = detectStorageProviderKeys(response.groups || [])
      detectedProviderKeys.value = providerKeys
      providerDetectionClusterID.value = clusterID
      resolvedProvider.value = selectProviderForCluster(clusterID, providerKeys)
      if (providerKeys.length > 1 && resolvedProvider.value) {
        storeProviderForCluster(clusterID, resolvedProvider.value)
      }
      providerDetectionLoading.value = false
      if (resolvedProvider.value === 'gpfs') initializeGPFSProviderUISchema(true)
      if (getStorageProvider(resolvedProvider.value)?.dataAvailable) {
        await loadStorageData({ panelGroups: response.groups || [] })
      }
    } catch {
      if (detectionSeq === providerDetectionSeq && selectedClusterID.value === clusterID && providerMode.value === 'auto') {
        providerDetectionClusterID.value = clusterID
        detectedProviderKeys.value = []
        resolvedProvider.value = undefined
        invalidateStorageData()
      }
    } finally {
      if (detectionSeq === providerDetectionSeq) providerDetectionLoading.value = false
    }
  }

  function selectProviderForCluster(clusterID: number, providerKeys: StorageProviderKey[]) {
    if (!providerKeys.length) return undefined
    if (providerKeys.length > 1) {
      const storedProvider = readStoredResolvedProviderForCluster(clusterID)
      if (storedProvider && providerKeys.includes(storedProvider)) return storedProvider
    }
    return providerKeys[0]
  }

  function resolveManualProvider(clusterID: number, provider: StorageProviderKey) {
    providerDetectionSeq += 1
    providerDetectionLoading.value = false
    providerDetectionClusterID.value = clusterID
    detectedProviderKeys.value = []
    resolvedProvider.value = provider
    invalidateStorageData()
    if (provider === 'gpfs') initializeGPFSProviderUISchema(true)
    if (getStorageProvider(provider)?.dataAvailable) {
      void loadStorageData()
    }
  }

  function handleProviderModeChange(mode: StorageProviderMode) {
    if (providerMode.value === mode && (!selectedClusterID.value || providerDetectionClusterID.value === selectedClusterID.value)) return
    providerMode.value = mode
    if (selectedClusterID.value) {
      storeProviderModeForCluster(selectedClusterID.value, mode)
      if (mode !== 'auto') storeProviderForCluster(selectedClusterID.value, mode)
    }
    if (!selectedClusterID.value) {
      providerDetectionClusterID.value = undefined
      resolvedProvider.value = mode === 'auto' ? undefined : mode
      if (mode !== 'auto') {
        providerDetectionSeq += 1
        providerDetectionLoading.value = false
        detectedProviderKeys.value = []
        invalidateStorageData()
        if (mode === 'gpfs') initializeGPFSProviderUISchema(false)
      }
      return
    }
    if (mode === 'auto') {
      void resolveAutoProvider(selectedClusterID.value)
    } else {
      resolveManualProvider(selectedClusterID.value, mode)
    }
  }

  async function loadTrends(currentSeq = requestSeq, clusterID = selectedClusterID.value, options: LoadStorageDataOptions = {}) {
    if (!shouldLoadData() || !clusterID || !activeGroup.value) {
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
          if (!definition.query && !definition.variableKey) {
            return { ...definition, points: [], status: 'no_data', message: '暂无监控数据' }
          }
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
      if (currentSeq !== requestSeq || selectedClusterID.value !== clusterID || trendRange.value !== range || !shouldLoadData()) return
      trendCards.value = results
      if (gpfsAttributionEnabled.value) loadGPFSAttributions({ start, end, step })
    } finally {
      if (currentSeq === requestSeq && shouldLoadData() && !options.silent) trendsLoading.value = false
    }
  }

  async function loadTableBlocks(currentSeq = requestSeq, clusterID = selectedClusterID.value, options: LoadStorageDataOptions = {}) {
    if (!shouldLoadData() || !clusterID || !activeGroup.value) {
      clearTableBlockRows()
      resetTableBlockPagination()
      return
    }
    const blocks = [...activeTableBlocks.value]
    if (!blocks.length) return
    await runWithConcurrency(blocks, 1, (block) => loadTableBlock(block, { silent: options.silent || block.key !== activeTableBlockKey.value }, currentSeq, clusterID))
    if (currentSeq !== requestSeq || selectedClusterID.value !== clusterID || !shouldLoadData()) return
    const currentRows = activeTableBlockKey.value ? tableBlockRows.value[activeTableBlockKey.value] : undefined
    if (currentRows?.length) return
    const firstBlockWithRows = blocks.find((block) => (tableBlockRows.value[block.key] || []).length > 0)
    if (firstBlockWithRows) activeTableBlockKey.value = firstBlockWithRows.key
  }

  async function loadTableBlock(block: MonitoringTemplateBlock, _options: { silent?: boolean } = {}, currentSeq = requestSeq, clusterID = selectedClusterID.value) {
    if (!shouldLoadData() || !clusterID || !block.key || (block.display_type || block.type) !== 'table') return []
    tableBlockLoading.value = { ...tableBlockLoading.value, [block.key]: true }
    try {
      if (block.data_source === 'storage_quota') {
        const response = await getStorageQuotaSnapshots(clusterID)
        if (currentSeq !== requestSeq || selectedClusterID.value !== clusterID || !shouldLoadData()) return []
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
      if (currentSeq !== requestSeq || selectedClusterID.value !== clusterID || !shouldLoadData()) return []
      if (hasWarmingQuery) {
        window.setTimeout(() => {
          if (currentSeq === requestSeq && selectedClusterID.value === clusterID && shouldLoadData()) {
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
      if (currentSeq === requestSeq && selectedClusterID.value === clusterID && shouldLoadData()) {
        if (tableBlockRows.value[block.key] === undefined) {
          tableBlockRows.value = { ...tableBlockRows.value, [block.key]: [] }
          tableBlockRowClusterIDs.value = { ...tableBlockRowClusterIDs.value, [block.key]: clusterID }
        }
        ElMessage.error(`加载${block.title || block.key}失败`)
      }
      return []
    } finally {
      if (currentSeq === requestSeq && selectedClusterID.value === clusterID && shouldLoadData()) {
        tableBlockLoading.value = { ...tableBlockLoading.value, [block.key]: false }
      }
    }
  }

  function handleClusterChange() {
    if (selectedClusterID.value) storeNumber(storageClusterStorageKey, selectedClusterID.value)
    if (selectedClusterID.value) void resolveProviderModeForCluster(selectedClusterID.value)
  }

  async function loadGPFSAttributions(window?: TrendWindow) {
    if (!shouldLoadData() || !selectedClusterID.value || !gpfsAttributionEnabled.value) return
    const attributionRequestSeq = requestSeq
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
        if (response.status === 'error' && attributionRequestSeq === requestSeq && shouldLoadData()) ElMessage.error(response.message || 'GPFS 峰值归因失败')
        return [metric, response] as const
      } catch {
        if (attributionRequestSeq === requestSeq && selectedClusterID.value === clusterID && shouldLoadData()) ElMessage.error('GPFS 峰值归因失败')
        return [metric, undefined] as const
      }
    })
    if (attributionRequestSeq !== requestSeq || !shouldLoadData() || selectedClusterID.value !== clusterID || trendRange.value !== range) return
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
    if (!shouldLoadData() || !block || !selectedClusterID.value || tableBlockRows.value[key] !== undefined || tableBlockLoading.value[key]) return
    loadTableBlock(block)
  })

  return {
    activateStorageMonitoringPage,
    activeGroup,
    activeTableBlock,
    activeTableBlockKey,
    activeTableBlocks,
    annotationsForTrendCard,
    dataAvailable,
    providerMode,
    resolvedProvider,
    clusters,
    clustersLoading,
    detectedProviderKeys,
    handleClusterChange,
    handleProviderModeChange,
    invalidateStorageData,
    handleTableBlockSort,
    loadGPFSAttributions,
    loadClusters,
    loadStorageData,
    loadTableBlock,
    loading,
    pagedTableBlockRows,
    providerDetectionLoading,
    selectedCluster,
    selectedClusterID,
    setTableBlockPage,
    setTableBlockPageSize,
    setTableBlockSearch,
    storageStatus,
    storagePanelSource,
    templateLoadError,
    templateLoaded,
    templateLoading,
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
