import { computed, ref, type Ref } from 'vue'
import { ElMessage } from 'element-plus'
import { getClusters, type ClusterItem } from '../../api/assets'
import { getDataSources, type DataSourceItem } from '../../api/datasources'
import {
  readStoredNonNegativeNumber as storedNonNegativeNumber,
  readStoredNumber as storedNumber,
  writeStoredNumber as storeNumber,
} from '../../composables/usePersistedState'
import {
  dataSourceAutoRefreshSeconds,
  dataSourceIncludesCluster,
} from './data'

const pageSize = 100
const monitoringClusterStorageKey = 'ops.monitoring.cluster_id'
const monitoringAutoRefreshStorageKey = 'ops.monitoring.auto_refresh_seconds'

interface UseMonitoringClusterContextOptions {
  autoRefreshSeconds: Ref<number>
}

export function useMonitoringClusterContext(options: UseMonitoringClusterContextOptions) {
  const clustersLoading = ref(false)
  const clusters = ref<ClusterItem[]>([])
  const dataSources = ref<DataSourceItem[]>([])
  const selectedClusterID = ref<number>()

  const selectedCluster = computed(() => clusters.value.find((item) => item.id === selectedClusterID.value))

  async function loadClusters() {
    clustersLoading.value = true
    try {
      const [clusterResult, dataSourceResult] = await Promise.allSettled([
        getClusters({ page: 1, page_size: pageSize }),
        getDataSources({ page: 1, page_size: 100, type: 'prometheus' }),
      ])
      if (clusterResult.status === 'rejected') {
        throw clusterResult.reason
      }
      clusters.value = clusterResult.value.items
      if (dataSourceResult.status === 'fulfilled') {
        dataSources.value = dataSourceResult.value.items
      } else {
        dataSources.value = []
        ElMessage.warning('数据源暂不可用，监控页面将继续显示资产信息')
      }
      if (!selectedClusterID.value && clusters.value.length) {
        const storedClusterID = storedNumber(monitoringClusterStorageKey)
        const storedCluster = clusters.value.find((item) => item.id === storedClusterID)
        selectedClusterID.value = storedCluster?.id || clusters.value[0].id
        persistSelectedCluster()
        applyDataSourceAutoRefresh()
      }
    } catch {
      ElMessage.error('加载集群失败')
    } finally {
      clustersLoading.value = false
    }
  }

  function persistSelectedCluster() {
    if (selectedClusterID.value) storeNumber(monitoringClusterStorageKey, selectedClusterID.value)
  }

  function applyDataSourceAutoRefresh() {
    options.autoRefreshSeconds.value = storedNonNegativeNumber(monitoringAutoRefreshStorageKey) ?? selectedDataSourceAutoRefreshSeconds()
  }

  function selectedDataSourceAutoRefreshSeconds() {
    const clusterID = selectedClusterID.value
    if (!clusterID) return 0
    const dataSource = dataSources.value.find((item) => item.type === 'prometheus' && dataSourceIncludesCluster(item, clusterID))
    if (!dataSource) return 0
    return dataSourceAutoRefreshSeconds(dataSource.config || {})
  }

  return {
    applyDataSourceAutoRefresh,
    clusters,
    clustersLoading,
    loadClusters,
    persistSelectedCluster,
    selectedCluster,
    selectedClusterID,
  }
}
