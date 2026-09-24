import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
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
import { UI_FEATURES, useUiCapabilitiesStore } from '../../stores/uiCapabilities'

const monitoringModeStorageKey = 'ops.monitoring.mode'
const monitoringAutoRefreshStorageKey = 'ops.monitoring.auto_refresh_seconds'

export function useMonitoringPage() {
  const route = useRoute()
  const router = useRouter()
  const uiCapabilities = useUiCapabilitiesStore()
  const loginNodeGovernanceEnabled = computed(() => uiCapabilities.isFeatureEnabled(UI_FEATURES.loginNodeGovernance))
  const loading = ref(false)
  const storedMode = storedString(monitoringModeStorageKey, 'cluster')
  const requestedView = routeQueryString(route, 'view')
  const fallbackStoredMode = storedMode === 'governance' && !loginNodeGovernanceEnabled.value ? 'cluster' : storedMode
  const requestedMode = requestedView === 'login-node-governance' && loginNodeGovernanceEnabled.value
    ? 'governance'
    : requestedView === 'node'
      ? 'node'
      : fallbackStoredMode
  const monitorMode = ref<'cluster' | 'node' | 'governance'>(requestedMode === 'node' || requestedMode === 'governance' ? requestedMode : 'cluster')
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
    nodeLoadRatio,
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
    hardwareHealthStatus,
    nodeHardwareHealthSummary,
    nodeMetricPanels,
    hardwareHealthText,
    hardwareHealthType,
    summaryNodeMetricColumns,
  } = useMonitoringNodes({ selectedClusterID })
  const requestedNode = routeQueryString(route, 'node').trim()
  if (requestedNode) nodeKeyword.value = requestedNode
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
  } = useMonitoringTrends({ selectedClusterID, monitorMode })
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
    monitorMode,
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
      const [monitoringRes, detailRes] = await Promise.all([getClusterMonitoring(clusterID), getCluster(clusterID), loadNodes()])
      if (requestSeq !== monitoringRequestSeq || selectedClusterID.value !== clusterID) return
      monitoring.value = monitoringRes
      if (!nodeRoleCounts.value.length) nodeRoleCounts.value = detailRes.role_counts || []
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
    if (monitorMode.value === 'governance' && !loginNodeGovernanceEnabled.value) {
      monitorMode.value = 'cluster'
      return
    }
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
        const [monitoringRes, detailRes] = await Promise.all([getClusterMonitoring(clusterID), getCluster(clusterID)])
        if (selectedClusterID.value !== clusterID || monitorMode.value !== 'cluster') return
        monitoring.value = monitoringRes
        if (!nodeRoleCounts.value.length) nodeRoleCounts.value = detailRes.role_counts || []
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

  async function resolveLoginNodeGovernanceRoute() {
    const view = routeQueryString(route, 'view')
    if (view !== 'login-node-governance') {
      if (view !== 'node' && loginNodeGovernanceEnabled.value && storedMode === 'governance') monitorMode.value = 'governance'
      if (!loginNodeGovernanceEnabled.value && monitorMode.value === 'governance') monitorMode.value = 'cluster'
      return
    }
    if (loginNodeGovernanceEnabled.value) {
      monitorMode.value = 'governance'
      return
    }
    monitorMode.value = 'cluster'
    const query = { ...route.query }
    delete query.view
    await router.replace({ path: route.path, query })
  }

  watch(() => route.query.view, async () => {
    const previousMode = monitorMode.value
    try {
      await uiCapabilities.ensureLoaded()
    } catch {
      // Feature defaults remain disabled when the capability response is unavailable.
    }
    await resolveLoginNodeGovernanceRoute()
    if (previousMode === monitorMode.value) return
    if (monitorMode.value === 'governance') {
      invalidateMonitorRequests()
      monitoring.value = null
      clearNodes()
      clearTrendState()
      clearTableBlocks()
    } else if (selectedClusterID.value) {
      await loadMonitoring()
    }
  })

  watch(autoRefreshSeconds, (value) => {
    storeNumber(monitoringAutoRefreshStorageKey, value)
    resetAutoRefreshTimer()
  })

  function applyRouteCluster() {
    const queryClusterID = Number(routeQueryString(route, 'cluster_id'))
    if (!Number.isFinite(queryClusterID) || queryClusterID <= 0) return
    if (!clusters.value.some((cluster) => cluster.id === queryClusterID)) return
    selectedClusterID.value = queryClusterID
    persistSelectedCluster()
    applyDataSourceAutoRefresh()
  }

  onMounted(async () => {
    try {
      await uiCapabilities.ensureLoaded()
    } catch {
      // Feature defaults remain disabled when the capability response is unavailable.
    }
    await resolveLoginNodeGovernanceRoute()
    await loadClusters()
    applyRouteCluster()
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
    loginNodeGovernanceEnabled,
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
    nodeLoadRatio,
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
    hardwareHealthStatus,
    nodeHardwareHealthSummary,
    nodeMetricPanels,
    hardwareHealthText,
    hardwareHealthType,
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

function routeQueryString(route: ReturnType<typeof useRoute>, key: string) {
  const value = route.query[key]
  if (Array.isArray(value)) return value[0] || ''
  return value ? String(value) : ''
}
