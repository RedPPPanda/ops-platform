<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">监控</h1>
        <p class="page-subtitle">{{ selectedCluster?.name || '选择集群查看运行状态' }}</p>
      </div>
      <div class="monitor-context">
        <span>集群</span>
        <el-select v-model="selectedClusterID" placeholder="选择集群" filterable class="cluster-select" :loading="clustersLoading" @change="handleClusterChange">
          <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
        </el-select>
        <span>自动刷新</span>
        <el-select v-model="autoRefreshSeconds" class="refresh-select">
          <el-option label="关闭" :value="0" />
          <el-option label="30 秒" :value="30" />
          <el-option label="1 分钟" :value="60" />
          <el-option label="5 分钟" :value="300" />
          <el-option label="15 分钟" :value="900" />
        </el-select>
      </div>
    </div>

    <section class="panel panel-body">
        <div class="panel-heading">
          <div>
            <div class="panel-title">{{ selectedCluster?.name || '监控概览' }}</div>
            <div class="panel-subtitle">{{ selectedCluster?.code || '-' }}</div>
          </div>
          <el-tag :type="monitoringLevel.type">{{ monitoringLevel.text }}</el-tag>
        </div>

        <el-tabs v-model="monitorMode" class="monitor-tabs" @tab-change="handleMonitorModeChange">
          <el-tab-pane label="集群监控" name="cluster">
            <div class="cluster-monitor-toolbar">
              <el-select v-model="trendRange" class="range-select" @change="loadTrends">
                <el-option label="1 小时" value="1h" />
                <el-option label="6 小时" value="6h" />
                <el-option label="24 小时" value="24h" />
              </el-select>
              <el-button :icon="Refresh" :loading="loading" @click="loadMonitoring">刷新</el-button>
            </div>
            <div class="monitor-grid">
              <div class="monitor-card danger">
                <span>离线节点</span>
                <strong>{{ monitoring?.offline_nodes.length ?? 0 }}</strong>
              </div>
              <div class="monitor-card warning">
                <span>疑似异常</span>
                <strong>{{ monitoring?.stale_nodes.length ?? 0 }}</strong>
              </div>
              <div class="monitor-card neutral">
                <span>状态未知</span>
                <strong>{{ monitoring?.unknown_nodes.length ?? 0 }}</strong>
              </div>
              <div class="monitor-card warning">
                <span>观测过旧</span>
                <strong>{{ monitoring?.old_observed_nodes.length ?? 0 }}</strong>
              </div>
              <div class="monitor-card danger">
                <span>指标告警</span>
                <strong>{{ monitoring?.metric_alerts.length ?? 0 }}</strong>
              </div>
            </div>

            <el-tabs v-model="activeTrendGroup" class="trend-tabs" @tab-change="loadTrends">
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
                <section v-for="block in activeTableBlocks" :key="block.key" class="detail-section">
                  <div class="detail-heading">
                    <div>
                      <div class="detail-title">{{ block.title }}</div>
                      <div class="detail-subtitle">{{ block.description || '按模板配置展示明细数据' }}</div>
                    </div>
                    <el-button size="small" :loading="tableBlockLoading[block.key]" @click="loadTableBlock(block)">刷新</el-button>
                  </div>
                  <el-table
                    :data="pagedTableBlockRows(block)"
                    v-loading="tableBlockLoading[block.key]"
                    size="small"
                    border
                    :height="block.height"
                    @sort-change="handleTableBlockSort(block, $event)"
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
                  <div v-if="tableBlockRows[block.key]?.length > tableBlockPageSize(block)" class="pagination">
                    <el-pagination
                      background
                      layout="total, sizes, prev, pager, next"
                      :total="tableBlockRows[block.key]?.length || 0"
                      :page-sizes="tableBlockPageSizesOptions(block)"
                      :current-page="tableBlockPage(block)"
                      :page-size="tableBlockPageSize(block)"
                      @current-change="setTableBlockPage(block, $event)"
                      @size-change="setTableBlockPageSize(block, $event)"
                    />
                  </div>
                </section>
              </el-tab-pane>
            </el-tabs>

            <el-tabs class="monitor-tabs">
              <el-tab-pane label="异常节点">
                <el-table :data="monitorNodes" size="small" border>
                  <el-table-column prop="hostname" label="主机名" min-width="170" sortable />
                  <el-table-column prop="role" label="角色" width="110" sortable />
                  <el-table-column prop="status" label="状态" width="110" sortable>
                    <template #default="{ row }">
                      <el-tag :type="nodeStatusType(row.status)" size="small">{{ row.status }}</el-tag>
                    </template>
                  </el-table-column>
                  <el-table-column prop="last_observed_at" label="观测时间" min-width="170" sortable>
                    <template #default="{ row }">{{ formatTime(row.last_observed_at) }}</template>
                  </el-table-column>
                  <el-table-column prop="message" label="说明" min-width="180" sortable />
                </el-table>
              </el-tab-pane>
              <el-tab-pane label="指标告警">
                <el-table :data="monitoring?.metric_alerts || []" size="small" border>
                  <el-table-column prop="title" label="规则" min-width="150" sortable />
                  <el-table-column prop="hostname" label="主机名" min-width="160" sortable />
                  <el-table-column prop="value" label="值" width="120" sortable>
                    <template #default="{ row }">{{ formatMetricValue(row.value) }}{{ row.unit || '' }}</template>
                  </el-table-column>
                  <el-table-column prop="severity" label="等级" width="100" sortable>
                    <template #default="{ row }">
                      <el-tag :type="row.severity === 'critical' ? 'danger' : 'warning'" size="small">{{ row.severity }}</el-tag>
                    </template>
                  </el-table-column>
                  <el-table-column prop="observed_at" label="观测时间" min-width="170" sortable>
                    <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
                  </el-table-column>
                  <el-table-column prop="message" label="说明" min-width="180" sortable />
                </el-table>
              </el-tab-pane>
            </el-tabs>

            <div class="summary-meta">
              <span>来源：{{ monitoring?.source || '-' }}</span>
              <span>观测时间：{{ formatTime(monitoring?.observed_at) }}</span>
            </div>
          </el-tab-pane>

          <el-tab-pane label="节点健康" name="node">
            <div class="node-monitor-toolbar">
              <el-input v-model="nodeKeyword" placeholder="搜索节点" clearable class="search-input" @change="reloadNodes" />
              <el-select v-model="nodeStatus" placeholder="状态" clearable class="filter-select" @change="reloadNodes">
                <el-option label="online" value="online" />
                <el-option label="offline" value="offline" />
                <el-option label="stale" value="stale" />
                <el-option label="unknown" value="unknown" />
              </el-select>
            </div>
            <el-tabs v-model="activeNodeRole" class="node-role-tabs" @tab-change="handleNodeRoleChange">
              <el-tab-pane v-for="role in nodeRoleTabs" :key="role.value" :name="role.value">
                <template #label>
                  <span>{{ role.label }}</span>
                  <span class="role-count">{{ role.count }}</span>
                </template>
              </el-tab-pane>
            </el-tabs>
            <el-table :data="nodes" v-loading="nodesLoading" border class="node-monitor-table">
              <el-table-column prop="hostname" label="主机名" min-width="170" sortable />
              <el-table-column prop="role" label="类型" width="110" sortable />
              <el-table-column prop="status" label="状态" width="110" sortable>
                <template #default="{ row }">
                  <el-tag :type="nodeStatusType(row.status)" size="small">{{ row.status }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column prop="last_observed_at" label="最近观测" min-width="170" sortable>
                <template #default="{ row }">{{ formatTime(row.last_observed_at) }}</template>
              </el-table-column>
              <el-table-column v-for="column in nodeMetricColumns" :key="column.key" :label="column.title" min-width="120" sortable :sort-method="nodeMetricSortMethod(column)">
                <template #default="{ row }">{{ formatNodeTableMetric(row.id, column) }}</template>
              </el-table-column>
            </el-table>
            <div class="pagination">
              <el-pagination
                background
                layout="prev, pager, next"
                :total="nodeTotal"
                :page-size="nodePageSize"
                v-model:current-page="nodePage"
                @current-change="loadNodes"
              />
            </div>
          </el-tab-pane>
        </el-tabs>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import MetricLineChart from '../components/MetricLineChart.vue'
import {
  getClusters,
  getCluster,
  getClusterMonitoring,
  getClusterNodes,
  getClusterNodeTableMetrics,
  type ClusterItem,
  type ClusterMonitoringNode,
  type ClusterMonitoringSummary,
  type ClusterRoleCount,
  type NodeTableMetricColumn,
  type NodeTableMetricRow,
  type NodeItem,
} from '../api/assets'
import { queryMonitoringInstant, queryMonitoringRange, type MonitoringInstantSample, type MonitoringRangePoint } from '../api/monitoring'
import { getMonitoringPanelGroups, type MonitoringPanelGroup, type MonitoringTableColumn, type MonitoringTemplateBlock } from '../api/metricTemplates'
import { getDataSources, type DataSourceItem } from '../api/datasources'

const pageSize = 100
const defaultClusterCode = 'hanhai20'
const monitoringClusterStorageKey = 'ops.monitoring.cluster_id'
const monitoringModeStorageKey = 'ops.monitoring.mode'
const monitoringTrendGroupStorageKey = 'ops.monitoring.trend_group'
const monitoringTrendRangeStorageKey = 'ops.monitoring.trend_range'
const clustersLoading = ref(false)
const loading = ref(false)
const nodesLoading = ref(false)
const trendsLoading = ref(false)
const monitorMode = ref<'cluster' | 'node'>(storedString(monitoringModeStorageKey, 'cluster') === 'node' ? 'node' : 'cluster')
const trendRange = ref(storedString(monitoringTrendRangeStorageKey, '1h'))
const autoRefreshSeconds = ref(0)
const activeTrendGroup = ref(storedString(monitoringTrendGroupStorageKey, 'system_resource'))
const clusters = ref<ClusterItem[]>([])
const nodes = ref<NodeItem[]>([])
const nodeMetricColumns = ref<NodeTableMetricColumn[]>([])
const nodeMetricRows = ref<Record<number, NodeTableMetricRow>>({})
const trendGroups = ref<TrendGroup[]>(defaultTrendGroups())
const dataSources = ref<DataSourceItem[]>([])
const selectedClusterID = ref<number>()
const monitoring = ref<ClusterMonitoringSummary | null>(null)
const nodeKeyword = ref('')
const nodeStatus = ref('')
const activeNodeRole = ref('all')
const nodeRoleCounts = ref<ClusterRoleCount[]>([])
const nodePage = ref(1)
const nodePageSize = 50
const nodeTotal = ref(0)
let autoRefreshTimer: ReturnType<typeof setInterval> | undefined
let autoRefreshing = false
let monitoringRequestSeq = 0
let nodesRequestSeq = 0
let nodeMetricsRequestSeq = 0
let trendGroupsRequestSeq = 0
let trendsRequestSeq = 0

interface TrendDefinition {
  key: string
  title: string
  unit: string
  query: string
  nodeQuery?: string
  cache_enabled?: boolean
  cache_mode?: 'prefer_cache' | 'cache_first'
  cache_ttl_seconds?: number
  stale_ttl_seconds?: number
}

interface TrendCard extends TrendDefinition {
  points: MonitoringRangePoint[]
  status: string
  message: string
}

interface TrendGroup {
  type: string
  title: string
  description: string
  blocks: MonitoringTemplateBlock[]
}

const selectedCluster = computed(() => clusters.value.find((item) => item.id === selectedClusterID.value))
const activeLineBlocks = computed(() =>
  (trendGroups.value.find((group) => group.type === activeTrendGroup.value)?.blocks || []).filter((block) => (block.display_type || block.type) === 'line_chart'),
)
const activeTrendDefinitions = computed<TrendDefinition[]>(() =>
  activeLineBlocks.value
    .filter((block) => block.key && block.query)
    .map((block) => ({
      key: block.key,
      title: block.title || block.key,
      unit: block.unit || '',
      query: block.query || '',
      nodeQuery: block.node_query || block.query || '',
      cache_enabled: block.cache_enabled,
      cache_mode: block.cache_mode,
      cache_ttl_seconds: block.cache_ttl_seconds,
      stale_ttl_seconds: block.stale_ttl_seconds,
    })),
)
const activeTableBlocks = computed(() =>
  (trendGroups.value.find((group) => group.type === activeTrendGroup.value)?.blocks || []).filter((block) => (block.display_type || block.type) === 'table'),
)
const trendLegend = computed(() => selectedCluster.value?.name || '集群')
const trendCards = ref<TrendCard[]>(defaultTrendCards())
const tableBlockRows = ref<Record<string, TableBlockRow[]>>({})
const tableBlockLoading = ref<Record<string, boolean>>({})
const tableBlockPages = ref<Record<string, number>>({})
const tableBlockPageSizes = ref<Record<string, number>>({})
const tableBlockSorts = ref<Record<string, { prop: string; order: 'ascending' | 'descending' | null }>>({})

type TableBlockRow = Record<string, string | number | undefined>

const nodeRoleTabs = computed(() => {
  const roles = nodeRoleCounts.value.filter((item) => item.role && item.role !== 'unknown')
  const knownTotal = roles.reduce((sum, item) => sum + item.count, 0)
  const unknownTotal = nodeRoleCounts.value.filter((item) => !item.role || item.role === 'unknown').reduce((sum, item) => sum + item.count, 0)
  return [
    { label: '全部', value: 'all', count: nodeRoleCounts.value.reduce((sum, item) => sum + item.count, 0) },
    ...roles.map((item) => ({ label: item.role, value: item.role, count: item.count })),
    ...(unknownTotal > 0 ? [{ label: 'unknown', value: 'unknown', count: unknownTotal }] : []),
  ].filter((item) => item.value === 'all' || item.count > 0 || knownTotal === 0)
})
const monitorNodes = computed<ClusterMonitoringNode[]>(() => {
  const current = monitoring.value
  if (!current) return []
  const items = [...current.offline_nodes, ...current.stale_nodes, ...current.unknown_nodes, ...current.old_observed_nodes]
  const seen = new Set<number>()
  return items.filter((item) => {
    if (seen.has(item.id)) return false
    seen.add(item.id)
    return true
  })
})
const monitoringLevel = computed(() => {
  const current = monitoring.value
  if (!current) return { text: '无数据', type: 'info' as const }
  if (current.offline_nodes.length || current.metric_alerts.some((item) => item.severity === 'critical')) {
    return { text: '需要关注', type: 'danger' as const }
  }
  if (current.stale_nodes.length || current.unknown_nodes.length || current.old_observed_nodes.length || current.metric_alerts.length) {
    return { text: '存在波动', type: 'warning' as const }
  }
  return { text: '正常', type: 'success' as const }
})

async function loadClusters() {
  clustersLoading.value = true
  try {
    const [clusterRes, dataSourceRes] = await Promise.all([
      getClusters({ page: 1, page_size: pageSize }),
      getDataSources({ page: 1, page_size: 100, type: 'prometheus' }),
    ])
    clusters.value = clusterRes.items
    dataSources.value = dataSourceRes.items
    if (!selectedClusterID.value && clusters.value.length) {
      const storedClusterID = storedNumber(monitoringClusterStorageKey)
      const storedCluster = clusters.value.find((item) => item.id === storedClusterID)
      const defaultCluster = clusters.value.find((item) => item.code === defaultClusterCode) || clusters.value[0]
      selectedClusterID.value = storedCluster?.id || defaultCluster.id
      storeNumber(monitoringClusterStorageKey, selectedClusterID.value)
      applyDataSourceAutoRefresh()
      await loadMonitoring()
    }
  } catch (error) {
    ElMessage.error('加载集群失败')
  } finally {
    clustersLoading.value = false
  }
}

async function loadMonitoring(options: { silent?: boolean } = {}) {
  if (!selectedClusterID.value) {
    invalidateMonitorRequests()
    monitoring.value = null
    nodes.value = []
    nodeMetricColumns.value = []
    nodeMetricRows.value = {}
    nodeRoleCounts.value = []
    trendGroups.value = defaultTrendGroups()
    activeTrendGroup.value = 'system_resource'
    trendCards.value = defaultTrendCards()
    tableBlockRows.value = {}
    tableBlockLoading.value = {}
    resetTableBlockPagination()
    return
  }
  const requestSeq = ++monitoringRequestSeq
  const clusterID = selectedClusterID.value
  if (!options.silent) loading.value = true
  try {
    const [monitoringRes, detailRes] = await Promise.all([getClusterMonitoring(clusterID), getCluster(clusterID), loadNodes()])
    if (requestSeq !== monitoringRequestSeq || selectedClusterID.value !== clusterID) return
    monitoring.value = monitoringRes
    nodeRoleCounts.value = detailRes.role_counts || []
    await loadTrendGroups()
    await loadTrends()
  } catch (error) {
    if (requestSeq === monitoringRequestSeq) ElMessage.error('加载监控数据失败')
  } finally {
    if (requestSeq === monitoringRequestSeq && !options.silent) loading.value = false
  }
}

async function loadNodes(options: { silent?: boolean } = {}) {
  if (!selectedClusterID.value) {
    nodesRequestSeq += 1
    nodeMetricsRequestSeq += 1
    nodes.value = []
    nodeMetricColumns.value = []
    nodeMetricRows.value = {}
    return
  }
  const requestSeq = ++nodesRequestSeq
  const clusterID = selectedClusterID.value
  const page = nodePage.value
  const keyword = nodeKeyword.value
  const status = nodeStatus.value
  const role = activeNodeRole.value
  if (!options.silent) nodesLoading.value = true
  try {
    const res = await getClusterNodes(clusterID, {
      page,
      page_size: nodePageSize,
      keyword,
      status,
      role: role === 'all' ? undefined : role,
      sort_by: 'hostname',
      sort_order: 'asc',
    })
    if (requestSeq !== nodesRequestSeq || selectedClusterID.value !== clusterID || nodePage.value !== page || nodeKeyword.value !== keyword || nodeStatus.value !== status || activeNodeRole.value !== role) {
      return
    }
    nodes.value = res.items
    nodeTotal.value = res.total
    await loadNodeMetricColumns()
  } catch (error) {
    if (requestSeq === nodesRequestSeq) ElMessage.error('加载节点列表失败')
  } finally {
    if (requestSeq === nodesRequestSeq && !options.silent) nodesLoading.value = false
  }
}

async function loadTrendGroups() {
  if (!selectedClusterID.value) {
    trendGroupsRequestSeq += 1
    trendGroups.value = defaultTrendGroups()
    activeTrendGroup.value = 'system_resource'
    return
  }
  const requestSeq = ++trendGroupsRequestSeq
  const clusterID = selectedClusterID.value
  try {
    const response = await getMonitoringPanelGroups(clusterID)
    if (requestSeq !== trendGroupsRequestSeq || selectedClusterID.value !== clusterID) return
    const groups = normalizeTrendGroups(response.groups || [])
    trendGroups.value = groups.length ? groups : defaultTrendGroups()
    if (!trendGroups.value.some((group) => group.type === activeTrendGroup.value)) {
      activeTrendGroup.value = trendGroups.value[0]?.type || 'system_resource'
    }
  } catch {
    if (requestSeq === trendGroupsRequestSeq) {
      trendGroups.value = defaultTrendGroups()
      activeTrendGroup.value = 'system_resource'
    }
  }
}

async function loadTrends(options: { silent?: boolean } = {}) {
  if (!selectedClusterID.value) {
    trendsRequestSeq += 1
    trendCards.value = defaultTrendCards()
    tableBlockRows.value = {}
    tableBlockLoading.value = {}
    resetTableBlockPagination()
    return
  }
  const clusterID = selectedClusterID.value
  if (monitorMode.value !== 'cluster') {
    trendsRequestSeq += 1
    trendCards.value = []
    tableBlockRows.value = {}
    tableBlockLoading.value = {}
    resetTableBlockPagination()
    trendsLoading.value = false
    return
  }
  const requestSeq = ++trendsRequestSeq
  const group = activeTrendGroup.value
  const range = trendRange.value
  loadTableBlocks({ silent: options.silent })
  if (!options.silent) trendsLoading.value = true
  const { start, end, step } = trendWindow(range)
  const definitions = [...activeTrendDefinitions.value]
  if (!options.silent) {
    trendCards.value = definitions.map((definition) => ({ ...definition, points: [], status: 'loading', message: '' }))
  }
  try {
    const results = await Promise.all(
      definitions.map(async (definition) => {
        try {
          const response = await queryMonitoringRange({
            cluster_id: clusterID,
            query: definition.query,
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
  } catch (error) {
    if (isCurrentTrendRequest(requestSeq, clusterID, group, range)) {
      ElMessage.error('加载趋势数据失败')
      trendCards.value = defaultTrendCards('error', '查询失败')
    }
  } finally {
    if (requestSeq === trendsRequestSeq && !options.silent) trendsLoading.value = false
  }
}

async function loadTableBlocks(options: { silent?: boolean } = {}) {
  await runWithConcurrency(activeTableBlocks.value, 1, (block) => loadTableBlock(block, options))
}

async function loadTableBlock(block: MonitoringTemplateBlock, options: { silent?: boolean } = {}) {
  if (!selectedClusterID.value || !block.key || (block.display_type || block.type) !== 'table') return
  const clusterID = selectedClusterID.value
  const group = activeTrendGroup.value
  if (!options.silent) {
    tableBlockLoading.value = { ...tableBlockLoading.value, [block.key]: true }
  }
  try {
    const queries = block.queries || {}
    let hasWarmingQuery = false
    const entries = await runWithConcurrency(
      Object.entries(queries),
      4,
      async ([key, query]) => {
        const response = await queryMonitoringInstant({
          cluster_id: clusterID,
          query,
          cache_enabled: block.cache_enabled,
          cache_mode: block.cache_mode,
          cache_ttl_seconds: block.cache_ttl_seconds,
          stale_ttl_seconds: block.stale_ttl_seconds,
        })
        if (response.status === 'warming') hasWarmingQuery = true
        return [key, response.samples || []] as const
      },
    )
    if (selectedClusterID.value !== clusterID || monitorMode.value !== 'cluster' || activeTrendGroup.value !== group) return
    const rows = buildTableBlockRows(block, Object.fromEntries(entries))
    tableBlockRows.value = { ...tableBlockRows.value, [block.key]: rows }
    if (!tableBlockPages.value[block.key]) {
      tableBlockPages.value = { ...tableBlockPages.value, [block.key]: 1 }
    }
    if (hasWarmingQuery) {
      window.setTimeout(() => {
        if (selectedClusterID.value === clusterID && monitorMode.value === 'cluster' && activeTrendGroup.value === group) {
          loadTableBlock(block, { silent: true })
        }
      }, 2000)
    }
  } catch {
    if (selectedClusterID.value === clusterID) {
      tableBlockRows.value = { ...tableBlockRows.value, [block.key]: [] }
      tableBlockPages.value = { ...tableBlockPages.value, [block.key]: 1 }
      ElMessage.error(`加载${block.title || block.key}失败`)
    }
  } finally {
    if (selectedClusterID.value === clusterID && !options.silent) {
      tableBlockLoading.value = { ...tableBlockLoading.value, [block.key]: false }
    }
  }
}

function resetTableBlockPagination() {
  tableBlockPages.value = {}
  tableBlockPageSizes.value = {}
  tableBlockSorts.value = {}
}

function tableBlockPage(block: MonitoringTemplateBlock) {
  return tableBlockPages.value[block.key] || 1
}

function tableBlockPageSize(block: MonitoringTemplateBlock) {
  return tableBlockPageSizes.value[block.key] || normalizedTableBlockPageSize(block)
}

function tableBlockPageSizesOptions(block: MonitoringTemplateBlock) {
  const configured = Array.isArray(block.page_sizes)
    ? block.page_sizes.map((item) => Number(item)).filter((item) => Number.isFinite(item) && item > 0)
    : []
  const pageSize = normalizedTableBlockPageSize(block)
  const values = configured.length ? configured : [20, 50, 100, 200]
  return [...new Set([pageSize, ...values])].sort((left, right) => left - right)
}

function normalizedTableBlockPageSize(block: MonitoringTemplateBlock) {
  const configured = Number(block.page_size)
  return Number.isFinite(configured) && configured > 0 ? configured : 50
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
  const pageSize = tableBlockPageSize(block)
  const page = tableBlockPage(block)
  const start = (page - 1) * pageSize
  return rows.slice(start, start + pageSize)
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

function tableBlockSortValue(row: TableBlockRow, column: MonitoringTableColumn | undefined, prop: string) {
  if (!column) return row[prop]
  return tableCellValue(row, column)
}

function compareTableBlockValues(left: string | number | undefined, right: string | number | undefined) {
  const leftNumber = numberValue(left)
  const rightNumber = numberValue(right)
  if (leftNumber !== undefined || rightNumber !== undefined) {
    return compareOptionalNumbers(leftNumber, rightNumber)
  }
  return String(left ?? '').localeCompare(String(right ?? ''))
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

function handleClusterChange() {
  nodePage.value = 1
  activeNodeRole.value = 'all'
  if (selectedClusterID.value) storeNumber(monitoringClusterStorageKey, selectedClusterID.value)
  applyDataSourceAutoRefresh()
  loadMonitoring()
  resetAutoRefreshTimer()
}

function handleMonitorModeChange() {
  storeString(monitoringModeStorageKey, monitorMode.value)
  if (monitorMode.value === 'cluster') {
    loadTrends()
  }
  resetAutoRefreshTimer()
}

async function reloadNodes() {
  nodePage.value = 1
  await loadNodes()
}

async function handleNodeRoleChange() {
  nodePage.value = 1
  await loadNodes()
}

function nodeStatusType(value: string) {
  if (value === 'online') return 'success'
  if (value === 'offline') return 'danger'
  if (value === 'maintenance' || value === 'stale') return 'warning'
  return 'info'
}

function statusCellType(value?: string | number) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return 'info'
  return value > 0 ? 'success' : 'danger'
}

function formatMetricValue(value?: number) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  if (Math.abs(value) >= 100) return value.toFixed(0)
  if (Math.abs(value) >= 10) return value.toFixed(1)
  return value.toFixed(2)
}

function nodeTableMetric(nodeID: number, key: string) {
  return nodeMetricRows.value[nodeID]?.values[key]
}

function formatNodeTableMetric(nodeID: number, column: NodeTableMetricColumn) {
  const item = nodeTableMetric(nodeID, column.key)
  if (!item || item.status === 'no_data') return '-'
  if (item.message) return item.message
  const value = item.value
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  if (isStatusColumn(column)) return value > 0 ? '在线' : '离线'
  if (isBytesPerSecondColumn(column)) return formatBytesPerSecond(value)
  const formatted = Math.abs(value) >= 100 ? value.toFixed(0) : Math.abs(value) >= 10 ? value.toFixed(1) : value.toFixed(2)
  return `${formatted}${column.unit || ''}`
}

function nodeMetricSortMethod(column: NodeTableMetricColumn) {
  return (left: NodeItem, right: NodeItem) => compareOptionalNumbers(nodeMetricSortValue(left.id, column), nodeMetricSortValue(right.id, column))
}

function nodeMetricSortValue(nodeID: number, column: NodeTableMetricColumn) {
  const item = nodeTableMetric(nodeID, column.key)
  if (!item || item.status === 'no_data' || typeof item.value !== 'number' || !Number.isFinite(item.value)) return undefined
  return item.value
}

function isStatusColumn(column: NodeTableMetricColumn) {
  return column.type === 'status' || (!column.unit && (column.key === 'node_up' || column.key === 'up' || column.title === '在线' || column.title === '状态'))
}

function isBytesPerSecondColumn(column: NodeTableMetricColumn) {
  return column.unit === 'B/s'
}

function formatBytesPerSecond(value: number) {
  const units = ['B/s', 'KB/s', 'MB/s', 'GB/s', 'TB/s']
  let next = Math.abs(value)
  let index = 0
  while (next >= 1024 && index < units.length - 1) {
    next /= 1024
    index += 1
  }
  const signed = value < 0 ? -next : next
  const formatted = Math.abs(signed) >= 100 ? signed.toFixed(0) : Math.abs(signed) >= 10 ? signed.toFixed(1) : signed.toFixed(2)
  return `${formatted}${units[index]}`
}

function formatBytes(value?: number) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  const units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB']
  let next = Math.abs(value)
  let index = 0
  while (next >= 1024 && index < units.length - 1) {
    next /= 1024
    index += 1
  }
  const signed = value < 0 ? -next : next
  const formatted = Math.abs(signed) >= 100 ? signed.toFixed(0) : Math.abs(signed) >= 10 ? signed.toFixed(1) : signed.toFixed(2)
  return `${formatted}${units[index]}`
}

function formatRatioPercent(value?: number) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  return `${formatMetricValue(value * 100)}%`
}

function buildTableBlockRows(block: MonitoringTemplateBlock, groups: Record<string, MonitoringInstantSample[]>): TableBlockRow[] {
  const rowKeys = block.row_key?.length ? block.row_key : ['instance']
  const rows = new Map<string, TableBlockRow>()
  const ensureRow = (sample: MonitoringInstantSample) => {
    const key = rowKeys.map((item) => sample.metric[item] || '-').join('/')
    let row = rows.get(key)
    if (!row) {
      row = { key }
      rows.set(key, row)
    }
    for (const [label, value] of Object.entries(sample.metric)) {
      if (row[label] === undefined) row[label] = value
    }
    return row
  }
  for (const [queryKey, samples] of Object.entries(groups)) {
    for (const sample of samples || []) {
      const row = ensureRow(sample)
      if (Number.isFinite(sample.value)) row[queryKey] = sample.value
    }
  }
  for (const row of rows.values()) {
    applyComputedColumns(row, block.columns || [])
  }
  return [...rows.values()].sort((left, right) => String(left.key || '').localeCompare(String(right.key || '')))
}

function applyComputedColumns(row: TableBlockRow, columns: MonitoringTableColumn[]) {
  for (const column of columns) {
    if (column.source !== 'computed') continue
    if (column.compute === 'sum') {
      row[column.key] = (column.fields || []).reduce((sum, field) => sum + (numberValue(row[field]) || 0), 0)
    }
  }
}

function formatTableCell(value: string | number | undefined, column: MonitoringTableColumn) {
  if (column.format === 'bytes') return formatBytes(numberValue(value))
  if (column.format === 'ratio_percent') return formatRatioPercent(numberValue(value))
  if (column.format === 'status') {
    const numeric = numberValue(value)
    if (typeof numeric !== 'number') return '-'
    return numeric > 0 ? '正常' : '异常'
  }
  if (column.format === 'number') return formatMetricValue(numberValue(value))
  if (value === undefined || value === '') return '-'
  return String(value)
}

function tableCellValue(row: TableBlockRow, column: MonitoringTableColumn) {
  if (column.source === 'metric' && column.query) return row[column.query]
  if (column.source === 'label' && column.label) return row[column.label]
  return row[column.key]
}

function numberValue(value: string | number | undefined) {
  if (typeof value === 'number' && Number.isFinite(value)) return value
  if (typeof value === 'string' && value.trim() !== '') {
    const numeric = Number(value)
    if (Number.isFinite(numeric)) return numeric
  }
  return undefined
}

function compareOptionalNumbers(left?: number, right?: number) {
  const leftValid = typeof left === 'number' && Number.isFinite(left)
  const rightValid = typeof right === 'number' && Number.isFinite(right)
  if (!leftValid && !rightValid) return 0
  if (!leftValid) return 1
  if (!rightValid) return -1
  return left - right
}

async function loadNodeMetricColumns() {
  const nodeIds = nodes.value.map((node) => node.id)
  if (!selectedClusterID.value || !nodeIds.length) {
    nodeMetricsRequestSeq += 1
    nodeMetricColumns.value = []
    nodeMetricRows.value = {}
    return
  }
  const requestSeq = ++nodeMetricsRequestSeq
  const clusterID = selectedClusterID.value
  const requestedNodeIds = nodeIds.join(',')
  try {
    const res = await getClusterNodeTableMetrics(clusterID, nodeIds)
    if (requestSeq !== nodeMetricsRequestSeq || selectedClusterID.value !== clusterID || nodes.value.map((node) => node.id).join(',') !== requestedNodeIds) return
    nodeMetricColumns.value = res.columns || []
    nodeMetricRows.value = Object.fromEntries((res.rows || []).map((row) => [row.node_id, row]))
  } catch (error) {
    if (requestSeq === nodeMetricsRequestSeq) {
      nodeMetricColumns.value = []
      nodeMetricRows.value = {}
    }
  }
}

function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function storedNumber(key: string) {
  if (typeof window === 'undefined') return undefined
  const value = Number(window.localStorage.getItem(key))
  return Number.isFinite(value) && value > 0 ? value : undefined
}

function storedString(key: string, fallback: string) {
  if (typeof window === 'undefined') return fallback
  const value = window.localStorage.getItem(key)
  return value || fallback
}

function storeNumber(key: string, value: number) {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(key, String(value))
}

function storeString(key: string, value: string) {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(key, value)
}

function defaultTrendCards(status = 'normal', message = ''): TrendCard[] {
  return activeTrendDefinitions.value.map((definition) => ({ ...definition, points: [], status, message }))
}

function normalizeTrendGroups(groups: MonitoringPanelGroup[]): TrendGroup[] {
  return groups
    .filter((group) => monitorMode.value === 'cluster' || group.type !== 'storage_panel')
    .map((group) => {
      const templateBlocks = normalizeTemplateBlocks(group.blocks || [])
      return {
        type: group.type,
        title: group.title,
        description: group.description,
        blocks: templateBlocks,
      }
    })
    .filter((group) => group.type && group.blocks.length)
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
      page_sizes: Array.isArray(block.page_sizes)
        ? block.page_sizes.map((item) => Number(item)).filter((item) => Number.isFinite(item) && item > 0)
        : undefined,
      columns: (block.columns || []).map((column) => ({
        ...column,
        key: String(column.key || ''),
        title: String(column.title || column.key || ''),
        fields: Array.isArray(column.fields) ? column.fields.map(String) : [],
      })).filter((column) => column.key),
    }))
}

function normalizeLineChartBlock(block: MonitoringTemplateBlock): MonitoringTemplateBlock {
  return {
    ...block,
    type: 'line_chart',
    display_type: 'line_chart',
    unit: block.unit || '',
    query: block.query || '',
    node_query: block.node_query || block.query || '',
    row_key: [],
    queries: {},
    columns: [],
  }
}

function defaultTrendGroups(): TrendGroup[] {
  return [
    {
      type: 'system_resource',
      title: '集群资源监控',
      description: '集群整体平均资源使用率、平均负载和总网络传输趋势',
      blocks: [
        normalizeLineChartBlock({
          key: 'cpu_usage',
          title: '集群平均 CPU 使用率',
          type: 'line_chart',
          unit: '%',
          query: '(1 - avg by (cluster) (rate(node_cpu_seconds_total{cluster="$cluster",mode="idle"}[5m]))) * 100',
          node_query: '(1 - avg (rate(node_cpu_seconds_total{cluster="$cluster",instance="$instance",mode="idle"}[5m]))) * 100',
        }),
        normalizeLineChartBlock({
          key: 'memory_usage',
          title: '集群整体内存使用率',
          type: 'line_chart',
          unit: '%',
          query:
            '(1 - sum by (cluster) (node_memory_MemAvailable_bytes{cluster="$cluster"}) / sum by (cluster) (node_memory_MemTotal_bytes{cluster="$cluster"})) * 100',
          node_query: '(1 - node_memory_MemAvailable_bytes{cluster="$cluster",instance="$instance"} / node_memory_MemTotal_bytes{cluster="$cluster",instance="$instance"}) * 100',
        }),
        normalizeLineChartBlock({
          key: 'load1',
          title: '集群平均 Load1',
          type: 'line_chart',
          unit: '',
          query: 'avg by (cluster) (ce_node_load1{cluster="$cluster"})',
          node_query: 'ce_node_load1{cluster="$cluster",instance=~"$hostname:.*"} or node_load1{cluster="$cluster",instance="$instance"}',
        }),
        normalizeLineChartBlock({
          key: 'network_rx',
          title: '集群总接收带宽',
          type: 'line_chart',
          unit: 'B/s',
          query: 'sum by (cluster) (rate(node_network_receive_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))',
          node_query: 'sum (rate(node_network_receive_bytes_total{cluster="$cluster",instance="$instance",device!~"lo|docker.*|veth.*|br.*"}[5m]))',
        }),
        normalizeLineChartBlock({
          key: 'network_tx',
          title: '集群总发送带宽',
          type: 'line_chart',
          unit: 'B/s',
          query: 'sum by (cluster) (rate(node_network_transmit_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))',
          node_query: 'sum (rate(node_network_transmit_bytes_total{cluster="$cluster",instance="$instance",device!~"lo|docker.*|veth.*|br.*"}[5m]))',
        }),
      ],
    },
  ]
}

function shortTrendMessage(message?: string) {
  if (!message) return ''
  if (message.includes('timeout') || message.includes('deadline')) return '趋势查询超时'
  if (message.includes('query_range')) return '趋势查询失败'
  return message.length > 80 ? '趋势查询失败' : message
}

function trendWindow(value: string) {
  const now = new Date()
  const hours = value === '24h' ? 24 : value === '6h' ? 6 : 1
  const start = new Date(now.getTime() - hours * 60 * 60 * 1000)
  const step = hours >= 24 ? '15m' : hours >= 6 ? '5m' : '1m'
  return {
    start: start.toISOString(),
    end: now.toISOString(),
    step,
  }
}

function isCurrentTrendRequest(requestSeq: number, clusterID: number, group: string, range: string) {
  return requestSeq === trendsRequestSeq && selectedClusterID.value === clusterID && monitorMode.value === 'cluster' && activeTrendGroup.value === group && trendRange.value === range
}

function invalidateMonitorRequests() {
  monitoringRequestSeq += 1
  nodesRequestSeq += 1
  nodeMetricsRequestSeq += 1
  trendGroupsRequestSeq += 1
  trendsRequestSeq += 1
}

async function refreshCurrentMonitorView() {
  if (!selectedClusterID.value || autoRefreshing) return
  autoRefreshing = true
  const clusterID = selectedClusterID.value
  try {
    if (monitorMode.value === 'cluster') {
      const [monitoringRes, detailRes] = await Promise.all([getClusterMonitoring(clusterID), getCluster(clusterID)])
      if (selectedClusterID.value !== clusterID || monitorMode.value !== 'cluster') return
      monitoring.value = monitoringRes
      nodeRoleCounts.value = detailRes.role_counts || []
      await loadTrends({ silent: true })
      return
    }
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

function applyDataSourceAutoRefresh() {
  autoRefreshSeconds.value = selectedDataSourceAutoRefreshSeconds()
}

function selectedDataSourceAutoRefreshSeconds() {
  const clusterID = selectedClusterID.value
  if (!clusterID) return 0
  const dataSource = dataSources.value.find((item) => item.type === 'prometheus' && dataSourceIncludesCluster(item, clusterID))
  if (!dataSource) return 0
  return dataSourceAutoRefreshSeconds(dataSource.config || {})
}

function dataSourceIncludesCluster(dataSource: DataSourceItem, clusterID: number) {
  if ((dataSource.cluster_ids || []).includes(clusterID)) return true
  return (dataSource.clusters || []).some((cluster) => cluster.id === clusterID)
}

function dataSourceAutoRefreshSeconds(config: Record<string, unknown>) {
  const monitoring = config.monitoring
  if (monitoring && typeof monitoring === 'object' && !Array.isArray(monitoring)) {
    const value = Number((monitoring as Record<string, unknown>).auto_refresh_seconds)
    if (Number.isFinite(value) && value >= 0) return value
  }
  const fallback = Number(config.auto_refresh_seconds)
  return Number.isFinite(fallback) && fallback >= 0 ? fallback : 0
}

watch(autoRefreshSeconds, resetAutoRefreshTimer)
watch(trendRange, (value) => storeString(monitoringTrendRangeStorageKey, value))
watch(activeTrendGroup, (value) => storeString(monitoringTrendGroupStorageKey, value))

onMounted(async () => {
  await loadClusters()
  resetAutoRefreshTimer()
})

onUnmounted(() => {
  if (autoRefreshTimer) clearInterval(autoRefreshTimer)
})
</script>

<style scoped>
.cluster-select {
  width: 240px;
}

.monitor-context {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.range-select {
  width: 110px;
}

.refresh-select {
  width: 110px;
}

.panel-heading {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 14px;
}

.panel-title {
  color: var(--ops-text);
  font-size: 15px;
  font-weight: 650;
  margin-bottom: 4px;
}

.panel-subtitle,
.summary-meta {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.monitor-grid {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 12px;
}

.monitor-card {
  border: 1px solid var(--ops-border);
  border-radius: var(--ops-radius);
  padding: 14px;
  background: var(--ops-surface-muted);
}

.monitor-card span {
  display: block;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.monitor-card strong {
  display: block;
  margin-top: 8px;
  color: var(--ops-text);
  font-size: 26px;
  line-height: 1;
}

.monitor-card.danger strong {
  color: var(--ops-danger);
}

.monitor-card.warning strong {
  color: var(--ops-warning);
}

.monitor-card.neutral strong {
  color: var(--ops-text-muted);
}

.monitor-tabs {
  margin-top: 14px;
}

.trend-tabs {
  margin-top: 14px;
}

.trend-group-meta {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.node-monitor-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  margin-top: 14px;
}

.cluster-monitor-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 14px;
}

@media (max-width: 768px) {
  .monitor-context {
    width: 100%;
    justify-content: space-between;
  }

  .cluster-select {
    flex: 1;
    min-width: 0;
  }

  .refresh-select {
    width: 120px;
  }
}

.node-monitor-table {
  margin-top: 12px;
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
  align-items: flex-start;
  justify-content: space-between;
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

.summary-meta {
  margin-top: 12px;
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
}

.search-input {
  max-width: 260px;
}

.filter-select {
  width: 140px;
}

.node-role-tabs {
  margin-top: 12px;
}

.role-count {
  margin-left: 6px;
  color: var(--ops-text-muted);
  font-size: 12px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 14px;
}

@media (max-width: 1100px) {
  .monitor-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .trend-grid {
    grid-template-columns: 1fr;
  }
}
</style>
