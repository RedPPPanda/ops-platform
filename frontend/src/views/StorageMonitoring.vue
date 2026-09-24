<template>
  <div class="page">
    <StorageMonitoringHeader
      v-model:selected-cluster-id="selectedClusterID"
      v-model:trend-range="trendRange"
      :clusters="clusters"
      :clusters-loading="clustersLoading"
      :handle-cluster-change="handleProviderClusterChange"
      :load-storage-data="refreshProviderData"
      :loading="loading"
      :selected-cluster="selectedCluster"
    />

    <section class="panel panel-body">
      <div class="storage-provider-toolbar">
        <StorageProviderSelector :model-value="providerMode" @update:model-value="handleProviderModeChange" />
      </div>

      <el-empty v-if="providerDetectionLoading" description="正在识别存储监控数据源" :image-size="96" />

      <div v-else-if="!resolvedProviderDefinition" class="storage-empty-layout">
        <div class="panel-heading">
          <div>
            <div class="panel-title">存储监控</div>
            <div class="panel-subtitle">{{ selectedCluster?.name || '当前集群' }}</div>
          </div>
          <el-tag type="info">未接入</el-tag>
        </div>
        <StorageDataSourceEmpty
          title="存储监控数据源"
          description="当前集群尚未接入存储监控数据源"
          detail="完成存储监控配置后，可在此查看容量、性能、配额和设备状态等信息。"
        />
      </div>

      <LustreStorageView v-else-if="resolvedProvider === 'lustre'" />

      <template v-else>
        <div class="panel-heading">
          <div>
            <div class="panel-title">{{ activeGroup?.title || '存储和文件系统监控' }}</div>
            <div class="panel-subtitle">{{ activeGroup?.description || selectedCluster?.code || '-' }}</div>
          </div>
          <el-tag :type="storageStatus.type">{{ storageStatus.text }}</el-tag>
        </div>

        <el-alert
          v-if="templateLoadError"
          class="storage-config-alert"
          title="存储监控配置加载失败"
          description="当前保留完整的 GPFS 监控结构，配置恢复后可加载真实监控数据。"
          type="warning"
          :closable="false"
          show-icon
        />

        <div class="trend-grid">
          <MetricLineChart
            v-for="item in trendCards"
            :key="item.key"
            :title="item.title"
            :legend="trendLegend"
            :unit="item.unit"
            :points="item.points"
            :series="item.series"
            :loading="trendsLoading"
            :status="item.status"
            :message="item.message"
            :annotations="annotationsForTrendCard(item)"
          />
        </div>

        <StorageTableBlocks
          v-model:active-table-block-key="activeTableBlockKey"
          :active-table-block="activeTableBlock"
          :active-table-blocks="activeTableBlocks"
          :format-table-cell="formatTableCell"
          :handle-table-block-sort="handleTableBlockSort"
          :load-table-block="loadTableBlock"
          :paged-table-block-rows="pagedTableBlockRows"
          :set-table-block-page="setTableBlockPage"
          :set-table-block-page-size="setTableBlockPageSize"
          :set-table-block-search="setTableBlockSearch"
          :status-cell-type="statusCellType"
          :table-block-empty-text="tableBlockEmptyText"
          :table-block-loading="tableBlockLoading"
          :table-block-page="tableBlockPage"
          :table-block-page-size="tableBlockPageSize"
          :table-block-page-sizes-options="tableBlockPageSizesOptions"
          :table-block-rows="tableBlockRows"
          :table-block-search="tableBlockSearch"
          :table-block-search-enabled="tableBlockSearchEnabled"
          :table-block-tab-label="tableBlockTabLabel"
          :table-block-visible-row-count="tableBlockVisibleRowCount"
          :table-cell-value="tableCellValue"
        />
      </template>

      <section class="storage-alert-summary">
        <div class="panel-heading">
          <div>
            <div class="panel-title">存储异常摘要</div>
            <div class="panel-subtitle">查看当前集群的存储告警与对象证据</div>
          </div>
          <el-button size="small" @click="goStorageAlerts">查看存储告警</el-button>
        </div>
        <el-alert
          v-if="storageAlertStatus === 'unavailable'"
          title="存储告警数据不可用"
          :description="storageReasonText(storageAlertReason)"
          type="info"
          :closable="false"
          show-icon
        />
        <div v-else class="storage-alert-count">
          <span>当前告警数</span>
          <strong>{{ storageAlertTotal }}</strong>
          <span v-if="storageAlertStatus === 'no_data'" class="muted">暂无告警数据</span>
        </div>
      </section>
    </section>
  </div>
</template>

<script setup lang="ts">
import { computed, onActivated, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import MetricLineChart from '../components/MetricLineChart.vue'
import StorageDataSourceEmpty from '../components/storageMonitoring/StorageDataSourceEmpty.vue'
import LustreStorageView from '../components/storageMonitoring/LustreStorageView.vue'
import StorageProviderSelector from '../components/storageMonitoring/StorageProviderSelector.vue'
import StorageMonitoringHeader from '../components/storageMonitoring/StorageMonitoringHeader.vue'
import StorageTableBlocks from '../components/storageMonitoring/StorageTableBlocks.vue'
import {
  formatTableCell,
  statusCellType,
  tableCellValue,
} from '../modules/storageMonitoring/display'
import { getStorageProvider } from '../modules/storageMonitoring/providers'
import { useStorageMonitoringPage } from '../modules/storageMonitoring/useStorageMonitoringPage'
import { getStorageAlerts } from '../api/monitoring'

defineOptions({ name: 'StorageMonitoring' })

const {
  activateStorageMonitoringPage,
  providerMode,
  resolvedProvider,
  activeGroup,
  activeTableBlock,
  activeTableBlockKey,
  activeTableBlocks,
  annotationsForTrendCard,
  clusters,
  clustersLoading,
  handleClusterChange,
  handleProviderModeChange,
  handleTableBlockSort,
  loadClusters,
  loadStorageData,
  loadTableBlock,
  loading,
  pagedTableBlockRows,
  providerDetectionLoading,
  selectedCluster,
  selectedClusterID,
  setTableBlockPage,
  setTableBlockPageSize,
  setTableBlockSearch,
  storageStatus,
  templateLoadError,
  tableBlockEmptyText,
  tableBlockLoading,
  tableBlockPage,
  tableBlockPageSize,
  tableBlockPageSizesOptions,
  tableBlockRows,
  tableBlockSearch,
  tableBlockSearchEnabled,
  tableBlockTabLabel,
  tableBlockVisibleRowCount,
  trendCards,
  trendLegend,
  trendRange,
  trendsLoading,
} = useStorageMonitoringPage()

const resolvedProviderDefinition = computed(() => getStorageProvider(resolvedProvider.value))
const router = useRouter()
const storageAlertTotal = ref(0)
const storageAlertStatus = ref('no_data')
const storageAlertReason = ref('')

function handleProviderClusterChange() {
  handleClusterChange()
}

function refreshProviderData() {
  if (resolvedProviderDefinition.value?.dataAvailable) return loadStorageData()
}

async function loadStorageAlertSummary() {
  if (!selectedClusterID.value) {
    storageAlertTotal.value = 0
    storageAlertStatus.value = 'no_data'
    storageAlertReason.value = ''
    return
  }
  try {
    const result = await getStorageAlerts({
      page: 1,
      page_size: 1,
      provider: resolvedProvider.value || undefined,
      cluster_id: selectedClusterID.value,
      status: 'firing',
    })
    storageAlertTotal.value = result.total || 0
    storageAlertStatus.value = result.status
    storageAlertReason.value = result.reason || ''
  } catch {
    storageAlertTotal.value = 0
    storageAlertStatus.value = 'unavailable'
    storageAlertReason.value = '存储告警接口暂时不可用'
  }
}

function goStorageAlerts() {
  router.push({
    path: '/alert-events',
    query: {
      view: 'storage',
      cluster_id: selectedClusterID.value ? String(selectedClusterID.value) : undefined,
      provider: resolvedProvider.value || undefined,
    },
  })
}

function storageReasonText(value: string) {
  if (value === 'collector_not_configured') return '当前存储告警采集尚未接入。'
  return value || '当前存储告警数据不可用。'
}

watch([selectedClusterID, resolvedProvider], loadStorageAlertSummary, { immediate: true })

onMounted(loadClusters)
onActivated(() => {
  activateStorageMonitoringPage()
})
</script>

<style scoped>
.panel-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 16px;
  margin-bottom: 14px;
}

.storage-provider-toolbar {
  display: flex;
  justify-content: flex-start;
  align-items: center;
  min-height: 28px;
  margin-bottom: 16px;
}

.storage-config-alert {
  margin-bottom: 14px;
}

.storage-alert-summary {
  margin-top: 18px;
  border-top: 1px solid var(--ops-border);
  padding-top: 16px;
}

.storage-alert-count {
  display: flex;
  align-items: baseline;
  gap: 10px;
  color: var(--ops-text-muted);
}

.storage-alert-count strong {
  color: var(--ops-text);
  font-size: 24px;
}

.muted {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.storage-empty-layout {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.panel-heading > div {
  min-width: 0;
}

.panel-title {
  color: var(--ops-text);
  font-size: 15px;
  font-weight: 650;
  margin-bottom: 4px;
}

.panel-subtitle {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.trend-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
}

@media (max-width: 1100px) {
  .trend-grid {
    grid-template-columns: 1fr;
  }
}
</style>
