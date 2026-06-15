<template>
  <div class="page">
    <div class="page-header">
      <div>
        <h1 class="page-title">告警事件</h1>
        <p class="page-subtitle">告警触发、恢复与确认状态</p>
      </div>
      <el-space>
        <el-button :icon="Refresh" :loading="loading" @click="loadData">刷新</el-button>
        <el-button type="primary" :loading="evaluating" @click="runEvaluate">评估告警</el-button>
      </el-space>
    </div>

    <section class="panel">
      <div class="table-toolbar event-toolbar">
        <el-input v-model="keyword" placeholder="搜索标题/主机/说明" clearable class="search-input" />
        <el-select v-model="status" placeholder="状态" clearable class="filter-select">
          <el-option label="firing" value="firing" />
          <el-option label="acknowledged" value="acknowledged" />
          <el-option label="resolved" value="resolved" />
        </el-select>
        <el-select v-if="activeView === 'history'" v-model="action" placeholder="动作" clearable class="filter-select">
          <el-option label="firing" value="firing" />
          <el-option label="firing_update" value="firing_update" />
          <el-option label="acknowledged" value="acknowledged" />
          <el-option label="resolved" value="resolved" />
          <el-option label="refiring" value="refiring" />
        </el-select>
        <el-select v-model="severity" placeholder="等级" clearable class="filter-select">
          <el-option label="warning" value="warning" />
          <el-option label="critical" value="critical" />
        </el-select>
        <el-select v-model="clusterID" placeholder="集群" clearable class="filter-select">
          <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
        </el-select>
      </div>
      <div class="panel-body">
        <el-tabs v-model="activeView" @tab-change="handleViewChange">
          <el-tab-pane label="当前事件" name="current">
            <el-table :data="items" v-loading="loading" border>
              <el-table-column prop="title" label="告警" min-width="170" />
              <el-table-column label="集群" min-width="140">
                <template #default="{ row }">{{ row.cluster?.name || row.cluster_id }}</template>
              </el-table-column>
              <el-table-column prop="hostname" label="节点" min-width="150" />
              <el-table-column label="值" width="120">
                <template #default="{ row }">{{ formatValue(row.value) }}{{ row.unit || '' }}</template>
              </el-table-column>
              <el-table-column prop="severity" label="等级" width="100">
                <template #default="{ row }">
                  <el-tag :type="row.severity === 'critical' ? 'danger' : 'warning'">{{ row.severity }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column prop="status" label="状态" width="120">
                <template #default="{ row }">
                  <el-tag :type="eventStatusType(row.status)">{{ row.status }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column label="首次触发" min-width="170">
                <template #default="{ row }">{{ formatTime(row.first_fired_at) }}</template>
              </el-table-column>
              <el-table-column label="最近触发" min-width="170">
                <template #default="{ row }">{{ formatTime(row.last_fired_at) }}</template>
              </el-table-column>
              <el-table-column prop="message" label="说明" min-width="220" show-overflow-tooltip />
              <el-table-column label="操作" width="110" fixed="right">
                <template #default="{ row }">
                  <el-button size="small" :disabled="row.status === 'resolved' || row.status === 'acknowledged'" @click="ack(row)">确认</el-button>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>
          <el-tab-pane label="历史流水" name="history">
            <el-table :data="historyItems" v-loading="loading" border>
              <el-table-column prop="title" label="告警" min-width="170" />
              <el-table-column label="集群" min-width="140">
                <template #default="{ row }">{{ row.cluster?.name || row.cluster_id }}</template>
              </el-table-column>
              <el-table-column prop="hostname" label="对象" min-width="150" />
              <el-table-column prop="action" label="动作" width="130" />
              <el-table-column label="状态变化" width="160">
                <template #default="{ row }">{{ row.status_before || '-' }} -> {{ row.status_after || '-' }}</template>
              </el-table-column>
              <el-table-column label="值" width="120">
                <template #default="{ row }">{{ formatValue(row.value) }}{{ row.unit || '' }}</template>
              </el-table-column>
              <el-table-column prop="severity" label="等级" width="100">
                <template #default="{ row }">
                  <el-tag :type="row.severity === 'critical' ? 'danger' : 'warning'">{{ row.severity }}</el-tag>
                </template>
              </el-table-column>
              <el-table-column prop="actor" label="操作人" width="120" />
              <el-table-column label="发生时间" min-width="170">
                <template #default="{ row }">{{ formatTime(row.occurred_at) }}</template>
              </el-table-column>
              <el-table-column prop="message" label="说明" min-width="240" show-overflow-tooltip />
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
      </div>
    </section>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { getClusters, type ClusterItem } from '../api/assets'
import { formatNumber } from '../utils/format'
import {
  acknowledgeAlertEvent,
  evaluateAlertRules,
  getAlertEventHistory,
  getAlertEvents,
  type AlertEventItem,
  type AlertEventHistoryItem,
} from '../api/alertRules'

const pageSize = 50
const loading = ref(false)
const evaluating = ref(false)
const activeView = ref<'current' | 'history'>('current')
const keyword = ref('')
const status = ref('firing')
const action = ref('')
const severity = ref('')
const clusterID = ref<number | undefined>()
const items = ref<AlertEventItem[]>([])
const historyItems = ref<AlertEventHistoryItem[]>([])
const clusters = ref<ClusterItem[]>([])
const total = ref(0)
const page = ref(1)

async function loadData() {
  loading.value = true
  try {
    const dataRequest = activeView.value === 'history'
      ? getAlertEventHistory({
          page: page.value,
          page_size: pageSize,
          keyword: keyword.value,
          status: status.value,
          action: action.value,
          severity: severity.value,
          cluster_id: clusterID.value,
        })
      : getAlertEvents({
          page: page.value,
          page_size: pageSize,
          keyword: keyword.value,
          status: status.value,
          severity: severity.value,
          cluster_id: clusterID.value,
        })
    const [eventsRes, clustersRes] = await Promise.all([
      dataRequest,
      getClusters({ page: 1, page_size: 100 }),
    ])
    if (activeView.value === 'history') historyItems.value = eventsRes.items as AlertEventHistoryItem[]
    else items.value = eventsRes.items as AlertEventItem[]
    total.value = eventsRes.total
    clusters.value = clustersRes.items
  } catch (error) {
    ElMessage.error('加载告警事件失败')
  } finally {
    loading.value = false
  }
}

function handleViewChange() {
  page.value = 1
  loadData()
}

async function runEvaluate() {
  evaluating.value = true
  try {
    const result = await evaluateAlertRules()
    ElMessage.success(`评估完成：触发 ${result.firing}，恢复 ${result.resolved}，错误 ${result.errors}`)
    await loadData()
  } catch (error) {
    ElMessage.error('评估告警失败')
  } finally {
    evaluating.value = false
  }
}

async function ack(item: AlertEventItem) {
  try {
    await acknowledgeAlertEvent(item.id)
    ElMessage.success('告警已确认')
    await loadData()
  } catch (error) {
    ElMessage.error('确认告警失败')
  }
}

function eventStatusType(value: string) {
  if (value === 'firing') return 'danger'
  if (value === 'acknowledged') return 'warning'
  if (value === 'resolved') return 'success'
  return 'info'
}

function formatValue(value?: number) {
  return formatNumber(value, 1)
}

function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

watch([keyword, status, action, severity, clusterID], () => {
  page.value = 1
  loadData()
})

onMounted(loadData)
</script>

<style scoped>
.event-toolbar {
  flex-wrap: wrap;
  justify-content: flex-start;
}

.search-input {
  max-width: 260px;
}

.filter-select {
  width: 160px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
