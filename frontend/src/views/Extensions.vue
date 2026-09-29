<template>
  <div class="page extension-list-page">
    <div class="page-header">
      <div>
        <h1 class="page-title">扩展平台</h1>
        <p class="page-subtitle">用于统一管理平台扩展的注册、配置、运行、状态、验证和通知生命周期。</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
    </div>

    <el-alert
      title="活动链路保护"
      description="当前页面只提供扩展配置和诊断入口，不提供切换 State、强制发送、重试或重置冷却时间等高风险操作。修改后的配置会在下一轮任务开始时读取。"
      type="info"
      :closable="false"
      show-icon
    />

    <section class="platform-overview">
      <div class="stat-grid overview-grid">
        <div class="stat-card"><div class="stat-label">已注册扩展</div><div class="stat-value">{{ items.length }}</div></div>
        <div class="stat-card"><div class="stat-label">已启用扩展</div><div class="stat-value">{{ enabledCount }}</div></div>
        <div class="stat-card"><div class="stat-label">最近执行异常</div><div class="stat-value" :class="{ 'danger-text': runtimeFailureCount > 0 }">{{ runtimeFailureCount }}</div></div>
        <div class="stat-card"><div class="stat-label">Shadow Blocked</div><div class="stat-value" :class="{ 'danger-text': shadowBlockedCount > 0 }">{{ shadowBlockedCount }}</div></div>
        <div class="stat-card"><div class="stat-label">Notification Failure</div><div class="stat-value" :class="{ 'danger-text': notificationFailureCount > 0 }">{{ notificationFailureCount }}</div></div>
      </div>
    </section>

    <section class="panel">
      <div class="panel-body table-wrap">
        <el-table :data="items" v-loading="loading" border>
          <el-table-column label="扩展" min-width="220" fixed="left">
            <template #default="{ row }">
              <div class="extension-name-cell">
                <strong>{{ row.name }}</strong>
                <span class="muted">{{ row.key }}</span>
              </div>
            </template>
          </el-table-column>
          <el-table-column label="执行绑定 / Cluster" min-width="210">
            <template #default="{ row }">
              <div>{{ row.execution_binding?.kind || '非定时绑定' }}</div>
              <span class="muted">{{ row.execution_binding?.key || row.task_type || '未配置' }} · {{ row.cluster || '全部集群' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="启用" width="90">
            <template #default="{ row }">
              <el-tag :type="row.enabled ? 'success' : 'info'">{{ row.enabled ? '是' : '否' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="执行周期" width="120">
            <template #default="{ row }">{{ formatDuration(row.interval_seconds) }}</template>
          </el-table-column>
          <el-table-column label="最近执行" min-width="180">
            <template #default="{ row }">{{ formatTime(row.runtime.last_finished_at || row.runtime.last_started_at) }}</template>
          </el-table-column>
          <el-table-column label="最近结果" min-width="180">
            <template #default="{ row }">
              <el-tag :type="runtimeStatusType(row.runtime.status)">{{ runtimeStatusText(row.runtime.status) }}</el-tag>
              <span v-if="row.runtime.last_error" class="result-error" :title="row.runtime.last_error">{{ row.runtime.last_error }}</span>
            </template>
          </el-table-column>
          <el-table-column label="活动模式" width="115">
            <template #default="{ row }"><el-tag>{{ row.current_mode }}</el-tag></template>
          </el-table-column>
          <el-table-column label="Shadow Gate" width="130">
            <template #default="{ row }">
              <el-tag v-if="supportsShadow(row)" :type="gateType(row.key)">{{ gateText(row.key) }}</el-tag>
              <span v-else class="muted">不适用</span>
            </template>
          </el-table-column>
          <el-table-column label="通知失败（7天）" width="140">
            <template #default="{ row }">
              <span :class="{ 'danger-text': row.notification_failure_count > 0 }">{{ row.notification_failure_count }}</span>
            </template>
          </el-table-column>
          <el-table-column label="更新时间" min-width="180">
            <template #default="{ row }">{{ formatTime(row.updated_at) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="105" fixed="right">
            <template #default="{ row }">
              <el-button type="primary" link @click="openDetail(row.key)">查看详情</el-button>
            </template>
          </el-table-column>
        </el-table>
        <el-empty v-if="!loading && !items.length" description="暂无可管理扩展" />
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { useRouter } from 'vue-router'
import {
  getExtensionShadowValidation,
  getExtensions,
  type ExtensionPlatformItem,
  type ExtensionShadowValidationResponse,
} from '../api/extensions'
import { formatDurationSeconds } from '../utils/format'

const router = useRouter()
const loading = ref(false)
const items = ref<ExtensionPlatformItem[]>([])
const shadows = ref<Record<string, ExtensionShadowValidationResponse | undefined>>({})

const enabledCount = computed(() => items.value.filter((item) => item.enabled).length)
const runtimeFailureCount = computed(() => items.value.filter((item) => ['failed', 'error'].includes(item.runtime.status)).length)
const shadowBlockedCount = computed(() => items.value.filter((item) => {
  if (!supportsShadow(item)) return false
  const gate = shadows.value[item.key]?.gate
  return Boolean(gate && !gate.no_data && !gate.eligible)
}).length)
const notificationFailureCount = computed(() => items.value.reduce((total, item) => total + Number(item.notification_failure_count || 0), 0))

async function loadData() {
  loading.value = true
  try {
    const response = await getExtensions()
    items.value = response.items || []
    shadows.value = {}
    const entries = await Promise.all(items.value.filter(supportsShadow).map(async (item) => {
      try {
        return [item.key, await getExtensionShadowValidation(item.key)] as const
      } catch {
        return [item.key, undefined] as const
      }
    }))
    shadows.value = Object.fromEntries(entries)
  } catch (error) {
    ElMessage.error(errorMessage(error, '扩展列表加载失败'))
  } finally {
    loading.value = false
  }
}

function openDetail(key: string) {
  router.push(`/extensions/${encodeURIComponent(key)}`)
}

function supportsShadow(item: ExtensionPlatformItem) {
  return Boolean(item.ui?.shadow)
}

function formatTime(value?: string) {
  if (!value) return '-'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString('zh-CN', { hour12: false })
}

function formatDuration(seconds?: number) {
  return seconds && seconds > 0 ? (formatDurationSeconds(seconds) || '-') : '-'
}

function runtimeStatusText(status: string) {
  if (status === 'running') return '运行中'
  if (status === 'success' || status === 'ok') return '成功'
  if (status === 'failed' || status === 'error') return '失败'
  if (!status || status === 'never') return '未执行'
  return status
}

function runtimeStatusType(status: string) {
  if (status === 'running') return 'warning' as const
  if (status === 'failed' || status === 'error') return 'danger' as const
  if (status === 'success' || status === 'ok') return 'success' as const
  return 'info' as const
}

function shadowFor(key: string) {
  return shadows.value[key]
}

function gateText(key: string) {
  const gate = shadowFor(key)?.gate
  if (!gate || gate.no_data) return '无数据'
  return gate.eligible ? 'PASS' : 'BLOCKED'
}

function gateType(key: string) {
  const gate = shadowFor(key)?.gate
  if (!gate || gate.no_data) return 'info' as const
  return gate.eligible ? 'success' as const : 'danger' as const
}

function errorMessage(error: unknown, fallback: string) {
  const response = (error as { response?: { data?: { error?: string } } })?.response
  return response?.data?.error || fallback
}

onMounted(loadData)
</script>

<style scoped>
.table-wrap { overflow-x: auto; }
.platform-overview { margin: 18px 0; }
.overview-grid { grid-template-columns: repeat(5, minmax(0, 1fr)); }
.extension-name-cell { display: grid; gap: 4px; min-width: 0; }
.extension-name-cell strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.muted { color: var(--ops-text-muted); font-size: 12px; }
.result-error { display: block; max-width: 170px; overflow: hidden; margin-top: 4px; color: var(--ops-danger); font-size: 12px; text-overflow: ellipsis; white-space: nowrap; }
.danger-text { color: var(--ops-danger); font-weight: 700; }
@media (max-width: 1100px) { .overview-grid { grid-template-columns: repeat(3, minmax(0, 1fr)); } }
@media (max-width: 900px) { .extension-list-page { min-width: 0; } .overview-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (max-width: 600px) { .overview-grid { grid-template-columns: 1fr; } }
</style>
