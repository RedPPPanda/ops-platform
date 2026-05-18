<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">{{ detail?.cluster.name || '集群详情' }}</h1>
        <p class="page-subtitle">{{ detail?.cluster.code || '-' }}</p>
      </div>
      <el-space>
        <el-button :icon="ArrowLeft" @click="router.push('/assets')">返回</el-button>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
      </el-space>
    </div>

    <div class="stat-grid">
      <div class="stat-card">
        <div class="stat-label">节点数</div>
        <div class="stat-value">{{ detail?.capacity.node_count ?? 0 }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">在线节点</div>
        <div class="stat-value">{{ statusCount('online') }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">异常节点</div>
        <div class="stat-value">{{ abnormalNodeCount }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">指标告警</div>
        <div class="stat-value">{{ monitoring?.metric_alerts.length ?? 0 }}</div>
      </div>
    </div>

    <section class="panel panel-body">
      <div class="panel-title">运行概览</div>
      <div v-if="metricPanels.length" class="metric-grid">
        <div v-for="panel in metricPanels" :key="panel.key" class="metric-card">
          <div class="metric-header">
            <span>{{ panel.title }}</span>
            <el-tag size="small" :type="metricStatusType(panel.status)">{{ panel.status }}</el-tag>
          </div>
          <div class="metric-value">
            {{ formatMetricPanelValue(panel) }}<span v-if="panel.unit && !isStatusPanel(panel)" class="metric-unit">{{ panel.unit }}</span>
          </div>
          <div class="metric-meta">{{ panel.message || formatTime(panel.observed_at) }}</div>
        </div>
      </div>
      <el-empty v-else description="暂无指标" :image-size="80" />
      <div class="summary-meta">
        <span>来源：{{ metricsSummary?.source || '-' }}</span>
        <span>缓存命中：{{ metricsSummary?.cache_hit ? '是' : '否' }}</span>
        <span>缓存：{{ metricsSummary?.cache_key || '-' }}</span>
        <span>观测时间：{{ formatTime(metricsSummary?.observed_at) }}</span>
      </div>
    </section>

    <section class="panel panel-body">
      <div class="panel-heading">
        <div>
          <div class="panel-title compact-title">监控异常</div>
          <div class="panel-subtitle">基于节点状态、观测时效和可配置监控规则</div>
        </div>
        <el-tag :type="monitoringLevel.type">{{ monitoringLevel.text }}</el-tag>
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
            <el-table-column label="操作" width="90">
              <template #default="{ row }">
                <el-button size="small" @click="router.push(`/assets/nodes/${row.id}`)">详情</el-button>
              </template>
            </el-table-column>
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
    </section>

    <div class="detail-grid">
      <section class="panel panel-body">
        <div class="panel-title">基础信息</div>
        <dl class="info-list">
          <div><dt>类型</dt><dd>{{ detail?.cluster.type || '-' }}</dd></div>
          <div><dt>环境</dt><dd>{{ detail?.cluster.environment || '-' }}</dd></div>
          <div><dt>状态</dt><dd><el-tag :type="detail?.cluster.status === 'active' ? 'success' : 'info'">{{ detail?.cluster.status || '-' }}</el-tag></dd></div>
          <div><dt>数据源</dt><dd>{{ detail?.cluster.data_source_type || '-' }}</dd></div>
          <div><dt>说明</dt><dd>{{ detail?.cluster.description || '-' }}</dd></div>
        </dl>
      </section>

      <section class="panel panel-body">
        <div class="panel-title">状态分布</div>
        <div class="tag-group">
          <el-tag v-for="item in statusItems" :key="item.status" :type="nodeStatusType(item.status)">
            {{ item.status || 'unknown' }} {{ item.count }}
          </el-tag>
          <span v-if="!statusItems.length" class="muted">无数据</span>
        </div>
        <div class="summary-meta">
          <span>来源：{{ statusSummary?.source || '-' }}</span>
          <span>观测时间：{{ formatTime(statusSummary?.observed_at) }}</span>
        </div>
        <div class="role-list">
          <div v-for="item in detail?.role_counts" :key="item.role || 'empty'">
            <span>{{ item.role || '-' }}</span>
            <strong>{{ item.count }}</strong>
          </div>
        </div>
      </section>
    </div>

    <section class="panel">
      <div class="table-toolbar node-toolbar">
        <el-input v-model="keyword" placeholder="搜索主机名/IP" clearable class="search-input" />
        <el-select v-model="status" placeholder="状态" clearable class="filter-select">
          <el-option label="online" value="online" />
          <el-option label="offline" value="offline" />
          <el-option label="unknown" value="unknown" />
          <el-option label="maintenance" value="maintenance" />
        </el-select>
      </div>
      <div class="panel-body">
        <el-table :data="nodes" v-loading="loading" border @sort-change="handleNodeSortChange">
          <el-table-column prop="hostname" label="主机名" min-width="170" sortable="custom" />
          <el-table-column prop="management_ip" label="管理 IP" min-width="140" />
          <el-table-column prop="role" label="角色" width="110" sortable="custom" />
          <el-table-column prop="status" label="状态" width="110" sortable="custom">
            <template #default="{ row }">
              <el-tag :type="nodeStatusType(row.status)">{{ row.status }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column v-for="column in tableMetricColumns" :key="column.key" :label="column.title" min-width="120">
            <template #default="{ row }">{{ formatTableMetric(row.id, column) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="90" fixed="right">
            <template #default="{ row }">
              <el-button size="small" @click="router.push(`/assets/nodes/${row.id}`)">详情</el-button>
            </template>
          </el-table-column>
        </el-table>
        <div class="pagination">
          <el-pagination
            background
            layout="prev, pager, next"
            :total="total"
            :page-size="pageSize"
            v-model:current-page="page"
            @current-change="loadNodes"
          />
        </div>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Refresh } from '@element-plus/icons-vue'
import {
  getCluster,
  getClusterMetrics,
  getClusterNodes,
  getClusterNodeTableMetrics,
  getClusterMonitoring,
  getClusterStatus,
  type ClusterDetail,
  type ClusterMonitoringNode,
  type ClusterMonitoringSummary,
  type ClusterMetricsResponse,
  type ClusterStatusSummary,
  type NodeMetricPanel,
  type NodeTableMetricColumn,
  type NodeTableMetricRow,
  type NodeItem,
} from '../api/assets'

const route = useRoute()
const router = useRouter()
const clusterID = Number(route.params.id)
const pageSize = 20

const loading = ref(false)
const detail = ref<ClusterDetail | null>(null)
const statusSummary = ref<ClusterStatusSummary | null>(null)
const metricsSummary = ref<ClusterMetricsResponse | null>(null)
const monitoring = ref<ClusterMonitoringSummary | null>(null)
const metricPanels = ref<NodeMetricPanel[]>([])
const tableMetricColumns = ref<NodeTableMetricColumn[]>([])
const tableMetricRows = ref<Record<number, NodeTableMetricRow>>({})
const nodes = ref<NodeItem[]>([])
const total = ref(0)
const page = ref(1)
const keyword = ref('')
const status = ref('')
const sortBy = ref('hostname')
const sortOrder = ref<'asc' | 'desc'>('asc')
const statusItems = computed(() => statusSummary.value?.status_counts || detail.value?.status_counts || [])
const abnormalNodeCount = computed(() => {
  const current = monitoring.value
  if (!current) return 0
  return current.offline_nodes.length + current.stale_nodes.length + current.unknown_nodes.length + current.old_observed_nodes.length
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

function statusCount(statusName: string) {
  return statusItems.value.find((item) => item.status === statusName)?.count || 0
}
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

async function loadData() {
  loading.value = true
  try {
    const [clusterRes, statusRes, metricsRes, monitoringRes] = await Promise.all([
      getCluster(clusterID),
      getClusterStatus(clusterID),
      getClusterMetrics(clusterID),
      getClusterMonitoring(clusterID),
      loadNodes(),
    ])
    detail.value = clusterRes
    statusSummary.value = statusRes
    metricsSummary.value = metricsRes
    monitoring.value = monitoringRes
    metricPanels.value = metricsRes.panels || []
  } catch (error) {
    ElMessage.error('加载集群详情失败')
  } finally {
    loading.value = false
  }
}

async function loadNodes() {
  const res = await getClusterNodes(clusterID, {
    page: page.value,
    page_size: pageSize,
    keyword: keyword.value,
    status: status.value,
    sort_by: sortBy.value,
    sort_order: sortOrder.value,
  })
  nodes.value = res.items
  total.value = res.total
  await loadNodeTableMetrics()
}

function nodeStatusType(value: string) {
  if (value === 'online') return 'success'
  if (value === 'offline') return 'danger'
  if (value === 'maintenance' || value === 'stale') return 'warning'
  return 'info'
}

function metricStatusType(value: string) {
  if (value === 'normal') return 'success'
  if (value === 'no_data') return 'warning'
  if (value === 'error') return 'danger'
  return 'info'
}

function formatMetricValue(value?: number) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  if (Math.abs(value) >= 100) return value.toFixed(0)
  if (Math.abs(value) >= 10) return value.toFixed(1)
  return value.toFixed(2)
}

function formatMetricPanelValue(panel: NodeMetricPanel) {
  if (isStatusPanel(panel)) {
    if (typeof panel.value !== 'number' || !Number.isFinite(panel.value)) return '-'
    return panel.value > 0 ? '在线' : '离线'
  }
  return formatMetricValue(panel.value)
}

function isStatusPanel(panel: NodeMetricPanel) {
  return panel.type === 'status' || (!panel.unit && (panel.key === 'node_up' || panel.key === 'up' || panel.title === '在线' || panel.title === '状态'))
}

function nodeTableMetric(nodeID: number, key: string) {
  return tableMetricRows.value[nodeID]?.values[key]
}

function formatTableMetric(nodeID: number, column: NodeTableMetricColumn) {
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

async function loadNodeTableMetrics() {
  const nodeIds = nodes.value.map((node) => node.id)
  if (!nodeIds.length) {
    tableMetricColumns.value = []
    tableMetricRows.value = {}
    return
  }
  try {
    const res = await getClusterNodeTableMetrics(clusterID, nodeIds)
    tableMetricColumns.value = res.columns || []
    tableMetricRows.value = Object.fromEntries((res.rows || []).map((row) => [row.node_id, row]))
  } catch (error) {
    tableMetricColumns.value = []
    tableMetricRows.value = {}
  }
}

function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function handleNodeSortChange(event: { prop?: string; order?: string | null }) {
  const propMap: Record<string, string> = {
    hostname: 'hostname',
    role: 'role',
    status: 'status',
  }
  sortBy.value = propMap[event.prop || ''] || 'hostname'
  sortOrder.value = event.order === 'descending' ? 'desc' : 'asc'
  page.value = 1
  loadNodes().catch(() => ElMessage.error('加载节点失败'))
}

watch([keyword, status], () => {
  page.value = 1
  loadNodes().catch(() => ElMessage.error('加载节点失败'))
})

onMounted(loadData)
</script>

<style scoped>
.detail-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
  gap: 16px;
}

.panel-title {
  color: var(--ops-text);
  font-size: 15px;
  font-weight: 650;
  margin-bottom: 14px;
}

.compact-title {
  margin-bottom: 4px;
}

.panel-heading {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 14px;
}

.panel-subtitle {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.info-list {
  margin: 0;
  display: grid;
  gap: 12px;
}

.info-list div {
  display: grid;
  grid-template-columns: 96px minmax(0, 1fr);
  gap: 12px;
}

.info-list dt {
  color: var(--ops-text-muted);
}

.info-list dd {
  margin: 0;
  color: var(--ops-text);
  min-width: 0;
}

.tag-group {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.role-list {
  margin-top: 16px;
  display: grid;
  gap: 10px;
}

.summary-meta {
  margin-top: 12px;
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.metric-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}

.metric-card {
  border: 1px solid var(--ops-border);
  border-radius: 8px;
  padding: 14px;
  min-height: 120px;
}

.metric-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.metric-value {
  margin-top: 18px;
  color: var(--ops-text);
  font-size: 30px;
  font-weight: 700;
  line-height: 1;
}

.metric-unit {
  margin-left: 6px;
  color: var(--ops-text-muted);
  font-size: 14px;
  font-weight: 500;
}

.metric-meta {
  margin-top: 12px;
  color: var(--ops-text-muted);
  font-size: 12px;
  min-height: 18px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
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

.role-list div {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  color: var(--ops-text-muted);
}

.role-list strong {
  color: var(--ops-text);
}

.node-toolbar {
  flex-wrap: wrap;
  justify-content: flex-start;
}

.search-input {
  max-width: 260px;
}

.filter-select {
  width: 160px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}

@media (max-width: 900px) {
  .detail-grid {
    grid-template-columns: 1fr;
  }

  .metric-grid {
    grid-template-columns: 1fr;
  }

  .monitor-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
