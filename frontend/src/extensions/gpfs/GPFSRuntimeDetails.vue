<template>
  <el-descriptions :column="2" border class="runtime-details">
    <el-descriptions-item label="Filesystem">{{ textValue(String(config.filesystem || ''), '全部') }}</el-descriptions-item>
    <el-descriptions-item label="Quota scope">{{ scopeLabel(String(config.quota_scope || '')) }}</el-descriptions-item>
    <el-descriptions-item label="Fileset">{{ textValue(String(config.fileset || ''), '全部/不适用') }}</el-descriptions-item>
    <el-descriptions-item label="当前监控用户数">{{ displayNumber(runtime.current_user_count) }}</el-descriptions-item>
  </el-descriptions>
</template>

<script setup lang="ts">
import type { ExtensionRuntimeProps } from '../types'

defineProps<ExtensionRuntimeProps>()

function textValue(value: string, empty: string) { return value.trim() || empty }
function scopeLabel(value: string) { return value === 'filesystem' ? 'filesystem' : value === 'fileset' ? 'fileset' : '全部范围' }
function displayNumber(value?: number) { return typeof value === 'number' && Number.isFinite(value) ? String(value) : '-' }
</script>

<style scoped>
.runtime-details { margin-top: 20px; }
</style>
