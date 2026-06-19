import { computed, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { useRoute } from 'vue-router'
import { getClusters, type ClusterItem } from '../../api/assets'
import { getJobArchiveSamples, type JobArchiveSample } from '../../api/jobArchive'
import { getJobMonitoring, type JobMonitoringRecord, type JobMonitoringResponse } from '../../api/jobs'
import {
  readStoredNumber,
  readStoredString,
  writeStoredNumber,
  writeStoredString,
} from '../../composables/usePersistedState'
import {
  defaultJobMonitoringConfig,
  detailTrendJobIDs,
  detailTrendRange,
  normalizeDetailTrendSamples,
} from './display'

const jobsClusterStorageKey = 'ops.jobs.cluster_id'
const jobsPageStorageKey = 'ops.jobs.page'
const jobsPageSizeStorageKey = 'ops.jobs.page_size'
const jobsSortByStorageKey = 'ops.jobs.sort_by'
const jobsSortOrderStorageKey = 'ops.jobs.sort_order'
const jobsStateStorageKey = 'ops.jobs.state'

export function useJobMonitoringPage() {
  const loading = ref(false)
  const clusters = ref<ClusterItem[]>([])
  const clusterID = ref<number>()
  const jobID = ref('')
  const user = ref('')
  const node = ref('')
  const stateFilter = ref(readStoredString(jobsStateStorageKey, ''))
  if (stateFilter.value === 'failed') stateFilter.value = 'attention'
  const sortBy = ref(readStoredString(jobsSortByStorageKey, 'cpu'))
  const sortOrder = ref<'asc' | 'desc'>(readStoredString(jobsSortOrderStorageKey, 'desc') === 'asc' ? 'asc' : 'desc')
  const showGPUUUID = ref(false)
  const rankingTab = ref('')
  const response = ref<JobMonitoringResponse | null>(null)
  const selectedRecord = ref<JobMonitoringRecord | null>(null)
  const recordDetailVisible = ref(false)
  const recordDetailTab = ref('trends')
  const detailTrendLoading = ref(false)
  const detailTrendMessage = ref('')
  const detailTrendSamples = ref<JobArchiveSample[]>([])
  const jobPage = ref(readStoredNumber(jobsPageStorageKey) || 1)
  const jobPageSize = ref(normalizedJobPageSize(readStoredNumber(jobsPageSizeStorageKey)))
  const route = useRoute()
  let initialized = false

  const jobConfig = computed(() => response.value?.config || defaultJobMonitoringConfig)
  const sortOptions = computed(() => jobConfig.value.sort_options || [])
  const jobRecords = computed(() => response.value?.records || [])

  async function loadClusters() {
    const result = await getClusters({ page: 1, page_size: 100 })
    clusters.value = result.items
    applyRouteJobFilters()
    if (!clusterID.value) {
      const storedClusterID = readStoredNumber(jobsClusterStorageKey)
      const storedCluster = result.items.find((item) => item.id === storedClusterID)
      const defaultCluster = result.items[0]
      clusterID.value = storedCluster?.id || defaultCluster?.id
      if (clusterID.value) writeStoredNumber(jobsClusterStorageKey, clusterID.value)
    }
  }

  function routeQueryString(key: string) {
    const value = route.query[key]
    if (Array.isArray(value)) return value[0] || ''
    return value ? String(value) : ''
  }

  function applyRouteJobFilters() {
    const queryClusterID = Number(routeQueryString('cluster_id'))
    if (Number.isFinite(queryClusterID) && queryClusterID > 0) {
      if (!clusters.value.length || clusters.value.some((item) => item.id === queryClusterID)) {
        clusterID.value = queryClusterID
        writeStoredNumber(jobsClusterStorageKey, queryClusterID)
      }
    }
    const queryUser = routeQueryString('user').trim()
    if (queryUser) user.value = queryUser
    const queryJobID = routeQueryString('job_id').trim()
    if (queryJobID) jobID.value = queryJobID
    const queryNode = routeQueryString('node').trim()
    if (queryNode) node.value = queryNode
    const queryState = routeQueryString('state').trim()
    if (queryState) {
      stateFilter.value = queryState
      writeStoredString(jobsStateStorageKey, queryState)
    }
    if (queryUser || queryJobID || queryNode || queryState || queryClusterID) {
      jobPage.value = 1
      writeStoredNumber(jobsPageStorageKey, jobPage.value)
    }
  }

  async function loadData() {
    if (!clusterID.value) return
    loading.value = true
    try {
      response.value = await getJobMonitoring({
        cluster_id: clusterID.value,
        job_id: jobID.value || undefined,
        user: user.value || undefined,
        node: node.value || undefined,
        state: stateFilter.value || undefined,
        sort: sortBy.value,
        sort_order: sortOrder.value,
        page: jobPage.value,
        page_size: jobPageSize.value,
      })
      syncRankingTab()
    } catch (error) {
      ElMessage.error('加载作业监控失败')
    } finally {
      loading.value = false
    }
  }

  function syncRankingTab() {
    const blocks = (response.value?.config.top_configs || []).filter((item) => item.enabled !== false)
    if (!blocks.some((item) => item.key === rankingTab.value)) {
      rankingTab.value = blocks[0]?.key || ''
    }
  }

  function handleJobPageSizeChange() {
    jobPage.value = 1
    writeStoredNumber(jobsPageStorageKey, jobPage.value)
    writeStoredNumber(jobsPageSizeStorageKey, jobPageSize.value)
    loadData()
  }

  function handleJobPageChange() {
    writeStoredNumber(jobsPageStorageKey, jobPage.value)
    loadData()
  }

  function handleSortByChange() {
    sortOrder.value = 'desc'
  }

  function handleJobTableSort(event: { sort: string; sortOrder: 'asc' | 'desc' }) {
    sortBy.value = event.sort
    sortOrder.value = event.sortOrder
    jobPage.value = 1
  }

  function openRecordDetail(row: JobMonitoringRecord) {
    selectedRecord.value = row
    recordDetailTab.value = 'trends'
    detailTrendSamples.value = []
    detailTrendMessage.value = ''
    detailTrendLoading.value = false
    recordDetailVisible.value = true
    loadRecordTrendSamples(row)
  }

  async function loadRecordTrendSamples(row: JobMonitoringRecord) {
    const currentClusterID = clusterID.value
    const jobIDs = detailTrendJobIDs(row)
    detailTrendSamples.value = []
    detailTrendMessage.value = ''
    if (!currentClusterID || jobIDs.length === 0) {
      detailTrendMessage.value = '缺少集群或作业 ID，无法加载资源趋势'
      return
    }
    detailTrendLoading.value = true
    try {
      const range = detailTrendRange(row)
      const responses = await Promise.all(jobIDs.map((jobID) => getJobArchiveSamples({
        cluster_id: currentClusterID,
        job_id: jobID,
        from: range.from,
        to: range.to,
        limit: 2000,
      })))
      if (selectedRecord.value !== row) return
      detailTrendSamples.value = normalizeDetailTrendSamples(responses.flatMap((item) => item.items || []))
      if (detailTrendSamples.value.length === 0) detailTrendMessage.value = '当前作业暂无可用的历史采样点'
    } catch (error) {
      if (selectedRecord.value === row) {
        detailTrendSamples.value = []
        detailTrendMessage.value = '加载资源趋势失败'
      }
    } finally {
      if (selectedRecord.value === row) detailTrendLoading.value = false
    }
  }

  watch([clusterID, jobID, user, node, stateFilter, sortBy, sortOrder], () => {
    if (!initialized) return
    jobPage.value = 1
    if (clusterID.value) writeStoredNumber(jobsClusterStorageKey, clusterID.value)
    writeStoredNumber(jobsPageStorageKey, jobPage.value)
    writeStoredNumber(jobsPageSizeStorageKey, jobPageSize.value)
    writeStoredString(jobsStateStorageKey, stateFilter.value)
    writeStoredString(jobsSortByStorageKey, sortBy.value)
    writeStoredString(jobsSortOrderStorageKey, sortOrder.value)
    loadData()
  })

  watch(recordDetailTab, (tab) => {
    if (tab !== 'trends' || !selectedRecord.value || detailTrendSamples.value.length || detailTrendLoading.value) return
    loadRecordTrendSamples(selectedRecord.value)
  })

  onMounted(async () => {
    try {
      await loadClusters()
      initialized = true
      await loadData()
    } catch (error) {
      ElMessage.error('加载集群失败')
    }
  })

  return {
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
    detailTrendSamples,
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
  }
}

function normalizedJobPageSize(value?: number) {
  const allowed = [20, 50, 100, 200]
  return value && allowed.includes(value) ? value : 50
}
