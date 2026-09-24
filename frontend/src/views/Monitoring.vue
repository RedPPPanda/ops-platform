<template>
  <div class="page">
    <MonitoringHeader
      v-model:cluster-id="selectedClusterID"
      v-model:auto-refresh-seconds="autoRefreshSeconds"
      :selected-cluster="selectedCluster"
      :clusters="clusters"
      :clusters-loading="clustersLoading"
      :allow-all-clusters="monitorMode === 'governance'"
      @cluster-change="handleClusterChange"
    />

    <section class="panel panel-body">
        <div class="panel-heading">
          <div>
            <div class="panel-title">{{ selectedCluster?.name || '监控概览' }}</div>
            <div class="panel-subtitle">{{ selectedCluster?.code || '-' }}</div>
          </div>
          <el-tag :type="monitoringLevel.type">{{ monitoringLevel.text }}</el-tag>
        </div>

        <el-tabs v-model="monitorMode" class="monitor-tabs" @tab-change="handleMonitorModeChange">
          <el-tab-pane label="集群监控" name="cluster">
            <MonitoringTrendToolbar v-model:trend-range="trendRange" :loading="loading" @range-change="loadTrends" @refresh="loadMonitoring" />
            <MonitoringSummaryCards :monitoring="monitoring" />

            <MonitoringTrendPanel
              v-model:active-trend-group="activeTrendGroup"
              :trend-groups="trendGroups"
              :trend-cards="trendCards"
              :trend-legend="trendLegend"
              :trends-loading="trendsLoading"
              :table-blocks="activeTableBlocks"
              :table-block-rows="tableBlockRows"
              :table-block-loading="tableBlockLoading"
              :paged-table-block-rows="pagedTableBlockRows"
              :table-block-page="tableBlockPage"
              :table-block-page-size="tableBlockPageSize"
              :table-block-page-sizes-options="tableBlockPageSizesOptions"
              :table-cell-value="tableCellValue"
              :format-table-cell="formatTableCell"
              :status-cell-type="statusCellType"
              @trend-group-change="loadTrends"
              @load-table-block="loadTableBlock"
              @table-sort="handleTableBlockSort"
              @table-page-change="setTableBlockPage"
              @table-page-size-change="setTableBlockPageSize"
            />

            <MonitoringIssuesTabs
              :nodes="monitorNodes"
              :alerts="monitoring?.metric_alerts || []"
              :node-status-type="nodeStatusType"
              :format-time="formatTime"
              :format-metric-value="formatMetricValue"
              :safe-message="safeMetricMessage"
            />

            <div class="summary-meta">
              <span>来源：{{ monitoring?.source || '-' }}</span>
              <span>观测时间：{{ formatTime(monitoring?.observed_at) }}</span>
            </div>
          </el-tab-pane>

          <el-tab-pane label="节点健康" name="node">
            <NodeHealthFilters
              v-model:keyword="nodeKeyword"
              v-model:status="nodeStatus"
              v-model:slurm-state="nodeSlurmState"
              v-model:sort-by="nodeSortBy"
              v-model:sort-order="nodeSortOrder"
              :roles="nodeRoleTabs"
              :active-role="activeNodeRole"
              @filters-change="reloadNodes"
              @select-role="selectNodeRole"
            />
            <div v-loading="nodesLoading" class="node-monitor-list">
              <NodeMonitorCard
                v-for="row in nodes"
                :key="row.id"
                :node="row"
                :summary-columns="summaryNodeMetricColumns"
                :detail-groups="detailNodeMetricGroups"
                :format-time="formatTime"
                :format-node-status="formatNodeStatus"
                :node-status-type="nodeStatusType"
                :format-metric="formatNodeTableMetric"
                :metric-state-class="nodeMetricStateClass"
                :metric-tooltip="nodeTableMetricTooltip"
                :running-jobs="nodeRunningJobs"
                :running-job-count="nodeRunningJobCount"
                :slurm-health-type="slurmHealthType"
                :slurm-issue-label="slurmIssueLabel"
                :slurm-issue-tooltip="slurmIssueTooltip"
                :load-ratio="nodeLoadRatio"
                :hardware-health-status="hardwareHealthStatus"
                :hardware-health-text="hardwareHealthText"
                :hardware-health-type="hardwareHealthType"
                :hardware-health-summary="nodeHardwareHealthSummary"
                :metric-panels="nodeMetricPanels"
                @open-jobs="openNodeJobs"
              />
              <el-empty v-if="!nodesLoading && !nodes.length" description="暂无节点数据" :image-size="72" />
            </div>
            <div class="pagination">
              <el-pagination
                background
                layout="prev, pager, next"
                :total="nodeTotal"
                :page-size="nodePageSize"
                v-model:current-page="nodePage"
                @current-change="loadNodes"
              />
            </div>
          </el-tab-pane>

          <el-tab-pane v-if="loginNodeGovernanceEnabled" label="登录节点治理" name="governance" lazy>
            <LoginNodeGovernance
              :cluster-id="selectedClusterID"
              :active="monitorMode === 'governance'"
              :refresh-seconds="autoRefreshSeconds"
            />
          </el-tab-pane>
        </el-tabs>
    </section>
  </div>
</template>

<script setup lang="ts">
import NodeHealthFilters from '../components/monitoring/NodeHealthFilters.vue'
import NodeMonitorCard from '../components/monitoring/NodeMonitorCard.vue'
import MonitoringHeader from '../components/monitoring/MonitoringHeader.vue'
import MonitoringIssuesTabs from '../components/monitoring/MonitoringIssuesTabs.vue'
import MonitoringSummaryCards from '../components/monitoring/MonitoringSummaryCards.vue'
import MonitoringTrendToolbar from '../components/monitoring/MonitoringTrendToolbar.vue'
import MonitoringTrendPanel from '../components/monitoring/MonitoringTrendPanel.vue'
import { defineAsyncComponent } from 'vue'
import { useMonitoringPage } from '../modules/monitoring/useMonitoringPage'

const LoginNodeGovernance = defineAsyncComponent(() => import('./LoginNodeGovernance.vue'))

const {
  activeNodeRole,
  activeTableBlocks,
  activeTrendGroup,
  autoRefreshSeconds,
  clusters,
  clustersLoading,
  detailNodeMetricGroups,
  formatMetricValue,
  formatNodeStatus,
  formatNodeTableMetric,
  formatTableCell,
  formatTime,
  handleClusterChange,
  handleMonitorModeChange,
  handleTableBlockSort,
  loginNodeGovernanceEnabled,
  loadMonitoring,
  loadNodes,
  loadTableBlock,
  loadTrends,
  loading,
  monitorMode,
  monitorNodes,
  monitoring,
  monitoringLevel,
  nodeKeyword,
  nodePage,
  nodePageSize,
  nodeRoleTabs,
  nodeRunningJobCount,
  nodeRunningJobs,
  nodeLoadRatio,
  nodeSlurmState,
  nodeSortBy,
  nodeSortOrder,
  nodeStatus,
  nodeStatusType,
  nodeMetricStateClass,
  nodeTableMetricTooltip,
  nodeTotal,
  nodes,
  nodesLoading,
  openNodeJobs,
  pagedTableBlockRows,
  reloadNodes,
  safeMetricMessage,
  selectedCluster,
  selectedClusterID,
  selectNodeRole,
  slurmHealthType,
  slurmIssueLabel,
  slurmIssueTooltip,
  hardwareHealthStatus,
  nodeHardwareHealthSummary,
  nodeMetricPanels,
  hardwareHealthText,
  hardwareHealthType,
  setTableBlockPage,
  setTableBlockPageSize,
  statusCellType,
  summaryNodeMetricColumns,
  tableBlockLoading,
  tableBlockPage,
  tableBlockPageSize,
  tableBlockPageSizesOptions,
  tableBlockRows,
  tableCellValue,
  trendCards,
  trendGroups,
  trendLegend,
  trendRange,
  trendsLoading,
} = useMonitoringPage()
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

.panel-heading > div {
  min-width: 0;
}

.panel-title {
  color: var(--ops-text);
  font-size: 15px;
  font-weight: 650;
  margin-bottom: 4px;
}

.panel-subtitle,
.summary-meta {
  color: var(--ops-text-muted);
  font-size: 13px;
}

.monitor-tabs {
  margin-top: 14px;
}

.node-monitor-list {
  min-height: 180px;
  margin-top: 12px;
}

.summary-meta {
  margin-top: 12px;
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  align-items: center;
  flex-wrap: wrap;
  margin-top: 14px;
}

</style>
