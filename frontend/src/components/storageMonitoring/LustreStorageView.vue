<template>
  <div class="lustre-view">
    <div class="panel-heading">
      <div>
        <div class="panel-title">Lustre 存储监控</div>
        <div class="panel-subtitle">
          Lustre 存储监控数据源尚未接入。页面已预留文件系统、OST、MDT、用户配额和客户端监控区域。
        </div>
      </div>
      <el-tag type="info">数据源未接入</el-tag>
    </div>

    <div class="trend-grid">
      <MetricLineChart
        v-for="trend in overviewTrends"
        :key="trend.key"
        :title="trend.title"
        :unit="trend.unit"
        :points="emptyPoints"
        status="no_data"
        message="暂无监控数据"
        empty-value="--"
      />
    </div>

    <LustreStorageTable
      title="文件系统"
      description="展示 Lustre 文件系统容量、使用情况和元数据、对象存储资源规模。"
      :columns="filesystemColumns"
    />

    <LustreStorageTable
      title="OST / OSS"
      description="展示对象存储目标及其所属 OSS 的容量、吞吐和运行状态。"
      :columns="ostColumns"
    />

    <LustreStorageTable
      title="MDT / MDS"
      description="展示元数据目标及其所属 MDS 的 inode 使用情况和元数据操作状态。"
      :columns="mdtColumns"
    />

    <LustreStorageTable
      title="用户配额"
      description="展示 Lustre 用户的容量及文件数配额使用情况。"
      :columns="quotaColumns"
    />

    <LustreStorageTable
      title="客户端"
      description="接入 Lustre 数据源后，可查看客户端节点、挂载点和文件系统访问状态。"
      :columns="clientColumns"
    />
  </div>
</template>

<script setup lang="ts">
import MetricLineChart from '../MetricLineChart.vue'
import type { MonitoringRangePoint } from '../../api/monitoring'
import LustreStorageTable, { type LustreStorageTableColumn } from './LustreStorageTable.vue'

const emptyPoints: MonitoringRangePoint[] = []

const overviewTrends = [
  { key: 'read-throughput', title: '读吞吐（MB/s）', unit: 'MB/s' },
  { key: 'write-throughput', title: '写吞吐（MB/s）', unit: 'MB/s' },
  { key: 'read-iops', title: '读 IOPS', unit: 'IOPS' },
  { key: 'write-iops', title: '写 IOPS', unit: 'IOPS' },
]

const filesystemColumns: LustreStorageTableColumn[] = [
  { key: 'filesystem', label: '文件系统', minWidth: 150 },
  { key: 'total-capacity', label: '总容量', minWidth: 120 },
  { key: 'used-capacity', label: '已用容量', minWidth: 120 },
  { key: 'available-capacity', label: '可用容量', minWidth: 120 },
  { key: 'usage-ratio', label: '使用率', minWidth: 100 },
  { key: 'mdt-count', label: 'MDT 数量', minWidth: 100 },
  { key: 'ost-count', label: 'OST 数量', minWidth: 100 },
  { key: 'status', label: '状态', minWidth: 100 },
]

const ostColumns: LustreStorageTableColumn[] = [
  { key: 'ost', label: 'OST', minWidth: 130 },
  { key: 'oss', label: 'OSS', minWidth: 130 },
  { key: 'filesystem', label: '文件系统', minWidth: 140 },
  { key: 'total-capacity', label: '总容量', minWidth: 120 },
  { key: 'used-capacity', label: '已用容量', minWidth: 120 },
  { key: 'available-capacity', label: '可用容量', minWidth: 120 },
  { key: 'usage-ratio', label: '使用率', minWidth: 100 },
  { key: 'read-throughput', label: '读吞吐', minWidth: 110 },
  { key: 'write-throughput', label: '写吞吐', minWidth: 110 },
  { key: 'status', label: '状态', minWidth: 100 },
]

const mdtColumns: LustreStorageTableColumn[] = [
  { key: 'mdt', label: 'MDT', minWidth: 130 },
  { key: 'mds', label: 'MDS', minWidth: 130 },
  { key: 'filesystem', label: '文件系统', minWidth: 140 },
  { key: 'inode-total', label: 'inode 总数', minWidth: 120 },
  { key: 'inode-used', label: 'inode 已用', minWidth: 120 },
  { key: 'inode-usage-ratio', label: 'inode 使用率', minWidth: 120 },
  { key: 'metadata-ops', label: 'Metadata Ops', minWidth: 130 },
  { key: 'status', label: '状态', minWidth: 100 },
]

const quotaColumns: LustreStorageTableColumn[] = [
  { key: 'user', label: '用户', minWidth: 140 },
  { key: 'filesystem', label: '文件系统', minWidth: 140 },
  { key: 'used-capacity', label: '已用容量', minWidth: 120 },
  { key: 'capacity-quota', label: '容量配额', minWidth: 120 },
  { key: 'capacity-usage-ratio', label: '容量使用率', minWidth: 120 },
  { key: 'used-files', label: '已用文件数', minWidth: 120 },
  { key: 'files-quota', label: '文件数配额', minWidth: 120 },
  { key: 'status', label: '状态', minWidth: 100 },
]

const clientColumns: LustreStorageTableColumn[] = [
  { key: 'client-node', label: '客户端节点', minWidth: 150 },
  { key: 'filesystem', label: '文件系统', minWidth: 140 },
  { key: 'mount-point', label: '挂载点', minWidth: 180 },
  { key: 'read-throughput', label: '读吞吐', minWidth: 110 },
  { key: 'write-throughput', label: '写吞吐', minWidth: 110 },
  { key: 'status', label: '状态', minWidth: 100 },
]
</script>

<style scoped>
.panel-heading {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 14px;
}

.panel-title {
  color: var(--ops-text);
  font-size: 15px;
  font-weight: 650;
  margin-bottom: 4px;
}

.panel-subtitle {
  max-width: 900px;
  color: var(--ops-text-muted);
  font-size: 13px;
  line-height: 1.7;
}

.trend-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 12px;
  margin-top: 4px;
}

@media (max-width: 1100px) {
  .trend-grid {
    grid-template-columns: 1fr;
  }
}
</style>
