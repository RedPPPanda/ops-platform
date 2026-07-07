import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { useRoute } from 'vue-router'
import { getClusters, type ClusterItem } from '../../api/assets'
import {
  getJobArchiveCurrent,
  getJobArchiveEvents,
  getJobArchiveHistory,
  type JobArchiveCurrent,
  type JobArchiveEvent,
  type JobArchiveHistory,
} from '../../api/jobArchive'
import type { JobHistoryTab } from './types'

const pageSize = 50

export function defaultSortBy(tab: JobHistoryTab) {
  if (tab === 'events') return 'observed_at'
  if (tab === 'history') return 'end_observed_at'
  return 'last_seen_at'
}

export function useJobHistoryData() {
  const activeTab = ref<JobHistoryTab>('current')
  const loading = ref(false)
  const clusterID = ref<number | undefined>()
  const jobID = ref('')
  const user = ref('')
  const partition = ref('')
  const state = ref('')
  const eventType = ref('')
  const page = ref(1)
  const total = ref(0)
  const sortBy = ref(defaultSortBy('current'))
  const sortOrder = ref<'asc' | 'desc'>('desc')
  const clusters = ref<ClusterItem[]>([])
  const currentItems = ref<JobArchiveCurrent[]>([])
  const historyItems = ref<JobArchiveHistory[]>([])
  const eventItems = ref<JobArchiveEvent[]>([])
  const route = useRoute()

  const defaultTableSort = computed<{ prop: string; order: 'ascending' | 'descending' }>(() => ({
    prop: sortBy.value,
    order: sortOrder.value === 'asc' ? 'ascending' : 'descending',
  }))

  async function loadClusters() {
    const res = await getClusters({ page: 1, page_size: 200 })
    clusters.value = res.items
    applyRouteFilters()
    const selectedExists = clusters.value.some((cluster) => cluster.id === clusterID.value)
    if (!selectedExists && clusters.value.length) {
      clusterID.value = clusters.value[0].id
    }
  }

  async function loadData() {
    loading.value = true
    try {
      const baseParams = {
        page: page.value,
        page_size: pageSize,
        cluster_id: clusterID.value,
        job_id: jobID.value,
        user: user.value,
        partition: partition.value,
        sort_by: sortBy.value,
        sort_order: sortOrder.value,
      }
      if (activeTab.value === 'current') {
        const res = await getJobArchiveCurrent({ ...baseParams, state: state.value })
        currentItems.value = res.items
        total.value = res.total
      } else if (activeTab.value === 'history') {
        const res = await getJobArchiveHistory({ ...baseParams, final_state: state.value })
        historyItems.value = res.items
        total.value = res.total
      } else {
        const res = await getJobArchiveEvents({ ...baseParams, event_type: eventType.value })
        eventItems.value = res.items
        total.value = res.total
      }
    } catch {
      ElMessage.error('加载作业历史失败')
    } finally {
      loading.value = false
    }
  }

  function resetSortForTab(tab: JobHistoryTab) {
    sortBy.value = defaultSortBy(tab)
    sortOrder.value = 'desc'
  }

  function handleSortChange(event: { prop?: string; order?: 'ascending' | 'descending' | null }) {
    sortBy.value = event.prop || defaultSortBy(activeTab.value)
    sortOrder.value = event.order === 'ascending' ? 'asc' : 'desc'
    page.value = 1
    loadData()
  }

  watch(activeTab, (tab) => {
    page.value = 1
    resetSortForTab(tab)
    loadData()
  })

  watch([clusterID, jobID, user, partition, state, eventType], () => {
    page.value = 1
    loadData()
  })

  watch(() => route.fullPath, () => {
    applyRouteFilters()
    loadData()
  })

  async function initialize() {
    applyRouteFilters()
    try {
      await loadClusters()
    } catch {
      ElMessage.error('加载集群失败')
    }
    await loadData()
  }

  function applyRouteFilters() {
    const queryTab = routeQueryString('tab')
    if (queryTab === 'current' || queryTab === 'history' || queryTab === 'events') {
      activeTab.value = queryTab
      resetSortForTab(queryTab)
    }
    const queryClusterID = Number(routeQueryString('cluster_id'))
    if (Number.isFinite(queryClusterID) && queryClusterID > 0) {
      if (!clusters.value.length || clusters.value.some((cluster) => cluster.id === queryClusterID)) {
        clusterID.value = queryClusterID
      }
    }
    const queryJobID = routeQueryString('job_id').trim()
    if (queryJobID) jobID.value = queryJobID
    const queryUser = routeQueryString('user').trim()
    if (queryUser) user.value = queryUser
    const queryPartition = routeQueryString('partition').trim()
    if (queryPartition) partition.value = queryPartition
    const queryState = routeQueryString('state').trim()
    if (queryState) state.value = queryState
    const queryEventType = routeQueryString('event_type').trim()
    if (queryEventType) eventType.value = queryEventType
    if (queryTab || queryClusterID || queryJobID || queryUser || queryPartition || queryState || queryEventType) {
      page.value = 1
    }
  }

  function routeQueryString(key: string) {
    const value = route.query[key]
    if (Array.isArray(value)) return value[0] || ''
    return value ? String(value) : ''
  }

  return {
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
  }
}
