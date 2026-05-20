<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">调度任务</h1>
        <p class="page-subtitle">后台同步、缓存预热和周期任务运行状态</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
    </div>

    <div class="stat-grid">
      <div class="stat-card">
        <div class="stat-label">任务数</div>
        <div class="stat-value">{{ tasks.length }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">启用</div>
        <div class="stat-value">{{ enabledCount }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">运行中</div>
        <div class="stat-value">{{ runningCount }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">失败</div>
        <div class="stat-value">{{ failedCount }}</div>
      </div>
    </div>

    <section class="panel">
      <div class="panel-body">
        <el-table :data="tasks" v-loading="loading" border>
          <el-table-column prop="name" label="任务" min-width="170" />
          <el-table-column prop="type" label="类型" min-width="170" />
          <el-table-column label="状态" width="110">
            <template #default="{ row }">
              <el-tag :type="statusType(row.status)">{{ statusText(row.status) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="启用" width="90">
            <template #default="{ row }">
              <el-switch v-model="row.enabled" :loading="savingID === row.id" @change="saveTask(row)" />
            </template>
          </el-table-column>
          <el-table-column label="周期" width="150">
            <template #default="{ row }">
              <el-input-number v-model="row.interval_seconds" :min="30" :max="86400" :step="30" controls-position="right" size="small" @change="saveTask(row)" />
            </template>
          </el-table-column>
          <el-table-column label="最近开始" min-width="170">
            <template #default="{ row }">{{ formatTime(row.last_started_at) }}</template>
          </el-table-column>
          <el-table-column label="最近完成" min-width="170">
            <template #default="{ row }">{{ formatTime(row.last_finished_at) }}</template>
          </el-table-column>
          <el-table-column label="耗时" width="100">
            <template #default="{ row }">{{ formatDuration(row.last_duration_ms) }}</template>
          </el-table-column>
          <el-table-column label="次数" width="110">
            <template #default="{ row }">{{ row.run_count }} / {{ row.fail_count }}</template>
          </el-table-column>
          <el-table-column label="结果" min-width="240" show-overflow-tooltip>
            <template #default="{ row }">{{ row.last_error || row.last_message || '-' }}</template>
          </el-table-column>
          <el-table-column label="操作" width="110" fixed="right">
            <template #default="{ row }">
              <el-button size="small" :loading="runningID === row.id" @click="runNow(row)">执行</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getScheduledTasks, runScheduledTask, updateScheduledTask, type ScheduledTask } from '../api/system'

const loading = ref(false)
const savingID = ref<number>()
const runningID = ref<number>()
const tasks = ref<ScheduledTask[]>([])

const enabledCount = computed(() => tasks.value.filter((item) => item.enabled).length)
const runningCount = computed(() => tasks.value.filter((item) => item.status === 'running').length)
const failedCount = computed(() => tasks.value.filter((item) => item.status === 'failed').length)

async function loadData() {
  loading.value = true
  try {
    const res = await getScheduledTasks()
    tasks.value = res.items
  } catch {
    ElMessage.error('加载调度任务失败')
  } finally {
    loading.value = false
  }
}

async function saveTask(row: ScheduledTask) {
  savingID.value = row.id
  try {
    await updateScheduledTask(row.id, {
      enabled: row.enabled,
      interval_seconds: row.interval_seconds,
      config: row.config || {},
    })
    ElMessage.success('任务已更新')
    await loadData()
  } catch {
    ElMessage.error('更新任务失败')
  } finally {
    savingID.value = undefined
  }
}

async function runNow(row: ScheduledTask) {
  runningID.value = row.id
  try {
    const res = await runScheduledTask(row.id)
    if (res.status === 'error') {
      ElMessage.warning(res.error || '任务执行失败')
    } else {
      ElMessage.success(res.message || '任务已执行')
    }
    await loadData()
  } catch {
    ElMessage.error('执行任务失败')
  } finally {
    runningID.value = undefined
  }
}

function statusType(status: string) {
  if (status === 'success') return 'success'
  if (status === 'running') return 'warning'
  if (status === 'failed') return 'danger'
  return 'info'
}

function statusText(status: string) {
  if (status === 'success') return '成功'
  if (status === 'running') return '运行中'
  if (status === 'failed') return '失败'
  return '空闲'
}

function formatTime(value?: string) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function formatDuration(value: number) {
  if (!value) return '-'
  if (value < 1000) return `${value}ms`
  return `${(value / 1000).toFixed(1)}s`
}

onMounted(loadData)
</script>
