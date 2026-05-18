<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">监控</h1>
        <p class="page-subtitle">{{ selectedCluster?.name || '选择集群查看运行状态' }}</p>
      </div>
      <el-space>
        <el-select v-model="trendRange" class="range-select" @change="loadTrends">
          <el-option label="1 小时" value="1h" />
          <el-option label="6 小时" value="6h" />
          <el-option label="24 小时" value="24h" />
        </el-select>
        <el-select v-model="selectedClusterID" placeholder="选择集群" filterable class="cluster-select" @change="loadMonitoring">
          <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
        </el-select>
        <el-button :icon="Refresh" :loading="loading" @click="loadMonitoring">刷新</el-button>
      </el-space>
    </div>

    <div class="monitor-layout">
      <section class="panel">
        <div class="table-toolbar">
          <el-input v-model="keyword" placeholder="搜索集群" clearable class="search-input" />
        </div>
        <div class="panel-body">
          <el-table :data="clusters" v-loading="clustersLoading" border highlight-current-row @row-click="selectCluster">
            <el-table-column prop="name" label="集群" min-width="150" />
            <el-table-column prop="code" label="编码" min-width="120" />
            <el-table-column prop="environment" label="环境" width="90" />
            <el-table-column label="状态" width="90">
              <template #default="{ row }">
                <el-tag :type="row.status === 'active' ? 'success' : 'info'" size="small">{{ row.status }}</el-tag>
              </template>
            </el-table-column>
          </el-table>
        </div>
      </section>

      <section class="panel panel-body">
        <div class="panel-heading">
          <div>
            <div class="panel-title">{{ selectedCluster?.name || '监控概览' }}</div>
            <div class="panel-subtitle">{{ selectedCluster?.code || '-' }}</div>
          </div>
          <el-tag :type="monitoringLevel.type">{{ monitoringLevel.text }}</el-tag>
        </div>

        <el-tabs v-model="monitorMode" class="monitor-tabs">
          <el-tab-pane label="集群监控" name="cluster">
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

            <el-tabs class="monitor-tabs">
              <el-tab-pane label="异常节点">
                <el-table :data="monitorNodes" size="small" border>
                  <el-table-column prop="hostname" label="主机名" min-width="170" />
                  <el-table-column prop="role" label="角色" width="110" />
                  <el-table-column prop="status" label="状态" width="110">
                    <template #default="{ row }">
                      <el-tag :type="nodeStatusType(row.status)" size="small">{{ row.status }}</el-tag>
                    </template>
                  </el-table-column>
                  <el-table-column label="观测时间" min-width="170">
                    <template #default="{ row }">{{ formatTime(row.last_observed_at) }}</template>
                  </el-table-column>
                  <el-table-column prop="message" label="说明" min-width="180" />
                </el-table>
              </el-tab-pane>
              <el-tab-pane label="指标告警">
                <el-table :data="monitoring?.metric_alerts || []" size="small" border>
                  <el-table-column prop="title" label="规则" min-width="150" />
                  <el-table-column prop="hostname" label="主机名" min-width="160" />
                  <el-table-column label="值" width="120">
                    <template #default="{ row }">{{ formatMetricValue(row.value) }}{{ row.unit || '' }}</template>
                  </el-table-column>
                  <el-table-column prop="severity" label="等级" width="100">
                    <template #default="{ row }">
                      <el-tag :type="row.severity === 'critical' ? 'danger' : 'warning'" size="small">{{ row.severity }}</el-tag>
                    </template>
                  </el-table-column>
                  <el-table-column label="观测时间" min-width="170">
                    <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
                  </el-table-column>
                  <el-table-column prop="message" label="说明" min-width="180" />
                </el-table>
              </el-tab-pane>
            </el-tabs>

            <div class="summary-meta">
              <span>来源：{{ monitoring?.source || '-' }}</span>
              <span>观测时间：{{ formatTime(monitoring?.observed_at) }}</span>
            </div>
          </el-tab-pane>

          <el-tab-pane label="节点监控" name="node">
            <div class="node-monitor-toolbar">
              <el-input v-model="nodeKeyword" placeholder="搜索节点" clearable class="search-input" @change="reloadNodes" />
              <el-select v-model="nodeStatus" placeholder="状态" clearable class="filter-select" @change="reloadNodes">
                <el-option label="online" value="online" />
                <el-option label="offline" value="offline" />
                <el-option label="stale" value="stale" />
                <el-option label="unknown" value="unknown" />
              </el-select>
            </div>
            <el-table :data="nodes" v-loading="nodesLoading" border class="node-monitor-table">
              <el-table-column prop="hostname" label="主机名" min-width="170" />
              <el-table-column prop="role" label="角色" width="110" />
              <el-table-column prop="status" label="状态" width="110">
                <template #default="{ row }">
                  <el-tag :type="nodeStatusType(row.status)" size="small">{{ row.status }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="最近观测" min-width="170">
                <template #default="{ row }">{{ formatTime(row.last_observed_at) }}</template>
              </el-table-column>
              <el-table-column v-for="column in nodeMetricColumns" :key="column.key" :label="column.title" min-width="120">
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
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import MetricLineChart from '../components/MetricLineChart.vue'
import {
  getClusters,
  getClusterMonitoring,
  getClusterNodes,
  getClusterNodeTableMetrics,
  type ClusterItem,
  type ClusterMonitoringNode,
  type ClusterMonitoringSummary,
  type NodeTableMetricColumn,
  type NodeTableMetricRow,
  type NodeItem,
} from '../api/assets'
import { queryMonitoringRange, type MonitoringRangePoint } from '../api/monitoring'

const pageSize = 100
const clustersLoading = ref(false)
const loading = ref(false)
const nodesLoading = ref(false)
const trendsLoading = ref(false)
const keyword = ref('')
const monitorMode = ref<'cluster' | 'node'>('cluster')
const trendRange = ref('1h')
const clusters = ref<ClusterItem[]>([])
const nodes = ref<NodeItem[]>([])
const nodeMetricColumns = ref<NodeTableMetricColumn[]>([])
const nodeMetricRows = ref<Record<number, NodeTableMetricRow>>({})
const selectedClusterID = ref<number>()
const monitoring = ref<ClusterMonitoringSummary | null>(null)
const nodeKeyword = ref('')
const nodeStatus = ref('')
const nodePage = ref(1)
const nodePageSize = 50
const nodeTotal = ref(0)

interface TrendDefinition {
  key: string
  title: string
  unit: string
  query: string
}

interface TrendCard extends TrendDefinition {
  points: MonitoringRangePoint[]
  status: string
  message: string
}

const clusterTrendDefinitions: TrendDefinition[] = [
  {
    key: 'cpu',
    title: 'CPU 使用率',
    unit: '%',
    query: '(1 - avg by (cluster) (rate(node_cpu_seconds_total{cluster="$cluster",mode="idle"}[5m]))) * 100',
  },
  {
    key: 'memory',
    title: '内存使用率',
    unit: '%',
    query:
      '(1 - sum by (cluster) (node_memory_MemAvailable_bytes{cluster="$cluster"}) / sum by (cluster) (node_memory_MemTotal_bytes{cluster="$cluster"})) * 100',
  },
  {
    key: 'load',
    title: '平均 Load1',
    unit: '',
    query: 'avg by (cluster) (ce_node_load1{cluster="$cluster"})',
  },
  {
    key: 'network_rx',
    title: '网络接收',
    unit: 'B/s',
    query: 'sum by (cluster) (rate(node_network_receive_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))',
  },
  {
    key: 'network_tx',
    title: '网络发送',
    unit: 'B/s',
    query: 'sum by (cluster) (rate(node_network_transmit_bytes_total{cluster="$cluster",device!~"lo|docker.*|veth.*|br.*"}[5m]))',
  },
]

const selectedCluster = computed(() => clusters.value.find((item) => item.id === selectedClusterID.value))
const activeTrendDefinitions = computed(() => clusterTrendDefinitions)
const trendLegend = computed(() => selectedCluster.value?.name || '集群')
const trendCards = ref<TrendCard[]>(defaultTrendCards())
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
    const res = await getClusters({ page: 1, page_size: pageSize, keyword: keyword.value })
    clusters.value = res.items
    if (!selectedClusterID.value && clusters.value.length) {
      selectedClusterID.value = clusters.value[0].id
      await loadMonitoring()
    }
  } catch (error) {
    ElMessage.error('加载集群失败')
  } finally {
    clustersLoading.value = false
  }
}

async function loadMonitoring() {
  if (!selectedClusterID.value) {
    monitoring.value = null
    nodes.value = []
    nodeMetricColumns.value = []
    nodeMetricRows.value = {}
    trendCards.value = defaultTrendCards()
    return
  }
  loading.value = true
  try {
    const [monitoringRes] = await Promise.all([getClusterMonitoring(selectedClusterID.value), loadNodes()])
    monitoring.value = monitoringRes
    await loadTrends()
  } catch (error) {
    ElMessage.error('加载监控数据失败')
  } finally {
    loading.value = false
  }
}

async function loadNodes() {
  if (!selectedClusterID.value) {
    nodes.value = []
    nodeMetricColumns.value = []
    nodeMetricRows.value = {}
    return
  }
  nodesLoading.value = true
  try {
    const res = await getClusterNodes(selectedClusterID.value, {
      page: nodePage.value,
      page_size: nodePageSize,
      keyword: nodeKeyword.value,
      status: nodeStatus.value,
      sort_by: 'hostname',
      sort_order: 'asc',
    })
    nodes.value = res.items
    nodeTotal.value = res.total
    await loadNodeMetricColumns()
  } catch (error) {
    ElMessage.error('加载节点列表失败')
  } finally {
    nodesLoading.value = false
  }
}

async function loadTrends() {
  if (!selectedClusterID.value) {
    trendCards.value = defaultTrendCards()
    return
  }
  const clusterID = selectedClusterID.value
  trendsLoading.value = true
  const { start, end, step } = trendWindow(trendRange.value)
  const definitions = activeTrendDefinitions.value
  try {
    const results = await Promise.all(
      definitions.map(async (definition) => {
        const response = await queryMonitoringRange({
          cluster_id: clusterID,
          query: definition.query,
          start,
          end,
          step,
          unit: definition.unit,
        })
        return {
          ...definition,
          points: response.series[0]?.points || [],
          status: response.status,
          message: response.message,
        }
      }),
    )
    trendCards.value = results
  } catch (error) {
    ElMessage.error('加载趋势数据失败')
    trendCards.value = defaultTrendCards('error', '查询失败')
  } finally {
    trendsLoading.value = false
  }
}

function selectCluster(cluster: ClusterItem) {
  selectedClusterID.value = cluster.id
  nodePage.value = 1
  loadMonitoring()
}

async function reloadNodes() {
  nodePage.value = 1
  await loadNodes()
}

function nodeStatusType(value: string) {
  if (value === 'online') return 'success'
  if (value === 'offline') return 'danger'
  if (value === 'maintenance' || value === 'stale') return 'warning'
  return 'info'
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
  const formatted = Math.abs(value) >= 100 ? value.toFixed(0) : Math.abs(value) >= 10 ? value.toFixed(1) : value.toFixed(2)
  return `${formatted}${column.unit || ''}`
}

function isStatusColumn(column: NodeTableMetricColumn) {
  return column.type === 'status' || (!column.unit && (column.key === 'node_up' || column.key === 'up' || column.title === '在线' || column.title === '状态'))
}

async function loadNodeMetricColumns() {
  const nodeIds = nodes.value.map((node) => node.id)
  if (!selectedClusterID.value || !nodeIds.length) {
    nodeMetricColumns.value = []
    nodeMetricRows.value = {}
    return
  }
  try {
    const res = await getClusterNodeTableMetrics(selectedClusterID.value, nodeIds)
    nodeMetricColumns.value = res.columns || []
    nodeMetricRows.value = Object.fromEntries((res.rows || []).map((row) => [row.node_id, row]))
  } catch (error) {
    nodeMetricColumns.value = []
    nodeMetricRows.value = {}
  }
}

function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function defaultTrendCards(status = 'normal', message = ''): TrendCard[] {
  return activeTrendDefinitions.value.map((definition) => ({ ...definition, points: [], status, message }))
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

watch(keyword, () => {
  loadClusters()
})

onMounted(loadClusters)
</script>

<style scoped>
.cluster-select {
  width: 240px;
}

.range-select {
  width: 110px;
}

.monitor-layout {
  display: grid;
  grid-template-columns: minmax(320px, 0.8fr) minmax(0, 1.5fr);
  gap: 16px;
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

.node-monitor-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  margin-top: 14px;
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

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 14px;
}

@media (max-width: 1100px) {
  .monitor-layout {
    grid-template-columns: 1fr;
  }

  .monitor-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .trend-grid {
    grid-template-columns: 1fr;
  }
}
</style>
