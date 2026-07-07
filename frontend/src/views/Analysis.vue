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
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getClusters, type ClusterItem } from '../api/assets'
import { getAnalysisDashboard, getAnalysisTemplates, type AnalysisDashboard, type AnalysisPanelResult, type AnalysisTemplate } from '../api/analysis'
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
const rangeOptions = [
  { label: '1h', value: '1h' },
  { label: '6h', value: '6h' },
  { label: '24h', value: '24h' },
  { label: '7d', value: '7d' },
  { label: '30d', value: '30d' },
]

const dashboardPanels = computed(() => dashboard.value?.panels || [])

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
    templateKey.value = templates.value[0]?.key || ''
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
}

function handleTemplateChange() {
  const selectedTemplate = templates.value.find((item) => item.key === templateKey.value)
  if (selectedTemplate?.default_range) range.value = selectedTemplate.default_range
  loadDashboard()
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
