<template>
  <div class="user-login-page">
    <div class="page-header">
      <div>
        <h2>用户登录审计</h2>
        <p>汇总登录节点会话、最近登录时间和长期未登录用户状态。</p>
      </div>
      <div class="filters">
        <el-select v-model="clusterID" clearable filterable placeholder="全部集群" class="cluster-select" @change="reload">
          <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name || cluster.code" :value="cluster.id" />
        </el-select>
        <el-button :loading="loading" @click="reload">刷新</el-button>
      </div>
    </div>

    <div class="summary-grid">
      <div v-for="item in summaryCards" :key="item.key" class="summary-card">
        <span>{{ item.label }}</span>
        <strong>{{ item.value }}</strong>
      </div>
    </div>

    <el-tabs v-model="activeTab" class="audit-tabs" @tab-change="handleTabChange">
      <el-tab-pane label="用户状态" name="users">
        <div class="table-toolbar">
          <el-select v-model="status" clearable placeholder="全部状态" class="status-select" @change="loadSnapshots">
            <el-option label="在线" value="online" />
            <el-option label="近期登录" value="recent" />
            <el-option label="长期未登录" value="inactive" />
            <el-option label="无登录记录" value="no_record" />
          </el-select>
          <el-input v-model="keyword" clearable placeholder="搜索用户、来源或登录节点" />
          <el-button @click="loadSnapshots">查询</el-button>
        </div>

        <el-table v-loading="loading" :data="snapshots" border height="560" @sort-change="handleSnapshotSort">
          <el-table-column prop="username" label="用户" min-width="150" sortable="custom">
            <template #default="{ row }">
              <el-button link type="primary" @click="openUserSessions(row.username)">{{ row.username }}</el-button>
            </template>
          </el-table-column>
          <el-table-column prop="status" label="状态" width="120" sortable="custom">
            <template #default="{ row }">
              <el-tag :type="statusTagType(row.status)" effect="light">{{ statusText(row.status) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="current_sessions" label="当前会话" width="120" sortable="custom" />
          <el-table-column prop="last_login_at" label="最近登录" min-width="180" sortable="custom">
            <template #default="{ row }">{{ formatTime(row.last_login_at) }}</template>
          </el-table-column>
          <el-table-column prop="days_since_last_login" label="未登录天数" width="130" sortable="custom">
            <template #default="{ row }">{{ formatDays(row.days_since_last_login) }}</template>
          </el-table-column>
          <el-table-column prop="login_nodes" label="登录节点" min-width="180" show-overflow-tooltip>
            <template #default="{ row }">{{ row.login_nodes || '-' }}</template>
          </el-table-column>
          <el-table-column prop="known_from" label="用户来源" min-width="180" show-overflow-tooltip>
            <template #default="{ row }">{{ sourceText(row.known_from) }}</template>
          </el-table-column>
          <el-table-column prop="observed_at" label="采集时间" min-width="180">
            <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
          </el-table-column>
          <el-table-column prop="status_message" label="说明" min-width="260" show-overflow-tooltip />
        </el-table>

        <el-pagination
          v-model:current-page="snapshotPage"
          v-model:page-size="pageSize"
          class="pagination"
          layout="total, sizes, prev, pager, next"
          :total="snapshotTotal"
          :page-sizes="[20, 50, 100]"
          @current-change="loadSnapshots"
          @size-change="loadSnapshots"
        />
      </el-tab-pane>

      <el-tab-pane label="当前会话" name="sessions">
        <div class="table-toolbar">
          <el-input v-model="sessionKeyword" clearable placeholder="搜索用户、登录节点、来源或 TTY" />
          <el-button @click="loadSessions">查询</el-button>
          <el-button v-if="sessionUser" text @click="clearSessionUser">清除用户过滤：{{ sessionUser }}</el-button>
        </div>

        <el-table v-loading="loadingSessions" :data="sessions" border height="560">
          <el-table-column prop="username" label="用户" min-width="150" />
          <el-table-column prop="instance" label="登录节点" min-width="170" />
          <el-table-column prop="tty" label="TTY" min-width="120" />
          <el-table-column prop="source" label="来源" min-width="180" show-overflow-tooltip>
            <template #default="{ row }">{{ row.source || '-' }}</template>
          </el-table-column>
          <el-table-column prop="start_at" label="登录时间" min-width="180">
            <template #default="{ row }">{{ formatTime(row.start_at) }}</template>
          </el-table-column>
          <el-table-column prop="duration_seconds" label="持续时长" min-width="130">
            <template #default="{ row }">{{ formatDuration(row.duration_seconds) }}</template>
          </el-table-column>
          <el-table-column prop="observed_at" label="采集时间" min-width="180">
            <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
          </el-table-column>
        </el-table>

        <el-pagination
          v-model:current-page="sessionPage"
          v-model:page-size="pageSize"
          class="pagination"
          layout="total, sizes, prev, pager, next"
          :total="sessionTotal"
          :page-sizes="[20, 50, 100]"
          @current-change="loadSessions"
          @size-change="loadSessions"
        />
      </el-tab-pane>

      <el-tab-pane label="采集诊断" name="diagnostics">
        <div class="diagnostic-list" v-loading="loadingDiagnostics">
          <el-empty v-if="!diagnostics.length" description="暂无诊断数据，请先运行用户登录审计归档任务" />
          <div v-for="item in diagnostics" :key="item.cluster_id" class="diagnostic-block">
            <div class="diagnostic-head">
              <div>
                <strong>{{ item.cluster_name || item.cluster_code }}</strong>
                <span>{{ item.cluster_code }}</span>
              </div>
              <el-tag :type="item.duplicate_scrape ? 'warning' : 'success'">
                {{ item.duplicate_scrape ? '存在重复抓取' : '抓取正常' }}
              </el-tag>
            </div>
            <div class="diagnostic-stats">
              <span>已知用户 {{ item.known_users }}</span>
              <span>当前会话 {{ item.current_sessions }}</span>
              <span>登录节点 {{ item.login_nodes?.length || 0 }}</span>
              <span>最近采集 {{ formatTime(item.last_observed_at) }}</span>
            </div>
            <el-table :data="item.login_nodes || []" size="small" border>
              <el-table-column prop="instance" label="登录节点" min-width="180" />
              <el-table-column prop="session_rows" label="会话行数" width="110" />
              <el-table-column prop="user_count" label="用户数" width="100" />
              <el-table-column prop="jobs" label="Scrape Job" min-width="240" show-overflow-tooltip>
                <template #default="{ row }">{{ row.jobs?.length ? row.jobs.join(', ') : '-' }}</template>
              </el-table-column>
              <el-table-column prop="last_observed_at" label="最近采集" min-width="180">
                <template #default="{ row }">{{ formatTime(row.last_observed_at) }}</template>
              </el-table-column>
            </el-table>
            <div v-if="item.messages?.length" class="diagnostic-messages">
              <el-alert v-for="message in item.messages" :key="message" :title="message" type="info" :closable="false" show-icon />
            </div>
          </div>
        </div>
      </el-tab-pane>
    </el-tabs>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { getClusters, type ClusterItem } from '../api/assets'
import { filterVisibleOperationalClusters } from '../utils/clusterVisibility'
import { useDebouncedCallback } from '../composables/useDebouncedCallback'
import {
  getUserLoginSessions,
  getUserLoginSnapshots,
  getUserLoginSummary,
  getUserLoginDiagnostics,
  type UserLoginDiagnostic,
  type UserLoginSession,
  type UserLoginSnapshot,
  type UserLoginSummary,
} from '../api/userLoginAudit'

const clusters = ref<ClusterItem[]>([])
const clusterID = ref<number>()
const summary = ref<UserLoginSummary | null>(null)
const snapshots = ref<UserLoginSnapshot[]>([])
const sessions = ref<UserLoginSession[]>([])
const diagnostics = ref<UserLoginDiagnostic[]>([])
const activeTab = ref('users')
const status = ref('')
const keyword = ref('')
const sessionKeyword = ref('')
const sessionUser = ref('')
const snapshotPage = ref(1)
const sessionPage = ref(1)
const pageSize = ref(20)
const snapshotTotal = ref(0)
const sessionTotal = ref(0)
const loading = ref(false)
const loadingSessions = ref(false)
const loadingDiagnostics = ref(false)
const sortBy = ref('current_sessions')
const sortOrder = ref('desc')

const reloadSnapshotsForKeyword = useDebouncedCallback(() => {
  snapshotPage.value = 1
  void loadSnapshots()
})
const reloadSessionsForKeyword = useDebouncedCallback(() => {
  sessionPage.value = 1
  void loadSessions()
})

watch(keyword, reloadSnapshotsForKeyword)
watch(sessionKeyword, reloadSessionsForKeyword)

const summaryCards = computed(() => [
  { key: 'known', label: '已知用户', value: summary.value?.known_users ?? '-' },
  { key: 'online', label: '当前在线用户', value: summary.value?.online_users ?? '-' },
  { key: 'sessions', label: '当前会话', value: summary.value?.current_sessions ?? '-' },
  { key: 'inactive', label: '长期未登录', value: summary.value?.inactive_users ?? '-' },
  { key: 'no_record', label: '无登录记录', value: summary.value?.no_record_users ?? '-' },
  { key: 'observed', label: '最近采集', value: formatTime(summary.value?.observed_at) },
])

onMounted(() => {
  loadClusters()
  reload()
})

async function loadClusters() {
  try {
    const response = await getClusters({ page: 1, page_size: 100 })
    clusters.value = filterVisibleOperationalClusters(response.items || [])
  } catch {
    clusters.value = []
  }
}

async function reload() {
  await Promise.all([loadSummary(), loadSnapshots()])
  if (activeTab.value === 'sessions') await loadSessions()
  if (activeTab.value === 'diagnostics') await loadDiagnostics()
}

async function loadSummary() {
  try {
    summary.value = await getUserLoginSummary({ cluster_id: clusterID.value })
  } catch {
    summary.value = null
  }
}

async function loadSnapshots() {
  loading.value = true
  try {
    const response = await getUserLoginSnapshots({
      page: snapshotPage.value,
      page_size: pageSize.value,
      cluster_id: clusterID.value,
      status: status.value || undefined,
      keyword: keyword.value || undefined,
      sort_by: sortBy.value,
      sort_order: sortOrder.value,
    })
    snapshots.value = response.items || []
    snapshotTotal.value = response.total || 0
  } catch {
    ElMessage.error('加载用户登录状态失败')
  } finally {
    loading.value = false
  }
}

async function loadSessions() {
  loadingSessions.value = true
  try {
    const response = await getUserLoginSessions({
      page: sessionPage.value,
      page_size: pageSize.value,
      cluster_id: clusterID.value,
      user: sessionUser.value || undefined,
      keyword: sessionKeyword.value || undefined,
    })
    sessions.value = response.items || []
    sessionTotal.value = response.total || 0
  } catch {
    ElMessage.error('加载当前会话失败')
  } finally {
    loadingSessions.value = false
  }
}

async function loadDiagnostics() {
  loadingDiagnostics.value = true
  try {
    const response = await getUserLoginDiagnostics({ cluster_id: clusterID.value })
    diagnostics.value = response.items || []
  } catch {
    ElMessage.error('加载采集诊断失败')
  } finally {
    loadingDiagnostics.value = false
  }
}

function handleSnapshotSort(event: { prop: string; order: string | null }) {
  sortBy.value = event.prop || 'current_sessions'
  sortOrder.value = event.order === 'ascending' ? 'asc' : 'desc'
  loadSnapshots()
}

function handleTabChange() {
  if (activeTab.value === 'sessions') loadSessions()
  if (activeTab.value === 'diagnostics') loadDiagnostics()
}

function openUserSessions(username: string) {
  sessionUser.value = username
  activeTab.value = 'sessions'
  sessionPage.value = 1
  loadSessions()
}

function clearSessionUser() {
  sessionUser.value = ''
  sessionPage.value = 1
  loadSessions()
}

function statusText(value: string) {
  const map: Record<string, string> = {
    online: '在线',
    recent: '近期登录',
    inactive: '长期未登录',
    no_record: '无记录',
  }
  return map[value] || value || '-'
}

function statusTagType(value: string) {
  if (value === 'online') return 'success'
  if (value === 'inactive') return 'danger'
  if (value === 'no_record') return 'warning'
  return 'info'
}

function sourceText(value: string) {
  if (!value) return '-'
  return value
    .split(',')
    .map((item) => ({
      gpfs_quota: 'GPFS配额',
      job_current: '当前作业',
      job_history: '历史作业',
      login_metric: '登录指标',
    })[item] || item)
    .join('、')
}

function formatTime(value?: string) {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '-'
  return date.toLocaleString()
}

function formatDays(value?: number) {
  if (value === undefined || value === null) return '-'
  return `${value.toFixed(1)} 天`
}

function formatDuration(value?: number) {
  if (value === undefined || value === null) return '-'
  if (value < 3600) return `${Math.round(value / 60)} 分钟`
  if (value < 86400) return `${(value / 3600).toFixed(1)} 小时`
  return `${(value / 86400).toFixed(1)} 天`
}
</script>

<style scoped>
.user-login-page {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.page-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
}

.page-header h2 {
  margin: 0;
  font-size: 22px;
}

.page-header p {
  margin: 6px 0 0;
  color: #64748b;
}

.filters,
.table-toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
}

.cluster-select,
.status-select {
  width: 180px;
}

.summary-grid {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 12px;
}

.summary-card {
  min-height: 78px;
  padding: 14px 16px;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  background: #fff;
}

.summary-card span {
  display: block;
  color: #64748b;
  font-size: 13px;
}

.summary-card strong {
  display: block;
  margin-top: 10px;
  font-size: 22px;
  color: #0f172a;
}

.audit-tabs {
  padding: 16px;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  background: #fff;
}

.table-toolbar {
  margin-bottom: 12px;
}

.table-toolbar .el-input {
  width: 320px;
}

.pagination {
  justify-content: flex-end;
  margin-top: 12px;
}

.diagnostic-list {
  min-height: 260px;
}

.diagnostic-block {
  padding: 14px;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
}

.diagnostic-block + .diagnostic-block {
  margin-top: 12px;
}

.diagnostic-head,
.diagnostic-stats {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.diagnostic-head strong {
  margin-right: 8px;
  color: #0f172a;
}

.diagnostic-head span,
.diagnostic-stats {
  color: #64748b;
}

.diagnostic-stats {
  justify-content: flex-start;
  margin: 10px 0 12px;
}

.diagnostic-messages {
  display: grid;
  gap: 8px;
  margin-top: 12px;
}

@media (max-width: 1200px) {
  .summary-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}
</style>
