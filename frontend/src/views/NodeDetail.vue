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
        <div class="stat-text">{{ formatTime(node?.last_observed_at) }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">角色</div>
        <div class="stat-text">{{ node?.role || '-' }}</div>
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
      <div class="panel-title">监控详情</div>
      <div v-if="metrics.length === 0" class="empty-text">暂无监控数据</div>
      <div v-else class="metric-grid">
        <div v-for="item in metrics" :key="item.key" class="metric-tile">
          <div class="metric-label">{{ item.title || item.key }}</div>
          <div class="metric-value" :class="{ muted: item.status !== 'normal' }">
            {{ metricValue(item) }}
          </div>
          <div v-if="item.status !== 'normal'" class="metric-message">{{ item.message || item.status }}</div>
        </div>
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
  type NodeMetricPanel,
  type NodeItem,
} from '../api/assets'

const route = useRoute()
const router = useRouter()
const nodeID = Number(route.params.id)

const loading = ref(false)
const node = ref<NodeItem | null>(null)
const metrics = ref<NodeMetricPanel[]>([])
const currentStatus = computed(() => node.value?.status || '-')

async function loadData() {
  loading.value = true
  try {
    const [nodeRes, metricRes] = await Promise.all([
      getNode(nodeID),
      getNodeMetrics(nodeID),
    ])
    node.value = nodeRes
    metrics.value = metricRes.panels || []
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

function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function metricValue(item: NodeMetricPanel) {
  if (item.status !== 'normal' || item.value === undefined || item.value === null || Number.isNaN(item.value)) {
    return '-'
  }
  if (item.type === 'status') {
    return item.value > 0 ? '正常' : '异常'
  }
  if (item.unit === '%') return `${item.value.toFixed(1)}%`
  if (item.unit === 'B' || item.unit === 'B/s') {
    return `${formatBytes(item.value)}${item.unit === 'B/s' ? '/s' : ''}`
  }
  if (item.unit) return `${formatNumber(item.value)} ${item.unit}`
  return formatNumber(item.value)
}

function formatNumber(value: number) {
  if (Math.abs(value) >= 100) return value.toFixed(0)
  if (Math.abs(value) >= 10) return value.toFixed(1)
  return value.toFixed(2)
}

function formatBytes(value: number) {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']
  let next = Math.abs(value)
  let index = 0
  while (next >= 1024 && index < units.length - 1) {
    next /= 1024
    index += 1
  }
  const signed = value < 0 ? -next : next
  return `${formatNumber(signed)} ${units[index]}`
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
  grid-template-columns: repeat(auto-fill, minmax(160px, 1fr));
  gap: 12px;
}

.metric-tile {
  border: 1px solid var(--ops-border);
  border-radius: 8px;
  padding: 12px;
  min-height: 86px;
  background: var(--ops-surface);
}

.metric-label {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.metric-value {
  margin-top: 10px;
  color: var(--ops-text);
  font-size: 20px;
  font-weight: 700;
  line-height: 1.2;
  word-break: break-word;
}

.metric-value.muted {
  color: var(--ops-text-muted);
}

.metric-message,
.empty-text {
  margin-top: 8px;
  color: var(--ops-text-muted);
  font-size: 12px;
}

@media (max-width: 900px) {
  .info-grid {
    grid-template-columns: 1fr;
  }
}
</style>
