<template>
  <section class="panel filter-panel">
    <div class="job-toolbar">
      <el-select v-model="clusterIdModel" placeholder="选择集群" class="cluster-select" filterable>
        <el-option v-for="cluster in clusters" :key="cluster.id" :label="cluster.name" :value="cluster.id">
          <span>{{ cluster.name }}</span>
          <span class="option-code">{{ cluster.code }}</span>
        </el-option>
      </el-select>
      <el-input v-model="jobIdModel" placeholder="Job ID" clearable class="filter-input" />
      <el-input v-model="userModel" placeholder="用户" clearable class="filter-input" />
      <el-input v-model="nodeModel" placeholder="节点" clearable class="filter-input" />
      <el-select v-model="sortByModel" placeholder="排序" class="filter-select" @change="emit('sort-by-change')">
        <el-option v-for="item in sortOptions" :key="item.value" :label="item.label" :value="item.value" />
      </el-select>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { ClusterItem } from '../../api/assets'
import type { JobMonitoringSortOption } from '../../api/jobs'

const props = defineProps<{
  clusters: ClusterItem[]
  clusterId?: number
  jobId: string
  user: string
  node: string
  sortBy: string
  sortOptions: JobMonitoringSortOption[]
}>()

const emit = defineEmits<{
  (event: 'update:clusterId', value?: number): void
  (event: 'update:jobId', value: string): void
  (event: 'update:user', value: string): void
  (event: 'update:node', value: string): void
  (event: 'update:sortBy', value: string): void
  (event: 'sort-by-change'): void
}>()

const clusterIdModel = computed({
  get: () => props.clusterId,
  set: (value?: number) => emit('update:clusterId', value),
})
const jobIdModel = computed({
  get: () => props.jobId,
  set: (value: string) => emit('update:jobId', value),
})
const userModel = computed({
  get: () => props.user,
  set: (value: string) => emit('update:user', value),
})
const nodeModel = computed({
  get: () => props.node,
  set: (value: string) => emit('update:node', value),
})
const sortByModel = computed({
  get: () => props.sortBy,
  set: (value: string) => emit('update:sortBy', value),
})
</script>

<style scoped>
.filter-panel {
  margin-bottom: 14px;
}

.job-toolbar {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  justify-content: flex-start;
  align-items: center;
  padding: 14px 16px;
}

.job-toolbar > * {
  flex: 0 0 auto;
}

.cluster-select {
  width: 220px;
}

.filter-input {
  width: 180px;
}

.filter-select {
  width: 140px;
}

.option-code {
  float: right;
  color: var(--ops-text-muted);
  font-size: 12px;
  margin-left: 18px;
}

@media (max-width: 760px) {
  .cluster-select,
  .filter-input,
  .filter-select {
    width: 100%;
  }
}
</style>
