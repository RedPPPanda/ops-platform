<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">作业历史</h1>
        <p class="page-subtitle">归档作业当前态、终态记录和生命周期事件</p>
      </div>
      <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
    </div>

    <JobHistoryListPanel
      v-model:active-tab="activeTab"
      v-model:cluster-id="clusterID"
      v-model:event-type="eventType"
      v-model:job-id="jobID"
      v-model:page="page"
      v-model:partition="partition"
      v-model:state="state"
      v-model:user="user"
      :clusters="clusters"
      :current-items="currentItems"
      :default-table-sort="defaultTableSort"
      :event-change-text="eventChangeText"
      :event-items="eventItems"
      :event-type-text="eventTypeText"
      :format-time="formatTime"
      :handle-sort-change="handleSortChange"
      :health-tag-type="healthTagType"
      :health-text="healthText"
      :history-items="historyItems"
      :job-end-time="jobEndTime"
      :job-start-time="jobStartTime"
      :load-data="loadData"
      :loading="loading"
      :open-job-analysis="openJobAnalysis"
      :page-size="pageSize"
      :record-type-tag-type="recordTypeTagType"
      :record-type-text="recordTypeText"
      :state-tag-type="stateTagType"
      :state-text="stateText"
      :total="total"
    />

    <JobArchiveDetailDrawer
      v-model:visible="analysisDrawerVisible"
      v-model:analysis-range-mode="analysisRangeMode"
      v-model:analysis-tab="analysisTab"
      v-model:analysis-time-range="analysisTimeRange"
      :analysis-events="analysisEvents"
      :analysis-loading="analysisLoading"
      :analysis-range-options="analysisRangeOptions"
      :analysis-tab-options="analysisTabOptions"
      :execution-rows="executionRows"
      :gpu-detail="gpuDetail"
      :gpu-detail-columns="gpuDetailColumns"
      :gpu-detail-rows="gpuDetailRows"
      :latest-node-rows="latestNodeRows"
      :node-samples="nodeSamples"
      :node-utilization-panels="nodeUtilizationPanels"
      :on-analysis-time-range-change="onAnalysisTimeRangeChange"
      :reload-job-analysis="reloadJobAnalysis"
      :remember-analysis-scroll="rememberAnalysisScroll"
      :resource-summary-rows="resourceSummaryRows"
      :restore-analysis-scroll="restoreAnalysisScroll"
      :samples="samples"
      :selected-job="selectedJob"
      :trend-samples="trendSamples"
    />
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { Refresh } from '@element-plus/icons-vue'
import JobArchiveDetailDrawer from '../components/jobArchive/JobArchiveDetailDrawer.vue'
import JobHistoryListPanel from '../components/jobArchive/JobHistoryListPanel.vue'
import {
  eventChangeText,
  eventTypeText,
  formatTime,
  healthTagType,
  healthText,
  jobEndTime,
  jobStartTime,
  recordTypeTagType,
  recordTypeText,
  stateTagType,
  stateText,
} from '../modules/jobArchive/display'
import { useJobArchiveAnalysis } from '../modules/jobArchive/useJobArchiveAnalysis'
import { useJobHistoryData } from '../modules/jobArchive/useJobHistoryData'
import type { ArchiveJob } from '../modules/jobArchive/types'

const {
  activeTab,
  clusterID,
  clusters,
  currentItems,
  defaultTableSort,
  eventItems,
  eventType,
  handleSortChange,
  historyItems,
  initialize,
  jobID,
  loadData,
  loading,
  page,
  pageSize,
  partition,
  state,
  total,
  user,
} = useJobHistoryData()

const {
  analysisDrawerVisible,
  analysisEvents,
  analysisLoading,
  analysisRangeMode,
  analysisRangeOptions,
  analysisTab,
  analysisTabOptions,
  analysisTimeRange,
  executionRows,
  gpuDetail,
  gpuDetailColumns,
  gpuDetailRows,
  latestNodeRows,
  nodeSamples,
  nodeUtilizationPanels,
  onAnalysisTimeRangeChange,
  openJobAnalysis,
  reloadJobAnalysis,
  rememberAnalysisScroll,
  resourceSummaryRows,
  restoreAnalysisScroll,
  samples,
  selectedJob,
  trendSamples,
} = useJobArchiveAnalysis()

const route = useRoute()
const openedRouteDetailKey = ref('')
const routeDetailKey = computed(() => route.fullPath)
const shouldOpenRouteDetail = computed(() => routeQueryString('open_detail') === '1' || routeQueryString('detail') === '1')

function routeQueryString(key: string) {
  const value = route.query[key]
  if (Array.isArray(value)) return value[0] || ''
  return value ? String(value) : ''
}

function routeJobRow() {
  const targetJobID = routeQueryString('job_id').trim()
  if (!targetJobID) return null
  const targetClusterID = Number(routeQueryString('cluster_id'))
  const matches = (row: ArchiveJob) => {
    if (String(row.job_id) !== targetJobID) return false
    return !Number.isFinite(targetClusterID) || targetClusterID <= 0 || row.cluster_id === targetClusterID
  }
  if (activeTab.value === 'history') return historyItems.value.find(matches) || null
  return currentItems.value.find(matches) || historyItems.value.find(matches) || null
}

async function openRouteJobDetail() {
  if (!shouldOpenRouteDetail.value || loading.value || openedRouteDetailKey.value === routeDetailKey.value) return
  const row = routeJobRow()
  if (!row) return
  openedRouteDetailKey.value = routeDetailKey.value
  await nextTick()
  openJobAnalysis(row)
}

watch([currentItems, historyItems, loading, routeDetailKey], openRouteJobDetail, { flush: 'post' })

onMounted(async () => {
  await initialize()
  openRouteJobDetail()
})
</script>
