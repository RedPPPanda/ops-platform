<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">{{ node?.hostname || '节点详情' }}</h1>
        <p class="page-subtitle">{{ node?.cluster?.name || '-' }}</p>
      </div>
      <el-space>
        <el-button :icon="ArrowLeft" @click="goBack">返回</el-button>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
      </el-space>
    </div>

    <div class="stat-grid">
      <div class="stat-card">
        <div class="stat-label">状态</div>
        <div class="status-value">
          <el-tag :type="nodeStatusType(currentStatus)">{{ currentStatus }}</el-tag>
        </div>
      </div>
      <div class="stat-card">
        <div class="stat-label">最近观测</div>
        <div class="stat-text">{{ formatTime(statusSnapshot?.observed_at || node?.last_observed_at) }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">角色</div>
        <div class="stat-text">{{ node?.role || '-' }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">来源</div>
        <div class="stat-text">{{ statusSnapshot?.source || '-' }}</div>
      </div>
    </div>

    <section class="panel panel-body">
      <div class="panel-title">基础信息</div>
      <dl class="info-grid">
        <div><dt>主机名</dt><dd>{{ node?.hostname || '-' }}</dd></div>
        <div><dt>集群</dt><dd>{{ node?.cluster?.name || node?.cluster_id || '-' }}</dd></div>
        <div><dt>管理 IP</dt><dd>{{ node?.management_ip || '-' }}</dd></div>
        <div><dt>业务 IP</dt><dd>{{ node?.service_ip || '-' }}</dd></div>
        <div><dt>角色</dt><dd>{{ node?.role || '-' }}</dd></div>
        <div><dt>系统</dt><dd>{{ node?.os || '-' }}</dd></div>
        <div><dt>内核</dt><dd>{{ node?.kernel || '-' }}</dd></div>
        <div><dt>架构</dt><dd>{{ node?.arch || '-' }}</dd></div>
        <div><dt>CPU 核数</dt><dd>{{ node?.cpu_core_count || '-' }}</dd></div>
        <div><dt>内存 GB</dt><dd>{{ node?.memory_gb || '-' }}</dd></div>
        <div><dt>GPU</dt><dd>{{ node?.gpu_count || '-' }}</dd></div>
        <div><dt>最近观测</dt><dd>{{ formatTime(node?.last_observed_at) }}</dd></div>
        <div><dt>说明</dt><dd>{{ node?.description || '-' }}</dd></div>
      </dl>
    </section>

    <section class="panel panel-body">
      <div class="panel-title">状态快照</div>
      <dl class="info-grid">
        <div><dt>来源</dt><dd>{{ statusSnapshot?.source || '-' }}</dd></div>
        <div><dt>观测时间</dt><dd>{{ formatTime(statusSnapshot?.observed_at) }}</dd></div>
        <div><dt>状态</dt><dd>{{ currentStatus }}</dd></div>
        <div><dt>摘要</dt><dd>{{ statusSnapshot?.message || '-' }}</dd></div>
      </dl>
    </section>

    <section class="panel panel-body">
      <div class="panel-title">指标面板</div>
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
      <div class="metric-cache-meta">
        <span>缓存命中：{{ metricsSummary?.cache_hit ? '是' : '否' }}</span>
        <span>缓存：{{ metricsSummary?.cache_key || '-' }}</span>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Refresh } from '@element-plus/icons-vue'
import {
  getNode,
  getNodeMetrics,
  getNodeStatus,
  type NodeItem,
  type NodeMetricPanel,
  type NodeMetricsResponse,
  type NodeStatusSnapshot,
} from '../api/assets'

const route = useRoute()
const router = useRouter()
const nodeID = Number(route.params.id)

const loading = ref(false)
const node = ref<NodeItem | null>(null)
const statusSnapshot = ref<NodeStatusSnapshot | null>(null)
const metricsSummary = ref<NodeMetricsResponse | null>(null)
const metricPanels = ref<NodeMetricPanel[]>([])
const currentStatus = computed(() => statusSnapshot.value?.status || node.value?.status || '-')

async function loadData() {
  loading.value = true
  try {
    const [nodeRes, statusRes, metricsRes] = await Promise.all([getNode(nodeID), getNodeStatus(nodeID), getNodeMetrics(nodeID)])
    node.value = nodeRes
    statusSnapshot.value = statusRes
    metricsSummary.value = metricsRes
    metricPanels.value = metricsRes.panels || []
  } catch (error) {
    ElMessage.error('加载节点详情失败')
  } finally {
    loading.value = false
  }
}

function goBack() {
  if (node.value?.cluster_id) {
    router.push(`/assets/clusters/${node.value.cluster_id}`)
    return
  }
  router.push('/assets')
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

function isStatusPanel(panel: NodeMetricPanel) {
  return panel.type === 'status' || (!panel.unit && (panel.key === 'node_up' || panel.key === 'up' || panel.title === '在线' || panel.title === '状态'))
}

function formatMetricPanelValue(panel: NodeMetricPanel) {
  if (isStatusPanel(panel)) {
    if (typeof panel.value !== 'number' || !Number.isFinite(panel.value)) return '-'
    return panel.value > 0 ? '在线' : '离线'
  }
  return formatMetricValue(panel.value)
}

function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

onMounted(loadData)
</script>

<style scoped>
.status-value {
  margin-top: 12px;
}

.stat-text {
  margin-top: 12px;
  color: var(--ops-text);
  font-size: 16px;
  font-weight: 650;
  line-height: 1.35;
  word-break: break-word;
}

.panel-title {
  color: var(--ops-text);
  font-size: 15px;
  font-weight: 650;
  margin-bottom: 14px;
}

.info-grid {
  margin: 0;
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px 24px;
}

.info-grid div {
  display: grid;
  grid-template-columns: 96px minmax(0, 1fr);
  gap: 12px;
}

.info-grid dt {
  color: var(--ops-text-muted);
}

.info-grid dd {
  margin: 0;
  color: var(--ops-text);
  min-width: 0;
}

.metric-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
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

.metric-cache-meta {
  margin-top: 12px;
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  color: var(--ops-text-muted);
  font-size: 13px;
}

@media (max-width: 900px) {
  .info-grid {
    grid-template-columns: 1fr;
  }

  .metric-grid {
    grid-template-columns: 1fr;
  }
}
</style>
