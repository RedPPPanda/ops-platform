import { computed, ref, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import { useRouter } from 'vue-router'
import {
  getClusterNodeTableMetrics,
  getClusterNodes,
  type ClusterRoleCount,
  type NodeItem,
  type NodeTableMetricColumn,
  type NodeTableMetricRow,
} from '../../api/assets'
import {
  formatNodeStatus,
  formatNodeTableMetricValue,
  groupNodeMetricColumns,
  isNodeOnlineMetricColumn,
  nodeRunningJobCountFromMetric,
  nodeStatusType,
  nodeTableMetricTooltipValue,
  orderedNodeMetricColumns,
  parseNodeRunningJobs,
  slurmStateHealth,
  slurmStateIssueLabel,
  slurmStateTooltip,
  summaryNodeMetricKeys,
  type NodeRunningJob,
} from './display'

interface UseMonitoringNodesOptions {
  selectedClusterID: Ref<number | undefined>
}

const nodePageSize = 20

export function useMonitoringNodes(options: UseMonitoringNodesOptions) {
  const nodesLoading = ref(false)
  const nodes = ref<NodeItem[]>([])
  const nodeMetricColumns = ref<NodeTableMetricColumn[]>([])
  const nodeMetricRows = ref<Record<number, NodeTableMetricRow>>({})
  const nodeKeyword = ref('')
  const nodeStatus = ref('')
  const nodeSlurmState = ref('')
  const nodeSortBy = ref('hostname')
  const nodeSortOrder = ref<'asc' | 'desc'>('asc')
  const activeNodeRole = ref('all')
  const nodeRoleCounts = ref<ClusterRoleCount[]>([])
  const nodePage = ref(1)
  const nodeTotal = ref(0)
  const router = useRouter()
  let nodesRequestSeq = 0
  let nodeMetricsRequestSeq = 0

  const visibleNodeMetricColumns = computed(() =>
    nodeMetricColumns.value.filter((column) => column.type !== 'job_relation' && column.key !== 'running_jobs' && !isNodeOnlineMetricColumn(column)),
  )
  const summaryNodeMetricColumns = computed(() => orderedNodeMetricColumns(visibleNodeMetricColumns.value).filter((column) => summaryNodeMetricKeys.has(column.key)).slice(0, 6))
  const detailNodeMetricColumns = computed(() => orderedNodeMetricColumns(visibleNodeMetricColumns.value.filter((column) => !summaryNodeMetricKeys.has(column.key))))
  const detailNodeMetricGroups = computed(() => groupNodeMetricColumns(detailNodeMetricColumns.value))
  const nodeRoleTabs = computed(() => {
    const roles = nodeRoleCounts.value
      .map((item) => ({
        label: item.role || 'unknown',
        value: item.role || 'unknown',
        count: item.count,
      }))
      .filter((item) => item.count > 0)
      .sort((left, right) => left.label.localeCompare(right.label))
    const total = roles.reduce((sum, item) => sum + item.count, 0)
    return [{ label: '全部类型', value: 'all', count: total }, ...roles]
  })

  async function loadNodes(optionsOverride: { silent?: boolean } = {}) {
    if (!options.selectedClusterID.value) {
      invalidateNodeRequests()
      clearNodes()
      return
    }
    const requestSeq = ++nodesRequestSeq
    const clusterID = options.selectedClusterID.value
    const page = nodePage.value
    const keyword = nodeKeyword.value
    const status = nodeStatus.value
    const role = activeNodeRole.value
    const sortBy = nodeSortBy.value
    const sortOrder = nodeSortOrder.value
    const slurmState = nodeSlurmState.value
    if (!optionsOverride.silent) nodesLoading.value = true
    try {
      const res = await getClusterNodes(clusterID, {
        page,
        page_size: nodePageSize,
        keyword,
        status,
        monitoring: 'monitored',
        role: role === 'all' ? undefined : role,
        slurm_state: slurmState,
        sort_by: sortBy,
        sort_order: sortOrder,
      })
      if (!isCurrentNodeRequest(requestSeq, clusterID, page, keyword, status, role, sortBy, sortOrder, slurmState)) {
        return
      }
      nodes.value = res.items
      nodeTotal.value = res.total
      if (res.role_counts) nodeRoleCounts.value = res.role_counts
      await loadNodeMetricColumns(nodes.value)
    } catch {
      if (requestSeq === nodesRequestSeq) ElMessage.error('加载节点列表失败')
    } finally {
      if (requestSeq === nodesRequestSeq && !optionsOverride.silent) nodesLoading.value = false
    }
  }

  async function reloadNodes() {
    nodePage.value = 1
    await loadNodes()
  }

  async function selectNodeRole(role: string) {
    if (activeNodeRole.value === role) return
    activeNodeRole.value = role
    nodePage.value = 1
    await loadNodes()
  }

  function resetNodeFilters() {
    nodePage.value = 1
    activeNodeRole.value = 'all'
  }

  function clearNodes() {
    nodes.value = []
    nodeMetricColumns.value = []
    nodeMetricRows.value = {}
    nodeRoleCounts.value = []
    nodeTotal.value = 0
  }

  function invalidateNodeRequests() {
    nodesRequestSeq += 1
    nodeMetricsRequestSeq += 1
  }

  function nodeTableMetric(nodeID: number, key: string) {
    return nodeMetricRows.value[nodeID]?.values[key]
  }

  function formatNodeTableMetric(nodeID: number, column: NodeTableMetricColumn) {
    return formatNodeTableMetricValue(nodeTableMetric(nodeID, column.key), column)
  }

  function nodeRunningJobs(nodeID: number): NodeRunningJob[] {
    return parseNodeRunningJobs(nodeTableMetric(nodeID, 'running_jobs'))
  }

  function nodeRunningJobCount(nodeID: number) {
    return nodeRunningJobCountFromMetric(nodeTableMetric(nodeID, 'running_jobs'), nodeRunningJobs(nodeID))
  }

  function openNodeJobs(row: NodeItem) {
    if (!options.selectedClusterID.value) return
    router.push({
      path: '/jobs',
      query: {
        cluster_id: String(options.selectedClusterID.value),
        node: row.hostname,
        state: 'running',
      },
    })
  }

  function nodeTableMetricTooltip(nodeID: number, column: NodeTableMetricColumn) {
    return nodeTableMetricTooltipValue(nodeTableMetric(nodeID, column.key), column)
  }

  function slurmHealthType(nodeID: number) {
    return slurmStateHealth(nodeTableMetric(nodeID, 'slurm_state'))
  }

  function slurmIssueLabel(nodeID: number) {
    return slurmStateIssueLabel(nodeTableMetric(nodeID, 'slurm_state'))
  }

  function slurmIssueTooltip(nodeID: number) {
    return slurmStateTooltip(nodeTableMetric(nodeID, 'slurm_state'))
  }

  function nodeMetricStateClass(nodeID: number, column: NodeTableMetricColumn) {
    if (column.key !== 'slurm_state') return ''
    const health = slurmHealthType(nodeID)
    return health ? `node-metric-item--${health}` : ''
  }

  function isCurrentNodeRequest(requestSeq: number, clusterID: number, page: number, keyword: string, status: string, role: string, sortBy: string, sortOrder: string, slurmState: string) {
    return requestSeq === nodesRequestSeq
      && options.selectedClusterID.value === clusterID
      && nodePage.value === page
      && nodeKeyword.value === keyword
      && nodeStatus.value === status
      && activeNodeRole.value === role
      && nodeSortBy.value === sortBy
      && nodeSortOrder.value === sortOrder
      && nodeSlurmState.value === slurmState
  }

  async function loadNodeMetricColumns(sourceNodes: NodeItem[]) {
    const nodeIds = sourceNodes.map((node) => node.id)
    if (!options.selectedClusterID.value || !nodeIds.length) {
      nodeMetricsRequestSeq += 1
      nodeMetricColumns.value = []
      nodeMetricRows.value = {}
      return
    }
    const requestSeq = ++nodeMetricsRequestSeq
    const clusterID = options.selectedClusterID.value
    const requestedNodeIds = nodeIds.join(',')
    try {
      const response = await getClusterNodeTableMetrics(clusterID, nodeIds)
      if (requestSeq !== nodeMetricsRequestSeq || options.selectedClusterID.value !== clusterID || sourceNodes.map((node) => node.id).join(',') !== requestedNodeIds) return
      nodeMetricColumns.value = response.columns || []
      nodeMetricRows.value = Object.fromEntries((response.rows || []).map((row) => [row.node_id, row]))
    } catch {
      if (requestSeq === nodeMetricsRequestSeq) {
        nodeMetricColumns.value = []
        nodeMetricRows.value = {}
      }
    }
  }

  return {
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
  }
}
