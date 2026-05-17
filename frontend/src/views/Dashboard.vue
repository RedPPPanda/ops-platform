<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">仪表盘</h1>
        <p class="page-subtitle">只读运维平台基线状态</p>
      </div>
    </div>

    <div class="stat-grid">
      <div class="stat-card">
        <div class="stat-label">集群数量</div>
        <div class="stat-value">{{ overview?.cluster_count ?? 0 }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">节点数量</div>
        <div class="stat-value">{{ overview?.capacity.node_count ?? 0 }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">在线节点</div>
        <div class="stat-value">{{ statusCount('online') }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">异常节点</div>
        <div class="stat-value">{{ statusCount('offline') + statusCount('stale') }}</div>
      </div>
    </div>

    <div class="stat-grid">
      <div class="stat-card">
        <div class="stat-label">登记 CPU 核数</div>
        <div class="stat-value resource-value">{{ registeredValue(overview?.capacity.cpu_core, '核') }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">登记内存</div>
        <div class="stat-value resource-value">{{ registeredValue(overview?.capacity.memory_gb, 'GB') }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">登记 GPU</div>
        <div class="stat-value resource-value">{{ registeredValue(overview?.capacity.gpu_count, '块') }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">数据来源</div>
        <div class="stat-value resource-value">{{ overview?.source || '-' }}</div>
      </div>
    </div>

    <div class="panel">
      <div class="table-toolbar">
        <strong>平台状态</strong>
        <el-tag type="info">Read Only</el-tag>
      </div>
      <div class="panel-body">
        <el-alert
          title="当前安全基线为只读平台，Redis 仅作为缓存加速；缓存不可用时接口应降级到数据库或 Prometheus 查询。"
          type="warning"
          show-icon
          :closable="false"
          class="security-alert"
        />
      <el-skeleton v-if="loading" :rows="3" animated />
      <el-alert
        v-else-if="loadError"
        :title="loadError"
        type="error"
        show-icon
        :closable="false"
      />
      <el-descriptions v-else :column="1" border>
        <el-descriptions-item label="后端服务">
          <el-tag :type="health?.status === 'ok' ? 'success' : 'warning'">
            {{ health?.status }}
          </el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="PostgreSQL">
          <el-tag :type="componentTagType(health?.postgres.status)">
            {{ health?.postgres.status }}
          </el-tag>
          <span v-if="health?.postgres.error" class="error-text">
            {{ health.postgres.error }}
          </span>
        </el-descriptions-item>
        <el-descriptions-item label="Redis 缓存">
          <el-tag :type="componentTagType(health?.redis.status)">
            {{ health?.redis.status }}
          </el-tag>
          <span v-if="health?.redis.error" class="error-text">
            {{ health.redis.error }}
          </span>
        </el-descriptions-item>
        <el-descriptions-item label="资产概览">
          {{ overview?.capacity.node_count ?? 0 }} 个节点，{{ overview?.cluster_count ?? 0 }} 个集群
        </el-descriptions-item>
      </el-descriptions>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { getHealth, getSystemOverview, type HealthStatus, type SystemOverview } from '../api/system'

const loading = ref(true)
const loadError = ref('')
const health = ref<HealthStatus | null>(null)
const overview = ref<SystemOverview | null>(null)

function componentTagType(status?: string) {
  if (status === 'ok') {
    return 'success'
  }

  if (status === 'not_initialized') {
    return 'warning'
  }

  return 'danger'
}

function statusCount(status: string) {
  return overview.value?.status_counts.find((item) => item.status === status)?.count || 0
}

function registeredValue(value?: number, unit = '') {
  if (!value) return '未登记'
  return `${value}${unit}`
}

onMounted(async () => {
  try {
    const [healthRes, overviewRes] = await Promise.all([getHealth(), getSystemOverview()])
    health.value = healthRes
    overview.value = overviewRes
  } catch (error) {
    loadError.value = '无法获取平台状态，请检查后端服务是否启动。'
  } finally {
    loading.value = false
  }
})
</script>

<style scoped>
.error-text {
  color: #dc2626;
  margin-left: 8px;
}

.security-alert {
  margin-bottom: 16px;
}

.resource-value {
  font-size: 24px;
}
</style>
