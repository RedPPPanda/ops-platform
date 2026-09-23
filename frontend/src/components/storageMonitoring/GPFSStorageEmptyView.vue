<template>
  <div class="gpfs-empty-view">
    <div class="panel-heading">
      <div>
        <div class="panel-title">GPFS / IBM Storage Scale 存储监控</div>
        <div class="panel-subtitle">
          当前集群尚未接入 GPFS 存储监控数据源。接入后可在此查看吞吐、IOPS、容量、配额和设备状态。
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
  </div>
</template>

<script setup lang="ts">
import MetricLineChart from '../MetricLineChart.vue'
import type { MonitoringRangePoint } from '../../api/monitoring'

const emptyPoints: MonitoringRangePoint[] = []

const overviewTrends = [
  { key: 'gpfs-read-throughput', title: '读吞吐（MB/s）', unit: 'MB/s' },
  { key: 'gpfs-write-throughput', title: '写吞吐（MB/s）', unit: 'MB/s' },
  { key: 'gpfs-read-iops', title: '读 IOPS', unit: 'IOPS' },
  { key: 'gpfs-write-iops', title: '写 IOPS', unit: 'IOPS' },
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
