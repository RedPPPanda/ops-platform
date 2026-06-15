<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">配置投影</h1>
        <p class="page-subtitle">查看配置文件到数据库运行态的同步状态</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button :loading="diagnosticsLoading" @click="loadDiagnostics">刷新诊断</el-button>
        <el-button
          v-if="canSync"
          type="primary"
          :icon="RefreshRight"
          :loading="syncingScope === 'all'"
          @click="syncScope('all')"
        >
          同步全部
        </el-button>
      </el-space>
    </div>

    <div class="stat-grid">
      <div class="stat-card">
        <div class="stat-label">配置范围</div>
        <div class="stat-value">{{ items.length }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">已同步</div>
        <div class="stat-value">{{ okCount }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">异常</div>
        <div class="stat-value">{{ errorCount }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">配置项</div>
        <div class="stat-value">{{ itemCount }}</div>
      </div>
      <div class="stat-card">
        <div class="stat-label">诊断</div>
        <div class="diagnostic-status">
          <el-tag :type="diagnosticStatusType">{{ diagnosticStatusText }}</el-tag>
        </div>
      </div>
    </div>

    <section class="panel">
      <div class="panel-body">
        <el-tabs v-model="activeTab">
          <el-tab-pane label="当前状态" name="status">
            <el-table :data="items" v-loading="loading" border>
              <el-table-column label="配置" min-width="170">
                <template #default="{ row }">
                  <div class="projection-title">{{ row.title || row.key }}</div>
                  <div class="projection-key">{{ row.key }}</div>
                </template>
              </el-table-column>
              <el-table-column label="配置目录" min-width="220" show-overflow-tooltip>
                <template #default="{ row }">configs/{{ row.directory || '-' }}</template>
              </el-table-column>
              <el-table-column label="依赖" min-width="220">
                <template #default="{ row }">
                  <div v-if="moduleDependencies(row.key).length" class="dependency-tags">
                    <el-tag
                      v-for="dependency in moduleDependencies(row.key)"
                      :key="dependency"
                      size="small"
                      :type="dependencyStatusType(dependency)"
                    >
                      {{ moduleTitle(dependency) }}
                    </el-tag>
                  </div>
                  <span v-else class="muted-text">无</span>
                </template>
              </el-table-column>
              <el-table-column label="状态" width="120">
                <template #default="{ row }">
                  <el-tag :type="statusType(row.status)">{{ statusText(row.status) }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="配置项" width="100">
                <template #default="{ row }">{{ row.items }}</template>
              </el-table-column>
              <el-table-column label="诊断" width="130">
                <template #default="{ row }">
                  <div class="diagnostic-counts">
                    <el-tag size="small" :type="diagnosticSummary(row.key).errors ? 'danger' : 'success'">
                      错 {{ diagnosticSummary(row.key).errors }}
                    </el-tag>
                    <el-tag size="small" :type="diagnosticSummary(row.key).warnings ? 'warning' : 'success'">
                      警 {{ diagnosticSummary(row.key).warnings }}
                    </el-tag>
                  </div>
                </template>
              </el-table-column>
              <el-table-column label="次数" width="110">
                <template #default="{ row }">{{ row.sync_count || 0 }} / {{ row.fail_count || 0 }}</template>
              </el-table-column>
              <el-table-column label="最近尝试" min-width="170">
                <template #default="{ row }">{{ formatTime(row.last_attempt_at) }}</template>
              </el-table-column>
              <el-table-column label="最近成功" min-width="170">
                <template #default="{ row }">{{ formatTime(row.last_success_at) }}</template>
              </el-table-column>
              <el-table-column label="结果" min-width="260" show-overflow-tooltip>
                <template #default="{ row }">
                  <span :class="{ 'error-text': row.last_error }">{{ row.last_error || '正常' }}</span>
                </template>
              </el-table-column>
              <el-table-column v-if="canSync" label="操作" width="130" fixed="right">
                <template #default="{ row }">
                  <el-button
                    size="small"
                    :loading="syncingScope === syncScopeFor(row.key)"
                    @click="syncScope(syncScopeFor(row.key))"
                  >
                    同步
                  </el-button>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>
          <el-tab-pane label="诊断明细" name="diagnostics">
            <div class="table-toolbar event-toolbar">
              <el-select v-model="diagnosticModule" placeholder="配置范围" clearable class="filter-select">
                <el-option v-for="item in diagnosticSummaries" :key="item.key" :label="item.title || item.key" :value="item.key" />
              </el-select>
              <el-select v-model="diagnosticLevel" placeholder="级别" clearable class="filter-select">
                <el-option label="错误" value="error" />
                <el-option label="警告" value="warning" />
              </el-select>
              <el-button :icon="Refresh" :loading="diagnosticsLoading" @click="loadDiagnostics">刷新诊断</el-button>
            </div>
            <el-table :data="filteredDiagnostics" v-loading="diagnosticsLoading" border>
              <el-table-column label="级别" width="100">
                <template #default="{ row }">
                  <el-tag :type="row.level === 'error' ? 'danger' : 'warning'">{{ row.level === 'error' ? '错误' : '警告' }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="模块" min-width="150">
                <template #default="{ row }">{{ diagnosticTitle(row.module || row.scope) }}</template>
              </el-table-column>
              <el-table-column prop="key" label="配置 Key" min-width="180" show-overflow-tooltip />
              <el-table-column prop="path" label="路径" min-width="160" show-overflow-tooltip />
              <el-table-column prop="message" label="问题" min-width="260" show-overflow-tooltip />
              <el-table-column prop="suggestion" label="建议" min-width="300" show-overflow-tooltip />
            </el-table>
          </el-tab-pane>
          <el-tab-pane label="同步流水" name="events">
            <div class="table-toolbar event-toolbar">
              <el-select v-model="eventKey" placeholder="配置范围" clearable class="filter-select" @change="loadEvents">
                <el-option v-for="item in items" :key="item.key" :label="item.title || item.key" :value="item.key" />
              </el-select>
              <el-select v-model="eventStatus" placeholder="状态" clearable class="filter-select" @change="loadEvents">
                <el-option label="正常" value="ok" />
                <el-option label="异常" value="error" />
              </el-select>
              <el-button :icon="Refresh" :loading="eventsLoading" @click="loadEvents">刷新流水</el-button>
            </div>
            <el-table :data="events" v-loading="eventsLoading" border>
              <el-table-column label="时间" min-width="170">
                <template #default="{ row }">{{ formatTime(row.created_at) }}</template>
              </el-table-column>
              <el-table-column label="配置" min-width="170">
                <template #default="{ row }">
                  <div class="projection-title">{{ row.title || row.key }}</div>
                  <div class="projection-key">{{ row.key }}</div>
                </template>
              </el-table-column>
              <el-table-column label="配置目录" min-width="220" show-overflow-tooltip>
                <template #default="{ row }">configs/{{ row.directory || '-' }}</template>
              </el-table-column>
              <el-table-column label="状态" width="110">
                <template #default="{ row }">
                  <el-tag :type="statusType(row.status)">{{ statusText(row.status) }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="配置项" width="100">
                <template #default="{ row }">{{ row.items }}</template>
              </el-table-column>
              <el-table-column label="结果" min-width="320" show-overflow-tooltip>
                <template #default="{ row }">
                  <span :class="{ 'error-text': row.error }">{{ row.error || '正常' }}</span>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>
        </el-tabs>
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh, RefreshRight } from '@element-plus/icons-vue'
import {
  getConfigDiagnostics,
  getConfigModules,
  getConfigProjectionEvents,
  getConfigProjections,
  syncConfigProjections,
  type ConfigDiagnosticItem,
  type ConfigDiagnosticSummary,
  type ConfigModuleMetadata,
  type ConfigProjectionSyncEvent,
  type ConfigProjectionStatus,
} from '../api/system'
import { useAuthStore } from '../stores/auth'

const authStore = useAuthStore()
const loading = ref(false)
const eventsLoading = ref(false)
const diagnosticsLoading = ref(false)
const syncingScope = ref('')
const activeTab = ref('status')
const eventKey = ref('')
const eventStatus = ref('')
const diagnosticModule = ref('')
const diagnosticLevel = ref('')
const diagnosticStatus = ref('unknown')
const items = ref<ConfigProjectionStatus[]>([])
const modules = ref<ConfigModuleMetadata[]>([])
const events = ref<ConfigProjectionSyncEvent[]>([])
const diagnosticSummaries = ref<ConfigDiagnosticSummary[]>([])
const diagnosticItems = ref<ConfigDiagnosticItem[]>([])

const canSync = computed(() => authStore.hasPermission('system_config_write_sync'))
const okCount = computed(() => items.value.filter((item) => item.status === 'ok').length)
const errorCount = computed(() => items.value.filter((item) => item.status === 'error').length)
const itemCount = computed(() => items.value.reduce((sum, item) => sum + Number(item.items || 0), 0))
const diagnosticStatusType = computed(() => {
  if (diagnosticStatus.value === 'ok') return 'success'
  if (diagnosticStatus.value === 'error') return 'danger'
  if (diagnosticStatus.value === 'warning') return 'warning'
  return 'info'
})
const diagnosticStatusText = computed(() => {
  if (diagnosticStatus.value === 'ok') return '正常'
  if (diagnosticStatus.value === 'error') return '异常'
  if (diagnosticStatus.value === 'warning') return '有警告'
  return '未诊断'
})
const filteredDiagnostics = computed(() => diagnosticItems.value.filter((item) => {
  if (diagnosticModule.value && diagnosticModuleKey(item.module || item.scope) !== diagnosticModule.value) return false
  if (diagnosticLevel.value && item.level !== diagnosticLevel.value) return false
  return true
}))

async function loadData() {
  loading.value = true
  try {
    await loadModules()
    const res = await getConfigProjections()
    items.value = res.items || []
    if (activeTab.value === 'events') await loadEvents()
  } catch {
    ElMessage.error('加载配置投影状态失败')
  } finally {
    loading.value = false
  }
}

async function loadModules() {
  const res = await getConfigModules()
  modules.value = res.items || []
}

async function syncScope(scope: string) {
  syncingScope.value = scope
  try {
    const res = await syncConfigProjections(scope)
    items.value = res.items || []
    await loadEvents()
    ElMessage.success(scope === 'all' ? '已同步全部配置投影' : '已同步配置投影')
  } catch (error: unknown) {
    ElMessage.error(errorMessage(error) || '同步配置投影失败')
  } finally {
    syncingScope.value = ''
  }
}

async function loadEvents() {
  eventsLoading.value = true
  try {
    const res = await getConfigProjectionEvents({
      key: eventKey.value || undefined,
      status: eventStatus.value || undefined,
      limit: 100,
    })
    events.value = res.items || []
  } catch {
    ElMessage.error('加载配置投影流水失败')
  } finally {
    eventsLoading.value = false
  }
}

async function loadDiagnostics() {
  diagnosticsLoading.value = true
  try {
    const res = await getConfigDiagnostics()
    diagnosticStatus.value = res.status || 'unknown'
    diagnosticSummaries.value = res.summaries || []
    diagnosticItems.value = [...(res.errors || []), ...(res.warnings || [])]
    if (res.projections?.length) {
      items.value = res.projections
    }
  } catch {
    ElMessage.error('加载配置诊断失败')
  } finally {
    diagnosticsLoading.value = false
  }
}

function syncScopeFor(key: string) {
  return moduleMeta(key)?.sync_scope || key
}

function diagnosticSummary(key: string) {
  const normalized = diagnosticModuleKey(key)
  return diagnosticSummaries.value.find((item) => item.key === normalized) || { key: normalized, title: normalized, errors: 0, warnings: 0 }
}

function diagnosticModuleKey(key: string) {
  return moduleMeta(key)?.diagnostic_key || normalizeLegacyDiagnosticKey(key)
}

function diagnosticTitle(key: string) {
  const normalized = diagnosticModuleKey(key)
  return diagnosticSummaries.value.find((item) => item.key === normalized)?.title || normalized || '-'
}

function moduleMeta(key: string) {
  return modules.value.find((item) => item.key === key)
}

function moduleDependencies(key: string) {
  return moduleMeta(key)?.dependencies || []
}

function moduleTitle(key: string) {
  return moduleMeta(key)?.title || statusFor(key)?.title || key
}

function statusFor(key: string) {
  return items.value.find((item) => item.key === key)
}

function dependencyStatusType(key: string) {
  const status = statusFor(key)?.status
  if (status === 'ok') return 'success'
  if (status === 'error') return 'danger'
  return 'info'
}

function normalizeLegacyDiagnosticKey(key: string) {
  if (key === 'metric-templates') return 'metric_templates'
  if (key === 'metric-template-bindings') return 'metric_template_bindings'
  if (key === 'platform-variables') return 'platform_variables'
  if (key === 'alert-rules') return 'alert_rules'
  return key
}

function statusType(status: string) {
  if (status === 'ok') return 'success'
  if (status === 'error') return 'danger'
  return 'info'
}

function statusText(status: string) {
  if (status === 'ok') return '正常'
  if (status === 'error') return '异常'
  if (status === 'never_synced') return '未同步'
  return status || '-'
}

function formatTime(value?: string) {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '-'
  return date.toLocaleString()
}

function errorMessage(error: unknown) {
  const response = (error as { response?: { data?: { error?: string } } })?.response
  return response?.data?.error || ''
}

onMounted(async () => {
  await loadData()
  await loadDiagnostics()
  await loadEvents()
})
</script>

<style scoped>
.projection-title {
  color: var(--ops-text);
  font-weight: 650;
}

.projection-key {
  margin-top: 4px;
  color: var(--ops-muted);
  font-size: 12px;
}

.error-text {
  color: #dc2626;
}

.diagnostic-status {
  margin-top: 12px;
}

.diagnostic-counts {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.dependency-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.muted-text {
  color: var(--ops-muted);
}

.event-toolbar {
  margin-bottom: 12px;
  justify-content: flex-start;
}

.filter-select {
  width: 180px;
}
</style>
