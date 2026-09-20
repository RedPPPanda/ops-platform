<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">作业监控</h1>
        <p class="page-subtitle">基于 Slurm 与节点侧 Job 指标展示当前作业资源占用</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
      </el-space>
    </div>

    <JobFilterToolbar
      v-model:cluster-id="clusterID"
      v-model:job-id="jobID"
      v-model:user="user"
      v-model:node="node"
      v-model:sort-by="sortBy"
      :clusters="clusters"
      :sort-options="sortOptions"
      @sort-by-change="handleSortByChange"
    />

    <JobOverview v-model:ranking-tab="rankingTab" :response="response" :config="jobConfig" />

    <JobRecordsTable
      v-model:page="jobPage"
      v-model:page-size="jobPageSize"
      v-model:state-filter="stateFilter"
      :response="response"
      :config="jobConfig"
      :records="jobRecords"
      :cluster-id="clusterID"
      :loading="loading"
      :show-gpu-uuid="showGPUUUID"
      @sort-change="handleJobTableSort"
      @page-change="handleJobPageChange"
      @page-size-change="handleJobPageSizeChange"
      @open-record="openRecordDetail"
    />

    <JobRecordDrawer
      v-model="recordDetailVisible"
      v-model:active-tab="recordDetailTab"
      :record="selectedRecord"
      :cluster-id="clusterID"
      :config="jobConfig"
      :trend-loading="detailTrendLoading"
      :trend-message="detailTrendMessage"
      :trend-range-options="detailTrendRangeOptions"
      v-model:trend-range-mode="detailTrendRangeMode"
      v-model:trend-time-range="detailTrendTimeRange"
      :trend-samples="detailTrendSamples"
      @trend-range-change="reloadRecordTrendSamples"
      @trend-time-range-change="onDetailTrendTimeRangeChange"
      @trend-refresh="reloadRecordTrendSamples"
    />
  </div>
</template>

<script setup lang="ts">
import { Refresh } from '@element-plus/icons-vue'
import JobFilterToolbar from '../components/jobMonitoring/JobFilterToolbar.vue'
import JobOverview from '../components/jobMonitoring/JobOverview.vue'
import JobRecordsTable from '../components/jobMonitoring/JobRecordsTable.vue'
import JobRecordDrawer from '../components/jobMonitoring/JobRecordDrawer.vue'
import { useJobMonitoringPage } from '../modules/jobMonitoring/useJobMonitoringPage'

const {
  loading,
  clusters,
  clusterID,
  jobID,
  user,
  node,
  stateFilter,
  sortBy,
  showGPUUUID,
  rankingTab,
  response,
  selectedRecord,
  recordDetailVisible,
  recordDetailTab,
  detailTrendLoading,
  detailTrendMessage,
  detailTrendRangeMode,
  detailTrendRangeOptions,
  detailTrendSamples,
  detailTrendTimeRange,
  jobPage,
  jobPageSize,
  jobConfig,
  sortOptions,
  jobRecords,
  loadData,
  handleJobPageSizeChange,
  handleJobPageChange,
  handleSortByChange,
  handleJobTableSort,
  openRecordDetail,
  reloadRecordTrendSamples,
  onDetailTrendTimeRangeChange,
} = useJobMonitoringPage()
</script>
