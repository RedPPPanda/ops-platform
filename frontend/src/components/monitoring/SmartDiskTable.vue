<template>
  <section class="panel panel-body smart-disk-table" :class="{ 'smart-disk-table--compact': compact }">
    <div class="panel-title">磁盘健康 / SMART</div>
    <el-table :data="response?.items || []" border>
      <el-table-column prop="device" label="Device" min-width="120" />
      <el-table-column prop="model" label="Model" min-width="140" />
      <el-table-column prop="serial" label="Serial" min-width="140" />
      <el-table-column prop="media_type" label="Media Type" min-width="110" />
      <el-table-column prop="health" label="Health" min-width="100" />
      <el-table-column prop="temperature" label="Temperature" min-width="110" />
      <el-table-column prop="power_on_hours" label="Power-on Hours" min-width="130" />
      <el-table-column prop="media_errors" label="Media Errors" min-width="110" />
      <el-table-column prop="reallocated_sectors" label="Reallocated Sectors" min-width="150" />
      <el-table-column prop="pending_sectors" label="Pending Sectors" min-width="130" />
      <el-table-column prop="nvme_critical_warning" label="NVMe Critical Warning" min-width="170" />
      <template #empty><el-empty :description="emptyDescription" :image-size="64" /></template>
    </el-table>
  </section>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import type { SmartDiskResponse } from '../../api/assets'

const props = withDefaults(defineProps<{ response?: SmartDiskResponse; compact?: boolean }>(), { compact: false })

const emptyDescription = computed(() => {
  if (!props.response) return '未接入 SMART 采集'
  if (props.response?.reason === 'collector_not_configured') return '未接入 SMART 采集'
  if (props.response?.status === 'unavailable') return 'SMART 数据不可用'
  return '暂无 SMART 数据'
})
</script>

<style scoped>
.smart-disk-table--compact {
  margin: 0;
  border: 0;
  border-radius: 0;
  background: transparent;
  box-shadow: none;
  padding: 0;
}
</style>
