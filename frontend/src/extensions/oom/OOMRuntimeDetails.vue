<template>
  <el-descriptions :column="2" border class="runtime-details">
    <el-descriptions-item label="当前运行 Job 数">{{ displayNumber(runtime.current_running_job_count) }}</el-descriptions-item>
    <el-descriptions-item label="本轮风险 Job 数">{{ displayNumber(runtime.risk_job_count) }}</el-descriptions-item>
    <el-descriptions-item label="本轮 Suppress 数">{{ displayNumber(runtime.suppressed_count) }}</el-descriptions-item>
  </el-descriptions>
</template>

<script setup lang="ts">
import type { ExtensionRuntimeProps } from '../types'

defineProps<ExtensionRuntimeProps>()

function displayNumber(value?: number) { return typeof value === 'number' && Number.isFinite(value) ? String(value) : '-' }
</script>

<style scoped>
.runtime-details { margin-top: 20px; }
</style>
