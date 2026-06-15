<template>
  <div class="config-json-grid">
    <el-form-item v-for="section in sections" :key="section.field" :label="section.label">
      <el-input v-model="config[section.field]" type="textarea" :rows="section.rows" @change="$emit('sync')" />
    </el-form-item>
  </div>
</template>

<script setup lang="ts">
import type { JobConfig } from '../../modules/jobMonitoring/types'

defineProps<{
  config: JobConfig
  sections: Array<{ field: keyof JobConfig; label: string; rows: number }>
}>()

defineEmits<{
  sync: []
}>()
</script>

<style scoped>
.config-json-grid {
  display: grid;
  gap: 12px;
}

.config-json-grid :deep(.el-textarea__inner) {
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace;
  font-size: 12px;
  line-height: 1.45;
}
</style>
