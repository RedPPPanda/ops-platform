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

  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Refresh } from '@element-plus/icons-vue'
import {
  getNode,
  type NodeItem,
} from '../api/assets'

const route = useRoute()
const router = useRouter()
const nodeID = Number(route.params.id)

const loading = ref(false)
const node = ref<NodeItem | null>(null)
const currentStatus = computed(() => node.value?.status || '-')

async function loadData() {
  loading.value = true
  try {
    const nodeRes = await getNode(nodeID)
    node.value = nodeRes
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

@media (max-width: 900px) {
  .info-grid {
    grid-template-columns: 1fr;
  }
}
</style>
