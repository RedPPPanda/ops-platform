<template>
  <div class="cluster-monitor-toolbar">
    <el-select v-model="trendRangeModel" class="range-select" @change="emit('range-change')">
      <el-option label="1 小时" value="1h" />
      <el-option label="6 小时" value="6h" />
      <el-option label="24 小时" value="24h" />
    </el-select>
    <el-button :icon="Refresh" :loading="loading" @click="emit('refresh')">刷新</el-button>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { Refresh } from '@element-plus/icons-vue'

const props = defineProps<{
  trendRange: string
  loading: boolean
}>()

const emit = defineEmits<{
  (event: 'update:trendRange', value: string): void
  (event: 'range-change'): void
  (event: 'refresh'): void
}>()

const trendRangeModel = computed({
  get: () => props.trendRange,
  set: (value: string) => emit('update:trendRange', value),
})
</script>

<style scoped>
.cluster-monitor-toolbar {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  margin-bottom: 14px;
}

.range-select {
  width: 110px;
}
</style>
