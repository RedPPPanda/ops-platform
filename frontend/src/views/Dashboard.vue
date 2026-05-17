<template>
  <div>
    <el-row :gutter="16">
      <el-col :span="6">
        <el-card>
          <div class="card-title">节点数量</div>
          <div class="card-value">0</div>
        </el-card>
      </el-col>

      <el-col :span="6">
        <el-card>
          <div class="card-title">运行任务</div>
          <div class="card-value">0</div>
        </el-card>
      </el-col>

      <el-col :span="6">
        <el-card>
          <div class="card-title">当前告警</div>
          <div class="card-value">0</div>
        </el-card>
      </el-col>

      <el-col :span="6">
        <el-card>
          <div class="card-title">在线 Agent</div>
          <div class="card-value">0</div>
        </el-card>
      </el-col>
    </el-row>

    <el-card class="mt">
      <template #header>平台状态</template>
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
    </el-card>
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
.card-title {
  color: #6b7280;
  font-size: 14px;
}

.card-value {
  font-size: 28px;
  font-weight: bold;
  margin-top: 8px;
}

.mt {
  margin-top: 16px;
}

.error-text {
  color: #dc2626;
  margin-left: 8px;
}
</style>
