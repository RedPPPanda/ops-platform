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
          <el-option label="普通" value="info" />
          <el-option label="警告" value="warning" />
          <el-option label="严重" value="critical" />
        </el-select>
        <el-select v-model="clusterID" placeholder="集群" clearable class="filter-select">
          <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
        </el-select>
      </div>
      <div class="panel-body">
        <el-tabs v-model="activeView" @tab-change="handleViewChange">
          <el-tab-pane label="全部告警" name="current">
            <el-table :data="items" v-loading="loading" border>
              <el-table-column prop="title" label="告警" min-width="170" />
              <el-table-column label="集群" min-width="140">
                <template #default="{ row }">{{ row.cluster?.name || row.cluster_id }}</template>
              </el-table-column>
              <el-table-column prop="hostname" label="对象" min-width="150" />
              <el-table-column prop="severity" label="等级" width="100">
                <template #default="{ row }">
                  <SeverityBadge :severity="row.severity" size="small" />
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
              <el-table-column label="操作" width="250" fixed="right">
                <template #default="{ row }">
                  <el-space>
                    <el-button size="small" @click="openCurrentDetail(row)">详情</el-button>
                    <el-button size="small" type="primary" plain :disabled="!eventTargetRoute(row)" @click="goEventTarget(row)">查看对象</el-button>
                    <el-button size="small" :disabled="row.status === 'resolved' || row.status === 'acknowledged'" @click="ack(row)">确认</el-button>
                  </el-space>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>
          <el-tab-pane label="存储告警" name="storage">
            <el-alert
              v-if="storageAlertsStatus === 'unavailable'"
              title="存储告警数据不可用"
              :description="storageReasonText(storageAlertsReason)"
              type="info"
              :closable="false"
              show-icon
            />
            <el-table v-else :data="storageItems" v-loading="loading" border>
              <el-table-column prop="provider" label="Provider" width="110" />
              <el-table-column prop="filesystem" label="文件系统" min-width="130" />
              <el-table-column prop="fileset" label="Fileset" min-width="130" />
              <el-table-column prop="object_type" label="对象类型" min-width="120" />
              <el-table-column prop="object_name" label="对象" min-width="150" />
              <el-table-column prop="node" label="节点" min-width="140" />
              <el-table-column prop="metric" label="指标" min-width="150" />
              <el-table-column label="当前值" min-width="120">
                <template #default="{ row }">{{ storageValue(row.current_value, row.unit) }}</template>
              </el-table-column>
              <el-table-column label="阈值" min-width="110">
                <template #default="{ row }">{{ storageValue(row.threshold, row.unit) }}</template>
              </el-table-column>
              <el-table-column label="等级" width="100">
                <template #default="{ row }"><SeverityBadge :severity="row.severity" size="small" /></template>
              </el-table-column>
              <el-table-column prop="status" label="状态" width="110" />
              <el-table-column label="最近触发" min-width="170">
                <template #default="{ row }">{{ formatTime(row.last_fired_at) }}</template>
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
              <el-table-column prop="severity" label="等级" width="100">
                <template #default="{ row }">
                  <SeverityBadge :severity="row.severity" size="small" />
                </template>
              </el-table-column>
              <el-table-column label="发生时间" min-width="170">
                <template #default="{ row }">{{ formatTime(row.occurred_at) }}</template>
              </el-table-column>
              <el-table-column label="操作" width="190" fixed="right">
                <template #default="{ row }">
                  <el-space>
                    <el-button size="small" @click="openHistoryDetail(row)">详情</el-button>
                    <el-button size="small" type="primary" plain :disabled="!historyTargetRoute(row)" @click="goHistoryTarget(row)">查看对象</el-button>
                  </el-space>
                </template>
              </el-table-column>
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

    <el-drawer v-model="historyDetailVisible" title="历史流水详情" size="520px">
      <el-descriptions v-if="selectedHistory" :column="1" border>
        <el-descriptions-item label="告警">{{ selectedHistory.title }}</el-descriptions-item>
        <el-descriptions-item label="集群">{{ selectedHistory.cluster?.name || selectedHistory.cluster_id }}</el-descriptions-item>
        <el-descriptions-item label="对象">{{ selectedHistory.hostname || '-' }}</el-descriptions-item>
        <el-descriptions-item label="动作">{{ selectedHistory.action || '-' }}</el-descriptions-item>
        <el-descriptions-item label="状态变化">{{ selectedHistory.status_before || '-' }} -> {{ selectedHistory.status_after || '-' }}</el-descriptions-item>
        <el-descriptions-item label="等级">
          <SeverityBadge :severity="selectedHistory.severity" />
        </el-descriptions-item>
        <el-descriptions-item label="值">{{ formatValue(selectedHistory.value) }}{{ selectedHistory.unit || '' }}</el-descriptions-item>
        <el-descriptions-item label="操作人">{{ selectedHistory.actor || '-' }}</el-descriptions-item>
        <el-descriptions-item label="发生时间">{{ formatTime(selectedHistory.occurred_at) }}</el-descriptions-item>
        <el-descriptions-item label="说明">{{ selectedHistory.message || '-' }}</el-descriptions-item>
      </el-descriptions>
      <div class="history-detail-actions">
        <el-button type="primary" :disabled="!selectedHistory || !historyTargetRoute(selectedHistory)" @click="selectedHistory && goHistoryTarget(selectedHistory)">
          查看对象
        </el-button>
      </div>
    </el-drawer>

    <el-drawer v-model="currentDetailVisible" title="当前事件详情" size="520px">
      <el-descriptions v-if="selectedEvent" :column="1" border>
        <el-descriptions-item label="告警">{{ selectedEvent.title }}</el-descriptions-item>
        <el-descriptions-item label="集群">{{ selectedEvent.cluster?.name || selectedEvent.cluster_id }}</el-descriptions-item>
        <el-descriptions-item label="对象">{{ selectedEvent.hostname || '-' }}</el-descriptions-item>
        <el-descriptions-item label="等级"><SeverityBadge :severity="selectedEvent.severity" /></el-descriptions-item>
        <el-descriptions-item label="系统状态">
          <el-tag :type="eventStatusType(selectedEvent.status)">{{ selectedEvent.status || '-' }}</el-tag>
        </el-descriptions-item>
        <el-descriptions-item label="人工处理状态">{{ handlingStatus(selectedEvent) }}</el-descriptions-item>
        <el-descriptions-item label="值">{{ formatValue(selectedEvent.value) }}{{ selectedEvent.unit || '' }}</el-descriptions-item>
        <el-descriptions-item label="首次触发">{{ formatTime(selectedEvent.first_fired_at) }}</el-descriptions-item>
        <el-descriptions-item label="最近触发">{{ formatTime(selectedEvent.last_fired_at) }}</el-descriptions-item>
        <el-descriptions-item label="确认人">{{ selectedEvent.acknowledged_by || '-' }}</el-descriptions-item>
        <el-descriptions-item label="确认时间">{{ formatTime(selectedEvent.acknowledged_at) }}</el-descriptions-item>
        <el-descriptions-item label="处理记录">{{ selectedEvent.acknowledged_at ? '已记录告警确认' : '暂无人工处理记录' }}</el-descriptions-item>
        <el-descriptions-item label="说明">{{ selectedEvent.message || '-' }}</el-descriptions-item>
      </el-descriptions>
      <div class="history-detail-actions">
        <el-button type="primary" :disabled="!selectedEvent || !eventTargetRoute(selectedEvent)" @click="selectedEvent && goEventTarget(selectedEvent)">
          查看对象
        </el-button>
      </div>
    </el-drawer>
  </div>
</template>

<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Refresh } from '@element-plus/icons-vue'
import { useRoute, useRouter } from 'vue-router'
import { useDebouncedCallback } from '../composables/useDebouncedCallback'
import { getClusters, type ClusterItem } from '../api/assets'
import { filterVisibleOperationalClusters } from '../utils/clusterVisibility'
import { formatNumber } from '../utils/format'
import {
  acknowledgeAlertEvent,
  evaluateAlertRules,
  getAlertEventHistory,
  getAlertEvents,
  type AlertEventItem,
  type AlertEventHistoryItem,
} from '../api/alertRules'
import { getStorageAlerts, type StorageAlertItem } from '../api/monitoring'
import { getJobArchiveCurrent } from '../api/jobArchive'
import SeverityBadge from '../components/common/SeverityBadge.vue'

const pageSize = 50
const loading = ref(false)
const evaluating = ref(false)
const activeView = ref<'current' | 'storage' | 'history'>('current')
const keyword = ref('')
const status = ref('firing')
const action = ref('')
const severity = ref('')
const clusterID = ref<number | undefined>()
const items = ref<AlertEventItem[]>([])
const historyItems = ref<AlertEventHistoryItem[]>([])
const storageItems = ref<StorageAlertItem[]>([])
const storageAlertsStatus = ref('no_data')
const storageAlertsReason = ref('')
const storageProvider = ref('')
const clusters = ref<ClusterItem[]>([])
const total = ref(0)
const page = ref(1)
const router = useRouter()
const route = useRoute()
const historyDetailVisible = ref(false)
const selectedHistory = ref<AlertEventHistoryItem | null>(null)
const currentDetailVisible = ref(false)
const selectedEvent = ref<AlertEventItem | null>(null)
const alertEventID = ref<number | undefined>()

async function loadData() {
  loading.value = true
  try {
    const dataRequest = activeView.value === 'history'
      ? getAlertEventHistory({
          page: page.value,
          page_size: pageSize,
          alert_event_id: alertEventID.value,
          keyword: keyword.value,
          status: status.value,
          action: action.value,
          severity: severity.value,
          cluster_id: clusterID.value,
        })
      : activeView.value === 'storage'
        ? getStorageAlerts({
            page: page.value,
            page_size: pageSize,
            provider: storageProvider.value || undefined,
            status: status.value,
            severity: severity.value,
            cluster_id: clusterID.value,
          })
        : getAlertEvents({
          page: page.value,
          page_size: pageSize,
          alert_event_id: alertEventID.value,
          keyword: keyword.value,
          status: status.value,
          severity: severity.value,
          cluster_id: clusterID.value,
        })
    const [eventsRes, clustersRes] = await Promise.all([
      dataRequest,
      getClusters({ page: 1, page_size: 100 }),
    ])
    if (activeView.value === 'history') {
      historyItems.value = eventsRes.items as AlertEventHistoryItem[]
    } else if (activeView.value === 'storage') {
      const response = eventsRes as Awaited<ReturnType<typeof getStorageAlerts>>
      storageItems.value = response.items || []
      storageAlertsStatus.value = response.status
      storageAlertsReason.value = response.reason || ''
    } else {
      items.value = eventsRes.items as AlertEventItem[]
    }
    total.value = eventsRes.total
    clusters.value = filterVisibleOperationalClusters(clustersRes.items)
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
    ElMessage.error(evaluateErrorMessage(error))
  } finally {
    evaluating.value = false
  }
}

function evaluateErrorMessage(error: unknown) {
  const value = error as { code?: string; response?: { status?: number; data?: { error?: string } }; message?: string }
  if (value.code === 'ECONNABORTED') return '评估告警超时，请稍后查看事件结果'
  if (value.response?.data?.error) return value.response.data.error
  if (value.response?.status === 403) return '当前账号缺少告警评估权限'
  if (value.response?.status === 401) return '登录已失效，请重新登录'
  return value.message || '评估告警失败'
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

function handlingStatus(item: AlertEventItem) {
  return item.acknowledged_at ? '已确认' : '未确认'
}

function storageValue(value?: number, unit?: string) {
  if (value === undefined || value === null || !Number.isFinite(value)) return '-'
  return `${formatNumber(value, 2)}${unit || ''}`
}

function storageReasonText(value: string) {
  if (value === 'collector_not_configured') return '当前存储告警采集尚未接入。'
  return value || '当前存储告警数据不可用。'
}

function formatValue(value?: number) {
  return formatNumber(value, 1)
}

function formatTime(value?: string | null) {
  if (!value) return '-'
  return new Date(value).toLocaleString()
}

function openHistoryDetail(item: AlertEventHistoryItem) {
  selectedHistory.value = item
  historyDetailVisible.value = true
}

function openCurrentDetail(item: AlertEventItem) {
  selectedEvent.value = item
  currentDetailVisible.value = true
}

async function goEventTarget(item: AlertEventItem) {
  const historyLikeItem = alertEventToHistoryTarget(item)
  await goHistoryTarget(historyLikeItem)
}

function eventTargetRoute(item: AlertEventItem) {
  return historyTargetRoute(alertEventToHistoryTarget(item))
}

function alertEventToHistoryTarget(item: AlertEventItem): AlertEventHistoryItem {
  return {
    id: item.id,
    alert_event_id: item.id,
    alert_rule_id: item.alert_rule_id,
    alert_rule: item.alert_rule,
    cluster_id: item.cluster_id,
    cluster: item.cluster,
    node_id: item.node_id,
    node: item.node,
    fingerprint: item.fingerprint,
    hostname: item.hostname,
    metric_key: item.metric_key,
    title: item.title,
    severity: item.severity,
    action: item.status,
    status_before: '',
    status_after: item.status,
    value: item.value,
    value_text: item.value_text,
    unit: item.unit,
    labels: item.labels || {},
    message: item.message,
    actor: item.acknowledged_by,
    occurred_at: item.last_fired_at,
    created_at: item.created_at,
  }
}

async function goHistoryTarget(item: AlertEventHistoryItem) {
  const target = await resolveHistoryTargetRoute(item)
  if (!target) return
  router.push(target)
}

function historyTargetRoute(item: AlertEventHistoryItem) {
  const jobID = historyJobID(item)
  if (jobID) {
    return jobArchiveRoute(item, jobStateLooksTerminal(item.labels || {}) ? 'history' : 'current')
  }
  return nodeMonitorRoute(item)
}

async function resolveHistoryTargetRoute(item: AlertEventHistoryItem) {
  const nodeTarget = nodeMonitorRoute(item)
  if (nodeTarget) return nodeTarget

  const jobID = historyJobID(item)
  if (!jobID) return null
  if (jobStateLooksTerminal(item.labels || {})) {
    return jobArchiveRoute(item, 'history')
  }
  if (await jobArchiveCurrentExists(item, jobID)) {
    return jobArchiveRoute(item, 'current')
  }
  return jobArchiveRoute(item, 'history')
}

function jobArchiveRoute(item: AlertEventHistoryItem, tab: 'current' | 'history') {
  const jobID = historyJobID(item)
  if (!jobID) return null
  if (tab === 'current') {
    const state = jobCurrentStateFilter(item)
    return {
      path: '/jobs',
      query: {
        cluster_id: String(item.cluster_id),
        job_id: jobID,
        ...(state ? { state } : {}),
      },
    }
  }
  return {
    path: '/jobs/history',
    query: {
      cluster_id: String(item.cluster_id),
      job_id: jobID,
      tab: 'history',
      open_detail: '1',
    },
  }
}

function nodeMonitorRoute(item: AlertEventHistoryItem) {
  if (!isNodeAlert(item)) return null
  const hostname = alertNodeHostname(item)
  if (!hostname) return null
  return {
    path: '/monitoring',
    query: {
      view: 'node',
      cluster_id: String(item.cluster_id),
      node: hostname,
    },
  }
}

function isNodeAlert(item: AlertEventHistoryItem) {
  return Boolean(item.node_id || item.node) || isSlurmNodeAlert(item)
}

function isSlurmNodeAlert(item: AlertEventHistoryItem) {
  const metricKey = String(item.metric_key || '')
  const ruleKey = String(item.alert_rule?.key || '')
  return metricKey === 'slurm-node-abnormal-sustained'
    || metricKey === 'slurm.node.abnormal.alert'
    || ruleKey === 'slurm-node-abnormal-sustained'
}

function alertNodeHostname(item: AlertEventHistoryItem) {
  const nodeHostname = item.node?.hostname?.trim()
  if (nodeHostname) return nodeHostname
  return firstLabelText(item.labels || {}, ['hostname', 'node']) || String(item.hostname || '').trim()
}

function jobCurrentStateFilter(item: AlertEventHistoryItem) {
  const state = firstLabelText(item.labels || {}, ['state', 'job_state']).toUpperCase()
  if (!['RUNNING', 'PENDING', 'CONFIGURING', 'RESIZING', 'SIGNALING', 'STAGE_OUT', 'COMPLETING', 'SUSPENDED', 'STOPPED'].includes(state)) return ''
  return state.toLowerCase()
}

async function jobArchiveCurrentExists(item: AlertEventHistoryItem, jobID: string) {
  try {
    const res = await getJobArchiveCurrent({
      page: 1,
      page_size: 1,
      cluster_id: item.cluster_id,
      job_id: jobID,
      active: true,
    })
    return res.total > 0 || res.items.length > 0
  } catch {
    return false
  }
}

function jobStateLooksTerminal(labels: Record<string, unknown>) {
  const state = firstLabelText(labels, ['state', 'job_state', 'final_state', 'status']).toUpperCase()
  return ['BOOT_FAIL', 'CANCELLED', 'COMPLETED', 'DEADLINE', 'FAILED', 'NODE_FAIL', 'OUT_OF_MEMORY', 'PREEMPTED', 'REVOKED', 'SPECIAL_EXIT', 'TIMEOUT', 'ENDED'].includes(state)
}

function historyJobID(item: AlertEventHistoryItem) {
  const labels = item.labels || {}
  const explicitJobID = firstLabelText(labels, ['job_id', 'jobid', 'job', 'internal_job_id', 'slurm_job_id'])
  if (explicitJobID) return explicitJobID
  if (!isJobAlertHistory(item)) return ''
  return firstLabelText(labels, ['subject_key'])
}

function isJobAlertHistory(item: AlertEventHistoryItem) {
  const metricKey = String(item.metric_key || '')
  const ruleKey = String(item.alert_rule?.key || '')
  return metricKey.startsWith('job.') || ruleKey.startsWith('job-') || ruleKey.startsWith('job.')
}

function firstLabelText(labels: Record<string, unknown>, keys: string[]) {
  for (const key of keys) {
    const value = labels[key]
    if (typeof value === 'string' && value.trim()) return value.trim()
    if (typeof value === 'number' && Number.isFinite(value)) return String(value)
  }
  return ''
}

function applyRouteFilters() {
  const view = routeQueryString('view')
  if (view === 'history' || view === 'current' || view === 'storage') activeView.value = view
  const queryClusterID = Number(routeQueryString('cluster_id'))
  clusterID.value = Number.isFinite(queryClusterID) && queryClusterID > 0 ? queryClusterID : undefined
  const queryProvider = routeQueryString('provider').toLowerCase()
  storageProvider.value = queryProvider === 'gpfs' || queryProvider === 'lustre' ? queryProvider : ''
  const queryAlertEventID = Number(routeQueryString('alert_event_id'))
  if (Number.isFinite(queryAlertEventID) && queryAlertEventID > 0) {
    alertEventID.value = queryAlertEventID
    status.value = ''
    action.value = ''
    page.value = 1
  }
}

function routeQueryString(key: string) {
  const value = route.query[key]
  if (Array.isArray(value)) return value[0] || ''
  return value ? String(value) : ''
}

const reloadForKeyword = useDebouncedCallback(() => {
  page.value = 1
  loadData()
})

watch(keyword, reloadForKeyword)

watch([status, action, severity, clusterID], () => {
  page.value = 1
  loadData()
})

watch(() => route.fullPath, () => {
  applyRouteFilters()
  loadData()
})

onMounted(() => {
  applyRouteFilters()
  loadData()
})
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

.history-detail-actions {
  display: flex;
  justify-content: flex-end;
  margin-top: 16px;
}
</style>
