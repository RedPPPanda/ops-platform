<template>
  <div class="user-shell">
    <header class="user-header">
      <div class="brand">Ops Platform</div>
      <div class="user-actions">
        <span>{{ displayName }}</span>
        <el-button :icon="SwitchButton" size="small" @click="authStore.logout()">退出</el-button>
      </div>
    </header>

    <main class="user-main">
      <section class="user-hero">
        <div>
          <div class="eyebrow">用户中心</div>
          <h1>{{ displayName }}</h1>
          <div class="hero-meta">
            <span>{{ authStore.user?.username || '-' }}</span>
            <span>{{ roleText(authStore.user?.role) }}</span>
            <span>{{ statusText(authStore.user?.status) }}</span>
          </div>
        </div>
        <div class="hero-stats">
          <div><span>当前作业</span><strong>{{ currentTotal }}</strong></div>
          <div><span>历史作业</span><strong>{{ historyTotal }}</strong></div>
          <div><span>未读消息</span><strong>{{ unreadMessages }}</strong></div>
          <div><span>异常作业</span><strong>{{ unhealthyJobs }}</strong></div>
        </div>
      </section>

      <section class="panel">
        <el-tabs v-model="activeSection" class="portal-tabs">
          <el-tab-pane label="概览" name="overview">
            <div class="overview-grid">
              <div class="overview-card">
                <div class="panel-head compact">
                  <div class="panel-title-row"><el-icon><Tickets /></el-icon><span>运行中的作业</span></div>
                  <el-button :icon="Refresh" size="small" text :loading="loadingJobs" @click="loadJobs" />
                </div>
                <div class="job-card-list">
                  <div v-if="!currentJobs.length" class="empty-state">暂无当前作业</div>
                  <article v-for="job in currentJobs.slice(0, 5)" :key="job.id" class="job-card" @click="openJobDetail(job)">
                    <div class="job-main">
                      <strong>{{ job.job_id }}</strong>
                      <span>{{ job.job_name || '-' }}</span>
                    </div>
                    <div class="job-tags">
                      <el-tag size="small" :type="stateTag(job.state)">{{ stateText(job.state) }}</el-tag>
                      <el-tag size="small" :type="healthTag(job.health)">{{ healthText(job.health) }}</el-tag>
                    </div>
                    <div class="job-metrics">
                      <span>CPU {{ numberText(job.cpu) }} / {{ numberText(job.allocated_cpu) }}</span>
                      <span>内存 {{ bytesText(job.memory) }}</span>
                      <span>IO {{ bytesText((job.read_bps || 0) + (job.write_bps || 0)) }}/s</span>
                    </div>
                  </article>
                </div>
              </div>

              <div class="overview-card">
                <div class="panel-head compact">
                  <div class="panel-title-row"><el-icon><FolderOpened /></el-icon><span>存储配额</span></div>
                  <el-button :icon="Refresh" size="small" text :loading="loadingQuotas" @click="loadQuotas" />
                </div>
                <div class="quota-list">
                  <div v-if="!quotas.length" class="empty-state">暂无配额数据</div>
                  <article v-for="quota in quotas.slice(0, 4)" :key="quotaKey(quota)" class="quota-card">
                    <div>
                      <strong>{{ quota.filesystem || '-' }}</strong>
                      <span>{{ quota.fileset || '-' }}</span>
                    </div>
                    <el-progress :percentage="ratioPercent(quota.block_usage_ratio)" :stroke-width="8" />
                    <div class="quota-foot">
                      <span>{{ bytesText(quota.block_usage_bytes) }}</span>
                      <span>{{ bytesText(quota.block_limit_bytes) }}</span>
                    </div>
                  </article>
                </div>
              </div>

              <div class="overview-card">
                <div class="panel-head compact">
                  <div class="panel-title-row"><el-icon><Bell /></el-icon><span>最近消息</span></div>
                  <el-button size="small" type="primary" plain @click="markMessagesRead">全部已读</el-button>
                </div>
                <div v-loading="loadingMessages" class="message-list compact-list">
                  <div v-if="!messages.length" class="empty-state">暂无消息</div>
                  <article v-for="message in messages.slice(0, 5)" :key="message.id" class="message-item" :class="{ unread: message.status === 'unread' }">
                    <div class="message-dot" />
                    <div class="message-body">
                      <div class="message-title">
                        <span>{{ message.title }}</span>
                        <el-tag size="small" :type="severityTag(message.severity)">{{ severityText(message.severity) }}</el-tag>
                      </div>
                      <p>{{ message.content || '-' }}</p>
                      <div class="message-foot">
                        <span>{{ categoryText(message.category) }}</span>
                        <span>{{ formatTime(message.created_at) }}</span>
                      </div>
                    </div>
                    <el-button v-if="message.status !== 'read'" size="small" text type="primary" @click="readMessage(message)">已读</el-button>
                  </article>
                </div>
              </div>
            </div>
          </el-tab-pane>

          <el-tab-pane label="当前作业" name="current">
            <div class="panel-head">
              <div class="panel-title-row"><span>当前作业</span></div>
              <el-button :icon="Refresh" size="small" :loading="loadingJobs" @click="loadJobs">刷新</el-button>
            </div>
            <el-table :data="currentJobs" v-loading="loadingJobs" height="470" class="user-table" @row-click="openJobDetail">
              <el-table-column prop="job_id" label="作业 ID" width="120" />
              <el-table-column prop="job_name" label="名称" min-width="180" show-overflow-tooltip />
              <el-table-column prop="partition" label="分区" min-width="140" show-overflow-tooltip />
              <el-table-column label="状态" width="110"><template #default="{ row }"><el-tag :type="stateTag(row.state)" size="small">{{ stateText(row.state) }}</el-tag></template></el-table-column>
              <el-table-column label="健康" width="120"><template #default="{ row }"><el-tag :type="healthTag(row.health)" size="small">{{ healthText(row.health) }}</el-tag></template></el-table-column>
              <el-table-column label="CPU" width="130"><template #default="{ row }">{{ numberText(row.cpu) }} / {{ numberText(row.allocated_cpu) }}</template></el-table-column>
              <el-table-column label="内存" width="120"><template #default="{ row }">{{ bytesText(row.memory) }}</template></el-table-column>
              <el-table-column label="GPU" width="100"><template #default="{ row }">{{ numberText(row.allocated_gpu) }}</template></el-table-column>
              <el-table-column label="IO" width="120"><template #default="{ row }">{{ bytesText((row.read_bps || 0) + (row.write_bps || 0)) }}/s</template></el-table-column>
              <el-table-column label="开始时间" min-width="170"><template #default="{ row }">{{ formatTime(row.start_time) }}</template></el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane label="历史作业" name="history">
            <div class="panel-head">
              <div class="panel-title-row"><span>历史作业</span></div>
              <el-button :icon="Refresh" size="small" :loading="loadingJobs" @click="loadJobs">刷新</el-button>
            </div>
            <el-table :data="historyJobs" v-loading="loadingJobs" height="470" class="user-table" @row-click="openJobDetail">
              <el-table-column prop="job_id" label="作业 ID" width="120" />
              <el-table-column prop="job_name" label="名称" min-width="180" show-overflow-tooltip />
              <el-table-column prop="partition" label="分区" min-width="140" show-overflow-tooltip />
              <el-table-column label="最终状态" width="120"><template #default="{ row }"><el-tag :type="stateTag(row.final_state)" size="small">{{ stateText(row.final_state) }}</el-tag></template></el-table-column>
              <el-table-column label="健康" width="120"><template #default="{ row }"><el-tag :type="healthTag(row.health)" size="small">{{ healthText(row.health) }}</el-tag></template></el-table-column>
              <el-table-column label="开始时间" min-width="170"><template #default="{ row }">{{ formatTime(row.start_time) }}</template></el-table-column>
              <el-table-column label="结束时间" min-width="170"><template #default="{ row }">{{ formatTime(row.end_observed_at || row.last_seen_at) }}</template></el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane label="存储配额" name="quota">
            <div class="panel-head">
              <div class="panel-title-row"><span>我的 GPFS 配额</span></div>
              <el-button :icon="Refresh" size="small" :loading="loadingQuotas" @click="loadQuotas">刷新</el-button>
            </div>
            <el-table :data="quotas" v-loading="loadingQuotas" height="470" class="user-table">
              <el-table-column prop="cluster_name" label="集群" width="120" />
              <el-table-column prop="filesystem" label="文件系统" min-width="120" />
              <el-table-column prop="fileset" label="Fileset" min-width="120" />
              <el-table-column label="容量已用" width="130"><template #default="{ row }">{{ bytesText(row.block_usage_bytes) }}</template></el-table-column>
              <el-table-column label="容量限额" width="130"><template #default="{ row }">{{ bytesText(row.block_limit_bytes) }}</template></el-table-column>
              <el-table-column label="容量使用率" width="150"><template #default="{ row }"><el-progress :percentage="ratioPercent(row.block_usage_ratio)" :stroke-width="8" /></template></el-table-column>
              <el-table-column label="文件数已用" width="130"><template #default="{ row }">{{ numberText(row.files_usage) }}</template></el-table-column>
              <el-table-column label="文件数限额" width="130"><template #default="{ row }">{{ numberText(row.files_limit) }}</template></el-table-column>
              <el-table-column label="文件数使用率" width="150"><template #default="{ row }"><el-progress :percentage="ratioPercent(row.files_usage_ratio)" :stroke-width="8" /></template></el-table-column>
              <el-table-column label="观测时间" min-width="170"><template #default="{ row }">{{ formatTime(row.observed_at) }}</template></el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane label="消息" name="messages">
            <div class="panel-head">
              <div class="panel-title-row"><span>我的消息</span></div>
              <el-space>
                <el-button :icon="Refresh" size="small" :loading="loadingMessages" @click="loadMessages">刷新</el-button>
                <el-button size="small" type="primary" plain @click="markMessagesRead">全部已读</el-button>
              </el-space>
            </div>
            <div v-loading="loadingMessages" class="message-list">
              <div v-if="!messages.length" class="empty-state">暂无消息</div>
              <article v-for="message in messages" :key="message.id" class="message-item" :class="{ unread: message.status === 'unread' }">
                <div class="message-dot" />
                <div class="message-body">
                  <div class="message-title"><span>{{ message.title }}</span><el-tag size="small" :type="severityTag(message.severity)">{{ severityText(message.severity) }}</el-tag></div>
                  <p>{{ message.content || '-' }}</p>
                  <div class="message-foot"><span>{{ categoryText(message.category) }}</span><span>{{ formatTime(message.created_at) }}</span></div>
                </div>
                <el-button v-if="message.status !== 'read'" size="small" text type="primary" @click="readMessage(message)">已读</el-button>
              </article>
            </div>
          </el-tab-pane>
        </el-tabs>
      </section>
    </main>

    <el-drawer v-model="detailVisible" title="作业详情" size="min(920px, 94vw)">
      <div v-if="selectedJob" class="job-detail">
        <div class="detail-header">
          <div>
            <h2>{{ selectedJob.job_id }} - {{ selectedJob.job_name || '-' }}</h2>
            <div class="detail-tags">
              <el-tag :type="stateTag(jobState(selectedJob))">{{ stateText(jobState(selectedJob)) }}</el-tag>
              <el-tag :type="healthTag(selectedJob.health)">{{ healthText(selectedJob.health) }}</el-tag>
              <span>{{ selectedJob.partition || '-' }}</span>
            </div>
          </div>
          <el-button :loading="detailLoading" @click="loadJobDetail(selectedJob)">刷新详情</el-button>
        </div>
        <div class="detail-grid">
          <div><span>CPU</span><strong>{{ numberText((selectedJob as JobArchiveCurrent).cpu) }} / {{ numberText((selectedJob as JobArchiveCurrent).allocated_cpu) }}</strong></div>
          <div><span>内存</span><strong>{{ bytesText((selectedJob as JobArchiveCurrent).memory) }} / {{ allocatedMemoryText((selectedJob as JobArchiveCurrent).allocated_memory) }}</strong></div>
          <div><span>GPU</span><strong>{{ numberText((selectedJob as JobArchiveCurrent).allocated_gpu) }}</strong></div>
          <div><span>GPU 利用率</span><strong>{{ gpuUsageText(selectedJob as JobArchiveCurrent) }}</strong></div>
          <div><span>运行时长</span><strong>{{ durationText((selectedJob as JobArchiveCurrent).elapsed_seconds) }}</strong></div>
          <div><span>提交时间</span><strong>{{ formatTime(selectedJob.submit_time) }}</strong></div>
          <div><span>开始时间</span><strong>{{ formatTime(selectedJob.start_time) }}</strong></div>
        </div>
        <div class="path-grid">
          <div><span>工作目录</span><code>{{ valueText(selectedJob.values?.['job.workdir'] || selectedJob.values?.workdir) }}</code></div>
          <div><span>执行命令</span><code>{{ valueText(selectedJob.values?.['job.command'] || selectedJob.values?.command) }}</code></div>
          <div><span>标准输出</span><code>{{ valueText(selectedJob.values?.['job.stdout'] || selectedJob.values?.stdout) }}</code></div>
          <div><span>错误输出</span><code>{{ valueText(selectedJob.values?.['job.stderr'] || selectedJob.values?.stderr) }}</code></div>
        </div>
        <section class="detail-section">
          <div class="section-head">
            <h3>运行节点</h3>
          </div>
          <JobNodeContext :cluster-id="selectedJob.cluster_id" :record="jobNodeRecord(selectedJob)" :empty-message="jobNodeEmptyMessage(selectedJob)" readonly compact />
        </section>
        <div v-if="detailSampleError && !detailLoading" class="empty-state danger">{{ detailSampleError }}</div>
        <div v-else-if="trendSamples.length === 0 && !detailLoading" class="empty-state">{{ trendEmptyMessage(selectedJob) }}</div>
        <div v-else-if="detailChartsVisible" class="trend-grid">
          <div v-if="trendNoticeMessage(selectedJob)" class="trend-notice">{{ trendNoticeMessage(selectedJob) }}</div>
          <JobArchiveTrendChart title="CPU" unit="cores" :points="trendSamples" :fields="[{ key: 'cpu', label: '实际 CPU' }, { key: 'allocated_cpu', label: '申请 CPU', nullIfZero: true, connectNulls: true }]" />
          <JobArchiveTrendChart title="内存" unit="bytes" :points="trendSamples" :fields="[{ key: 'memory', label: '实际内存' }, { key: 'allocated_memory', label: '申请内存', nullIfZero: true, connectNulls: true }]" />
          <JobArchiveTrendChart title="IO" unit="B/s" :points="trendSamples" :fields="[{ key: 'read_bps', label: '读取' }, { key: 'write_bps', label: '写入' }]" />
          <JobArchiveTrendChart title="GPU 利用率" unit="%" :points="trendSamples" :fields="[{ key: 'gpu_usage_percent', label: '任务 GPU 利用率', connectNulls: true }]" />
          <JobArchiveTrendChart title="GPU 占用" unit="count" :points="trendSamples" :fields="[{ key: 'allocated_gpu', label: '申请 GPU', nullIfZero: true, connectNulls: true }, { key: 'gpu_processes', label: 'GPU 进程', connectNulls: true }]" />
          <JobArchiveTrendChart title="GPU 显存" unit="bytes" :points="trendSamples" :fields="[{ key: 'gpu_memory', label: '任务显存', connectNulls: true }]" />
        </div>
        <el-table :data="jobEvents" v-loading="detailLoading" size="small" class="user-table">
          <el-table-column label="时间" width="180"><template #default="{ row }">{{ formatTime(row.observed_at || row.created_at) }}</template></el-table-column>
          <el-table-column label="事件" width="120"><template #default="{ row }">{{ eventTypeText(row.event_type) }}</template></el-table-column>
          <el-table-column label="变化" min-width="180"><template #default="{ row }">{{ row.from_state || '-' }} -> {{ row.to_state || '-' }}</template></el-table-column>
          <el-table-column prop="message" label="说明" min-width="240" show-overflow-tooltip />
        </el-table>
      </div>
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref } from 'vue'
import { Bell, FolderOpened, Refresh, SwitchButton, Tickets } from '@element-plus/icons-vue'
import { useAuthStore } from '../stores/auth'
import {
  getJobArchiveCurrent,
  getJobArchiveEvents,
  getJobArchiveHistory,
  getJobArchiveSamples,
  type JobArchiveCurrent,
  type JobArchiveEvent,
  type JobArchiveHistory,
  type JobArchiveSample,
} from '../api/jobArchive'
import { getMyMessages, markAllMyMessagesRead, markMyMessageRead, type UserMessageItem } from '../api/messages'
import { getMyStorageQuotas, type UserStorageQuotaItem } from '../api/userPortal'
import JobArchiveTrendChart from '../components/jobArchive/JobArchiveTrendChart.vue'
import JobNodeContext from '../components/jobMonitoring/JobNodeContext.vue'
import type { JobMonitoringRecord } from '../api/jobs'
import { formatBytes, formatNumber } from '../utils/format'

type ArchiveJob = JobArchiveCurrent | JobArchiveHistory
type TrendSample = Omit<JobArchiveSample, 'allocated_cpu' | 'allocated_memory' | 'allocated_gpu' | 'gpu_usage_percent'> & {
  allocated_cpu?: number | null
  allocated_memory?: number | null
  allocated_gpu?: number | null
  gpu_usage_percent?: number | null
}

const authStore = useAuthStore()
const displayName = computed(() => authStore.user?.nickname || authStore.user?.username || '用户')
const activeSection = ref('overview')
const loadingJobs = ref(false)
const loadingMessages = ref(false)
const loadingQuotas = ref(false)
const detailLoading = ref(false)
const detailVisible = ref(false)
const detailChartsVisible = ref(false)
const detailSampleError = ref('')
const currentJobs = ref<JobArchiveCurrent[]>([])
const historyJobs = ref<JobArchiveHistory[]>([])
const currentTotal = ref(0)
const historyTotal = ref(0)
const messages = ref<UserMessageItem[]>([])
const quotas = ref<UserStorageQuotaItem[]>([])
const selectedJob = ref<ArchiveJob | null>(null)
const trendSamples = ref<TrendSample[]>([])
const jobEvents = ref<JobArchiveEvent[]>([])

const unreadMessages = computed(() => messages.value.filter((item) => item.status === 'unread').length)
const unhealthyJobs = computed(() => currentJobs.value.filter((item) => !['normal', 'waiting', ''].includes(String(item.health || '').toLowerCase())).length)

onMounted(() => {
  authStore.fetchMe().catch(() => authStore.logout())
  loadAll()
})

function loadAll() {
  loadJobs()
  loadMessages()
  loadQuotas()
}

async function loadJobs() {
  loadingJobs.value = true
  try {
    const [currentRes, historyRes] = await Promise.all([
      getJobArchiveCurrent({ page: 1, page_size: 50, active: true, sort_by: 'last_observed_at', sort_order: 'desc' }),
      getJobArchiveHistory({ page: 1, page_size: 50, sort_by: 'last_seen_at', sort_order: 'desc' }),
    ])
    currentJobs.value = currentRes.items || []
    historyJobs.value = historyRes.items || []
    currentTotal.value = currentRes.total || 0
    historyTotal.value = historyRes.total || 0
  } finally {
    loadingJobs.value = false
  }
}

async function loadMessages() {
  loadingMessages.value = true
  try {
    const res = await getMyMessages({ page: 1, page_size: 30 })
    messages.value = res.items || []
  } finally {
    loadingMessages.value = false
  }
}

async function loadQuotas() {
  loadingQuotas.value = true
  try {
    const res = await getMyStorageQuotas()
    quotas.value = (res.items || []).map(normalizeQuotaItem)
  } finally {
    loadingQuotas.value = false
  }
}

async function openJobDetail(row: ArchiveJob) {
  selectedJob.value = row
  detailChartsVisible.value = false
  detailVisible.value = true
  await loadJobDetail(row)
}

async function loadJobDetail(row: ArchiveJob) {
  detailLoading.value = true
  detailChartsVisible.value = false
  trendSamples.value = []
  jobEvents.value = []
  detailSampleError.value = ''
  try {
    const range = detailTrendRange(row)
    const sampleJobIDs = detailTrendJobIDs(row)
    const [sampleResult, eventResult] = await Promise.allSettled([
      Promise.all(sampleJobIDs.map((jobID) => getJobArchiveSamples({
        cluster_id: row.cluster_id,
        job_id: jobID,
        from: range.from,
        to: range.to,
        limit: 2000,
      }))),
      getJobArchiveEvents({ page: 1, page_size: 200, cluster_id: row.cluster_id, job_id: row.job_id }),
    ])
    if (sampleResult.status === 'fulfilled') {
      trendSamples.value = normalizeDetailTrendSamples(sampleResult.value.flatMap((item) => item.items || []))
    } else {
      detailSampleError.value = '资源趋势加载失败，请刷新详情'
    }
    if (eventResult.status === 'fulfilled') {
      jobEvents.value = eventResult.value.items || []
    }
    await nextTick()
    window.setTimeout(() => {
      detailChartsVisible.value = trendSamples.value.length > 0
    }, 260)
  } finally {
    detailLoading.value = false
  }
}

function detailTrendJobIDs(row: ArchiveJob) {
  return uniqueStrings([
    row.job_id,
    row.values?.['job.id'],
    row.values?.job_id,
    row.values?.['job.internal_id'],
    row.values?.internal_id,
    row.values?.internal_job_id,
    row.labels?.job_id,
    row.labels?.array_display_id,
  ])
}

function detailTrendRange(row: ArchiveJob) {
  const now = new Date()
  const endCandidate = validDate((row as JobArchiveHistory).end_observed_at)
    || validDate((row as JobArchiveCurrent).last_observed_at)
    || validDate(row.last_seen_at)
    || now
  const end = endCandidate.getTime() > now.getTime() ? now : endCandidate
  const startCandidate = validDate(row.start_time)
    || validUnixSeconds(row.values?.['job.start_time'])
    || validUnixSeconds(row.values?.start_time)
    || validDate(row.first_observed_at)
  const fallbackStart = new Date(end.getTime() - 6 * 60 * 60 * 1000)
  const start = startCandidate && startCandidate.getTime() < end.getTime() ? startCandidate : fallbackStart
  return {
    from: start.toISOString(),
    to: new Date(end.getTime() + 60 * 1000).toISOString(),
  }
}

function normalizeDetailTrendSamples(samples: JobArchiveSample[]) {
  const seen = new Set<string>()
  return samples
    .filter((item) => validTime(item.observed_at))
    .sort((left, right) => new Date(left.observed_at).getTime() - new Date(right.observed_at).getTime())
    .filter((item) => {
      const key = `${item.observed_at}:${item.job_id}`
      if (seen.has(key)) return false
      seen.add(key)
      return true
    })
    .map(normalizeTrendSample)
}

function uniqueStrings(values: Array<unknown>) {
  return Array.from(new Set(values.map((item) => String(item || '').trim()).filter(Boolean)))
}

async function readMessage(row: UserMessageItem) {
  if (row.status !== 'read') {
    await markMyMessageRead(row.id)
    await loadMessages()
  }
}

async function markMessagesRead() {
  await markAllMyMessagesRead()
  await loadMessages()
}

function normalizeTrendSample(item: JobArchiveSample) {
  return {
    ...item,
    allocated_cpu: positiveNumber(item.allocated_cpu),
    allocated_memory: positiveNumber(item.allocated_memory),
    allocated_gpu: positiveNumber(item.allocated_gpu),
    gpu_usage_percent: numericOrNull(item.gpu_usage_percent),
  }
}

function positiveNumber(value?: number | null) {
  const numeric = Number(value)
  return Number.isFinite(numeric) && numeric > 0 ? numeric : null
}

function numericOrNull(value?: number | null) {
  const numeric = Number(value)
  return Number.isFinite(numeric) ? numeric : null
}

function validTime(value?: string) {
  return Boolean(value && !Number.isNaN(new Date(value).getTime()))
}

function validDate(value?: string | null) {
  if (!value) return null
  const timestamp = new Date(value).getTime()
  return Number.isFinite(timestamp) ? new Date(timestamp) : null
}

function validUnixSeconds(value: unknown) {
  const parsed = Number(value)
  if (!Number.isFinite(parsed) || parsed <= 0) return null
  return new Date(parsed * 1000)
}

function formatTime(value?: string | null) {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '-'
  return date.toLocaleString()
}

function stateText(value?: string) {
  const normalized = String(value || '').toUpperCase()
  const map: Record<string, string> = { RUNNING: '运行中', PENDING: '排队中', COMPLETED: '已完成', CANCELLED: '取消', FAILED: '失败', TIMEOUT: '超时' }
  return map[normalized] || value || '-'
}

function jobState(row: ArchiveJob) {
  return (row as JobArchiveCurrent).state || (row as JobArchiveHistory).final_state
}

function normalizedJobState(row: ArchiveJob | null) {
  return String(row ? jobState(row) : '').toUpperCase()
}

function isPendingJob(row: ArchiveJob | null) {
  return ['PENDING', 'CONFIGURING'].includes(normalizedJobState(row))
}

function isRunningJob(row: ArchiveJob | null) {
  return ['RUNNING', 'COMPLETING'].includes(normalizedJobState(row))
}

function trendEmptyMessage(row: ArchiveJob | null) {
  if (isPendingJob(row)) return '作业仍在排队中，通常还没有 CPU、内存、GPU 或 IO 资源趋势'
  if (isRunningJob(row)) return '平台暂未采集到该运行作业的资源趋势，请稍后刷新'
  return '平台未采集到该作业的历史资源样本'
}

function jobNodeEmptyMessage(row: ArchiveJob | null) {
  if (isPendingJob(row)) return '作业仍在排队中，调度器通常还没有分配运行节点'
  if (isRunningJob(row)) return '平台暂未采集到该作业的运行节点信息'
  return '平台未采集到该历史作业的运行节点信息'
}

function trendNoticeMessage(row: ArchiveJob | null) {
  if (!row || trendSamples.value.length === 0) return ''
  const notices: string[] = []
  if (!trendSamples.value.some((item) => numericOrNull(item.gpu_usage_percent) !== null || positiveNumber(item.gpu_memory) !== null || positiveNumber(item.gpu_processes) !== null || positiveNumber(item.allocated_gpu) !== null)) {
    notices.push('该作业没有 GPU 使用记录，GPU 图表可能为空。')
  }
  if (!trendSamples.value.some((item) => positiveNumber(item.cpu) !== null || positiveNumber(item.memory) !== null || positiveNumber(item.read_bps) !== null || positiveNumber(item.write_bps) !== null)) {
    notices.push('该作业资源采样值较少，部分图表可能为空。')
  }
  return notices.join(' ')
}

function healthText(value?: string) {
  const normalized = String(value || '').toLowerCase()
  const map: Record<string, string> = { normal: '正常', healthy: '正常', idle: '疑似闲置', overloaded: '疑似超额', over_allocated: '疑似超额', waiting: '等待', cancelled: '已取消', failed: '异常终止' }
  return map[normalized] || value || '-'
}

function roleText(value?: string) {
  return ({ admin: '系统管理员', operator: '运维', user: '用户', readonly: '只读用户' } as Record<string, string>)[String(value || '')] || value || '-'
}

function statusText(value?: string) {
  return ({ active: '正常', disabled: '停用' } as Record<string, string>)[String(value || '')] || value || '-'
}

function severityText(value?: string) {
  return ({ critical: '严重', warning: '警告', info: '普通' } as Record<string, string>)[String(value || '')] || value || '-'
}

function severityTag(value?: string) {
  if (value === 'critical') return 'danger'
  if (value === 'warning') return 'warning'
  return 'info'
}

function categoryText(value?: string) {
  return ({ alert: '告警', job: '作业', system: '系统' } as Record<string, string>)[String(value || '')] || value || '-'
}

function stateTag(value?: string) {
  const normalized = String(value || '').toUpperCase()
  if (normalized === 'RUNNING') return 'success'
  if (normalized === 'PENDING') return 'warning'
  if (['FAILED', 'TIMEOUT', 'CANCELLED'].includes(normalized)) return 'danger'
  return 'info'
}

function healthTag(value?: string) {
  const normalized = String(value || '').toLowerCase()
  if (normalized === 'normal') return 'success'
  if (normalized === 'waiting') return 'warning'
  if (normalized === 'cancelled') return 'info'
  if (normalized === 'failed') return 'danger'
  if (normalized === 'idle' || normalized === 'overloaded') return 'danger'
  return 'info'
}

function eventTypeText(value?: string) {
  return ({ created: '创建', state_changed: '状态变化', health_changed: '健康变化', finalized: '终态确认' } as Record<string, string>)[String(value || '')] || value || '-'
}

function bytesText(value?: number | null) {
  const numeric = Number(value)
  return value !== null && value !== undefined && Number.isFinite(numeric) ? formatBytes(numeric) : '-'
}

function allocatedMemoryText(value?: number | null) {
  const numeric = Number(value)
  return value !== null && value !== undefined && Number.isFinite(numeric) && numeric > 0 ? formatBytes(numeric) : '无限制'
}

function gpuUsageText(job: JobArchiveCurrent) {
  const usage = Number(job.gpu_usage_percent)
  if (job.gpu_usage_percent !== null && job.gpu_usage_percent !== undefined && Number.isFinite(usage)) return `${usage.toFixed(1)}%`
  if (Number(job.allocated_gpu || 0) <= 0) return '-'
  return Number(job.gpu_processes || 0) > 0 ? '暂无法关联作业级利用率' : '未检测到 GPU 进程'
}

function numberText(value?: number | null) {
  const numeric = Number(value)
  return Number.isFinite(numeric) ? formatNumber(numeric) : '-'
}

function ratioPercent(value?: number | null) {
  const numeric = Number(value)
  if (!Number.isFinite(numeric) || numeric < 0) return 0
  return Math.min(100, Math.round(numeric * 1000) / 10)
}

function normalizeQuotaItem(item: UserStorageQuotaItem): UserStorageQuotaItem {
  return {
    ...item,
    block_usage_bytes: nonNegativeValue(item.block_usage_bytes),
    files_usage: nonNegativeValue(item.files_usage),
    block_usage_ratio: nonNegativeValue(item.block_usage_ratio),
    files_usage_ratio: nonNegativeValue(item.files_usage_ratio),
  }
}

function nonNegativeValue(value?: number | null) {
  if (value === null || value === undefined) return value
  const numeric = Number(value)
  if (!Number.isFinite(numeric)) return value
  return numeric < 0 ? 0 : numeric
}

function quotaKey(row: UserStorageQuotaItem) {
  return `${row.cluster_code}:${row.filesystem}:${row.fileset}:${row.object_name}`
}

function jobNodeRecord(row: ArchiveJob): JobMonitoringRecord {
  const values = { ...(row.values || {}) }
  const labels = { ...(row.labels || {}) }
  values['job.id'] = row.job_id
  values['job.user'] = row.user
  values['job.name'] = row.job_name
  values['job.partition'] = row.partition
  values['job.state'] = jobState(row)
  labels.job_id = row.job_id
  labels.user = row.user
  labels.partition = row.partition
  return {
    id: row.job_id,
    labels,
    values,
    status: jobState(row),
    observed_at: (row as JobArchiveCurrent).last_observed_at || (row as JobArchiveHistory).last_seen_at,
  }
}

function durationText(value?: number | null) {
  const seconds = Number(value)
  if (!Number.isFinite(seconds) || seconds <= 0) return '-'
  if (seconds < 3600) return `${Math.round(seconds / 60)}m`
  if (seconds < 86400) return `${(seconds / 3600).toFixed(1)}h`
  return `${(seconds / 86400).toFixed(1)}d`
}

function valueText(value: unknown) {
  const text = String(value || '').trim()
  return text || '-'
}
</script>

<style scoped>
.user-shell { min-height: 100vh; background: #f4f7fb; }
.user-header { min-width: 0; height: 60px; padding: 0 max(24px, calc((100vw - 1180px) / 2)); background: rgba(255, 255, 255, 0.96); border-bottom: 1px solid var(--ops-border); display: flex; align-items: center; justify-content: space-between; gap: 16px; position: sticky; top: 0; z-index: 10; backdrop-filter: blur(10px); }
.brand { min-width: 0; color: var(--ops-text); font-size: 16px; font-weight: 750; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.user-actions { flex: 0 0 auto; display: flex; align-items: center; gap: 12px; color: var(--ops-text-muted); font-size: 14px; }
.user-main { width: min(1180px, calc(100% - 32px)); margin: 0 auto; padding: 24px 0 36px; display: flex; flex-direction: column; gap: 18px; }
.user-hero { min-width: 0; display: flex; align-items: stretch; justify-content: space-between; gap: 24px; padding: 24px; border: 1px solid #d9e2ef; border-radius: 8px; background: linear-gradient(135deg, #ffffff 0%, #eef6ff 100%); box-shadow: 0 8px 24px rgba(15, 23, 42, 0.06); }
.eyebrow { margin-bottom: 8px; color: #64748b; font-size: 13px; font-weight: 600; }
.user-hero h1 { margin: 0; color: #0f172a; font-size: 28px; line-height: 1.25; font-weight: 760; }
.hero-meta { display: flex; flex-wrap: wrap; gap: 8px; margin-top: 14px; }
.hero-meta span { padding: 5px 9px; border: 1px solid #d7e0ec; border-radius: 999px; background: #ffffff; color: #475569; font-size: 12px; line-height: 1; }
.hero-stats { display: grid; grid-template-columns: repeat(4, minmax(92px, 1fr)); min-width: min(560px, 100%); gap: 12px; }
.hero-stats div { padding: 16px; border: 1px solid #d7e0ec; border-radius: 8px; background: rgba(255, 255, 255, 0.78); }
.hero-stats span { display: block; color: #64748b; font-size: 12px; }
.hero-stats strong { display: block; margin-top: 8px; color: #0f172a; font-size: 26px; line-height: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.panel { padding: 18px; border: 1px solid #dbe3ee; border-radius: 8px; background: #ffffff; box-shadow: 0 6px 18px rgba(15, 23, 42, 0.04); }
.portal-tabs :deep(.el-tabs__header) { margin-bottom: 16px; }
.overview-grid { display: grid; grid-template-columns: minmax(0, 1.15fr) minmax(0, 0.9fr); gap: 16px; align-items: start; }
.overview-card { border: 1px solid #e5edf6; border-radius: 8px; padding: 14px; background: #fbfdff; }
.overview-card:nth-child(3) { grid-column: 1 / -1; }
.panel-head { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 12px; margin-bottom: 12px; }
.panel-head.compact { margin-bottom: 10px; }
.panel-title-row { display: flex; align-items: center; gap: 8px; color: var(--ops-text); font-size: 15px; font-weight: 650; }
.job-card-list, .quota-list, .message-list { display: flex; flex-direction: column; gap: 10px; }
.job-card, .quota-card, .message-item { border: 1px solid #e5edf6; border-radius: 8px; background: #ffffff; }
.job-card { padding: 12px; cursor: pointer; }
.job-card:hover { border-color: #93c5fd; }
.job-main { display: flex; align-items: center; gap: 10px; min-width: 0; }
.job-main strong { min-width: 0; color: #0f172a; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.job-main span { color: #475569; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.job-tags, .job-metrics, .quota-foot, .detail-tags { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.job-tags { margin-top: 8px; }
.job-metrics { margin-top: 8px; color: #64748b; font-size: 12px; }
.quota-card { padding: 12px; }
.quota-card strong, .quota-card span { display: block; }
.quota-card strong { color: #0f172a; }
.quota-card span, .quota-foot { color: #64748b; font-size: 12px; }
.quota-foot { justify-content: space-between; margin-top: 6px; }
.message-item { display: grid; grid-template-columns: 10px minmax(0, 1fr) auto; gap: 12px; align-items: start; padding: 12px; }
.message-item.unread { border-color: #bfdbfe; background: #eff6ff; }
.message-dot { width: 8px; height: 8px; margin-top: 7px; border-radius: 50%; background: #94a3b8; }
.message-item.unread .message-dot { background: #2563eb; }
.message-body { min-width: 0; }
.message-title { display: flex; align-items: center; justify-content: space-between; gap: 10px; color: #0f172a; font-size: 14px; font-weight: 650; }
.message-title span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.message-body p { margin: 6px 0 0; color: #475569; font-size: 13px; line-height: 1.5; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.message-foot { display: flex; flex-wrap: wrap; gap: 10px; margin-top: 8px; color: #64748b; font-size: 12px; }
.empty-state { min-height: 120px; display: flex; align-items: center; justify-content: center; color: #94a3b8; border: 1px dashed #cbd5e1; border-radius: 8px; }
.empty-state.danger { color: #b91c1c; border-color: #fecaca; background: #fff5f5; }
.user-table { cursor: default; }
:deep(.user-table .el-table__row) { cursor: pointer; }
:deep(.user-table .el-table__cell) { padding: 9px 0; }
:deep(.user-table th.el-table__cell) { background: #f8fafc; color: #475569; font-weight: 650; }
.job-detail { display: flex; flex-direction: column; gap: 16px; }
.detail-header { display: flex; align-items: flex-start; justify-content: space-between; flex-wrap: wrap; gap: 16px; }
.detail-header > div { min-width: 0; }
.detail-header h2 { margin: 0 0 10px; color: #0f172a; font-size: 20px; overflow-wrap: anywhere; }
.detail-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 10px; }
.detail-grid div { min-width: 0; border: 1px solid #e5edf6; border-radius: 8px; padding: 12px; background: #fbfdff; }
.detail-grid span, .path-grid span { display: block; color: #64748b; font-size: 12px; margin-bottom: 6px; }
.detail-grid strong { color: #0f172a; font-size: 14px; overflow-wrap: anywhere; }
.path-grid { display: grid; gap: 10px; }
.path-grid div { border: 1px solid #e5edf6; border-radius: 8px; padding: 12px; background: #fbfdff; }
.path-grid code { color: #0f172a; white-space: pre-wrap; word-break: break-all; font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace; font-size: 12px; }
.detail-section { border: 1px solid #e5edf6; border-radius: 8px; padding: 14px; background: #fbfdff; }
.section-head { display: flex; align-items: flex-start; justify-content: space-between; flex-wrap: wrap; gap: 12px; margin-bottom: 12px; }
.section-head h3 { margin: 0; color: #0f172a; font-size: 15px; }
.trend-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 12px; }
.trend-notice { grid-column: 1 / -1; padding: 10px 12px; border: 1px solid #bfdbfe; border-radius: 8px; background: #eff6ff; color: #1d4ed8; font-size: 13px; line-height: 1.5; }
@media (max-width: 820px) {
  .user-header { padding: 0 16px; }
  .user-actions > span { display: none; }
  .user-hero { flex-direction: column; padding: 18px; }
  .hero-stats { grid-template-columns: repeat(2, minmax(0, 1fr)); min-width: 0; }
  .overview-grid, .detail-grid, .trend-grid { grid-template-columns: 1fr; }
  .message-item { grid-template-columns: 10px minmax(0, 1fr); }
  .message-item .el-button { grid-column: 2; justify-self: start; }
}
</style>
