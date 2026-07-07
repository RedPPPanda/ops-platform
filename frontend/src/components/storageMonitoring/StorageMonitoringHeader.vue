<template>
  <div class="page-header">
    <div>
      <h1 class="page-title">存储监控</h1>
      <p class="page-subtitle">{{ selectedCluster?.name || '选择集群查看存储和文件系统状态' }}</p>
    </div>
    <div class="storage-context">
      <span>集群</span>
      <el-select v-model="selectedClusterId" placeholder="选择集群" filterable class="cluster-select" :loading="clustersLoading" @change="handleClusterChange">
        <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id" />
      </el-select>
      <span>时间范围</span>
      <el-select v-model="trendRange" class="range-select" @change="() => loadStorageData()">
        <el-option label="1 小时" value="1h" />
        <el-option label="6 小时" value="6h" />
        <el-option label="24 小时" value="24h" />
      </el-select>
      <el-button :icon="Refresh" :loading="loading" @click="() => loadStorageData()">刷新</el-button>
    </div>
  </div>
</template>

<script setup lang="ts">
import { Refresh } from '@element-plus/icons-vue'
import type { ClusterItem } from '../../api/assets'

const selectedClusterId = defineModel<number | undefined>('selectedClusterId', { required: true })
const trendRange = defineModel<string>('trendRange', { required: true })

defineProps<{
  clusters: ClusterItem[]
  clustersLoading: boolean
  handleClusterChange: () => void
  loadStorageData: () => void
  loading: boolean
  selectedCluster: ClusterItem | undefined
}>()
</script>

<style scoped>
.storage-context {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  flex-wrap: wrap;
  gap: 8px;
  min-width: 0;
  color: var(--ops-text-muted);
  font-size: 13px;
}

.cluster-select {
  width: 240px;
}

.range-select {
  width: 110px;
}

@media (max-width: 768px) {
  .storage-context {
    width: 100%;
    justify-content: flex-start;
  }

  .cluster-select,
  .range-select {
    flex: 1;
    min-width: 0;
  }
}
</style>
