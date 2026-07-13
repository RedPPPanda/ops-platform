<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">数据分析</h1>
        <p class="page-subtitle">{{ dashboard?.description || '基于平台归档数据进行聚合、排行和分布分析' }}</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="loadDashboard">刷新</el-button>
    </div>

    <section class="analysis-toolbar panel">
      <el-select v-model="clusterID" placeholder="选择集群" filterable class="cluster-select" @change="loadDashboard">
        <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id">
          <span>{{ cluster.name }}</span>
          <span class="option-code">{{ cluster.code }}</span>
        </el-option>
      </el-select>
      <el-select v-model="templateKey" placeholder="分析模板" class="template-select" @change="handleTemplateChange">
        <el-option v-for="template in templates" :key="template.key" :label="template.title" :value="template.key" />
      </el-select>
      <el-segmented v-model="range" :options="rangeOptions" />
    </section>

    <section class="analysis-meta">
      <span>模板：{{ dashboard?.title || '-' }}</span>
      <span>范围：{{ formatTime(dashboard?.from) }} - {{ formatTime(dashboard?.to) }}</span>
      <span>缓存：{{ dashboard?.cache_hit ? '命中' : '刷新' }}{{ dashboard?.cached_at ? ` / ${formatTime(dashboard.cached_at)}` : '' }}</span>
    </section>

    <section class="analysis-grid" v-loading="loading">
      <article v-for="panel in dashboardPanels" :key="panel.key" class="analysis-panel">
        <div class="analysis-panel__header">
          <div>
            <div class="analysis-panel__title">{{ panel.title }}</div>
            <div class="analysis-panel__meta">{{ panel.description || panelScopeText(panel) }}</div>
          </div>
          <div class="analysis-panel__summary">{{ formatPanelSummary(panel) }}</div>
        </div>
        <el-table v-if="panel.visualization === 'table' && panel.rows.length" :data="paginatedPanelRows(panel)" size="small" border class="analysis-table" @row-click="openPanelRow(panel, $event)">
          <el-table-column prop="label" label="作业 ID" min-width="110" sortable />
          <el-table-column label="用户" min-width="120" sortable>
            <template #default="{ row }">{{ rowField(row, 'user') || '-' }}</template>
          </el-table-column>
          <el-table-column label="分区" min-width="130" sortable>
            <template #default="{ row }">{{ rowField(row, 'partition') || '-' }}</template>
          </el-table-column>
          <el-table-column :label="averageColumnTitle(panel)" min-width="130" sortable>
            <template #default="{ row }">{{ formatAnalysisValue(row.value, panel.unit) }}</template>
          </el-table-column>
          <el-table-column label="最小/最大" min-width="130">
            <template #default="{ row }">{{ formatAnalysisValue(numberField(row, 'min'), panel.unit) }} / {{ formatAnalysisValue(numberField(row, 'max'), panel.unit) }}</template>
          </el-table-column>
          <el-table-column label="最近值" min-width="110" sortable>
            <template #default="{ row }">{{ formatAnalysisValue(numberField(row, 'latest'), panel.unit) }}</template>
          </el-table-column>
          <el-table-column label="运行时长" min-width="120" sortable>
            <template #default="{ row }">{{ formatDuration(numberField(row, 'elapsed')) }}</template>
          </el-table-column>
          <el-table-column label="连续持续" min-width="120" sortable>
            <template #default="{ row }">{{ formatDuration(numberField(row, 'sustained_seconds')) }}</template>
          </el-table-column>
          <el-table-column label="样本数" min-width="90" sortable>
            <template #default="{ row }">{{ rowField(row, 'samples') || 0 }}</template>
          </el-table-column>
          <el-table-column label="采样窗口" min-width="260">
            <template #default="{ row }">{{ formatTime(String(rowField(row, 'first_seen') || '')) }} - {{ formatTime(String(rowField(row, 'last_seen') || '')) }}</template>
          </el-table-column>
        </el-table>
        <el-pagination
          v-if="panel.visualization === 'table' && panel.rows.length > analysisTablePageSize"
          v-model:current-page="tablePages[panel.key]"
          background
          layout="prev, pager, next"
          :page-size="analysisTablePageSize"
          :total="panel.rows.length"
          class="analysis-pagination"
        />
        <AnalysisChart v-else-if="panel.rows.length" :panel="panel" />
        <el-empty v-else :description="safeMetricMessage(panel.message) || '暂无数据'" :image-size="72" />
      </article>
    </section>

    <section v-if="isAlertEffectTemplate" class="analysis-detail panel" v-loading="detailsLoading">
      <div class="analysis-detail__header">
        <div>
          <div class="analysis-detail__title">告警效果明细</div>
          <div class="analysis-detail__meta">按当前集群和时间范围分页展示具体对象、用户、通知和未恢复记录。</div>
        </div>
        <el-tag v-if="detailUserFilter" closable @close="clearDetailUserFilter">用户：{{ detailUserFilter }}</el-tag>
      </div>
      <el-tabs v-model="detailKind" @tab-change="handleDetailTabChange">
        <el-tab-pane label="节点异常" name="nodes" />
        <el-tab-pane label="用户异常" name="users" />
        <el-tab-pane label="作业异常" name="jobs" />
        <el-tab-pane label="通知汇总" name="notifications" />
        <el-tab-pane label="未恢复" name="unresolved" />
      </el-tabs>
      <div class="analysis-detail-table-wrap">
        <el-table :data="detailRows" size="small" border class="analysis-detail-table">
          <template v-if="detailKind === 'nodes'">
            <el-table-column prop="node" label="节点" min-width="95" />
            <el-table-column prop="alert_count" label="异常" width="72" sortable align="right" header-align="right" />
            <el-table-column prop="notification_count" label="通知" width="72" sortable align="right" header-align="right" />
            <el-table-column prop="last_rule_name" label="最近类型" min-width="135" show-overflow-tooltip />
            <el-table-column label="首次异常" width="138"><template #default="{ row }">{{ compactTime(row.first_fired_at) }}</template></el-table-column>
            <el-table-column label="最近异常" width="138"><template #default="{ row }">{{ compactTime(row.last_fired_at) }}</template></el-table-column>
            <el-table-column label="时长" width="82" align="right" header-align="right"><template #default="{ row }">{{ formatDuration(Number(row.approx_duration_seconds)) }}</template></el-table-column>
            <el-table-column prop="status" label="状态" width="74" />
          </template>
          <template v-else-if="detailKind === 'users'">
            <el-table-column prop="user" label="用户" width="86" show-overflow-tooltip />
            <el-table-column prop="total_jobs" label="作业" width="58" sortable align="right" header-align="right" />
            <el-table-column prop="abnormal_jobs" label="异常" width="58" sortable align="right" header-align="right" />
            <el-table-column label="异常率" width="76" sortable align="right" header-align="right"><template #default="{ row }">{{ formatAnalysisValue(Number(row.abnormal_rate), '%') }}</template></el-table-column>
            <el-table-column label="时占" width="76" sortable align="right" header-align="right"><template #default="{ row }">{{ formatAnalysisValue(Number(row.abnormal_time_ratio), '%') }}</template></el-table-column>
            <el-table-column prop="notification_count" label="通知" width="58" sortable align="right" header-align="right" />
            <el-table-column prop="resolved_alerts" label="恢复" width="58" sortable align="right" header-align="right" />
            <el-table-column prop="unresolved_alerts" label="未恢复" width="68" sortable align="right" header-align="right" />
            <el-table-column label="均耗时" width="76" align="right" header-align="right"><template #default="{ row }">{{ formatDuration(Number(row.avg_recovery_seconds)) }}</template></el-table-column>
            <el-table-column label="最近异常" min-width="104"><template #default="{ row }">{{ compactTime(row.last_fired_at) }}</template></el-table-column>
            <el-table-column label="操作" width="58">
              <template #default="{ row }">
                <el-button link type="primary" @click="showUserJobs(row.user)">作业</el-button>
              </template>
            </el-table-column>
          </template>
          <template v-else-if="detailKind === 'jobs'">
            <el-table-column prop="job_id" label="作业 ID" width="82" show-overflow-tooltip />
            <el-table-column prop="user" label="用户" width="82" show-overflow-tooltip />
            <el-table-column prop="rule_name" label="告警类型" min-width="82" show-overflow-tooltip />
            <el-table-column prop="partition" label="分区" width="108" show-overflow-tooltip />
            <el-table-column prop="alert_count" label="次数" width="54" sortable align="right" header-align="right" />
            <el-table-column label="时占" width="76" sortable align="right" header-align="right"><template #default="{ row }">{{ formatAnalysisValue(Number(row.abnormal_time_ratio), '%') }}</template></el-table-column>
            <el-table-column prop="notification_count" label="通知" width="54" sortable align="right" header-align="right" />
            <el-table-column label="首次" width="106"><template #default="{ row }">{{ compactTime(row.first_fired_at) }}</template></el-table-column>
            <el-table-column label="最近" width="106"><template #default="{ row }">{{ compactTime(row.last_fired_at) }}</template></el-table-column>
            <el-table-column label="耗时" width="64" align="right" header-align="right"><template #default="{ row }">{{ formatDuration(Number(row.recovery_seconds)) }}</template></el-table-column>
            <el-table-column prop="status" label="状态" width="76" />
          </template>
          <template v-else-if="detailKind === 'notifications'">
            <el-table-column prop="recipient_key" label="接收对象" min-width="160" show-overflow-tooltip />
            <el-table-column prop="channel_type" label="通道" width="90" />
            <el-table-column prop="delivery_count" label="通知" width="72" sortable align="right" header-align="right" />
            <el-table-column prop="alert_count" label="告警" width="72" sortable align="right" header-align="right" />
            <el-table-column prop="success_count" label="成功" width="66" sortable align="right" header-align="right" />
            <el-table-column prop="failed_count" label="失败" width="66" sortable align="right" header-align="right" />
            <el-table-column label="首次发送" width="138"><template #default="{ row }">{{ compactTime(row.first_sent_at) }}</template></el-table-column>
            <el-table-column label="最近发送" width="138"><template #default="{ row }">{{ compactTime(row.last_sent_at) }}</template></el-table-column>
          </template>
          <template v-else>
            <el-table-column prop="object_key" label="对象" width="86" show-overflow-tooltip />
            <el-table-column prop="user" label="用户" min-width="85" show-overflow-tooltip />
            <el-table-column prop="rule_name" label="告警类型" min-width="130" show-overflow-tooltip />
            <el-table-column prop="severity" label="级别" width="82" />
            <el-table-column label="首次" width="126"><template #default="{ row }">{{ compactTime(row.first_fired_at) }}</template></el-table-column>
            <el-table-column label="已持续" width="74" align="right" header-align="right"><template #default="{ row }">{{ formatDuration(Number(row.duration_seconds)) }}</template></el-table-column>
            <el-table-column prop="notification_count" label="通知" width="66" sortable align="right" header-align="right" />
            <el-table-column label="最近通知" width="126"><template #default="{ row }">{{ compactTime(row.last_notified_at) }}</template></el-table-column>
            <el-table-column prop="status" label="状态" width="68" />
          </template>
        </el-table>
      </div>
      <div class="pagination-row">
        <el-pagination
          v-model:current-page="detailPage"
          :page-size="detailPageSize"
          :total="detailTotal"
          layout="prev, pager, next, total"
          @current-change="loadAlertEffectDetails"
        />
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getClusters, type ClusterItem } from '../api/assets'
import { getAlertEffectDetails, getAnalysisDashboard, getAnalysisTemplates, type AnalysisDashboard, type AnalysisPanelResult, type AnalysisTemplate } from '../api/analysis'
import AnalysisChart from '../components/analysis/AnalysisChart.vue'
import { formatNumber } from '../utils/format'
import { safeMetricMessage } from '../utils/displayErrors'

const analysisClusterStorageKey = 'ops.analysis.cluster_id'
const analysisTemplateStorageKey = 'ops.analysis.template'
const analysisRangeStorageKey = 'ops.analysis.range'
const loading = ref(false)
const router = useRouter()
const clusters = ref<ClusterItem[]>([])
const templates = ref<AnalysisTemplate[]>([])
const clusterID = ref<number>()
const templateKey = ref(storedString(analysisTemplateStorageKey, ''))
const range = ref(storedString(analysisRangeStorageKey, '7d'))
const dashboard = ref<AnalysisDashboard | null>(null)
const tablePages = ref<Record<string, number>>({})
const analysisTablePageSize = 20
const defaultRangeOptions = [
  { label: '1h', value: '1h' },
  { label: '6h', value: '6h' },
  { label: '24h', value: '24h' },
  { label: '7d', value: '7d' },
  { label: '30d', value: '30d' },
]
const alertEffectRangeOptions = [
  { label: '近1个月', value: '30d' },
  { label: '近3个月', value: '90d' },
  { label: '近半年', value: '180d' },
  { label: '近1年', value: '365d' },
  { label: '全部历史', value: 'all' },
]
const detailsLoading = ref(false)
const detailKind = ref('users')
const detailRows = ref<Record<string, unknown>[]>([])
const detailPage = ref(1)
const detailPageSize = 20
const detailTotal = ref(0)
const detailUserFilter = ref('')

const dashboardPanels = computed(() => dashboard.value?.panels || [])
const isAlertEffectTemplate = computed(() => templateKey.value === 'alert-effect-analysis')
const rangeOptions = computed(() => isAlertEffectTemplate.value ? alertEffectRangeOptions : defaultRangeOptions)

async function loadInitialData() {
  const [clusterRes, templateRes] = await Promise.all([
    getClusters({ page: 1, page_size: 100 }),
    getAnalysisTemplates(),
  ])
  clusters.value = clusterRes.items
  templates.value = templateRes.items
  const storedClusterID = storedNumber(analysisClusterStorageKey)
  clusterID.value = clusters.value.find((item) => item.id === storedClusterID)?.id || clusters.value[0]?.id
  if (!templateKey.value || !templates.value.some((item) => item.key === templateKey.value)) {
    templateKey.value = templates.value.find((item) => item.key === 'job-analysis-default')?.key || templates.value[0]?.key || ''
  }
  const selectedTemplate = templates.value.find((item) => item.key === templateKey.value)
  if (selectedTemplate?.default_range && !storedString(analysisRangeStorageKey, '')) {
    range.value = selectedTemplate.default_range
  }
  await loadDashboard()
}

async function loadDashboard() {
  if (!clusterID.value || !templateKey.value) return
  loading.value = true
  try {
    dashboard.value = await getAnalysisDashboard(templateKey.value, { cluster_id: clusterID.value, range: range.value })
    storeNumber(analysisClusterStorageKey, clusterID.value)
    storeString(analysisTemplateStorageKey, templateKey.value)
    storeString(analysisRangeStorageKey, range.value)
  } catch (error) {
    ElMessage.error('加载分析数据失败')
  } finally {
    loading.value = false
  }
  if (isAlertEffectTemplate.value) {
    detailPage.value = 1
    await loadAlertEffectDetails()
  }
}

function handleTemplateChange() {
  const selectedTemplate = templates.value.find((item) => item.key === templateKey.value)
  if (selectedTemplate?.default_range) range.value = selectedTemplate.default_range
  if (!rangeOptions.value.some((item) => item.value === range.value)) {
    range.value = rangeOptions.value[0]?.value || '7d'
  }
  loadDashboard()
}

async function loadAlertEffectDetails() {
  if (!clusterID.value || !isAlertEffectTemplate.value) return
  detailsLoading.value = true
  try {
    const res = await getAlertEffectDetails(detailKind.value, {
      cluster_id: clusterID.value,
      range: range.value,
      page: detailPage.value,
      page_size: detailPageSize,
      user: detailKind.value === 'jobs' ? detailUserFilter.value || undefined : undefined,
    })
    detailRows.value = res.items || []
    detailTotal.value = res.total || 0
  } finally {
    detailsLoading.value = false
  }
}

async function handleDetailTabChange() {
  if (detailKind.value !== 'jobs') {
    detailUserFilter.value = ''
  }
  detailPage.value = 1
  await loadAlertEffectDetails()
}

async function showUserJobs(user: unknown) {
  const username = String(user || '').trim()
  if (!username) return
  detailUserFilter.value = username
  detailKind.value = 'jobs'
  detailPage.value = 1
  await loadAlertEffectDetails()
}

async function clearDetailUserFilter() {
  detailUserFilter.value = ''
  detailPage.value = 1
  await loadAlertEffectDetails()
}

function formatPanelSummary(panel: AnalysisPanelResult) {
  if (!panel.rows.length) return '-'
  const digits = panel.unit === 's' || panel.unit === 'count' || panel.op === 'count' ? 0 : 1
  const unit = panel.unit === 'count' ? '' : panel.unit || ''
  return `${panel.summary.count} 项 / ${formatNumber(panel.summary.total, digits)}${unit}`
}

function averageColumnTitle(panel: AnalysisPanelResult) {
  if (panel.metric_variable) return '连续片段平均'
  return '平均值'
}

function paginatedPanelRows(panel: AnalysisPanelResult) {
  const page = tablePages.value[panel.key] || 1
  const start = (page - 1) * analysisTablePageSize
  return panel.rows.slice(start, start + analysisTablePageSize)
}

function openPanelRow(panel: AnalysisPanelResult, row: { label: string; fields?: Record<string, unknown> }) {
  const action = panel.row_action
  if (!action || action.type !== 'route' || !action.path) return
  const query: Record<string, string> = {}
  for (const [key, value] of Object.entries(action.query || {})) {
    query[key] = resolveRowActionValue(value, row)
  }
  router.push({ path: action.path, query })
}

function resolveRowActionValue(value: string, row: { label: string; fields?: Record<string, unknown> }) {
  if (value === '$cluster_id') return clusterID.value ? String(clusterID.value) : ''
  if (value === '$label') return row.label
  if (value.startsWith('$fields.')) return String(row.fields?.[value.slice('$fields.'.length)] || '')
  return value
}

function rowField(row: { fields?: Record<string, unknown> }, key: string) {
  return row.fields?.[key]
}

function numberField(row: { fields?: Record<string, unknown> }, key: string) {
  const value = Number(row.fields?.[key])
  return Number.isFinite(value) ? value : undefined
}

function formatAnalysisValue(value: number | undefined, unit: string) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '-'
  const digits = unit === 's' || unit === 'count' ? 0 : 1
  const suffix = unit === 'count' ? '' : unit
  return `${formatNumber(value, digits)}${suffix || ''}`
}

function formatDuration(value?: number) {
  if (typeof value !== 'number' || !Number.isFinite(value) || value <= 0) return '-'
  if (value >= 86400) return `${formatNumber(value / 86400, 1)}d`
  if (value >= 3600) return `${formatNumber(value / 3600, 1)}h`
  if (value >= 60) return `${formatNumber(value / 60, 0)}m`
  return `${formatNumber(value, 0)}s`
}

function panelScopeText(panel: AnalysisPanelResult) {
  const filterText = panel.filters && Object.keys(panel.filters).length
    ? `，过滤：${Object.entries(panel.filters).map(([key, value]) => `${key}=${value}`).join('、')}`
    : ''
  if (panel.metric_variable) {
  return `采样变量：${panel.metric_variable}，阈值：${panel.condition} ${panel.threshold}${panel.unit || ''}，连续至少：${formatDuration(panel.min_sustained_seconds)}，最少样本：${panel.min_samples}`
  }
  return `统计口径：${panel.op}(${panel.metric})，分组：${panel.group_by}${filterText}`
}

function formatTime(value?: string) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function compactTime(value?: string) {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '-'
  const pad = (item: number) => String(item).padStart(2, '0')
  return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function storedNumber(key: string) {
  if (typeof window === 'undefined') return undefined
  const value = Number(window.localStorage.getItem(key))
  return Number.isFinite(value) && value > 0 ? value : undefined
}

function storedString(key: string, fallback: string) {
  if (typeof window === 'undefined') return fallback
  return window.localStorage.getItem(key) || fallback
}

function storeNumber(key: string, value?: number) {
  if (typeof window === 'undefined' || !value) return
  window.localStorage.setItem(key, String(value))
}

function storeString(key: string, value: string) {
  if (typeof window === 'undefined') return
  window.localStorage.setItem(key, value)
}

watch(range, () => loadDashboard())

onMounted(() => {
  loadInitialData().catch(() => ElMessage.error('加载分析配置失败'))
})
</script>

<style scoped>
.analysis-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 12px;
}

.cluster-select {
  width: 240px;
}

.template-select {
  width: 220px;
}

.analysis-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 18px;
  color: #6b7280;
  font-size: 13px;
  margin: 0 0 12px;
}

.analysis-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 14px;
}

.analysis-panel {
  min-width: 0;
  background: #ffffff;
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  padding: 14px;
}

.analysis-panel__header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 8px;
}

.analysis-panel__header > div {
  min-width: 0;
}

.analysis-panel__title {
  color: #111827;
  font-size: 15px;
  font-weight: 650;
}

.analysis-panel__meta {
  color: #6b7280;
  font-size: 12px;
  margin-top: 3px;
}

.analysis-panel__summary {
  flex: 0 0 auto;
  color: #1f2937;
  font-size: 13px;
  white-space: nowrap;
}

.analysis-table {
  margin-top: 8px;
}

.analysis-table :deep(.el-table__row) {
  cursor: pointer;
}

.analysis-pagination {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
  margin-top: 10px;
}

.analysis-detail {
  margin-top: 18px;
  padding: 18px;
}

.analysis-detail__header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 10px;
}

.analysis-detail__title {
  color: #111827;
  font-size: 16px;
  font-weight: 700;
}

.analysis-detail__meta {
  margin-top: 4px;
  color: #6b7280;
  font-size: 12px;
}

.analysis-detail-table {
  width: 100%;
  font-size: 12px;
}

.analysis-detail :deep(.el-tabs__header) {
  margin: 0 0 12px;
}

.analysis-detail :deep(.el-tabs__nav-wrap) {
  padding: 0 4px;
}

.analysis-detail-table-wrap {
  overflow: hidden;
  border: 1px solid #e5e7eb;
  border-radius: 8px;
  background: #ffffff;
}

.analysis-detail-table :deep(.el-table__header th) {
  background: #f8fafc;
  color: #475569;
  font-weight: 650;
}

.analysis-detail-table :deep(.el-table__cell) {
  padding: 7px 4px;
}

.analysis-detail-table :deep(.cell) {
  padding: 0 4px;
  line-height: 1.35;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  word-break: keep-all;
}

.analysis-detail-table :deep(th .cell) {
  font-size: 11px;
  line-height: 1.2;
  white-space: nowrap;
}

.pagination-row {
  display: flex;
  justify-content: flex-end;
  padding: 14px 4px 0;
}

.option-code {
  color: #94a3b8;
  float: right;
  font-size: 12px;
  margin-left: 12px;
}

@media (max-width: 1100px) {
  .analysis-grid {
    grid-template-columns: 1fr;
  }

  .analysis-toolbar {
    align-items: stretch;
    flex-direction: column;
  }

  .cluster-select,
  .template-select {
    width: 100%;
  }
}
</style>
