<template>
  <div class="page-header">
    <div>
      <h1 class="page-title">监控</h1>
      <p class="page-subtitle">{{ selectedCluster?.name || '选择集群查看运行状态' }}</p>
    </div>
    <div class="monitor-context">
      <span>集群</span>
      <el-select v-model="clusterIdModel" :placeholder="allowAllClusters ? '全部集群' : '选择集群'" filterable class="cluster-select" :loading="clustersLoading" @change="emit('cluster-change')">
        <el-option v-if="allowAllClusters" label="全部集群" :value="0" />
        <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
      </el-select>
      <span>自动刷新</span>
      <el-select v-model="autoRefreshModel" class="refresh-select">
        <el-option label="关闭" :value="0" />
        <el-option label="30 秒" :value="30" />
        <el-option label="1 分钟" :value="60" />
        <el-option label="5 分钟" :value="300" />
        <el-option label="15 分钟" :value="900" />
      </el-select>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { ClusterItem } from '../../api/assets'

const props = defineProps<{
  selectedCluster?: ClusterItem
  clusters: ClusterItem[]
  clustersLoading: boolean
  allowAllClusters?: boolean
  clusterId?: number
  autoRefreshSeconds: number
}>()

const emit = defineEmits<{
  (event: 'update:clusterId', value?: number): void
  (event: 'update:autoRefreshSeconds', value: number): void
  (event: 'cluster-change'): void
}>()

const clusterIdModel = computed({
  get: () => props.clusterId,
  set: (value?: number) => emit('update:clusterId', value),
})
const autoRefreshModel = computed({
  get: () => props.autoRefreshSeconds,
  set: (value: number) => emit('update:autoRefreshSeconds', value),
})
</script>

<style scoped>
.cluster-select {
  width: 240px;
}

.monitor-context {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.refresh-select {
  width: 110px;
}

@media (max-width: 768px) {
  .monitor-context {
    width: 100%;
    justify-content: space-between;
  }

  .cluster-select {
    flex: 1;
    min-width: 0;
  }

  .refresh-select {
    width: 120px;
  }
}
</style>
