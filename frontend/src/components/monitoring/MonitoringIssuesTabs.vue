<template>
  <el-tabs class="monitor-tabs">
    <el-tab-pane label="异常节点">
      <el-table :data="nodes" size="small" border>
        <el-table-column prop="hostname" label="主机名" min-width="170" sortable />
        <el-table-column prop="role" label="角色" width="110" sortable />
        <el-table-column prop="status" label="状态" width="110" sortable>
          <template #default="{ row }">
            <el-tag :type="nodeStatusType(row.status)" size="small">{{ row.status }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="last_observed_at" label="观测时间" min-width="170" sortable>
          <template #default="{ row }">{{ formatTime(row.last_observed_at) }}</template>
        </el-table-column>
        <el-table-column prop="message" label="说明" min-width="180" sortable>
          <template #default="{ row }">{{ safeMessage(row.message) || '-' }}</template>
        </el-table-column>
      </el-table>
    </el-tab-pane>
    <el-tab-pane label="指标告警">
      <el-table :data="alerts" size="small" border>
        <el-table-column prop="title" label="规则" min-width="150" sortable />
        <el-table-column prop="hostname" label="主机名" min-width="160" sortable />
        <el-table-column prop="value" label="值" width="120" sortable>
          <template #default="{ row }">{{ formatMetricValue(row.value) }}{{ row.unit || '' }}</template>
        </el-table-column>
        <el-table-column prop="severity" label="等级" width="100" sortable>
          <template #default="{ row }">
            <SeverityBadge :severity="row.severity" size="small" />
          </template>
        </el-table-column>
        <el-table-column prop="observed_at" label="观测时间" min-width="170" sortable>
          <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
        </el-table-column>
        <el-table-column prop="message" label="说明" min-width="180" sortable>
          <template #default="{ row }">{{ safeMessage(row.message) || '-' }}</template>
        </el-table-column>
      </el-table>
    </el-tab-pane>
  </el-tabs>
</template>

<script setup lang="ts">
import type { ClusterMetricAlert, ClusterMonitoringNode } from '../../api/assets'
import SeverityBadge from '../common/SeverityBadge.vue'

defineProps<{
  nodes: ClusterMonitoringNode[]
  alerts: ClusterMetricAlert[]
  nodeStatusType: (value: string) => string
  formatTime: (value?: string | null) => string
  formatMetricValue: (value?: number) => string
  safeMessage: (value?: string) => string
}>()
</script>

<style scoped>
.monitor-tabs {
  margin-top: 14px;
}
</style>
