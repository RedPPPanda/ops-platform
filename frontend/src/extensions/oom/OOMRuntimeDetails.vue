<template>
  <el-descriptions :column="2" border class="runtime-details">
    <el-descriptions-item label="当前运行 Job 数">{{ number('current_running_job_count') }}</el-descriptions-item>
    <el-descriptions-item label="本轮风险 Job 数">{{ number('risk_job_count') }}</el-descriptions-item>
    <el-descriptions-item label="本轮 Suppress 数">{{ number('suppressed_count') }}</el-descriptions-item>
  </el-descriptions>
</template>

<script setup lang="ts">
import type { ExtensionRuntimeProps } from '../types'

const props = defineProps<ExtensionRuntimeProps>()

function number(key: string) {
  const raw = props.runtime.last_details?.[key]
  return typeof raw === 'number' && Number.isFinite(raw) ? String(raw) : '-'
}
</script>

<style scoped>
.runtime-details { margin-top: 20px; }
</style>
