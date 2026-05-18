<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">监控</h1>
        <p class="page-subtitle">{{ selectedCluster?.name || '选择集群查看运行状态' }}</p>
      </div>
      <el-space>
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
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import {
  getClusters,
  getClusterMonitoring,
  type ClusterItem,
  type ClusterMonitoringNode,
  type ClusterMonitoringSummary,
} from '../api/assets'

const pageSize = 100
const clustersLoading = ref(false)
const loading = ref(false)
const keyword = ref('')
const clusters = ref<ClusterItem[]>([])
const selectedClusterID = ref<number>()
const monitoring = ref<ClusterMonitoringSummary | null>(null)

const selectedCluster = computed(() => clusters.value.find((item) => item.id === selectedClusterID.value))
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
    return
  }
  loading.value = true
  try {
    monitoring.value = await getClusterMonitoring(selectedClusterID.value)
  } catch (error) {
    ElMessage.error('加载监控数据失败')
  } finally {
    loading.value = false
  }
}

function selectCluster(cluster: ClusterItem) {
  selectedClusterID.value = cluster.id
  loadMonitoring()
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

function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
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

.summary-meta {
  margin-top: 12px;
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
}

.search-input {
  max-width: 260px;
}

@media (max-width: 1100px) {
  .monitor-layout {
    grid-template-columns: 1fr;
  }

  .monitor-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}
</style>
