import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  getCluster,
  getClusterMonitoring,
  type ClusterMonitoringSummary,
} from '../../api/assets'
import {
  readStoredNonNegativeNumber as storedNonNegativeNumber,
  readStoredString as storedString,
  writeStoredNumber as storeNumber,
  writeStoredString as storeString,
} from '../../composables/usePersistedState'
import {
  formatMetricValue,
  formatTableCell,
  formatTime,
  statusCellType,
  tableCellValue,
} from './display'
import { useMonitoringClusterContext } from './useMonitoringClusterContext'
import { useMonitoringNodes } from './useMonitoringNodes'
import { useMonitoringTableBlocks } from './useMonitoringTableBlocks'
import { useMonitoringTrends } from './useMonitoringTrends'
import { monitoringIssueNodes, monitoringLevel as resolveMonitoringLevel } from './summary'
import { safeMetricMessage } from '../../utils/displayErrors'

const monitoringModeStorageKey = 'ops.monitoring.mode'
const monitoringAutoRefreshStorageKey = 'ops.monitoring.auto_refresh_seconds'

export function useMonitoringPage() {
  const route = useRoute()
  const loading = ref(false)
  const storedMode = storedString(monitoringModeStorageKey, 'cluster')
  const requestedMode = route.query.view === 'login-node-governance' ? 'governance' : storedMode
  const monitorMode = ref<'cluster' | 'node' | 'governance'>(requestedMode === 'node' || requestedMode === 'governance' ? requestedMode : 'cluster')
  const monitoringDataMode = computed<'cluster' | 'node'>(() => monitorMode.value === 'cluster' ? 'cluster' : 'node')
  const autoRefreshSeconds = ref(storedNonNegativeNumber(monitoringAutoRefreshStorageKey) ?? 0)
  const monitoring = ref<ClusterMonitoringSummary | null>(null)
  let autoRefreshTimer: ReturnType<typeof setInterval> | undefined
  let autoRefreshing = false
  let monitoringRequestSeq = 0

  const {
    applyDataSourceAutoRefresh,
    clusters,
    clustersLoading,
    loadClusters,
    persistSelectedCluster,
    selectedCluster,
    selectedClusterID,
  } = useMonitoringClusterContext({ autoRefreshSeconds })
  const {
    activeNodeRole,
    clearNodes,
    detailNodeMetricGroups,
    formatNodeStatus,
    formatNodeTableMetric,
    invalidateNodeRequests,
    loadNodes,
    nodeKeyword,
    nodePage,
    nodePageSize,
    nodeRoleCounts,
    nodeRoleTabs,
    nodeRunningJobCount,
    nodeRunningJobs,
    nodeSlurmState,
    nodeSortBy,
    nodeSortOrder,
    nodeStatus,
    nodeStatusType,
    nodeMetricStateClass,
    nodeTableMetricTooltip,
    nodeTotal,
    nodes,
    nodesLoading,
    openNodeJobs,
    reloadNodes,
    resetNodeFilters,
    selectNodeRole,
    slurmHealthType,
    slurmIssueLabel,
    slurmIssueTooltip,
    summaryNodeMetricColumns,
  } = useMonitoringNodes({ selectedClusterID })
  const {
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
  } = useMonitoringTrends({ selectedClusterID, monitorMode: monitoringDataMode })
  const trendLegend = computed(() => selectedCluster.value?.name || '集群')
  const {
    clearTableBlocks,
    handleTableBlockSort,
    loadTableBlock,
    loadTableBlocks,
    pagedTableBlockRows,
    setTableBlockPage,
    setTableBlockPageSize,
    tableBlockLoading,
    tableBlockPage,
    tableBlockPageSize,
    tableBlockPageSizesOptions,
    tableBlockRows,
  } = useMonitoringTableBlocks({
    selectedClusterID,
    monitorMode: monitoringDataMode,
    activeTrendGroup,
    activeTableBlocks,
  })

  const monitorNodes = computed(() => monitoringIssueNodes(monitoring.value))
  const monitoringLevel = computed(() => resolveMonitoringLevel(monitoring.value))

  async function loadMonitoring(options: { silent?: boolean } = {}) {
    if (!selectedClusterID.value) {
      invalidateMonitorRequests()
      monitoring.value = null
      clearNodes()
      clearTrendState()
      clearTableBlocks()
      return
    }
    if (monitorMode.value === 'governance') {
      invalidateMonitorRequests()
      monitoring.value = null
      clearNodes()
      clearTrendState()
      clearTableBlocks()
      return
    }
    const requestSeq = ++monitoringRequestSeq
    const clusterID = selectedClusterID.value
    if (!options.silent) loading.value = true
    try {
      const [monitoringResult, detailResult] = await Promise.allSettled([
        getClusterMonitoring(clusterID),
        getCluster(clusterID),
        loadNodes(),
      ])
      if (requestSeq !== monitoringRequestSeq || selectedClusterID.value !== clusterID) return
      const monitoringEntry = monitoringResult
      const detailEntry = detailResult
      if (monitoringEntry.status === 'fulfilled') {
        monitoring.value = monitoringEntry.value
      } else {
        monitoring.value = unavailableMonitoringSummary(clusterID)
        ElMessage.warning('监控数据暂不可用，页面仍可查看资产信息')
      }
      if (detailEntry.status === 'fulfilled' && !nodeRoleCounts.value.length) {
        nodeRoleCounts.value = detailEntry.value.role_counts || []
      }
      await loadTrendGroups()
      await loadTrends()
    } catch (error) {
      if (requestSeq === monitoringRequestSeq) ElMessage.error('加载监控数据失败')
    } finally {
      if (requestSeq === monitoringRequestSeq && !options.silent) loading.value = false
    }
  }

  async function loadTrends(options: { silent?: boolean } = {}) {
    if (!selectedClusterID.value) {
      invalidateTrendRequests()
      clearTrendState()
      clearTableBlocks()
      return
    }
    if (monitorMode.value !== 'cluster') {
      invalidateTrendRequests()
      clearTrendCards()
      clearTableBlocks()
      return
    }
    loadTableBlocks({ silent: options.silent })
    await loadTrendCards(options)
  }

  function handleClusterChange() {
    resetNodeFilters()
    persistSelectedCluster()
    applyDataSourceAutoRefresh()
    loadMonitoring()
    resetAutoRefreshTimer()
  }

  function handleMonitorModeChange() {
    storeString(monitoringModeStorageKey, monitorMode.value)
    if (monitorMode.value !== 'governance' && !selectedClusterID.value && clusters.value.length) {
      selectedClusterID.value = clusters.value[0].id
      persistSelectedCluster()
      applyDataSourceAutoRefresh()
      loadMonitoring()
      resetAutoRefreshTimer()
      return
    }
    if (monitorMode.value === 'cluster') {
      loadTrends()
    } else if (monitorMode.value === 'governance') {
      invalidateMonitorRequests()
      monitoring.value = null
      clearNodes()
      clearTrendState()
      clearTableBlocks()
    }
    resetAutoRefreshTimer()
  }

  function invalidateMonitorRequests() {
    monitoringRequestSeq += 1
    invalidateNodeRequests()
    invalidateTrendRequests()
  }

  async function refreshCurrentMonitorView() {
    if (!selectedClusterID.value || autoRefreshing) return
    if (monitorMode.value === 'governance') return
    autoRefreshing = true
    const clusterID = selectedClusterID.value
    try {
      if (monitorMode.value === 'cluster') {
        const [monitoringResult, detailResult] = await Promise.allSettled([
          getClusterMonitoring(clusterID),
          getCluster(clusterID),
        ])
        if (selectedClusterID.value !== clusterID || monitorMode.value !== 'cluster') return
        if (monitoringResult.status === 'fulfilled') {
          monitoring.value = monitoringResult.value
        } else {
          monitoring.value = unavailableMonitoringSummary(clusterID)
        }
        if (detailResult.status === 'fulfilled' && !nodeRoleCounts.value.length) {
          nodeRoleCounts.value = detailResult.value.role_counts || []
        }
        await loadTrends({ silent: true })
        return
      }
      if (selectedClusterID.value !== clusterID || monitorMode.value !== 'node') return
      const detailRes = await getCluster(clusterID)
      if (selectedClusterID.value !== clusterID || monitorMode.value !== 'node') return
      nodeRoleCounts.value = detailRes.role_counts || []
      await loadNodes({ silent: true })
    } finally {
      autoRefreshing = false
    }
  }

  function resetAutoRefreshTimer() {
    if (autoRefreshTimer) {
      clearInterval(autoRefreshTimer)
      autoRefreshTimer = undefined
    }
    if (!autoRefreshSeconds.value || autoRefreshSeconds.value < 1) return
    autoRefreshTimer = setInterval(refreshCurrentMonitorView, autoRefreshSeconds.value * 1000)
  }

  watch(autoRefreshSeconds, (value) => {
    storeNumber(monitoringAutoRefreshStorageKey, value)
    resetAutoRefreshTimer()
  })

  onMounted(async () => {
    await loadClusters()
    if (selectedClusterID.value) await loadMonitoring()
    resetAutoRefreshTimer()
  })

  onUnmounted(() => {
    if (autoRefreshTimer) clearInterval(autoRefreshTimer)
  })

  return {
    activeNodeRole,
    activeTableBlocks,
    activeTrendGroup,
    autoRefreshSeconds,
    clusters,
    clustersLoading,
    detailNodeMetricGroups,
    formatMetricValue,
    formatNodeStatus,
    formatNodeTableMetric,
    formatTableCell,
    formatTime,
    handleClusterChange,
    handleMonitorModeChange,
    handleTableBlockSort,
    loadMonitoring,
    loadNodes,
    loadTableBlock,
    loadTrends,
    loading,
    monitorMode,
    monitorNodes,
    monitoring,
    monitoringLevel,
    nodeKeyword,
    nodePage,
    nodePageSize,
    nodeRoleTabs,
    nodeRunningJobCount,
    nodeRunningJobs,
    nodeSlurmState,
    nodeSortBy,
    nodeSortOrder,
    nodeStatus,
    nodeStatusType,
    nodeMetricStateClass,
    nodeTableMetricTooltip,
    nodeTotal,
    nodes,
    nodesLoading,
    openNodeJobs,
    pagedTableBlockRows,
    reloadNodes,
    safeMetricMessage,
    selectedCluster,
    selectedClusterID,
    selectNodeRole,
    slurmHealthType,
    slurmIssueLabel,
    slurmIssueTooltip,
    setTableBlockPage,
    setTableBlockPageSize,
    statusCellType,
    summaryNodeMetricColumns,
    tableBlockLoading,
    tableBlockPage,
    tableBlockPageSize,
    tableBlockPageSizesOptions,
    tableBlockRows,
    tableCellValue,
    trendCards,
    trendGroups,
    trendLegend,
    trendRange,
    trendsLoading,
  }
}

function unavailableMonitoringSummary(clusterID: number): ClusterMonitoringSummary {
  return {
    cluster_id: clusterID,
    source: 'unavailable',
    status_counts: [],
    offline_nodes: [],
    stale_nodes: [],
    unknown_nodes: [],
    old_observed_nodes: [],
    metric_alerts: [],
  }
}
