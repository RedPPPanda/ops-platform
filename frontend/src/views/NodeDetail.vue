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
        <div class="stat-label">CPU 核数</div>
        <div class="stat-value">{{ node?.cpu_core_count ?? 0 }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">内存 GB</div>
        <div class="stat-value">{{ node?.memory_gb ?? 0 }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">GPU</div>
        <div class="stat-value">{{ node?.gpu_count ?? 0 }}</div>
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
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { ArrowLeft, Refresh } from '@element-plus/icons-vue'
import { getNode, getNodeStatus, type NodeItem, type NodeStatusSnapshot } from '../api/assets'

const route = useRoute()
const router = useRouter()
const nodeID = Number(route.params.id)

const loading = ref(false)
const node = ref<NodeItem | null>(null)
const statusSnapshot = ref<NodeStatusSnapshot | null>(null)
const currentStatus = computed(() => statusSnapshot.value?.status || node.value?.status || '-')

async function loadData() {
  loading.value = true
  try {
    const [nodeRes, statusRes] = await Promise.all([getNode(nodeID), getNodeStatus(nodeID)])
    node.value = nodeRes
    statusSnapshot.value = statusRes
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
  if (value === 'maintenance') return 'warning'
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
