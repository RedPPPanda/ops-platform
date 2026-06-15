<template>
  <section class="panel">
    <div class="table-toolbar history-toolbar">
      <el-select v-model="clusterId" placeholder="集群" class="filter-select">
        <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
      </el-select>
      <el-input v-model="jobId" placeholder="作业 ID" clearable class="search-input" />
      <el-input v-model="user" placeholder="用户" clearable class="search-input" />
      <el-input v-model="partition" placeholder="分区" clearable class="search-input" />
      <el-select v-if="activeTab !== 'events'" v-model="state" placeholder="状态" clearable class="filter-select">
        <el-option label="运行中" value="RUNNING" />
        <el-option label="排队中" value="PENDING" />
        <el-option label="已完成" value="COMPLETED" />
        <el-option label="已离开队列" value="ENDED" />
        <el-option label="失败" value="FAILED" />
        <el-option label="取消" value="CANCELLED" />
        <el-option label="超时" value="TIMEOUT" />
      </el-select>
      <el-select v-if="activeTab === 'events'" v-model="eventType" placeholder="事件类型" clearable class="filter-select">
        <el-option label="首次观测" value="observed" />
        <el-option label="状态变化" value="state_change" />
        <el-option label="原因变化" value="reason_change" />
        <el-option label="健康变化" value="health_change" />
      </el-select>
    </div>

    <el-tabs v-model="activeTab" class="history-tabs">
      <el-tab-pane label="当前归档" name="current">
        <el-table :data="currentItems" v-loading="loading" border :default-sort="defaultTableSort" @sort-change="handleSortChange">
          <el-table-column prop="job_id" label="作业 ID" min-width="130" sortable="custom" />
          <el-table-column prop="user" label="用户" min-width="110" sortable="custom" />
          <el-table-column prop="job_name" label="名称" min-width="150" show-overflow-tooltip sortable="custom" />
          <el-table-column prop="partition" label="分区" width="110" sortable="custom" />
          <el-table-column prop="record_type" label="记录类型" width="130">
            <template #default="{ row }">
              <el-tooltip v-if="row.record_note" :content="row.record_note" placement="top">
                <el-tag :type="recordTypeTagType(row.record_type)" effect="plain">{{ recordTypeText(row) }}</el-tag>
              </el-tooltip>
              <el-tag v-else :type="recordTypeTagType(row.record_type)" effect="plain">{{ recordTypeText(row) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="state" label="状态" width="110" sortable="custom">
            <template #default="{ row }">
              <el-tag :type="stateTagType(row.state)">{{ stateText(row.state) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="health" label="健康" width="100" sortable="custom">
            <template #default="{ row }">
              <el-tag :type="healthTagType(row.health)">{{ healthText(row.health) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="reason" label="原因" min-width="180" show-overflow-tooltip sortable="custom" />
          <el-table-column prop="start_time" label="开始时间" min-width="170" sortable="custom">
            <template #default="{ row }">{{ formatTime(row.start_time) }}</template>
          </el-table-column>
          <el-table-column prop="active" label="归档状态" width="100" sortable="custom">
            <template #default="{ row }">
              <el-tag :type="row.active ? 'success' : 'info'">{{ row.active ? '活跃' : '离线' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="操作" width="110" fixed="right">
            <template #default="{ row }">
              <div class="row-actions">
                <el-button size="small" @click="openJobAnalysis(row)">详细信息</el-button>
              </div>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="历史终态" name="history">
        <el-table :data="historyItems" v-loading="loading" border :default-sort="defaultTableSort" @sort-change="handleSortChange">
          <el-table-column prop="job_id" label="作业 ID" min-width="130" sortable="custom" />
          <el-table-column prop="user" label="用户" min-width="110" sortable="custom" />
          <el-table-column prop="job_name" label="名称" min-width="150" show-overflow-tooltip sortable="custom" />
          <el-table-column prop="partition" label="分区" width="110" sortable="custom" />
          <el-table-column prop="record_type" label="记录类型" width="130">
            <template #default="{ row }">
              <el-tooltip v-if="row.record_note" :content="row.record_note" placement="top">
                <el-tag :type="recordTypeTagType(row.record_type)" effect="plain">{{ recordTypeText(row) }}</el-tag>
              </el-tooltip>
              <el-tag v-else :type="recordTypeTagType(row.record_type)" effect="plain">{{ recordTypeText(row) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="final_state" label="终态" width="110" sortable="custom">
            <template #default="{ row }">
              <el-tag :type="stateTagType(row.final_state)">{{ stateText(row.final_state) }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column prop="reason" label="原因" min-width="180" show-overflow-tooltip sortable="custom" />
          <el-table-column prop="start_time" label="开始时间" min-width="170" sortable="custom">
            <template #default="{ row }">{{ formatTime(jobStartTime(row)) }}</template>
          </el-table-column>
          <el-table-column prop="end_observed_at" label="结束时间" min-width="170" sortable="custom">
            <template #default="{ row }">{{ formatTime(jobEndTime(row)) }}</template>
          </el-table-column>
          <el-table-column label="操作" width="110" fixed="right">
            <template #default="{ row }">
              <div class="row-actions">
                <el-button size="small" @click="openJobAnalysis(row)">详细信息</el-button>
              </div>
            </template>
          </el-table-column>
        </el-table>
      </el-tab-pane>

      <el-tab-pane label="事件流水" name="events">
        <el-table :data="eventItems" v-loading="loading" border :default-sort="defaultTableSort" @sort-change="handleSortChange">
          <el-table-column prop="observed_at" label="时间" min-width="170" sortable="custom">
            <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
          </el-table-column>
          <el-table-column prop="job_id" label="作业 ID" min-width="130" sortable="custom" />
          <el-table-column prop="event_type" label="类型" width="120" sortable="custom">
            <template #default="{ row }">{{ eventTypeText(row.event_type) }}</template>
          </el-table-column>
          <el-table-column label="变化内容" min-width="180">
            <template #default="{ row }">
              {{ eventChangeText(row) }}
            </template>
          </el-table-column>
          <el-table-column prop="reason" label="原因" min-width="180" show-overflow-tooltip sortable="custom" />
          <el-table-column prop="message" label="说明" min-width="220" show-overflow-tooltip sortable="custom" />
        </el-table>
      </el-tab-pane>
    </el-tabs>

    <div class="pagination">
      <el-pagination
        background
        layout="prev, pager, next"
        :total="total"
        :page-size="pageSize"
        v-model:current-page="page"
        @current-change="loadData"
      />
    </div>
  </section>
</template>

<script setup lang="ts">
import type { ClusterItem } from '../../api/assets'
import type {
  JobArchiveCurrent,
  JobArchiveEvent,
  JobArchiveHistory,
} from '../../api/jobArchive'
import type { ArchiveJob, JobHistoryTab } from '../../modules/jobArchive/types'

const activeTab = defineModel<JobHistoryTab>('activeTab', { required: true })
const clusterId = defineModel<number | undefined>('clusterId', { required: true })
const eventType = defineModel<string>('eventType', { required: true })
const jobId = defineModel<string>('jobId', { required: true })
const page = defineModel<number>('page', { required: true })
const partition = defineModel<string>('partition', { required: true })
const state = defineModel<string>('state', { required: true })
const user = defineModel<string>('user', { required: true })

defineProps<{
  clusters: ClusterItem[]
  currentItems: JobArchiveCurrent[]
  defaultTableSort: { prop: string; order: 'ascending' | 'descending' }
  eventChangeText: (row: JobArchiveEvent) => string
  eventItems: JobArchiveEvent[]
  eventTypeText: (value?: string) => string
  formatTime: (value?: string | null) => string
  handleSortChange: (event: { prop?: string; order?: 'ascending' | 'descending' | null }) => void
  healthTagType: (value?: string) => string
  healthText: (value?: string) => string
  historyItems: JobArchiveHistory[]
  jobEndTime: (row: ArchiveJob) => string | null | undefined
  jobStartTime: (row: ArchiveJob) => string | null | undefined
  loadData: () => void
  loading: boolean
  openJobAnalysis: (row: ArchiveJob) => void
  pageSize: number
  recordTypeTagType: (value?: string) => string
  recordTypeText: (row?: Partial<ArchiveJob>) => string
  stateTagType: (value?: string) => string
  stateText: (value?: string) => string
  total: number
}>()
</script>

<style scoped>
.history-toolbar {
  flex-wrap: wrap;
  justify-content: flex-start;
  margin-bottom: 12px;
}

.history-toolbar > * {
  flex: 0 0 auto;
}

.search-input {
  width: 180px;
  max-width: 100%;
}

.filter-select {
  width: 160px;
}

.history-tabs {
  margin-top: 4px;
}

.pagination {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  justify-content: flex-end;
  gap: 6px;
  margin-top: 16px;
}

.row-actions {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
  white-space: nowrap;
}

.row-actions :deep(.el-button + .el-button) {
  margin-left: 0;
}
</style>
