<template>
  <el-descriptions :column="2" border class="runtime-details">
    <el-descriptions-item label="Filesystem">{{ value(config.filesystem, '全部') }}</el-descriptions-item>
    <el-descriptions-item label="Fileset">{{ value(config.fileset, '全部/未配置') }}</el-descriptions-item>
    <el-descriptions-item label="当前监控用户数">{{ number('current_user_count') }}</el-descriptions-item>
  </el-descriptions>
</template>

<script setup lang="ts">
import type { ExtensionRuntimeProps } from '../types'

const props = defineProps<ExtensionRuntimeProps>()

function value(raw: unknown, fallback: string) {
  const text = String(raw || '').trim()
  return text || fallback
}

function number(key: string) {
  const raw = props.runtime.last_details?.[key]
  return typeof raw === 'number' && Number.isFinite(raw) ? String(raw) : '-'
}
</script>

<style scoped>
.runtime-details { margin-top: 20px; }
</style>
