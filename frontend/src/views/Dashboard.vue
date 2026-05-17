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
        <div class="stat-label">节点数量</div>
        <div class="stat-value">0</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">运行任务</div>
        <div class="stat-value">0</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">当前告警</div>
        <div class="stat-value">0</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">在线 Agent</div>
        <div class="stat-value">0</div>
      </div>
    </div>

    <div class="panel">
      <div class="table-toolbar">
        <strong>平台状态</strong>
        <el-tag type="info">Read Only</el-tag>
      </div>
      <div class="panel-body">
        <el-alert
          title="当前安全基线为只读平台，暂不开放集群管理节点命令执行能力。"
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
        <el-descriptions-item label="Redis">
          <el-tag :type="componentTagType(health?.redis.status)">
            {{ health?.redis.status }}
          </el-tag>
          <span v-if="health?.redis.error" class="error-text">
            {{ health.redis.error }}
          </span>
        </el-descriptions-item>
      </el-descriptions>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { getHealth, type HealthStatus } from '../api/system'

const loading = ref(true)
const loadError = ref('')
const health = ref<HealthStatus | null>(null)

function componentTagType(status?: string) {
  if (status === 'ok') {
    return 'success'
  }

  if (status === 'not_initialized') {
    return 'warning'
  }

  return 'danger'
}

onMounted(async () => {
  try {
    health.value = await getHealth()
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
</style>
