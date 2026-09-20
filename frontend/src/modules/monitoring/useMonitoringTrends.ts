import { computed, ref, watch, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import { queryMonitoringRange, type MonitoringRangePoint } from '../../api/monitoring'
import { getMonitoringPanelGroups } from '../../api/metricTemplates'
import {
  readStoredString as storedString,
  writeStoredString as storeString,
} from '../../composables/usePersistedState'
import {
  normalizeTrendGroups,
  shortTrendMessage,
  trendDefinitionsFromBlocks,
  trendWindow,
  type TrendDefinition,
  type TrendGroup,
} from './data'

const monitoringTrendGroupStorageKey = 'ops.monitoring.trend_group'
const monitoringTrendRangeStorageKey = 'ops.monitoring.trend_range'

interface UseMonitoringTrendsOptions {
  selectedClusterID: Ref<number | undefined>
  monitorMode: Ref<'cluster' | 'node' | 'governance'>
}

interface TrendCard extends TrendDefinition {
  points: MonitoringRangePoint[]
  status: string
  message: string
}

export function useMonitoringTrends(options: UseMonitoringTrendsOptions) {
  const trendsLoading = ref(false)
  const trendRange = ref(storedString(monitoringTrendRangeStorageKey, '1h'))
  const activeTrendGroup = ref(storedString(monitoringTrendGroupStorageKey, ''))
  const trendGroups = ref<TrendGroup[]>([])
  let trendGroupsRequestSeq = 0
  let trendsRequestSeq = 0

  const activeLineBlocks = computed(() =>
    (trendGroups.value.find((group) => group.type === activeTrendGroup.value)?.blocks || []).filter((block) => (block.display_type || block.type) === 'line_chart'),
  )
  const activeTrendDefinitions = computed<TrendDefinition[]>(() =>
    trendDefinitionsFromBlocks(activeLineBlocks.value),
  )

  const trendCards = ref<TrendCard[]>(defaultTrendCards())
  const activeTableBlocks = computed(() =>
    (trendGroups.value.find((group) => group.type === activeTrendGroup.value)?.blocks || []).filter((block) => (block.display_type || block.type) === 'table'),
  )

  async function loadTrendGroups() {
    if (!options.selectedClusterID.value) {
      trendGroupsRequestSeq += 1
      trendGroups.value = []
      activeTrendGroup.value = ''
      return
    }
    const requestSeq = ++trendGroupsRequestSeq
    const clusterID = options.selectedClusterID.value
    try {
      const response = await getMonitoringPanelGroups(clusterID)
      if (requestSeq !== trendGroupsRequestSeq || options.selectedClusterID.value !== clusterID) return
      const groups = normalizeTrendGroups(response.groups || [])
      trendGroups.value = groups
      if (!trendGroups.value.some((group) => group.type === activeTrendGroup.value)) {
        activeTrendGroup.value = trendGroups.value[0]?.type || ''
      }
    } catch {
      if (requestSeq === trendGroupsRequestSeq) {
        trendGroups.value = []
        activeTrendGroup.value = ''
      }
    }
  }

  async function loadTrendCards(loadOptions: { silent?: boolean } = {}) {
    if (!options.selectedClusterID.value || options.monitorMode.value !== 'cluster') {
      trendsRequestSeq += 1
      trendCards.value = options.selectedClusterID.value ? [] : defaultTrendCards()
      trendsLoading.value = false
      return
    }
    const requestSeq = ++trendsRequestSeq
    const clusterID = options.selectedClusterID.value
    const group = activeTrendGroup.value
    const range = trendRange.value
    if (!loadOptions.silent) trendsLoading.value = true
    const { start, end, step } = trendWindow(range)
    const definitions = [...activeTrendDefinitions.value]
    if (!loadOptions.silent) {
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
              status: response.status,
              message: shortTrendMessage(response.message),
            }
          } catch {
            return {
              ...definition,
              points: [],
              status: 'error',
              message: '趋势查询失败',
            }
          }
        }),
      )
      if (!isCurrentTrendRequest(requestSeq, clusterID, group, range)) return
      trendCards.value = results
    } catch {
      if (isCurrentTrendRequest(requestSeq, clusterID, group, range)) {
        ElMessage.error('加载趋势数据失败')
        trendCards.value = defaultTrendCards('error', '查询失败')
      }
    } finally {
      if (requestSeq === trendsRequestSeq && !loadOptions.silent) trendsLoading.value = false
    }
  }

  function clearTrendState() {
    trendGroups.value = []
    activeTrendGroup.value = ''
    trendCards.value = defaultTrendCards()
  }

  function clearTrendCards() {
    trendCards.value = []
    trendsLoading.value = false
  }

  function invalidateTrendRequests() {
    trendGroupsRequestSeq += 1
    trendsRequestSeq += 1
  }

  function defaultTrendCards(status = 'normal', message = ''): TrendCard[] {
    return activeTrendDefinitions.value.map((definition) => ({ ...definition, points: [], status, message }))
  }

  function isCurrentTrendRequest(requestSeq: number, clusterID: number, group: string, range: string) {
    return requestSeq === trendsRequestSeq
      && options.selectedClusterID.value === clusterID
      && options.monitorMode.value === 'cluster'
      && activeTrendGroup.value === group
      && trendRange.value === range
  }

  watch(trendRange, (value) => storeString(monitoringTrendRangeStorageKey, value))
  watch(activeTrendGroup, (value) => storeString(monitoringTrendGroupStorageKey, value))

  return {
    activeTableBlocks,
    activeTrendGroup,
    clearTrendCards,
    clearTrendState,
    invalidateTrendRequests,
    loadTrendCards,
    loadTrendGroups,
    trendCards,
    trendGroups,
    trendRange,
    trendsLoading,
  }
}
