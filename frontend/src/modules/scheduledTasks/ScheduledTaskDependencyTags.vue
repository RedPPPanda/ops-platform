<template>
  <div class="dependency-tags">
    <el-tooltip v-for="item in items" :key="item.key" :content="dependencyTooltip(item)" placement="top">
      <el-tag size="small" :type="dependencyTagType(item)" :effect="effect">{{ statusMode ? dependencyStatusText(item) : item.title || item.key }}</el-tag>
    </el-tooltip>
    <span v-if="!items.length" class="muted">{{ emptyText }}</span>
  </div>
</template>

<script setup lang="ts">
import type { ScheduledTaskDependency } from '../../api/system'

withDefaults(
  defineProps<{
    items?: ScheduledTaskDependency[]
    statusMode?: boolean
    emptyText?: string
    effect?: 'dark' | 'light' | 'plain'
  }>(),
  {
    items: () => [],
    statusMode: false,
    emptyText: '-',
    effect: 'plain',
  },
)

function dependencyTagType(item: ScheduledTaskDependency) {
  if (item.blocking || item.status === 'error') return 'danger'
  if (item.status === 'never_synced') return 'warning'
  if (item.status === 'ok') return 'success'
  return 'info'
}

function dependencyStatusText(item: ScheduledTaskDependency) {
  const title = item.title || item.key
  if (item.status === 'ok') return `${title} 正常`
  if (item.status === 'error') return `${title} 异常`
  if (item.status === 'never_synced') return `${title} 未同步`
  return `${title} ${item.status || '-'}`
}

function dependencyTooltip(item: ScheduledTaskDependency) {
  const parts = [`模块：${item.title || item.key}`, `状态：${item.status || '-'}`, `配置项：${item.items ?? 0}`]
  if (item.last_error) parts.push(`错误：${item.last_error}`)
  if (item.blocking) parts.push('当前会阻止任务执行')
  return parts.join('；')
}
</script>

<style scoped>
.dependency-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  align-items: center;
  min-height: 24px;
}

.muted {
  color: var(--ops-text-muted);
}
</style>
